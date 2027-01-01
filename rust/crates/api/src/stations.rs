//! The stations: list, profile, pictures and the calendar.

use crate::crud::check_schedule;
use crate::ctx::{diff, patch, to_map};
use crate::{Answer, Ctx, Fault, Table, bad, missing, themes};
use base::i18n::t;
use base::note;
use base::schedule::between;
use base::time::OnWall;
use data::{Branding, BroadcastConfig, Playlist, STORE_MEDIA, ScheduleItem, Station, Streamer, TakenShow, Time, User};
use radio::{BRANDS, Engine, Noted, can_global, can_station, is_super, one_line, token};
use serde::{Deserialize, Serialize};
use serde_json::{Map, Value, json};
use std::collections::HashSet;
use std::sync::Arc;

pub fn routes(r: &mut Table) {
    const STATION: &str = "/api/stations/{station}";
    let at = |s: &str| format!("{STATION}{s}");
    r.on("GET", "/api/stations", "user", "stations_you_can_access", list);
    r.on("POST", "/api/stations", "global:stations", "create_a_station", create);
    r.on("POST", &at("/clone"), "global:stations", "duplicate_a_station", clone);
    r.on("DELETE", STATION, "global:stations", "delete_a_station", delete);
    r.on("GET", STATION, "station:view", "station_profile", |c| async move { c.json(&view(c.me(), &c.st, &c.app.engine(c.st.id))) });
    r.on("PUT", STATION, "station:profile", "edit_the_station", edit);
    r.on("POST", &at("/branding/{kind}"), "station:profile", "upload_a_logo_background_or_default", upload_brand);
    r.on("DELETE", &at("/branding/{kind}"), "station:profile", "remove_an_image", remove_brand);
    r.on("POST", &at("/pictures"), "station:profile", "upload_a_picture_for_a_theme", upload_picture);
    r.on("GET", &at("/limits"), "station:profile", "what_the_station_takes_and_may_take", |c| async move {
        let now = c.app.engine(c.st.id).taken().await?;
        let cert = if c.st.domain.is_empty() { None } else { c.app.cert_of(&c.st.domain) };
        c.json(&json!({"now": now, "max_listeners": c.st.max_listeners, "limits": c.st.limits, "cert": cert.as_deref(), "cores": radio::cores(), "most_memory": c.cfg().station_memory, "own_https": !c.app.settings().https_domain.is_empty()}))
    });
    r.on("POST", &at("/give"), "global:users", "give_the_station_to_somebody", crate::users::give);
    r.on("GET", &at("/calendar"), "station:view", "schedule_for_a_range_of_dates", station_calendar);
}

/// A station as somebody sees it in the management area.
pub fn view(u: &User, st: &Station, e: &Arc<Engine>) -> Station {
    let mut s = Station { is_running: e.running(), needs_restart: false, asks_guests: st.consent.since.is_some(), ..st.clone() };
    if !can_station(u, st.id, "profile") {
        // The code can have passwords in it.
        let b = &mut s.broadcast;
        for x in [&mut b.stereo_tool_key, &mut b.custom_top, &mut b.custom_before_fade, &mut b.custom_before_live, &mut b.custom_before_output, &mut b.custom_bottom] {
            x.clear();
        }
    }
    s
}

/// MB: with less, a station with a few addresses would not even start.
const LEAST_MEMORY: i64 = 256;

fn one_of(s: &str, l: &[&str]) -> bool {
    l.contains(&s)
}

fn check_recommend(st: &mut Station) -> Result<(), Fault> {
    let wrong = || bad("invalid_layout_of_the_recommended_stations");
    let r = &mut st.recommend;
    if !one_of(&r.place, &["", "bottom", "top"]) || !one_of(&r.style, &["", "cards", "list", "banner"]) {
        return Err(wrong());
    }
    let mut seen = HashSet::from([0, st.id]);
    r.stations.retain(|x| seen.insert(x.station_id));
    for x in &r.stations {
        if !one_of(&x.when, &["", "always", "on_air", "live"]) {
            return Err(wrong());
        }
        check_schedule(&x.slots)?;
    }
    Ok(())
}

