//! The shows: what they are made of, their pages, their recordings and the alerts for whoever follows them.

use crate::crud::{Resource, register};
use crate::integrations::Browser;
use crate::stations::Entry;
use crate::{Answer, Ctx, Fault, Response, Table, bad, full, images, missing, slow};
use base::schedule;
use data::{Episode, LiveSession, PushSub, Show, Time};
use http::header::{CACHE_CONTROL, CONTENT_TYPE, HeaderValue};
use serde::{Deserialize, Serialize};
use serde_json::json;
use std::time::Duration;

#[derive(Clone, PartialEq, Serialize)]
struct When {
    start: Time,
    end: Time,
}

#[derive(Serialize)]
struct Page {
    id: i64,
    name: String,
    text: String,
    hosts: Vec<String>,
    art: String,
    podcast: Option<i64>,
    alerts: bool,
    on_air: bool,
    /// The next seven days.
    times: Vec<When>,
    episodes: i64,
}

async fn page(c: &Ctx, sh: &Show) -> Result<Page, Fault> {
    let (now, zone) = (Time::now(), c.zone());
    let hours = c.app.show_times(sh).await?;
    let mut times: Vec<When> = vec![];
    for (_, o) in schedule::between(&hours, &now.at(&zone), &now.days(7).at(&zone)).into_iter().filter(|(_, o)| !o.point) {
        let t = When { start: o.start, end: o.end };
        if !times.contains(&t) {
            times.push(t);
        }
    }
    let mut episodes = 0;
    if let Some(p) = sh.podcast_id {
        let sql = format!("WHERE podcast_id IN (SELECT id FROM podcasts WHERE id = $1 AND station_id = $2 AND is_enabled) AND {}", radio::podcast::PUBLISHED);
        episodes = c.app.db.count::<Episode>(&sql, &[&p, &sh.station_id]).await?;
    }
    Ok(Page {
        id: sh.id,
        name: sh.name.clone(),
        text: sh.text.clone(),
        hosts: sh.hosts.clone(),
        art: format!("/api/public/{}/shows/{}/art.jpg?v={}", c.st.short_name, sh.id, sh.art_at),
        podcast: sh.podcast_id.filter(|_| episodes > 0),
        alerts: sh.alerts,
        on_air: c.app.engine(sh.station_id).show_on_air(sh).await?,
        times,
        episodes,
    })
}

pub fn routes(r: &mut Table) {
    register::<Show>(r);
    const BASE: &str = "/api/stations/{station}/shows/{id}";
    r.on("GET", &format!("{BASE}/poster"), "station:view", "poster_of_a_show", |c| async move {
        let sh = c.own().await?;
        poster(&c, &sh, &c.lang).await
    });
    r.on("POST", &format!("{BASE}/art"), "station:podcasts", "upload_the_picture_of_the_show", |c| async move {
        let mut sh: Show = c.own().await?;
        c.app.save_image(&c.picture_in().await?, &c.app.show_art(sh.id), 1600).await?;
        sh.art_at = Time::now().unix();
        c.app.db.update(&mut sh, &["art_at"]).await?;
        c.new_picture("show", sh.id, &sh.name, true).await;
        c.ok()
    });
    r.on("GET", &format!("{BASE}/recordings"), "station:podcasts", "recordings_of_a_show", recordings);
    r.on("POST", &format!("{BASE}/recordings/{{recording}}"), "station:podcasts", "publish_a_recording_as_an_episode", publish);
    // For everybody.
    r.public("GET", "/shows/{id}/poster.jpg", "poster_of_a_show", true, |c| async move {
        let sh = open(&c).await?;
        poster(&c, &sh, &c.app.settings().locale).await
    });
    r.public("GET", "/shows", "the_shows_of_the_station", false, list);
    r.public("GET", "/shows/{id}", "a_show_with_its_times", false, |c| async move {
        let sh = open(&c).await?;
        c.json(&page(&c, &sh).await?)
    });
    r.public("GET", "/shows/{id}/art.jpg", "picture_of_a_show", true, picture);
    r.public("GET", "/alerts", "the_key_for_the_alerts", false, |c| async move { c.json(&json!({"key": c.app.push_key().await?})) });
    r.public("POST", "/alerts", "follow_a_show_or_stop", false, follow);
}

/// Those of the station, among some.
async fn mine(c: &Ctx, table: &str, ids: &[i64]) -> Result<Vec<i64>, Fault> {
    Ok(c.app.db.list(&format!("SELECT id FROM {table} WHERE station_id = $1 AND id = ANY ($2) ORDER BY id"), &[&c.st.id, &ids]).await?)
}

