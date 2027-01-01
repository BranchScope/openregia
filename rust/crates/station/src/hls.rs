//! The automatic quality: a player moves by itself between pieces of the same sound.
//!
//! The number of a piece comes from its place in the broadcast. So it is the one it would have had if the encoders had never stopped, and
//! all the qualities agree on it.

use crate::Tell;
use crate::ads::{Ad, Stretch};
use crate::fmp4;
use crate::master::Master;
use crate::mount::{REST, thread};
use crate::pour::{LONGEST, PREROLL, pour};
use crate::tone::Ears;
use base::Time;
use base::area::Spot;
use sound::RATE;
use sound::ear::Tone;
use sound::encode::Codec;
use std::collections::{HashMap, VecDeque};
use std::fmt::Write;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Condvar, Mutex, MutexGuard};
use std::time::{Duration, Instant};
use wire::AUTO as OWN;

const BIT: i64 = 32; // frames of AAC in a bit of a piece: about three quarters of a second
const HOLD: f64 = 3.0; // how many bits a player stays behind: what the standard asks for
const READY: Duration = Duration::from_secs(8);

pub struct Hls {
    /// Without its tone, which can change while it runs.
    pub want: wire::Hls,
    tone: Mutex<Tone>,
    master: Arc<Master>,
    tell: Tell,
    state: Mutex<State>,
    news: Condvar,
}

#[derive(Default)]
struct State {
    asked: Option<Instant>,
    on: Option<Arc<AtomicBool>>,         // true: the encoders must stop
    ahead: bool,                         // they work before the time
    before: HashMap<String, Vec<Piece>>, // what the OpenRegia before this one made
    qualities: HashMap<String, Quality>,
}

#[derive(Clone, Default)]
struct Quality {
    pieces: VecDeque<Piece>,
    open: Option<Piece>,    // the one being made, when bits are given out
    ahead: VecDeque<Piece>, // the ones that are ready before their time
    reach: i64,             // the sample of the broadcast it has got to
    head: Arc<Vec<u8>>,
}

#[derive(Clone)]
struct Piece {
    number: i64,
    data: Arc<Vec<u8>>,
    began: i64, // when its first sample was on air, in milliseconds
    bits: Vec<Bit>,
    /// What of `data` is not the same for everybody: where it begins, and how many bytes it is.
    others: Vec<(usize, usize, Stretch)>,
}

#[derive(Clone)]
struct Bit {
    data: Arc<Vec<u8>>,
    /// What it was made of, if it is not the same for everybody.
    made: Option<Arc<Made>>,
}

struct Made {
    number: i64,
    title: String,
    frames: Vec<(Vec<u8>, Option<Stretch>)>,
}

/// The area that somebody is in, for each ad: nearly always there is only one.
struct Areas<'a>(&'a Spot, Vec<(i64, Option<usize>)>);

impl Areas<'_> {
    fn of(&mut self, ad: &Ad) -> Option<usize> {
        if let Some(x) = self.1.iter().find(|x| x.0 == ad.id) {
            return x.1;
        }
        let a = ad.area(self.0);
        self.1.push((ad.id, a));
        a
    }
}

impl Made {
    /// As somebody hears it.
    fn of(&self, who: &mut Areas) -> Vec<u8> {
        let frames: Vec<&[u8]> = self.frames.iter().map(|(b, s)| s.as_ref().and_then(|s| s.of(who.of(&s.ad))).unwrap_or(b)).collect();
        fmp4::piece(self.number as u32, self.number * BIT * 1024, &frames, &self.title)
    }
}

impl Bit {
    fn of(&self, who: &mut Areas) -> Arc<Vec<u8>> {
        self.made.as_ref().map_or_else(|| self.data.clone(), |m| Arc::new(m.of(who)))
    }
}

impl Piece {
    fn new(number: i64, began: i64) -> Piece {
        Piece { number, data: Arc::default(), began, bits: vec![], others: vec![] }
    }