/// Keeps the settings of a station within what works. What runs as code, on the server or in the browser of whoever listens, is only for
/// administrators: for everyone else it stays as it was.
fn check(c: &Ctx, old: &Station, st: &mut Station) -> Result<(), Fault> {
    if !is_super(c.me()) {
        let o = old.broadcast.clone();
        let n = std::mem::take(&mut st.broadcast);
        st.broadcast = BroadcastConfig {
            custom_top: o.custom_top,
            custom_before_fade: o.custom_before_fade,
            custom_before_live: o.custom_before_live,
            custom_before_output: o.custom_before_output,
            custom_bottom: o.custom_bottom,
            stereo_tool_library: o.stereo_tool_library,
            stereo_tool_preset: o.stereo_tool_preset,
            stereo_tool_key: o.stereo_tool_key,
            ..n
        };
        st.branding.public_js = old.branding.public_js.clone();
    }
    st.name = one_line(&st.name);
    let (b, was) = (&mut st.branding, &old.branding);
    (b.default_art, b.background, b.logo) = (was.default_art.clone(), was.background.clone(), was.logo.clone()); // these change with the files
    if !b.accent.is_empty() && !crate::rules::is_color(&b.accent) {
        return Err(bad("the_color_must"));
    }
    check_recommend(st)?;
    themes::check(&mut st.branding)?;
    let b = &mut st.broadcast;
    if !one_of(&b.clean_recordings, &["copy", "use"]) {
        b.clean_recordings.clear();
    }
    if !one_of(&b.crossfade_type, &["none", "normal", "smart"])
        || !one_of(&b.processing, &["none", "soft", "radio", "voice", "ear", "stereotool"])
        || !one_of(&b.hls_sound, &["", "plain", "ear"])
    {
        return Err(bad("invalid_audio_setting"));
    }
    b.ear.kept();
    b.hls_ear.kept();
    (b.crossfade_seconds, b.queue_length) = (b.crossfade_seconds.clamp(0.0, 15.0), b.queue_length.clamp(1, 25));
    (b.dj_buffer, b.listen_buffer) = (b.dj_buffer.clamp(0.5, 30.0), b.listen_buffer.clamp(0.5, 10.0));
    b.loudness_target = b.loudness_target.clamp(-30.0, -8.0);
    (b.hls_segment, b.hls_segments) = (b.hls_segment.clamp(2.0, 10.0), b.hls_segments.clamp(3, 20));
    if b.after_live != "next" {
        b.after_live.clear();
    }
    (b.silence_seconds, b.dj_timeout) = (b.silence_seconds.clamp(0.0, 600.0), b.dj_timeout.clamp(5, 300));
    (st.back_minutes, st.history_items) = (st.back_minutes.clamp(0, 60), st.history_items.clamp(0, 50));
    Ok(())
}

/// Keeps the limits within what makes sense, and refuses a domain that somebody else has.
async fn check_fence(c: &Ctx, st: &mut Station) -> Result<(), Fault> {
    let l = &mut st.limits;
    l.space_gb = if l.space_gb.is_finite() { l.space_gb.clamp(0.0, 1e6) } else { 0.0 };
    (l.bandwidth, l.mounts, l.cores) = (l.bandwidth.clamp(0, 100_000), l.mounts.clamp(0, 100), l.cores.clamp(0, 1024));
    l.bitrate = if l.bitrate > 0 { l.bitrate.clamp(32, 320) } else { 0 };
    l.memory = if l.memory > 0 { l.memory.clamp(LEAST_MEMORY, 1 << 20) } else { 0 };
    st.max_listeners = st.max_listeners.max(0);
    st.domain = st.domain.trim().trim_end_matches('.').to_lowercase();
    if st.domain.is_empty() {
        return Ok(());
    }
    if !crate::settings::is_domain(&st.domain) {
        return Err(bad("only_write_the_domain_for_example"));
    }
    let s = c.app.settings();
    let main = url::Url::parse(&s.base_url).ok().and_then(|u| u.host_str().map(str::to_string));
    if st.domain == s.https_domain || Some(&st.domain) == main.as_ref() || c.app.db.count::<Station>("WHERE domain = $1 AND id <> $2", &[&st.domain, &st.id]).await? > 0 {
        return Err(bad("this_domain_is_already_in_use"));
    }
    Ok(())
}

