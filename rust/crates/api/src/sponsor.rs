//! A sponsor has a page of their own, behind an address that only they have. There they send a recording, ask for days and hours and read how
//! it goes. What they ask for waits for somebody of the station.

use crate::crud::Resource;
use crate::ctx::{diff, to_map};
use crate::program::{check_plan, send_report};
use crate::public::branding;
use crate::{Answer, Ctx, Fault, Table, bad, missing, send, slow, upload};
use data::{Campaign, SponsorAsk, SponsorDoor, SponsorPlan, Time};
use http::header::{CACHE_CONTROL, HeaderName, REFERRER_POLICY};
use radio::sponsor::{BYTES, KEPT, MOST, WAITING, part_name};
use radio::{Noted, clean, clip, either, said};
use serde::Deserialize;
use serde_json::json;
use std::time::Duration;

const HOUR: Duration = Duration::from_secs(3600);

pub fn routes(r: &mut Table) {
    const DOOR: &str = "/api/stations/{station}/campaigns/{id}/page";
    r.on("GET", DOOR, "station:playlists", "the_page_of_a_sponsor", |c| async move {
        let x: Campaign = c.own().await?;
        show(&c, &c.app.sponsor_door(&x).await?)
    });
    r.on("PUT", DOOR, "station:playlists", "choose_where_the_answers_to_a_sponsor_go", save);
    r.on("POST", DOOR, "station:playlists", "new_address_for_the_page_of_a_sponsor", |c| open(c, true));
    r.on("DELETE", DOOR, "station:playlists", "close_the_page_of_a_sponsor", |c| open(c, false));

    let asks = |p: &str| format!("/api/stations/{{station}}/sponsor-asks{p}");
    r.on("GET", &asks(""), "station:playlists", "what_the_sponsors_ask_for", list);
    r.on("GET", &asks("/{id}/audio"), "station:playlists", "hear_what_a_sponsor_sent", |c| async move {
        let x = ask(&c, "station_id = $2 AND state <> 'draft'", c.st.id).await?;
        audio(&c, &x).await
    });
    r.on("POST", &asks("/{id}/answer"), "station:playlists", "say_yes_or_no_to_a_sponsor", answer);

    let page = |p: &str| format!("/api/public/{{station}}/sponsor/{{key}}{p}");
    r.on("GET", &page(""), "public", "what_a_sponsor_sees", |c| async move {
        let (d, x) = door(&c).await?;
        sees(&c, d, x).await
    });
    r.on("GET", &page("/report"), "public", "report_for_the_sponsor_format_csv", |c| async move {
        let (_, x) = door(&c).await?;
        send_report(&c, &x).await
    });
    r.on("POST", &page("/recording"), "public", "a_sponsor_uploads_a_recording", |c| async move {
        let (d, _) = door(&c).await?;
        take(&c, &d).await
    });
    r.on("POST", &page("/asks"), "public", "a_sponsor_asks_for_something", |c| async move {
        let (d, x) = door(&c).await?;
        asked(&c, &d, x).await
    });
    r.on("DELETE", &page("/asks/{id}"), "public", "a_sponsor_takes_back_what_they_asked", |c| async move {
        let (d, _) = door(&c).await?;
        let x = ask(&c, "campaign_id = $2 AND state IN ('draft', 'waiting')", d.campaign_id).await?;
        c.app.drop_ask(x.id).await?;
        changed(&c);
        c.ok()
    });
    r.on("GET", &page("/asks/{id}/audio"), "public", "a_sponsor_hears_what_they_sent", |c| async move {
        let (d, _) = door(&c).await?;
        let x = ask(&c, "campaign_id = $2", d.campaign_id).await?;
        audio(&c, &x).await
    });
}

/// The request in the address, if it is one of those. `of` is $2.
async fn ask(c: &Ctx, which: &str, of: i64) -> Result<SponsorAsk, Fault> {
    c.app.db.one(&format!("WHERE id = $1 AND {which}"), &[&c.id("id"), &of]).await?.ok_or_else(missing)
}

