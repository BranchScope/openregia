//! This program keeps nothing: every two seconds it tells OpenRegia how things are going and receives what to do (accounts, calls,
//! announcements, texts in the language of the station). OpenRegia keeps the settings.

use bots::account::{Account, Settings};
use bots::api::{Api, Wrong};
use bots::speech::{Voices, reader};
use serde_json::{Map, json};
use std::collections::HashMap;
use std::sync::Arc;
use std::time::{Duration, Instant};
use tokio::time::sleep;

fn main() -> Result<(), Wrong> {
    if std::env::args().nth(1).as_deref() == Some("reader") {
        return reader();
    }
    let filter = tracing_subscriber::EnvFilter::try_from_default_env().unwrap_or_else(|_| "openregia_bots=info,bots=info,error".into());
    tracing_subscriber::fmt().with_env_filter(filter).with_target(false).with_ansi(false).with_writer(std::io::stdout).init();
    tokio::runtime::Builder::new_multi_thread().worker_threads(2).enable_all().build()?.block_on(work())
}

async fn work() -> Result<(), Wrong> {
    let env = |k: &str, or: &str| std::env::var(k).unwrap_or_else(|_| or.into());
    let api = Arc::new(Api::new(env("OPENREGIA_URL", "http://openregia:8080"), format!("{}/token", env("BOTS_DIR", "/bots")).into())?);
    let mut voices = Voices::new(api.clone(), vec![std::env::current_exe()?, "reader".into()]);
    let mut accounts: HashMap<i64, Account> = HashMap::new();
    let mut reachable = None;
    loop {
        let asked = Instant::now();
        let reports: Map<_, _> = accounts.iter().filter_map(|(id, a)| Some((id.to_string(), serde_json::to_value(a.report()).ok()?))).collect();
        let mut work = match api.post("/api/bots/sync", &json!({"accounts": reports, "wait": 2})).await {
            Ok(w) => w,
            Err(e) => {
                // OpenRegia is restarting: calls go on as they are
                if reachable != Some(false) {
                    tracing::warn!("OpenRegia does not answer: {e}");
                }
                reachable = Some(false);
                sleep(Duration::from_secs(3)).await;
                continue;
            }
        };
        if reachable != Some(true) {
            tracing::info!("connected to OpenRegia");
        }
        reachable = Some(true);
        let jobs: Vec<_> = serde_json::from_value(work["speech"].take()).unwrap_or_default();
        let busy = !jobs.is_empty();
        voices.take(jobs, work["natural"].as_str().unwrap_or_default().into());
        let wanted: HashMap<i64, Settings> = serde_json::from_value::<Vec<Settings>>(work["accounts"].take())?.into_iter().map(|s| (s.id, s)).collect();
        for id in accounts.keys().copied().collect::<Vec<_>>() {
            if wanted.get(&id).is_none_or(|w| accounts[&id].outdated(w))
                && let Some(a) = accounts.remove(&id)
            {
                a.close().await;
            }
        }
        for (id, s) in wanted {
            if !accounts.contains_key(&id)
                && let Some(service) = bots::service(&s.kind)
            {
                accounts.insert(id, Account::new(api.clone(), s.clone(), service));
            }
            if let Some(a) = accounts.get(&id) {
                a.update(s);
            }
        }
        // OpenRegia has already waited, up to two seconds, and answers sooner only when there is something to read
        sleep(if busy || asked.elapsed() > Duration::from_secs(1) { Duration::from_millis(100) } else { Duration::from_secs(2) }).await;
    }
}
