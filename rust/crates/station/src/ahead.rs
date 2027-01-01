//! OpenRegia is replaced, and who listens does not notice.
//!
//! Before it leaves, the station makes the sound of the next minutes as fast as it can, while the present one goes on air at its pace, from
//! the same engine and the same encoders. Then, between two pieces, it leaves its listeners to the carrier with all that it has made: see
//! `porter`. The one that comes after plays the same sound to whoever it has, makes its own engine ready where a track is alone on air, and
//! from there goes on by itself, at the very next sample.

use crate::ads::Turn as AdTurn;
use crate::crowd::Parting;
use crate::master::{BLOCK, Shown};
use crate::mount::{Chunk, Mount, thread};
use crate::tape::{self, Tape, Turn};
use crate::{Station, Work};
use base::Time;
use porter::{Doors, Moment, Piece, RESERVE, Reel, Stock};
use sound::encode::{Codec, Names};
use sound::{Engine, Event, RATE, SILENCE, to_16};
use std::collections::VecDeque;
use std::path::PathBuf;
use std::sync::Arc;
use std::sync::atomic::Ordering;
use std::sync::mpsc::{Receiver, RecvTimeoutError, Sender, TryRecvError, channel};
use std::time::{Duration, Instant};
use wire::{Cut, News, Ready, Return};

/// The file with the sound, in the folder of the station. The name is the one that 1.11 looks for.
pub const FILE: &str = "meanwhile.pcm";
/// What has been heard already, in the same file: who takes over needs some of it to warm up.
const HEARD: i64 = 10 * RATE as i64;
/// How often a track that is long enough lets the sound change hands in the middle of it.
const MIDDLE: i64 = 180 * RATE as i64;
/// What is made after the last moment in which the sound can change hands.
const AFTER: i64 = 15 * RATE as i64;
const LONGEST: i64 = 15 * 60 * RATE as i64;
/// How long the engine waits for a track that OpenRegia is still looking for.
const PATIENCE: Duration = Duration::from_secs(15);
/// How early the sound leaves who keeps the listeners, and so how soon somebody in a hurry can be satisfied.
const SOON: i64 = RATE as i64 * 3 / 10;

/// What is asked of the thread that makes the sound.
pub enum Wish {
    /// To make this many seconds of sound before their time.
    Ahead(f64, Sender<Result<Arc<Tape>, String>>),
    /// To stop. It says the place.
    Cut(Sender<i64>),
}

/// How the sound keeps to the clock.
pub struct Clock {
    due: Instant,
}

impl Clock {
    pub fn new() -> Clock {
        Clock { due: Instant::now() }
    }

    /// Some samples were given: the next ones are due when these are over.
    pub fn gave(&mut self, samples: usize) {
        self.due += Duration::from_secs_f64(samples as f64 / RATE as f64);
        let now = Instant::now();
        if now > self.due + Duration::from_secs(5) {
            self.due = now; // the computer was asleep: what was lost is lost
        }
    }

    pub fn left(&self) -> Duration {
        self.due.saturating_duration_since(Instant::now())
    }

    pub fn wait(&self) {
        std::thread::sleep(self.left());
    }
}

/// A station that is being prepared for what comes after it.
struct Leaving<'a> {
    st: &'a Arc<Station>,
    engine: Engine,
    tape: Arc<Tape>,
    clock: Clock,
    mounts: Vec<Arc<Mount>>,
    /// What plays, with the place where it begins.
    songs: Vec<(i64, i64)>,
    /// To be told when it is on air.
    later: VecDeque<(i64, Event)>,
    shown: Arc<Shown>,
    ads: AdTurn,
    asked: Option<Instant>,
}

