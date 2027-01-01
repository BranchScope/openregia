//! Whom to tell about what happens on air, and what to do by itself when it does. And the alarms of the listeners.

use crate::auth::valid_url;
use crate::crud::{Resource, register};
use crate::outputs::{HIDDEN, same_host};
use crate::{Answer, Ctx, Fault, Table, bad, bad_with, denied, missing, slow};
use base::err;
use data::{Alarm, Automation, Time, Webhook};
use radio::push::{MAX_ALARMS, next_ring, push_allowed};
use radio::webhooks::{WEBHOOK_TYPES, triggers, webhook_type};
use radio::{can_station, either};
use serde::Deserialize;
use serde_json::json;
use std::time::Duration;

pub fn routes(r: &mut Table) {
    r.on("GET", "/api/webhook-types", "user", "types_of_integration", |c| async move { c.json(&json!({"types": &*WEBHOOK_TYPES, "triggers": triggers()})) });
    register::<Webhook>(r);
    r.on("POST", "/api/stations/{station}/webhooks/{id}/test", "station:webhooks", "test_the_integration", |c| async move {
        let w: Webhook = c.own().await?;
        match c.app.test_webhook(&w).await {
            Ok(()) => c.ok(),
            Err(e) => Err(bad_with(err("sending_failed_error", &[("error", &e.pack())]))),
        }
    });
    register::<Automation>(r);
    r.on("POST", "/api/stations/{station}/automations/{id}/run", "station:webhooks", "try_an_automation", |c| async move {
        let x: Automation = c.own().await?;
        let (id, name) = (x.id, x.name.clone());
        c.app.run_automation(x).await.map_err(Fault::told)?;
        c.audit("action", "automation", id, &name, Default::default()).await;
        c.ok()
    });
    r.on("POST", "/api/public/{station}/alarms", "public", "the_alarms_of_a_listener", alarms);
}

impl Resource for Webhook {
    const PATH: &'static str = "webhooks";
    const PERM: &'static str = "webhooks";
    const CLASS: &'static str = "integration";

    fn name(&self) -> String {
        self.name.clone()
    }

    fn hide(&mut self) {
        self.config.clear(); // the address of a Discord channel is as good as its password
    }

    async fn defaults(_: &Ctx, w: &mut Self) -> Result<(), Fault> {
        w.is_enabled = true;
        Ok(())
    }

    async fn check(c: &Ctx, old: Option<&Self>, w: &mut Self) -> Result<(), Fault> {
        let t = webhook_type(&w.r#type).ok_or_else(|| bad("unknown_type_of_integration"))?;
        let was = |k: &str| old.and_then(|o| o.config.get(k)).map(|s| &**s).unwrap_or_default();
        let is = |w: &Self, k: &str| w.config.get(k).cloned().unwrap_or_default();
        let moved = old.is_some_and(|o| o.r#type != w.r#type || t.fields.iter().any(|f| f.r#type == "url" && !same_host(was(f.key), &is(w, f.key))));
        for f in &t.fields {
            if f.r#type == "password" && is(w, f.key) == HIDDEN {
                let secret = was(f.key);
                if moved && !secret.is_empty() {
                    return Err(bad("type_the_secret_again")); // it would go to whoever is at the new address
                }
                w.config.insert(f.key.into(), secret.into());
            }
            let v = is(w, f.key);
            if f.required && v.trim().is_empty() {
                return Err(bad_with(err("fill_in_the_field_name", &[("name", &f.label)])));
            }
            if f.r#type == "url" && !v.is_empty() {
                valid_url(&v)?;
                c.app.check_address(&v).await?;
            }
        }
        w.name = either(w.name.trim(), &t.name).into();
        w.last_error.clear();
        Ok(())
    }

    /// The secret keys never go back to the browser.
    async fn show(_: &Ctx, l: &mut [Self]) -> Result<(), Fault> {
        for w in l {
            if w.config.values().any(|v| radio::locked(v)) {
                w.config.clear(); // to be typed again, or opened with the key it was sealed with
            }
            for f in webhook_type(&w.r#type).map(|t| &*t.fields).unwrap_or_default().iter().filter(|f| f.r#type == "password") {
                if let Some(v) = w.config.get_mut(f.key).filter(|v| !v.is_empty()) {
                    *v = HIDDEN.into();
                }
            }
        }
        Ok(())
    }
}

const MOST: i64 = 50;

