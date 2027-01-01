//! The team's board. Whoever may see the station reads it, writes on it and ticks what is done. What somebody wrote is changed only by them,
//! or by who runs the station.

use crate::ctx::{diff, to_map};
use crate::{Answer, Ctx, Fault, Table, bad, missing, slow};
use data::{BoardItem, Episode, Media, Streamer, Time};
use jiff::civil::Date;
use radio::board::{OPEN, called};
use radio::{can_station, clean, clip, said};
use serde::{Deserialize, Serialize};
use serde_json::json;
use std::time::Duration;

/// Of those that are done, how many are shown.
const DONE: i64 = 50;

pub fn routes(r: &mut Table) {
    let at = |p: &str| format!("/api/stations/{{station}}/board{p}");
    r.on("GET", &at(""), "station:view", "the_board_of_the_team", |c| async move {
        let open = open_items(&c, "TRUE", &[]).await?;
        let done = views(&c, "b.done_at IS NOT NULL", "b.done_at DESC", DONE, &[]).await?;
        c.json(&json!({"open": open, "done": done, "me": c.me().id}))
    });
    r.on("GET", &at("/people"), "station:view", "who_can_be_asked_to_do_something", |c| async move { c.json(&c.app.board_people(c.st.id).await?) });
    r.on("POST", &at(""), "station:view", "add_something_to_the_board", |c| async move {
        let me = c.me();
        let mut x = BoardItem { station_id: c.st.id, by_id: me.id, by_name: called(me).into(), created_at: Time::now(), ..Default::default() };
        take(&c, &mut x).await?;
        add(&c, &mut x, 0).await?;
        c.json(&x)
    });
    r.on("PUT", &at("/{id}"), "station:view", "change_something_on_the_board", change);
    r.on("PUT", &at("/{id}/done"), "station:view", "say_that_something_is_done", |c| async move {
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct In {
            done: bool,
        }
        let i: In = c.json_in().await?;
        tick(&c, c.own().await?, i.done, called(c.me())).await?;
        c.ok()
    });
    r.on("DELETE", &at("/{id}"), "station:view", "take_something_off_the_board", |c| async move {
        let x = mine(&c).await?;
        c.app.db.delete::<BoardItem>(x.id).await?;
        c.audit("delete", "board_item", x.id, clip(&x.text, 60), Default::default()).await;
        changed(&c, x.id);
        c.ok()
    });
}

/// What is written, with the names.
#[derive(Serialize)]
pub struct View {
    #[serde(flatten)]
    item: BoardItem,
    who: String,
    track: Option<Track>,
    episode: Option<About>,
    /// Whoever asks may change it.
    mine: bool,
}

#[derive(Serialize)]
struct Track {
    id: i64,
    title: String,
    artist: String,
}

#[derive(Serialize)]
struct About {
    id: i64,
    title: String,
    podcast_id: i64,
}

