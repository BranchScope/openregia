//! Puts together what a station plays: the tracks one after the other, and what comes before them when it is there.
//!
//! In order: the DJ, the silence of a DJ whose line has a gap, the show of another radio, relayed streams, the tracks, the
//! emergency list, the courtesy file. What is not on air stands still: a track interrupted by a show goes on from where it was.

use crate::deck::Feed;
use crate::dynamics::{Chain, Processing};
use crate::fade::{Fade, Shape};
use crate::line::{Line, Tags};
use crate::silence::Silence;
use crate::{Frame, RATE, SILENCE, frames, from_db, power, seconds, to_db};
use serde::{Deserialize, Serialize};
use std::collections::BTreeMap;

/// The sound of a station, as its owner wants it. It can change while it plays.
#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Settings {
    pub crossfade: Crossfade,
    /// Of overlap between two tracks, in seconds.
    pub seconds: f64,
    pub processing: Processing,
    /// The sound before the processing is needed too: some addresses have a sound of their own.
    #[serde(default)]
    pub untouched: bool,
    /// Seconds of silence before the alarm. 0: no alarm.
    pub silence: f64,
    /// A list of files for when nobody says what comes next.
    pub emergency: String,
    /// What plays when there is nothing else.
    pub courtesy: String,
}

#[derive(Clone, Copy, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Crossfade {
    None,
    #[default]
    Normal,
    /// Two loud tracks play back to back: overlapping them would sound muddled.
    Smart,
}

impl Default for Settings {
    fn default() -> Self {
        Settings {
            crossfade: Crossfade::Normal,
            seconds: 3.0,
            processing: Processing::None,
            untouched: false,
            silence: 0.0,
            emergency: String::new(),
            courtesy: String::new(),
        }
    }
}

/// What to play next, and how. Times are in seconds.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Track {
    pub id: i64,
    pub file: String,
    pub title: String,
    pub artist: String,
    pub album: String,
    /// It does not fade and does not change the title that people see.
    pub jingle: bool,
    pub from: f64,
    /// 0: up to the end.
    pub to: f64,
    pub fade_in: Option<f64>,
    pub fade_out: Option<f64>,
    /// How long it overlaps the one after, when it is not the usual.
    pub cross: Option<f64>,
    /// How long the one before may play over its beginning, when it is not as long as its own end.
    pub cover: Option<f64>,
    /// How long it plays together with the next one, on the beat.
    pub mix: f64,
    /// The same, with the one before.
    pub mix_after: f64,
    /// Words that end over the beginning of the next track.
    pub talk: f64,
    /// The one before plays to its end, and leaves it alone.
    pub apart: bool,
    /// dB.
    pub gain: f64,
}

#[derive(Clone, Debug, PartialEq)]
pub enum Event {
    /// The next track, please. The number goes back with the answer: an answer to an older question does not count.
    Want(u64),
    /// This is what people hear, from this sample on.
    OnAir { at: u64, id: Option<i64>, tags: Tags },
    /// This track cannot be played.
    Failed { id: i64, why: String },
    /// Silence has begun, or ended.
    Silence(bool),
}

#[derive(Clone, Copy, Debug, PartialEq, Serialize, Deserialize)]
pub enum Place {
    Live,
    Hold,
    Shared,
    Remote(i64),
    Tracks,
    Emergency,
    Courtesy,
}

/// How things are going, for whoever asks.
#[derive(Clone, Debug, Serialize, Deserialize)]
pub struct Status {
    pub place: Place,
    pub live: bool,
    pub tracks: bool,
    pub emergency: bool,
    /// The next track is ready.
    pub prepared: bool,
    /// Seconds to the end of the track, once it is known.
    pub remaining: Option<f64>,
    pub shared_playing: f64,
    pub shared_tags: Tags,
}