    /// As somebody hears it, and whether it is not the same for everybody.
    fn of(&self, spot: &Spot) -> Served {
        let mut who = Areas(spot, vec![]);
        if self.bits.iter().any(|b| b.made.is_some()) {
            return (Arc::new(self.bits.iter().flat_map(|b| b.of(&mut who).to_vec()).collect()), true);
        }
        if self.others.is_empty() {
            return (self.data.clone(), false);
        }
        let (mut all, mut at) = (Vec::with_capacity(self.data.len()), 0);
        for (from, size, s) in &self.others {
            all.extend_from_slice(&self.data[at..*from]);
            at = from + size;
            all.extend_from_slice(s.of(who.of(&s.ad)).unwrap_or(&self.data[*from..at]));
        }
        all.extend_from_slice(&self.data[at..]);
        (Arc::new(all), true)
    }
}

/// A file, and whether it is not the same for everybody.
type Served = (Arc<Vec<u8>>, bool);

type Guard<'a> = MutexGuard<'a, State>;

impl Hls {
    pub fn new(want: wire::Hls, master: Arc<Master>, tell: Tell) -> Arc<Hls> {
        let tone = Mutex::new(want.tone);
        Arc::new(Hls { want: wire::Hls { tone: Tone::Station, ..want }, tone, master, tell, state: Mutex::default(), news: Condvar::new() })
    }

    /// Takes the new settings, if it can without beginning again.
    pub fn takes(&self, want: &wire::Hls) -> bool {
        *self.tone.lock().unwrap() = want.tone;
        self.want == wire::Hls { tone: Tone::Station, ..want.clone() }
    }

    /// How many frames fit in a piece.
    fn frames(&self) -> i64 {
        let n = self.want.seconds.max(2.0) * RATE as f64 / 1024.0;
        if self.want.low { ((n / BIT as f64).round() as i64).max(2) * BIT } else { (n.round() as i64).max(1) }
    }

    fn list(&self) -> usize {
        self.want.list.max(3)
    }

    /// Seconds of the master that it needs set aside: a player starts three pieces before the live moment.
    pub fn reserve(&self) -> f64 {
        (self.frames() * 1024) as f64 / RATE as f64 * 4.0 + 1.0
    }

    pub fn stop(&self) {
        let mut s = self.state.lock().unwrap();
        if let Some(on) = s.on.take() {
            on.store(true, Ordering::Relaxed);
        }
        s.qualities.clear();
        self.news.notify_all();
    }

    /// Starts the encoders, if they sleep.
    pub fn wake(self: &Arc<Self>) {
        let mut s = self.state.lock().unwrap();
        self.waken(&mut s);
    }

    fn waken(self: &Arc<Self>, s: &mut State) {
        s.asked = Some(Instant::now());
        if s.on.is_some() || !self.master.on() {
            return;
        }
        let stop = Arc::new(AtomicBool::new(false));
        s.on = Some(stop.clone());
        let long = self.frames() * 1024;
        // From the first piece that is whole among what is set aside. At least three: they are the reserve of a player.
        let first = (self.master.oldest() + PREROLL * LONGEST).max(self.master.place() - 4 * long).div_euclid(long) + 1;
        for (name, kbps) in self.want.qualities.clone() {
            let old = s.before.remove(&name).unwrap_or_default();
            // The numbers go on from there, if there is still the sound for it.
            let first = old.last().map_or(first, |p| first.max(p.number + 1));
            s.qualities.insert(name.clone(), Quality { pieces: old.into(), ..Default::default() });
            let (me, stop) = (self.clone(), stop.clone());
            thread("quality", 512, move || me.encode(&name, kbps, first, &stop));
        }
    }

