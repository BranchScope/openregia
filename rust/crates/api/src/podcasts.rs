//! Podcasts and their episodes.

use crate::auth::valid_url;
use crate::crud::{Resource, register};
use crate::ctx::patch;
use crate::images::{default, image};
use crate::{Answer, Ctx, Fault, Response, Server, Table, bad, missing, plain, upload};
use data::{Episode, Media, Playlist, Podcast, StorageLocation};
use http::header::{ACCESS_CONTROL_ALLOW_ORIGIN, CACHE_CONTROL, CONTENT_DISPOSITION, CONTENT_TYPE, ETAG, HeaderValue};
use http::request::Parts;
use radio::podcast::{PUBLISHED, episode_of, episode_path, published};
use radio::{can_station, either, ext};
use serde::Deserialize;
use serde_json::{Value, json};
use std::path::PathBuf;
use std::sync::Arc;
use tokio::io::AsyncReadExt;

pub fn routes(r: &mut Table) {
    register::<Podcast>(r);
    fn on<F, R>(r: &mut Table, method: &'static str, sub: &str, summary: &str, f: F)
    where
        F: Fn(Ctx, Podcast) -> R + Send + Sync + 'static,
        R: Future<Output = Answer> + Send + 'static,
    {
        let f = Arc::new(f);
        let who = if method == "GET" && !sub.starts_with("/episodes/") { "station:view" } else { "station:podcasts" };
        r.on(method, &format!("/api/stations/{{station}}/podcasts/{{id}}{sub}"), who, summary, move |c| {
            let f = f.clone();
            async move {
                let p = c.own::<Podcast>().await?;
                f(c, p).await
            }
        });
    }
    on(r, "POST", "/art", "upload_the_cover", |c, p| async move {
        c.app.save_image(&c.picture_in().await?, &podcast_art(&c, p.id), 3000).await?;
        c.app.db.run("UPDATE podcasts SET art_at = $2 WHERE id = $1", &[&p.id, &base::time::unix()]).await?;
        c.new_picture("podcast", p.id, &p.title, true).await;
        c.ok()
    });
    on(r, "GET", "/episodes", "episodes", |c, p| async move {
        let mut l = c.app.db.all::<Episode>("WHERE podcast_id = $1 ORDER BY coalesce(publish_at, created_at) DESC, id DESC", &[&p.id]).await?;
        l.iter_mut().for_each(|e| e.is_published = published(e));
        c.app.fresh_sound(&mut l).await?;
        c.json(&l)
    });
    on(r, "POST", "/episodes", "create_an_episode", |c, p| async move { save(&c, Episode { podcast_id: p.id, guid: radio::uuid(), ..Default::default() }).await });
    on(r, "POST", "/episodes/from-media", "create_episodes_from_tracks", |c, p| async move {
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct In {
            ids: Vec<i64>,
        }
        let i: In = c.json_in().await?;
        let l = c.app.db.all::<Media>("WHERE storage_id = $1 AND id = ANY($2) ORDER BY id", &[&c.st.media_storage_id, &i.ids]).await?;
        for m in &l {
            let mut e = episode_of(&p, m);
            c.app.db.insert(&mut e).await?;
            c.audit("create", "episode", e.id, &e.title, Default::default()).await;
        }
        c.json(&json!({"added": l.len()}))
    });
    on(r, "PUT", "/episodes/{episode}", "edit_an_episode", |c, p| async move { save(&c, episode(&c, &p).await?).await });
    on(r, "DELETE", "/episodes/{episode}", "delete_an_episode", |c, p| async move {
        let e = episode(&c, &p).await?;
        if !e.media_path.is_empty()
            && let Ok(d) = c.app.driver(p.storage_id).await
        {
            let _ = c.app.discard(p.storage_id, &d, &e.media_path).await; // the file of the library stays where it is
        }
        c.app.discard_local(&episode_art(&c, e.id)).await;
        c.app.forget_words(e.id).await;
        c.app.db.delete::<Episode>(e.id).await?;
        c.app.count_podcasts(p.storage_id).await?;
        c.audit("delete", "episode", e.id, &e.title, Default::default()).await;
        c.ok()
    });
    on(r, "POST", "/episodes/{episode}/art", "episode_cover", |c, p| async move {
        let e = episode(&c, &p).await?;
        c.app.save_image(&c.picture_in().await?, &episode_art(&c, e.id), 3000).await?;
        c.app.db.run("UPDATE episodes SET art_at = $2 WHERE id = $1", &[&e.id, &base::time::unix()]).await?;
        c.new_picture("episode", e.id, &e.title, true).await;
        c.ok()
    });
    on(r, "POST", "/episodes/{episode}/audio", "upload_the_audio_in_parts", sound);
    on(r, "GET", "/episodes/{episode}/audio", "listen_to_an_episode", |c, p| async move {
        let e = episode(&c, &p).await?;
        serve(&c, &p, &e, "private, no-cache", false).await
    });
    on(r, "GET", "/episodes/{episode}/transcript", "what_is_said_in_an_episode", |c, p| async move {
        let e = episode(&c, &p).await?;
        crate::spoken::of_episode(&c, &e).await
    });
    on(r, "POST", "/episodes/{episode}/transcript", "write_down_what_is_said_in_an_episode", |c, p| async move {
        let e = episode(&c, &p).await?;
        crate::spoken::write_episode(&c, &p, &e).await?;
        c.ok()
    });
    on(r, "GET", "/episodes/{episode}/draft", "chapters_title_and_description_from_the_words", |c, p| async move {
        let e = episode(&c, &p).await?;
        let many = match c.q("how_many").as_ref() {
            "fewer" => -1,
            "more" => 1,
            _ => 0,
        };
        let Some(t) = c.app.episode_words(&e).await?.0 else { return Err(bad("first_write_down_what_is_said")) };
        let d = tokio::task::spawn_blocking(move || t.draft(many)).await.map_err(radio::other)?;
        c.json(&d)
    });

    r.public("GET", "/podcasts", "podcast", true, |c| async move {
        let mut out = vec![];
        for p in c.app.db.all::<Podcast>("WHERE station_id = $1 AND is_enabled ORDER BY title", &[&c.st.id]).await? {
            out.push(view(&c, &p).await?);
        }
        c.json(&out)
    });
    r.public("GET", "/podcasts/{id}", "podcast_with_its_episodes", true, page);
    r.public("GET", "/podcasts/{id}/art.jpg", "podcast_cover", true, |c| async move {
        if let Ok(p) = shown(&c).await
            && p.art_at > 0
            && let Some(r) = image(&c, &podcast_art(&c, p.id)).await
        {
            return Ok(r);
        }
        default(&c).await
    });
    r.public("GET", "/podcasts/{id}/episodes/{episode}/{file}", "audio_or_cover_of_an_episode", true, file);
}

fn podcast_art(c: &Ctx, id: i64) -> PathBuf {
    c.app.path("art/podcast").join(format!("{id}.jpg"))
}

pub fn episode_art(c: &Ctx, id: i64) -> PathBuf {
    c.app.path("art/episode").join(format!("{id}.jpg"))
}

impl Resource for Podcast {
    const PATH: &'static str = "podcasts";
    const PERM: &'static str = "podcasts";
    const CLASS: &'static str = "podcast";

    fn name(&self) -> String {
        self.title.clone()
    }

    async fn defaults(c: &Ctx, p: &mut Self) -> Result<(), Fault> {
        (p.is_enabled, p.source, p.language, p.guid) = (true, "manual".into(), c.lang.clone(), radio::uuid());
        (p.storage_id, p.author) = (c.st.podcasts_storage_id, c.st.name.clone());
        Ok(())
    }

    async fn check(c: &Ctx, _: Option<&Self>, p: &mut Self) -> Result<(), Fault> {
        if p.title.trim().is_empty() {
            return Err(bad("give_the_podcast_a_title"));
        }
        if !p.email.is_empty() && !p.email.contains('@') {
            return Err(bad("invalid_email_address"));
        }
        if !p.link.is_empty() {
            valid_url(&p.link)?;
        }
        match &*p.source {
            "manual" => p.playlist_id = None,
            "playlist" => {
                let here = c.app.db.count::<Playlist>("WHERE station_id = $1 AND id = $2", &[&c.st.id, &p.playlist_id.unwrap_or(0)]).await?;
                if here == 0 {
                    return Err(bad("choose_the_playlist_the_episodes_come"));
                }
            }
            _ => return Err(bad("invalid_source_for_the_episodes")),
        }
        Ok(())
    }

    async fn parting(c: &Ctx, p: &Self) -> Result<(), Fault> {
        Ok(c.app.forget_podcast_words(p.id).await?)
    }

    async fn after(c: &Ctx, old: Option<&Self>, p: Option<&Self>) {
        match (old, p) {
            (Some(old), None) => {
                c.app.discard_local(&podcast_art(c, old.id)).await;
                if let Ok(d) = c.app.driver(old.storage_id).await {
                    let _ = c.app.discard(old.storage_id, &d, &format!("podcast-{}", old.id)).await;
                }
                let _ = c.app.count_podcasts(old.storage_id).await;
            }
            (_, Some(p)) if p.source == "playlist" => drop(c.app.sync_podcast(p).await),
            _ => {}
        }
    }

    async fn show(c: &Ctx, l: &mut [Self]) -> Result<(), Fault> {
        for p in l {
            p.episodes = c.app.db.count::<Episode>("WHERE podcast_id = $1", &[&p.id]).await?;
        }
        Ok(())
    }
}

async fn episode(c: &Ctx, p: &Podcast) -> Result<Episode, Fault> {
    c.app.db.one::<Episode>("WHERE podcast_id = $1 AND id = $2", &[&p.id, &c.id("episode")]).await?.ok_or_else(missing)
}

/// What people write of an episode.
const WRITTEN: [&str; 10] = ["guid", "title", "link", "description", "season", "number", "explicit", "publish_at", "created_at", "chapters"];

async fn save(c: &Ctx, mut e: Episode) -> Answer {
    let old = e.clone();
    patch(&mut e, c.change().await?)?;
    if e.chapters != old.chapters {
        e.chapters = radio::chapters::checked(e.chapters, old.length)?;
    }
    e = Episode {
        media_path: old.media_path,
        media_name: old.media_name,
        mime: old.mime,
        size: old.size,
        length: old.length,
        media_id: old.media_id,
        podcast_id: old.podcast_id,
        art_at: old.art_at,
        recording_id: old.recording_id,
        cuts: old.cuts,
        ..e
    };
    if e.title.trim().is_empty() {
        return Err(bad("give_the_episode_a_title"));
    }
    let op = if e.id == 0 { "create" } else { "edit" };
    if e.id == 0 {
        c.app.db.insert(&mut e).await?;
    } else {
        // Its sound or its cover can be arriving right now: those are not touched.
        c.app.db.update(&mut e, &WRITTEN).await?;
    }
    c.audit(op, "episode", e.id, &e.title, Default::default()).await;
    e.is_published = published(&e);
    c.json(&e)
}

async fn sound(c: Ctx, p: Podcast) -> Answer {
    let mut e = episode(&c, &p).await?;
    let name = c.sound_name()?;
    let Some(tmp) = upload::part(&c).await? else { return c.not_done() };
    let done = async {
        let i = files::probe(&tmp).await.map_err(|_| bad("the_file_isnt_valid_audio"))?;
        let size = tokio::fs::metadata(&tmp).await?.len() as i64;
        c.app.count_podcasts(p.storage_id).await?;
        let l = c.app.db.get::<StorageLocation>(p.storage_id).await?;
        if l.is_some_and(|l| l.quota_bytes > 0 && l.used_bytes + size > l.quota_bytes) {
            return Err(bad("no_space_left_the_podcast_storage"));
        }
        if !c.app.fits(&c.st, size).await {
            return Err(bad("no_space_left_the_station_has"));
        }
        let d = c.app.driver(p.storage_id).await?;
        let to = episode_path(p.id, e.id, &name);
        d.put(&to, &tmp).await?;
        let old = std::mem::take(&mut e.media_path);
        if i.has_art && e.art_at == 0 && files::extract_art(&tmp, &episode_art(&c, e.id), &i).await.is_ok() {
            e.art_at = base::time::unix();
            c.app.db.update(&mut e, &["art_at"]).await?;
        }
        (e.media_path, e.mime, e.media_name) = (to, files::mime(&name).into(), name);
        (e.size, e.length, e.media_id, e.recording_id, e.cuts) = (size, i.duration, None, None, vec![]);
        c.app.save_sound(&p, &mut e).await?;
        if !old.is_empty() && old != e.media_path {
            let _ = c.app.discard(p.storage_id, &d, &old).await;
        }
        c.audit("edit", "episode", e.id, &e.title, Default::default()).await;
        c.json(&json!({"done": true, "episode": e}))
    }
    .await;
    let _ = tokio::fs::remove_file(&tmp).await;
    done
}

impl Server {
    /// The feed, at /{station}/podcast/{id}/feed.
    pub(crate) async fn feed(&self, h: &Parts, station: &str, id: &str, secure: bool) -> Response {
        let Some(st) = self.station_by_name(station) else { return crate::send::not_found() };
        let id = id.parse::<i64>().unwrap_or(0);
        let Ok(Some(p)) = self.app.db.one::<Podcast>("WHERE station_id = $1 AND is_enabled AND id = $2", &[&st.id, &id]).await else { return crate::send::not_found() };
        let own = self.app.settings().base_url.clone();
        let base = if own.is_empty() { format!("{}://{}", if secure { "https" } else { "http" }, crate::host(h)) } else { own };
        let Ok(text) = self.app.podcast_feed(&st, &p, base.trim_end_matches('/')).await else { return plain(500, "feed not available") };
        // Podcast apps ask again all day: the same feed is not sent twice.
        let tag = format!("\"{}\"", &radio::hash_token(&text)[..24]);
        let same = crate::send::has_tag(&h.headers, &tag);
        let mut r = Response::new(if same { crate::empty() } else { crate::full(text) });
        if same {
            *r.status_mut() = http::StatusCode::NOT_MODIFIED;
        }
        if let Ok(v) = tag.parse() {
            r.headers_mut().insert(ETAG, v);
        }
        for (k, v) in [(CONTENT_TYPE, "application/rss+xml; charset=utf-8"), (ACCESS_CONTROL_ALLOW_ORIGIN, "*"), (CACHE_CONTROL, "public, max-age=300")] {
            r.headers_mut().insert(k, HeaderValue::from_static(v));
        }
        r
    }
}

// ---------------------------------------------------------------- what everybody sees

async fn shown(c: &Ctx) -> Result<Podcast, Fault> {
    c.app.db.one::<Podcast>("WHERE station_id = $1 AND is_enabled AND id = $2", &[&c.st.id, &c.id("id")]).await?.ok_or_else(missing)
}

async fn view(c: &Ctx, p: &Podcast) -> Result<Value, Fault> {
    let n = c.app.db.count::<Episode>(&format!("WHERE podcast_id = $1 AND {PUBLISHED}"), &[&p.id]).await?;
    let s = &c.st.short_name;
    Ok(json!({"id": p.id, "title": p.title, "description": p.description, "author": p.author, "categories": p.categories,
        "art": format!("/api/public/{s}/podcasts/{}/art.jpg?v={}", p.id, p.art_at), "feed": format!("/{s}/podcast/{}/feed", p.id), "explicit": p.explicit,
        "episodes": n, "download": p.allow_download}))
}

async fn page(c: Ctx) -> Answer {
    let p = shown(&c).await?;
    let l =
        c.app.db.all::<Episode>(&format!("WHERE podcast_id = $1 AND {PUBLISHED} ORDER BY coalesce(publish_at, created_at) DESC, id DESC LIMIT 500"), &[&p.id]).await?;
    let l: Vec<Value> = l
        .iter()
        .map(|e| {
            let at = format!("/api/public/{}/podcasts/{}/episodes/{}", c.st.short_name, p.id, e.id);
            let kind = ext(&e.media_name).to_lowercase();
            json!({"id": e.id, "title": e.title, "description": e.description, "date": e.publish_at.unwrap_or(e.created_at), "length": e.length, "season": e.season,
                "number": e.number, "explicit": e.explicit, "audio": format!("{at}/audio{}", either(&kind, ".mp3")), "art": format!("{at}/art.jpg?v={}", e.art_at),
                "chapters": radio::chapters::marks(e)})
        })
        .collect();
    c.json(&json!({"podcast": view(&c, &p).await?, "episodes": l}))
}

async fn file(c: Ctx) -> Answer {
    let p = shown(&c).await?;
    let e = episode(&c, &p).await?;
    if !published(&e) && !c.user.as_ref().is_some_and(|u| can_station(u, c.st.id, "podcasts")) {
        return Err(missing());
    }
    if c.piece("file").starts_with("art") {
        for (at, path) in [(e.art_at, episode_art(&c, e.id)), (p.art_at, podcast_art(&c, p.id))] {
            if at > 0
                && let Some(r) = image(&c, &path).await
            {
                return Ok(r);
            }
        }
        return default(&c).await;
    }
    if c.piece("file") == "chapters.json" {
        return chapters(&c, &e);
    }
    serve(&c, &p, &e, if published(&e) { "public, max-age=3600" } else { "private, no-cache" }, p.allow_download && c.q("download") == "1").await
}

/// The sound of an episode, with its chapters in it if it has any.
async fn serve(c: &Ctx, p: &Podcast, e: &Episode, cache: &str, save: bool) -> Answer {
    let s = c.app.episode_sound(p, e).await?.ok_or_else(missing)?;
    let d = c.app.driver(s.storage).await?;
    c.set(CACHE_CONTROL, cache);
    let kind = either(&e.mime, files::mime(&s.path));
    if radio::chapters::in_file(e, &s.path) {
        let (i, mut first) = (d.stat(&s.path).await?, vec![]);
        d.open(&s.path, 0, Some(10)).await?.read_to_end(&mut first).await?;
        if let Some(front) = radio::chapters::front(e, &first) {
            let tag = format!("\"{}\"", &radio::hash_token(&format!("{} {} {} {:?}", s.path, i.mtime, e.length, e.chapters))[..24]);
            if save {
                c.set(CONTENT_DISPOSITION, &crate::send::save_as(&s.name));
            }
            return crate::send::fronted(&c.head.headers, &d, &s.path, i.size as u64, front, &tag, kind).await;
        }
    }
    c.give(&d, &s.path, &s.name, kind, save).await
}

/// What the apps read next to the sound (the Podcasting 2.0 format).
fn chapters(c: &Ctx, e: &Episode) -> Answer {
    let l: Vec<Value> = radio::chapters::marks(e).into_iter().map(|x| json!({"startTime": x.at, "title": x.title})).collect();
    if l.is_empty() {
        return Err(missing());
    }
    c.set(CACHE_CONTROL, "public, max-age=300");
    c.set(ACCESS_CONTROL_ALLOW_ORIGIN, "*");
    c.set(CONTENT_TYPE, "application/json+chapters");
    c.json(&json!({"version": "1.2.0", "title": e.title, "chapters": l}))
}
