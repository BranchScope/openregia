//! What the guests are asked before they come in, and what they answered.

use crate::ctx::Cell;
use crate::{Answer, Ctx, Fault, Table, bad, denied, missing, slow};
use base::{Time, i18n};
use data::{Consent, GuestConsent, LiveSession};
use radio::can_station;
use radio::consent::{said_aloud, said_by, terms, uses, usual_terms};
use serde::{Deserialize, Serialize};
use serde_json::{Map, json};
use std::collections::{BTreeMap, HashMap};
use std::time::Duration;

pub fn routes(r: &mut Table) {
    let (s, p, who) = ("/api/stations/{station}", "/api/public/{station}/guest", "station:streamers");
    r.on("GET", &format!("{p}/terms"), "public", "what_the_guests_are_asked", asked);
    r.on("POST", &format!("{p}/answer"), "public", "the_answer_of_a_guest", |c| async move {
        let g = theirs(&c).await?.0;
        page(&c, &g)
    });
    r.on("POST", &format!("{p}/withdraw"), "public", "a_guest_changes_their_mind", withdraws);
    r.on("GET", &format!("{s}/consent"), who, "what_the_guests_are_asked", show);
    r.on("PUT", &format!("{s}/consent"), who, "change_what_the_guests_are_asked", save);
    r.on("GET", &format!("{s}/consents"), who, "answers_of_the_guests", list);
    r.on("GET", &format!("{s}/consents/said"), "station:view", "answers_of_the_guests_of_some_live_shows", said);
    r.on("POST", &format!("{s}/consents"), who, "write_down_an_answer_given_by_voice", add);
    r.on("PUT", &format!("{s}/consents/{{id}}"), who, "write_down_an_answer_given_by_voice", write);
    r.on("POST", &format!("{s}/consents/{{id}}/withdraw"), who, "a_guest_changes_their_mind", withdraw);
    r.on("DELETE", &format!("{s}/consents/{{id}}"), who, "delete_the_answer_of_a_guest", |c| async move {
        let g = c.own::<GuestConsent>().await?;
        c.app.db.delete::<GuestConsent>(g.id).await?;
        note(&c, "delete", &g, Map::new()).await;
        c.ok()
    });
}

/// No names here: who asks to be forgotten is.
async fn note(c: &Ctx, what: &'static str, g: &GuestConsent, more: Map<String, serde_json::Value>) {
    c.audit(what, "answer_of_a_guest", g.id, &format!("#{}", g.id), more).await;
}