impl Resource for Automation {
    const PATH: &'static str = "automations";
    const PERM: &'static str = "webhooks";
    const CLASS: &'static str = "automation";

    fn name(&self) -> String {
        self.name.clone()
    }

    async fn defaults(_: &Ctx, x: &mut Self) -> Result<(), Fault> {
        (x.is_enabled, x.listeners) = (true, 50);
        Ok(())
    }

    async fn check(c: &Ctx, old: Option<&Self>, x: &mut Self) -> Result<(), Fault> {
        x.station_id = c.st.id;
        if old.is_none() && c.app.db.count::<Automation>("WHERE station_id = $1", &[&c.st.id]).await? >= MOST {
            return Err(bad_with(err("there_are_already_n_automations", &[("n", &MOST)])));
        }
        // It acts in the name of who writes it, and must not do what they could not do by hand.
        for t in &x.then {
            let need = match &*t.r#do {
                "track" | "announcement" => "broadcast",
                "playlist_on" | "playlist_off" => "playlists",
                "podcast" => "podcasts",
                _ => continue,
            };
            if !can_station(c.me(), c.st.id, need) && !old.is_some_and(|o| o.then.contains(t)) {
                return Err(denied());
            }
        }
        if let Some(last) = old.and_then(|o| o.last_run) {
            x.last_run = Some(last);
        }
        c.app.check_automation(x).await.map_err(Fault::told)?;
        x.last_error.clear();
        Ok(())
    }
}

/// What a browser says to be reached.
#[derive(Default, Deserialize)]
#[serde(default)]
pub struct Browser {
    pub endpoint: String,
    pub keys: Pair,
}

#[derive(Default, Deserialize)]
#[serde(default)]
pub struct Pair {
    pub p256dh: String,
    pub auth: String,
}

impl Browser {
    pub fn check(&self) -> Result<(), Fault> {
        if !push_allowed(&self.endpoint) || self.keys.p256dh.len() > 200 || self.keys.auth.len() > 100 {
            return Err(bad("this_browser_cannot_receive_alerts"));
        }
        Ok(())
    }
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Wake {
    #[serde(flatten)]
    from: Browser,
    set: Option<When>,
    delete: i64,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct When {
    clock: i64,
    days: Vec<i64>,
    timezone: String,
}

/// A listener chooses when the radio wakes them up. Nobody has to say who they are.
async fn alarms(c: Ctx) -> Answer {
    if !c.st.enable_public_page {
        return Err(missing());
    }
    if !c.s.limit.allow(&format!("alarms|{}", c.net()), 60, Duration::from_secs(600)) {
        return Err(slow());
    }
    let i: Wake = c.json_in().await?;
    i.from.check()?;
    let (db, at) = (&c.app.db, &i.from.endpoint);
    if i.delete > 0 {
        db.run("DELETE FROM alarms WHERE station_id = $1 AND endpoint = $2 AND id = $3", &[&c.st.id, at, &i.delete]).await?;
    }
    let mine = async || db.all::<Alarm>("WHERE station_id = $1 AND endpoint = $2 ORDER BY clock, id", &[&c.st.id, at]).await;
    if let Some(x) = i.set {
        if !(0..=2359).contains(&x.clock) || x.clock % 100 > 59 {
            return Err(bad("this_time_is_not_valid"));
        }
        if x.timezone.len() > 60 || jiff::tz::TimeZone::get(&x.timezone).is_err() {
            return Err(bad("unknown_time_zone"));
        }
        if mine().await?.len() as i64 >= MAX_ALARMS {
            return Err(bad_with(err("you_already_have_n_alarms", &[("n", &MAX_ALARMS)])));
        }
        if db.count::<Alarm>("WHERE station_id = $1", &[&c.st.id]).await? >= 20000 {
            return Err(slow());
        }
        let mut new = Alarm {
            station_id: c.st.id,
            endpoint: at.clone(),
            key: i.from.keys.p256dh.clone(),
            auth: i.from.keys.auth.clone(),
            locale: c.lang.clone(),
            clock: x.clock,
            days: (1..=7).filter(|d| x.days.contains(d)).collect(),
            timezone: x.timezone,
            created_at: Time::now(),
            ..Default::default()
        };
        db.insert(&mut new).await?;
    }
    let l = mine().await?;
    c.json(&l.iter().map(|l| json!({"id": l.id, "clock": l.clock, "days": l.days, "next": next_ring(l, Time::now()).unwrap_or_default()})).collect::<Vec<_>>())
}
