//! What the listeners take part in: the weekly chart, the quizzes, the dedications. What the station needs money for, and who gave some: it
//! goes from who gives to the service that the station chose, and here only the news of it arrive. And the page with what went on air day by
//! day.

use crate::crud::{Resource, Then, register, shown};
use crate::{Answer, Ctx, Fault, Table, bad, missing, slow};
use base::note;
use data::{ChartRow, ChartWeek, Gift, GiftDoor, Goal, Quiz, QuizAnswer, Time};
use radio::gifts::{Gave, SERVICES, Wrong};
use radio::goal::check_goal;
use radio::quiz::check_quiz;
use radio::{clip, one_line};
use serde::Deserialize;
use serde_json::{Map, Value, json};
use std::collections::HashMap;
use std::time::Duration;

const ST: &str = "/api/stations/{station}";

pub fn routes(r: &mut Table) {
    register::<Quiz>(r);
    r.on("POST", &format!("{ST}/quizzes/{{id}}/open"), "station:studio", "ask_the_question_of_a_quiz", |c| async move {
        let mut q: Quiz = c.own().await?;
        c.engine().open_quiz(&mut q).await.map_err(Fault::told)?;
        quiz_said(c, q).await
    });
    r.on("POST", &format!("{ST}/quizzes/{{id}}/close"), "station:studio", "close_a_quiz_and_find_the_winner", |c| async move {
        let q: Quiz = c.own().await?;
        let q = c.engine().close_quiz(q.id).await.map_err(Fault::told)?;
        quiz_said(c, q).await
    });
    r.on("POST", &format!("{ST}/quizzes/{{id}}/again"), "station:studio", "draw_another_winner", |c| async move {
        let mut q: Quiz = c.own().await?;
        c.engine().draw_again(&mut q).await.map_err(Fault::told)?;
        quiz_said(c, q).await
    });
    r.on("GET", &format!("{ST}/quizzes/{{id}}/answers"), "station:studio", "answers_to_a_quiz", |c| async move {
        let q: Quiz = c.own().await?;
        c.json(&c.app.db.all::<QuizAnswer>("WHERE quiz_id = $1 ORDER BY id LIMIT 1000", &[&q.id]).await?)
    });
    r.on("PUT", &format!("{ST}/reports/requests/{{id}}"), "station:broadcast", "let_everybody_read_a_dedication", |c| async move {
        #[derive(Default, Deserialize)]
        struct In {
            #[serde(default)]
            approved: bool,
        }
        let i: In = c.json_in().await?;
        c.engine().approve_dedication(c.id("id"), i.approved).await.map_err(Fault::told)?;
        c.ok()
    });
    r.on("GET", &format!("{ST}/chart"), "station:view", "the_weekly_chart", chart);
    r.on("POST", &format!("{ST}/chart/air"), "station:broadcast", "broadcast_the_chart_now", air_chart);
    r.public("GET", "/quiz", "the_quiz_that_is_open", true, |c| async move { c.json(&c.engine().public_quiz().await) });
    r.public("POST", "/quiz/{id}", "answer_a_quiz", false, answer_quiz);
    r.public("GET", "/chart", "the_last_weekly_chart", true, public_chart);
    r.public("GET", "/day", "what_went_on_air_in_a_day", false, day);
    // Money.
    register::<Goal>(r);
    r.on("POST", &format!("{ST}/goals/{{id}}/try"), "station:studio", "see_how_the_thanks_look", |c| async move {
        let g: Goal = c.own().await?;
        let i: Named = c.json_in().await?;
        c.engine().try_thanks(&g, clip(&one_line(&i.name), 40));
        c.ok()
    });
    r.on("GET", &format!("{ST}/gifts"), "station:studio", "who_gave_something", |c| async move {
        let sql = "WHERE station_id = $1 AND ($2::bigint = 0 OR goal_id = $2) ORDER BY id DESC LIMIT 500";
        c.json(&c.app.db.all::<Gift>(sql, &[&c.st.id, &c.q_int("goal", 0, i32::MAX as i64)]).await?)
    });
    r.on("POST", &format!("{ST}/gifts"), "station:studio", "write_down_a_gift", add_gift);
    r.on("PUT", &format!("{ST}/gifts/{{id}}"), "station:studio", "change_a_gift", change_gift);
    r.on("DELETE", &format!("{ST}/gifts/{{id}}"), "station:studio", "remove_a_gift", |c| async move {
        let g = gift_of(&c).await?;
        c.app.db.delete::<Gift>(g.id).await?;
        c.audit("delete", "gift", g.id, &g.name, Map::new()).await;
        c.engine().goal_changed().await;
        c.ok()
    });
    r.on("GET", &format!("{ST}/gifts/services"), "station:webhooks", "the_services_that_tell_about_gifts", |c| async move { door_says(&c, false).await });
    r.on("PUT", &format!("{ST}/gifts/services"), "station:webhooks", "write_the_keys_of_the_services", save_door);
    r.on("POST", &format!("{ST}/gifts/services"), "station:webhooks", "new_addresses_for_the_services", |c| async move {
        c.audit("update", "gift", c.st.id, "", Map::new()).await;
        door_says(&c, true).await
    });
    r.public("GET", "/goal", "what_the_station_needs_money_for", true, |c| async move { c.json(&c.engine().public_goal().await) });
    r.public("POST", "/gifts/{service}/{key}", "a_service_tells_about_a_gift", true, gift_arrives);
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Named {
    name: String,
}

// ---------------------------------------------------------------- quizzes

impl Resource for Quiz {
    const PATH: &'static str = "quizzes";
    const PERM: &'static str = "studio";
    const CLASS: &'static str = "quiz";

    fn name(&self) -> String {
        self.question.clone()
    }

    fn hide(&mut self) {
        self.answers.clear();
        if let Some(w) = &mut self.winner {
            w.contact.clear();
        }
    }

    async fn defaults(_: &Ctx, q: &mut Self) -> Result<(), Fault> {
        (q.mode, q.minutes, q.chat, q.video, q.contact) = ("draw".into(), 10, true, true, true);
        Ok(())
    }

    async fn check(_: &Ctx, old: Option<&Self>, q: &mut Self) -> Result<(), Fault> {
        if old.is_some_and(|o| o.status == "open") {
            return Err(bad("close_the_quiz_before_changing_it"));
        }
        let was = old.cloned().unwrap_or_default();
        q.status = if old.is_some() { was.status } else { "draft".into() };
        (q.opened_at, q.closes_at, q.closed_at, q.winner_id, q.passed) = (was.opened_at, was.closes_at, was.closed_at, was.winner_id, was.passed);
        check_quiz(q).map_err(Fault::told)
    }

    async fn leaving(c: &Ctx, q: &Self) -> Then {
        if q.status == "open" {
            let _ = c.engine().close_quiz(q.id).await;
        }
        None
    }

    async fn show(c: &Ctx, l: &mut [Self]) -> Result<(), Fault> {
        let ids: Vec<i64> = l.iter().map(|q| q.id).collect();
        let sql = "SELECT quiz_id, count(*), count(*) FILTER (WHERE \"right\") FROM quiz_answers WHERE quiz_id = ANY ($1) GROUP BY 1";
        let n: HashMap<i64, (i64, i64)> = c.app.db.rows(sql, &[&ids]).await?.iter().map(|r| (r.get(0), (r.get(1), r.get(2)))).collect();
        for q in l {
            (q.total, q.right) = n.get(&q.id).copied().unwrap_or_default();
            c.app.quiz_winner(q).await?;
        }
        Ok(())
    }
}

async fn quiz_said(c: Ctx, q: Quiz) -> Answer {
    c.audit("update", "quiz", q.id, &q.question, Map::new()).await;
    c.json(&shown(&c, q).await?)
}

async fn answer_quiz(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        name: String,
        contact: String,
        text: String,
    }
    let i: In = c.json_in().await?;
    if i.name.trim().is_empty() {
        return Err(bad("write_your_name"));
    }
    if !c.s.limit.allow(&format!("quiz:{}", c.net()), 20, Duration::from_secs(600)) {
        return Err(slow());
    }
    let a = QuizAnswer { who: format!("page {}", c.ip_hash()), name: i.name, contact: i.contact, text: i.text, place: "page".into(), ..Default::default() };
    match c.engine().guess(c.id("id"), a).await.map_err(Fault::told)? {
        Some(won) => c.json(&json!({"won": won})),
        None => Err(bad("you_have_already_answered")),
    }
}

