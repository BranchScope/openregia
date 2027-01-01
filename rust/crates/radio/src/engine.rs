//! What keeps a station on air: it starts its process, gives it the tracks, follows the schedule.

use crate::away::Away;
use crate::intro::{has_intro, intro_fits};
use crate::now::{Airing, NowPlaying, SongView};
use crate::onair::Dedication;
use crate::process::{self, Process};
use crate::shared::Sharing;
use crate::{App, Kept, Noted, Result, refuse};
use arc_swap::{ArcSwap, ArcSwapOption};
use base::note;
use data::{BroadcastConfig, Clock, HlsStream, Media, Mount, Playlist, QueueItem, Relay, Station, TakenShow, Time, kind};
use futures_util::FutureExt;
use jiff::tz::TimeZone;
use regex::Regex;
use serde::Serialize;
use sound::dynamics::Processing;
use sound::ear::Tone;
use sound::mixer::Crossfade;
use std::collections::HashMap;
use std::panic::AssertUnwindSafe;
use std::path::PathBuf;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, LazyLock, Mutex};
use std::time::{Duration, Instant};
use tokio::sync::{Notify, mpsc};
use tokio::time::sleep;
use wire::{News, Order, Question};

/// How long the playlists stay in memory when nobody touches them.
pub(crate) const PLAN_KEPT: Duration = Duration::from_secs(60);

pub struct Engine {
    pub app: Arc<App>,
    pub id: i64,
    // These are read without waiting: the sound must not depend on how fast the database is.
    st: ArcSwap<Station>,
    mounts: ArcSwap<Vec<Mount>>,
    zone: ArcSwap<(String, TimeZone)>,
    refused: ArcSwap<Vec<Regex>>, // players that may not listen
    pub(crate) plan: Kept<Arc<Vec<Playlist>>>,
    pub(crate) clocks: Kept<Arc<Vec<Clock>>>,
    pub(crate) relays: Kept<Arc<Vec<Relay>>>,
    pub(crate) calls: Kept<Arc<Vec<data::BotCall>>>,
    pub(crate) songs: Kept<Arc<Airing>>,
    pub(crate) past_songs: Kept<Arc<Vec<SongView>>>,
    pub(crate) taken: Kept<Arc<Vec<TakenShow>>>,
    pub(crate) kept_since: Kept<i64>,                                 // how far back one can go
    pub(crate) ranks: Kept<Arc<Vec<f64>>>,                            // see `energy`
    pub(crate) joints: Kept<Arc<HashMap<(i64, i64), data::Passage>>>, // those that somebody fixed
    /// The queue, the track on air and the schedule.
    pub deck: tokio::sync::Mutex<Deck>,
    pub(crate) warming: tokio::sync::Mutex<()>, // one preparation at a time
    pub(crate) ads: tokio::sync::Mutex<()>,
    process: ArcSwapOption<Process>,
    pub(crate) on: AtomicBool,
    air: Mutex<Air>,
    pub(crate) live: Mutex<Option<Arc<crate::live::Live>>>,
    pub(crate) sharing: Mutex<Sharing>,
    pub(crate) parts: crate::shared::Parts,
    pub(crate) voting: Mutex<crate::next_vote::Voting>,
    pub(crate) asked: tokio::sync::Mutex<crate::quiz::Asked>,
    pub(crate) goals: Mutex<crate::goal::Goals>,
    pub(crate) screen: crate::lives::Screen,
    pub(crate) chat: crate::chat::Chat,
    pub(crate) room: crate::room::Room,
    pub(crate) advised: Kept<Arc<crate::Advice>>,
    /// The one in progress, and when it was counted.
    pub(crate) month: tokio::sync::Mutex<Option<(Instant, crate::month::Month)>>,
    pub(crate) probed: crate::transmission::Probed,
    pub(crate) tv: crate::tv::Tv,
    pub(crate) host_turn: std::sync::atomic::AtomicUsize,
    changed: Notify, // the process has to be looked after now
    /// For when OpenRegia is replaced: see `away`.
    pub(crate) away: ArcSwapOption<Away>,
    pub(crate) parting: AtomicBool,
    pub(crate) left: AtomicBool,
    gone: AtomicBool,
}

