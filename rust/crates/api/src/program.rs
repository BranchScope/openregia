//! What plays among the tracks at its own moment: sponsors, and announcements read by a synthetic voice.

use crate::auth::valid_url;
use crate::crud::{Resource, register};
use crate::ctx::Cell;
use crate::{Answer, Ctx, Fault, Table, bad, bad_with, slow};
use base::err;
use data::{Announcement, Campaign, CampaignSpot, HostConfig, Media, Place, Time};
use radio::voice::{MAX_CITIES, MAX_FEEDS, MAX_HEADLINES, check_host, find_voice, plain};
use radio::{Noted, clip, either, slug};
use regex::Regex;
use serde_json::{Map, Value, json};
use std::collections::{BTreeMap, HashMap, HashSet};
use std::sync::LazyLock;
use std::time::Duration;

const ST: &str = "/api/stations/{station}";
/// The first time a voice has to be downloaded.
const LONG: Duration = Duration::from_secs(180);

pub fn routes(r: &mut Table) {
    register::<Campaign>(r);
    r.on("GET", &format!("{ST}/campaigns/{{id}}/report"), "station:view", "report_for_the_sponsor_format_csv", report);
    r.on("GET", &format!("{ST}/areas"), "station:view", "where_the_ads_can_change_with_the_place", |c| async move {
        // The addresses where everybody hears the same.
        let same: Vec<String> = c.engine().mounts().iter().filter(|m| !radio::can_differ(m)).map(|m| m.name.clone()).collect();
        c.json(&json!({"installed": c.app.geo.info()["installed"], "same": same}))
    });
    register::<Announcement>(r);
    r.on("GET", &format!("{ST}/voices"), "station:view", "voices_for_the_announcements", |c| async move {
        c.json(&json!({"on": c.app.bots_on(), "voices": c.app.voices(), "natural": c.app.natural_voices()}))
    });
    r.on("GET", &format!("{ST}/places"), "station:playlists", "look_for_a_city", places);
    r.on("GET", &format!("{ST}/feed"), "station:playlists", "try_a_site_with_news", |c| async move {
        if !c.s.limit.allow(&format!("feed:{}", c.net()), 30, Duration::from_secs(60)) {
            return Err(slow());
        }
        match c.app.check_feed(c.q("url").trim()).await {
            Ok(l) => c.json(&l),
            Err(_) => Err(bad("there_are_no_headlines_at_this_address")),
        }
    });
    r.on("GET", &format!("{ST}/host/words"), "station:view", "what_the_automatic_host_would_say", |c| async move {
        let mut h: HostConfig = c.st.host.clone();
        let x = c.q("host");
        if !x.is_empty() {
            data::merge(&mut h, serde_json::from_str(&x).map_err(|_| bad("invalid_data"))?).map_err(|_| bad("invalid_data"))?; // before saving
        }
        check_host(&mut h).map_err(Fault::told)?;
        let say = c.engine().host_example(&h, c.q("turn").parse().unwrap_or(0)).await?;
        c.json(&json!({"text": plain(&say), "say": say}))
    });
    r.on("POST", &format!("{ST}/host/play"), "station:broadcast", "have_the_automatic_host_talk_now", |c| async move {
        c.engine().host_now().await.map_err(Fault::told)?;
        c.ok()
    });
    r.on("GET", &format!("{ST}/announcements/now"), "station:view", "what_the_announcements_would_say_now", now);
    r.on("POST", &format!("{ST}/announcements/{{id}}/play"), "station:broadcast", "put_an_announcement_on_air", |c| async move {
        let n: Announcement = c.own().await?;
        c.engine().play_announcement(&n, c.q("when") != "next", LONG).await.map_err(Fault::told)?;
        c.audit("action", "announcement", n.id, &n.name, Map::new()).await;
        c.ok()
    });
    r.on("POST", &format!("{ST}/announcements/listen"), "station:playlists", "hear_an_announcement", hear);
}