impl Station {
    /// Makes the sound of the next minutes, while the present one goes on. From here the station does not come back: OpenRegia is leaving.
    pub(crate) fn leave(self: &Arc<Self>, mut engine: Engine, work: &Receiver<Work>, clock: Clock, seconds: f64, done: &Sender<Result<Arc<Tape>, String>>) {
        let start = self.master.place();
        let heard = self.master.read(start - HEARD, start, Duration::ZERO);
        let at = Time::now().millis() + clock.left().as_millis() as i64;
        let path = self.folder().join(FILE);
        let tape = match Tape::create(&path, &heard, start, at) {
            Ok(t) => Arc::new(t),
            Err(e) => {
                let _ = done.send(Err(e.to_string()));
                return;
            }
        };
        self.master.go_on_with(tape.clone());
        self.end_live(); // a DJ cannot be made before the time
        self.outside.lock().unwrap().clear();
        engine.only_tracks();
        engine.set_patient(true);
        let mounts: Vec<Arc<Mount>> = self.mounts.read().unwrap().iter().filter(|m| m.want().from.is_none()).cloned().collect();
        mounts.iter().for_each(|m| m.go_ahead());
        if let Some(h) = &*self.hls.read().unwrap() {
            h.go_ahead();
        }
        let on = match &*self.now.lock().unwrap() {
            Some(News::OnAir { at, id: Some(id), .. }) => Some((*id, start - (Time::now().millis() - at).max(0) * RATE as i64 / 1000)),
            _ => None,
        };
        *self.songs.lock().unwrap() = on.into_iter().collect();
        let mut l = Leaving {
            st: self,
            engine,
            tape,
            clock,
            mounts,
            songs: on.into_iter().collect(),
            later: VecDeque::new(),
            shown: self.shown.lock().unwrap().clone(),
            ads: AdTurn::default(),
            asked: None,
        };
        l.run(work, start + (seconds * RATE as f64) as i64, done);
    }

    fn folder(&self) -> PathBuf {
        self.folder.get().cloned().unwrap_or_else(std::env::temp_dir)
    }
}

impl Leaving<'_> {
    fn run(&mut self, work: &Receiver<Work>, least: i64, done: &Sender<Result<Arc<Tape>, String>>) {
        let mut told = false;
        loop {
            self.pace();
            let wish = self.st.wish.lock().unwrap().take();
            match wish {
                Some(Wish::Cut(tx)) => {
                    let _ = tx.send(self.st.master.place());
                    return;
                }
                Some(Wish::Ahead(_, tx)) => drop(tx.send(Ok(self.tape.clone()))),
                None => {}
            }
            if self.tape.full() {
                if !std::mem::replace(&mut told, true) {
                    let _ = done.send(Ok(self.tape.clone()));
                }
                if self.st.master.place() >= self.tape.end() {
                    tracing::error!("nobody took the sound that was made for them");
                    std::process::exit(1); // the station starts again
                }
                std::thread::sleep(self.clock.left().min(Duration::from_millis(20)));
                continue;
            }
            // Without its answer there would be a hole between two tracks.
            let waits = self.st.want.lock().unwrap().is_some() && self.asked.get_or_insert_with(Instant::now).elapsed() < PATIENCE;
            match if waits { work.recv_timeout(self.clock.left().min(Duration::from_millis(20))) } else { work.try_recv().map_err(|_| RecvTimeoutError::Timeout) } {
                Ok(w) => {
                    w(&mut self.engine);
                    continue;
                }
                Err(RecvTimeoutError::Timeout) if waits => continue,
                Err(_) => {}
            }
            if self.st.want.lock().unwrap().is_none() {
                self.asked = None;
            }
            if let Err(e) = self.block() {
                let _ = done.send(Err(e.to_string()));
                self.tape.close();
            }
            let (end, last) = (self.tape.end(), self.tape.turns().last().map_or(0, |t| t.place));
            if last >= least && end >= last + AFTER || end >= least + LONGEST {
                self.tape.close();
            }
        }
    }

    /// What is due goes on air.
    fn pace(&mut self) {
        while self.clock.left().is_zero()
            && let Some(b) = self.tape.block(self.st.master.place())
            && b.from == self.st.master.place()
        {
            while let Some((_, e)) = self.later.pop_front_if(|e| e.0 <= b.from) {
                self.st.event(e, 0);
            }
            self.st.master.push(b.pcm, b.raw, &b.shown, b.ad);
            self.clock.gave(BLOCK);
            let place = self.st.master.place();
            self.mounts.iter().for_each(|m| m.release(place));
            if let Some(h) = &*self.st.hls.read().unwrap() {
                h.release(place);
            }
        }
    }

    /// Makes one more block.
    fn block(&mut self) -> std::io::Result<()> {
        let (mut sound, mut events, mut pcm) = ([SILENCE; BLOCK], vec![], Vec::with_capacity(BLOCK));
        let (at, here) = (self.engine.at(), self.tape.end());
        self.engine.render(&mut sound, &mut events);
        to_16(&sound, &mut pcm);
        for e in events {
            match e {
                Event::OnAir { at: sample, id, ref tags } => {
                    let place = here + sample.saturating_sub(at) as i64;
                    self.ads.next(id.and_then(|id| self.st.ad(id)), place);
                    if let Some(n) = names(tags) {
                        self.shown = Arc::new(Shown::new(n));
                    }
                    if let Some(id) = id.filter(|id| self.songs.last().is_none_or(|s| s.0 != *id)) {
                        self.songs.push((id, place));
                        self.st.songs.lock().unwrap().clone_from(&self.songs);
                        self.later.push_back((place, e));
                    }
                }
                Event::Silence(_) => {}
                e => self.st.event(e, at),
            }
        }
        if self.ads.on() {
            if !self.engine.on_tracks() {
                self.ads.next(None, here);
            } else {
                let _ = self.ads.hear(&pcm, here);
            }
        }
        self.tape.push(&pcm, self.engine.untouched(), self.shown.clone(), self.ads.ad())?;
        let (place, last) = (here + BLOCK as i64, self.tape.turns().last().copied());
        let Some((id, offset)) = self.engine.alone() else { return Ok(()) };
        if self.songs.last().is_some_and(|s| s.0 == id) {
            let song = self.songs.len() - 1;
            let since = last.map_or(self.tape.start, |t| t.place);
            if song > last.map_or(0, |t| t.song) || place - since >= MIDDLE {
                self.tape.add_turn(Turn { place, song, offset });
            }
        }
        Ok(())
    }
}