/// What is decided about the queue and the track on air, one thing at a time.
#[derive(Default)]
pub struct Deck {
    pub now: Option<OnAir>,
    /// The last track that people were shown: jingles do not change it.
    pub visible: Option<OnAir>,
    pub(crate) sent: HashMap<i64, QueueItem>,
    pub(crate) block: String,
    pub(crate) dirty_at: Option<Instant>,
    pub(crate) sched_key: String,
    pub(crate) fired: HashMap<i64, Time>,
    /// The last moment of the clock that came on the dot.
    pub(crate) struck: Time,
    pub(crate) remote_on: i64,
    /// The track that a live show interrupted: it must not count as on air again,
    pub(crate) held: i64,
    /// and the same one, when it goes on after the show.
    pub(crate) paused: Option<OnAir>,
    pub(crate) paused_at: Time,
    pub(crate) silent: bool,
    /// By item of the queue: how it leaves.
    pub(crate) leaving: HashMap<i64, crate::passages::Leaving>,
    /// Playlist and track of what was passed over because the storage did not answer.
    pub(crate) unheard: std::collections::HashSet<(i64, i64)>,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct OnAir {
    pub history_id: i64,
    #[serde(skip)]
    pub item: i64,
    pub song_id: String,
    pub media_id: Option<i64>,
    pub title: String,
    pub artist: String,
    pub album: String,
    pub playlist_id: Option<i64>,
    pub playlist: String,
    pub streamer_id: Option<i64>,
    pub request_id: Option<i64>,
    pub campaign_id: Option<i64>,
    pub announce_id: Option<i64>,
    pub host: bool,
    pub started_at: Time,
    pub duration: f64,
    pub is_jingle: bool,
    pub is_live: bool,
    pub dedication: Option<Dedication>,
}

#[derive(Default)]
struct Air {
    want: bool,
    since: Option<Time>,
    restarts: i64,
    error: String,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct Status {
    pub running: bool,
    pub wanted: bool,
    pub started_at: Option<Time>,
    pub restarts: i64,
    pub last_error: String,
}

/// Whether the station has written its own code for the engine of 1.x. Comments and empty lines are not code.
pub fn has_code(b: &BroadcastConfig) -> bool {
    b.custom_code().iter().any(|c| c.lines().map(str::trim).any(|l| !l.is_empty() && !l.starts_with('#')))
}

impl App {
    /// The engine of a station. It is made when it is needed.
    pub fn engine(&self, id: i64) -> Arc<Engine> {
        if let Some(e) = self.engines.read().unwrap().get(&id) {
            return e.clone();
        }
        let mut l = self.engines.write().unwrap();
        let make = || {
            let e = Engine::new(self.arc(), id);
            if self.on.load(Ordering::Relaxed) {
                e.run(); // a new station
            }
            e
        };
        l.entry(id).or_insert_with(make).clone()
    }

    /// The stations of this server, in order.
    pub fn engines(&self) -> Vec<Arc<Engine>> {
        self.engines.read().unwrap().values().cloned().collect()
    }

    /// Those whose sound is going out.
    pub fn running(&self) -> Vec<Arc<Engine>> {
        self.engines().into_iter().filter(|e| e.running()).collect()
    }

    pub(crate) async fn drop_engine(&self, id: i64) {
        let e = self.engines.write().unwrap().remove(&id);
        if let Some(e) = e {
            e.end(false).await;
            self.quick.free(&e.folder());
        }
    }
}

impl Engine {
    fn new(app: Arc<App>, id: i64) -> Arc<Engine> {
        Arc::new(Engine {
            app,
            id,
            st: ArcSwap::from_pointee(Station { id, ..Default::default() }),
            mounts: ArcSwap::default(),
            zone: ArcSwap::from_pointee((String::new(), TimeZone::UTC)),
            refused: ArcSwap::default(),
            plan: Kept::default(),
            clocks: Kept::default(),
            relays: Kept::default(),
            calls: Kept::default(),
            songs: Kept::default(),
            past_songs: Kept::default(),
            taken: Kept::default(),
            kept_since: Kept::default(),
            ranks: Kept::default(),
            joints: Kept::default(),
            deck: Default::default(),
            warming: Default::default(),
            ads: Default::default(),
            process: ArcSwapOption::empty(),
            on: AtomicBool::new(false),
            air: Default::default(),
            live: Default::default(),
            sharing: Default::default(),
            parts: Default::default(),
            voting: Default::default(),
            asked: Default::default(),
            goals: Default::default(),
            screen: Default::default(),
            chat: Default::default(),
            room: Default::default(),
            advised: Default::default(),
            month: Default::default(),
            probed: Default::default(),
            tv: Default::default(),
            host_turn: Default::default(),
            changed: Notify::new(),
            away: ArcSwapOption::empty(),
            parting: AtomicBool::new(false),
            left: AtomicBool::new(false),
            gone: AtomicBool::new(false),
        })
    }

    /// The station as it is now. When somebody changes it, it is another one.
    pub fn st(&self) -> Arc<Station> {
        self.st.load_full()
    }

    pub fn zone(&self) -> TimeZone {
        self.zone.load().1.clone()
    }

    pub fn folder(&self) -> PathBuf {
        self.app.cfg.data.join("stations").join(self.id.to_string())
    }