const SKIP: f64 = 0.4; // seconds that a skipped track takes to disappear
const LEAVE: f64 = 3.0; // after a show has begun, once the track it interrupted has faded away
const PATIENCE: f64 = 10.0; // seconds without anything to play before the emergency list
const RETRY: f64 = 1.0;

struct Playing {
    track: Track,
    feed: Feed,
    gain: f32,
    rise: Option<Fade>,
    fall: Option<Fade>,
    alone: bool, // the next one waits for its end
    done: usize, // samples
}

impl Playing {
    fn new(track: Track) -> Playing {
        let feed = Feed::open(&track.file, track.from, track.to);
        Playing { gain: from_db(track.gain) as f32, track, feed, rise: None, fall: None, alone: false, done: 0 }
    }

    /// Adds its next samples to a piece.
    fn add(&mut self, out: &mut [Frame]) -> usize {
        let n = out.len().min(self.feed.sound().len());
        let mut piece = [SILENCE; RATE / 50];
        for (out, sound) in out[..n].chunks_mut(piece.len()).zip(self.feed.sound()[..n].chunks(RATE / 50)) {
            let piece = &mut piece[..sound.len()];
            for (p, s) in piece.iter_mut().zip(sound) {
                *p = [s[0] * self.gain, s[1] * self.gain];
            }
            for f in [&mut self.rise, &mut self.fall].into_iter().flatten() {
                f.apply(piece);
            }
            for (o, p) in out.iter_mut().zip(piece) {
                o[0] += p[0];
                o[1] += p[1];
            }
        }
        self.rise.take_if(|f| f.over());
        self.feed.drop_first(n);
        self.done += n;
        n
    }

    fn tags(&self) -> Tags {
        let t = &self.track;
        let mut tags =
            vec![("openregia_qid".into(), t.id.to_string()), ("title".into(), t.title.clone()), ("artist".into(), t.artist.clone()), ("album".into(), t.album.clone())];
        if t.jingle {
            tags.push(("openregia_jingle".into(), "1".into()));
        }
        tags
    }
}

/// The tracks, one after the other.
#[derive(Default)]
struct Tracks {
    now: Option<Playing>,
    tails: Vec<Playing>, // on their way out
    next: Option<Playing>,
    turn: u64,
    asked: bool,
    retry: usize, // samples before asking again
    skip: bool,
}

impl Tracks {
    /// The end of a track and the beginning of the next one: the shorter of the two decides.
    fn overlap(now: &Track, next: Option<&Track>, s: &Settings) -> usize {
        if s.crossfade == Crossfade::None || s.seconds <= 0.0 {
            return 0;
        }
        let end = now.cross.unwrap_or(s.seconds);
        frames(next.filter(|n| !n.apart).map_or(end, |n| end.min(n.cover.or(n.cross).unwrap_or(s.seconds))))
    }

    /// Something can be heard now, or in a moment.
    fn ready(&self) -> bool {
        self.now.as_ref().is_some_and(|p| p.feed.ready()) || self.next.as_ref().is_some_and(|p| p.feed.ready())
    }

    /// Keeps the decoders going and asks for the next track.
    fn prepare(&mut self, s: &Settings, passed: usize, wait: bool, events: &mut Vec<Event>) {
        if let Some(p) = &mut self.now {
            p.feed.fill(Self::overlap(&p.track, None, s) + RATE, wait);
        }
        for p in &mut self.tails {
            p.feed.fill(RATE, wait);
        }
        if let Some(p) = &mut self.next {
            p.feed.fill(2 * RATE, wait);
            if p.feed.left() == Some(0) {
                let why = p.feed.failed().unwrap_or("no sound in it").to_string();
                events.push(Event::Failed { id: p.track.id, why });
                self.next = None;
                self.retry = 0;
            }
        }
        self.retry = self.retry.saturating_sub(passed);
        if self.next.is_none() && !self.asked && self.retry == 0 {
            self.turn += 1;
            self.asked = true;
            events.push(Event::Want(self.turn));
        }
    }

