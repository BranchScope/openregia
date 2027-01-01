//! The shifts of the DJs. They have no account in the management area: they show the username and the password they go live with, every
//! time, and never in an address.

use crate::{Answer, Ctx, Fault, Table, board, missing, slow};
use data::{BoardItem, DjChat, Streamer, Time};
use radio::live::dj_name;
use radio::{Turn, same};
use serde::Deserialize;
use serde_json::json;
use std::time::Duration;

const TEN: Duration = Duration::from_secs(600);

#[derive(Default, Deserialize)]
#[serde(default)]
pub struct Ask {
    pub user: String,
    pub password: String,
    id: i64,
    start: Time,
    note: String,
    minutes: i64,
}

pub fn routes(r: &mut Table) {
    const BASE: &str = "/api/public/{station}/studio/shifts";
    r.on("POST", BASE, "public", "the_shifts_of_a_dj", |c| async move {
        let q: Ask = c.json_in().await?;
        let d = c.dj(&q.user, &q.password, false).await?;
        view(&c, &d).await
    });
    for (what, summary) in [
        ("ask", "look_for_somebody_who_takes_a_shift"),
        ("take", "take_a_shift_or_keep_ones_own"),
        ("remind", "when_to_be_reminded_of_a_shift"),
        ("telegram", "connect_telegram_for_the_reminders"),
        ("done", "a_dj_says_that_something_is_done"),
        ("hand", "a_dj_leaves_something_for_the_next_shift"),
    ] {
        r.on("POST", &format!("{BASE}/{what}"), "public", summary, move |c| does(c, what));
    }
    r.on("GET", "/api/public/{station}/shifts/{id}/{key}", "public", "the_shifts_of_a_dj_as_a_calendar", calendar);
    // For who runs the station.
    r.on("GET", "/api/stations/{station}/shifts", "station:view", "the_shifts_of_the_djs", |c| async move {
        let now = Time::now();
        c.json(&c.app.turns(c.st.id, 0, now, now.days(c.q_int("days", 14, 60).max(1))).await?)
    });
    r.on("POST", "/api/stations/{station}/shifts/{id}/give", "station:streamers", "choose_who_takes_a_shift", give);
}

impl Ctx {
    /// The DJ who shows these. With `now`, only one who could go live at this moment.
    pub async fn dj(&self, user: &str, password: &str, now: bool) -> Result<Streamer, Fault> {
        let who = format!("dj|{}", self.net());
        if !self.s.limit.allow(&who, 10, TEN / 2) {
            return Err(slow());
        }
        let d = if now { self.app.auth_streamer(self.st.id, user, password).await } else { self.app.known_streamer(self.st.id, user, password).await };
        let d = d.map_err(|e| Fault { code: 403, why: e, tag: "".into() })?;
        self.s.limit.reset(&who);
        Ok(d)
    }
}

async fn does(c: Ctx, what: &'static str) -> Answer {
    let q: Ask = c.json_in().await?;
    let d = c.dj(&q.user, &q.password, false).await?;
    if !c.s.limit.allow(&format!("shift|{}", d.id), 30, TEN) {
        return Err(slow());
    }
    match what {
        "ask" => c.app.ask_swap(&d, q.start, &q.note).await?,
        "take" => c.app.take_shift(&d, q.id).await?,
        "telegram" => return c.json(&json!({"url": c.s.dj_invite(&d)?})),
        "done" => {
            let sql = "WHERE station_id = $1 AND id = $2 AND (kind = 'shift' OR streamer_id = $3)";
            let x: Option<BoardItem> = c.app.db.one(sql, &[&c.st.id, &q.id, &d.id]).await?;
            board::tick(&c, x.ok_or_else(missing)?, true, dj_name(&d)).await?;
        }
        "hand" => {
            let (text, by_name) = (radio::clean(&q.note), dj_name(&d).to_string());
            let mut x = BoardItem { station_id: c.st.id, kind: "shift".into(), text, by_name, created_at: Time::now(), ..Default::default() };
            board::check(&c, &mut x).await?;
            board::add(&c, &mut x, d.id).await?;
        }
        // No more messages.
        _ if q.minutes < 0 => drop(c.app.db.run("DELETE FROM dj_chats WHERE streamer_id = $1", &[&d.id]).await?),
        _ => drop(c.app.db.run("UPDATE streamers SET remind_minutes = $2 WHERE id = $1", &[&d.id, &q.minutes.min(24 * 60)]).await?),
    }
    c.app.bus.tell(c.st.id, "shifts", &(), false);
    let d = c.app.db.get(d.id).await?.ok_or_else(missing)?;
    view(&c, &d).await
}

async fn view(c: &Ctx, d: &Streamer) -> Answer {
    let (now, id) = (Time::now(), c.st.id);
    let open: Vec<Turn> = c.app.turns(id, 0, now, now.days(60)).await?.into_iter().filter(|t| t.asking != 0 && t.dj != d.id).collect();
    let chats = c.app.db.count::<DjChat>("WHERE streamer_id = $1", &[&d.id]).await?;
    let board = board::open_items(c, "b.kind = 'shift' OR b.streamer_id = $2", &[&d.id]).await?;
    c.json(&json!({
        "name": dj_name(d), "board": board, "turns": c.app.turns(id, d.id, now, now.days(28)).await?, "open": open,
        "calendar": format!("/api/public/{}/shifts/{}/{}.ics", c.st.short_name, d.id, c.app.shifts_key(d)),
        "bot": c.app.telegram_name(), "connected": chats > 0, "remind_minutes": d.remind_minutes, "timezone": c.st.timezone,
    }))
}

async fn calendar(c: Ctx) -> Answer {
    if !c.s.limit.allow(&format!("ics|{}", c.net()), 60, TEN) {
        return Err(slow());
    }
    let d: Streamer = c.own().await?;
    if !d.is_active || !same(c.piece("key").trim_end_matches(".ics"), &c.app.shifts_key(&d)) {
        return Err(missing());
    }
    c.set(http::header::CACHE_CONTROL, "private, max-age=600");
    c.text("text/calendar; charset=utf-8", c.app.shifts_calendar(&d).await?)
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Give {
    dj: i64,
}

async fn give(c: Ctx) -> Answer {
    let q: Give = c.json_in().await?;
    let d: Option<Streamer> = c.app.db.one("WHERE station_id = $1 AND is_active AND id = $2", &[&c.st.id, &q.dj]).await?;
    c.app.take_shift(&d.ok_or_else(missing)?, c.id("id")).await?;
    c.app.bus.tell(c.st.id, "shifts", &(), false);
    c.ok()
}
