//! What Telegram and Discord have in common: a connection, and calls to keep going.

use crate::api::{Api, Wrong};
use async_trait::async_trait;
use futures_util::FutureExt;
use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::collections::HashMap;
use std::panic::AssertUnwindSafe;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::{Duration, Instant};
use tokio::sync::Notify;
use tokio::task::JoinHandle;
use tokio::time::{sleep, timeout};

/// Something the administrator can fix, which OpenRegia knows how to explain from its id, or anything else that went wrong.
#[derive(Debug)]
pub struct Problem {
    pub id: &'static str,
    pub detail: String,
}

pub fn problem(id: &'static str) -> Problem {
    Problem { id, detail: String::new() }
}

impl<E: std::fmt::Display> From<E> for Problem {
    fn from(e: E) -> Self {
        Self { id: "the_service_answered_error", detail: e.to_string().chars().take(200).collect() }
    }
}

#[derive(Clone, Debug, Default, Deserialize, PartialEq)]
#[serde(default)]
pub struct Step {
    pub seq: i64,
    pub phone: String,
    pub code: String,
    pub password: String,
}

/// What OpenRegia wants of an account.
#[derive(Clone, Debug, Default, Deserialize)]
#[serde(default)]
pub struct Settings {
    pub id: i64,
    pub kind: String,
    pub token: String,
    pub api_id: i32,
    pub api_hash: String,
    pub session: String,
    pub login: Option<Step>,
    /// The track on air.
    pub now: String,
    pub texts: Value,
    pub calls: Vec<CallSettings>,
    pub watch: Vec<String>,
    pub look: bool,
}

impl Settings {
    /// Changing one of these means starting over.
    pub fn keys(&self) -> (&str, i32, &str, &str) {
        (&self.token, self.api_id, &self.api_hash, &self.session)
    }

    pub fn text(&self, id: &str) -> &str {
        self.texts[id].as_str().unwrap_or_default()
    }
}

#[derive(Clone, Debug, Default, Deserialize, PartialEq)]
#[serde(default)]
pub struct CallSettings {
    pub id: i64,
    pub place: String,
    pub video: bool,
    pub quality: String,
    pub volume: i64,
    pub frames: i64,
    pub url: String,
    pub fallback: String,
    pub video_url: String,
}

#[derive(Clone, Debug, Default, Serialize, PartialEq)]
pub struct Place {
    pub id: String,
    pub title: String,
    pub kind: &'static str,
}

#[derive(Clone, Debug, Default, Serialize)]
pub struct Comment {
    pub chat: String,
    pub id: String,
    pub author: String,
    pub text: String,
    pub at: i64,
}

/// What OpenRegia is told about an account.
#[derive(Clone, Debug, Default, Serialize)]
pub struct State {
    pub status: &'static str,
    pub error: &'static str,
    pub detail: String,
    pub name: String,
    pub user: String,
    pub invite: String,
    pub places: Vec<Place>,
    /// People in the lives of these chats, -1 without a live.
    pub watching: HashMap<String, i64>,
    pub messages: Vec<Comment>,
    pub need: &'static str,
    pub session: String,
    pub login_seq: i64,
    pub login_error: &'static str,
    calls: HashMap<String, CallState>,
}

#[derive(Clone, Debug, Default, Serialize)]
pub struct CallState {
    pub status: &'static str,
    pub error: &'static str,
    pub detail: String,
    pub since: i64,
    pub people: Option<i64>,
}

fn locked<T>(m: &Mutex<T>) -> MutexGuard<'_, T> {
    m.lock().unwrap_or_else(PoisonError::into_inner)
}

/// What a service looks at and changes while it works.
pub struct Desk {
    pub api: Arc<Api>,
    pub id: i64,
    settings: Mutex<Arc<Settings>>,
    state: Mutex<State>,
    calls: Mutex<HashMap<String, Running>>,
}

struct Running {
    call: Arc<Call>,
    task: JoinHandle<()>,
}

impl Desk {
    pub fn settings(&self) -> Arc<Settings> {
        locked(&self.settings).clone()
    }

    pub fn state(&self) -> MutexGuard<'_, State> {
        locked(&self.state)
    }

    pub fn status(&self, status: &'static str) {
        let mut s = self.state();
        (s.status, s.error) = (status, "");
        s.detail.clear();
    }

    pub fn calls(&self) -> Vec<Arc<Call>> {
        locked(&self.calls).values().map(|r| r.call.clone()).collect()
    }
}

pub struct Call {
    pub settings: CallSettings,
    state: Mutex<CallState>,
    /// Somebody closed it or sent us away: it is not up to us to insist.
    pub gone: AtomicBool,
    pub ended: Notify,
}

impl Call {
    pub fn live(&self) {
        let now = std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).map_or(0, |d| d.as_secs() as i64);
        *locked(&self.state) = CallState { status: "on_air", since: now, ..Default::default() };
    }

    pub fn on_air(&self) -> bool {
        locked(&self.state).status == "on_air"
    }

    /// It is wanted again.
    pub fn back(&self) {
        self.gone.store(false, Ordering::Relaxed);
    }

    pub fn is_gone(&self) -> bool {
        self.gone.load(Ordering::Relaxed)
    }

    /// Somebody wanted it to end: OpenRegia turns it off.
    pub async fn give_up(&self, d: &Desk) {
        self.gone.store(true, Ordering::Relaxed);
        self.ended.notify_waiters();
        let _ = d.api.command(d.id, "closed", &self.settings.place, "").await;
    }
}

