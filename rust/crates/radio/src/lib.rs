//! What a radio does: its stations, what goes on air and when, who listens, and everything around them.
#![allow(dead_code)] // while it is being written

mod agent;
mod artists;
mod auth;
mod branding;
mod bus;
mod config;
pub mod engine;
mod error;
mod geo;
mod handover;
pub mod hub;
mod kept;
mod keys;
pub mod live;
pub mod media;
pub mod now;
mod onair;
mod outgoing;
pub mod outside;
mod plan;
mod process;
mod quality;
pub mod queue;
mod queue_edit;
pub mod relays;
mod rotation;
mod settings;
mod shared;
mod smart;
mod stations;
mod text;
mod timetable;

pub use agent::{Agent, agent};
pub use auth::*;
pub use bus::{Bus, News};
pub use config::{Config, env};
pub use engine::Engine;
pub use error::{Error, Network, Noted, Result, other};
pub use kept::Kept;
pub use keys::{KeyState, LockedSecret};
pub use settings::Settings;
pub use text::*;

use arc_swap::ArcSwap;
use data::{Db, Role, StorageLocation, Time};
use std::collections::{BTreeMap, HashSet};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex, RwLock, Weak};
use std::time::Duration;
use tokio::sync::watch;

pub const VERSION: &str = env!("CARGO_PKG_VERSION");

pub struct App {
    pub cfg: Config,
    pub db: Db,
    pub store: store::Stores,
    pub bus: Bus,
    pub hub: hub::Hub,
    pub geo: geo::Geo,
    pub http: outside::Clients,
    pub relays: relays::Relays,
    pub jobs: media::Jobs,
    syncing: Mutex<HashSet<i64>>, // the storages being looked at
    smart_soon: AtomicU64,
    smarts: tokio::sync::Mutex<()>,
    pub started: Time,
    on: AtomicBool, // the stations are being looked after
    settings: ArcSwap<Settings>,
    writing: tokio::sync::Mutex<()>, // the settings, one change at a time
    keys: keys::Keys,
    secrets_new: watch::Sender<u64>,
    engines: RwLock<BTreeMap<i64, Arc<Engine>>>,
    me: Weak<App>,
}

const FOLDERS: [&str; 18] = [
    "stations",
    "art/media",
    "art/station",
    "art/podcast",
    "art/episode",
    "art/streamer",
    "waveforms",
    "cache",
    "tmp",
    "uploads",
    "media",
    "recordings",
    "podcasts",
    "backups",
    "geo",
    "keys",
    "branding",
    "lines",
];

impl App {
    /// Opens the database and the storage without starting the radio: it is also for the commands, which can run while the server is on.
    pub async fn attach(cfg: Config) -> Result<Arc<App>> {
        base::i18n::load(&cfg.locales);
        let vault = keys::open(&cfg.keys, &cfg.data)?;
        let db = Db::open(&cfg.database, vault).await?;
        App::with(cfg, db).await
    }

    async fn with(cfg: Config, db: Db) -> Result<Arc<App>> {
        let http = outside::Clients::new(&cfg)?;
        let a = Arc::new_cyclic(|me| App {
            store: store::Stores::new(cfg.data.join("cache"), cfg.trial.then(|| cfg.data.join("trial"))),
            geo: geo::Geo::new(cfg.data.join("geo")),
            http,
            db,
            bus: Bus::default(),
            hub: hub::Hub::default(),
            relays: relays::Relays::default(),
            jobs: media::Jobs::default(),
            syncing: Default::default(),
            smart_soon: Default::default(),
            smarts: Default::default(),
            started: Time::now(),
            on: Default::default(),
            settings: ArcSwap::default(),
            writing: Default::default(),
            keys: keys::Keys::default(),
            secrets_new: watch::Sender::new(0),
            engines: RwLock::default(),
            me: me.clone(),
            cfg,
        });
        Ok(a)
    }

    /// The server, ready to start.
    pub async fn open(cfg: Config) -> Result<Arc<App>> {
        for f in FOLDERS {
            std::fs::create_dir_all(cfg.data.join(f)).map_err(|e| other(format!("data folder not writable: {e}")))?;
        }
        base::i18n::load(&cfg.locales);
        let vault = keys::open(&cfg.keys, &cfg.data)?;
        let db = Db::open(&cfg.database, vault).await?;
        data::upgrade(&db).await.map_err(|e| other(format!("database upgrade: {e}")))?;
        let a = App::with(cfg, db).await?;
        a.fill_artists().await?;
        a.open_keys().await?;
        a.load_settings().await?;
        if !a.cfg.domain.is_empty() && a.settings().https_domain.is_empty() {
            let d = a.cfg.domain.clone(); // chosen during the installation
            a.update_settings(|s| {
                (s.https_domain, s.force_https) = (d, true);
                Ok(())
            })
            .await?;
        }
        a.seed().await?;
        Ok(a)
    }