    fn load(&mut self, turn: u64, track: Option<Track>) {
        if turn != self.turn || !self.asked {
            return;
        }
        self.asked = false;
        match track {
            Some(t) => self.next = Some(Playing::new(t)),
            None => self.retry = frames(RETRY),
        }
    }

    /// Forgets the track that was ready: the queue has changed.
    fn refresh(&mut self) {
        self.next = None;
        self.asked = false;
        self.retry = 0;
    }

    fn leave(&mut self) {
        self.now = None;
        self.tails.clear();
        self.skip = false;
    }

    /// Adds the tracks to a silent piece. What it answers is how much of it has sound.
    fn render(&mut self, s: &Settings, out: &mut [Frame], at: u64, events: &mut Vec<Event>) -> usize {
        let mut done = 0;
        while done < out.len() {
            if self.skip && self.next.as_ref().is_some_and(|p| p.feed.ready()) {
                self.skip = false;
                if let Some(mut old) = self.now.take() {
                    let left = frames(SKIP).min(old.feed.left().unwrap_or(usize::MAX));
                    old.fall = Some(Fade::fall(Shape::Linear, frames(SKIP), left));
                    self.tails.push(old);
                }
                self.begin(None, at + done as u64, events);
            }
            let Some(now) = &mut self.now else {
                if self.next.as_ref().is_some_and(|p| p.feed.ready()) {
                    self.begin(None, at + done as u64, events);
                    continue;
                }
                break;
            };
            let mut n = out.len() - done;
            if let Some(left) = now.feed.left() {
                let next = self.next.as_ref().filter(|p| p.feed.ready()).map(|p| &p.track);
                let overlap = if now.alone { 0 } else { Self::overlap(&now.track, next, s) };
                if left == 0 {
                    let rise = now.alone.then(|| Self::rise(None, self.next.as_ref().map(|p| &p.track), s)).flatten();
                    self.now = None;
                    if self.next.as_ref().is_some_and(|p| p.feed.ready()) {
                        self.begin(rise, at + done as u64, events);
                    }
                    continue;
                }
                if left > overlap {
                    n = n.min(left - overlap);
                } else if overlap > 0 && self.next.as_ref().is_some_and(|p| p.feed.ready()) {
                    self.cross(left, s, at + done as u64, events);
                    continue;
                }
            }
            let piece = &mut out[done..done + n];
            let got = now.add(piece);
            for t in &mut self.tails {
                t.add(&mut piece[..got]);
            }
            self.tails.retain(|t| t.fall.is_none_or(|f| !f.over()) && t.feed.left() != Some(0));
            if got == 0 {
                break; // the decoder is late
            }
            done += got;
        }
        if self.now.is_none() && done < out.len() {
            for t in &mut self.tails {
                t.add(&mut out[done..]);
            }
        }
        done
    }

    /// The next track goes on air.
    fn begin(&mut self, rise: Option<Fade>, at: u64, events: &mut Vec<Event>) {
        let mut p = self.next.take().unwrap();
        p.rise = rise;
        events.push(Event::OnAir { at, id: Some(p.track.id), tags: p.tags() });
        self.now = Some(p);
    }

    fn rise(old: Option<&Track>, new: Option<&Track>, s: &Settings) -> Option<Fade> {
        let new = new?;
        if let Some(o) = old {
            if o.talk > 0.0 {
                return Some(Fade::rise(if o.talk > 4.0 { Shape::Under } else { Shape::Exponential }, frames(o.talk)));
            }
            if o.jingle || new.jingle {
                return None;
            }
            if o.mix > 0.0 {
                return Some(Fade::rise(Shape::Sine, frames(if new.mix_after > 0.0 { o.mix * 0.5 } else { o.mix })));
            }
        }
        Some(Fade::rise(Shape::Linear, frames(new.fade_in.unwrap_or(s.seconds * 2.0 / 3.0))))
    }