    fn encode(self: Arc<Self>, name: &str, kbps: u32, number: i64, stop: &AtomicBool) {
        crate::limits::background(5);
        let long = self.frames() * 1024;
        let mut number = number;
        let mut wait = Duration::from_millis(100);
        // With bits, it wakes up at the end of each of them.
        let step = if self.want.low { BIT * 1024 } else { RATE as i64 / 2 };
        while !stop.load(Ordering::Relaxed) {
            let began = Instant::now();
            let mut count = 0;
            let mut piece: Option<Piece> = None;
            let mut data: Vec<u8> = vec![];
            let mut bit: Vec<(Vec<u8>, Option<Stretch>)> = vec![];
            let early = |p: &Piece| {
                let long = if self.want.low { p.bits.len() as i64 * BIT * 1024 } else { long };
                p.began + long * 1000 / RATE as i64 > Time::now().millis() + 500 // it comes from the tape
            };
            let tone = || *self.tone.lock().unwrap();
            let own = || if tone() == Tone::Station { String::new() } else { OWN.to_string() };
            let mut ears = Ears::of_address(&self.master, &self.tell, OWN, tone);
            let result = pour(&mut ears, Codec::Aac, kbps, number * long, step, stop, &mut |b, at| {
                if self.alone(stop) {
                    return false;
                }
                let p = piece.get_or_insert_with(|| Piece::new(number, at.at - at.samples * 1000 / RATE as i64));
                let other = at.ad.map(|ad| Stretch::new(ad, (Codec::Aac, kbps, own()), at.from, at.samples));
                if count == 0 && !self.want.low {
                    data = Vec::with_capacity((kbps as f64 * 125.0 * self.want.seconds * 1.1) as usize + 256);
                    data.extend_from_slice(&fmp4::opening(number * long, &at.shown.text));
                }
                count += at.samples;
                if self.want.low {
                    bit.push((b.to_vec(), other));
                    if bit.len() as i64 == BIT {
                        let title = if p.bits.is_empty() { &at.shown.text[..] } else { "" };
                        let n = number * long / 1024 / BIT + p.bits.len() as i64;
                        let made = Made { number: n, title: title.into(), frames: std::mem::replace(&mut bit, Vec::with_capacity(BIT as usize)) };
                        let data = Arc::new(made.of(&mut Areas(&Spot::default(), vec![])));
                        let differs = made.frames.iter().any(|f| f.1.is_some());
                        p.bits.push(Bit { data, made: differs.then(|| Arc::new(made)) });
                        let mut s = self.state.lock().unwrap();
                        let Some(q) = s.qualities.get_mut(name).filter(|_| !stop.load(Ordering::Relaxed)) else { return false };
                        if q.head.is_empty() {
                            q.head = Arc::new(fmp4::head(b));
                        }
                        if !early(p) {
                            q.reach = at.from + at.samples;
                            q.open = Some(Piece { bits: p.bits.clone(), ..Piece::new(number, p.began) });
                            self.news.notify_all();
                        }
                    }
                } else {
                    match (p.others.last_mut(), other) {
                        (Some((from, size, s)), Some(o)) if *from + *size == data.len() && Arc::ptr_eq(&s.ad, &o.ad) => {
                            *size += b.len();
                            s.grow();
                        }
                        (_, Some(o)) => p.others.push((data.len(), b.len(), o)),
                        _ => {}
                    }
                    data.extend_from_slice(b);
                }
                if count < long {
                    return true;
                }
                let mut p = piece.take().unwrap();
                p.data = Arc::new(if self.want.low { p.bits.iter().flat_map(|b| b.data.iter().copied()).collect() } else { std::mem::take(&mut data) });
                let mut s = self.state.lock().unwrap();
                let Some(q) = s.qualities.get_mut(name).filter(|_| !stop.load(Ordering::Relaxed)) else { return false };
                if early(&p) {
                    q.ahead.push_back(p);
                } else {
                    q.reach = at.from + at.samples;
                    q.add(p, self.list());
                    self.news.notify_all();
                }
                (number, count) = (number + 1, 0);
                true
            });
            drop(ears);
            if stop.load(Ordering::Relaxed) {
                return;
            }
            tracing::warn!(quality = name, why = result.err().unwrap_or_default(), "an encoder of the automatic quality stopped: starting it again");
            wait = if began.elapsed() > Duration::from_secs(60) { Duration::from_millis(100) } else { (wait * 2).min(Duration::from_secs(5)) };
            std::thread::sleep(wait);
        }
    }

