//! The TV of a station: its videos, the lists they go on air from, and what whoever watches asks for.

use crate::crud::{Resource, check_schedule, register};
use crate::send;
use crate::{Answer, Ctx, Fault, Response, Server, Table, bad, upload};
use data::{LiveSession, Media, Streamer, Time, TvChannel, TvList, TvVideo};
use http::HeaderMap;
use http::header::{ACCESS_CONTROL_ALLOW_ORIGIN, CACHE_CONTROL, CONTENT_LENGTH, CONTENT_TYPE, HeaderValue};
use radio::tv::file_of;
use radio::{Engine, clip};
use serde::Deserialize;
use serde_json::{Map, Value, json};
use std::hash::{DefaultHasher, Hash, Hasher};
use std::path::Path;
use tokio::io::{AsyncReadExt, AsyncSeekExt};

const BASE: &str = "/api/stations/{station}/tv";
const KINDS: [&str; 3] = ["program", "jingle", "ad"];
/// Mbit/s that who watches takes, more or less.
const EACH: f64 = 2.5;

pub fn routes(r: &mut Table) {
    let at = |s: &str| format!("{BASE}{s}");
    r.on("GET", BASE, "station:view", "the_tv_what_is_on_and_what_comes_next", overview);
    r.on("PUT", BASE, "station:broadcast", "change_the_tv", change);
    r.on("POST", &at("/skip"), "station:broadcast", "go_on_to_the_next_video", |c| async move {
        c.engine().sync_tv(true).await;
        c.audit("skip", "tv", c.st.id, "", Map::new()).await;
        c.ok()
    });
    register::<TvList>(r);
    r.on("GET", &at("/videos"), "station:view", "the_videos_of_the_tv", videos);
    r.on("POST", &at("/videos"), "station:media", "upload_a_video_for_the_tv_in_parts", add);
    r.on("GET", &at("/choices"), "station:media", "the_videos_that_are_already_here", choices);
    r.on("POST", &at("/videos/take"), "station:media", "put_videos_of_the_library_or_of_the_shows_on_the_tv", take);
    r.on("PUT", &at("/videos/{id}"), "station:media", "change_a_video_of_the_tv", edit);
    r.on("POST", &at("/videos/{id}/again"), "station:media", "prepare_a_video_of_the_tv_again", again);
    r.on("DELETE", &at("/videos/{id}"), "station:media", "delete_a_video_of_the_tv", delete);
    r.on("GET", &at("/videos/{id}/still"), "station:view", "a_picture_of_a_video_of_the_tv", still);
    r.on("GET", &at("/videos/{id}/watch.m3u8"), "station:view", "watch_a_video_of_the_tv", watch);
    r.public("GET", "/tv", "what_is_on_the_tv", false, public);
}

fn usual(station: i64) -> TvChannel {
    TvChannel { station_id: station, quality: 720, frames: 30, jingle_every: 3, ad_every: 20, ads_in_a_row: 2, on_page: true, ..Default::default() }
}

async fn channel(c: &Ctx) -> Result<TvChannel, Fault> {
    Ok(c.app.db.one::<TvChannel>("WHERE station_id = $1", &[&c.st.id]).await?.unwrap_or_else(|| usual(c.st.id)))
}

async fn overview(c: Ctx) -> Answer {
    let (set, on) = (channel(&c).await?, c.engine().on_tv().await);
    c.json(&json!({"channel": set, "air": on, "able": !c.st.limits.no_tv, "address": c.app.url(&format!("/hls/{}/tv/live.m3u8", c.st.short_name))}))
}

async fn change(c: Ctx) -> Answer {
    let was = channel(&c).await?;
    let mut all = serde_json::to_value(&was)?;
    all.as_object_mut().expect("a struct").extend(c.change().await?);
    let mut t: TvChannel = data::loose(all).map_err(|_| bad("invalid_data"))?;
    (t.id, t.station_id) = (was.id, c.st.id);
    if t.is_enabled && c.st.limits.no_tv {
        return Err(bad("this_station_cannot_have_a_tv"));
    }
    if ![720, 1080].contains(&t.quality) || ![25, 30].contains(&t.frames) {
        return Err(bad("choose_one_of_the_qualities"));
    }
    if !(0..=100).contains(&t.jingle_every) || !(0..=240).contains(&t.ad_every) || !(1..=10).contains(&t.ads_in_a_row) {
        return Err(bad("this_number_is_not_valid"));
    }
    c.app.db.save(&mut t).await?;
    c.engine().sync_tv(false).await;
    c.audit("edit", "tv", t.id, "", Map::new()).await;
    c.json(&t)
}

