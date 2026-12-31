//! Music from outside: the sources that the administrator chooses, and the songs that a station takes from them.

use crate::auth::valid_url;
use crate::ctx::patch;
use crate::{Answer, Ctx, Fault, Table, bad, bad_with, fault, missing, send};
use data::{Fetch, MusicSource};
use futures_util::{StreamExt, stream};
use http::StatusCode;
use radio::find::{self, HELPING, JAMENDO, SUBSONIC, Song, YOUTUBE};
use radio::{clip, one_line, token};
use serde::{Deserialize, Serialize};
use serde_json::{Map, json};
use std::time::Duration;

pub fn routes(r: &mut Table) {
    const ONE: &str = "/api/music-sources/{id}";
    r.on("GET", "/api/music-sources", "global:settings", "sources_of_music", |c| async move {
        let mut l: Vec<MusicSource> = c.app.db.all("ORDER BY id", &[]).await?;
        l.iter_mut().for_each(|m| show(&c, m));
        c.json(&l)
    });
    r.on("POST", "/api/music-sources", "global:settings", "add_a_source_of_music", |c| async move {
        let mut m = MusicSource { is_enabled: true, ..Default::default() };
        save(&c, &mut m).await?;
        c.audit("create", "music_source", m.id, &m.name, Map::new()).await;
        show(&c, &mut m);
        c.created(&m)
    });
    r.on("PUT", ONE, "global:settings", "edit_a_source_of_music", |c| async move {
        let mut m = source(&c).await?;
        save(&c, &mut m).await?;
        c.audit("update", "music_source", m.id, &m.name, Map::new()).await;
        show(&c, &mut m);
        c.json(&m)
    });
    r.on("DELETE", ONE, "global:settings", "delete_a_source_of_music", |c| async move {
        let m = source(&c).await?;
        c.app.db.run("DELETE FROM fetches WHERE source_id = $1 AND status <> 'ready'", &[&m.id]).await?;
        c.app.db.delete::<MusicSource>(m.id).await?;
        c.audit("delete", "music_source", m.id, &m.name, Map::new()).await;
        c.ok()
    });
    r.on("POST", "/api/music-sources/{id}/try", "global:settings", "try_a_source_of_music", |c| async move {
        c.app.try_source(&source(&c).await?).await?;
        c.ok()
    });

    const HERE: &str = "/api/stations/{station}/find";
    r.on("GET", HERE, "station:media", "songs_being_taken_from_outside", list);
    r.on("GET", &format!("{HERE}/songs"), "station:media", "look_for_music_outside", |c| async move {
        let q = c.q("q");
        if q.trim().is_empty() {
            return c.json(&json!({"songs": [], "next": ""}));
        }
        let m = c.app.music_source(c.q_int("source", 0, 1 << 30)).await?;
        let (l, next) = c.app.search_music(&m, clip(q.trim(), 200), &c.q("page")).await?;
        c.json(&json!({"songs": c.hits(l).await?, "next": next}))
    });
    r.on("GET", &format!("{HERE}/link"), "station:media", "songs_behind_a_link", |c| async move {
        let to = c.q("url");
        if find::link(&to).is_none() {
            return Err(bad("this_is_not_a_link_to_songs"));
        }
        let l = c.app.songs_of(&to).await?;
        c.json(&json!({"kind": l.kind, "name": l.name, "cover": l.cover, "cut": l.cut, "songs": c.hits(l.songs).await?}))
    });
    r.on("POST", &format!("{HERE}/match"), "station:media", "find_these_songs_in_a_source", find_these);
    r.on("POST", HERE, "station:media", "take_songs_from_outside", take);
    r.on("POST", &format!("{HERE}/again"), "station:media", "try_again_with_the_songs_that_failed", |c| async move {
        c.app.take_again(c.st.id).await?;
        c.ok()
    });
    r.on("DELETE", HERE, "station:media", "clear_the_list_of_the_songs_taken", |c| async move {
        // Also what waits or is arriving, if asked.
        c.app.drop_fetches(c.st.id, 0, c.q("all") != "1").await?;
        c.ok()
    });
    r.on("DELETE", &format!("{HERE}/{{id}}"), "station:media", "do_not_take_a_song", |c| async move {
        // To the function, zero means all of them.
        let id = Some(c.id("id")).filter(|n| *n != 0).ok_or_else(missing)?;
        c.app.drop_fetches(c.st.id, id, false).await?;
        c.ok()
    });

    r.on("GET", "/api/find/work", "public", "for_a_computer_that_takes_the_songs", |c| async move {
        let m = helped(&c).await?;
        match c.app.work_for(&m, Duration::from_secs(c.q_int("wait", 0, 50) as u64)).await? {
            Some(w) => c.json(&w),
            None => {
                let mut r = c.ok()?;
                *r.status_mut() = StatusCode::NO_CONTENT;
                *r.body_mut() = crate::empty();
                Ok(r)
            }
        }
    });
    r.on("POST", "/api/find/work/{id}", "public", "for_a_computer_that_takes_the_songs", |c| async move {
        let m = helped(&c).await?;
        let body = send::reader(c.take_body().unwrap_or_else(crate::empty));
        c.app.work_done(&m, c.id("id"), &c.q("error"), &c.q("ext"), body).await?;
        c.ok()
    });
}

// ---------------------------------------------------------------- sources

async fn source(c: &Ctx) -> Result<MusicSource, Fault> {
    c.app.db.get(c.id("id")).await?.ok_or_else(missing)
}

fn show(c: &Ctx, m: &mut MusicSource) {
    // That one is a code of ours, to be copied on the other computer.
    if m.kind != YOUTUBE {
        m.password.clear();
    }
    m.seen = c.app.last_help(m.id);
}