async fn audio(c: &Ctx, x: &SponsorAsk) -> Answer {
    c.set(CACHE_CONTROL, "private, no-store");
    send::file(&c.head.headers, &c.app.ask_path(x.id), "audio/mpeg").await.map_err(|_| missing())
}

fn changed(c: &Ctx) {
    c.app.bus.tell(c.st.id, "sponsors", &json!({}), false);
}

// ---------------------------------------------------------------- the station

fn show(c: &Ctx, d: &SponsorDoor) -> Answer {
    c.json(&json!({"url": c.app.door_url(d), "mail": d.mail, "seen_at": d.seen_at, "mail_ready": c.app.settings().mail_ready()}))
}

async fn save(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        mail: String,
    }
    let x: Campaign = c.own().await?;
    let mut d = c.app.sponsor_door(&x).await?;
    let i: In = c.json_in().await?;
    d.mail = if i.mail.trim().is_empty() { String::new() } else { crate::auth::email(&i.mail)? };
    c.app.db.save(&mut d).await?;
    c.audit("update", "page_of_a_sponsor", x.id, &x.name, Default::default()).await;
    show(&c, &d)
}

async fn open(c: Ctx, on: bool) -> Answer {
    let x: Campaign = c.own().await?;
    let mut d = c.app.sponsor_door(&x).await?;
    c.app.open_sponsor_door(&mut d, on).await?;
    c.audit("update", "page_of_a_sponsor", x.id, &x.name, Default::default()).await;
    show(&c, &d)
}

fn plan_of(m: &Campaign) -> SponsorPlan {
    SponsorPlan {
        start_date: m.start_date.clone(),
        end_date: m.end_date.clone(),
        days: m.days.clone(),
        start_time: m.start_time,
        end_time: m.end_time,
        per_day: m.per_day,
    }
}

fn follow(m: &mut Campaign, p: &SponsorPlan) {
    (m.start_date, m.end_date, m.days) = (p.start_date.clone(), p.end_date.clone(), p.days.clone());
    (m.start_time, m.end_time, m.per_day) = (p.start_time, p.end_time, p.per_day);
}

async fn list(c: Ctx) -> Answer {
    let all: Vec<Campaign> = c.app.db.all("WHERE station_id = $1", &[&c.st.id]).await?;
    let show = async |which: &str, most: usize| -> Result<Vec<serde_json::Value>, Fault> {
        let sql = format!("WHERE station_id = $1 AND {which} ORDER BY coalesce(answered_at, created_at) DESC LIMIT 200");
        let mut out = vec![];
        for x in c.app.db.all::<SponsorAsk>(&sql, &[&c.st.id]).await? {
            let Some(m) = all.iter().find(|m| m.id == x.campaign_id) else { continue };
            // The days and the hours of today, when they ask for others.
            let now = x.plan.is_some().then(|| plan_of(m));
            let mut v = serde_json::to_value(x)?;
            (v["sponsor"], v["now"]) = (json!(m.name), json!(now));
            out.push(v);
        }
        out.truncate(most);
        Ok(out)
    };
    c.json(&json!({"waiting": show("state = 'waiting'", 200).await?, "answered": show("state IN ('yes', 'no')", 20).await?}))
}

