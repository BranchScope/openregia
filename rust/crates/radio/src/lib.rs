//! What a radio does: its stations, what goes on air and when, who listens, and everything around them.
#![allow(dead_code)] // while it is being written

mod advice;
mod agent;
pub mod airplay;
pub mod alexa;
pub mod alexa_pack;
mod apart;
mod apps;
mod artists;
mod asked;
mod audience;
pub mod auditions;
mod auth;
pub mod automations;
mod away;
pub mod azuracast;
pub mod backpack;
mod backup;
mod bin;
pub mod board;
mod bots;
mod branding;
mod bus;
pub mod chapters;
mod chart;
mod chat;
mod checkup;
mod cleaned;
pub mod clips;
mod computers;
mod config;
pub mod consent;
mod credits;
mod crowd;
mod demo;
mod details;
mod doubles;
mod draft;
mod encyclopedia;
pub mod energy;
pub mod engine;
mod error;
pub mod extensions;
pub mod feed;
mod fence;
mod films;
pub mod find;
mod geo;
pub mod gifts;
pub mod goal;
mod going;
mod handover;
mod health;
mod hearts;
pub mod https;
pub mod hub;
pub mod intro;
pub mod jingles;
mod keep;
mod kept;
mod keys;
mod leftover;
mod line;
pub mod live;
mod lives;
mod local;
mod machine;
mod mail;
pub mod media;
pub mod messages;
pub mod moments;
pub mod month;
pub mod month_post;
pub mod next_vote;
pub mod nights;
pub mod now;
mod onair;
pub mod outside;
pub mod passages;
mod phone;
pub mod plan;
pub mod platforms;
pub mod podcast;
pub mod practice;
mod process;
mod proxy;
pub mod push;
mod quality;
pub mod queue;
mod queue_edit;
mod quick;
pub mod quiz;
#[cfg(test)]
mod real;
mod rehearsal;
pub mod relays;
mod rescue;
pub mod room;
mod rotation;
mod rundown;
mod scene;
mod settings;
mod shared;
mod shifts;
mod shop;
mod shows;
mod singing;
mod smart;
pub mod sponsor;
pub mod standby;
mod stations;
mod tasks;
pub mod telegram;
mod text;
mod timetable;
mod together;
mod transfer;
mod transmission;
mod trial;
pub mod tryout;
pub mod tv;
mod undo;
mod updates;
mod viewers;
mod vitals;
pub mod voice;
pub mod webhooks;
pub mod words;
pub mod xml;
mod xray;

pub use advice::{Advice, Tip};
pub use agent::{Agent, agent};
pub use alexa::{AlexaCall, alexa_can_open};
pub use artists::{clean_credit, credit, split_artists};
pub use asked::REQUESTABLE;
pub use audience::pretend;
pub use auth::*;
pub use away::{sound_head, sound_headers};
pub use backup::{Asker, BackupFile, is_backup, open_backup, restore};
pub use bots::{BotReport, BotStep, check_bot_account, check_bot_call};
pub use branding::BRANDS;
pub use bus::{Bus, News};
pub use chart::check_chart;
pub use chat::{ChatMessage, ChatSource};
pub use computers::{SYSTEMS, computer_program, new_computer_key};
pub use config::{Config, env};
pub use crowd::{CrowdQuality, CrowdRun, CrowdState, CrowdStep, CrowdVerdict, CrowdWay, CrowdWork};
pub use details::{Agreed, Detailed, Details, is_search, lacks};
pub use doubles::{ALWAYS, Copy, Group, Groups, Hunt, ONCE};
pub use encyclopedia::{Lookup, why_not};
pub use engine::Engine;
pub use error::{Error, Network, Noted, Result, other};
pub use feed::Line;
pub use fence::{Taken, bare};
pub use health::Check;
pub use kept::Kept;
pub use keys::{KeyState, LockedSecret};
pub use line::{Line as ShakyLine, LineState};
pub use live::{Coming, Live};
pub use lives::Watching;
pub use local::can_differ;
pub use machine::{Load, cores, disk, memory, waiting};
pub use mail::address;
pub use moments::{Back, restore_moment};
pub use phone::{Studio, numbers};
pub use proxy::near;
pub use quality::{QUALITIES, apply_quality};
pub use queue::VOICES;
pub use rehearsal::{Rehearsal, Rehearsed, Remark};
pub use settings::Settings;
pub use shifts::Turn;
pub use shop::{ShopFile, ShopItem};
pub use singing::{Listening, Singing};
pub use smart::check_smart;
pub use stations::valid_short_name;
pub use tasks::listen_span;
pub use text::*;
pub use together::{SECOND, Share, Told};
pub use transfer::Transfer;
pub use transmission::{Pictures, Transmission};
pub use trial::{Trial, TrialPart, TrialWork, try_backup};
pub use updates::{Release, Updates, newer};
pub use vault::locked;
pub use viewers::Away;
pub use vitals::{Warning, Work};
pub use xray::{Rayed, Xrays, longest};

