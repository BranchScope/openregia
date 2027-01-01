//! Two servers for the same listeners. While it waits, the standby server also carries the addresses of the main one: a single
//! connection for each, and from there to whoever listens. The main server sends listeners there, and keeps counting them as its own.

use crate::hub::{Client, hash_of};
use crate::{App, Noted, Result};
use base::Time;
use serde::{Deserialize, Serialize};
use serde_json::json;
use std::collections::{HashMap, HashSet};
use std::sync::Arc;
use std::sync::atomic::Ordering;
use std::time::{Duration, Instant};
use url::Url;

/// How the other server calls itself when it takes an address from here: it is nobody's listener.
pub const SECOND: &str = "second server";
/// The numbers of who listens there begin here, far from those of who listens here.
pub const THERE: u64 = 1 << 40;
/// Without news for this long, nobody else is sent there.
const SURE: Duration = Duration::from_secs(15);
/// And after this, whoever was there is not any more.
const LOST: Duration = Duration::from_secs(25);

/// Who goes to the second server. It is chosen on the main one.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Share {
    pub on: bool,
    /// With so many listeners on the main one, the next go there. 0: the number does not matter.
    pub beyond: i64,
    /// Whoever listens from these countries goes there.
    pub countries: Vec<String>,
}

/// Somebody who listens there.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Guest {
    pub id: u64,
    pub mount: String,
    pub ip: String,
    pub agent: String,
    pub since: Time,
    pub bytes: i64,
}

/// What the second server says every few seconds.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct Told {
    pub stations: Vec<ToldOf>,
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct ToldOf {
    pub id: i64,
    /// The addresses whose sound has arrived there.
    pub on: Vec<String>,
    pub people: Vec<Guest>,
}

/// And what it is answered.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct Reply {
    pub share: Share,
    /// Listeners to send away: somebody asked for it here.
    pub send: Vec<(i64, u64)>,
}

/// What is known of the second server, on the main one.
#[derive(Default)]
pub(crate) struct There {
    at: Option<Instant>,
    on: HashSet<(i64, String)>,
    send: Vec<(i64, u64)>,
}

impl App {
    // ------------------------------------------------------------ on the main server

    /// The address of the second server, when this listener is better off there.
    pub async fn better_there(&self, station: i64, mount: &str, ip: &str, secure: bool) -> Option<String> {
        if self.standby.there.lock().unwrap().at.is_none_or(|t| t.elapsed() > SURE) || self.is_standby() {
            return None;
        }
        let p = self.peer().await;
        let s = &p.share;
        if !s.on || p.address.is_empty() || secure && !p.address.starts_with("https://") {
            return None;
        }
        if !self.standby.there.lock().unwrap().on.contains(&(station, mount.to_string())) {
            return None;
        }
        let near = || !s.countries.is_empty() && s.countries.contains(&self.geo.look(ip).country);
        let full = || s.beyond > 0 && self.hub.here(station) >= s.beyond;
        (near() || full()).then(|| p.address.clone())
    }

    /// The second server told who is there.
    pub async fn told_by_the_second(&self, t: Told) -> Reply {
        let share = self.standby_peer().await.share;
        {
            let mut there = self.standby.there.lock().unwrap();
            there.at = Some(Instant::now());
            there.on = t.stations.iter().flat_map(|s| s.on.iter().map(|m| (s.id, m.clone()))).collect();
        }
        let mut all: HashMap<i64, Vec<Guest>> = t.stations.into_iter().map(|s| (s.id, s.people)).collect();
        for e in self.engines() {
            self.are_there(e.id, all.remove(&e.id).unwrap_or_default());
        }
        Reply { share, send: std::mem::take(&mut self.standby.there.lock().unwrap().send) }
    }

    /// Who listens there now: the new ones are written down, and those who are no longer there have left.
    fn are_there(&self, station: i64, now: Vec<Guest>) {
        let (came, left) = self.hub.there(station, now);
        for c in came {
            self.arrived(station, c);
        }
        for c in left {
            self.crowd_changed(station, "listener_lost");
            if c.record() != 0 {
                self.close_listener(c.record(), c.bytes.load(Ordering::Relaxed));
            }
        }
    }