type Args<'a> = &'a [&'a (dyn data::ToSql + Sync)];

/// What is not done. The station is $1.
pub async fn open_items(c: &Ctx, which: &str, more: Args<'_>) -> Result<Vec<View>, Fault> {
    views(c, &format!("b.done_at IS NULL AND ({which})"), "b.day = '', b.day, b.id DESC", OPEN + 100, more).await
}

async fn views(c: &Ctx, which: &str, order: &str, most: i64, more: Args<'_>) -> Result<Vec<View>, Fault> {
    let sql = format!(
        "SELECT b.id, coalesce(nullif(u.name, ''), split_part(u.email, '@', 1), nullif(d.display_name, ''), d.username, ''),
            m.id, coalesce(nullif(m.title, ''), m.path, ''), coalesce(m.artist, ''), e.id, coalesce(e.title, ''), coalesce(e.podcast_id, 0)
        FROM board_items b LEFT JOIN users u ON u.id = b.user_id LEFT JOIN streamers d ON d.id = b.streamer_id
            LEFT JOIN media m ON m.id = b.media_id LEFT JOIN episodes e ON e.id = b.episode_id
        WHERE b.station_id = $1 AND {which} ORDER BY {order} LIMIT {most}"
    );
    let mut args: Vec<&(dyn data::ToSql + Sync)> = vec![&c.st.id];
    args.extend(more);
    let rows = c.app.db.rows(&sql, &args).await?;
    let ids: Vec<i64> = rows.iter().map(|r| r.get(0)).collect();
    let mut items: std::collections::HashMap<i64, BoardItem> = c.app.db.all::<BoardItem>("WHERE id = ANY($1)", &[&ids]).await?.into_iter().map(|x| (x.id, x)).collect();
    let view = |r: &data::Row| {
        let item = items.remove(&r.get(0))?;
        Some(View {
            mine: c.user.is_some() && may_change(c, &item),
            who: r.get(1),
            track: r.get::<_, Option<i64>>(2).map(|id| Track { id, title: r.get(3), artist: r.get(4) }),
            episode: r.get::<_, Option<i64>>(5).map(|id| About { id, title: r.get(6), podcast_id: r.get(7) }),
            item,
        })
    };
    Ok(rows.iter().filter_map(view).collect())
}

fn may_change(c: &Ctx, x: &BoardItem) -> bool {
    x.by_id == c.me().id || can_station(c.me(), c.st.id, "profile")
}

/// One that this person may change.
async fn mine(c: &Ctx) -> Result<BoardItem, Fault> {
    let x: BoardItem = c.own().await?;
    if may_change(c, &x) { Ok(x) } else { Err(bad("only_who_wrote_it_can_change_it")) }
}

fn changed(c: &Ctx, id: i64) {
    c.app.bus.tell(c.st.id, "board", &json!({"id": id}), false);
}

/// Looks at what people wrote. Everything it names has to be of this station.
pub async fn check(c: &Ctx, x: &mut BoardItem) -> Result<(), Fault> {
    x.text = clip(x.text.trim(), 2000).into();
    if x.text.is_empty() {
        return Err(bad("write_something_first"));
    }
    if !["todo", "shift", "note"].contains(&&*x.kind) {
        return Err(bad("invalid_data"));
    }
    if x.kind == "note" {
        (x.user_id, x.streamer_id, x.day) = (None, None, String::new());
    }
    if !x.day.is_empty() && !x.day.parse::<Date>().is_ok_and(|d| d.to_string() == x.day) {
        return Err(bad("invalid_data"));
    }
    let (db, st) = (&c.app.db, &c.st);
    if let Some(u) = x.user_id {
        x.streamer_id = None;
        if !c.app.user_by_id(u).await?.is_some_and(|u| can_station(&u, st.id, "view")) {
            return Err(bad("this_person_does_not_work_here"));
        }
    }
    if let Some(d) = x.streamer_id
        && db.count::<Streamer>("WHERE id = $1 AND station_id = $2", &[&d, &st.id]).await? == 0
    {
        return Err(bad("this_person_does_not_work_here"));
    }
    if let Some(m) = x.media_id {
        x.episode_id = None;
        if db.count::<Media>("WHERE id = $1 AND storage_id = $2", &[&m, &st.media_storage_id]).await? == 0 {
            return Err(missing());
        }
    }
    if let Some(e) = x.episode_id
        && db.count::<Episode>("WHERE id = $1 AND podcast_id IN (SELECT id FROM podcasts WHERE station_id = $2)", &[&e, &st.id]).await? == 0
    {
        return Err(missing());
    }
    Ok(())
}

/// Fills an item with what was sent.
async fn take(c: &Ctx, x: &mut BoardItem) -> Result<(), Fault> {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        kind: String,
        text: String,
        day: String,
        user_id: Option<i64>,
        dj_id: Option<i64>,
        media_id: Option<i64>,
        episode_id: Option<i64>,
    }
    let i: In = c.json_in().await?;
    (x.kind, x.text, x.day) = (i.kind, clean(&i.text), i.day);
    (x.user_id, x.streamer_id, x.media_id, x.episode_id) = (i.user_id, i.dj_id, i.media_id, i.episode_id);
    check(c, x).await
}

fn often(c: &Ctx, user: i64, dj: i64) -> Result<(), Fault> {
    if c.s.limit.allow(&format!("board|{user}|{dj}"), 60, Duration::from_secs(600)) { Ok(()) } else { Err(slow()) }
}

/// Keeps something new and tells who has to act. Each message leaves the station, so there are not too many. It is written by somebody with
/// an account, or by that DJ.
pub async fn add(c: &Ctx, x: &mut BoardItem, by_dj: i64) -> Result<(), Fault> {
    often(c, x.by_id, by_dj)?;
    if c.app.db.count::<BoardItem>("WHERE station_id = $1 AND done_at IS NULL", &[&c.st.id]).await? >= OPEN {
        return Err(said!("the_board_is_full", "n" = OPEN).into());
    }
    if !x.day.is_empty() && x.day <= Time::now().at(&c.zone()).date().to_string() {
        x.reminded = x.day.clone(); // they read it now
    }
    c.app.db.insert(x).await?;
    c.audit("create", "board_item", x.id, clip(&x.text, 60), Default::default()).await;
    c.app.tell_board(x, by_dj).await?;
    changed(c, x.id);
    Ok(())
}

async fn change(c: Ctx) -> Answer {
    let mut x = mine(&c).await?;
    let old = x.clone();
    take(&c, &mut x).await?;
    if x.day < old.day {
        x.reminded.clear();
    }
    often(&c, c.me().id, 0)?;
    c.app.db.update(&mut x, &["kind", "text", "day", "user_id", "streamer_id", "media_id", "episode_id", "reminded"]).await?;
    c.audit("update", "board_item", x.id, clip(&x.text, 60), diff(&to_map(&old), &to_map(&x))).await;
    let who = |x: &BoardItem| (x.user_id, x.streamer_id);
    if who(&x) != (None, None) && who(&x) != who(&old) {
        c.app.tell_board(&x, 0).await?; // it is somebody else's now
    }
    changed(&c, x.id);
    c.json(&x)
}

pub async fn tick(c: &Ctx, mut x: BoardItem, done: bool, who: &str) -> Result<(), Fault> {
    if done == x.done_at.is_some() {
        return Ok(());
    }
    (x.done_at, x.done_by) = if done { (Some(Time::now()), who.into()) } else { (None, String::new()) };
    c.app.db.update(&mut x, &["done_at", "done_by"]).await?;
    changed(c, x.id);
    Ok(())
}