use arc_swap::ArcSwap;
use data::{Db, Role, StorageLocation, Time};
use std::collections::{BTreeMap, HashSet};
use std::sync::atomic::{AtomicBool, AtomicU64, AtomicUsize, Ordering};
use std::sync::{Arc, Mutex, RwLock, Weak};
use std::time::Duration;
use tokio::sync::watch;

/// A build may be given another name than the one in Cargo.toml.
pub const VERSION: &str = match option_env!("OPENREGIA_VERSION") {
    Some(v) => v,
    None => env!("CARGO_PKG_VERSION"),
};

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
    front: tokio::sync::Mutex<proxy::Front>,
    https: https::Https,
    syncing: Mutex<HashSet<i64>>, // the storages being looked at
    motion: media::Motion,
    smart_soon: AtomicU64,
    smarts: tokio::sync::Mutex<()>,
    pub started: Time,
    on: AtomicBool, // the stations are being looked after
    turns: webhooks::Turns,
    going: AtomicBool, // the program is about to end: what a show leaves behind is for the next one
    /// Who is asking for a piece or a list right now.
    asking: AtomicUsize,
    /// What the stations have left for who listens, once somebody needed it.
    stocks: tokio::sync::Mutex<Arc<[porter::Stock]>>,
    settings: ArcSwap<Settings>,
    writing: tokio::sync::Mutex<()>, // the settings, one change at a time
    keys: keys::Keys,
    secrets_new: watch::Sender<u64>,
    engines: RwLock<BTreeMap<i64, Arc<Engine>>>,
    /// Who answers at the doors, when it is a separate program.
    doors: arc_swap::ArcSwapOption<porter::Doors>,
    /// Stations that were left to it, and that nobody takes back.
    strays: Mutex<Vec<String>>,
    known: updates::Known,
    pub(crate) machine: machine::Machine,
    speech: voice::Speech,
    pub bots: bots::Bots,
    pub(crate) converting: tokio::sync::Mutex<()>, // the sounds that people send, one at a time
    pub(crate) backing_up: tokio::sync::Mutex<()>,
    moments: moments::Moments,
    trying: trial::Trying,
    pretenders: crowd::Pretenders,
    hunts: doubles::Hunts,
    pub(crate) apart: apart::Apart,
    posters: shows::Posters,
    reminders: nights::Reminders,
    practicing: tokio::sync::Mutex<()>, // one at a time
    push: push::Push,
    telegram: telegram::Telegram,
    autos: automations::Automations,
    exts: extensions::Extensions,
    shop: shop::Shop,
    lookups: encyclopedia::Lookups,
    /// The X-rays of the files, the missing details and where the singing starts: who is being looked at, by storage.
    rays: going::Going<xray::Ray>,
    seeking: going::Going<details::Seek>,
    listening: going::Going<()>,
    /// Milliseconds that the last track took to be listened to, for its energy.
    pace: AtomicU64,
    moving: transfer::Transfers,
    lines: line::Lines,
    phones: phone::Phones,
    mover: Mutex<azuracast::Move>,
    pub(crate) standby: standby::Standby,
    pub(crate) road: backpack::Road,
    /// None when its port could not be opened.
    pub rtc: std::sync::OnceLock<Arc<talk::rtc::Server>>,
    vitals: vitals::Vitals,
    leaving: leftover::Leaving,
    quick: quick::Quick,
    clips: clips::Clips,
    cleaning: cleaned::Cleaning,
    fitting: tokio::sync::Mutex<()>,
    alexa: alexa::Skills,
    counting: tokio::sync::Mutex<()>, // the page of a month, one at a time
    posting: tokio::sync::Mutex<()>,
    preparing: tv::Preparing,
    pub(crate) finder: find::Finder,
    pub(crate) viewers: viewers::Viewers,
    kick: chat::Kick,
    pub(crate) lyrics: scene::Lyrics,
    me: Weak<App>,
    fresh: tokio::sync::Notify, // everything has to begin again
    /// Needed to use a server that has no administrator yet. Empty: not needed.
    pub setup_code: String,
}