    pub fn log_path(&self) -> PathBuf {
        self.folder().join(process::LOG_NAME)
    }

    /// The streams of the station, the main one first.
    pub fn mounts(&self) -> Arc<Vec<Mount>> {
        self.mounts.load_full()
    }

    /// A stream by its name; without a name, the main one. Listeners come in even while the database is busy.
    pub fn mount(&self, name: &str) -> Option<Mount> {
        self.mounts.load().iter().find(|m| name.is_empty() || m.name == name).cloned()
    }

    pub fn refuses(&self, player: &str) -> bool {
        self.refused.load().iter().any(|r| r.is_match(player))
    }

    /// It never waits.
    pub fn running(&self) -> bool {
        self.on.load(Ordering::Relaxed)
    }

    pub fn status(&self) -> Status {
        let a = self.air.lock().unwrap();
        Status { running: self.running(), wanted: a.want, started_at: a.since.filter(|_| self.running()), restarts: a.restarts, last_error: a.error.clone() }
    }

    /// What people see about the tracks is no longer true.
    pub fn songs_changed(&self) {
        self.songs.forget();
        self.past_songs.forget();
    }

    pub fn log(&self, line: &str) {
        process::write_log(&self.folder(), &format!("[openregia] {line}"));
    }

    /// Reads the station again from the database, and changes what has changed while it plays.
    pub async fn reload(&self) -> Result<()> {
        let db = &self.app.db;
        let Some(st) = db.get::<Station>(self.id).await? else { return Ok(()) };
        let mounts: Vec<Mount> = db.all("WHERE station_id = $1 ORDER BY is_default DESC, id", &[&self.id]).await?;
        if self.zone.load().0 != st.timezone {
            self.zone.store(Arc::new((st.timezone.clone(), TimeZone::get(&st.timezone).unwrap_or(TimeZone::UTC))));
        }
        self.refused.store(Arc::new(players_like(&st.access.banned_agents)));
        let enabled = st.is_enabled;
        // The ads that change with the place are made in advance, with the sound of each address.
        let sounds = |b: &BroadcastConfig, l: &[Mount]| {
            (sound_of(b).processing, tone_of(&b.hls_sound, &b.hls_ear, b), l.iter().map(|m| tone_of(&m.sound, &m.ear, b)).collect::<Vec<_>>())
        };
        if st.local_ads && sounds(&st.broadcast, &mounts) != sounds(&self.st().broadcast, &self.mounts()) {
            let e = self.app.engine(self.id);
            tokio::spawn(async move {
                tokio::time::sleep(Duration::from_secs(2)).await;
                e.safely(e.ready_ads()).await;
            });
        }
        self.st.store(Arc::new(st));
        let unfit: Vec<Mount> = mounts.iter().filter(|m| !m.intro_path.is_empty() && has_intro(&m.format) && !intro_fits(m)).cloned().collect();
        if !unfit.is_empty() {
            let (app, id) = (self.app.clone(), self.id);
            tokio::spawn(async move { app.fit_intros(id, unfit).await });
        }
        self.mounts.store(Arc::new(mounts));
        self.relays.forget();
        self.songs.forget();
        if enabled && let Some(p) = &*self.process.load() {
            p.order(&Order::Config(Box::new(self.config().await?)));
        }
        self.changed.notify_one();
        Ok(())
    }