/// What people see of something that goes on air. Jingles do not change it.
pub fn names(tags: &[(String, String)]) -> Option<Names> {
    let of = |k: &str| tags.iter().find(|t| t.0 == k).map_or(String::new(), |t| t.1.clone());
    (of("openregia_jingle") != "1").then(|| Names { title: of("title"), artist: of("artist"), album: of("album") })
}

// ------------------------------------------------------------ the sound changes hands

impl Station {
    fn wish<T>(&self, w: impl FnOnce(Sender<T>) -> Wish, patience: Duration) -> Result<T, String> {
        let (tx, rx) = channel();
        *self.wish.lock().unwrap() = Some(w(tx));
        rx.recv_timeout(patience).map_err(|_| "the station is not on air".to_string())
    }

    /// Makes the next minutes ready, and says what is in them.
    pub(crate) fn get_ready(&self, seconds: f64) -> Result<Ready, String> {
        let tape = self.wish(|tx| Wish::Ahead(seconds, tx), Duration::from_secs(90))??;
        let turns = tape.turns();
        let needed = turns.last().map_or(tape.end() - AFTER, |t| t.place) + RATE as i64;
        let late = Instant::now() + Duration::from_secs(60);
        loop {
            let least = {
                let mounts = self.mounts.read().unwrap();
                let hls = self.hls.read().unwrap().as_ref().map_or(i64::MAX, |h| h.ahead());
                mounts.iter().filter(|m| m.want().from.is_none()).map(|m| m.ahead()).min().unwrap_or(i64::MAX).min(hls)
            };
            if least >= needed {
                break;
            }
            if Instant::now() > late {
                return Err("the encoders are too slow".into());
            }
            std::thread::sleep(Duration::from_millis(20));
        }
        Ok(Ready {
            opens: tape.opens,
            start: tape.start,
            end: tape.end(),
            at: tape.when(tape.opens),
            songs: self.songs.lock().unwrap().clone(),
            turns: turns.iter().map(|t| (t.place, t.song, t.offset)).collect(),
        })
    }