/// The last version that used the database. Those of 1.x do not write it.
const OPENED_BY: &str = "opened_by";

const FOLDERS: [&str; 21] = [
    "stations",
    "ads",
    "art/media",
    "art/proposed",
    "art/station",
    "art/podcast",
    "art/episode",
    "art/streamer",
    "waveforms",
    "prints",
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
        let a = App::with(cfg, db, quick::Quick::default())?; // the memory belongs to the server
        if a.db.value::<bool>("SELECT to_regclass('setting_rows') IS NOT NULL", &[]).await? {
            a.load_settings().await?;
        }
        Ok(a)
    }

    fn with(cfg: Config, db: Db, quick: quick::Quick) -> Result<Arc<App>> {
        let http = outside::Clients::new(&cfg)?;
        let viewers = viewers::Viewers::new(http.near.clone());
        let a = Arc::new_cyclic(|me| App {
            store: store::Stores::new(cfg.data.join("cache"), cfg.trial.then(|| cfg.data.join("trial"))),
            geo: geo::Geo::new(cfg.data.join("geo")),
            http,
            db,
            bus: Bus::default(),
            hub: hub::Hub::default(),
            relays: relays::Relays::default(),
            jobs: media::Jobs::default(),
            front: Default::default(),
            https: Default::default(),
            syncing: Default::default(),
            motion: Default::default(),
            smart_soon: Default::default(),
            smarts: Default::default(),
            started: Time::now(),
            on: Default::default(),
            turns: Default::default(),
            going: Default::default(),
            asking: Default::default(),
            stocks: Default::default(),
            settings: ArcSwap::default(),
            writing: Default::default(),
            keys: keys::Keys::default(),
            secrets_new: watch::Sender::new(0),
            engines: RwLock::default(),
            doors: Default::default(),
            strays: Default::default(),
            known: Default::default(),
            machine: Default::default(),
            speech: Default::default(),
            bots: Default::default(),
            converting: Default::default(),
            backing_up: Default::default(),
            moments: Default::default(),
            trying: Default::default(),
            pretenders: Default::default(),
            hunts: Default::default(),
            apart: Default::default(),
            posters: Default::default(),
            reminders: Default::default(),
            practicing: Default::default(),
            push: Default::default(),
            telegram: Default::default(),
            autos: Default::default(),
            exts: Default::default(),
            shop: Default::default(),
            lookups: Default::default(),
            rays: Default::default(),
            seeking: Default::default(),
            listening: Default::default(),
            pace: Default::default(),
            moving: Default::default(),
            lines: Default::default(),
            clips: Default::default(),
            cleaning: Default::default(),
            fitting: Default::default(),
            alexa: Default::default(),
            counting: Default::default(),
            posting: Default::default(),
            preparing: Default::default(),
            finder: Default::default(),
            phones: Default::default(),
            mover: Default::default(),
            standby: Default::default(),
            road: Default::default(),
            rtc: Default::default(),
            vitals: Default::default(),
            leaving: Default::default(),
            quick,
            viewers,
            kick: Default::default(),
            lyrics: Default::default(),
            me: me.clone(),
            fresh: Default::default(),
            setup_code: match &*cfg.setup_code {
                "off" => String::new(),
                "" => hash_token(&token(16))[..16].to_string(), // installed by hand: whoever gets here first must not become its administrator
                c => c.into(),
            },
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
        App::save_before(&cfg, &db).await?;
        data::upgrade(&db).await.map_err(|e| other(format!("database upgrade: {e}")))?;
        undo::keep_changes(&db).await?;
        let quick = quick::Quick::open(&cfg.data);
        let a = App::with(cfg, db, quick)?;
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
        a.db.put_setting(OPENED_BY, VERSION).await?;
        a.load_standby();
        if a.cfg.setup_code.is_empty() && !a.settings().setup_done {
            tracing::warn!(setup_code = a.setup_code, "OpenRegia has no administrator yet: this code is needed to create one");
        }
        Ok(a)
    }

    /// The first time that this version opens a radio of a version with another first number, it makes a backup before touching anything.
    async fn save_before(cfg: &Config, db: &Db) -> Result<()> {
        let first = |v: &str| v.split('.').next().unwrap_or_default().to_string();
        if !db.value::<bool>("SELECT to_regclass('setting_rows') IS NOT NULL", &[]).await?
            || !db.value::<bool>("SELECT EXISTS (SELECT 1 FROM setting_rows)", &[]).await?
            || db.setting::<String>(OPENED_BY).await?.is_some_and(|v| first(&v) == first(VERSION))
        {
            return Ok(());
        }
        let made = async { App::attach(cfg.clone()).await?.backup_before().await };
        match made.await {
            Ok(name) => tracing::info!(file = name, "a backup from before this version: it stays among the others until somebody deletes it"),
            // Nothing that is there changes: only what is missing would be added.
            Err(e) if data::missing(db).await? == 0 => tracing::error!(err = %e, "the backup from before this version was not made"),
            Err(e) => return Err(other(format!("the backup from before this version was not made, so nothing was changed: {e}"))),
        }
        Ok(())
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

    /// Waits until somebody wants the whole program to begin again.
    pub async fn again(&self) {
        self.fresh.notified().await;
    }

    pub fn start_again(&self) {
        self.fresh.notify_one();
    }

    pub(crate) fn arc(&self) -> Arc<App> {
        self.me.upgrade().expect("it lives as long as the program")
    }

    /// Ends what a sudden stop, or a copy of the main server, left open. The stations that are still playing are left alone, with those who
    /// listen to them.
    pub(crate) async fn close_open(&self, playing: &[i64], away: &[i64], present: &[i64]) -> Result<()> {
        // After a power cut the computer may come back hours later, and nobody was listening in the meantime. A row of these is written
        // when its five minutes are over: the server was on for another five, at most.
        let last: Option<Time> = self.db.rows("SELECT max(moment) FROM vitals", &[]).await?.first().and_then(|r| r.get(0));
        let now = Time::now();
        let end = last.map_or(now, |t| t.plus(600.0).min(now));
        self.db.run("UPDATE live_sessions SET ended_at = GREATEST(started_at, $1) WHERE ended_at IS NULL AND station_id <> ALL($2)", &[&end, &playing]).await?;
        // Of a station that was left to the carrier, what was on goes on.
        let sql = "UPDATE song_histories SET ended_at = GREATEST(started_at, $1) WHERE ended_at IS NULL AND station_id <> ALL($2)
			AND id NOT IN (SELECT max(id) FROM song_histories WHERE ended_at IS NULL AND station_id = ANY($3) GROUP BY station_id)";
        self.db.run(sql, &[&end, &playing, &away]).await?;
        self.db.run("UPDATE listeners SET ended_at = GREATEST(started_at, $1) WHERE ended_at IS NULL AND id <> ALL($2)", &[&end, &present]).await?;
        self.db.run("UPDATE queue_items SET sent = false WHERE sent AND station_id <> ALL($1)", &[&playing]).await?;
        // Before 1.9.1 requests joined the queue by themselves: these go back to wait for a yes.
        self.db.run("DELETE FROM queue_items q USING song_requests r WHERE q.request_id = r.id AND NOT r.accepted AND r.played_at IS NULL", &[]).await?;
        Ok(())
    }

    /// Reads the settings of every station: before this, nobody may ask for one.
    pub async fn know(&self) -> Result<()> {
        self.load_extensions().await?;
        for id in self.db.list("SELECT id FROM stations ORDER BY id", &[]).await? {
            self.engine(id).reload().await?;
        }
        Ok(())
    }

    /// Starts everything, after `know`.
    pub async fn start(&self) -> Result<()> {
        let _ = tokio::fs::remove_file(self.path("restore.sql")).await; // before 1.11.7 a restore that was stopped halfway left it here
        rescue::empty(&self.path("tmp"));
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
        let (away, rows) = self.take_stock(&playing).await;
        present.extend(rows);
        self.close_open(&playing, &away, &present).await?;
        self.watch_main(!playing.is_empty());
        self.start_bots();
        self.start_jobs();
        self.tidy_trial().await;
        let (a, b, c, d, e) = (self.me.clone(), self.me.clone(), self.arc(), self.arc(), self.arc());
        tasks::always("the tasks", move || tasks::keep(a.clone()));
        tasks::always("the search for music", move || find::run(b.clone()));
        tasks::always("the moments of the database", move || c.clone().run_moments());
        tasks::always("the state of the server", move || d.clone().watch_vitals());
        tasks::always("the certificate", move || e.clone().keep_certificate());
        self.on.store(true, Ordering::Relaxed);
        if self.is_bag() {
            tokio::spawn(self.arc().speak_to_main());
        }
        let me = self.arc();
        tokio::spawn(async move { me.tend_phones().await });
        let me = self.arc();
        tokio::spawn(async move { me.refresh_apps().await });
        for e in self.engines() {
            e.run();
            if !playing.contains(&e.id) && e.st().is_enabled && !self.passive() {
                e.want();
            }
        }
        let me = self.arc();
        tokio::spawn(async move {
            loop {
                tokio::time::sleep(Duration::from_secs(10)).await;
                me.sweep_hls();
                me.sweep_there();
            }
        });
        Ok(())
    }

    /// Leaves the stations alone, and goes away: they go on playing until somebody comes back for them.
    pub async fn leave(&self) {
        self.going.store(true, Ordering::Relaxed);
        self.stop_tests().await;
        let all = self.engines().into_iter().map(|e| async move { e.leave().await });
        futures_util::future::join_all(all).await;
    }

    /// Everything stops, stations included.
    pub async fn stop(&self) {
        self.going.store(true, Ordering::Relaxed);
        self.stop_tests().await;
        self.keep_lines();
        self.close_phones().await;
        self.keep_vital().await;
        let all = self.engines().into_iter().map(|e| async move { e.shut().await });
        futures_util::future::join_all(all).await;
        let left = self.left();
        let _ =
            tokio::time::timeout(Duration::from_secs(2), self.db.run("UPDATE listeners SET ended_at = now() WHERE ended_at IS NULL AND station_id <> ALL($1)", &[&left]))
                .await;
    }
}

/// Ends the stations that are playing, when nobody else can.
pub async fn end_stations(cfg: &Config) {
    let mut all = vec![];
    for f in std::fs::read_dir(cfg.data.join("stations")).into_iter().flatten().flatten() {
        if let Ok((p, mut news)) = process::Process::find(&f.path()) {
            p.order(&wire::Order::Bye);
            all.push(async move { while news.recv().await.is_some() {} });
        }
    }
    let _ = tokio::time::timeout(Duration::from_secs(10), futures_util::future::join_all(all)).await;
}