    /// Everything that the process has to know.
    pub(crate) async fn config(&self) -> Result<wire::Config> {
        let (db, st) = (&self.app.db, self.st());
        let b = &st.broadcast;
        let sleeps = |format: &str| b.encode_on_demand && matches!(format, "mp3" | "aac" | "aacplus");
        let kbps = |n: i64| self.most(n).clamp(0, 2000) as u32;
        let mounts = self.mounts();
        let hls: Vec<HlsStream> = if st.enable_hls { db.all("WHERE station_id = $1 ORDER BY bitrate", &[&self.id]).await? } else { vec![] };
        let relays: Vec<Relay> = if self.app.may_leave().is_err() { vec![] } else { db.all("WHERE station_id = $1 ORDER BY id", &[&self.id]).await? };
        let sql = "WHERE station_id = $1 AND is_enabled AND source = $2 AND remote_type <> 'playlist' AND remote_url <> '' ORDER BY id";
        let remotes: Vec<Playlist> = db.all(sql, &[&self.id, &kind::REMOTE]).await?;
        let courtesy = if tokio::fs::try_exists(&st.fallback_path).await.unwrap_or(false) { st.fallback_path.clone() } else { String::new() };
        let mut c = wire::Config {
            station: self.id,
            name: st.name.clone(),
            genre: st.genre.clone(),
            sound: sound::Settings { silence: b.silence_seconds, emergency: self.emergency().to_string_lossy().into_owned(), courtesy, ..sound_of(b) },
            mounts: (mounts.iter())
                .map(|m| wire::Mount {
                    name: m.name.clone(),
                    codec: station::codec_of(&m.format),
                    kbps: kbps(m.bitrate),
                    sleeps: m.relay_url.is_empty() && sleeps(&m.format),
                    from: Some(m.relay_url.clone()).filter(|u| !u.is_empty()),
                    own: m.id.to_string(),
                    tone: if m.relay_url.is_empty() { tone_of(&m.sound, &m.ear, b) } else { Tone::Station },
                })
                .collect(),
            hls: Some(wire::Hls {
                seconds: b.hls_segment,
                list: b.hls_segments.max(0) as usize,
                low: b.low_delay,
                sleeps: b.encode_on_demand || b.low_delay,
                qualities: hls.iter().map(|h| (h.name.clone(), kbps(h.bitrate))).collect(),
                tone: tone_of(&b.hls_sound, &b.hls_ear, b),
            })
            .filter(|h| !h.qualities.is_empty()),
            relays: (relays.into_iter())
                .filter(|r| r.enable_autodj && !r.source_host.is_empty() && !vault::locked(&r.source_password))
                .map(|r| wire::Relay {
                    id: r.id,
                    kind: r.r#type,
                    host: r.source_host,
                    port: r.source_port as u16,
                    user: r.source_user,
                    password: r.source_password,
                    mount: r.source_mount,
                    codec: station::codec_of(&r.format),
                    kbps: kbps(r.bitrate),
                    public: r.is_public,
                })
                .collect(),
            remotes: remotes.into_iter().map(|p| wire::Remote { id: p.id, url: p.remote_url, reserve: p.remote_buffer }).collect(),
            past: (mounts.iter().find(|m| rewindable(&m.format)).filter(|_| st.back_minutes > 0)).map(|m| wire::Past {
                mount: m.name.clone(),
                seconds: st.back_minutes as f64 * 60.0,
                folder: self.folder().join("past").to_string_lossy().into_owned(),
            }),
            reserve: b.listen_buffer,
            live_reserve: b.dj_buffer.max(0.5),
            // Nobody is let in beyond the limit. This is the wall behind it, with some room for who has just come in.
            bandwidth: st.limits.bandwidth.max(0) as u64 * 1250,
            cores: st.limits.cores.max(0) as usize,
            memory: st.limits.memory.max(0) as u64,
            agent: format!("OpenRegia/{}", crate::VERSION),
        };
        c.sound.untouched = c.mounts.iter().map(|m| m.tone).chain(c.hls.iter().map(|h| h.tone)).any(|t| t != Tone::Station);
        if self.app.carrying() {
            // The second server, while it waits: the addresses of the main one, and nothing of its own.
            for m in &mut c.mounts {
                (m.from, m.sleeps) = (self.app.carried(&st.short_name, &m.name), false);
            }
            (c.hls, c.past) = (None, None);
            c.relays.clear();
            c.remotes.clear();
        }
        Ok(c)
    }

    fn emergency(&self) -> PathBuf {
        self.folder().join("emergency.m3u")
    }

    /// Saves a list of tracks that the process can play on its own.
    pub(crate) async fn write_emergency(&self) -> Result<()> {
        let sql = "WHERE id IN (SELECT pm.media_id FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id
			WHERE p.station_id = $1 AND p.is_enabled AND NOT p.is_jingle AND p.type = 'default') LIMIT 500";
        let mut list = String::from("#EXTM3U\n");
        for m in self.app.db.all::<Media>(sql, &[&self.id]).await? {
            if let Ok(d) = self.app.driver(m.storage_id).await
                && let Some(p) = d.ready(&m.path).await
            {
                list += &format!("{}\n", p.display());
            }
        }
        let tmp = self.folder().join(".emergency.tmp");
        tokio::fs::create_dir_all(self.folder()).await?;
        tokio::fs::write(&tmp, list).await?;
        Ok(tokio::fs::rename(&tmp, self.emergency()).await?)
    }

    // ------------------------------------------------------------ the process

    pub(crate) fn order(&self, o: &Order) -> bool {
        if matches!(o, Order::Skip) {
            self.hurry();
        }
        self.process.load().as_ref().is_some_and(|p| p.order(o))
    }

    pub fn process(&self) -> Option<Arc<Process>> {
        self.process.load_full()
    }

    /// Asks the process something. None: it is not there, or it does not answer.
    pub async fn ask<T: serde::de::DeserializeOwned>(&self, q: &Question) -> Option<(T, Vec<u8>)> {
        self.process()?.ask(q).await
    }