async fn asked(c: Ctx) -> Answer {
    if !c.s.limit.allow(&format!("guest-terms|{}", c.net()), 120, Duration::from_secs(600)) {
        return Err(slow());
    }
    if !c.st.consent.on {
        return c.json(&json!({"on": false}));
    }
    c.json(&json!({"on": true, "terms": terms(&c.st, &c.lang)}))
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Mind {
    code: String,
    r#use: String,
}

/// The answer of who opens their own page. The code comes in the body: addresses end up in the logs.
async fn theirs(c: &Ctx) -> Result<(GuestConsent, String), Fault> {
    if !c.s.limit.allow(&format!("guest-answer|{}", c.net()), 30, Duration::from_secs(600)) {
        return Err(slow());
    }
    let q: Mind = c.json_in().await?;
    Ok((c.app.consent_by_code(c.st.id, &q.code).await?, q.r#use))
}

fn page(c: &Ctx, g: &GuestConsent) -> Answer {
    c.json(&json!({
        "station": c.st.name, "name": g.name, "at": g.answered_at, "text": g.text, "asked": g.asked, "agreed": g.agreed, "withdrawn": g.withdrawn,
    }))
}

async fn withdraws(c: Ctx) -> Answer {
    let (mut g, what) = theirs(&c).await?;
    let gone = c.app.withdraw(&mut g, &what).await?;
    c.s.rooms.answered(&said_by(&g));
    let name = g.name.clone();
    let text = move |lang: &str| {
        let uses: Vec<String> = gone.iter().map(|u| i18n::t(lang, short(u), &[])).collect();
        format!("✋ {}", i18n::t(lang, "name_no_longer_agrees", &[("name", name.clone()), ("uses", uses.join(", "))]))
    };
    c.app.tell(c.st.id, "streamers", text).await;
    page(&c, &g)
}

fn short(r#use: &str) -> &'static str {
    match r#use {
        "replay" => "replay_short",
        "podcast" => "podcast_short",
        _ => "clips_short",
    }
}

async fn show(c: Ctx) -> Answer {
    let mut k = c.st.consent.clone();
    let mut all = (*c.st).clone();
    all.consent = Consent { uses: uses(), ..Default::default() };
    let usual: BTreeMap<String, String> = i18n::codes().into_iter().map(|l| (l.clone(), usual_terms(&l, &c.st.name))).collect();
    let t = terms(&all, &c.lang);
    if k.since.is_none() {
        k.uses = uses(); // never turned on: ready to be
    }
    c.json(&json!({"on": k.on, "uses": k.uses, "texts": k.texts, "since": k.since, "usual": usual, "live": t.live, "questions": t.uses}))
}

async fn save(c: Ctx) -> Answer {
    let q: Consent = c.json_in().await?;
    let on = q.on;
    c.app.save_consent(&c.st, q).await?;
    c.audit("edit", "questions_for_the_guests", c.st.id, "", [("on".to_string(), on.into())].into_iter().collect()).await;
    c.ok()
}

/// An answer with the live shows that person was in.
#[derive(Serialize)]
struct Row {
    #[serde(flatten)]
    of: GuestConsent,
    shows: Vec<Shown>,
}

#[derive(Clone, Serialize)]
struct Shown {
    id: i64,
    started_at: Time,
    /// There is a recording.
    kept: bool,
    episode_id: Option<i64>,
    podcast_id: i64,
    episode: String,
    clips: i64,
}

/// Adds to each answer the shows and what was made of them: whoever changes their mind has to be found everywhere.
async fn with_shows(c: &Ctx, l: Vec<GuestConsent>) -> Result<Vec<Row>, Fault> {
    let ids: Vec<i64> = l.iter().flat_map(|g| g.sessions.iter().copied()).collect();
    let sql = "SELECT l.id, l.started_at, coalesce(l.recording_path, '') <> '', e.id, coalesce(e.podcast_id, 0), coalesce(e.title, ''), (SELECT count(*) FROM clips k WHERE k.session_id = l.id)
        FROM live_sessions l LEFT JOIN episodes e ON e.id = l.episode_id WHERE l.station_id = $1 AND l.id = ANY($2) ORDER BY l.started_at";
    let rows = c.app.db.rows(sql, &[&c.st.id, &ids]).await?;
    let one =
        |r: &data::Row| Shown { id: r.get(0), started_at: r.get(1), kept: r.get(2), episode_id: r.get(3), podcast_id: r.get(4), episode: r.get(5), clips: r.get(6) };
    let shows: Vec<Shown> = rows.iter().map(one).collect();
    Ok(l.into_iter().map(|g| Row { shows: shows.iter().filter(|x| g.sessions.contains(&x.id)).cloned().collect(), of: g }).collect())
}

async fn list(c: Ctx) -> Answer {
    let like = format!("%{}%", c.q("q").trim().replace('\\', "\\\\").replace('%', "\\%").replace('_', "\\_"));
    let which = "WHERE station_id = $1 AND name ILIKE $2";
    if c.q("format") == "csv" {
        let l = c.app.db.all::<GuestConsent>(&format!("{which} ORDER BY id"), &[&c.st.id, &like]).await?;
        return table(&c, with_shows(&c, l).await?);
    }
    let total = c.app.db.count::<GuestConsent>(which, &[&c.st.id, &like]).await?;
    let sql = format!("{which} ORDER BY id DESC LIMIT $3 OFFSET $4");
    let l = c.app.db.all::<GuestConsent>(&sql, &[&c.st.id, &like, &c.q_int("limit", 30, 200), &c.q_int("offset", 0, 1 << 30)]).await?;
    c.json(&json!({"total": total, "rows": with_shows(&c, l).await?}))
}

fn table(c: &Ctx, l: Vec<Row>) -> Answer {
    let zone = c.zone();
    let when = |t: Time| t.at(&zone).strftime("%Y-%m-%d %H:%M:%S").to_string();
    let way = |w: &str| match w {
        "page" => "on_the_page",
        "phone" => "on_the_phone",
        _ => "by_voice",
    };
    let row = |x: Row| {
        let g = &x.of;
        let mut out = vec![g.name.clone(), g.answered_at.map(when).unwrap_or_default(), c.t(way(&g.way), &[]), g.lang.clone()];
        for u in uses() {
            out.push(if !g.asked.contains(&u) || g.answered_at.is_none() {
                c.t("not_asked", &[])
            } else if let Some(at) = g.withdrawn.get(&u) {
                c.t("withdrawn_on", &[("date", when(*at))])
            } else {
                c.t(if g.agreed.contains(&u) { "yes" } else { "no" }, &[])
            });
        }
        out.push(x.shows.iter().map(|y| when(y.started_at)).collect::<Vec<_>>().join("; "));
        out.push(g.text.clone());
        out.into_iter().map(Cell::Text).collect()
    };
    let head = ["name", "answered_at", "how_they_answered", "language", "replay_short", "podcast_short", "clips_short", "live_shows_they_were_in", "what_they_read"];
    c.csv(&format!("guests-{}.csv", c.st.short_name), &head, l.into_iter().map(row).collect())
}

/// For the pages that publish a recording.
async fn said(c: Ctx) -> Answer {
    if !can_station(c.me(), c.st.id, "podcasts") && !can_station(c.me(), c.st.id, "streamers") {
        return Err(denied());
    }
    let ids: Vec<i64> = c.q("shows").split(',').filter_map(|s| s.parse::<u32>().ok()).map(i64::from).take(200).collect();
    if c.st.consent.since.is_none() || ids.is_empty() {
        return c.json(&json!({}));
    }
    c.json(&c.app.guests_in(c.st.id, &ids).await?)
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Aloud {
    name: String,
    show: i64,
    answers: Option<HashMap<String, bool>>,
}

async fn aloud(c: &Ctx) -> Result<Aloud, Fault> {
    let mut q: Aloud = c.json_in().await?;
    q.name = radio::short(&radio::clean(&q.name).split_whitespace().collect::<Vec<_>>().join(" "), 80);
    if q.name.is_empty() { Err(bad("write_the_name_of_the_guest")) } else { Ok(q) }
}

/// For who was in the studio in person, and never opened a page.
async fn add(c: Ctx) -> Answer {
    if c.st.consent.since.is_none() {
        return Err(bad("first_turn_on_the_questions"));
    }
    let q = aloud(&c).await?;
    let mut g = GuestConsent { station_id: c.st.id, created_at: Time::now(), name: q.name, way: "voice".into(), ..Default::default() };
    if q.show != 0 {
        if c.app.db.count::<LiveSession>("WHERE station_id = $1 AND id = $2", &[&c.st.id, &q.show]).await? == 0 {
            return Err(missing());
        }
        g.sessions = vec![q.show];
    }
    said_aloud(&c.st, &mut g, &c.lang, &q.answers.unwrap_or_default())?;
    c.app.db.insert(&mut g).await?;
    note(&c, "create", &g, Map::new()).await;
    c.json(&g)
}

async fn write(c: Ctx) -> Answer {
    let mut g = c.own::<GuestConsent>().await?;
    let q = aloud(&c).await?;
    g.name = q.name;
    if let Some(a) = q.answers {
        said_aloud(&c.st, &mut g, &c.lang, &a)?;
    }
    c.app.db.update(&mut g, &["name", "answered_at", "lang", "text", "asked", "agreed"]).await?;
    c.s.rooms.answered(&said_by(&g));
    note(&c, "edit", &g, Map::new()).await;
    c.json(&g)
}

async fn withdraw(c: Ctx) -> Answer {
    let mut g = c.own::<GuestConsent>().await?;
    let q: Mind = c.json_in().await?;
    let gone = c.app.withdraw(&mut g, &q.r#use).await?;
    c.s.rooms.answered(&said_by(&g));
    note(&c, "edit", &g, [("withdrawn".to_string(), gone.into())].into_iter().collect()).await;
    c.json(&g)
}
