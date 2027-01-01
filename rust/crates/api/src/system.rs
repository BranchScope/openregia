//! How the server is, its updates, and the move from AzuraCast.

use crate::{Answer, Ctx, Fault, Table, bad, denied, slow};
use base::note;
use data::Station;
use radio::{can_global, can_station, cores, disk, tail};
use serde::Deserialize;
use serde_json::{Map, Value, json};
use std::time::Duration;

pub fn routes(r: &mut Table) {
    crowd(r);
    r.on("GET", "/api/system/azuracast", "super", "progress_of_the_move", |c| async move { c.json(&c.app.azura_move()) });
    r.on("POST", "/api/system/azuracast", "super", "move_from_azuracast", |c| async move {
        c.app.move_from_azuracast(crate::send::reader(c.take_body().unwrap_or_default()), c.user.clone()).await?;
        c.json(&c.app.azura_move())
    });
    r.on("GET", "/api/system/updates", "super", "updates_of_openregia", |c| async move { c.json(&c.app.updates()) });
    r.on("POST", "/api/system/updates/check", "super", "look_for_updates_now", |c| async move {
        if !c.s.limit.allow("updates", 6, Duration::from_secs(600)) {
            return Err(slow());
        }
        let _ = c.app.check_updates().await; // what went wrong is in the answer
        c.json(&c.app.updates())
    });
    r.on("POST", "/api/system/updates", "super", "install_an_update", |c| async move {
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct In {
            version: String,
        }
        let i: In = c.json_in().await?;
        c.app.update_to(&i.version)?;
        c.audit("update", "system", "", &format!("{} → {}", radio::VERSION, i.version), Map::new()).await;
        c.ok()
    });
    r.on("POST", "/api/system/bots", "super", "turn_the_bots_on_or_off", |c| async move {
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct In {
            on: bool,
        }
        let i: In = c.json_in().await?;
        c.app.turn_bots(i.on)?;
        c.audit("update", "system", "", &format!("bots: {}", i.on), Map::new()).await;
        c.json(&c.app.updates())
    });
    r.on("GET", "/api/system/logs", "global:logs", "openregias_log", |c| async move { c.json(&json!({"text": tail(&c.app.path("openregia.log"), 200_000)})) });
    r.on("GET", "/api/system", "user", "server_status", status);
    r.on("GET", "/api/system/history", "user", "how_the_server_did_in_the_last_days", |c| async move {
        c.sees_server()?;
        c.json(&c.app.vitals(c.q("days").parse().unwrap_or(1)).await?)
    });
    r.on("GET", "/api/metrics", "user", "the_state_of_the_server_for_prometheus", |c| async move {
        c.sees_server()?;
        c.text("text/plain; version=0.0.4; charset=utf-8", c.app.metrics().await)
    });
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Crowd {
    station: i64,
    /// Mbit/s, towards the internet.
    line: i64,
}

fn crowd(r: &mut Table) {
    const AT: &str = "/api/system/crowd";
    r.on("GET", AT, "user", "how_many_listeners_the_server_can_take", |c| async move {
        c.sees_server()?;
        let s = c.app.crowd_state().await?;
        c.json(&json!({"line": s.line, "verdicts": s.verdicts(), "run": s.run, "work": c.app.crowd_work()}))
    });
    r.on("POST", AT, "global:settings", "try_with_pretend_listeners", |c| async move {
        let id = c.json_in::<Crowd>().await?.station;
        let there = c.app.db.get::<Station>(id).await?.is_some_and(|s| can_station(c.me(), s.id, "view"));
        if !there {
            return Err(bad("station_not_found"));
        }
        c.app.start_crowd(id)?;
        c.audit("action", "system", "", &note("trial_with_pretend_listeners", &[]), Map::new()).await;
        c.json(&c.app.crowd_work())
    });
    r.on("PUT", AT, "global:settings", "write_how_fast_the_line_is", |c| async move {
        let n = c.json_in::<Crowd>().await?.line;
        if !(0..=1_000_000).contains(&n) {
            return Err(bad("write_the_speed_in_mbit"));
        }
        c.app.set_line(n).await?;
        c.ok()
    });
    r.on("DELETE", AT, "global:settings", "stop_the_pretend_listeners", |c| async move {
        c.app.stop_test("crowd").await;
        c.json(&c.app.crowd_work())
    });
}

impl Ctx {
    pub fn sees_server(&self) -> Result<(), Fault> {
        if can_global(self.me(), "logs") || can_global(self.me(), "settings") { Ok(()) } else { Err(denied()) }
    }
}

async fn status(c: Ctx) -> Answer {
    c.sees_server()?;
    let mut warnings = c.app.warnings();
    warnings.extend(c.app.trial_trouble().await?);
    let l = c.app.load();
    let mut v = json!({
        "version": radio::VERSION, "started_at": c.app.started, "cpus": cores(), "net_in": l.came, "net_out": l.out, "cpu": l.cpu,
        "analysis_pending": c.app.jobs.pending(), "work": c.app.work(), "warnings": warnings, "mem_used": l.memory, "mem_total": l.total,
        "load": radio::waiting()[0],
    });
    if let Some((free, total, used)) = disk(&c.cfg().data) {
        (v["disk_free"], v["disk_total"], v["disk_used"]) = (free.into(), total.into(), used.into());
    }
    let mut l: Vec<Value> = vec![];
    for st in c.app.db.all::<Station>("ORDER BY name", &[]).await? {
        let (n, s) = (c.app.hub.count(st.id).total, c.app.engine(st.id).status());
        l.push(json!({"id": st.id, "uuid": st.uuid, "name": st.name, "short_name": st.short_name, "status": s, "listeners": n}));
    }
    v["stations"] = l.into();
    c.json(&v)
}