impl Resource for Show {
    const PATH: &'static str = "shows";
    const PERM: &'static str = "podcasts";
    const CLASS: &'static str = "show";

    fn name(&self) -> String {
        self.name.clone()
    }

    async fn defaults(_: &Ctx, m: &mut Self) -> Result<(), Fault> {
        (m.is_enabled, m.alerts, m.created_at) = (true, true, Time::now());
        Ok(())
    }

    async fn check(c: &Ctx, old: Option<&Self>, m: &mut Self) -> Result<(), Fault> {
        m.name = m.name.trim().into();
        if m.name.is_empty() || m.name.chars().count() > 120 {
            return Err(bad("give_the_show_a_name"));
        }
        m.text = m.text.trim().into();
        if m.text.chars().count() > 5000 {
            return Err(bad("the_text_is_too_long"));
        }
        let mut hosts: Vec<String> = vec![];
        for h in m.hosts.iter().map(|h| h.trim()).filter(|h| !h.is_empty()) {
            if hosts.len() < 20 && !hosts.iter().any(|x| x == h) {
                hosts.push(h.into());
            }
        }
        m.hosts = hosts;
        m.announce = m.announce.clamp(-1, 7 * 24 * 60);
        (m.playlists, m.streamers) = (mine(c, "playlists", &m.playlists).await?, mine(c, "streamers", &m.streamers).await?);
        if let Some(p) = m.podcast_id
            && mine(c, "podcasts", &[p]).await?.is_empty()
        {
            m.podcast_id = None;
        }
        if let Some(old) = old {
            (m.art_at, m.announced_for) = (old.art_at, old.announced_for);
        }
        Ok(())
    }

    async fn after(c: &Ctx, old: Option<&Self>, m: Option<&Self>) {
        if let (Some(old), None) = (old, m) {
            let _ = c.app.drop_show(old).await;
        }
    }

    async fn show(c: &Ctx, l: &mut [Self]) -> Result<(), Fault> {
        for m in l {
            let v = page(c, m).await?;
            (m.art, m.times, m.next) = (v.art, v.times.len() as i64, v.times.first().map(|t| t.start));
            m.followers = c.app.db.count::<PushSub>("WHERE station_id = $1 AND shows @> to_jsonb($2::int8)", &[&c.st.id, &m.id]).await?;
        }
        Ok(())
    }
}

#[derive(Serialize)]
struct Recording {
    id: i64,
    start: Time,
    end: Option<Time>,
    host: String,
    size: i64,
    episode: Option<i64>,
}

async fn recordings(c: Ctx) -> Answer {
    let sh: Show = c.own().await?;
    let sql = "SELECT l.id, l.started_at, l.ended_at, coalesce(nullif(s.display_name, ''), s.username), l.recording_size, e.id
        FROM live_sessions l JOIN streamers s ON s.id = l.streamer_id LEFT JOIN episodes e ON e.id = l.episode_id
        WHERE l.station_id = $1 AND l.streamer_id = ANY ($2) AND l.recording_path <> '' ORDER BY l.started_at DESC LIMIT 100";
    let l = c.app.db.rows(sql, &[&c.st.id, &sh.streamers]).await?;
    let l = l.iter().map(|r| Recording { id: r.get(0), start: r.get(1), end: r.get(2), host: r.get(3), size: r.get(4), episode: r.get(5) });
    c.json(&l.collect::<Vec<_>>())
}

async fn publish(c: Ctx) -> Answer {
    let mut sh: Show = c.own().await?;
    let sql = "WHERE station_id = $1 AND streamer_id = ANY ($2) AND id = $3";
    let mut l: LiveSession = c.app.db.one(sql, &[&c.st.id, &sh.streamers, &c.id("recording")]).await?.ok_or_else(missing)?;
    if let Some(e) = l.episode_id
        && c.app.db.get::<Episode>(e).await?.is_some()
    {
        return Err(bad("this_recording_is_already_an_episode"));
    }
    let e = c.app.show_episode(&mut sh, &mut l).await?;
    c.audit("create", "episode", e.id, &e.title, Default::default()).await;
    c.json(&json!({"podcast": sh.podcast_id, "episode": e.id}))
}

async fn poster(c: &Ctx, sh: &Show, lang: &str) -> Answer {
    let b = c.app.show_poster(sh, &c.q("shape"), lang).await?;
    let mut r = Response::new(full(b.to_vec()));
    r.headers_mut().insert(CONTENT_TYPE, HeaderValue::from_static("image/jpeg"));
    r.headers_mut().insert(CACHE_CONTROL, HeaderValue::from_static("max-age=60"));
    Ok(r)
}