    /// Leaves everybody to the carrier. Nobody is listening here when it comes back.
    pub(crate) fn cut(self: &Arc<Self>, c: Cut) -> Result<(), String> {
        let tape = self.wish(|tx| Wish::Ahead(0.0, tx), Duration::from_secs(2))??;
        let doors = Arc::new(Doors::knock().map_err(|e| format!("the carrier: {e}"))?);
        let place = self.wish(Wish::Cut, Duration::from_secs(2))?;
        let now = Time::now().millis();
        let mut s = Stock { station: c.station.clone(), began: Time::from_millis(now), ..Default::default() };
        let due = |till: i64| (tape.when(till) - now) * 1_000_000;
        let turns = tape.turns();
        s.marks = turns.iter().map(|t| due(t.place)).collect();
        let mut edges = serde_json::Map::new();
        let mounts = self.mounts.read().unwrap().clone();
        for m in mounts.iter().filter(|m| m.want().from.is_none()) {
            let Some((reel, at)) = reel(m, &turns, &due, now) else { continue };
            let name = format!("{}/{}", c.station, m.name);
            let head = c.heads.iter().find(|h| h.0 == m.name).cloned().unwrap_or_default();
            edges.insert(name.clone(), at.into());
            if s.main.is_empty() {
                s.main = name.clone();
            }
            s.reels.insert(name, Reel { head: head.1, titled: if m.is_ogg() { String::new() } else { head.2 }, ..reel });
        }
        if let Some(h) = &*self.hls.read().unwrap() {
            s.files = h.files(&format!("/hls/{}/", c.station), now);
        }
        if !c.lives.is_empty() {
            let read = || porter::gob::read_one(&mut std::io::BufReader::new(std::fs::File::open(&c.lives)?));
            match read() {
                Ok(l) => s.lives = l.lives,
                Err(e) => tracing::warn!(err = %e, "the live videos will be silent for a moment"),
            }
            for (id, rate) in &c.rates {
                if let Some(v) = s.lives.get_mut(id) {
                    let gone = (place - tape.start).max(0) * rate / RATE as i64 / 1024;
                    v.drain(..(gone as usize).min(v.len()));
                }
            }
        }
        let songs = self.songs.lock().unwrap().clone();
        let mut note = c.note;
        note["cut"] = place.into();
        note["begun"] = songs.iter().rposition(|s| s.1 <= place).unwrap_or(0).into();
        note["edges"] = edges.into();
        let mut here: Vec<serde_json::Value> = note["listeners"].as_array().cloned().unwrap_or_default();
        for p in self.people.present() {
            here.extend(
                self.people
                    .find(p.visitor.id)
                    .filter(|p| !p.visitor.pretend)
                    .and_then(|p| Some(p.listener(&c.station, &*self.mount(&p.visitor.mount)?, None, None).note)),
            );
        }
        note["listeners"] = here.into();
        s.note = note.to_string().into_bytes();
        porter::store(&c_socket(), &s).map_err(|e| format!("the carrier: {e}"))?;
        drop(s);
        if let Some(p) = self.past() {
            p.save();
        }
        *self.parted.lock().unwrap() = Some((doors.clone(), c.station.clone()));
        let (tx, rx) = channel();
        self.crowd.part(Parting { doors, station: c.station, done: tx });
        let _ = rx.recv_timeout(Duration::from_secs(5));
        let late = Instant::now() + Duration::from_secs(2);
        while !self.people.present().is_empty() && Instant::now() < late {
            std::thread::sleep(Duration::from_millis(20)); // those in the past
        }
        Ok(())
    }
}

fn c_socket() -> PathBuf {
    std::env::var("CARRIER").ok().filter(|s| !s.is_empty()).unwrap_or("/carrier/lives.sock".into()).into()
}

/// The pages of an Ogg stream that is on air: the place of its first sample, and how to read the numbers in its pages.
struct Pages {
    base: i64,
    skip: i64,
    rate: i64,
}

impl Pages {
    fn new(head: &Chunk, codec: Codec) -> Pages {
        let find = |what: &[u8]| head.data.windows(what.len()).position(|w| w == what);
        let skip = find(b"OpusHead").and_then(|i| head.data.get(i + 10..i + 12)).map_or(0, |b| u16::from_le_bytes([b[0], b[1]]) as i64);
        Pages { base: head.till, skip, rate: if codec == Codec::Opus { 48000 } else { RATE as i64 } }
    }

    /// Where the sound of some pages ends. None: no sound ends in them.
    fn till(&self, data: &[u8]) -> Option<i64> {
        let (mut at, mut last) = (0, None);
        while let Some(h) = data.get(at..at + 27).filter(|h| h.starts_with(b"OggS")) {
            let segments = h[26] as usize;
            let body: usize = data.get(at + 27..at + 27 + segments)?.iter().map(|s| *s as usize).sum();
            let n = i64::from_le_bytes(h[6..14].try_into().unwrap());
            if n > 0 {
                last = Some(self.base + (n - self.skip).max(0) * RATE as i64 / self.rate);
            }
            at += 27 + segments + body;
        }
        last
    }
}