/// Says yes or no. Only a yes changes what goes on air, and only for that sponsor.
async fn answer(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        yes: bool,
        instead: Option<bool>,
        answer: String,
    }
    let mut x = ask(&c, "station_id = $2 AND state <> 'draft'", c.st.id).await?;
    let i: In = c.json_in().await?;
    let db = &c.app.db;
    let m: Campaign = db.one("WHERE station_id = $1 AND id = $2", &[&c.st.id, &x.campaign_id]).await?.ok_or_else(missing)?;
    x.state = if i.yes { "yes" } else { "no" }.into();
    x.answer = clip(clean(&i.answer).trim(), 1000).into();
    (x.answered_at, x.answered_by) = (Some(Time::now()), radio::board::called(c.me()).into());
    // Two people may answer at the same time: the first one counts.
    let sql = "UPDATE sponsor_asks SET state = $2, answer = $3, answered_at = $4, answered_by = $5 WHERE id = $1 AND state = 'waiting'";
    if db.run(sql, &[&x.id, &x.state, &x.answer, &x.answered_at, &x.answered_by]).await? == 0 {
        return Err(bad("somebody_answered_already"));
    }
    if i.yes {
        if let Err(e) = say_yes(&c, &x, &m, i.instead.unwrap_or(x.instead)).await {
            let sql = "UPDATE sponsor_asks SET state = 'waiting', answer = '', answered_at = NULL, answered_by = '' WHERE id = $1";
            db.run(sql, &[&x.id]).await?;
            return Err(e);
        }
    } else {
        c.audit("action", "sponsor", m.id, &m.name, Default::default()).await;
    }
    let _ = tokio::fs::remove_file(c.app.ask_path(x.id)).await; // it is in the music, or nobody needs it any more
    c.app.tell_sponsor(c.app.sponsor_door(&m).await?, x);
    changed(&c);
    c.ok()
}

async fn say_yes(c: &Ctx, x: &SponsorAsk, old: &Campaign, instead: bool) -> Result<(), Fault> {
    let (mut m, mut added) = (old.clone(), None);
    let columns: &[&str] = match &x.plan {
        Some(p) => {
            follow(&mut m, p);
            &["start_date", "end_date", "days", "start_time", "end_time", "per_day"]
        }
        None => {
            let new = c.app.keep_ad(x, old, &c.lang).await?;
            if instead {
                m.spots.clear();
            }
            m.spots.push(new.id);
            added = Some(new);
            &["spots"]
        }
    };
    let done = async {
        <Campaign as Resource>::check(c, Some(old), &mut m).await?;
        Ok::<_, Fault>(c.app.db.update(&mut m, columns).await?)
    };
    if let Err(e) = done.await {
        if let Some(new) = added {
            // It does not go with the recordings of the areas: nothing stays halfway.
            c.app.delete_path(c.st.media_storage_id, &new.path).await.noted("the recording of a sponsor");
        }
        return Err(e);
    }
    c.audit("update", "sponsor", m.id, &m.name, diff(&to_map(old), &to_map(&m))).await;
    <Campaign as Resource>::after(c, Some(old), Some(&m)).await;
    Ok(())
}

// ---------------------------------------------------------------- the sponsor

/// Whose page this is.
async fn door(c: &Ctx) -> Result<(SponsorDoor, Campaign), Fault> {
    if !c.s.limit.allow(&format!("sponsor|{}", c.net()), 120, Duration::from_secs(60)) {
        return Err(slow());
    }
    c.set(CACHE_CONTROL, "no-store");
    c.set(HeaderName::from_static("x-robots-tag"), "noindex");
    c.set(REFERRER_POLICY, "no-referrer");
    c.app.door_of(c.st.id, c.piece("key")).await?.ok_or_else(missing)
}

async fn sees(c: &Ctx, d: SponsorDoor, x: Campaign) -> Answer {
    let mut l = [x];
    <Campaign as Resource>::show(c, &mut l).await?;
    let [m] = l;
    if d.seen_at.is_none_or(|t| t.ago() > 3600.0) || d.locale != c.lang {
        c.app.db.run("UPDATE sponsor_doors SET seen_at = now(), locale = $2 WHERE id = $1", &[&d.id, &c.lang]).await?;
    }
    let mut asks: Vec<SponsorAsk> = c.app.db.all("WHERE campaign_id = $1 ORDER BY id DESC LIMIT 30", &[&m.id]).await?;
    asks.iter_mut().for_each(|a| a.answered_by.clear()); // the station answers, not one of them
    let recordings: Vec<_> = m.files.iter().map(|f| json!({"title": f.title, "length": f.length})).collect();
    c.json(&json!({
        "station": c.st.name, "timezone": c.st.timezone, "branding": branding(&c.st), "sponsor": m.name, "is_enabled": m.is_enabled,
        "plan": plan_of(&m), "recordings": recordings, "today": m.today, "total": m.total, "asks": asks,
        "by_mail": !d.mail.is_empty() && c.app.settings().mail_ready(),
        "most_seconds": MOST as i64, "most_bytes": BYTES, "most_waiting": WAITING, "kept_days": KEPT,
    }))
}