async fn list(c: Ctx) -> Answer {
    let mut out = vec![];
    for st in c.app.db.all::<Station>("ORDER BY name", &[]).await? {
        if can_station(c.me(), st.id, "view") {
            let e = c.app.engine(st.id);
            let mut m = to_map(&view(c.me(), &st, &e));
            m.insert("nowplaying".into(), serde_json::to_value(e.now_playing().await)?);
            out.push(m);
        }
    }
    c.json(&out)
}

async fn create(c: Ctx) -> Answer {
    let mut st = Station {
        is_enabled: true,
        enable_public_page: true,
        enable_streamers: true,
        enable_hls: true,
        request_threshold: 15,
        history_items: 5,
        disconnect_ban: 60,
        branding: Branding { accent: "#e4572e".into(), ..Default::default() },
        broadcast: BroadcastConfig::standard(),
        ..Default::default()
    };
    patch(&mut st, c.change().await?)?;
    if st.name.trim().is_empty() {
        return Err(bad("give_the_station_a_name"));
    }
    check(&c, &Station::default(), &mut st)?;
    check_fence(&c, &mut st).await?;
    if !store(&c, st.media_storage_id, STORE_MEDIA).await? {
        st.media_storage_id = 0;
    }
    (st.recordings_storage_id, st.podcasts_storage_id) = (0, 0);
    c.app.create_station(&mut st).await?;
    c.audit("create", "station", st.id, &st.name, Map::new()).await;
    c.app.engine(st.id).start().await.noted("a new station");
    c.json(&st)
}