    pub async fn sound(&self) -> Option<sound::mixer::Status> {
        self.ask::<wire::State>(&Question::Status).await?.0.mixer
    }

    /// It has to go on air as soon as there is a process.
    pub(crate) fn want(&self) {
        let mut a = self.air.lock().unwrap();
        a.want = true;
        a.error = if has_code(&self.st().broadcast) { note("on_air_and_your_liquidsoap_code_is_kept", &[]) } else { String::new() };
        self.changed.notify_one();
    }

    /// Puts the station on air.
    pub async fn start(self: &Arc<Self>) -> Result<()> {
        self.reload().await?;
        if !self.st().is_enabled {
            refuse!("the_station_is_disabled");
        }
        self.want();
        // The process is there already: it is a moment.
        for _ in 0..200 {
            if self.running() {
                break;
            }
            sleep(Duration::from_millis(25)).await;
        }
        Ok(())
    }

    /// It should be on, even if it is not right now.
    pub(crate) fn wanted(&self) -> bool {
        self.air.lock().unwrap().want
    }

    pub async fn stop(self: &Arc<Self>) {
        {
            let mut a = self.air.lock().unwrap();
            (a.want, a.restarts, a.error) = (false, 0, String::new());
        }
        self.cut_live();
        self.forget_lost().await;
        self.changed.notify_one();
        for _ in 0..200 {
            if !self.running() {
                break;
            }
            sleep(Duration::from_millis(25)).await;
        }
    }

    /// Up to 1.x a change of the sound needed this. Now it only begins again from a new track.
    pub async fn restart(self: &Arc<Self>) -> Result<()> {
        self.check_configuration().await?;
        self.stop().await;
        self.start().await
    }

    /// Says why the settings of the sound could not be used, if that is so.
    pub async fn check_configuration(&self) -> Result<()> {
        if has_code(&self.st().broadcast) {
            refuse!("invalid_audio_configuration_error", "error" = self.app.t("your_liquidsoap_code_does_not_run", &[]));
        }
        self.config().await.map(drop)
    }

    /// What the process of the sound was told, to be read by a person.
    pub async fn configuration(&self) -> Result<String> {
        let st = self.st();
        let mut c = self.config().await?;
        c.relays.iter_mut().for_each(|r| r.password = "••••••".into());
        let relays: serde_json::Map<String, serde_json::Value> =
            c.relays.iter().map(|r| Ok((format!("relay_{}", r.id), serde_json::to_value(r)?))).collect::<Result<_>>()?; // by name
        let mut shown = serde_json::to_value(&c)?;
        shown["relays"] = relays.into();
        let mut s = serde_json::to_string_pretty(&shown)?;
        for (name, code) in ["top", "before_fade", "before_live", "before_output", "bottom"].iter().zip(st.broadcast.custom_code()) {
            if !code.trim().is_empty() {
                s += &format!("\n\n// {name}\n{}", TYPED.replace_all(code, "${1}••••••\""));
            }
        }
        for secret in [&st.api_secret, &st.harbor_pass].into_iter().filter(|s| !s.is_empty()) {
            s = s.replace(&**secret, "••••••");
        }
        Ok(s)
    }

    /// The station is being deleted, or it comes back when OpenRegia starts again.
    async fn end(self: &Arc<Self>, back: bool) {
        self.gone.store(true, Ordering::Relaxed);
        if self.left.load(Ordering::Relaxed) {
            tokio::join!(self.stop_video(back), self.stop_tv()); // for who listens nothing ends
        } else {
            tokio::join!(self.stop(), self.stop_video(back), self.stop_tv());
        }
        self.order(&Order::Bye);
        self.changed.notify_one();
    }

    pub(crate) async fn leave(&self) {
        self.gone.store(true, Ordering::Relaxed);
        if let Some(p) = &*self.process.load() {
            p.close();
        }
        self.changed.notify_one();
        tokio::join!(self.stop_video(true), self.stop_tv());
    }

    /// Everything stops: the whole server is being turned off.
    pub(crate) async fn shut(self: &Arc<Self>) {
        self.end(true).await;
    }

    /// Looks after the station for as long as it exists.
    pub(crate) fn run(self: &Arc<Self>) {
        let me = self.clone();
        crate::tasks::always("a station", move || me.clone().look_after());
        let me = self.clone();
        tokio::spawn(async move {
            let mut every = tokio::time::interval(Duration::from_secs(1));
            every.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Delay);
            for n in 0u64.. {
                every.tick().await;
                if me.gone.load(Ordering::Relaxed) {
                    return;
                }
                me.safely(me.second(n)).await;
            }
        });
    }