    /// Nobody is there any more, when the other server has been silent for too long.
    pub(crate) fn sweep_there(&self) {
        let lost = {
            let mut t = self.standby.there.lock().unwrap();
            let lost = t.at.is_some_and(|at| at.elapsed() > LOST);
            if lost {
                *t = There::default();
            }
            lost
        };
        if lost {
            tracing::warn!("the second server no longer says who listens there");
            self.engines().iter().for_each(|e| self.are_there(e.id, vec![]));
        }
    }

    pub(crate) fn send_from_there(&self, station: i64, id: u64) {
        self.standby.there.lock().unwrap().send.push((station, id - THERE));
    }

    /// How many listen there, and whether it is ready for others.
    pub fn second_state(&self) -> (i64, bool) {
        let n = self.engines().iter().map(|e| self.hub.count(e.id).total - self.hub.here(e.id)).sum();
        let t = self.standby.there.lock().unwrap();
        (n, t.at.is_some_and(|t| t.elapsed() < SURE) && !t.on.is_empty())
    }

    // ------------------------------------------------------------ on the second server

    /// Whether this server waits, and in the meantime carries the addresses of the main one.
    pub fn carrying(&self) -> bool {
        !self.cfg.trial && self.standby_state().is_some_and(|s| !s.active && s.set.share.on && s.set.copied.is_some())
    }

    /// Where the sound of an address comes from, in the meantime.
    pub(crate) fn carried(&self, station: &str, mount: &str) -> Option<String> {
        let s = self.carrying().then(|| self.standby_state())??.set;
        let mut u = Url::parse(&s.main).ok()?;
        u.path_segments_mut().ok()?.pop_if_empty().extend(["listen", station, mount]);
        u.set_username("standby").ok()?;
        u.set_password(Some(&s.key)).ok()?;
        Some(u.into())
    }

    /// Gives every station the settings of now: to carry, or to be on air.
    pub(crate) async fn carry(&self) -> Result<()> {
        let ids: Vec<i64> = self.db.list("SELECT id FROM stations WHERE is_enabled ORDER BY id", &[]).await?;
        for id in &ids {
            self.engine(*id).reload().await?;
        }
        for e in self.engines() {
            if !ids.contains(&e.id) {
                self.drop_engine(e.id).await;
            }
        }
        Ok(())
    }

    /// Tells the main server who is here, and hears how it wants to share.
    pub(crate) async fn tell_main(&self) {
        let Some(st) = self.standby_state().filter(|s| !s.active) else { return };
        let mut t = Told::default();
        if self.carrying() {
            for e in self.engines() {
                let on = e.mounts().iter().map(|m| m.name.clone()).filter(|n| self.hub.mount(e.id, n).is_some_and(|m| m.online && !m.kind.is_empty())).collect();
                self.weigh(e.id).await;
                let people = self.hub.clients(e.id).iter().map(|c| c.guest()).collect();
                t.stations.push(ToldOf { id: e.id, on, people });
            }
        }
        let Ok(r) = self.ask_main(&st.set, "listeners", json!(t)).await else { return };
        let r: Reply = r.json().await.unwrap_or_default();
        for (station, id) in r.send {
            self.kick_listener(station, id);
        }
        if r.share == st.set.share {
            return;
        }
        tracing::info!(on = r.share.on, "how the listeners are shared");
        let was = self.carrying();
        self.set_standby(|s| s.share = r.share);
        match (was, self.carrying()) {
            (false, true) => _ = self.carry().await.noted("the addresses of the main server"),
            (true, false) => self.stop_engines().await,
            _ => {}
        }
    }
}

impl Client {
    fn guest(&self) -> Guest {
        Guest {
            id: self.id,
            mount: self.mount.clone(),
            ip: self.ip.clone(),
            agent: crate::clip(&self.agent, 300).into(),
            since: self.started,
            bytes: self.bytes.load(Ordering::Relaxed),
        }
    }
}

impl Guest {
    pub(crate) fn client(self) -> Arc<Client> {
        Arc::new(Client::new(self.id | THERE, hash_of(&self.ip, &self.agent), self.mount, self.ip, self.agent, self.since, self.bytes))
    }
}
