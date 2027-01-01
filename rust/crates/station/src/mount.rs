//! An address that people listen to: the last seconds of its sound, and the encoder that makes it.
//!
//! The master is always there, so an encoder does not have to be: the first listener starts it, and it goes through the last seconds
//! of the master in an instant. Whoever arrives finds the same reserve as if it had never stopped.

use crate::ads::Stretch;
use crate::master::{Master, Shown};
use crate::pour::{pour, pour_ogg};
use base::rate::Meter;
use sound::encode::{Codec, encoder};
use sound::{frames, seconds};
use std::collections::VecDeque;
use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::sync::{Arc, Condvar, Mutex};
use std::time::{Duration, Instant};
use wire::MountState;

/// Seconds of sound that travel together. Sending less at a time would cost the processor several times as much, for the same sound.
pub const PIECE: f64 = 0.25;
/// Seconds set aside. Whoever is behind by more than this has lost them.
pub const KEPT: f64 = 32.0;
/// The most that somebody can receive at once.
pub const MOST_BURST: f64 = 10.0;
/// How long an encoder goes on after the last listener.
pub const REST: Duration = Duration::from_secs(120);
/// How long a listener waits for the sound to come back.
pub const GRACE: Duration = Duration::from_secs(90);

pub struct Chunk {
    pub data: Vec<u8>,
    pub shown: Arc<Shown>,
    /// When its last sample was ready, in milliseconds.
    pub at: i64,
    /// Where it ends in the broadcast. 0: nobody counts the samples.
    pub till: i64,
    /// Seconds.
    pub long: f64,
    /// The headers of a new title.
    pub head: bool,
    /// Who is in some areas hears something else in the place of it.
    pub other: Option<Stretch>,
}

impl Chunk {
    /// The sound for who is in an area of its ad.
    pub fn of(&self, area: Option<usize>) -> &[u8] {
        self.other.as_ref().and_then(|o| o.of(area)).unwrap_or(&self.data)
    }
}

pub struct Mount {
    pub name: String,
    pub made: Meter,
    pub sent: Meter,
    /// Listeners, taps, whatever needs the sound.
    pub users: AtomicUsize,
    state: Mutex<State>,
    news: Condvar,
    master: Arc<Master>,
    /// Called at every new piece.
    bell: Box<dyn Fn() + Send + Sync>,
}

struct State {
    want: wire::Mount,
    reserve: f64,
    ring: VecDeque<Arc<Chunk>>,
    first: u64, // the number of the first in the ring
    head: Option<Arc<Chunk>>,
    encoder: Option<Arc<AtomicBool>>, // true: it must stop
    since: i64,
    quiet: Instant, // the last time that somebody was there
    kind: String,   // what somebody else's stream says it is
    last: Option<Instant>,
    outside: Option<Arc<AtomicBool>>,
}

/// What a listener gets first.
pub struct Start {
    /// They hear only what ends after this place.
    pub after: i64,
    pub next: u64,
    pub head: Option<Arc<Chunk>>,
}

impl Mount {
    pub fn new(want: wire::Mount, reserve: f64, master: Arc<Master>, bell: Box<dyn Fn() + Send + Sync>) -> Arc<Mount> {
        let state = State {
            want: want.clone(),
            reserve,
            ring: VecDeque::new(),
            first: 1,
            head: None,
            encoder: None,
            since: 0,
            quiet: Instant::now(),
            kind: String::new(),
            last: None,
            outside: None,
        };
        let m = Arc::new(Mount {
            name: want.name,
            made: Meter::default(),
            sent: Meter::default(),
            users: AtomicUsize::new(0),
            state: Mutex::new(state),
            news: Condvar::new(),
            master,
            bell,
        });
        m.stay();
        m
    }

    pub fn want(&self) -> wire::Mount {
        self.state.lock().unwrap().want.clone()
    }

    /// Takes the new settings. Whoever listens is left alone.
    pub fn set(self: &Arc<Self>, want: wire::Mount, reserve: f64) {
        let again = {
            let mut s = self.state.lock().unwrap();
            let other = (want.codec, want.kbps, &want.from) != (s.want.codec, s.want.kbps, &s.want.from);
            let on = s.encoder.is_some();
            s.want = want;
            s.reserve = reserve;
            if other {
                s.stop();
            }
            other && on && s.want.from.is_none()
        };
        if again {
            self.wake(0.0);
        }
        self.stay();
    }

    /// Starts what must always be on.
    fn stay(self: &Arc<Self>) {
        let mut s = self.state.lock().unwrap();
        if let Some(url) = s.want.from.clone() {
            if s.outside.is_none() {
                let stop = Arc::new(AtomicBool::new(false));
                s.outside = Some(stop.clone());
                let me = self.clone();
                thread("outside", 256, move || crate::outside::carry(&me, &url, &stop));
            }
        } else if !s.want.sleeps && self.master.on() {
            drop(s);
            self.wake(0.0);
        }
    }