    /// Nobody has asked for anything for a while: everything stops.
    fn alone(&self, stop: &AtomicBool) -> bool {
        if !self.want.sleeps || self.state.lock().unwrap().ahead {
            return false;
        }
        let mut s = self.state.lock().unwrap();
        if s.asked.is_none_or(|a| a.elapsed() < REST) {
            return false;
        }
        stop.store(true, Ordering::Relaxed);
        s.on = None;
        s.qualities.clear();
        true
    }

    /// A playlist or a piece. None: there is no such file. A player that wants to be close to the live moment asks for what is not there yet,
    /// and the answer comes when it is. A piece of an ad may depend on where they are.
    pub fn file(self: &Arc<Self>, name: &str, piece: Option<i64>, part: Option<usize>, spot: &Spot) -> Option<Served> {
        let (base, ext) = name.split_once('.')?;
        if name == "live.m3u8" {
            self.wake(); // by the time the player asks for a quality, its pieces are ready
            return Some((Arc::new(self.all().into_bytes()), false));
        }
        if ext == "m3u8" {
            self.want.qualities.iter().find(|q| q.0 == base)?;
            return self.playlist(base, piece, part).map(|s| (Arc::new(s.into_bytes()), false));
        }
        let (quality, number) = base.rsplit_once('_')?;
        let mut s = self.state.lock().unwrap();
        self.waken(&mut s);
        if self.want.low {
            return self.bit(s, quality, number, ext, spot);
        }
        let n: i64 = number.parse().ok()?;
        let q = s.qualities.get(quality).filter(|_| ext == "aac")?;
        q.pieces.iter().find(|p| p.number == n).map(|p| p.of(spot))
    }

    /// Finds a bit of a piece ("120.3"), a whole one ("120") or what comes before all of them ("init").
    fn bit(self: &Arc<Self>, s: Guard, quality: &str, name: &str, ext: &str, spot: &Spot) -> Option<Served> {
        s.qualities.get(quality)?;
        if name == "init" && ext == "mp4" {
            let s = self.until(s, READY, |s| s.qualities.get(quality).is_some_and(|q| !q.head.is_empty()));
            return s.qualities.get(quality).map(|q| (q.head.clone(), false)).filter(|h| !h.0.is_empty());
        }
        let n: i64 = name.parse().ok()?;
        let Some(part) = ext.strip_suffix(".m4s") else {
            let q = s.qualities.get(quality).filter(|_| ext == "m4s")?;
            return q.pieces.iter().find(|p| p.number == n).map(|p| p.of(spot));
        };
        let part: usize = part.parse().ok().filter(|p| (*p as i64) < self.frames() / BIT)?;
        let find = |s: &State| {
            let q = s.qualities.get(quality)?;
            q.pieces.iter().chain(&q.open).find(|p| p.number == n)?.bits.get(part).map(|b| (b.of(&mut Areas(spot, vec![])), b.made.is_some()))
        };
        if let Some(b) = find(&s) {
            return Some(b);
        }
        let (m, k) = s.qualities.get(quality)?.last()?;
        if !(n == m && part == k + 1 || n == m + 1 && part == 0) {
            return None; // only the next one is worth waiting for
        }
        find(&self.until(s, Duration::from_secs(3), |s| find(s).is_some()))
    }

