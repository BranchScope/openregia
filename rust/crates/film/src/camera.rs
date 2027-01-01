//! What the browser of the host films during a live show, with the same sound that it sends to go on air. It arrives some seconds
//! before that moment is broadcast, and nobody knows how many: comparing the two sounds tells it. Until then the picture is there
//! with the delay that a show usually has.
//!
//! Times here are in seconds since the camera was turned on, by the clock of that browser.

use crate::cuts::{Spot, Turn};
use crate::matching::{RATE_SLOW, Slower, energy, search};
use crate::program::{Said, Stop, ffmpeg, thread};
use crate::reader::pour;
use crate::reel::Reel;
use crate::{FPS, RATE};
use base::Time;
use bytes::Bytes;
use std::collections::VecDeque;
use std::io::Read;
use std::process::Stdio;
use std::sync::{Arc, Condvar, Mutex, MutexGuard};
use std::time::{Duration, Instant};
use tokio::sync::watch;

/// The delay of a show when nothing better is known, on top of the reserve for the DJs: what the browser and the mix take together.
pub const USUAL_DELAY: f64 = 1.0;
const PAST: usize = 40; // seconds of sound kept to compare
const ROOM: usize = 24 << 20;
/// Sound compared at once.
const PIECE: usize = RATE_SLOW * 5 / 2;

pub struct Camera {
    /// Each one has its own.
    pub id: i64,
    /// Asks the browser to start its recording again: who begins to watch needs one from its beginning.
    again: Box<dyn Fn() + Send + Sync>,
    s: Mutex<State>,
    pub(crate) reel: Reel,
    /// Changes together with the script and with the reel.
    pub(crate) news: watch::Sender<u64>,
    pub(crate) said: Said, // by the programs that read the recordings
    programs: Mutex<Vec<Stop>>,
}

#[derive(Default)]
struct State {
    takes: Vec<Arc<Take>>, // the recordings, one after the other
    heard: Vec<f32>,       // the last seconds of sound
    base: i64,             // samples before those
    shown: Vec<Turn>,
    lag: f64, // time of the camera minus time of the video
    found: bool,
    matched: bool,     // at least once
    usual: f64,        // seconds between what arrives from the browser and what goes on air, before knowing better
    last: Option<f64>, // what had arrived when the delay was last guessed
    seen: f64,         // the moment in the last picture
    off: u32,          // times in a row that the two sounds did not match where they should
    next: Option<Instant>,
    busy: bool,
    asked: Option<Instant>,
    closed: bool,
    sound: bool,        // some was found in the recordings
    count: i64,         // pictures shown
    over: f64,          // when the host turned it off, 0 before that
    zero: Option<Time>, // see Script
    behind: f64,        // how late the video is, compared with the broadcast
    news: u64,          // grows when the script changes
}

/// One recording: a WebM or MP4 stream, as it comes.
pub(crate) struct Take {
    pub at: f64,
    born: Instant,
    s: Mutex<Pieces>,
    more: Condvar,
}

#[derive(Default)]
struct Pieces {
    list: VecDeque<Bytes>,
    gone: usize, // no longer kept
    size: usize,
    over: bool,
}

/// Says when the camera must be seen.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct Script {
    /// The moment of the broadcast when the clock of the camera began. Unknown at first.
    pub zero: Option<Time>,
    pub turns: Vec<Turn>,
    /// When it was turned off, 0 while it is on.
    pub over: f64,
    /// Nobody has to see it any longer.
    pub gone: bool,
    /// Grows at every change.
    pub n: u64,
}

/// How the camera of the server is, for the computer that draws in its place.
#[derive(Clone, Debug, Default, PartialEq, serde::Serialize, serde::Deserialize)]
pub struct Mirror {
    pub id: i64,
    pub lag: f64,
    pub found: bool,
    pub over: f64,
    pub closed: bool,
    pub shown: Vec<Turn>,
}