    /// Two tracks overlap for the last `left` samples of the first.
    fn cross(&mut self, left: usize, s: &Settings, at: u64, events: &mut Vec<Event>) {
        let (Some(mut old), Some(new)) = (self.now.take(), self.next.as_ref()) else { return };
        let (o, n) = (&old.track, &new.track);
        let (shape, long) =
            if o.mix > 0.0 { (Shape::Sine, if n.mix_after > 0.0 { o.mix * 0.6 } else { o.mix }) } else { (Shape::Linear, o.fade_out.unwrap_or(s.seconds * 2.0 / 3.0)) };
        let long = frames(long).min(left);
        let smart = s.crossfade == Crossfade::Smart && o.mix == 0.0 && !o.jingle && !n.jingle && loud(&old, new);
        if n.apart || smart {
            old.fall = (!o.jingle).then(|| Fade::fall(shape, long, left)); // nothing covers it: it stays until its end
            old.alone = true;
            self.now = Some(old);
            return;
        }
        let rise = Self::rise(Some(o), Some(n), s);
        // It begins to leave when the other one arrives, as it did with Liquidsoap: what is left of it after that is not heard.
        old.fall = (!o.jingle).then(|| Fade::fall(shape, long, long));
        self.tails.push(old);
        self.begin(rise, at, events);
    }
}

/// One of the two tracks is very loud where they would overlap, or much louder than the other.
fn loud(old: &Playing, new: &Playing) -> bool {
    let level = |p: &Playing, s: &[Frame]| to_db(power(s).sqrt() * p.gain as f64);
    let (a, b) = (old.feed.sound(), new.feed.sound());
    let (a, b) = (level(old, &a[a.len().saturating_sub(2 * RATE)..]), level(new, &b[..b.len().min(2 * RATE)]));
    (a - b).abs() > 9.0 || a > -12.0 && b > -12.0
}

/// Files that play one after the other, in no particular order.
#[derive(Default)]
struct Loop {
    files: Vec<String>,
    at: usize,
    feed: Option<Feed>,
    failures: usize,
}

impl Loop {
    fn list(path: &str) -> Loop {
        let text = std::fs::read_to_string(path).unwrap_or_default();
        let mut files: Vec<String> = text.lines().map(str::trim).filter(|l| !l.is_empty() && !l.starts_with('#')).map(String::from).collect();
        let mut seed = base::Time::now().0 as u64 | 1;
        for i in (1..files.len()).rev() {
            seed ^= seed << 13;
            seed ^= seed >> 7;
            seed ^= seed << 17;
            files.swap(i, (seed % (i as u64 + 1)) as usize);
        }
        Loop { files, ..Default::default() }
    }

    fn one(file: &str) -> Loop {
        Loop { files: if file.is_empty() { vec![] } else { vec![file.into()] }, ..Default::default() }
    }

    fn prepare(&mut self, wait: bool) {
        for _ in 0..3 {
            if self.files.is_empty() || self.failures > self.files.len().min(20) {
                return;
            }
            let feed = self.feed.get_or_insert_with(|| Feed::open(&self.files[self.at], 0.0, 0.0));
            feed.fill(RATE, wait);
            if feed.left() != Some(0) {
                return;
            }
            self.failures = if feed.failed().is_some() { self.failures + 1 } else { 0 };
            self.feed = None;
            self.at = (self.at + 1) % self.files.len();
        }
    }

    fn ready(&self) -> bool {
        self.feed.as_ref().is_some_and(|f| f.ready())
    }

    fn render(&mut self, out: &mut [Frame], wait: bool) {
        let mut done = 0;
        while done < out.len() {
            self.prepare(wait);
            let Some(f) = self.feed.as_mut().filter(|f| f.ready()) else { return };
            let n = f.sound().len().min(out.len() - done);
            out[done..done + n].copy_from_slice(&f.sound()[..n]);
            f.drop_first(n);
            done += n;
        }
    }
}