// ---------------------------------------------------------------- the weekly chart

async fn chart(c: Ctx) -> Answer {
    let e = c.engine();
    let mut now: Vec<ChartRow> = e.chart_now().await?;
    let mut weeks: Vec<ChartWeek> = c.app.db.all("WHERE station_id = $1 ORDER BY made_at DESC LIMIT 12", &[&c.st.id]).await?;
    e.chart_art(&mut now).await?;
    for w in &mut weeks {
        e.chart_art(&mut w.rows).await?;
    }
    c.json(&json!({"now": now, "weeks": weeks, "next": e.next_chart(), "voices": c.app.bots_on()}))
}

/// Broadcasts it now: the last one that was closed or, without, the one of these days.
async fn air_chart(c: Ctx) -> Answer {
    let e = c.engine();
    let last = match e.last_chart().await? {
        None => e.close_chart().await?,
        w => w,
    };
    let Some(mut w) = last else { return Err(bad("nobody_has_voted_this_week")) };
    if !e.running() {
        return Err(bad("the_station_isnt_on_air"));
    }
    if c.st.chart.voice.is_empty() || !c.app.bots_on() {
        e.air_chart(&mut w).await.map_err(Fault::told)?;
    } else {
        e.air_chart_later(w); // the voice needs some time
    }
    c.audit("update", "station", c.st.id, &note("the_weekly_chart_goes_on_air", &[]), Map::new()).await;
    c.ok()
}