/// Checks the days and the hours in which something may play.
fn check_hours(days: &[i64], start: i64, end: i64) -> Result<(), Fault> {
    if days.iter().any(|d| !(1..=7).contains(d)) || [start, end].iter().any(|t| !(0..=2359).contains(t) || t % 100 > 59) {
        return Err(bad("this_time_is_not_valid"));
    }
    Ok(())
}

fn is_date(s: &str) -> bool {
    s.len() == 10 && s.bytes().enumerate().all(|(i, b)| if matches!(i, 4 | 7) { b == b'-' } else { b.is_ascii_digit() })
}

// ---------------------------------------------------------------- sponsors

impl Resource for Campaign {
    const PATH: &'static str = "campaigns";
    const PERM: &'static str = "playlists";
    const CLASS: &'static str = "sponsor";

    fn name(&self) -> String {
        self.name.clone()
    }

    async fn defaults(_: &Ctx, m: &mut Self) -> Result<(), Fault> {
        (m.is_enabled, m.per_day, m.created_at) = (true, 6, Time::now());
        Ok(())
    }

    async fn check(c: &Ctx, _: Option<&Self>, m: &mut Self) -> Result<(), Fault> {
        (m.name, m.sector) = (m.name.trim().into(), m.sector.trim().into());
        if m.name.is_empty() {
            return Err(bad("give_the_sponsor_a_name"));
        }
        check_plan(m)?;
        let there: Vec<i64> = c.app.db.list("SELECT id FROM media WHERE id = ANY ($1) AND storage_id = $2", &[&m.spots, &c.st.media_storage_id]).await?;
        m.spots.retain(|id| there.contains(id));
        check_versions(c, m).await
    }

    async fn parting(c: &Ctx, m: &Self) -> Result<(), Fault> {
        c.app.drop_asks("campaign_id = $1", &[&m.id]).await?;
        c.app.drop_ad_parts(m.id, 0).await;
        Ok(())
    }

    async fn after(c: &Ctx, old: Option<&Self>, now: Option<&Self>) {
        c.engine().mark_dirty().await;
        if [old, now].into_iter().flatten().any(|m| !m.versions.is_empty())
            && let Err(e) = c.app.sync_local(c.st.id).await
        {
            tracing::error!(station = c.st.id, err = %e, "the ads that change with the place");
        }
        if let (Some(old), None) = (old, now) {
            for t in ["month_pages", "month_sents"] {
                let sql = format!("DELETE FROM {t} WHERE station_id = $1 AND campaign_id = $2");
                c.app.db.run(&sql, &[&c.st.id, &old.id]).await.noted("the months of a sponsor that is gone");
            }
        }
    }

    async fn show(c: &Ctx, l: &mut [Self]) -> Result<(), Fault> {
        let zone = c.zone();
        let today = base::schedule::moment(Time::now().at(&zone).date(), 0, &zone);
        let ids: Vec<i64> = l.iter().map(|m| m.id).collect();
        let sql =
            "SELECT campaign_id, count(*), count(*) FILTER (WHERE started_at >= $2) FROM song_histories WHERE station_id = $1 AND campaign_id = ANY ($3) GROUP BY 1";
        let rows = c.app.db.rows(sql, &[&c.st.id, &today, &ids]).await?;
        let plays: HashMap<i64, (i64, i64)> = rows.iter().map(|r| (r.get(0), (r.get(1), r.get(2)))).collect();
        let spots: Vec<i64> = l.iter().flat_map(|m| m.spots.iter().chain(m.versions.iter().flat_map(|v| &v.spots))).copied().collect();
        let media: HashMap<i64, Media> = c.app.db.all::<Media>("WHERE id = ANY ($1) ORDER BY id", &[&spots]).await?.into_iter().map(|m| (m.id, m)).collect();
        let spot = |id: &i64| media.get(id).map(|x| CampaignSpot { id: *id, title: either(&x.title, &x.path).into(), length: x.length });
        let files = |l: &[i64]| l.iter().filter_map(spot).collect();
        for m in l {
            (m.total, m.today) = plays.get(&m.id).copied().unwrap_or_default();
            m.files = files(&m.spots);
            m.versions.iter_mut().for_each(|v| v.files = files(&v.spots));
        }
        Ok(())
    }
}

