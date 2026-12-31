//! Shared programs: the shows this radio lets others broadcast, and those it takes.

use crate::{Answer, Ctx, Fault, Table, bad, missing, slow};
use data::{GivenShow, Show, TakenShow};
use radio::{can_station, clip, one_line};
use serde::Deserialize;
use serde_json::Map;
use std::time::Duration;

const GIVEN: &str = "/api/stations/{station}/given";
const TAKEN: &str = "/api/stations/{station}/taken";

pub fn routes(r: &mut Table) {
    r.on("GET", GIVEN, "station:view", "shows_other_radios_may_broadcast", given);
    r.on("POST", GIVEN, "station:podcasts", "share_a_show_with_another_radio", give);
    r.on("DELETE", &format!("{GIVEN}/{{id}}"), "station:podcasts", "stop_sharing_a_show", stop);
    r.on("GET", TAKEN, "station:view", "shows_taken_from_other_radios", |c| async move {
        let mut l: Vec<TakenShow> = c.app.db.all("WHERE station_id = $1 ORDER BY id", &[&c.st.id]).await?;
        let on = c.engine().shared_on().map(|t| t.id);
        l.iter_mut().for_each(|t| t.on_air = Some(t.id) == on);
        c.json(&l)
    });
    r.on("POST", TAKEN, "station:playlists", "take_a_show_from_another_radio", take);
    r.on("PUT", &format!("{TAKEN}/{{id}}"), "station:playlists", "pause_a_show_of_another_radio", pause);
    r.on("DELETE", &format!("{TAKEN}/{{id}}"), "station:playlists", "leave_a_show_of_another_radio", |c| async move {
        let t = c.own::<TakenShow>().await?;
        c.app.db.delete::<TakenShow>(t.id).await?;
        c.engine().forget_taken();
        c.audit("delete", "shared_show", t.id, &named(&t), Map::new()).await;
        c.ok()
    });
    r.on("GET", "/api/shared/{key}", "public", "a_show_for_the_radio_that_takes_it", shared);
}

fn named(t: &TakenShow) -> String {
    format!("{} ({})", t.name, t.from)
}

async fn given(c: Ctx) -> Answer {
    let mut l: Vec<GivenShow> = c.app.db.all("WHERE station_id = $1 ORDER BY id", &[&c.st.id]).await?;
    let shows: Vec<Show> = c.app.db.all("WHERE station_id = $1", &[&c.st.id]).await?;
    // Who has the link can broadcast the show.
    let can = can_station(c.me(), c.st.id, "podcasts");
    for g in &mut l {
        g.name = shows.iter().find(|s| s.id == g.show_id).map(|s| s.name.clone()).unwrap_or_default();
        if can {
            g.link = c.app.given_link(g);
        }
        g.on_air &= g.seen_at.is_some_and(|t| t.ago() < 60.0);
    }
    c.json(&l)
}

async fn give(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        show_id: i64,
    }
    let q: In = c.json_in().await?;
    let sh: Show = c.app.db.one("WHERE station_id = $1 AND id = $2", &[&c.st.id, &q.show_id]).await?.ok_or_else(missing)?;
    if sh.playlists.is_empty() && sh.streamers.is_empty() {
        return Err(bad("give_the_show_its_times_first"));
    }
    let mut g = c.app.give_show(&sh).await?;
    (g.link, g.name) = (c.app.given_link(&g), sh.name);
    c.audit("create", "shared_show", g.id, &g.name, Map::new()).await;
    c.created(&g)
}

async fn stop(c: Ctx) -> Answer {
    let g = c.own::<GivenShow>().await?;
    let show = c.app.db.get::<Show>(g.show_id).await?.map(|s| s.name).unwrap_or_default();
    c.app.db.delete::<GivenShow>(g.id).await?;
    // Whoever is receiving it receives nothing more.
    c.engine().forget_parts();
    c.audit("delete", "shared_show", g.id, format!("{show} {}", g.partner).trim(), Map::new()).await;
    c.ok()
}

async fn take(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        link: String,
    }
    let t = c.engine().take_show(&c.json_in::<In>().await?.link).await.map_err(Fault::told)?;
    c.audit("create", "shared_show", t.id, &named(&t), Map::new()).await;
    c.created(&t)
}

async fn pause(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        is_enabled: Option<bool>,
    }
    let mut t = c.own::<TakenShow>().await?;
    t.is_enabled = c.json_in::<In>().await?.is_enabled.unwrap_or(t.is_enabled);
    c.app.db.update(&mut t, &["is_enabled"]).await?;
    c.engine().forget_taken();
    c.audit("update", "shared_show", t.id, &named(&t), Map::new()).await;
    c.json(&t)
}

/// Answers to the server of the other radio. The key in the address is all it needs, and all it gets.
async fn shared(c: Ctx) -> Answer {
    if !c.s.limit.allow(&format!("shared|{}", c.net()), 600, Duration::from_secs(600)) {
        return Err(slow());
    }
    let (mut g, sh) = c.app.given(c.piece("key")).await?.filter(|(_, s)| s.is_enabled).ok_or_else(missing)?;
    let name = one_line(&c.q("station"));
    let name = clip(&name, 120);
    if !name.is_empty() {
        let page = c.q("page");
        let page = if page.starts_with("https://") || page.starts_with("http://") { clip(&page, 300) } else { "" };
        c.app.shared_seen(&mut g, name.into(), page.into(), c.q_int("listeners", 0, 10_000_000), c.q("on") == "1").await?;
    }
    c.json(&c.app.engine(g.station_id).shared_show(&g, &sh).await?)
}