    /// Creates the role of the administrators and a place for the backups, the first time.
    async fn seed(&self) -> Result<()> {
        if self.db.count::<Role>("WHERE is_super", &[]).await? == 0 {
            self.db.insert(&mut Role { name: base::note("administrator", &[]), is_super: true, ..Default::default() }).await?;
        }
        if self.db.count::<StorageLocation>("WHERE type = 'backup'", &[]).await? == 0 {
            let path = self.cfg.data.join("backups").to_string_lossy().into_owned();
            let mut l =
                StorageLocation { r#type: data::STORE_BACKUP.into(), name: base::note("local_backups", &[]), adapter: "local".into(), path, ..Default::default() };
            self.db.insert(&mut l).await?;
        }
        Ok(())
    }

    pub(crate) fn arc(&self) -> Arc<App> {
        self.me.upgrade().expect("it lives as long as the program")
    }

    /// Ends what a sudden stop, or a copy of the main server, left open. The stations that are still playing are left alone, with those who
    /// listen to them.
    async fn close_open(&self, playing: &[i64], present: &[i64]) -> Result<()> {
        // After a power cut the computer may come back hours later, and nobody was listening in the meantime. A row of these is written
        // when its five minutes are over: the server was on for another five, at most.
        let last: Option<Time> = self.db.rows("SELECT max(moment) FROM vitals", &[]).await?.first().and_then(|r| r.get(0));
        let now = Time::now();
        let end = last.map_or(now, |t| t.plus(600.0).min(now));
        for table in ["live_sessions", "song_histories"] {
            let sql = format!("UPDATE {table} SET ended_at = GREATEST(started_at, $1) WHERE ended_at IS NULL AND station_id <> ALL($2)");
            self.db.run(&sql, &[&end, &playing]).await?;
        }
        self.db.run("UPDATE listeners SET ended_at = GREATEST(started_at, $1) WHERE ended_at IS NULL AND id <> ALL($2)", &[&end, &present]).await?;
        self.db.run("UPDATE queue_items SET sent = false WHERE sent AND station_id <> ALL($1)", &[&playing]).await?;
        // Before 1.9.1 requests joined the queue by themselves: these go back to wait for a yes.
        self.db.run("DELETE FROM queue_items q USING song_requests r WHERE q.request_id = r.id AND NOT r.accepted AND r.played_at IS NULL", &[]).await?;
        Ok(())
    }

    /// Starts everything.
    pub async fn start(&self) -> Result<()> {
        let ids: Vec<i64> = self.db.list("SELECT id FROM stations ORDER BY id", &[]).await?;
        for id in &ids {
            let e = self.engine(*id);
            e.reload().await?;
        }
        // Whoever is playing already says so at once.
        let (mut playing, mut present) = (vec![], vec![]);
        for e in self.engines() {
            if let Some((on, l)) = process::peek(&e.folder()).await {
                present.extend(l);
                if on {
                    playing.push(e.id);
                }
            }
        }
        self.close_open(&playing, &present).await?;
        self.start_jobs();
        self.on.store(true, Ordering::Relaxed);
        for e in self.engines() {
            e.run();
            if !playing.contains(&e.id) && e.st().is_enabled {
                e.want();
            }
        }
        let me = self.arc();
        tokio::spawn(async move {
            loop {
                tokio::time::sleep(Duration::from_secs(10)).await;
                me.sweep_hls();
            }
        });
        Ok(())
    }

    /// Leaves the stations alone, and goes away: they go on playing until somebody comes back for them.
    pub fn leave(&self) {
        for e in self.engines() {
            e.leave();
        }
    }

    /// Everything stops, stations included.
    pub async fn stop(&self) {
        let all = self.engines().into_iter().map(|e| async move { e.shut().await });
        futures_util::future::join_all(all).await;
        let _ = tokio::time::timeout(Duration::from_secs(2), self.db.run("UPDATE listeners SET ended_at = now() WHERE ended_at IS NULL", &[])).await;
    }
}
