//! Everything that goes out of a station right now, measured and not just planned.

use crate::hub::Counts;
use crate::live::LiveView;
use crate::machine::Load;
use crate::{App, Engine, Noted, Result, either};
use data::{BroadcastConfig, HlsStream, Media, Relay, Time};
use serde::Serialize;
use sound::level::{Meter, Reading};
use std::sync::Mutex;
use tokio::io::AsyncReadExt;
use tokio::sync::watch;
use wire::{Order, Question, Tap};

#[derive(Serialize)]
pub struct Transmission {
    pub running: bool,
    pub since: Option<Time>,
    pub source: Source,
    pub station: Treatment,
    pub audio: Vec<Audio>,
    pub hls: Hls,
    pub video: Pictures,
    pub server: Load,
}

/// Where the sound comes from.
#[derive(Default, Serialize)]
pub struct Source {
    /// track, jingle, live, relay, or nothing
    pub kind: &'static str,
    pub title: String,
    pub artist: String,
    pub file: Option<files::Format>,
    pub loudness: Option<f64>,
    pub peak: Option<f64>,
    /// dB, applied to the file.
    pub gain: f64,
    pub live: Option<LiveView>,
}

/// What the station does to the sound.
#[derive(Serialize)]
pub struct Treatment {
    pub rate: i64,
    pub processing: String,
    /// Every track is brought to the same loudness.
    pub level: bool,
    pub target: f64,
    /// Seconds, 0 without.
    pub crossfade: f64,
    /// The station wrote its own code for 1.x.
    pub custom: bool,
}

#[derive(Default, Serialize)]
pub struct Audio {
    /// mount, hls, relay
    pub kind: &'static str,
    pub name: String,
    pub format: String,
    /// kbps, planned.
    pub bitrate: i64,
    pub rate: i64,
    pub online: bool,
    /// It is encoded when somebody listens, and nobody does.
    pub asleep: bool,
    /// Measured.
    pub kbps: i64,
    /// kbps, to all the listeners together.
    pub out: i64,
    pub listeners: i64,
}

/// Who listens to the automatic quality moves from one to the other by themselves.
#[derive(Default, Serialize)]
pub struct Hls {
    pub listeners: i64,
    pub out: i64,
}

#[derive(Default, Serialize)]
pub struct Pictures {
    /// The devices of whoever watches draw it.
    pub device: bool,
    /// There.
    pub watchers: i64,
    pub outputs: Vec<Shown>,
    /// Frames skipped because the processor could not keep up.
    pub late: i64,
}

#[derive(Serialize)]
pub struct Shown {
    #[serde(flatten)]
    pub state: video::State,
    /// Of the live; empty for the public page and the calls.
    pub name: String,
    pub page: bool,
    pub calls: bool,
    pub w: i32,
    pub h: i32,
    pub fps: u32,
    /// As people call it.
    pub codec: &'static str,
    /// kbps, planned.
    pub picture: u32,
    pub sound: u32,
    /// Measured.
    pub kbps: i64,
    /// KB of the heaviest second in the last minute.
    pub peak: i64,
    /// Connections opened.
    pub times: i64,
    /// The computer that makes it. Empty: the server.
    pub by: String,
}

/// The format of the file on air.
pub(crate) type Probed = Mutex<(i64, Option<files::Format>)>;

impl Engine {
    pub async fn transmission(&self) -> Result<Transmission> {
        let (st, status, db) = (self.st(), self.status(), &self.app.db);
        let b = &st.broadcast;
        let hub = &self.app.hub;
        let per = hub.per_mount(self.id);
        let here = |name: &str| per.get(name).map_or(0, |c: &Counts| c.total);
        let mut audio = vec![];
        // What the hub knows is only what has changed for who listens.
        let now = self.ask::<Vec<wire::MountState>>(&Question::Mounts).await.map_or(vec![], |a| a.0);
        for m in self.mounts().iter() {
            let s = now.iter().find(|s| s.name == m.name).cloned().unwrap_or_default();
            audio.push(Audio {
                kind: "mount",
                name: either(&m.display_name, &m.name).into(),
                format: m.format.clone(),
                bitrate: m.bitrate,
                rate: if m.format == "opus" { 48000 } else { 44100 },
                online: s.online,
                asleep: s.asleep,
                kbps: s.made.kbps,
                out: s.sent.kbps,
                listeners: here(&m.name),
            });
        }
        let mut hls = Hls::default();
        if st.enable_hls {
            let (state, _) = self.ask::<wire::State>(&Question::Status).await.unwrap_or_default();
            hls.out = hub.hls_out(self.id).kbps;
            for v in db.all::<HlsStream>("WHERE station_id = $1 ORDER BY bitrate", &[&self.id]).await? {
                let made = state.qualities.iter().find(|q| q.0 == v.name);
                let kbps = made.map_or(0, |q| q.1); // nothing in the first seconds: it is counted over some of them
                let online = (made.is_some() || state.hls_asleep) && status.running;
                hls.listeners += here(&v.name);
                audio.push(Audio {
                    kind: "hls",
                    name: v.name,
                    format: v.format,
                    bitrate: v.bitrate,
                    rate: 44100,
                    online,
                    asleep: state.hls_asleep,
                    kbps,
                    ..Default::default()
                });
            }
        }
        for r in db.all::<Relay>("WHERE station_id = $1 ORDER BY id", &[&self.id]).await? {
            let listeners = self.app.relays.get(r.id).total;
            audio.push(Audio {
                kind: "relay",
                name: crate::relays::relay_name(&r).into(),
                format: r.format,
                bitrate: r.bitrate,
                rate: 44100,
                online: status.running,
                listeners,
                ..Default::default()
            });
        }
        Ok(Transmission {
            running: status.running,
            since: status.started_at,
            source: self.air_source(b).await?,
            station: Treatment {
                rate: 44100,
                processing: either(&b.processing, "none").into(),
                level: b.loudness_enabled,
                target: b.loudness_target,
                crossfade: if b.crossfade_type == "none" { 0.0 } else { b.crossfade_seconds },
                custom: b.custom_code().iter().any(|c| !c.is_empty()),
            },
            audio,
            hls,
            video: self.air_video().await?,
            server: self.app.machine.load(),
        })
    }