/// What an address sends from now on, and the place where the sound begins at each of the turns.
fn reel(m: &Mount, turns: &[Turn], due: &dyn Fn(i64) -> Moment, now: i64) -> Option<(Reel, Vec<i64>)> {
    let (ahead, heard, head) = m.leave();
    if ahead.is_empty() {
        return None;
    }
    let (mut r, mut edges) = (Reel::default(), vec![]);
    let codec = m.want().codec;
    let recent = heard.iter().filter(|c| (c.at - now) * 1_000_000 > -RESERVE);
    let mut pages = head.as_ref().filter(|_| codec.is_ogg()).map(|h| Pages::new(h, codec));
    // Where the sound that everybody has ends.
    let mut from = match (&pages, heard.last()) {
        (Some(p), _) => heard.iter().rev().find_map(|c| p.till(&c.data)).unwrap_or(p.base),
        (None, Some(c)) => c.till,
        _ => ahead[0].till - (ahead[0].long * RATE as f64) as i64,
    };
    if let Some(h) = &head {
        // Who arrives now needs the headers, and everything after them goes out at once.
        let after = heard.iter().rposition(|c| c.head).map_or(0, |i| i + 1);
        let last: Vec<u8> = heard[after..].iter().filter(|c| (c.at - now) * 1_000_000 > -RESERVE).flat_map(|c| c.data.iter().copied()).collect();
        r.before = vec![Piece { at: -1, data: [&h.data[..], &last].concat(), title: String::new() }];
    } else {
        r.before = recent.map(|c| Piece { at: (c.at - now) * 1_000_000, data: c.data.clone(), title: c.shown.text.clone() }).collect();
    }
    let mut opens: Option<Vec<u8>> = None;
    for c in ahead {
        if c.head {
            pages = Some(Pages::new(&c, codec));
            opens.get_or_insert_default().extend_from_slice(&c.data);
            continue;
        }
        while let Some(t) = turns.get(edges.len()).filter(|t| t.place <= from) {
            debug_assert!(codec.is_ogg() || t.place <= from);
            edges.push(from);
            r.marks.push(r.pieces.len() as i64);
        }
        let mut data = c.data;
        if let Some(h) = opens.take() {
            r.opens.insert(r.pieces.len() as i64, h.clone());
            data = [h, data].concat();
        }
        from = match &pages {
            Some(p) => p.till(&data).unwrap_or(from),
            None => c.till,
        };
        r.pieces.push(Piece { at: due(c.till), data, title: c.shown.text.clone() });
    }
    while edges.len() < turns.len() {
        edges.push(from);
        r.marks.push(r.pieces.len() as i64);
    }
    Some((r, edges))
}

// ------------------------------------------------------------ and back