    /// The station went on air, or off.
    pub fn air(self: &Arc<Self>, on: bool) {
        if self.want().from.is_some() {
            return;
        }
        if on {
            let s = self.state.lock().unwrap();
            let needed = !s.want.sleeps || self.users.load(Ordering::Relaxed) > 0;
            drop(s);
            if needed {
                self.wake(0.0);
            }
        } else {
            self.state.lock().unwrap().stop();
        }
    }

    /// It is not needed any more.
    pub fn close(&self) {
        let mut s = self.state.lock().unwrap();
        s.stop();
        if let Some(o) = s.outside.take() {
            o.store(true, Ordering::Relaxed);
        }
        s.want.from = None;
        self.news.notify_all();
    }

    /// Makes sure that the encoder is on, and tells where a listener who wants these seconds of the past begins.
    pub fn wake(self: &Arc<Self>, burst: f64) -> Start {
        let after = (self.master.place() - frames(burst + PIECE) as i64).max(1);
        let mut s = self.state.lock().unwrap();
        s.quiet = Instant::now();
        if s.want.from.is_some() {
            // Nobody counts the samples of somebody else's stream: the seconds are those of its pieces.
            let (mut i, mut long) = (s.ring.len(), 0.0);
            while i > 0 && long < burst && !s.ring[i - 1].head {
                i -= 1;
                long += s.ring[i].long;
            }
            return Start { after: 0, next: s.first + i as u64, head: s.head.clone() };
        }
        if s.encoder.is_none() && self.master.on() {
            let stop = Arc::new(AtomicBool::new(false));
            s.encoder = Some(stop.clone());
            s.since = base::Time::now().millis();
            let from = after - frames((s.reserve - burst).max(0.0)) as i64;
            let me = self.clone();
            thread("encoder", 512, move || me.encode(from, &stop));
        }
        let headed = s.ring.iter().rposition(|c| c.head).map_or(0, |i| i + 1); // a new title has headers of its own
        let i = s.ring.partition_point(|c| c.till <= after).max(headed);
        Start { after, next: s.first + i as u64, head: s.head.clone() }
    }

    fn encode(self: Arc<Self>, from: i64, stop: &AtomicBool) {
        crate::limits::background(5);
        let want = self.want();
        let step = frames(PIECE) as i64;
        let mut next = from;
        let mut wait = Duration::from_millis(100);
        loop {
            let began = Instant::now();
            let result = if want.codec.is_ogg() {
                let from = self.master.place();
                encoder(want.codec, want.kbps).and_then(|e| {
                    pour_ogg(&self.master, e, from, frames(0.05) as i64, true, stop, &mut |p, at| {
                        self.push(
                            Chunk { data: p.data, shown: at.shown, at: at.at, till: at.from + at.samples, long: seconds(at.samples as usize), head: p.head, other: None },
                            stop,
                        )
                    })
                })
            } else {
                let mut piece: Option<Chunk> = None;
                pour(&self.master, want.codec, want.kbps, next, step, stop, &mut |b, at| {
                    next = at.from + at.samples;
                    // A piece is either the same for everybody, or all of an ad that is not.
                    let same = |p: &Chunk| p.other.as_ref().map(|o| Arc::as_ptr(&o.ad)) == at.ad.as_ref().map(Arc::as_ptr);
                    if piece.as_ref().is_some_and(|p| !same(p)) && !self.push(piece.take().unwrap(), stop) {
                        return false;
                    }
                    let p = piece.get_or_insert_with(|| Chunk {
                        data: Vec::with_capacity((want.kbps as f64 * 125.0 * PIECE) as usize + 1024),
                        shown: at.shown.clone(),
                        at: 0,
                        till: 0,
                        long: 0.0,
                        head: false,
                        other: None,
                    });
                    match (&mut p.other, at.ad) {
                        (Some(o), _) => o.grow(),
                        (None, Some(ad)) => p.other = Some(Stretch::new(ad, want.codec, want.kbps, at.from, at.samples)),
                        _ => {}
                    }
                    p.data.extend_from_slice(b);
                    (p.at, p.till) = (at.at, next);
                    p.long += seconds(at.samples as usize);
                    p.long < PIECE - 0.03 || self.push(piece.take().unwrap(), stop)
                })
            };
            if stop.load(Ordering::Relaxed) {
                return;
            }
            if let Err(why) = result {
                tracing::warn!(mount = self.name, why, "an encoder stopped: starting it again");
            }
            wait = if began.elapsed() > Duration::from_secs(60) { Duration::from_millis(100) } else { (wait * 2).min(Duration::from_secs(5)) };
            std::thread::sleep(wait); // from where it was: who listens hears nothing of this
        }
    }

    /// Adds a piece. It answers no when nobody wants it: another encoder took the place of this one, or everybody left long ago.
    fn push(&self, c: Chunk, stop: &AtomicBool) -> bool {
        let mut s = self.state.lock().unwrap();
        if stop.load(Ordering::Relaxed) {
            return false;
        }
        if s.want.sleeps {
            if self.users.load(Ordering::Relaxed) > 0 {
                s.quiet = Instant::now();
            } else if s.quiet.elapsed() > REST {
                s.stop();
                return false;
            }
        }
        self.add(s, c);
        true
    }