async fn public_chart(c: Ctx) -> Answer {
    if !c.st.chart.enabled {
        return c.json(&Value::Null);
    }
    let e = c.engine();
    let Some(mut w) = e.last_chart().await? else { return c.json(&json!({"rows": [], "next": e.next_chart()})) };
    e.chart_art(&mut w.rows).await?;
    // How many votes it takes is not everybody's business.
    let row = |r: &ChartRow| json!({"place": r.place, "was": r.was, "weeks": r.weeks, "title": r.title, "artist": r.artist, "art": r.art});
    c.json(&json!({"rows": w.rows.iter().map(row).collect::<Vec<_>>(), "made_at": w.made_at, "next": e.next_chart()}))
}

// ---------------------------------------------------------------- what went on air

const DAYS_BACK: i64 = 92;

/// What went on air in a day, or where a title was in the last three months.
async fn day(c: Ctx) -> Answer {
    if c.st.hide_days || c.st.history_items == 0 {
        return Err(missing());
    }
    let (e, zone, now) = (c.engine(), c.zone(), Time::now());
    let today = now.at(&zone).date();
    let first = today.checked_sub(jiff::Span::new().days(DAYS_BACK)).unwrap_or(today);
    let start = |d: jiff::civil::Date| base::schedule::moment(d, 0, &zone);
    let find = c.q("find");
    let find = clip(find.trim(), 80);
    if !find.is_empty() {
        if !c.s.limit.allow(&format!("find:{}", c.net()), 60, Duration::from_secs(600)) {
            return Err(slow());
        }
        return c.json(&json!({"rows": e.aired(start(first), now, find).await?}));
    }
    let day = c.q("date").parse::<jiff::civil::Date>().ok().filter(|d| (first..=today).contains(d)).unwrap_or(today);
    let rows = e.aired(start(day), start(day.tomorrow().unwrap_or(day)), "").await?;
    let oldest = e.first_aired(start(first)).await.at(&zone).date();
    c.json(&json!({"date": day.to_string(), "today": today.to_string(), "first": oldest.to_string(), "rows": rows}))
}

// ---------------------------------------------------------------- goals and gifts

impl Resource for Goal {
    const PATH: &'static str = "goals";
    const PERM: &'static str = "studio";
    const CLASS: &'static str = "goal";

    fn name(&self) -> String {
        self.title.clone()
    }

    async fn defaults(c: &Ctx, g: &mut Self) -> Result<(), Fault> {
        g.currency = if matches!(&*c.app.settings().locale, "" | "en") { "USD" } else { "EUR" }.into();
        (g.page, g.video, g.thanks, g.ask, g.is_enabled) = (true, "sometimes".into(), true, true, true);
        Ok(())
    }

    async fn check(_: &Ctx, _: Option<&Self>, g: &mut Self) -> Result<(), Fault> {
        check_goal(g).map_err(Fault::told)
    }

    async fn saved(c: &Ctx, tx: &data::Tx, old: Option<&Self>, g: &mut Self) -> Result<(), Fault> {
        if old.is_some_and(|o| o.currency != g.currency) {
            // What was given in the new one counts now.
            tx.run("UPDATE gifts SET counts = CASE WHEN currency = $1 THEN amount ELSE 0 END WHERE goal_id = $2", &[&g.currency, &g.id]).await?;
        }
        if g.is_enabled {
            // One at a time.
            tx.run("UPDATE goals SET is_enabled = false WHERE station_id = $1 AND id <> $2 AND is_enabled", &[&c.st.id, &g.id]).await?;
        }
        Ok(())
    }

    async fn after(c: &Ctx, old: Option<&Self>, new: Option<&Self>) {
        if let (Some(g), None) = (old, new) {
            let _ = c.app.db.run("DELETE FROM gifts WHERE station_id = $1 AND goal_id = $2", &[&c.st.id, &g.id]).await;
        }
        c.engine().goal_changed().await;
    }

    async fn show(c: &Ctx, l: &mut [Self]) -> Result<(), Fault> {
        Ok(c.app.count_goals(l).await?)
    }
}

const MOST: i64 = 1_000_000_000_000;