impl Take {
    fn new(at: f64) -> Take {
        Take { at, born: Instant::now(), s: Mutex::default(), more: Condvar::new() }
    }

    fn add(&self, b: Bytes) {
        let mut s = self.s.lock().unwrap();
        if s.over {
            return;
        }
        s.size += b.len();
        s.list.push_back(b);
        while s.size > ROOM {
            let old = s.list.pop_front().unwrap();
            s.size -= old.len();
            s.gone += 1;
        }
        self.more.notify_all();
    }

    fn end(&self) {
        self.s.lock().unwrap().over = true;
        self.more.notify_all();
    }

    pub fn whole(&self) -> bool {
        self.s.lock().unwrap().gone == 0
    }

    /// Hands out the pieces from the first one, until the recording ends.
    pub fn pieces(self: &Arc<Take>) -> impl FnMut() -> Option<Bytes> + Send + 'static {
        let (t, mut i) = (self.clone(), 0);
        move || {
            let mut s = t.s.lock().unwrap();
            while i == s.gone + s.list.len() && !s.over {
                s = t.more.wait(s).unwrap();
            }
            let b = s.list.get(i.checked_sub(s.gone)?)?.clone();
            i += 1;
            Some(b)
        }
    }
}

impl State {
    /// The newest sound that arrived.
    fn end(&self) -> f64 {
        (self.base + self.heard.len() as i64) as f64 / RATE_SLOW as f64
    }

    /// Whether the camera must be seen at a moment, and where.
    fn turn(&self, at: f64) -> Turn {
        if self.over > 0.0 && at >= self.over {
            return Turn::default();
        }
        self.shown.iter().rev().find(|t| t.at <= at).cloned().unwrap_or_default()
    }

    /// Chooses a delay while the two sounds are not matched yet, or when nobody is talking. It keeps the one it has as long as it
    /// makes sense, so the picture does not jump.
    fn guess(&mut self, now: f64) -> bool {
        if self.over > 0.0 {
            return self.last.is_some(); // nothing else arrives: it stays where it was
        }
        let mut last = self.end();
        if self.heard.is_empty() {
            // No sound at all: the clock is good enough.
            let Some(t) = self.takes.last() else { return false };
            last = t.at + t.born.elapsed().as_secs_f64();
        }
        let d = last - now - self.lag;
        // While nothing arrives there is nothing to go back to.
        if self.last.is_none_or(|l| (d < 0.5 || d > self.usual + 4.0) && last > l) {
            self.lag = last - self.usual - now;
        }
        self.last = Some(last);
        true
    }

    /// Where the camera is when a moment of the video goes out.
    fn moment(&mut self, now: f64) -> Option<f64> {
        if self.closed || !self.found && !self.guess(now) {
            return None;
        }
        self.seen = now + self.lag;
        Some(self.seen)
    }
}

fn seconds(n: i64, after: f64) -> f64 {
    n as f64 / FPS as f64 + after
}

impl Camera {
    /// Wants the delay to begin with: see `delay` and `USUAL_DELAY`.
    pub fn new(usual: f64, again: impl Fn() + Send + Sync + 'static) -> Arc<Camera> {
        Camera::with(Time::now().millis(), usual, again)
    }

    pub fn with(id: i64, usual: f64, again: impl Fn() + Send + Sync + 'static) -> Arc<Camera> {
        let s = State { usual, ..Default::default() };
        Arc::new(Camera {
            id,
            again: Box::new(again),
            s: Mutex::new(s),
            reel: Reel::default(),
            news: watch::Sender::new(0),
            said: Said::default(),
            programs: Mutex::default(),
        })
    }