pub struct Engine {
    settings: Settings,
    wait: bool,
    at: u64, // samples since the beginning
    tracks: Tracks,
    place: Option<Place>,
    came: Option<Fade>,
    gone: Option<(Place, Fade)>,
    live: Option<Line>,
    live_on: bool,
    resume: bool,
    leave_in: Option<usize>,
    shared: Option<Line>,
    shared_open: bool,
    remotes: BTreeMap<i64, Line>,
    emergency: Option<Loop>,
    missing: usize,
    courtesy: Loop,
    chain: Chain,
    silence: Option<Silence>,
    spare: Vec<Frame>,
    untouched: Vec<Frame>,
}

impl Engine {
    /// In a simulation it waits for the decoders: the result is always the same. On air it never waits for anybody.
    pub fn new(settings: Settings, simulation: bool) -> Engine {
        Engine {
            chain: Chain::new(&settings.processing),
            silence: (settings.silence > 0.0).then(|| Silence::new(settings.silence)),
            courtesy: Loop::one(&settings.courtesy),
            settings,
            wait: simulation,
            at: 0,
            tracks: Tracks::default(),
            place: None,
            came: None,
            gone: None,
            live: None,
            live_on: false,
            resume: true,
            leave_in: None,
            shared: None,
            shared_open: false,
            remotes: BTreeMap::new(),
            emergency: None,
            missing: 0,
            spare: Vec::new(),
            untouched: Vec::new(),
        }
    }

    /// The last samples before the processing, when somebody needs them.
    pub fn untouched(&self) -> Option<&[Frame]> {
        self.settings.untouched.then_some(&self.untouched)
    }

    /// Changes what has changed, and nothing else: the sound goes on.
    pub fn apply(&mut self, s: Settings) {
        self.chain.set(&s.processing);
        if s.silence != self.settings.silence {
            self.silence = (s.silence > 0.0).then(|| Silence::new(s.silence));
        }
        if s.courtesy != self.settings.courtesy {
            self.courtesy = Loop::one(&s.courtesy);
        }
        self.settings = s;
    }

    /// From now on it waits for the decoders, as in a simulation, or for nobody.
    pub fn set_patient(&mut self, on: bool) {
        self.wait = on;
    }

    /// Its questions have other numbers than those of another engine.
    pub fn count_from(&mut self, n: u64) {
        self.tracks.turn = n;
    }

    /// The first track, for an engine that has not made any sound yet.
    pub fn start_with(&mut self, t: Track) {
        self.tracks.next = Some(Playing::new(t));
    }

    /// Whatever comes before the tracks goes away.
    pub fn only_tracks(&mut self) {
        self.set_live(None);
        self.set_shared(None);
        self.remotes.clear();
        self.leave_in = None;
    }

    /// The track on air, when nothing else can be heard and its end is not near, and the moment of its file that comes next. Who starts it from
    /// there goes on from here, and nobody hears it.
    pub fn alone(&self) -> Option<(i64, f64)> {
        let t = &self.tracks;
        let p = t.now.as_ref().filter(|p| p.rise.is_none() && p.fall.is_none() && t.tails.is_empty() && !t.skip)?;
        let alone = self.on_tracks() && self.came.is_none() && self.gone.is_none();
        let near = p.feed.left().is_some_and(|l| l < Tracks::overlap(&p.track, None, &self.settings) + 10 * RATE);
        (alone && !near).then(|| (p.track.id, p.track.from + seconds(p.done)))
    }

    /// Answers a `Want`.
    pub fn load(&mut self, turn: u64, track: Option<Track>) {
        self.tracks.load(turn, track);
    }

    pub fn refresh(&mut self) {
        self.tracks.refresh();
    }

    pub fn skip(&mut self) {
        self.tracks.skip = self.tracks.now.is_some();
    }