    /// Waits for something to come true.
    fn until<'a>(self: &Arc<Self>, s: Guard<'a>, most: Duration, ok: impl Fn(&State) -> bool) -> Guard<'a> {
        let late = Instant::now() + most;
        let mut s = s;
        loop {
            self.waken(&mut s);
            let left = late.saturating_duration_since(Instant::now());
            if ok(&s) || left.is_zero() || s.on.is_none() {
                return s;
            }
            s = self.news.wait_timeout(s, left).unwrap().0;
        }
    }

    fn all(&self) -> String {
        let mut b = String::from("#EXTM3U\n#EXT-X-VERSION:");
        b += if self.want.low { "9\n#EXT-X-INDEPENDENT-SEGMENTS\n" } else { "3\n" };
        for (name, kbps) in &self.want.qualities {
            let _ = writeln!(b, "#EXT-X-STREAM-INF:BANDWIDTH={},CODECS=\"mp4a.40.2\"\n{name}.m3u8", kbps * 1000);
        }
        b
    }

    fn playlist(self: &Arc<Self>, quality: &str, piece: Option<i64>, part: Option<usize>) -> Option<String> {
        let s = self.state.lock().unwrap();
        // The first listener waits for what the encoder does in an instant.
        let mut s = self.until(s, READY, |s| s.qualities.get(quality).is_some_and(|q| q.pieces.len() >= 3 && self.near(q)));
        if let (Some(n), true) = (piece, self.want.low) {
            let part = part.unwrap_or(self.frames() as usize / BIT as usize - 1); // the whole piece
            if s.qualities.get(quality)?.last().is_some_and(|(m, _)| n <= m + 2) {
                s = self.until(s, Duration::from_secs(3), |s| s.qualities.get(quality).and_then(|q| q.last()).is_some_and(|(m, k)| m > n || m == n && k >= part));
            }
        }
        self.write(quality, s.qualities.get(quality)?)
    }

    /// The encoder has finished going through what was set aside.
    fn near(&self, q: &Quality) -> bool {
        let Some((n, k)) = q.last().filter(|_| self.want.low) else { return true };
        // The numbers stay behind for good when a piece of the broadcast was missing.
        let reach = if q.reach > 0 { q.reach } else { (n * self.frames() + (k as i64 + 1) * BIT) * 1024 };
        reach + BIT * 1024 > self.master.place() - RATE as i64 / 4
    }

    fn write(&self, quality: &str, q: &Quality) -> Option<String> {
        let list = q.pieces.range(q.pieces.len().saturating_sub(self.list())..);
        let first = list.clone().next()?.number;
        let long = (self.frames() * 1024) as f64 / RATE as f64;
        let bit = (BIT * 1024) as f64 / RATE as f64;
        let low = self.want.low;
        let mut b = String::new();
        let _ = writeln!(b, "#EXTM3U\n#EXT-X-VERSION:{}\n#EXT-X-TARGETDURATION:{}", if low { 9 } else { 3 }, (long - 0.5).ceil());
        if low {
            let _ = writeln!(b, "#EXT-X-SERVER-CONTROL:CAN-BLOCK-RELOAD=YES,PART-HOLD-BACK={:.3}\n#EXT-X-PART-INF:PART-TARGET={bit:.5}", bit * HOLD);
        }
        let _ = writeln!(b, "#EXT-X-MEDIA-SEQUENCE:{first}");
        if low {
            let _ = writeln!(b, "#EXT-X-MAP:URI=\"{quality}_init.mp4\"");
        }
        let when = |b: &mut String, p: &Piece| {
            let _ = writeln!(b, "#EXT-X-PROGRAM-DATE-TIME:{}", Time::from_millis(p.began).utc().strftime("%Y-%m-%dT%H:%M:%S%.3fZ"));
        };
        let parts = |b: &mut String, p: &Piece| {
            for i in 0..p.bits.len() {
                let _ = writeln!(b, "#EXT-X-PART:DURATION={bit:.5},INDEPENDENT=YES,URI=\"{quality}_{}.{i}.m4s\"", p.number);
            }
        };
        let near = q.pieces.len().saturating_sub(3);
        let from = q.pieces.len() - list.len();
        for (i, p) in list.enumerate() {
            when(&mut b, p);
            if low && from + i >= near {
                parts(&mut b, p);
            }
            let _ = writeln!(b, "#EXTINF:{long:.5},\n{quality}_{}.{}", p.number, if low { "m4s" } else { "aac" });
        }
        if low {
            let n = q.pieces.back()?.number + 1;
            let mut k = 0;
            if let Some(p) = q.open.as_ref().filter(|p| p.number == n) {
                when(&mut b, p);
                parts(&mut b, p);
                k = p.bits.len();
            }
            let _ = writeln!(b, "#EXT-X-PRELOAD-HINT:TYPE=PART,URI=\"{quality}_{n}.{k}.m4s\"");
        }
        Some(b)
    }

    /// From now on the encoders work before the time, and the pieces wait for `release`.
    pub fn go_ahead(self: &Arc<Self>) {
        self.state.lock().unwrap().ahead = true;
        self.wake();
    }

    /// Lets the pieces go that end before a place.
    pub fn release(&self, till: i64) {
        let long = self.frames() * 1024;
        let mut s = self.state.lock().unwrap();
        let mut any = false;
        for q in s.qualities.values_mut() {
            while q.ahead.front().is_some_and(|p| (p.number + 1) * long <= till) {
                let p = q.ahead.pop_front().unwrap();
                q.add(p, self.list());
                any = true;
            }
            let Some(p) = q.ahead.front().filter(|_| self.want.low) else { continue };
            let ready = ((till - p.number * long) / (BIT * 1024)).max(0) as usize;
            if ready > q.open.as_ref().map_or(0, |o| o.bits.len()) {
                q.open = Some(Piece { bits: p.bits[..ready].to_vec(), ..Piece::new(p.number, p.began) });
                any = true;
            }
        }
        if any {
            self.news.notify_all();
        }
    }

    /// How far the pieces that are ready go.
    pub fn ahead(&self) -> i64 {
        let long = self.frames() * 1024;
        let s = self.state.lock().unwrap();
        s.qualities.values().map(|q| q.ahead.back().map_or(0, |p| (p.number + 1) * long)).min().unwrap_or(i64::MAX)
    }

    /// The kbps of each quality, measured on its pieces, and whether nobody is asking for them.
    /// Everything that a player asks for from now on, while nobody makes other pieces. `path` is what comes before the names.
    pub fn files(&self, path: &str, now: i64) -> Vec<porter::File> {
        const LIST: &str = "application/vnd.apple.mpegurl";
        let s = self.state.lock().unwrap();
        let (low, bit, long) = (self.want.low, BIT * 1024 * 1000, self.frames() * 1024 * 1000);
        let mut all = vec![];
        // In milliseconds.
        let mut file = |name: String, kind: &str, from: i64, until: Option<i64>, mark: i64, data: Vec<u8>| {
            let at = |ms: i64| (ms - now).max(0) * 1_000_000;
            if until.is_none_or(|u| u > now) {
                all.push(porter::File { path: format!("{path}{name}"), kind: kind.into(), from: at(from), until: until.map_or(0, at), mark, data });
            }
        };
        if s.qualities.values().any(|q| !q.pieces.is_empty()) {
            file("live.m3u8".into(), LIST, now, None, 0, self.all().into_bytes());
        }
        for (name, q) in &s.qualities {
            if low && !q.head.is_empty() {
                file(format!("{name}_init.mp4"), "video/mp4", now, None, 0, q.head.to_vec());
            }
            // The list changes every time there is something new.
            let mut lists = vec![(now, 0, self.write(name, q))];
            let mut view = Quality { ahead: VecDeque::new(), ..q.clone() };
            let given = q.open.as_ref().map_or(0, |o| o.bits.len());
            for (i, p) in q.pieces.iter().chain(&q.ahead).enumerate() {
                let (number, new) = (p.number, i >= q.pieces.len());
                for (k, b) in p.bits.iter().enumerate() {
                    let at = p.began + (k as i64 + 1) * bit / RATE as i64;
                    let there = !new || i == q.pieces.len() && k < given;
                    file(format!("{name}_{number}.{k}.m4s"), "video/iso.segment", if there { now } else { at }, None, 0, b.data.to_vec());
                    if !there && k + 1 < p.bits.len() {
                        view.open = Some(Piece { bits: p.bits[..=k].to_vec(), ..Piece::new(number, p.began) });
                        lists.push((at, number * 1000 + k as i64, self.write(name, &view)));
                    }
                }
                let whole = p.began + long / RATE as i64;
                let (ext, kind) = if low { ("m4s", "video/iso.segment") } else { ("aac", "audio/aac") };
                file(format!("{name}_{number}.{ext}"), kind, if new { whole } else { now }, None, 0, p.data.to_vec());
                if new {
                    view.add(p.clone(), self.list());
                    lists.push((whole, number * 1000 + 999, self.write(name, &view)));
                }
            }
            let ends: Vec<Option<i64>> = lists.iter().skip(1).map(|l| Some(l.0)).chain([None]).collect();
            for ((at, mark, list), until) in lists.into_iter().zip(ends) {
                if let Some(l) = list {
                    file(format!("{name}.m3u8"), LIST, at, until, mark, l.into_bytes());
                }
            }
        }
        all
    }

    /// Takes the pieces that people have already had from the OpenRegia before this one: the next ones go on from there. `when`: the moment of
    /// a place of the broadcast, in milliseconds.
    pub fn resume(&self, files: &[porter::File], path: &str, began: i64, when: &dyn Fn(i64) -> i64) {
        let now = Time::now().millis();
        let long = self.frames() * 1024;
        let mut all = HashMap::<String, std::collections::BTreeMap<i64, Piece>>::new();
        for f in files.iter().filter(|f| began + f.from / 1_000_000 <= now) {
            let Some((base, ext)) = f.path.strip_prefix(path).and_then(|n| n.split_once('.')) else { continue };
            let Some((quality, number)) = base.rsplit_once('_').and_then(|(q, n)| Some((q, n.parse::<i64>().ok()?))) else { continue };
            let p = all.entry(quality.into()).or_default().entry(number).or_insert_with(|| Piece::new(number, when(number * long)));
            let data = Arc::new(f.data.clone());
            match ext.strip_suffix(".m4s").map(str::parse::<usize>) {
                Some(Ok(k)) if k == p.bits.len() => p.bits.push(Bit { data, made: None }),
                Some(_) => {}
                None => p.data = data,
            }
        }
        // The one that was not whole yet is made again.
        let whole = |l: std::collections::BTreeMap<i64, Piece>| l.into_values().filter(|p| !p.data.is_empty()).collect();
        self.state.lock().unwrap().before = all.into_iter().map(|(q, l)| (q, whole(l))).collect();
    }

    pub fn measures(&self) -> (Vec<(String, i64)>, bool) {
        let s = self.state.lock().unwrap();
        let long = (self.frames() * 1024) as f64 / RATE as f64;
        let one = |name: &String| {
            let Some(q) = s.qualities.get(name).filter(|q| !q.pieces.is_empty()) else { return 0 };
            (q.pieces.iter().map(|p| p.data.len()).sum::<usize>() as f64 * 8.0 / 1000.0 / (q.pieces.len() as f64 * long)) as i64
        };
        (self.want.qualities.iter().map(|q| (q.0.clone(), one(&q.0))).collect(), s.on.is_none())
    }
}

impl Quality {
    fn add(&mut self, p: Piece, list: usize) {
        self.open = None;
        self.pieces.push_back(p);
        while self.pieces.len() > list + 4 {
            self.pieces.pop_front(); // a few more than in the list, for who is slow
        }
    }

    /// The number of the last piece that has something in it, and of its last bit.
    fn last(&self) -> Option<(i64, usize)> {
        let p = self.open.as_ref().or(self.pieces.back())?;
        Some((p.number, p.bits.len().wrapping_sub(1)))
    }
}