/// A show that everybody can see.
async fn open(c: &Ctx) -> Result<Show, Fault> {
    c.app.db.one("WHERE station_id = $1 AND is_enabled AND id = $2", &[&c.st.id, &c.id("id")]).await?.ok_or_else(missing)
}

async fn list(c: Ctx) -> Answer {
    let mut out = vec![];
    for sh in c.app.db.all::<Show>("WHERE station_id = $1 AND is_enabled ORDER BY lower(name), id", &[&c.st.id]).await? {
        out.push(page(&c, &sh).await?);
    }
    // First the one on air, then the next ones.
    let far = Time::now().days(365);
    out.sort_by_key(|v| if v.on_air { Time::default() } else { v.times.first().map_or(far, |t| t.start) });
    c.json(&out)
}

async fn picture(c: Ctx) -> Answer {
    if let Ok(sh) = open(&c).await {
        if sh.art_at > 0
            && let Some(r) = images::image(&c, &c.app.show_art(sh.id)).await
        {
            return Ok(r);
        }
        // The photo of its DJ is better than nothing.
        for id in sh.streamers {
            if let Some(r) = images::image(&c, &c.app.path("art/streamer").join(format!("{id}.jpg"))).await {
                return Ok(r);
            }
        }
    }
    images::default(&c).await
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Follow {
    #[serde(flatten)]
    from: Browser,
    show: i64,
    event: i64,
    on: bool,
}

async fn can_follow(c: &Ctx, show: i64, event: i64) -> Result<bool, Fault> {
    if event == 0 {
        return Ok(c.app.db.count::<Show>("WHERE station_id = $1 AND is_enabled AND alerts AND id = $2", &[&c.st.id, &show]).await? > 0);
    }
    Ok(crate::nights::public_event(&c.app, c.st.id, event).await?.is_some_and(|v| v.can_remind(Time::now())))
}

/// The browser hands over the address where it receives alerts. Without a show or an event it only asks which ones it follows.
async fn follow(c: Ctx) -> Answer {
    if !c.s.limit.allow(&format!("alerts|{}", c.net()), 60, Duration::from_secs(600)) {
        return Err(slow());
    }
    let i: Follow = c.json_in().await?;
    i.from.check()?;
    let db = &c.app.db;
    let mut sub: PushSub = db.one("WHERE station_id = $1 AND endpoint = $2", &[&c.st.id, &i.from.endpoint]).await?.unwrap_or_default();
    if i.show != 0 || i.event != 0 {
        if i.on && !can_follow(&c, i.show, i.event).await? {
            return Err(missing());
        }
        let (list, id) = if i.event != 0 { (&mut sub.events, i.event) } else { (&mut sub.shows, i.show) };
        list.retain(|x| *x != id);
        if i.on {
            list.push(id);
        }
        (sub.station_id, sub.endpoint, sub.key, sub.auth, sub.locale) = (c.st.id, i.from.endpoint, i.from.keys.p256dh, i.from.keys.auth, c.lang.clone());
        if sub.created_at.is_zero() {
            sub.created_at = Time::now();
            // Every one of them is a message to send.
            if db.count::<PushSub>("WHERE station_id = $1", &[&c.st.id]).await? >= 20000 {
                return Err(slow());
            }
        }
        if !sub.shows.is_empty() || !sub.events.is_empty() {
            db.save(&mut sub).await?;
        } else if sub.id != 0 {
            db.delete::<PushSub>(sub.id).await?; // nothing left to say: the address is forgotten
        }
    }
    c.json(&json!({"shows": sub.shows, "events": sub.events}))
}

/// Gives the public schedule the name of the shows, in place of the one of a playlist or of a DJ.
pub async fn named(c: &Ctx, mut l: Vec<Entry>) -> Result<Vec<Entry>, Fault> {
    let shows = c.app.db.all::<Show>("WHERE station_id = $1 AND is_enabled ORDER BY id", &[&c.st.id]).await?;
    for x in &mut l {
        let of = |sh: &&Show| x.kind == "playlist" && sh.playlists.contains(&x.id) || x.kind == "streamer" && sh.streamers.contains(&x.id);
        if let Some(sh) = shows.iter().find(of) {
            (x.show, x.title) = (sh.id, sh.name.clone());
        }
    }
    Ok(l)
}
