//! The listeners' room: what people write next to the player, and who keeps order.

use crate::ctx::{diff, patch_value, to_map};
use crate::{Answer, Ctx, Fault, Table, fault, missing, slow, studio};
use data::{RoomConfig, User};
use radio::{can_station, either, room};
use serde::Deserialize;
use serde_json::{Value, json};
use std::time::Duration;

pub fn routes(r: &mut Table) {
    let at = |p: &str| format!("/api/stations/{{station}}/room{p}");
    r.on("GET", &at(""), "station:room", "the_listeners_room_for_who_keeps_order", desk);
    r.on("GET", &at("/events"), "station:room", "real_time_updates_of_the_room", |c| async move { studio::room_events(&c) });
    r.on("POST", &at("/state"), "station:room", "stop_or_slow_down_the_room", state);
    r.on("POST", &at("/write"), "station:room", "write_in_the_room_as_the_station", write);
    r.on("POST", &at("/messages"), "station:room", "let_messages_through_or_delete_them", pass);
    r.on("POST", &at("/people/{id}"), "station:room", "mute_or_ban_somebody", person);
    r.on("POST", &at("/empty"), "station:room", "empty_the_room", |c| async move {
        c.engine().empty_room().await?;
        c.audit("action", "listeners_room", c.st.id, &base::note("the_room_was_emptied", &[]), Default::default()).await;
        c.ok()
    });
    r.on("GET", &at("/settings"), "station:profile", "settings_of_the_room", settings);
    r.on("PUT", &at("/settings"), "station:profile", "change_the_settings_of_the_room", |c| async move {
        let mut r = c.st.room.clone();
        patch_value(&mut r, c.change().await?)?;
        put(c, r).await
    });
    r.public("GET", "/room", "what_is_written_in_the_room", false, |c| async move {
        let (rules, lines) = c.engine().room_page().await?.ok_or_else(missing)?;
        c.json(&json!({"rules": rules, "lines": lines}))
    });
    r.public("POST", "/room/enter", "choose_a_nickname_for_the_room", false, enter);
    r.public("POST", "/room/messages", "write_in_the_room", false, say);
    r.public("POST", "/room/delete", "delete_what_one_wrote_in_the_room", false, leave);
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct In {
    key: String,
    nick: String,
    text: String,
    id: i64,
}

fn often(c: &Ctx, what: &str, most: usize, minutes: u64) -> Result<(), Fault> {
    if c.s.limit.allow(&format!("{what}|{}", c.net()), most, Duration::from_secs(minutes * 60)) { Ok(()) } else { Err(slow()) }
}

async fn enter(c: Ctx) -> Answer {
    let i: In = c.json_in().await?;
    if !c.st.room.enabled {
        return Err(missing());
    }
    // Behind one address there can be a whole school. The nicknames are not left to guess one by one either.
    often(&c, "room-enter", 60, 60)?;
    c.json(&json!({"key": c.engine().enter_room(&i.key, &i.nick, &c.ip_hash()).await?}))
}

async fn say(c: Ctx) -> Answer {
    let i: In = c.json_in().await?;
    if !c.st.room.enabled {
        return Err(missing());
    }
    often(&c, "room", 120, 10)?;
    match c.engine().say_in_room(&i.key, &i.text, &c.ip_hash()).await? {
        Some(m) => c.json(&json!({"id": m.id, "nick": m.nick, "text": m.text, "at": m.created_at, "shown": m.shown_at.is_some()})),
        None => Err(Fault { tag: "enter".into(), ..fault(409, "choose_your_nickname_again") }),
    }
}

/// It works with the room off too: people can always have what they wrote deleted.
async fn leave(c: Ctx) -> Answer {
    let i: In = c.json_in().await?;
    often(&c, "room", 120, 10)?;
    c.engine().leave_room(&i.key, i.id).await?;
    c.ok()
}

// ---------------------------------------------------------------- who keeps order

async fn desk(c: Ctx) -> Answer {
    let (d, r) = (c.engine().room_desk().await?, &c.st.room);
    c.json(&json!({"enabled": r.enabled, "free": r.free, "paused": r.paused, "slow": r.slow, "keep": r.keep,
        "waiting": d.waiting, "count": d.count, "lines": d.lines, "people": d.people}))
}

async fn state(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        paused: Option<bool>,
        slow: Option<i64>,
    }
    let i: In = c.json_in().await?;
    let mut r = c.st.room.clone();
    (r.paused, r.slow) = (i.paused.unwrap_or(r.paused), i.slow.unwrap_or(r.slow));
    put(c, r).await
}

async fn put(c: Ctx, mut r: RoomConfig) -> Answer {
    room::check(&mut r);
    let mut st = (*c.st).clone();
    let old = std::mem::replace(&mut st.room, r.clone());
    c.app.db.update(&mut st, &["room"]).await?;
    c.audit("update", "listeners_room", c.st.id, "", diff(&to_map(&old), &to_map(&r))).await;
    let e = c.engine();
    e.reload().await?;
    e.room_changed().await?;
    c.json(&r)
}

async fn write(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        text: String,
        /// With their own name, and not as the station.
        me: bool,
    }
    let i: In = c.json_in().await?;
    let name = if i.me { room::staff_name(&c.me().name, &c.st.name) } else { c.st.name.clone() };
    c.engine().staff_says(&name, &i.text).await?;
    c.ok()
}

async fn pass(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        ids: Vec<i64>,
        yes: bool,
    }
    let i: In = c.json_in().await?;
    c.engine().pass_room(&i.ids, i.yes).await?;
    c.ok()
}

async fn person(c: Ctx) -> Answer {
    /// Minutes, and days. Neither: they can write again.
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        mute: i64,
        ban: i64,
    }
    let i: In = c.json_in().await?;
    let (mute, ban) = (i.mute.clamp(0, 7 * 24 * 60) * 60, i.ban.clamp(0, 365) * 86400);
    c.engine().keep_order(c.id("id"), mute as f64, ban as f64).await?;
    // Without the nickname: the log is kept much longer than the room.
    let what = match (mute, ban) {
        (_, 1..) => "somebody_was_banned",
        (1.., _) => "somebody_was_muted",
        _ => "somebody_can_write_again",
    };
    c.audit("action", "listeners_room", c.st.id, &base::note(what, &[]), Default::default()).await;
    c.ok()
}

/// It also tells who keeps order, by name: the address of an account is nobody else's business.
async fn settings(c: Ctx) -> Answer {
    let mut r = c.st.room.clone();
    if r.keep == 0 {
        (r.keep, r.slow) = (24, 10); // as it starts
    }
    let all: Vec<User> = c.app.users("ORDER BY name, id", &[]).await?;
    let keepers: Vec<Value> =
        all.iter().filter(|u| can_station(u, c.st.id, "room")).map(|u| either(&u.name, u.email.split('@').next().unwrap_or_default()).into()).collect();
    c.json(&json!({"settings": r, "keepers": keepers}))
}