    async fn air_source(&self, b: &BroadcastConfig) -> Result<Source> {
        let mut s = Source::default();
        let now = self.deck.lock().await.now.clone();
        if let Some(n) = &now {
            (s.title, s.artist) = (n.title.clone(), n.artist.clone());
        }
        if let Some(l) = self.live() {
            (s.kind, s.live) = ("live", Some(l.view()));
            return Ok(s);
        }
        let Some(n) = now.filter(|_| self.running()) else { return Ok(Source::default()) };
        s.kind = match n.media_id {
            None => "relay",
            _ if n.is_jingle => "jingle",
            _ => "track",
        };
        if let Some(id) = n.media_id
            && let Some(m) = self.app.db.get::<Media>(id).await?
        {
            (s.file, s.loudness, s.peak, s.gain) = (self.probe(&m), m.loudness, m.true_peak, crate::handover::gain(&m, b));
        }
        Ok(s)
    }

    /// It looks at the file once, and says what it found the next time.
    fn probe(&self, m: &Media) -> Option<files::Format> {
        let mut p = self.probed.lock().unwrap();
        if p.0 != m.id {
            *p = (m.id, None);
            let (app, id, m) = (self.app.clone(), self.id, m.clone());
            tokio::spawn(async move {
                let f = async { Ok::<_, crate::Error>(files::format_of(&app.driver(m.storage_id).await?.local(&m.path).await?).await?) };
                if let Ok(f) = f.await {
                    let me = app.engine(id);
                    let mut p = me.probed.lock().unwrap();
                    if p.0 == m.id {
                        p.1 = Some(f);
                    }
                }
            });
        }
        p.1.clone()
    }

    /// Measures the sound as it leaves the station. None while there is none.
    pub fn levels(&self) -> Option<watch::Receiver<Reading>> {
        if !self.running() {
            return None;
        }
        let mut c = self.tap(Tap::Samples, 0.0)?;
        let (tx, rx) = watch::channel(Reading::default());
        tokio::spawn(async move {
            let (mut m, mut b, mut have) = (Meter::default(), vec![0u8; 32 << 10], 0);
            loop {
                let n = tokio::select! {
                    n = c.read(&mut b[have..]) => n.unwrap_or(0),
                    _ = tx.closed() => return,
                };
                if n == 0 {
                    return;
                }
                have += n;
                let whole = have / 4 * 4;
                let side = |b: &[u8]| i16::from_le_bytes([b[0], b[1]]);
                let pcm: Vec<[i16; 2]> = b[..whole].chunks_exact(4).map(|f| [side(f), side(&f[2..])]).collect();
                m.add(&pcm, |r| {
                    let _ = tx.send(r);
                });
                b.copy_within(whole..have, 0);
                have -= whole;
            }
        });
        Some(rx)
    }

    /// The sound of the station, for another part of this program.
    pub fn tap(&self, what: Tap, past: f64) -> Option<tokio::net::UnixStream> {
        let mine = self.plug(what, past)?;
        mine.set_nonblocking(true).ok()?;
        tokio::net::UnixStream::from_std(mine).ok()
    }

    /// The same, for who waits for it.
    pub(crate) fn plug(&self, what: Tap, past: f64) -> Option<std::os::unix::net::UnixStream> {
        let (mine, theirs) = wire::socket_pair().noted("no connection to the station")?;
        self.process()?.give(&Order::Tap { what, past }, vec![], theirs);
        Some(mine)
    }
}

impl App {
    pub fn load(&self) -> Load {
        self.machine.load()
    }
}