    /// Throws away the track that is waiting under a live show.
    pub fn leave(&mut self) {
        self.leave_in = None;
        self.tracks.leave();
    }

    /// Whether the track that a live show interrupts goes on afterwards.
    pub fn set_resume(&mut self, on: bool) {
        self.resume = on;
    }

    pub fn set_live(&mut self, line: Option<Line>) {
        self.live = line;
        if self.live.is_none() {
            self.live_on = false;
        }
    }

    /// The show of another radio: its sound arrives, and nobody hears it until it is opened.
    pub fn set_shared(&mut self, line: Option<Line>) {
        self.shared_open &= line.is_some();
        self.shared = line;
    }

    pub fn open_shared(&mut self, on: bool) {
        self.shared_open = on;
    }

    pub fn set_remote(&mut self, id: i64, line: Option<Line>) {
        match line {
            Some(l) => self.remotes.insert(id, l),
            None => self.remotes.remove(&id),
        };
    }

    pub fn status(&self) -> Status {
        Status {
            place: self.place.unwrap_or(Place::Courtesy),
            live: self.live.as_ref().is_some_and(|l| l.ready()),
            tracks: self.tracks.ready(),
            emergency: self.emergency.is_some(),
            prepared: self.tracks.next.is_some(),
            remaining: self.tracks.now.as_ref().and_then(|p| p.feed.left()).map(seconds),
            shared_playing: self.shared.as_ref().map_or(0.0, |l| l.playing()),
            shared_tags: self.shared.as_ref().and_then(|l| l.tags().cloned()).unwrap_or_default(),
        }
    }

    /// Whether the tracks are on air, and nothing that comes before them.
    pub fn on_tracks(&self) -> bool {
        self.place == Some(Place::Tracks)
    }

    /// Where the broadcast is, in samples.
    pub fn at(&self) -> u64 {
        self.at
    }

    /// Makes the next samples. Pieces of about a hundredth of a second are the right size: what is on air is chosen once for each.
    pub fn render(&mut self, out: &mut [Frame], events: &mut Vec<Event>) {
        let n = out.len();
        out.fill(SILENCE);
        self.arrivals(n, events);
        self.choose(events);
        let place = self.place.unwrap();
        self.play(place, out, events);
        if let Some(f) = &mut self.came {
            f.apply(out);
            self.came.take_if(|f| f.over());
        }
        if let Some((old, mut fade)) = self.gone.take() {
            let mut spare = std::mem::take(&mut self.spare);
            spare.clear();
            spare.resize(n, SILENCE);
            self.play(old, &mut spare, &mut Vec::new());
            fade.apply(&mut spare);
            for (o, s) in out.iter_mut().zip(&spare) {
                o[0] += s[0];
                o[1] += s[1];
            }
            self.spare = spare;
            if !fade.over() {
                self.gone = Some((old, fade));
            }
        }
        if self.settings.untouched {
            self.untouched.clear();
            self.untouched.extend_from_slice(out);
        }
        self.chain.apply(out);
        if let Some(on) = self.silence.as_mut().and_then(|s| s.hear(out)) {
            events.push(Event::Silence(on));
        }
        self.at += n as u64;
    }

    fn arrivals(&mut self, n: usize, events: &mut Vec<Event>) {
        for l in [&mut self.live, &mut self.shared].into_iter().flatten().chain(self.remotes.values_mut()) {
            l.fill();
        }
        if self.live_on && self.live.as_ref().is_none_or(|l| !l.connected()) {
            self.live_on = false;
        }
        self.live.take_if(|l| l.over());
        if let Some(left) = self.leave_in {
            self.leave_in = left.checked_sub(n);
            if self.leave_in.is_none() {
                self.leave();
            }
        }
        self.tracks.prepare(&self.settings, n, self.wait, events);
        if self.tracks.ready() {
            self.missing = 0;
            self.emergency = None;
        } else {
            self.missing += n;
            if self.missing >= frames(PATIENCE) && self.emergency.is_none() && !self.settings.emergency.is_empty() {
                self.emergency = Some(Loop::list(&self.settings.emergency));
            }
        }
        if let Some(e) = &mut self.emergency {
            e.prepare(self.wait);
        }
    }