async fn gift_of(c: &Ctx) -> Result<Gift, Fault> {
    c.app.db.one("WHERE station_id = $1 AND id = $2", &[&c.st.id, &c.id("id")]).await?.ok_or_else(missing)
}

async fn add_gift(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        name: String,
        text: String,
        amount: i64,
        shown: bool,
    }
    let i: In = c.json_in().await?;
    let Some(goal) = c.engine().goal().await?.0 else { return Err(bad("turn_on_a_goal_first")) };
    if !(0..=MOST).contains(&i.amount) || i.amount == 0 && i.name.trim().is_empty() {
        return Err(bad("write_an_amount"));
    }
    let g = Gave { name: i.name.clone(), text: i.text, amount: i.amount, currency: goal.currency, ..Default::default() };
    c.app.add_gift(c.st.id, "hand", g, Some(i.shown)).await?;
    c.audit("create", "gift", goal.id, &i.name, Map::new()).await;
    c.ok()
}

/// For who decides about a name, or counts what came in another currency.
async fn change_gift(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        name: Option<String>,
        counts: Option<i64>,
        shown: Option<bool>,
    }
    let (mut g, i) = (gift_of(&c).await?, c.json_in::<In>().await?);
    let counts = i.counts.unwrap_or(g.counts);
    if !(0..=MOST).contains(&counts) {
        return Err(bad("write_an_amount"));
    }
    let shown = i.shown.unwrap_or(g.shown);
    let show = shown && !g.shown;
    if let Some(n) = i.name {
        g.name = clip(&one_line(&n), 40).trim().into();
    }
    (g.counts, g.shown) = (counts, shown);
    c.app.db.update(&mut g, &["name", "counts", "shown"]).await?;
    c.audit("update", "gift", g.id, &g.name, Map::new()).await;
    if show {
        c.engine().show_gift(&mut g).await?
    } else {
        c.engine().goal_changed().await
    }
    c.json(&g)
}

/// The addresses for the services, and which secrets are there without showing them.
async fn door_says(c: &Ctx, renew: bool) -> Answer {
    let d = c.app.gift_door(c.st.id, renew).await?;
    let set = |v: &str| !v.is_empty() && !radio::locked(v);
    let at: Map<String, Value> = SERVICES.iter().map(|x| (x.to_string(), c.app.url(&format!("/api/public/{}/gifts/{x}/{}", c.st.short_name, d.key)).into())).collect();
    c.json(&json!({"addresses": at, "set": {"kofi": set(&d.kofi), "stripe": set(&d.stripe), "coffee": set(&d.coffee)}}))
}

async fn save_door(c: Ctx) -> Answer {
    let mut d = c.app.gift_door(c.st.id, false).await?;
    // What is missing stays, what is empty goes away.
    let i: HashMap<String, String> = c.json_in().await?;
    for (k, to) in [("kofi", &mut d.kofi), ("stripe", &mut d.stripe), ("coffee", &mut d.coffee)] {
        if let Some(v) = i.get(k) {
            *to = clip(v.trim(), 200).into();
        }
    }
    c.app.db.save(&mut d).await?;
    c.audit("update", "gift", c.st.id, "", Map::new()).await;
    door_says(&c, false).await
}

fn secret(d: GiftDoor, service: &str) -> String {
    match service {
        "kofi" => d.kofi,
        "stripe" => d.stripe,
        "coffee" => d.coffee,
        _ => String::new(),
    }
}

/// Where the services knock. They try again when they don't hear a yes, so a gift that is already there is a yes too.
async fn gift_arrives(c: Ctx) -> Answer {
    let service = c.piece("service").to_string();
    let knocks = || c.s.limit.allow(&format!("gift|{}", c.net()), 240, Duration::from_secs(60));
    if !SERVICES.contains(&&*service) || !knocks() {
        return Err(missing());
    }
    let Some(d) = c.app.knock(c.st.id, c.piece("key")).await? else {
        knocks();
        return Err(missing());
    };
    let b = c.bytes(256 << 10).await?;
    let secret = secret(d, &service);
    if radio::locked(&secret) {
        return Err(bad("invalid_data"));
    }
    match c.app.read_gift(&service, &secret, &c.head.headers, &b).await {
        Ok(Some(g)) => drop(c.app.add_gift(c.st.id, &service, g, None).await?),
        Ok(None) => {}
        Err(Wrong::Forged) => {
            tracing::warn!(station = c.st.id, service, "a gift that did not come from its service");
            return Err(missing());
        }
        Err(e) => {
            tracing::warn!(station = c.st.id, service, err = ?e, "a gift that was not understood");
            return Err(bad("invalid_data"));
        }
    }
    c.text("text/plain; charset=utf-8", "ok")
}