    async fn second(self: &Arc<Self>, n: u64) {
        if self.running() && !self.parting.load(Ordering::Relaxed) {
            self.tick().await;
            self.share().await;
            self.poll().await;
            if n % 600 == 599 {
                self.write_emergency().await.noted("the emergency list");
                process::trim_log(&self.folder());
            }
        }
        if n % 3 == 0 {
            self.tend_video().await;
        }
        if n % 5 == 0 {
            self.tend_tv().await;
        }
    }

    /// Keeps an unexpected error inside the station that caused it: the others go on.
    pub(crate) async fn safely(&self, f: impl Future<Output = ()>) {
        if let Err(e) = AssertUnwindSafe(f).catch_unwind().await {
            let why = e.downcast_ref::<String>().map(String::as_str).or_else(|| e.downcast_ref::<&str>().copied()).unwrap_or("?");
            tracing::error!(station = self.id, why, "internal error in the station");
        }
    }

    /// There is a process while the station is enabled, on air or not. When it ends by itself, another one starts.
    async fn look_after(self: Arc<Self>) {
        let folder = self.folder();
        let mut child: Option<std::process::Child> = None;
        let mut fails = 0;
        while !self.gone.load(Ordering::Relaxed) {
            if !self.st().is_enabled || self.app.cfg.no_stations {
                self.order(&Order::Bye);
                self.changed.notified().await;
                continue;
            }
            let found = match Process::find(&folder) {
                Ok(p) => Some(p),
                Err(_) => {
                    if let Some(c) = &mut child {
                        let _ = c.wait(); // it is over: nothing is left of it
                    }
                    self.write_emergency().await.noted("the emergency list");
                    child = Process::start(&self.app.cfg, &folder).noted("a station does not start");
                    let mut p = None;
                    for _ in 0..200 {
                        sleep(Duration::from_millis(25)).await;
                        p = Process::find(&folder).ok();
                        if p.is_some() {
                            break;
                        }
                    }
                    p
                }
            };
            let began = Instant::now();
            if let Some((p, news)) = found {
                self.process.store(Some(p.clone()));
                self.follow(&p, news).await;
                self.process.store(None);
                p.close();
            }
            let was = self.on.swap(false, Ordering::Relaxed);
            if self.gone.load(Ordering::Relaxed) || !self.st().is_enabled {
                continue;
            }
            let up = began.elapsed();
            fails = if up > Duration::from_secs(300) { 1 } else { fails + 1 };
            {
                let mut a = self.air.lock().unwrap();
                a.restarts += 1;
                a.error = note("the_sound_engine_stopped_on_its_own_after", &[("duration", &format!("{} s", up.as_secs()))]);
            }
            for c in self.app.hub.lose(self.id) {
                self.app.gone(self.id, c.id, c.record(), 0);
            }
            tracing::error!(station = self.id, after = up.as_secs(), "the process of a station ended");
            self.live_lost().await;
            self.close_song().await;
            if was {
                self.announce("station_offline");
            }
            let wait = (1 << (fails - 1).min(5)).min(30); // 1, 2, 4… the radio is silent meanwhile
            let _ = tokio::time::timeout(Duration::from_secs(wait), self.changed.notified()).await;
        }
        if let Some(mut c) = child {
            let _ = tokio::task::spawn_blocking(move || c.wait()).await;
        }
    }

    /// Listens to the process until it goes away.
    async fn follow(self: &Arc<Self>, p: &Arc<Process>, mut news: mpsc::UnboundedReceiver<News>) {
        let mut on = false; // what the process says
        loop {
            let want = self.air.lock().unwrap().want && self.st().is_enabled;
            if want != on && self.greeted(p) {
                on = want;
                self.turn(p, on).await;
            }
            if !self.st().is_enabled {
                p.order(&Order::Bye);
            }
            tokio::select! {
                n = news.recv() => match n {
                    Some(News::Hello { on: air, since, present, mounts, show, now, want, .. }) => {
                        on = air;
                        match self.config().await {
                            Ok(c) => drop(p.order(&Order::Config(Box::new(c)))),
                            Err(e) => tracing::error!(station = self.id, err = %e, "the settings of a station cannot be read"),
                        }
                        self.met(on, since, present, mounts, show, now, want).await;
                    }
                    Some(n) => self.safely(self.hear(n)).await,
                    None => return,
                },
                _ = self.changed.notified() => {}
            }
        }
    }

    fn greeted(&self, _: &Arc<Process>) -> bool {
        self.app.hub.met(self.id)
    }