/// Checks the days, the hours and how many times.
pub fn check_plan(m: &Campaign) -> Result<(), Fault> {
    if [&m.start_date, &m.end_date].iter().any(|d| !d.is_empty() && !is_date(d)) {
        return Err(bad("invalid_date"));
    }
    if !m.start_date.is_empty() && !m.end_date.is_empty() && m.end_date < m.start_date {
        return Err(bad("the_end_of_the_period_comes"));
    }
    if !(1..=200).contains(&m.per_day) {
        return Err(bad("choose_from_1_to_200_plays_a_day"));
    }
    check_hours(&m.days, m.start_time, m.end_time)
}

/// Checks the ads that change with the place.
async fn check_versions(c: &Ctx, m: &mut Campaign) -> Result<(), Fault> {
    const MOST: usize = 20;
    static COUNTRY: LazyLock<Regex> = LazyLock::new(|| Regex::new("^[A-Z]{2}$").unwrap());
    if m.versions.is_empty() {
        return Ok(());
    }
    if m.versions.len() > MOST {
        return Err(bad_with(err("at_most_n_areas", &[("n", &MOST)])));
    }
    if m.spots.is_empty() {
        return Err(bad("everybody_else_needs_a_recording_too"));
    }
    let ids: Vec<i64> = m.spots.iter().chain(m.versions.iter().flat_map(|v| &v.spots)).copied().collect();
    let rows = c.app.db.rows("SELECT id, length::float8 FROM media WHERE id = ANY ($1) AND storage_id = $2", &[&ids, &c.st.media_storage_id]).await?;
    let length: HashMap<i64, f64> = rows.iter().map(|r| (r.get(0), r.get(1))).collect();
    let mut names = HashSet::new();
    for v in &mut m.versions {
        v.files.clear();
        v.name = clip(v.name.trim(), 80).into();
        let no = |id: &'static str| Err(bad_with(err(id, &[("name", &v.name)])));
        if v.name.is_empty() {
            return Err(bad("give_each_area_a_name"));
        }
        if !names.insert(v.name.clone()) {
            return no("two_areas_have_the_same_name");
        }
        v.countries.retain(|s| COUNTRY.is_match(s));
        v.places.retain(|p| !p.name.is_empty() && (-90.0..=90.0).contains(&p.lat) && (-180.0..=180.0).contains(&p.lon));
        if v.places.is_empty() && v.countries.is_empty() {
            return no("choose_where_name_is_heard");
        }
        v.km = if v.km <= 0 { 50 } else { v.km.min(2000) };
        v.spots.retain(|id| length.contains_key(id));
        if v.spots.is_empty() {
            return no("name_needs_a_recording");
        }
        for (id, own) in m.spots.iter().zip(v.spots.iter().cycle()) {
            let (most, long) = (length[id], length[own]);
            if long > most + 1.0 {
                let (most, long) = ((most + 0.5) as i64, (long + 0.5) as i64);
                return Err(bad_with(err("the_recording_of_name_is_too_long", &[("name", &v.name), ("most", &most), ("long", &long)])));
            }
        }
    }
    Ok(())
}

async fn report(c: Ctx) -> Answer {
    let m: Campaign = c.own().await?;
    send_report(&c, &m).await
}