async fn save(c: &Ctx, m: &mut MusicSource) -> Result<(), Fault> {
    let old = m.clone();
    patch(m, c.change().await?)?;
    if m.id != 0 {
        m.kind = old.kind.clone();
    }
    m.name = clip(&one_line(&m.name), 80).into();
    (m.address, m.user) = (m.address.trim().trim_end_matches('/').into(), m.user.trim().into());
    m.password = radio::either(m.password.trim(), &old.password).into();
    match &*m.kind {
        YOUTUBE => {
            (m.name, m.address, m.user) = ("YouTube Music".into(), String::new(), String::new());
            if c.app.db.count::<MusicSource>("WHERE kind = $1 AND id <> $2", &[&m.kind, &m.id]).await? > 0 {
                return Err(bad("this_source_is_already_there"));
            }
            m.password = if old.password.is_empty() { token(24) } else { old.password };
        }
        JAMENDO => {
            (m.name, m.address, m.user, m.away) = ("Jamendo".into(), String::new(), String::new(), false);
            if m.password.is_empty() {
                return Err(bad("the_key_is_missing"));
            }
        }
        SUBSONIC | HELPING => {
            m.away = false;
            valid_url(&m.address)?;
            c.app.check_address(&m.address).await?;
            if !old.address.is_empty() && !m.address.eq_ignore_ascii_case(&old.address) && m.password == old.password {
                return Err(bad("type_the_secret_again")); // it would go to whoever is at the new address
            }
            if m.name.is_empty() {
                m.name = url::Url::parse(&m.address).ok().and_then(|u| u.host_str().map(String::from)).unwrap_or_default();
            }
        }
        _ => return Err(bad("invalid_data")),
    }
    c.app.db.save(m).await?;
    c.app.ring_finder();
    Ok(())
}

// ---------------------------------------------------------------- songs

async fn list(c: Ctx) -> Answer {
    let sql =
        "WHERE station_id = $1 ORDER BY CASE status WHEN 'taking' THEN 0 WHEN 'waiting' THEN 1 ELSE 2 END, CASE WHEN status = 'waiting' THEN id ELSE -id END LIMIT 300";
    let songs: Vec<Fetch> = c.app.db.all(sql, &[&c.st.id]).await?;
    let left = c.app.db.count::<Fetch>("WHERE station_id = $1 AND status IN ('waiting', 'taking')", &[&c.st.id]).await?;
    // For whoever looks for music: without addresses and keys.
    let sources: Vec<_> = c.app.music_sources().await?.into_iter().map(|m| json!({"id": m.id, "kind": m.kind, "name": m.name})).collect();
    c.json(&json!({"sources": sources, "songs": songs, "left": left}))
}

#[derive(Serialize)]
struct Hit {
    #[serde(flatten)]
    song: Song,
    /// The track, when the library has it already.
    media_id: i64,
}

impl Ctx {
    async fn hits(&self, songs: Vec<Song>) -> Result<Vec<Hit>, Fault> {
        let own = self.app.owned(self.st.media_storage_id, &songs).await?;
        Ok(songs.into_iter().zip(own).map(|(song, media_id)| Hit { song, media_id }).collect())
    }
}

/// The page asks for a few at a time, and shows how it goes.
const AT_ONCE: usize = 10;

async fn find_these(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct Ask {
        source: i64,
        songs: Vec<Song>,
    }
    let ask: Ask = c.json_in().await?;
    let (app, m) = (&c.app, &c.app.music_source(ask.source).await?);
    let look = stream::iter(ask.songs.into_iter().take(AT_ONCE)).map(|s| async move { app.match_music(m, &s).await });
    let mut out: Vec<find::Match> = look.buffered(3).collect().await;
    for m in &mut out {
        m.error = base::i18n::show(&c.lang, &m.error);
    }
    c.json(&out)
}

/// Songs in one go.
const MOST: usize = 500;

async fn take(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct Ask {
        source: i64,
        songs: Vec<Song>,
        folder: String,
        playlist_id: Option<i64>,
        mp3: bool,
    }
    let ask: Ask = c.json_in().await?;
    let m = c.app.music_source(ask.source).await?;
    if let Some(p) = ask.playlist_id
        && c.playlist(p).await?.source != "songs"
    {
        return Err(bad("this_playlist_does_not_hold_tracks"));
    }
    if ask.songs.is_empty() || ask.songs.len() > MOST {
        return Err(bad_with(base::err("choose_from_one_to_n_songs", &[("n", &MOST)])));
    }
    if ask.songs.iter().any(|s| s.id.is_empty() || s.title.is_empty()) {
        return Err(bad("invalid_data"));
    }
    let (n, folder) = (ask.songs.len(), store::clean(&ask.folder));
    let one = |s: Song| Fetch {
        station_id: c.st.id,
        source_id: m.id,
        r#ref: clip(&s.id, 200).into(),
        title: clip(&one_line(&s.title), 300).into(),
        artists: s.artists,
        album: clip(&one_line(&s.album), 300).into(),
        cover: s.cover,
        seconds: s.seconds,
        folder: folder.clone(),
        playlist_id: ask.playlist_id,
        mp3: ask.mp3,
        ..Default::default()
    };
    c.app.take_songs(ask.songs.into_iter().map(one).collect()).await?;
    c.audit("create", "music_from_outside", m.id, &m.name, Map::from_iter([("songs".into(), n.into())])).await;
    c.json(&json!({"added": n}))
}

// ---------------------------------------------------------------- whoever helps

async fn helped(c: &Ctx) -> Result<MusicSource, Fault> {
    let code = c.head.headers.get("x-code").and_then(|v| v.to_str().ok()).unwrap_or_default();
    c.app.helped(code).await?.ok_or_else(|| fault(401, "that_server_does_not_know_this_code"))
}