impl Resource for TvList {
    const PATH: &'static str = "tv/lists";
    const PERM: &'static str = "playlists";
    const CLASS: &'static str = "list_of_the_tv";

    fn name(&self) -> String {
        self.name.clone()
    }

    async fn defaults(_: &Ctx, l: &mut Self) -> Result<(), Fault> {
        (l.is_enabled, l.how) = (true, "in_order".into());
        Ok(())
    }

    async fn check(c: &Ctx, _: Option<&Self>, l: &mut Self) -> Result<(), Fault> {
        l.name = clip(l.name.trim(), 120).into();
        if l.name.is_empty() {
            return Err(bad("give_the_list_a_name"));
        }
        if !["in_order", "from_start", "shuffle"].contains(&&*l.how) {
            return Err(bad("choose_the_order_of_the_videos"));
        }
        check_schedule(&l.schedule)?;
        l.on_time &= !l.schedule.is_empty();
        let sql = "SELECT id FROM tv_videos WHERE station_id = $1 AND kind = 'program' AND id = ANY ($2)";
        let there: Vec<i64> = c.app.db.list(sql, &[&c.st.id, &l.videos]).await?;
        l.videos.retain(|v| there.contains(v));
        Ok(())
    }

    async fn after(c: &Ctx, _: Option<&Self>, _: Option<&Self>) {
        c.engine().sync_tv(false).await;
    }
}

// ---------------------------------------------------------------- videos

async fn videos(c: Ctx) -> Answer {
    let mut l = c.app.db.all::<TvVideo>("WHERE station_id = $1 ORDER BY id DESC", &[&c.st.id]).await?;
    // A video interrupted by ads went on air once.
    let sql = "SELECT video_id, count(*), max(starts_at) FROM tv_airings WHERE station_id = $1 AND first = 0 AND starts_at < now() GROUP BY 1";
    for r in c.app.db.rows(sql, &[&c.st.id]).await? {
        let id: i64 = r.get(0);
        if let Some(v) = l.iter_mut().find(|v| v.id == id) {
            (v.plays, v.last) = (r.get(1), Some(r.get(2)));
        }
    }
    c.json(&l)
}

fn kind(s: &str) -> String {
    KINDS.iter().find(|k| **k == s).unwrap_or(&KINDS[0]).to_string()
}

async fn new_video(c: &Ctx, title: &str, how: &str, source: String) -> Result<TvVideo, Fault> {
    let mut v = TvVideo {
        station_id: c.st.id,
        title: clip(title.trim(), 200).into(),
        kind: kind(how),
        status: "waiting".into(),
        key: radio::token(18),
        source,
        created_at: Time::now(),
        ..Default::default()
    };
    if c.st.limits.no_tv {
        return Err(bad("this_station_cannot_have_a_tv"));
    }
    c.app.db.insert(&mut v).await?;
    Ok(v)
}

async fn add(c: Ctx) -> Answer {
    let name = c.q("name");
    let Some(tmp) = upload::part(&c).await? else { return c.not_done() };
    let size = tokio::fs::metadata(&tmp).await?.len() as i64;
    let done = async {
        if !c.app.fits(&c.st, size).await {
            return Err(bad("no_space_left_the_station_has"));
        }
        let title = Path::new(&name).file_stem().map_or(String::new(), |s| s.to_string_lossy().replace('_', " "));
        let v = new_video(&c, if title.trim().is_empty() { "Video" } else { &title }, &c.q("kind"), String::new()).await?;
        let to = file_of(&c.app, &v, "source");
        tokio::fs::create_dir_all(to.parent().expect("it has a folder")).await?;
        if tokio::fs::rename(&tmp, &to).await.is_err() {
            tokio::fs::copy(&tmp, &to).await?;
        }
        Ok(v)
    }
    .await;
    let _ = tokio::fs::remove_file(&tmp).await;
    let v = done?;
    c.app.prepare_tv(&v);
    c.audit("create", "video_of_the_tv", v.id, &v.title, Map::new()).await;
    c.json(&json!({"done": true, "video": v}))
}

