//! The sound set by ear: one person moves it and hears it, and nobody else does until it is saved.

use crate::ws::{self, Ear, Mouth, Said};
use crate::{Ctx, Fault, Table, bad, denied};
use data::Media;
use radio::can_station;
use radio::tryout::{HZ, SPLIT};
use radio::tryout::{Trial, starts};
use serde::Deserialize;
use serde_json::{Value, json};

pub fn routes(r: &mut Table) {
    let at = |p: &str| format!("/api/stations/{{station}}/ear{p}");
    r.on("GET", &at(""), "station:view", "ready_made_sounds", |c| async move { c.json(&json!({"starts": starts(), "bands": HZ, "split": SPLIT})) });
    r.on("GET", &at("/try"), "station:view", "hear_a_sound_before_it_goes_on_air_websocket", |c| async move {
        if !["profile", "mounts"].iter().any(|p| can_station(c.me(), c.st.id, p)) {
            return Err(denied());
        }
        ws::open(c, 16 << 10, listen)
    });
}

/// What the page says: first a trial, then what changes in it.
#[derive(Default, Deserialize)]
#[serde(default)]
struct Ask {
    /// change, play
    r#type: String,
    #[serde(flatten)]
    trial: Trial,
}

fn check(t: &mut Trial) -> Result<(), Fault> {
    if !["", "plain", "ear"].contains(&&*t.sound) {
        return Err(bad("invalid_audio_setting"));
    }
    t.ear.kept();
    Ok(())
}

/// Plays music to one person. A binary message is a piece of sound, before and after: see `radio::tryout`.
async fn listen(c: Ctx, mut from: Ear, to: Mouth) {
    let Some(mut a) = from.first::<Ask>().await else { return };
    let begin = async {
        check(&mut a.trial)?;
        let there = "WHERE storage_id = $1 AND id = $2";
        if a.trial.media > 0 && c.app.db.count::<Media>(there, &[&c.st.media_storage_id, &a.trial.media]).await? == 0 {
            return Err(crate::missing());
        }
        Ok(c.engine().try_sound(c.me().id, &a.trial).await?)
    };
    let mut x = match begin.await {
        Ok(x) => x,
        Err(e) => return refuse(&c, &to, e).await,
    };
    let mut n = 0;
    loop {
        tokio::select! {
            said = from.next() => match said {
                None => return,
                Some(Said::Text(b)) => {
                    let Ok(mut a) = serde_json::from_slice::<Ask>(&b) else { continue };
                    if check(&mut a.trial).is_err() {
                        continue;
                    }
                    match &*a.r#type {
                        "change" => x.change(&a.trial),
                        "play" => drop(x.play(a.trial.media).await),
                        _ => {}
                    }
                }
                Some(_) => {}
            },
            piece = x.sound.recv() => {
                let Some(b) = piece else { return refuse(&c, &to, x.why().into()).await };
                if !to.sound(b.into()).await {
                    return;
                }
                if n % 3 == 0 {
                    let mut s = serde_json::to_value(x.state()).unwrap_or_default();
                    s["type"] = Value::from("state");
                    if !to.tell(&s).await {
                        return;
                    }
                }
                n += 1;
            }
        }
    }
}

async fn refuse(c: &Ctx, to: &Mouth, e: Fault) {
    to.tell(&json!({"type": "error", "message": c.say(&e.why)})).await;
    to.close(true).await;
}