/// Keeps a sponsor from filling the disk, or the page of who has to answer.
async fn may_ask(c: &Ctx, d: &SponsorDoor) -> Result<(), Fault> {
    let sql = "WHERE campaign_id = $1 AND state IN ('draft', 'waiting')";
    if c.app.db.count::<SponsorAsk>(sql, &[&d.campaign_id]).await? >= WAITING {
        return Err(said!("there_are_already_n_requests_waiting", "n" = WAITING).into());
    }
    Ok(())
}

/// Keeps a recording to one side: the sponsor hears it again before sending it. It arrives in pieces, like the music.
async fn take(c: &Ctx, d: &SponsorDoor) -> Answer {
    if !c.q("total").parse::<u64>().is_ok_and(|n| (1..=BYTES).contains(&n)) {
        return Err(bad("upload_interrupted_or_file_too_large"));
    }
    may_ask(c, d).await?;
    if c.q("offset").parse().unwrap_or(0) == 0 {
        // A file begins here, whatever its name is.
        if !c.s.limit.allow(&format!("ad|{}", d.id), 20, HOUR) {
            return Err(slow());
        }
        c.app.drop_ad_parts(d.campaign_id, 1).await; // two at most: what never arrives whole must not fill the disk
    }
    let Some(tmp) = upload::part_of(c, &part_name(d.campaign_id), BYTES).await? else { return c.not_done() };
    let name = clean(&c.q("name")).replace('\\', "/");
    let name = radio::base_name(&name);
    let name = clip(name.rsplit_once('.').map_or(name, |(n, _)| n), 80).trim_matches(['.', '/', ' ']);
    let name = either(name, &base::i18n::t(&c.lang, "recording", &[])).into();
    let mut x = SponsorAsk { campaign_id: d.campaign_id, station_id: c.st.id, state: "draft".into(), name, created_at: Time::now(), ..Default::default() };
    let done = c.app.take_ad(&mut x, &tmp).await;
    let _ = tokio::fs::remove_file(&tmp).await;
    done.map_err(Fault::told)?;
    c.json(&json!({"done": true, "ask": x}))
}

/// Puts a request in front of the station: a recording that was just uploaded, or days and hours.
async fn asked(c: &Ctx, d: &SponsorDoor, mut m: Campaign) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        id: i64,
        instead: bool,
        note: String,
        plan: Option<SponsorPlan>,
    }
    let i: In = c.json_in().await?;
    if !c.s.limit.allow(&format!("ask|{}", d.id), 30, HOUR) {
        return Err(slow());
    }
    let mut x = SponsorAsk { campaign_id: d.campaign_id, station_id: c.st.id, created_at: Time::now(), ..Default::default() };
    if i.id > 0 {
        let sql = "WHERE id = $1 AND campaign_id = $2 AND state = 'draft'";
        x = c.app.db.one(sql, &[&i.id, &d.campaign_id]).await?.ok_or_else(missing)?;
        x.instead = i.instead;
    } else {
        let p = i.plan.filter(|p| p.days.len() <= 7).ok_or_else(|| bad("invalid_data"))?;
        may_ask(c, d).await?;
        follow(&mut m, &p); // what would be refused to the station is refused here too
        check_plan(&m)?;
        x.plan = Some(p);
    }
    (x.state, x.note) = ("waiting".into(), clip(clean(&i.note).trim(), 1000).into());
    c.app.db.save(&mut x).await?;
    changed(c);
    let (name, page) = (m.name, c.app.url(&format!("/station/{}/sponsors", c.st.uuid)));
    let id = if x.plan.is_some() { "name_asks_for_days_and_hours" } else { "name_sent_a_recording" };
    c.app.tell(c.st.id, "playlists", move |lang| format!("📣 {}\n\n{page}", base::i18n::t(lang, id, &[("name", name.clone())]))).await;
    c.json(&x)
}