/// Videos that are in the library or next to the recordings, and not on the TV yet.
async fn choices(c: Ctx) -> Answer {
    let sql = "SELECT id, CASE WHEN artist = '' THEN title ELSE artist || ' - ' || title END, length::float8 FROM media
        WHERE storage_id = $1 AND has_video AND NOT EXISTS (SELECT 1 FROM tv_videos v WHERE v.station_id = $2 AND v.source = 'media:' || media.id) ORDER BY 2 LIMIT 500";
    let rows = c.app.db.rows(sql, &[&c.st.media_storage_id, &c.st.id]).await?;
    let media: Vec<Value> = rows.iter().map(|r| json!({"id": r.get::<_, i64>(0), "title": r.get::<_, String>(1), "length": r.get::<_, f64>(2)})).collect();
    let sql = "WHERE station_id = $1 AND video_path <> '' AND NOT EXISTS (SELECT 1 FROM tv_videos v WHERE v.station_id = $1 AND v.source = 'show:' || live_sessions.id) ORDER BY id DESC LIMIT 200";
    let mut shows = vec![];
    for l in c.app.db.all::<LiveSession>(sql, &[&c.st.id]).await? {
        shows.push(json!({"id": l.id, "title": host_of(&c, &l).await?, "at": l.started_at, "size": l.video_size}));
    }
    c.json(&json!({"media": media, "shows": shows}))
}

async fn host_of(c: &Ctx, l: &LiveSession) -> Result<String, Fault> {
    Ok(c.app.db.get::<Streamer>(l.streamer_id).await?.map_or(String::new(), |s| radio::live::dj_name(&s).to_string()))
}

async fn take(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct Ask {
        media: Vec<i64>,
        shows: Vec<i64>,
        kind: String,
    }
    let q: Ask = c.json_in().await?;
    let mut out = vec![];
    for m in c.app.db.all::<Media>("WHERE id = ANY ($1) AND storage_id = $2 AND has_video ORDER BY id", &[&q.media, &c.st.media_storage_id]).await? {
        let title = if m.artist.is_empty() { m.title.clone() } else { format!("{} - {}", m.artist, m.title) };
        out.push(new_video(&c, &title, &q.kind, format!("media:{}", m.id)).await?);
    }
    for l in c.app.db.all::<LiveSession>("WHERE id = ANY ($1) AND station_id = $2 AND video_path <> '' ORDER BY id", &[&q.shows, &c.st.id]).await? {
        let host = host_of(&c, &l).await?;
        let day = l.started_at.at(&c.zone()).strftime("%Y-%m-%d").to_string();
        out.push(new_video(&c, format!("{host} {day}").trim(), &q.kind, format!("show:{}", l.id)).await?);
    }
    if out.is_empty() {
        return Err(bad("there_is_no_video_in_this_file"));
    }
    for v in &out {
        c.app.prepare_tv(v);
        c.audit("create", "video_of_the_tv", v.id, &v.title, Map::new()).await;
    }
    c.json(&out)
}

async fn edit(c: Ctx) -> Answer {
    let was: TvVideo = c.own().await?;
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct Ask {
        title: String,
        kind: String,
        start_date: String,
        end_date: String,
    }
    let q: Ask = c.json_in().await?;
    let mut v = was.clone();
    (v.title, v.kind) = (clip(q.title.trim(), 200).into(), kind(&q.kind));
    (v.start_date, v.end_date) = if v.kind == "ad" { (q.start_date, q.end_date) } else { Default::default() };
    if v.title.is_empty() {
        return Err(bad("give_the_video_a_title"));
    }
    if [&v.start_date, &v.end_date].iter().any(|d| !d.is_empty() && base::schedule::parse_day(d).is_none()) {
        return Err(bad("invalid_date"));
    }
    if !v.start_date.is_empty() && !v.end_date.is_empty() && v.end_date < v.start_date {
        return Err(bad("the_end_of_the_period_comes"));
    }
    c.app.db.update(&mut v, &["title", "kind", "start_date", "end_date"]).await?;
    c.engine().sync_tv(false).await;
    c.audit("edit", "video_of_the_tv", v.id, &v.title, Map::new()).await;
    c.json(&v)
}