    /// A process that was playing already, or a new one.
    #[allow(clippy::too_many_arguments)]
    async fn met(
        self: &Arc<Self>,
        on: bool,
        since: i64,
        present: Vec<wire::Present>,
        mounts: Vec<wire::MountState>,
        show: Option<wire::Show>,
        now: Option<Box<News>>,
        want: Option<u64>,
    ) {
        self.app.hub.meet(self.id, present, mounts);
        if !on {
            return;
        }
        {
            let mut a = self.air.lock().unwrap();
            (a.want, a.since) = (true, Some(Time::from_millis(since)));
        }
        self.on.store(true, Ordering::Relaxed);
        self.come_back(now).await.noted("what was on air");
        if let Some(s) = show {
            self.live_again(s).await;
        }
        if let Some(turn) = want {
            let me = self.clone();
            tokio::spawn(async move { me.safely(me.answer(turn)).await });
        }
    }

    /// Finds again what was on air when this process of ours ended.
    pub(crate) async fn come_back(self: &Arc<Self>, now: Option<Box<News>>) -> Result<()> {
        let sql = "WHERE station_id = $1 AND ended_at IS NULL ORDER BY started_at DESC";
        let Some(h) = self.app.db.one::<data::SongHistory>(sql, &[&self.id]).await? else { return Ok(()) };
        let mut d = self.deck.lock().await;
        let playlist = match h.playlist_id {
            Some(id) => self.app.db.list::<String>("SELECT name FROM playlists WHERE id = $1", &[&id]).await?.pop().unwrap_or_default(),
            None => h.relayed.clone(),
        };
        let item = match now.as_deref() {
            Some(News::OnAir { id: Some(id), .. }) => *id,
            _ => 0,
        };
        let o = OnAir {
            history_id: h.id,
            item,
            song_id: h.song_id,
            media_id: h.media_id,
            title: h.title,
            artist: h.artist,
            album: h.album,
            playlist_id: h.playlist_id,
            playlist,
            streamer_id: h.streamer_id,
            request_id: h.request_id,
            campaign_id: h.campaign_id,
            announce_id: h.announce_id,
            host: h.host,
            started_at: h.started_at,
            duration: h.duration,
            is_jingle: !h.visible,
            is_live: h.streamer_id.is_some(),
            dedication: match h.request_id {
                Some(r) => self.dedication_of(r).await,
                None => None,
            },
        };
        if !o.is_jingle {
            d.visible = Some(o.clone());
        }
        d.now = Some(o);
        drop(d);
        if let Some(News::OnAir { id, tags, .. }) = now.map(|n| *n) {
            self.feedback(id, tags).await; // it does nothing when it is the same track
        }
        Ok(())
    }

    async fn turn(self: &Arc<Self>, p: &Arc<Process>, on: bool) {
        if on {
            let mut back = None;
            if let Some(a) = self.was_left() {
                back = self.resume(&a).await.noted("the sound left before the update").map(|r| (a.clone(), r));
                if back.is_none() {
                    self.goes_on(0, true).await;
                }
            }
            {
                let mut d = self.deck.lock().await;
                (d.sched_key, d.remote_on) = (String::new(), 0);
                self.shared_reset();
                if back.is_none() {
                    self.app.db.run("UPDATE queue_items SET sent = false WHERE station_id = $1 AND sent", &[&self.id]).await.noted("the queue");
                    self.not_again().await;
                }
            }
            self.air.lock().unwrap().since = Some(Time::now());
            self.on.store(true, Ordering::Relaxed);
            match back {
                Some((a, r)) => {
                    p.order(&Order::Return(Box::new(r)));
                    self.resumed(&a);
                    self.publish().await; // for who listens nothing has happened
                }
                None => {
                    p.order(&Order::Air(true));
                    self.live_found(p);
                    self.announce("station_online");
                }
            }
        } else {
            p.order(&Order::Air(false));
            self.on.store(false, Ordering::Relaxed);
            self.close_song().await;
            self.announce("station_offline");
        }
    }

    async fn hear(self: &Arc<Self>, n: News) {
        match n {
            News::Resumes { at, hurried } => self.goes_on(at, hurried).await,
            News::Want(turn) => {
                let me = self.clone();
                tokio::spawn(async move { me.safely(me.answer(turn)).await });
            }
            News::OnAir { id, tags, .. } => self.feedback(id, tags).await,
            News::Failed { id, why } => {
                tracing::warn!(station = self.id, item = id, why, "a track cannot be played");
                self.log(&format!("Track skipped: item {id} ({why})"));
                let _ = self.app.db.delete::<QueueItem>(id).await;
            }
            News::Silence(on) => {
                let me = self.clone();
                tokio::spawn(async move { me.safely(me.silence(on)).await });
            }
            News::Ad { id, on: true } => {
                let me = self.clone();
                tokio::spawn(async move { me.safely(me.heard_by_area(id)).await });
            }
            News::Tone { of, on: true } => self.log(&format!("[own_{of}:3] Connection setup was successful: somebody listens, and its sound is made")),
            News::Tone { of, .. } => self.log(&format!("[own_{of}:3] Closing: nobody listens to it")),
            News::Ad { .. } => self.log("There was no silence before the ad, and everybody heard the same"),
            News::Mount(m) => self.app.hub.mount_is(self.id, m),
            News::Gone { id, record, bytes, .. } => self.app.gone(self.id, id, record, bytes),
            News::LiveOver { id, bytes, why, recorded } => self.live_over(id, bytes, &why, recorded).await,
            News::LiveBytes { id, bytes } => self.live_bytes(id, bytes),
            News::LiveHead { id, head } => self.live_head(id, &head),
            News::LiveDeaf { id, deaf } => self.live_deaf(id, deaf),
            News::Relay { id, on, why } => {
                self.log(&if on { format!("Relay {id}: connected") } else { format!("Relay {id}: {why}") });
            }
            News::Hello { .. } => {}
        }
    }