/// Whether a storage can be used for something: it is there, and it is not the copy of another.
pub async fn store(c: &Ctx, id: i64, kind: &str) -> Result<bool, Fault> {
    let sql = "SELECT count(*) FROM storage_locations l WHERE type = $1 AND id = $2 AND NOT EXISTS
		(SELECT 1 FROM storage_locations o WHERE o.mirror_id = l.id OR o.move_to = l.id)";
    Ok(id != 0 && c.app.db.value::<i64>(sql, &[&kind, &id]).await? > 0)
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Copy {
    name: String,
    short_name: String,
    parts: Map<String, Value>,
}

async fn clone(c: Ctx) -> Answer {
    let q: Copy = c.json_in().await?;
    if q.name.trim().is_empty() {
        return Err(bad("give_the_new_station_a_name"));
    }
    let parts = q.parts.into_iter().filter(|(_, v)| *v == Value::Bool(true)).map(|(k, _)| k).collect();
    let n = c.app.clone_station(c.st.id, &q.name, &q.short_name, &parts).await?;
    let what = note("name_copy_of_original", &[("name", &n.name), ("original", &c.st.name)]);
    c.audit("create", "station", n.id, &what, Map::new()).await;
    c.json(&n)
}

async fn delete(c: Ctx) -> Answer {
    if c.q("confirm") != c.st.short_name {
        return Err(bad("to_confirm_type_the_stations_short"));
    }
    c.app.delete_station(c.st.id, c.q("files") == "1").await?;
    c.audit("delete", "station", c.st.id, &c.st.name, Map::new()).await;
    c.ok()
}

async fn edit(c: Ctx) -> Answer {
    let old = &*c.st;
    let (mut st, before) = (old.clone(), to_map(old));
    patch(&mut st, c.change().await?)?;
    st.id = old.id;
    let admin = can_global(c.me(), "stations");
    if !admin {
        // Whoever manages only the profile cannot move the station.
        (st.is_enabled, st.short_name, st.max_listeners) = (old.is_enabled, old.short_name.clone(), old.max_listeners);
        (st.limits, st.domain) = (old.limits.clone(), old.domain.clone());
        (st.media_storage_id, st.recordings_storage_id, st.podcasts_storage_id) = (old.media_storage_id, old.recordings_storage_id, old.podcasts_storage_id);
    }
    if st.name.trim().is_empty() {
        return Err(bad("the_name_cant_be_empty"));
    }
    radio::valid_short_name(&st.short_name)?;
    if jiff::tz::TimeZone::get(&st.timezone).is_err() {
        return Err(bad("unknown_time_zone"));
    }
    check(&c, old, &mut st)?;
    if admin {
        check_fence(&c, &mut st).await?;
    }
    radio::voice::check_host(&mut st.host)?;
    radio::check_chart(&mut st.chart, &old.chart);
    st.pronunciations = radio::voice::check_pronunciations(&st.pronunciations);
    radio::next_vote::check_next_vote(&mut st.next_vote);
    if st.next_vote.playlist_id > 0 && c.app.db.count::<Playlist>("WHERE station_id = $1 AND id = $2", &[&st.id, &st.next_vote.playlist_id]).await? == 0 {
        st.next_vote.playlist_id = 0;
    }
    if admin && st.media_storage_id != old.media_storage_id && !store(&c, st.media_storage_id, STORE_MEDIA).await? {
        return Err(bad("invalid_music_storage"));
    }
    c.app.db.save(&mut st).await?;
    if old.short_name != st.short_name {
        c.app.rename_branding(old, &st).await;
    }
    c.audit("update", "station", st.id, &st.name, diff(&before, &to_map(&st))).await;
    let e = c.app.engine(st.id);
    e.reload().await?;
    if old.timezone != st.timezone {
        c.app.move_event_slots(st.id).await.noted("the times of the DJs in the new time zone");
    }
    match (old.is_enabled, st.is_enabled) {
        (true, false) => {
            let e = e.clone();
            tokio::spawn(async move { e.stop().await });
        }
        (false, true) => drop(e.start().await.noted("the station")),
        _ => {}
    }
    e.mark_dirty().await;
    if st.host.enabled && (!old.host.enabled || old.host.voice != st.host.voice) {
        let e = e.clone();
        tokio::spawn(async move { e.wake_host().await });
    }
    c.json(&view(c.me(), &st, &e))
}

/// The largest side of each image of a station.
fn brand(c: &Ctx) -> Result<(&'static str, u32), Fault> {
    let k = BRANDS.iter().find(|k| **k == c.piece("kind")).ok_or_else(missing)?;
    Ok((
        *k,
        if *k == "background" {
            2400
        } else if *k == "logo" {
            600
        } else if *k == "app_icon" {
            1024
        } else {
            1200
        },
    ))
}

async fn upload_brand(c: Ctx) -> Answer {
    let (kind, size) = brand(&c)?;
    c.app.save_image(&c.picture_in().await?, &c.app.brand_path(&c.st, kind), size).await?;
    set_brand(&c, kind, Time::now().unix().to_string()).await
}

async fn remove_brand(c: Ctx) -> Answer {
    let (kind, _) = brand(&c)?;
    c.app.discard_local(&c.app.brand_path(&c.st, kind)).await;
    set_brand(&c, kind, String::new()).await
}

async fn set_brand(c: &Ctx, kind: &str, v: String) -> Answer {
    let mut st = (*c.st).clone();
    let b = &mut st.branding;
    let there = !v.is_empty();
    match kind {
        "default_art" => b.default_art = v,
        "background" => b.background = v,
        "app_icon" => b.app_icon = v,
        _ => b.logo = v,
    }
    c.app.db.update(&mut st, &["branding"]).await?;
    c.new_picture("station", st.id, &st.name, there).await;
    c.app.engine(st.id).reload().await?;
    c.json(&st.branding)
}

async fn upload_picture(c: Ctx) -> Answer {
    let id = token(8);
    c.app.save_image(&c.picture_in().await?, &c.app.picture_path(c.st.id, &id), 1600).await?;
    c.app.clean_pictures(&c.st);
    c.json(&json!({"id": id}))
}

async fn station_calendar(c: Ctx) -> Answer {
    let (from, to) = c.range(7);
    c.json(&calendar(&c, from, to.min(from.days(45)), true).await?)
}

/// Something in the calendar.
#[derive(Clone, Debug, Default, Serialize)]
pub struct Entry {
    /// playlist, streamer, shared, event
    pub kind: &'static str,
    pub id: i64,
    pub item_id: i64,
    pub title: String,
    pub color: String,
    pub start: OnWall,
    pub end: OnWall,
    pub point: bool,
    pub enabled: bool,
    pub loop_once: bool,
    /// The show with a page of its own.
    #[serde(skip_serializing_if = "is_zero")]
    pub show: i64,
}

fn is_zero(n: &i64) -> bool {
    *n == 0
}

/// Without `all`, only what the public sees: real shows, not jingles and technical interruptions.
pub async fn calendar(c: &Ctx, from: Time, to: Time, all: bool) -> Result<Vec<Entry>, Fault> {
    let (db, zone, id) = (&c.app.db, c.zone(), c.st.id);
    let (a, b) = (from.at(&zone), to.at(&zone));
    let wall = |t: Time| OnWall(t, zone.clone());
    let only = if all { "" } else { "AND is_enabled AND NOT is_jingle AND type = 'default'" };
    let pls: Vec<Playlist> = db.all(&format!("WHERE station_id = $1 {only} ORDER BY id"), &[&id]).await?;
    let sql = "WHERE playlist_id IN (SELECT id FROM playlists WHERE station_id = $1) OR streamer_id IN (SELECT id FROM streamers WHERE station_id = $1) ORDER BY id";
    let slots: Vec<ScheduleItem> = db.all(sql, &[&id]).await?;
    let mut out = vec![];
    for p in &pls {
        let mine: Vec<_> = slots.iter().filter(|s| s.playlist_id == Some(p.id)).cloned().collect();
        out.extend(between(&mine, &a, &b).into_iter().map(|(i, s)| Entry {
            kind: "playlist",
            id: p.id,
            item_id: i.id,
            title: p.name.clone(),
            color: p.color.clone(),
            start: wall(s.start),
            end: wall(s.end),
            point: s.point,
            enabled: p.is_enabled,
            loop_once: i.loop_once,
            show: 0,
        }));
    }
    let djs: Vec<Streamer> = db.all("WHERE station_id = $1 AND is_active ORDER BY id", &[&id]).await?;
    let turns = c.app.turns(id, 0, from, to).await?;
    for d in &djs {
        let mine: Vec<_> = slots.iter().filter(|s| s.streamer_id == Some(d.id)).cloned().collect();
        for (i, s) in between(&mine, &a, &b).into_iter().filter(|(i, _)| i.event_id.is_none()) {
            let name = radio::live::dj_name(d);
            // Somebody else may have taken it.
            let by = turns.iter().find(|t| t.instead == name && t.start == s.start && t.end == s.end);
            let (who, title) = by.map_or((d.id, name.to_string()), |t| (t.dj, t.name.clone()));
            out.push(Entry {
                kind: "streamer",
                id: who,
                item_id: i.id,
                title,
                start: wall(s.start),
                end: wall(s.end),
                point: s.point,
                enabled: true,
                ..Default::default()
            });
        }
    }
    for s in db.all::<TakenShow>("WHERE station_id = $1 AND is_enabled ORDER BY id", &[&id]).await? {
        let title = t(&c.lang, "name_with_radio", &[("name", s.name.clone()), ("radio", s.from.clone())]);
        let here = s.times.iter().filter(|x| x.end > from && x.start < to);
        out.extend(here.map(|x| Entry { kind: "shared", id: s.id, title: title.clone(), start: wall(x.start), end: wall(x.end), enabled: true, ..Default::default() }));
    }
    out.extend(crate::nights::entries(c, from, to, all).await?);
    Ok(out)
}