async fn again(c: Ctx) -> Answer {
    let mut v: TvVideo = c.own().await?;
    if v.status != "error" && v.source.is_empty() || ["waiting", "working"].contains(&&*v.status) {
        return Err(bad("the_original_of_this_video_is_gone"));
    }
    v.status = "waiting".into();
    c.app.db.update(&mut v, &["status"]).await?;
    c.app.prepare_tv(&v);
    c.json(&v)
}

async fn delete(c: Ctx) -> Answer {
    let v: TvVideo = c.own().await?;
    c.app.delete_tv_video(&v).await?;
    c.audit("delete", "video_of_the_tv", v.id, &v.title, Map::new()).await;
    c.ok()
}

async fn still(c: Ctx) -> Answer {
    let v: TvVideo = c.own().await?;
    send::file(&c.head.headers, &file_of(&c.app, &v, "still.jpg"), "image/jpeg").await
}

/// The small copy, from the beginning to the end.
async fn watch(c: Ctx) -> Answer {
    let v: TvVideo = c.own().await?;
    let p: files::Pieces = serde_json::from_slice(&tokio::fs::read(file_of(&c.app, &v, "pieces.json")).await?)?;
    let mut s = format!("#EXTM3U\n#EXT-X-VERSION:6\n#EXT-X-TARGETDURATION:{}\n#EXT-X-PLAYLIST-TYPE:VOD\n", files::PIECE);
    for (n, sec) in p.seconds.iter().enumerate() {
        s.push_str(&format!("#EXTINF:{sec:.3},\n/hls/{}/tv/{}/{n}-lo.ts\n", c.st.short_name, v.key));
    }
    s.push_str("#EXT-X-ENDLIST\n");
    c.text("application/vnd.apple.mpegurl", s)
}

// ---------------------------------------------------------------- who watches

async fn public(c: Ctx) -> Answer {
    let e = c.engine();
    if !e.public_tv().await {
        return Err(crate::missing());
    }
    let mut on = e.on_tv().await;
    on.guide.truncate(60);
    c.json(&on)
}

fn who(h: &HeaderMap, ip: &str) -> u64 {
    let mut s = DefaultHasher::new();
    (ip, crate::agent_of(h)).hash(&mut s);
    s.finish()
}

impl Server {
    /// What is at /hls/{station}/tv/: the playlists, and the pieces they name.
    pub(crate) async fn tv(&self, h: &HeaderMap, e: &Engine, file: &str, ip: &str) -> Response {
        let st = e.st();
        let mut r = match file {
            "live.m3u8" => e.tv_copies().await.map(|s| send::content(h, s, "application/vnd.apple.mpegurl", None)),
            "hi.m3u8" | "lo.m3u8" => {
                let who = who(h, ip);
                let (n, l) = (e.tv_watching(), &st.limits);
                let most = [(st.max_listeners, n + self.app.hub.count(st.id).total), (l.bandwidth, (n as f64 * EACH).ceil() as i64)];
                if !e.tv_watches(who) && most.iter().any(|(most, have)| *most > 0 && have >= most) {
                    return crate::plain(503, "full");
                }
                e.tv_playlist(&file[..2], who).map(|s| send::content(h, s, "application/vnd.apple.mpegurl", None))
            }
            _ => tv_piece(e, file).await,
        };
        if let Some(r) = &mut r {
            r.headers_mut().insert(ACCESS_CONTROL_ALLOW_ORIGIN, HeaderValue::from_static("*"));
            // A piece never changes.
            let keep = if file.ends_with(".ts") { "public, max-age=86400, immutable" } else { "no-cache" };
            r.headers_mut().insert(CACHE_CONTROL, HeaderValue::from_static(keep));
        }
        r.unwrap_or_else(send::not_found)
    }
}

async fn tv_piece(e: &Engine, file: &str) -> Option<Response> {
    let (key, n) = file.strip_suffix(".ts")?.split_once('/')?;
    let (n, copy) = n.split_once('-')?;
    let (path, at, size) = e.tv_piece(key, n.parse().ok()?, copy == "lo")?;
    let mut f = tokio::fs::File::open(path).await.ok()?;
    f.seek(std::io::SeekFrom::Start(at)).await.ok()?;
    let mut r = Response::new(send::flow(f.take(size)));
    r.headers_mut().insert(CONTENT_TYPE, HeaderValue::from_static("video/mp2t"));
    r.headers_mut().insert(CONTENT_LENGTH, size.into());
    Some(r)
}