/// The same for who runs the station and for the sponsor.
pub async fn send_report(c: &Ctx, m: &Campaign) -> Answer {
    let w = c.window(30)?;
    struct Play {
        at: Time,
        title: String,
        seconds: f64,
        listeners: i64,
        heard: BTreeMap<String, i64>,
    }
    let sql = "SELECT started_at, title, coalesce(extract(epoch FROM ended_at - started_at), duration)::float8, listeners_start, areas
        FROM song_histories WHERE station_id = $1 AND campaign_id = $2 AND started_at >= $3 AND started_at < $4 ORDER BY started_at";
    let rows = c.app.db.rows(sql, &[&c.st.id, &m.id, &w.from, &w.to]).await?;
    let plays: Vec<Play> = rows
        .iter()
        .map(|r| Play {
            at: r.get(0),
            title: r.get(1),
            seconds: r.get(2),
            listeners: r.get(3),
            heard: r.get::<_, Option<Value>>(4).and_then(|v| serde_json::from_value(v).ok()).unwrap_or_default(),
        })
        .collect();
    // Those that are not there any more come last.
    let mut areas: Vec<(&str, i64)> = m.versions.iter().map(|v| (&*v.name, 0)).collect();
    for (name, n) in plays.iter().flat_map(|p| &p.heard) {
        match areas.iter_mut().find(|a| a.0 == name) {
            Some(a) => a.1 += n,
            None => areas.push((name, *n)),
        }
    }
    let zone = c.zone();
    let say = |t: Time, f: &str| t.at(&zone).strftime(f).to_string();
    if c.q("format") == "csv" {
        let line = |p: &Play| -> Vec<Cell> {
            let own = areas.iter().map(|a| p.heard.get(a.0).copied().unwrap_or(0).into());
            vec![say(p.at, "%Y-%m-%d").into(), say(p.at, "%H:%M:%S").into(), (&*p.title).into(), ((p.seconds + 0.5) as i64).into(), p.listeners.into()]
                .into_iter()
                .chain(own)
                .collect()
        };
        let head: Vec<&str> = ["date", "time", "recording", "seconds", "listeners"].into_iter().chain(areas.iter().map(|a| a.0)).collect();
        return c.csv(&format!("sponsor-{}.csv", slug(&m.name)), &head, plays.iter().map(line).collect());
    }
    // With how many times somebody was listening.
    let mut days: Vec<(String, i64, i64)> = vec![];
    for p in &plays {
        let d = say(p.at, "%Y-%m-%d");
        if days.last().is_none_or(|l| l.0 != d) {
            days.push((d, 0, 0));
        }
        let x = days.last_mut().expect("just added");
        (x.1, x.2) = (x.1 + 1, x.2 + p.listeners);
    }
    let days: Vec<Value> = days.iter().map(|(d, plays, listeners)| json!({"day": d, "plays": plays, "listeners": listeners})).collect();
    let one = |p: &Play| {
        let mut v = json!({"at": p.at, "title": p.title, "seconds": p.seconds, "listeners": p.listeners});
        if !p.heard.is_empty() {
            v["heard"] = json!(p.heard);
        }
        v
    };
    let last: Vec<Value> = plays.iter().rev().take(300).map(one).collect();
    let areas: Vec<Value> = areas.iter().map(|(name, heard)| json!({"name": name, "heard": heard})).collect();
    let heard: i64 = plays.iter().map(|p| p.listeners).sum();
    c.json(&json!({"name": m.name, "from": w.from, "to": w.to, "total": plays.len(), "heard": heard, "areas": areas, "days": days, "plays": last}))
}

// ---------------------------------------------------------------- announcements

impl Resource for Announcement {
    const PATH: &'static str = "announcements";
    const PERM: &'static str = "playlists";
    const CLASS: &'static str = "announcement";

    fn name(&self) -> String {
        self.name.clone()
    }

    async fn defaults(_: &Ctx, m: &mut Self) -> Result<(), Fault> {
        (m.is_enabled, m.speed, m.news_count) = (true, 1.0, 4);
        Ok(())
    }

