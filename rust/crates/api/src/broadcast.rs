//! Going on air, what is going on, and the queue.

use crate::events::{Hello, flow};
use crate::stations::view;
use crate::{Answer, Ctx, Fault, Table, bad};
use base::note;
use radio::{Engine, can_global, tail};
use serde_json::{Map, Value, json};
use std::collections::HashSet;
use std::sync::{Arc, LazyLock, Mutex};
use std::time::Duration;
use tokio::time::{Instant, sleep, timeout};

const STATION: &str = "/api/stations/{station}";

pub fn routes(r: &mut Table) {
    let at = |s: &str| format!("{STATION}/{s}");
    let mut does = |what: &'static str, summary: &'static str| {
        r.on("POST", &at(what), "station:broadcast", summary, move |c| async move {
            act(&c, &c.app.engine(c.st.id), what).await?;
            c.audit("action", "broadcast", "", &note(summary, &[]), Map::new()).await;
            c.ok()
        });
    };
    does("start", "go_on_air");
    does("stop", "stop_broadcasting");
    does("restart", "apply_the_changes");
    does("skip", "skip_the_track");
    does("check", "check_the_audio_configuration");
    does("kick-dj", "disconnect_the_dj");
    r.on("GET", &at("overview"), "station:view", "overview_on_air_listeners_live_show", overview);
    r.on("POST", &at("checkup"), "station:broadcast", "try_everything", check_up);
    r.on("GET", &at("health"), "station:view", "station_checks", |c| async move { c.json(&c.app.engine(c.st.id).health().await?) });
    r.on("GET", &at("transmission"), "super", "live_transmission_data", transmission);
    r.on("GET", &at("logs"), "station:logs", "audio_engine_log", |c| async move { c.json(&json!({"text": tail(&c.app.engine(c.st.id).log_path(), 200_000)})) });
    r.on(
        "GET",
        &at("config"),
        "global:stations",
        "generated_audio_configuration",
        |c| async move { c.json(&json!({"text": c.app.engine(c.st.id).configuration().await?})) },
    );
    r.on("GET", &at("queue"), "station:view", "next_tracks", |c| async move { c.json(&c.app.engine(c.st.id).queue().await?) });
    r.on("DELETE", &at("queue/{id}"), "station:broadcast", "remove_from_the_queue", |c| async move {
        c.app.engine(c.st.id).queue_remove(c.id("id")).await?;
        c.ok()
    });
    r.on("DELETE", &at("queue"), "station:broadcast", "rebuild_the_queue", |c| async move {
        c.app.engine(c.st.id).queue_clear().await;
        c.ok()
    });
    r.on("PUT", &at("queue/order"), "station:broadcast", "reorder_the_queue", |c| async move {
        c.app.engine(c.st.id).queue_move(&c.json_in::<Vec<i64>>().await?).await?;
        c.ok()
    });
}

async fn act(c: &Ctx, e: &Arc<Engine>, what: &str) -> Result<(), Fault> {
    let done = match what {
        "start" => e.start().await,
        "stop" => {
            e.stop().await;
            Ok(())
        }
        "restart" => e.restart().await,
        "skip" => e.skip().await,
        "check" => e.check_configuration().await,
        _ => {
            let ban = if c.q("ban") == "1" { c.st.disconnect_ban.max(60) } else { 0 };
            return if e.kick_live(ban).await { Ok(()) } else { Err(bad("no_dj_is_live")) };
        }
    };
    done.map_err(Fault::told)
}

async fn overview(c: Ctx) -> Answer {
    let e = c.app.engine(c.st.id);
    let n = c.app.hub.count(c.st.id);
    let names: HashSet<String> = e.mounts().iter().map(|m| m.name.clone()).collect();
    // The addresses go with the name of the station; the parts of the automatic quality do not.
    let per = c.app.hub.per_mount(c.st.id);
    let per: Map<String, Value> = per.iter().map(|(k, v)| (if names.contains(k) { format!("{}/{k}", c.st.short_name) } else { k.clone() }, json!(v))).collect();
    let on_air = e.deck.lock().await.now.clone();
    c.json(&json!({
        "station": view(c.me(), &c.st, &e), "status": e.status(), "nowplaying": e.now_playing().await, "on_air": on_air,
        "live": e.live().map(|l| l.view()), "listeners": n.total, "unique": n.unique, "mounts": per, "elsewhere": c.elsewhere(),
    }))
}

async fn check_up(c: Ctx) -> Answer {
    static CHECKING: LazyLock<Mutex<HashSet<i64>>> = LazyLock::new(Default::default);
    struct One(i64);
    impl Drop for One {
        fn drop(&mut self) {
            CHECKING.lock().unwrap().remove(&self.0);
        }
    }
    if !CHECKING.lock().unwrap().insert(c.st.id) {
        return Err(bad("a_check_up_is_already_running"));
    }
    let _one = One(c.st.id);
    c.json(&c.app.engine(c.st.id).check_up(can_global(c.me(), "settings")).await?)
}

/// Follows what goes out of a station: everything once a second, the levels ten times.
async fn transmission(c: Ctx) -> Answer {
    let e = c.app.engine(c.st.id);
    let accept = c.head.headers.get(http::header::ACCEPT).and_then(|v| v.to_str().ok()).unwrap_or_default();
    if !accept.contains("text/event-stream") {
        return c.json(&e.transmission().await?);
    }
    flow(&c, Hello::default(), move |out| async move {
        let second = Duration::from_secs(1);
        let round = |v: f64| (v * 10.0).round() / 10.0;
        loop {
            if !out.say("state", &e.transmission().await.ok()).await {
                return;
            }
            let Some(mut m) = e.levels() else {
                sleep(second).await;
                continue;
            };
            let mut sent = Instant::now();
            while let Ok(Ok(())) = timeout(second * 3, m.changed()).await {
                let l = *m.borrow_and_update();
                if !out.say("levels", &json!({"left": round(l.left), "right": round(l.right), "loudness": round(l.loudness), "full": l.full})).await {
                    return;
                }
                if sent.elapsed() >= second {
                    sent = Instant::now();
                    if !out.say("state", &e.transmission().await.ok()).await {
                        return;
                    }
                }
            }
        }
    })
}