#[async_trait]
pub trait Service: Send + Sync + 'static {
    /// Connects, sets the status to ready, and comes back only when the connection is lost.
    async fn connect(&self, d: &Arc<Desk>) -> Result<(), Problem>;
    async fn disconnect(&self, d: &Desk);
    /// Joins the call and comes back when the sound stops. Calls `live` once people can hear.
    async fn play(&self, d: &Arc<Desk>, c: &Arc<Call>) -> Result<(), Problem>;
    async fn leave(&self, d: &Desk, c: &Call);
    /// How many people are in the call, without us. None when it is not known.
    fn people(&self, c: &Call) -> Option<i64>;
    /// New settings have arrived.
    fn changed(&self, _: &Arc<Desk>) {}
}

pub struct Account {
    desk: Arc<Desk>,
    service: Arc<dyn Service>,
    task: JoinHandle<()>,
}

/// How long to wait before the next attempt: longer and longer, unless the last one went on for a while.
fn next(wait: u64, began: Instant, good: u64, least: u64, most: u64) -> u64 {
    if began.elapsed().as_secs() > good { least } else { (wait * 2).min(most) }
}

/// A fault of a library is an error like the others: the next attempt comes all the same.
async fn caught(f: impl Future<Output = Result<(), Problem>>) -> Result<(), Problem> {
    AssertUnwindSafe(f).catch_unwind().await.unwrap_or_else(|_| Err("a fault in the program".into()))
}

impl Account {
    pub fn new(api: Arc<Api>, settings: Settings, service: Arc<dyn Service>) -> Self {
        let state = State { status: "connecting", ..Default::default() };
        let desk = Arc::new(Desk { api, id: settings.id, settings: Mutex::new(Arc::new(settings)), state: Mutex::new(state), calls: Mutex::default() });
        let (d, s) = (desk.clone(), service.clone());
        let task = tokio::spawn(async move {
            let mut wait = 5;
            loop {
                let began = Instant::now();
                if let Err(e) = caught(s.connect(&d)).await {
                    if !e.detail.is_empty() {
                        tracing::warn!("account {}: {}", d.id, e.detail);
                    }
                    let mut s = d.state();
                    (s.status, s.error, s.detail) = ("error", e.id, e.detail);
                }
                wait = next(wait, began, 120, 5, 300);
                sleep(Duration::from_secs(wait)).await;
            }
        });
        Self { desk, service, task }
    }

    pub fn outdated(&self, new: &Settings) -> bool {
        self.desk.settings().keys() != new.keys()
    }

    pub fn update(&self, settings: Settings) {
        let mut calls = locked(&self.desk.calls);
        let same = |r: &Running| settings.calls.iter().any(|c| *c == CallSettings { fallback: c.fallback.clone(), ..r.call.settings.clone() });
        calls.retain(|_, r| {
            same(r) || {
                r.task.abort();
                false
            }
        });
        for c in &settings.calls {
            calls.entry(c.id.to_string()).or_insert_with(|| self.call(c.clone()));
        }
        drop(calls);
        *locked(&self.desk.settings) = Arc::new(settings);
        self.service.changed(&self.desk);
    }

    fn call(&self, settings: CallSettings) -> Running {
        /// What has to happen also when the task is stopped from outside.
        struct Leaving(Arc<Desk>, Arc<dyn Service>, Arc<Call>);
        impl Drop for Leaving {
            fn drop(&mut self) {
                let (d, s, c) = (self.0.clone(), self.1.clone(), self.2.clone());
                tokio::spawn(async move { timeout(Duration::from_secs(8), s.leave(&d, &c)).await });
            }
        }
        let call = Arc::new(Call { settings, state: Mutex::new(CallState { status: "connecting", ..Default::default() }), gone: false.into(), ended: Notify::new() });
        let (d, s, c) = (self.desk.clone(), self.service.clone(), call.clone());
        let task = tokio::spawn(async move {
            let _leaving = Leaving(d.clone(), s.clone(), c.clone());
            let mut wait = 3;
            loop {
                while d.state().status != "ready" {
                    *locked(&c.state) = CallState { status: "connecting", ..Default::default() };
                    sleep(Duration::from_secs(1)).await;
                }
                let began = Instant::now();
                *locked(&c.state) = match caught(s.play(&d, &c)).await {
                    Ok(()) => CallState { status: "connecting", ..Default::default() },
                    Err(e) => {
                        if !e.detail.is_empty() {
                            tracing::warn!("call {}: {}", c.settings.id, e.detail);
                        }
                        CallState { status: "error", error: e.id, detail: e.detail, ..Default::default() }
                    }
                };
                wait = next(wait, began, 60, 3, 120);
                sleep(Duration::from_secs(wait)).await;
            }
        });
        Running { call, task }
    }

    /// What OpenRegia is told. The comments are handed over once.
    pub fn report(&self) -> State {
        let calls = self.desk.calls().into_iter().map(|c| {
            let mut s = locked(&c.state).clone();
            s.people = if s.status == "on_air" { self.service.people(&c) } else { None };
            (c.settings.id.to_string(), s)
        });
        let calls = calls.collect();
        let mut s = self.desk.state();
        let now = State { calls, ..s.clone() };
        s.messages.clear();
        now
    }

    pub async fn close(self) {
        locked(&self.desk.calls).drain().for_each(|(_, r)| r.task.abort());
        sleep(Duration::from_millis(100)).await; // they say goodbye before the connection goes
        self.task.abort();
        let _ = timeout(Duration::from_secs(10), self.service.disconnect(&self.desk)).await;
    }
}

pub type Made = Result<Arc<dyn Service>, Wrong>;