    fn state(&self) -> MutexGuard<'_, State> {
        self.s.lock().unwrap()
    }

    /// A program that ends with the camera.
    pub(crate) fn program(&self) -> Stop {
        let stop = Stop::default();
        let mut l = self.programs.lock().unwrap();
        l.retain(|p| !p.stopped());
        l.push(stop.clone());
        stop
    }

    /// Tells the devices that there is something new in the script.
    fn changed(&self, s: &mut State) {
        s.news += 1;
        self.news.send_modify(|n| *n += 1);
    }

    pub fn close(&self) {
        let mut s = self.state();
        if s.closed {
            return;
        }
        s.closed = true;
        s.takes.iter().for_each(|t| t.end());
        self.changed(&mut s);
        drop(s);
        self.programs.lock().unwrap().drain(..).for_each(|p| p.stop());
    }

    pub fn closed(&self) -> bool {
        self.state().closed
    }

    /// Nothing else will be filmed. What was filmed still has to be seen: it goes on air some seconds later.
    pub fn end(&self) {
        let mut s = self.state();
        if s.closed || s.over > 0.0 {
            return;
        }
        s.over = s.end().max(0.001);
        if let Some(t) = s.takes.last().cloned() {
            if s.heard.is_empty() {
                s.over = t.at + t.born.elapsed().as_secs_f64(); // no sound: the clock is good enough
            }
            t.end();
        }
        self.changed(&mut s);
    }

    /// Seconds until the last picture has been on air.
    pub fn left(&self) -> f64 {
        let s = self.state();
        match s.zero {
            Some(zero) if !s.closed && s.over > 0.0 => zero.plus(s.over + s.behind).since(Time::now()),
            _ => 0.0,
        }
    }

    /// Begins a new recording.
    pub fn start(self: &Arc<Self>, at: f64) {
        if let Some(t) = self.take(at) {
            let c = self.clone();
            thread("camera-ear", move || c.listen(&t));
        }
    }

    fn take(&self, at: f64) -> Option<Arc<Take>> {
        let mut s = self.state();
        if s.closed {
            return None;
        }
        if let Some(t) = s.takes.last() {
            t.end();
        }
        let t = Arc::new(Take::new(at));
        s.takes.push(t.clone());
        if s.takes.len() > 3 {
            s.takes.remove(0);
        }
        Some(t)
    }

    /// Adds a piece to the recording.
    pub fn write(&self, b: Bytes) {
        let t = self.state().takes.last().cloned();
        if let Some(t) = t {
            t.add(b);
        }
    }

    /// Says from when the camera must be seen, or not, and where.
    pub fn show(&self, t: Turn) {
        let mut s = self.state();
        let t = t.clean();
        let other = !s.takes.is_empty() && s.shown.last().is_some_and(|l| (l.spot == Spot::Large) != (t.spot == Spot::Large));
        s.shown.push(t);
        if s.shown.len() > 200 {
            s.shown.drain(..100);
        }
        self.changed(&mut s);
        drop(s);
        if other {
            self.again(); // the pictures are needed in another size: see Lens
        }
    }

    /// How many seconds pass between the camera and the video, once they are in step.
    pub fn lag(&self) -> Option<f64> {
        let s = self.state();
        s.found.then(|| (s.end() - s.seen).max(0.0))
    }

    /// How many seconds passed between what arrived from the browser and what went on air, the last time that the two sounds
    /// matched. Zero when they never did.
    pub fn delay(&self) -> f64 {
        let s = self.state();
        if s.matched { s.usual } else { 0.0 }
    }

    /// What could be read of the recordings: whether there was any sound, how many pictures were shown, and what the programs that
    /// read them complained about.
    pub fn report(&self) -> (bool, i64, String) {
        let s = self.state();
        (s.sound, s.count, self.said.text())
    }

    pub(crate) fn seen_one(&self) {
        self.state().count += 1;
    }

    /// Follows the sound of a recording.
    fn listen(&self, t: &Arc<Take>) {
        let stop = self.program();
        let mut c = ffmpeg(0);
        c.args(["-v", "error", "-analyzeduration", "500000"]).args(files::from_pipe());
        c.args(["-vn", "-af", "aresample=async=1:first_pts=0", "-f", "s16le", "-ar", &RATE.to_string(), "-ac", "2", "pipe:1"]);
        let Ok(mut pipes) = stop.start(c.stdin(Stdio::piped()).stdout(Stdio::piped()), &self.said) else { return };
        let (input, pieces) = (pipes.input.take().unwrap(), t.pieces());
        thread("camera-in", move || pour(input, pieces));
        let mut out = pipes.output.take().unwrap();
        let mut raw = vec![0; RATE / 10 * 4];
        let mut at = (t.at * RATE_SLOW as f64) as i64;
        while out.read_exact(&mut raw).is_ok() {
            let pcm: Vec<[i16; 2]> = raw.chunks_exact(4).map(|b| [i16::from_le_bytes([b[0], b[1]]), i16::from_le_bytes([b[2], b[3]])]).collect();
            let mut s = vec![];
            Slower::default().add(&pcm, &mut s); // a whole number of them in every piece
            self.hear(at, &s);
            at += s.len() as i64;
        }
        let _ = stop.end();
    }

    /// Puts a piece of sound in its place, with silence where something is missing.
    fn hear(&self, at: i64, sound: &[f32]) {
        let mut s = self.state();
        s.sound = true;
        let end = s.base + s.heard.len() as i64;
        let known = (end - at).clamp(0, sound.len() as i64) as usize;
        if at - end > (PAST * RATE_SLOW) as i64 {
            s.heard.clear();
            s.base = at;
        } else if at > end {
            let n = s.heard.len() + (at - end) as usize;
            s.heard.resize(n, 0.0);
        }
        s.heard.extend_from_slice(&sound[known..]);
        let most = PAST * RATE_SLOW;
        if s.heard.len() > most * 3 / 2 {
            let gone = s.heard.len() - most;
            s.base += gone as i64;
            s.heard.drain(..gone);
        }
    }

    /// Looks for the last sound on air, which ended at frame n, in that of the camera. It works aside, and not often.
    pub fn compare(self: &Arc<Self>, heard: &[f32], n: i64) {
        let mut s = self.state();
        if s.busy || s.closed || s.next.is_some_and(|t| Instant::now() < t) || heard.len() < PIECE {
            return;
        }
        s.busy = true;
        let piece = heard[heard.len() - PIECE..].to_vec();
        let last = s.end(); // the newest sound while frame n goes out
        // Before the camera there is silence. When a show has just begun, what is on air is still mostly what was there before it: its place is
        // half outside, and without looking there too something else would seem the best one, such as the next beat of the same music.
        let base = s.base - PIECE as i64;
        let sound = [&vec![0.0; PIECE][..], &s.heard].concat();
        let known = s.found.then(|| ((seconds(n, 0.0) + s.lag) * RATE_SLOW as f64) as i64 - base - PIECE as i64);
        drop(s);
        let c = self.clone();
        thread("camera-match", move || {
            // It stays around the place where it was, unless another one looks much more like it.
            let side = (RATE_SLOW / 2) as i64;
            let near = known.map_or(0..0, |k| (k - side).max(0) as usize..(k + side).max(0) as usize);
            let [best, old] = search(&piece, &sound, near);
            let (at, score) = if known.is_some() && 1.0 - best.1 > (1.0 - old.1) * 0.6 { old } else { best };
            let lag = (base + (at + piece.len()) as i64) as f64 / RATE_SLOW as f64 - seconds(n, 0.0);
            c.matched(score, lag, energy(&piece), last - seconds(n, 0.0) - lag);
        });
    }

    fn matched(&self, score: f64, lag: f64, energy: f64, delay: f64) {
        let mut s = self.state();
        s.busy = false;
        let mut wait = 10;
        if score >= 0.5 {
            if !s.found || (lag - s.lag).abs() > 0.03 {
                s.lag = lag;
            }
            (s.found, s.off) = (true, 0);
            if delay > 0.0 && delay < PAST as f64 {
                (s.usual, s.matched) = (delay, true);
            }
        } else if !s.found {
            wait = 1;
        } else {
            wait = 5;
            if energy > 1e-5 {
                // Silence says nothing.
                s.off += 1;
                if s.off >= 6 {
                    (s.found, s.off) = (false, 0); // it slipped away: for example the connection of the host stopped for a while
                }
            }
        }
        s.next = Some(Instant::now() + Duration::from_secs(wait));
    }

    /// What the camera filmed for frame n, and whether and where it must be seen.
    pub fn moment(&self, n: i64, after: f64) -> (f64, Turn) {
        let mut s = self.state();
        match s.moment(seconds(n, after)) {
            Some(at) => (at, s.turn(at)),
            None => (0.0, Turn::default()),
        }
    }

    /// How it must be seen in half a second: there is something to prepare.
    pub fn soon(&self, n: i64) -> Turn {
        let s = self.state();
        if s.closed || !s.found && s.last.is_none() {
            return Turn::default();
        }
        s.turn(seconds(n, 0.5) + s.lag)
    }

    /// Whether the faces are cut out of a recording when it begins.
    pub(crate) fn cuts(&self, t: &Take) -> bool {
        self.state().turn(t.at + 0.3).spot != Spot::Large
    }

    /// The recordings that begin after a moment and are still whole. Those that began long before now would take too much to catch
    /// up.
    pub(crate) fn after(&self, at: f64, now: f64) -> Vec<Arc<Take>> {
        self.state().takes.iter().filter(|t| t.at > at && now - t.at < 6.0 && t.whole()).cloned().collect()
    }

    pub(crate) fn heard_until(&self) -> (f64, bool) {
        let s = self.state();
        (s.end(), s.over > 0.0)
    }

    pub fn again(&self) {
        let mut s = self.state();
        if s.closed || s.asked.is_some_and(|t| t.elapsed() < Duration::from_secs(5)) {
            return;
        }
        s.asked = Some(Instant::now());
        drop(s);
        (self.again)();
    }

    pub fn script(&self) -> Script {
        let s = self.state();
        Script { zero: s.zero, turns: s.shown.clone(), over: s.over, gone: s.closed, n: s.news }
    }

    /// Tells the devices to which moment of the broadcast the camera belongs: `at` is the one shown in frame n.
    pub fn place(&self, n: i64, at: Time) {
        let mut s = self.state();
        let Some(moment) = s.moment(seconds(n, 0.0)) else { return }; // it may have to guess
        s.behind = at.ago();
        let zero = at.plus(-moment);
        if s.zero.is_none_or(|z| zero.since(z).abs() > 0.05) {
            s.zero = Some(zero);
            self.changed(&mut s);
        }
    }

    pub fn mirror(&self) -> Mirror {
        let s = self.state();
        Mirror { id: self.id, lag: s.lag, found: s.found || s.last.is_some(), over: s.over, closed: s.closed, shown: s.shown.clone() }
    }

    pub(crate) fn takes(&self) -> Vec<Arc<Take>> {
        self.state().takes.clone()
    }

    /// Makes this camera behave as the one of the server.
    pub fn follow(&self, m: Mirror) {
        let mut s = self.state();
        (s.lag, s.over) = (m.lag, m.over);
        s.shown = if m.found { m.shown } else { vec![] }; // nothing to see yet
        s.found = true;
    }

    /// Adds a piece to a recording of the camera of the server.
    pub fn receive(&self, at: f64, b: Bytes, over: bool) {
        let known = self.state().takes.iter().find(|t| t.at == at).cloned();
        if let Some(t) = known.or_else(|| self.take(at)) {
            if !b.is_empty() {
                t.add(b);
            }
            if over {
                t.end();
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::area::area;
    use crate::painter::Lens;
    use std::process::Command;
    use std::sync::mpsc::channel;

    fn on(at: f64, on: bool) -> Turn {
        Turn { at, on, ..Default::default() }
    }

    /// Nobody talks, or the two sounds do not match yet: the host is seen anyway, with the usual delay and without jumps.
    #[test]
    fn a_guess() {
        let c = Camera::new(2.0, || {});
        c.show(on(0.0, true));
        assert!(!c.moment(0, 0.0).1.on, "seen before anything arrived");
        let quiet = |s: usize| {
            let at = (c.state().end() * RATE_SLOW as f64) as i64;
            c.hear(at, &vec![0.0; s * RATE_SLOW]);
        };
        quiet(5);
        let (at, x) = c.moment(1000 * FPS, 0.0);
        assert!(x.on && (at - 3.0).abs() < 0.001, "{at}");
        for i in 1..=10 * FPS {
            if i % FPS == 0 {
                quiet(1);
            }
            let at = c.moment(1000 * FPS + i, 0.0).0;
            assert!((at - 3.0 - i as f64 / FPS as f64).abs() < 0.001, "it jumped: {i} {at}");
        }
        let at = (1..=4 * FPS).fold(0.0, |_, i| c.moment(1010 * FPS + i, 0.0).0);
        assert!((at - 17.0).abs() < 0.001, "the connection stops: nothing to go back to: {at}");
        quiet(4); // what was missing arrives all together
        let (at, x) = c.moment(1015 * FPS, 0.0);
        assert!(x.on && (at - 17.0).abs() < 1.1, "{at}");

        let silent = Camera::new(2.0, || {}); // a browser that sends no sound at all
        silent.show(on(7.0, true));
        silent.state().takes = vec![Arc::new(Take { born: Instant::now() - Duration::from_secs(5), ..Take::new(7.0) })];
        let (at, x) = silent.moment(50, 0.0);
        assert!(x.on && (at - 10.0).abs() < 0.1, "{at}");
    }

    /// What is on air when a show begins is still mostly the music of before, and the same note comes back every two seconds: only the right
    /// place will do. If the sound slips, the new place is found at the next look.
    #[test]
    fn a_show_that_just_began() {
        let mut seed = 7u32;
        let mut noise = move || {
            seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
            (seed >> 8) as f32 / (1 << 23) as f32 - 1.0
        };
        let rate = RATE_SLOW as f32;
        let music: Vec<f32> = (0..3 * RATE_SLOW).map(|_| noise() * 0.15).collect();
        let note = |i: usize| if i % (2 * RATE_SLOW) < RATE_SLOW / 5 { (i as f32 / rate * 1000.0 * std::f32::consts::TAU).sin() * 0.5 } else { 0.0 };
        let show: Vec<f32> = (0..30 * RATE_SLOW).map(|i| note(i) + noise() * 0.04).collect();
        let late = (1.94 * rate) as usize;
        // `gone` seconds of the show have been on air.
        let look = |c: &Arc<Camera>, gone: f32, late: usize| {
            let on_air = (gone * rate) as usize;
            let known = c.state().heard.len();
            c.hear(known as i64, &show[known..on_air + late]);
            c.state().next = None;
            let air = [&music[..], &show[..on_air]].concat();
            c.compare(&air[air.len().saturating_sub(12 * RATE_SLOW)..], (gone * FPS as f32).round() as i64);
            while c.state().busy {
                std::thread::sleep(Duration::from_millis(5));
            }
            let s = c.state();
            (s.found, s.lag)
        };
        for gone in [0.1, 0.3, 0.5, 1.0, 2.0, 2.3, 2.6, 5.0] {
            let c = Camera::new(2.0, || {});
            let (found, lag) = look(&c, gone, late);
            assert!(!found && gone < 0.3 || found && lag.abs() < 0.02, "after {gone} s: {found} {lag}");
        }
        let c = Camera::new(2.0, || {});
        c.hear(0, &show[..25 * RATE_SLOW]);
        (c.state().found, c.state().lag) = (true, 2.0); // wrong by one note
        let air = &show[..10 * RATE_SLOW];
        c.compare(air, 10 * FPS);
        while c.state().busy {
            std::thread::sleep(Duration::from_millis(5));
        }
        assert!(c.state().lag.abs() < 0.02, "{}", c.state().lag);
    }

    /// Every second has its own gray, and its own note.
    #[test]
    fn filmed() {
        const NOISE: &str = "aevalsrc='0.4*sin(2*PI*(200+90*floor(8*t))*t)*(0.3+0.7*random(0))':s=48000";
        let run = |args: &[&str]| {
            let o = Command::new("ffmpeg").args(["-v", "error"]).args(args).output().unwrap();
            assert!(o.status.success(), "{}", String::from_utf8_lossy(&o.stderr));
            Bytes::from(o.stdout)
        };
        let film = |from: &str, long: &str| {
            let gray = "color=black:s=320x180:r=30,geq=lum='16+10*floor(T)':cb=128:cr=128";
            let how = ["-c:v", "libvpx", "-deadline", "realtime", "-b:v", "1M", "-c:a", "libopus", "-f", "webm", "-live", "1", "pipe:1"];
            run(&[&["-f", "lavfi", "-i", gray, "-f", "lavfi", "-i", NOISE, "-ss", from, "-t", long], &how[..]].concat())
        };
        let raw = run(&["-f", "lavfi", "-i", NOISE, "-t", "16", "-f", "s16le", "-ac", "2", "pipe:1"]);
        let pcm: Vec<[i16; 2]> = raw.chunks_exact(4).map(|b| [i16::from_le_bytes([b[0], b[1]]), i16::from_le_bytes([b[2], b[3]])]).collect();
        let mut air = vec![];
        Slower::default().add(&pcm, &mut air);
        let (asked, asks) = channel();
        let c = Camera::new(3.0, move || asked.send(()).unwrap());
        c.start(0.0);
        c.write(film("0", "9"));
        c.show(on(0.0, true));
        c.show(on(12.0, false));
        c.start(9.0);
        c.write(film("9", "7"));
        std::thread::sleep(Duration::from_millis(1500)); // both are decoded aside

        let mut l = Lens::new(c.clone(), area(0, 0, 640, 360), FPS);
        const LATE: i64 = 3 * FPS;
        let mut checked = 0;
        for n in LATE + 3 * FPS..LATE + 15 * FPS {
            if (n - LATE) % FPS == 0 {
                c.compare(&air[..(n - LATE) as usize * RATE_SLOW / FPS as usize], n);
                std::thread::sleep(Duration::from_millis(150));
            }
            let (at, x) = c.moment(n, 0.0);
            if c.lag().is_none() {
                continue; // still a guess
            }
            if !x.on {
                assert!(at <= 1.0 || at >= 11.9, "not seen at {at:.2}");
                continue;
            }
            assert!(at < 12.05, "still seen at {at:.2}");
            std::thread::sleep(Duration::from_millis(4));
            let pic = l.picture(at);
            let want = (n - LATE) as f64 / FPS as f64;
            assert!((at - want).abs() <= 0.02, "frame {n} shows {at:.3} instead of {want:.3}");
            if at > 5.0 && at.fract() > 0.3 && at.fract() < 0.9 && !(at > 9.0 && at < 10.0) {
                let y = pic.unwrap_or_else(|| panic!("nothing at {at:.2}")).pix[640 * 180 + 320] as i64;
                assert!((y - 16 - 10 * at as i64).abs() <= 4, "at {at:.2} there is the picture of another moment: {y}");
                checked += 1;
            }
        }
        assert!(c.lag().is_some() && checked >= 80, "{checked}");
        assert!(c.delay() > 0.0 && c.delay() < 14.0, "{}", c.delay());
        let mut late = Lens::new(c.clone(), area(0, 0, 64, 36), FPS); // too late for the beginning: a new recording is needed
        late.picture(60.0);
        asks.recv_timeout(Duration::from_secs(2)).expect("it did not ask for a new recording");
        c.close();
    }
}