    fn add(&self, mut s: std::sync::MutexGuard<State>, c: Chunk) {
        self.made.add(c.data.len());
        s.last = Some(Instant::now());
        let c = Arc::new(c);
        if c.head {
            s.head = Some(c.clone());
        }
        s.ring.push_back(c);
        let mut long: f64 = s.ring.iter().map(|c| c.long).sum();
        while long - s.ring[0].long > KEPT {
            long -= s.ring[0].long;
            s.ring.pop_front();
            s.first += 1;
        }
        drop(s);
        self.news.notify_all();
        (self.bell)();
    }

    /// A piece of somebody else's stream. No: the address does not carry it any more.
    pub fn push_outside(&self, data: Vec<u8>, head: bool, shown: &Arc<Shown>, stop: &AtomicBool) -> bool {
        let s = self.state.lock().unwrap();
        if stop.load(Ordering::Relaxed) {
            return false;
        }
        let long = data.len() as f64 / (s.want.kbps.max(32) as f64 * 125.0);
        self.add(s, Chunk { data, shown: shown.clone(), at: base::Time::now().millis(), till: 0, long: if head { 0.0 } else { long }, head, other: None });
        true
    }

    /// Somebody else's stream begins, and says what it is.
    pub fn begin_outside(&self, kind: &str) {
        let mut s = self.state.lock().unwrap();
        s.kind = kind.to_string();
        s.since = base::Time::now().millis();
        s.last = Some(Instant::now());
        s.head = None;
    }

    /// The pieces from a number on. If the first is not the one asked for, the others are lost.
    pub fn since(&self, number: u64) -> (u64, Vec<Arc<Chunk>>) {
        let s = self.state.lock().unwrap();
        let from = number.max(s.first);
        (from, s.ring.range(((from - s.first) as usize).min(s.ring.len())..).cloned().collect())
    }

    /// The number of the oldest piece set aside.
    pub fn oldest(&self) -> u64 {
        self.state.lock().unwrap().first
    }

    /// The same as `since`, waiting until there is something.
    pub fn wait(&self, number: u64, patience: Duration) -> (u64, Vec<Arc<Chunk>>) {
        let s = self.state.lock().unwrap();
        let (s, _) = self.news.wait_timeout_while(s, patience, |s| s.first + s.ring.len() as u64 <= number).unwrap();
        drop(s);
        self.since(number)
    }

    pub fn kind(&self) -> String {
        let s = self.state.lock().unwrap();
        if s.want.from.is_some() { s.kind.clone() } else { s.want.codec.content_type().to_string() }
    }

    pub fn is_ogg(&self) -> bool {
        let s = self.state.lock().unwrap();
        if s.want.from.is_some() { s.kind.contains("ogg") || s.kind.contains("opus") } else { s.want.codec.is_ogg() }
    }

    /// There is sound, or there would be as soon as somebody listens.
    pub fn online(&self) -> bool {
        let s = self.state.lock().unwrap();
        if s.want.from.is_some() { s.last.is_some_and(|l| l.elapsed() < Duration::from_secs(15)) } else { self.master.on() }
    }

    pub fn state(&self, title: &str) -> MountState {
        let (online, kind) = (self.online(), self.kind());
        let s = self.state.lock().unwrap();
        let outside = s.want.from.is_some();
        let title = if outside { s.ring.back().map_or(String::new(), |c| c.shown.text.clone()) } else { title.to_string() };
        MountState {
            name: self.name.clone(),
            online,
            asleep: s.want.sleeps && s.encoder.is_none() && !outside,
            kind,
            title,
            since: s.since,
            made: self.made.read(),
            sent: self.sent.read(),
        }
    }
}

impl State {
    fn stop(&mut self) {
        if let Some(e) = self.encoder.take() {
            e.store(true, Ordering::Relaxed);
        }
        if let Some(o) = self.outside.take() {
            o.store(true, Ordering::Relaxed);
        }
        self.first += self.ring.len() as u64; // the numbers go on: whoever listens waits for the next
        self.ring.clear();
        self.head = None;
    }
}

/// Starts a thread with a small stack (in KB): a station has many, and they do little each.
pub fn thread(name: &str, stack: usize, work: impl FnOnce() + Send + 'static) {
    if let Err(e) = std::thread::Builder::new().name(name.into()).stack_size(stack << 10).spawn(work) {
        tracing::error!(name, err = %e, "a thread does not start");
    }
}

/// The mount that has the same sound, or a new one that nobody sees: for the servers that receive the station.
pub fn codec_of(name: &str) -> Codec {
    match name {
        "aac" => Codec::Aac,
        "aacplus" => Codec::AacPlus,
        "ogg" => Codec::Ogg,
        "opus" => Codec::Opus,
        "flac" => Codec::Flac,
        _ => Codec::Mp3,
    }
}