    async fn check(c: &Ctx, old: Option<&Self>, m: &mut Self) -> Result<(), Fault> {
        if m.cities.is_empty() || old.is_some_and(|o| m.city != o.city && m.cities == o.cities) {
            // Who only knows about one city.
            m.cities.clear();
            if !m.city.is_empty() {
                m.cities.push(Place { name: m.city.clone(), lat: m.lat, lon: m.lon, ..Default::default() });
            }
        } else {
            m.cities.truncate(MAX_CITIES);
            (m.city, m.lat, m.lon) = (m.cities[0].name.clone(), m.cities[0].lat, m.cities[0].lon);
        }
        m.name = m.name.trim().into();
        if m.name.is_empty() {
            return Err(bad("give_the_announcement_a_name"));
        }
        if !(0..=59).contains(&m.minute) {
            return Err(bad("this_time_is_not_valid"));
        }
        m.text = m.text.trim().into();
        check_text(&m.text)?;
        if m.text.is_empty() {
            return Err(bad("write_what_the_voice_should_say"));
        }
        if find_voice(&m.voice).is_none() {
            return Err(bad("choose_a_voice"));
        }
        static CODE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"\{[^{}]*\}").unwrap());
        for code in CODE.find_iter(&m.text).map(|x| x.as_str()) {
            if !["{station}", "{time}", "{day}", "{city}", "{degrees}", "{sky}", "{news}"].contains(&code) {
                return Err(bad_with(err("the_voice_does_not_know_code", &[("code", &code)])));
            }
        }
        if m.city.is_empty() && (m.text.contains("{degrees}") || m.text.contains("{sky}")) {
            return Err(bad("choose_the_city_for_the_weather"));
        }
        let mut feeds: Vec<String> = vec![];
        for f in m.feeds.iter().map(|f| f.trim()).filter(|f| !f.is_empty()) {
            if feeds.iter().any(|x| x == f) {
                continue;
            }
            valid_url(f)?;
            feeds.push(clip(f, 500).into());
        }
        feeds.truncate(MAX_FEEDS);
        m.feeds = feeds;
        if m.feeds.is_empty() && m.text.contains("{news}") {
            return Err(bad("add_the_site_the_news_comes_from"));
        }
        m.news_count = m.news_count.clamp(1, MAX_HEADLINES);
        for id in [&mut m.intro_id, &mut m.bed_id] {
            if let Some(n) = *id
                && c.app.db.count::<Media>("WHERE storage_id = $1 AND id = $2", &[&c.st.media_storage_id, &n]).await? == 0
            {
                *id = None;
            }
        }
        m.speed = m.speed.clamp(0.5, 2.0);
        check_hours(&m.days, m.start_time, m.end_time)
    }

    async fn after(c: &Ctx, old: Option<&Self>, m: Option<&Self>) {
        if let (Some(old), None) = (old, m) {
            c.clocks_without(|x| x.r#do == radio::plan::ANNOUNCEMENT && x.announce_id == old.id).await;
        }
        c.engine().mark_dirty().await;
        if let Some(m) = m {
            // Ready before the first time it is needed.
            let (app, voice) = (c.app.clone(), m.voice.clone());
            tokio::spawn(async move { drop(app.prepare_voice(&voice, Duration::from_secs(900)).await) });
        }
    }
}

fn check_text(s: &str) -> Result<(), Fault> {
    if s.chars().count() > 600 { Err(bad("the_text_is_too_long")) } else { Ok(()) }
}

async fn places(c: Ctx) -> Answer {
    let q = c.q("q");
    let q = q.trim();
    if q.chars().count() < 2 {
        return c.json(&json!([]));
    }
    if !c.s.limit.allow("places", 30, Duration::from_secs(60)) {
        return Err(slow());
    }
    match c.app.places(q, &c.lang).await {
        Ok(l) => c.json(&l),
        Err(_) => Err(bad("the_search_for_cities_doesnt_answer")),
    }
}

/// What they would say if they went on air now, with the time and the weather in their place.
async fn now(c: Ctx) -> Answer {
    let (e, mut out) = (c.engine(), Map::new());
    let until = tokio::time::Instant::now() + Duration::from_secs(10);
    for n in c.app.db.all::<Announcement>("WHERE station_id = $1 ORDER BY id", &[&c.st.id]).await? {
        let Ok(s) = tokio::time::timeout_at(until, e.words(&n, Time::now())).await else { break };
        out.insert(n.id.to_string(), plain(&s).into());
    }
    c.json(&out)
}

/// Listening before going on air, with the time and the weather of now.
async fn hear(c: Ctx) -> Answer {
    let mut n = Announcement::default();
    crate::ctx::patch(&mut n, c.change().await?)?;
    check_text(&n.text)?;
    n.station_id = c.st.id;
    let (_, file) = c.engine().prepare_announcement(&n, Time::now(), LONG).await.map_err(Fault::told)?;
    c.set(http::header::CACHE_CONTROL, "no-store");
    crate::send::file(&c.head.headers, &file, "audio/wav").await
}