    fn best(&self) -> Place {
        let ready = |l: &Option<Line>| l.as_ref().is_some_and(|l| l.ready());
        if ready(&self.live) {
            Place::Live
        } else if self.live_on {
            Place::Hold
        } else if self.shared_open && ready(&self.shared) {
            Place::Shared
        } else if let Some((id, _)) = self.remotes.iter().find(|(_, l)| l.ready()) {
            Place::Remote(*id)
        } else if self.tracks.ready() {
            Place::Tracks
        } else if self.emergency.as_ref().is_some_and(|e| e.ready()) {
            Place::Emergency
        } else {
            Place::Courtesy
        }
    }

    fn choose(&mut self, events: &mut Vec<Event>) {
        let best = self.best();
        if self.place == Some(best) {
            let tags = match best {
                Place::Live => self.live.as_mut().and_then(|l| l.new_tags()),
                Place::Shared => self.shared.as_mut().and_then(|l| l.new_tags()),
                Place::Remote(id) => self.remotes.get_mut(&id).and_then(|l| l.new_tags()),
                _ => None,
            };
            events.extend(tags.map(|tags| Event::OnAir { at: self.at, id: None, tags }));
            return;
        }
        let old = self.place.replace(best);
        self.came = None;
        self.gone = None;
        let mut leaves = |shape, long: f64| self.gone = old.map(|p| (p, Fade::fall(shape, frames(long), frames(long))));
        match best {
            Place::Live => {
                leaves(Shape::Linear, 2.0);
                if !self.live_on {
                    self.live_on = true;
                    if !self.resume {
                        self.leave_in = Some(frames(LEAVE));
                    }
                }
            }
            Place::Shared | Place::Remote(_) | Place::Tracks if old.is_some() => {
                leaves(Shape::Linear, 1.5);
                self.came = Some(Fade::rise(Shape::Linear, frames(1.0)));
            }
            _ => {}
        }
        // Whoever comes back says again what it is playing.
        let (id, tags) = match best {
            Place::Tracks => match &self.tracks.now {
                Some(p) => (Some(p.track.id), Some(p.tags())),
                None => return, // the one that begins will say it
            },
            Place::Live => (None, self.live.as_ref().and_then(|l| l.tags().cloned())),
            Place::Shared => (None, self.shared.as_ref().and_then(|l| l.tags().cloned())),
            Place::Remote(id) => (None, self.remotes.get(&id).and_then(|l| l.tags().cloned())),
            _ => (None, None),
        };
        events.extend(tags.map(|tags| Event::OnAir { at: self.at, id, tags }));
    }

    fn play(&mut self, place: Place, out: &mut [Frame], events: &mut Vec<Event>) {
        match place {
            Place::Live => self.live.iter_mut().for_each(|l| l.read(out)),
            Place::Shared => self.shared.iter_mut().for_each(|l| l.read(out)),
            Place::Remote(id) => self.remotes.get_mut(&id).into_iter().for_each(|l| l.read(out)),
            Place::Tracks => {
                self.tracks.render(&self.settings, out, self.at, events);
            }
            Place::Emergency => self.emergency.iter_mut().for_each(|e| e.render(out, self.wait)),
            Place::Courtesy => self.courtesy.render(out, self.wait),
            Place::Hold => {}
        }
        if place != Place::Shared && self.shared_open {
            // nothing: it waits for its turn with its reserve
        } else if place != Place::Shared
            && let Some(l) = self.shared.as_mut().filter(|l| l.ready())
        {
            l.pass(out.len()); // it goes by at its own pace, so that it is at the right point when it opens
        }
    }
}
