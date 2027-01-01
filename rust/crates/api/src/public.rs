//! What anybody can see of a station, and do.

use crate::events::{Hello, tell};
use crate::{Answer, Ctx, Fault, Response, Server, Table, full, images, missing, themes};
use base::{Time, schedule};
use data::Station;
use http::header::{ACCESS_CONTROL_ALLOW_ORIGIN, CACHE_CONTROL, CONTENT_TYPE, HeaderValue};
use radio::{can_station, either};
use serde_json::{Map, Value, json};
use std::sync::Arc;

impl Table {
    /// Adds a public endpoint of a station. `open`: always available. The others need the public page to be on.
    pub fn public<F, R>(&mut self, method: &'static str, sub: &str, summary: &str, open: bool, h: F)
    where
        F: Fn(Ctx) -> R + Send + Sync + 'static,
        R: Future<Output = Answer> + Send + 'static,
    {
        let h = Arc::new(h);
        self.on(method, &format!("/api/public/{{station}}{sub}"), "public", summary, move |c| {
            let h = h.clone();
            async move {
                if !open && !c.st.enable_public_page && !c.user.as_ref().is_some_and(|u| can_station(u, c.st.id, "view")) {
                    return Err(missing());
                }
                let mut r = h(c).await?;
                r.headers_mut().insert(ACCESS_CONTROL_ALLOW_ORIGIN, HeaderValue::from_static("*"));
                Ok(r)
            }
        });
    }
}

pub fn routes(r: &mut Table) {
    r.on("GET", "/api/public/stations", "public", "all_stations_with_whats_on_air", stations);
    r.public("GET", "", "station_page", false, |c| async move { c.json(&station_page(&c.s, &c.st).await?) });
    r.public("GET", "/recommended", "other_stations_suggested_on_the_page", false, recommended);
    r.public("GET", "/nowplaying", "whats_on_air", true, |c| async move { c.json(&c.engine().now_playing().await) });
    r.public("GET", "/nowplaying.txt", "title_on_air_as_plain_text", true, title);
    r.public("GET", "/events", "whats_on_air_in_real_time", true, events);
    r.public("GET", "/art/{id}", "cover_of_a_track", true, images::song);
    r.public("GET", "/branding/{kind}", "logo_background_or_default_cover", true, images::brand);
    r.public("GET", "/picture/{id}", "picture_of_a_theme", true, images::picture);
    r.public("GET", "/streamer-art/{id}", "dj_photo", true, images::streamer);
    r.public("GET", "/manifest.webmanifest", "manifest_to_install_the_page", true, manifest);
    r.public("GET", "/schedule", "schedule_for_the_week", false, |c| async move {
        let zone = c.zone();
        let today = Time::now().at(&zone).date();
        let day = |n: i64| schedule::moment(today.checked_add(jiff::Span::new().days(n)).unwrap_or(today), 0, &zone);
        let l = crate::stations::calendar(&c, day(0), day(7), false).await?;
        c.json(&crate::shows::named(&c, l).await?)
    });
    r.public("GET", "/next-vote", "the_vote_for_the_next_track", true, |c| async move { c.json(&c.engine().next_vote()) });
    r.public("GET", "/past", "tracks_you_can_go_back_to", true, |c| async move { c.json(&*c.engine().past_songs().await) });
}

pub fn branding(st: &Station) -> Value {
    let b = &st.branding;
    let img = |kind: &str, v: &str| if v.is_empty() { String::new() } else { format!("/api/public/{}/branding/{kind}?v={v}", st.short_name) };
    json!({"accent": either(&b.accent, "#e4572e"), "logo": img("logo", &b.logo), "background": img("background", &b.background), "tagline": b.tagline,
        "contacts": b.contacts, "privacy": b.privacy, "instagram": b.instagram, "facebook": b.facebook, "whatsapp": b.whatsapp,
        "offline_message": b.offline_message, "css": b.public_css, "js": b.public_js})
}

async fn stations(c: Ctx) -> Answer {
    // The main station comes first.
    let l = c.app.db.all::<Station>("WHERE is_enabled AND enable_public_page ORDER BY id = $1 DESC, name", &[&c.app.settings().main_station_id]).await?;
    let mut out = vec![];
    for st in l {
        out.push(json!({"nowplaying": c.app.engine(st.id).now_playing().await, "branding": branding(&st)}));
    }
    c.add(ACCESS_CONTROL_ALLOW_ORIGIN, "*");
    c.json(&out)
}

/// What the page of a station needs to begin.
pub async fn station_page(s: &Server, st: &Station) -> Result<Value, Fault> {
    let (a, e) = (&s.app, s.app.engine(st.id));
    let sql = "SELECT (SELECT count(*) FROM shows WHERE station_id = $1 AND is_enabled), (SELECT count(*) FROM podcasts WHERE station_id = $1 AND is_enabled),
        (SELECT count(*) FROM events WHERE station_id = $1 AND is_enabled AND ends_at > now())";
    let r = a.db.rows(sql, &[&st.id]).await?;
    let (shows, podcasts, events): (i64, i64, i64) = (r[0].get(0), r[0].get(1), r[0].get(2));
    let mut replay = false;
    if st.enable_on_demand {
        let sql = format!("SELECT EXISTS (SELECT 1 FROM media WHERE storage_id = $2 AND {})", radio::now::REPLAYABLE);
        replay = a.db.value(&sql, &[&st.id, &st.media_storage_id]).await?;
    }
    let app: Option<i64> = a.db.value("SELECT code FROM station_apps WHERE station_id = $1 AND is_enabled", &[&st.id]).await?;
    Ok(json!({"standby": a.standby_address().await, "nowplaying": e.now_playing().await, "branding": branding(st), "theme": themes::public(&st.branding),
        "votes": st.enable_votes, "hearts": st.enable_hearts, "room": st.room.enabled, "events": events, "messages": st.enable_messages, "voice_messages": st.enable_messages && st.enable_voice_messages,
        "next_vote": st.next_vote.enabled, "auditions": e.auditions().await?, "dedications": st.dedications, "chart": st.chart.enabled, "days": !st.hide_days && st.history_items > 0,
        "requests": st.enable_requests, "on_demand": replay, "on_demand_download": st.enable_on_demand_download, "podcasts": podcasts, "shows": shows,
        "tv": e.public_tv().await, "app": app, "djs": st.enable_streamers, "synthetic": e.synthetic().await, "recommends": st.recommend.enabled || st.recommend.main_link}))
}

async fn title(c: Ctx) -> Answer {
    let np = c.engine().now_playing().await;
    let mut r = Response::new(full(np.now.as_ref().map(|n| n.text.clone()).unwrap_or_default()));
    r.headers_mut().insert(CONTENT_TYPE, HeaderValue::from_static("text/plain; charset=utf-8"));
    r.headers_mut().insert(CACHE_CONTROL, HeaderValue::from_static("no-store"));
    Ok(r)
}

async fn events(c: Ctx) -> Answer {
    let (e, mut h) = (c.engine(), Hello::default());
    h.say("nowplaying", &e.now_playing().await);
    if let Some(b) = e.next_vote() {
        h.say("next-vote", &b);
    }
    if let Some(q) = e.public_quiz().await {
        h.say("quiz", &q);
    }
    if let Some(g) = e.public_goal().await {
        h.say("goal", &g);
    }
    tell(&c, c.st.id, |n| n.public, h)
}

async fn recommended(c: Ctx) -> Answer {
    let r = &c.st.recommend;
    let mut main = Value::Null;
    if let Some(m) = c.s.main_station().filter(|m| r.main_link && m.id != c.st.id) {
        main = json!({"name": m.name, "short_name": m.short_name});
    }
    c.json(&json!({"title": r.title, "place": either(&r.place, "bottom"), "style": either(&r.style, "cards"), "show_song": r.show_song, "stations": suggested(&c).await, "main": main}))
}

/// The stations to suggest right now: only those with an open page, and only at the chosen times, in the time zone of the station that
/// suggests them.
async fn suggested(c: &Ctx) -> Vec<Value> {
    let mut out = vec![];
    let r = &c.st.recommend;
    if !r.enabled {
        return out;
    }
    let now = Time::now().at(&c.zone());
    for x in &r.stations {
        let Some(st) = c.s.public_station(x.station_id).filter(|s| s.id != c.st.id) else { continue };
        if !x.slots.is_empty() && !schedule::active(&x.slots, &now) {
            continue;
        }
        let np = c.app.engine(st.id).now_playing().await;
        if x.when == "on_air" && !np.online || x.when == "live" && !np.live.active {
            continue;
        }
        out.push(json!({"nowplaying": np, "branding": branding(&st), "text": x.text}));
    }
    out
}

async fn manifest(c: Ctx) -> Answer {
    let st = &c.st;
    let logo = &st.branding.logo;
    let icon = format!("/api/public/{}/branding/logo?v={logo}", st.short_name);
    let kind = if logo.is_empty() { "image/svg+xml" } else { "image/png" };
    let home = format!("/{}", st.short_name);
    let v = if !c.q("dj").is_empty() {
        let at = format!("{home}/dj"); // the studio of its DJs: an app of its own
        app(&format!("DJ {}", st.name), &at, &at, &icon, kind, st)
    } else if let Some(id) = c.q("show").parse::<i32>().ok().filter(|i| *i > 0) {
        app(&st.name, &format!("{home}/show/{id}"), &home, &icon, kind, st) // installed from the page of a show, to get its alerts on iPhone
    } else {
        app(&st.name, &home, &home, &icon, kind, st)
    };
    let mut r = c.json(&v)?;
    r.headers_mut().insert(CONTENT_TYPE, HeaderValue::from_static("application/manifest+json"));
    Ok(r)
}

/// Describes a page that can be installed. `base` is what makes it different from the others, and where it ends.
pub fn app(name: &str, start: &str, base: &str, icon: &str, kind: &str, st: &Station) -> Map<String, Value> {
    let v = json!({"name": name, "short_name": name, "id": base, "start_url": start, "scope": base, "display": "standalone", "background_color": "#ffffff",
        "theme_color": either(&st.branding.accent, "#e4572e"), "icons": [{"src": icon, "sizes": "any", "type": kind, "purpose": "any"}]});
    match v {
        Value::Object(m) => m,
        _ => Map::new(),
    }
}