impl Station {
    /// Plays what the OpenRegia before this one left, and makes an engine ready to go on from there. None: nobody needs the sound any more.
    pub(crate) fn stand_in(self: &Arc<Self>, r: Return, engine: Engine, work: &Receiver<Work>, clock: &mut Clock) -> Option<Engine> {
        let fresh = engine;
        let (tx, ready) = channel();
        if let (Some(t), true) = (r.track.clone(), r.turn > 0) {
            let (me, sound) = (self.clone(), self.config().sound);
            thread("ready", 1024, move || drop(tx.send(me.warm(Engine::new(sound, true), t, r.lead))));
        }
        let when = |place: i64| r.at + (place - r.opens) * 1000 / RATE as i64;
        let place_now = || r.opens + (Time::now().millis() - r.at) * RATE as i64 / 1000;
        let file = std::fs::File::open(&r.file).inspect_err(|e| tracing::warn!(err = %e, "the sound left before the update is not there")).ok();
        // The sound before the station changed it goes with it, when it is of the same moment.
        let size = |f: &std::fs::File| f.metadata().map_or(0, |m| m.len());
        let raw = std::fs::File::open(tape::untouched(std::path::Path::new(&r.file))).ok();
        let raw = raw.filter(|f| file.as_ref().is_some_and(|p| size(f) == size(p) * 2));
        if r.turn == 0 {
            self.hurry();
        }
        let mut songs: VecDeque<wire::Song> = r.songs.into();
        let mut place = self.master.place();
        let mut shown = Arc::new(Shown::default());
        let late = (Time::now().millis() - when(place)).max(0) as u64;
        clock.due = Instant::now().checked_sub(Duration::from_millis(late)).unwrap_or_else(Instant::now);
        let (mut stop, mut soon) = (r.turn, None);
        let hurried = loop {
            if soon.is_none() && self.hurries.load(Ordering::Relaxed) > 0 {
                soon = Some((place_now() + SOON).max(place));
                stop = soon.unwrap();
            }
            while let Some(s) = songs.pop_front_if(|s| s.begin <= place) {
                let id = Some(s.id).filter(|i| *i > 0);
                if let Some(n) = names(&s.tags) {
                    shown = Arc::new(Shown::new(n.clone()));
                    self.show(n);
                }
                let n = News::OnAir { at: when(s.begin), id, tags: s.tags };
                *self.now.lock().unwrap() = Some(n.clone());
                if !s.told {
                    self.tell.note(n);
                }
            }
            if place >= stop {
                break soon.is_some();
            }
            let n = BLOCK.min((stop - place) as usize);
            let pcm = file.as_ref().and_then(|f| tape::read(f, place - r.opens, n).ok()).unwrap_or_else(|| {
                self.hurry(); // it is over, and the station is not ready yet
                vec![[0; 2]; n]
            });
            let raw = raw.as_ref().and_then(|f| tape::read_raw(f, place - r.opens, n).ok());
            if clock.left() > Duration::ZERO {
                clock.wait();
            }
            place += n as i64;
            self.master.push_late(pcm, raw, &shown, None, when(place));
            clock.due += Duration::from_secs_f64(n as f64 / RATE as f64);
            if self.engine.lock().unwrap().is_none() {
                return None; // the station was turned off
            }
        };
        let mut engine = fresh;
        if !hurried {
            engine = ready.recv_timeout(Duration::from_secs(5)).ok().flatten().unwrap_or(engine);
        } else {
            // The other one was about to play something else.
            self.want.lock().unwrap().take();
            for m in self.mounts.read().unwrap().iter() {
                m.begin_again(stop);
            }
        }
        self.hurries.store(-1, Ordering::Relaxed);
        self.tell.note(News::Resumes { at: stop, hurried });
        engine.set_patient(false);
        loop {
            match work.try_recv() {
                Ok(w) => w(&mut engine),
                Err(TryRecvError::Empty) => return Some(engine),
                Err(TryRecvError::Disconnected) => return None,
            }
        }
    }

    /// An engine that is playing a track, with the same state as if it had been playing it for a while.
    fn warm(&self, mut engine: Engine, t: sound::Track, lead: f64) -> Option<Engine> {
        engine.count_from(1 << 32);
        engine.start_with(t);
        let mut left = (lead * RATE as f64).round() as usize;
        let mut sound = [SILENCE; BLOCK];
        while left > 0 {
            let n = left.min(BLOCK);
            let (mut events, at) = (vec![], engine.at());
            engine.render(&mut sound[..n], &mut events);
            for e in events {
                match e {
                    Event::Failed { .. } => {
                        self.event(e, at);
                        return None; // something else plays
                    }
                    Event::Want(_) => self.event(e, at),
                    _ => {}
                }
            }
            left -= n;
        }
        engine.on_tracks().then_some(engine)
    }

    /// Somebody does not want to wait for the end of what the OpenRegia before this one left.
    pub(crate) fn hurry(&self) {
        let _ = self.hurries.compare_exchange(0, 1, Ordering::Relaxed, Ordering::Relaxed);
    }

    /// On air, from where the OpenRegia before this one left the station.
    pub(crate) fn come_back(self: &Arc<Self>, r: Return) {
        let now = r.opens + (Time::now().millis() - r.at) * RATE as i64 / 1000;
        let keep = self.master.kept() as i64;
        let from = (now - keep).max(r.opens);
        let when = |place: i64| r.at + (place - r.opens) * 1000 / RATE as i64;
        for (name, at) in &r.edges {
            if let Some(m) = self.mount(name) {
                m.resume(*at);
            }
        }
        let rest = (!r.rest.is_empty()).then(|| porter::gob::read_one(&mut std::io::BufReader::new(std::fs::File::open(&r.rest)?)));
        match rest {
            Some(Ok(s)) => {
                if let Some(h) = &*self.hls.read().unwrap() {
                    h.resume(&s.files, &format!("/hls/{}/", r.station), r.began, &when);
                }
                if let Some(p) = self.past()
                    && let Some(reel) = s.reels.get(&format!("{}/{}", r.station, p.want.mount))
                {
                    p.fill(reel, r.began);
                }
            }
            Some(Err(e)) => tracing::warn!(err = %e, "the pieces that people have already had are not there"),
            None => {}
        }
        self.hurries.store(0, Ordering::Relaxed);
        self.air_from(true, Some((from, r)));
    }
}