    /// Tells everybody that the station went on air, or off.
    pub(crate) fn announce(self: &Arc<Self>, trigger: &'static str) {
        let me = self.clone();
        tokio::spawn(async move {
            me.app.bus.tell(me.id, "status", &me.status(), false);
            me.publish().await;
            me.app.fire(me.id, trigger, None).await;
        });
    }

    /// Tells everybody what is on air now.
    pub(crate) async fn publish(self: &Arc<Self>) -> Arc<NowPlaying> {
        self.songs.forget();
        let np = Arc::new(self.now_playing().await);
        self.app.bus.tell(self.id, "nowplaying", &*np, true);
        self.show_video(Duration::from_secs(1));
        np
    }
}

/// Which kinds of stream can be heard from a moment of the past: those made of pieces that stand on their own.
pub(crate) fn rewindable(format: &str) -> bool {
    matches!(format, "mp3" | "aac" | "aacplus")
}

/// The names of the players that may not listen. An asterisk stands for anything.
/// What people write in their own code between quotes, and nobody else should read.
static TYPED: LazyLock<Regex> = LazyLock::new(|| Regex::new(r#"((?:password|license_key)=")(?:[^"\\]|\\.)*""#).expect("it is right"));

fn players_like(names: &[String]) -> Vec<Regex> {
    (names.iter().map(|n| n.trim()).filter(|n| !n.is_empty())).filter_map(|n| Regex::new(&format!("(?is)^{}$", regex::escape(n).replace(r"\*", ".*"))).ok()).collect()
}

/// The numbers of a sound that was set by ear.
pub(crate) fn ear_of(e: &data::Ear, b: &BroadcastConfig) -> sound::ear::Ear {
    let level = if b.loudness_enabled { b.loudness_target } else { sound::ear::LEVEL };
    sound::ear::Ear { eq: e.eq, squeeze: e.squeeze, speed: e.speed, louder: e.louder, even: e.even, level }
}

/// How an address sounds, by its settings.
pub(crate) fn tone_of(sound: &str, ear: &data::Ear, b: &BroadcastConfig) -> Tone {
    match sound {
        "ear" => Tone::Ear(ear_of(ear, b)),
        "plain" if sound_of(b).processing != Processing::None => Tone::Plain,
        _ => Tone::Station,
    }
}

/// What the sound of a station is like, by its settings.
pub(crate) fn sound_of(b: &BroadcastConfig) -> sound::Settings {
    sound::Settings {
        crossfade: match &*b.crossfade_type {
            "none" => Crossfade::None,
            "smart" => Crossfade::Smart,
            _ => Crossfade::Normal,
        },
        seconds: b.crossfade_seconds,
        processing: match &*b.processing {
            "soft" => Processing::Soft,
            "radio" => Processing::Radio,
            "voice" => Processing::Voice,
            "ear" => Processing::Ear(ear_of(&b.ear, b)),
            "stereotool" if !b.stereo_tool_library.is_empty() => {
                Processing::StereoTool { library: b.stereo_tool_library.clone(), key: b.stereo_tool_key.clone(), preset: b.stereo_tool_preset.clone() }
            }
            _ => Processing::None,
        },
        ..Default::default()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn code_of_a_station() {
        let b = |s: &str| BroadcastConfig { custom_before_output: s.into(), ..Default::default() };
        assert!(!has_code(&b("")) && !has_code(&b("# nothing yet\n\n   # really")) && has_code(&b("# louder\nradio = amplify(1.2, radio)")));
    }

    #[test]
    fn players() {
        let l = players_like(&["VLC*".into(), " ".into(), "bad.player".into()]);
        assert!(l.len() == 2 && l[0].is_match("vlc/3.0.18 LibVLC") && !l[1].is_match("badXplayer") && l[1].is_match("Bad.Player"));
    }
}
