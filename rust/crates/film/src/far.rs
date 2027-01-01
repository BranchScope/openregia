//! The video can be made by a computer somewhere else, usually the one of who makes the radio: it has a graphics card, and the
//! server does not. A small program there receives what is on the screen, not the screen itself: titles, covers, the height of the
//! bars, the recordings of the cameras. It draws the same pictures the server would draw, encodes them, and sends them back.
//!
//! `Far` is that computer, seen from the server; `There` is what works on it. Neither knows how the messages travel. A message is a
//! kind, one byte, and its content. The two sides are always of the same version, except for the first message of each: `Hello` and
//! `Welcome` never change.

use crate::area::Picture;
use crate::camera::{Camera, Mirror, Take};
use crate::look::{self, Look};
use crate::make::{Located, Made, Shown, Tick, make};
use crate::program::{Said, Stop, thread};
use crate::quality::Quality;
use crate::trail::Trail;
use crate::{BANDS, Bars, FPS};
use base::Time;
use base::flv::{self, Codec, Tag};
use base::rate::Meter;
use bytes::{Buf, BufMut, Bytes, BytesMut};
use serde::{Deserialize, Serialize, de::DeserializeOwned};
use sha2::{Digest, Sha256};
use std::collections::{BTreeMap, HashMap, HashSet, VecDeque};
use std::io::Cursor;
use std::sync::atomic::{AtomicBool, AtomicI64, Ordering::Relaxed};
use std::sync::mpsc::{SyncSender, sync_channel};
use std::sync::{Arc, Mutex};
use tokio::sync::{mpsc::Sender, watch};

/// Changes when the two sides no longer understand each other.
pub const PROTOCOL: i64 = 2;

/// Where a computer finds the server, and the name of the header that carries its key.
pub const PATH: &str = "/api/computer";
pub const HEADER: &str = "x-openregia-computer";

/// The kinds of message. The server gets the first one, and the last three.
pub const HELLO: u8 = b'h';
pub const WELCOME: u8 = b'w';
const MAKE: u8 = b'm';
const ENOUGH: u8 = b'e'; // the number of a video nobody needs any more
const IMAGE: u8 = b'i'; // 16 bytes of name, and a picture
const SHOW: u8 = b's';
const TICK: u8 = b't';
const CAMERA: u8 = b'c'; // a Mirror
const PIECE: u8 = b'p'; // camera, recording, whether it is over, and a piece of it
const AGAIN: u8 = b'a'; // the camera has to start its recording again
const VIDEO: u8 = b'v'; // number of the video, number of the picture, FLV
const END: u8 = b'x'; // number of a video that could not be made, and why

/// What the program needs to find its station.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Card {
    pub address: String,
    pub key: String,
}

const MARK: &[u8] = b"\0OpenRegia card\0";

impl Card {
    /// Makes it ready to be put at the end of the program: systems ignore what comes after one.
    pub fn pack(&self) -> Vec<u8> {
        let b = serde_json::to_vec(self).unwrap_or_default();
        [&b, &(b.len() as u32).to_be_bytes()[..], MARK].concat()
    }

    /// Reads it from the end of a program.
    pub fn unpack(end: &[u8]) -> Option<Card> {
        let (b, n) = end.strip_suffix(MARK)?.split_last_chunk::<4>()?;
        let from = b.len().checked_sub(u32::from_be_bytes(*n) as usize)?;
        serde_json::from_slice(&b[from..]).ok().filter(|c: &Card| !c.key.is_empty())
    }
}

/// How the computer introduces itself.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct Hello {
    pub protocol: i64,
    pub version: String,
    pub name: String,
    pub system: String,
    pub codec: String,
    /// The graphics card, as it calls itself.
    pub card: String,
    /// The newer codecs it can make, each with its encoder.
    #[serde(skip_serializing_if = "BTreeMap::is_empty")]
    pub newer: BTreeMap<String, String>,
    #[serde(skip)]
    pub id: i64,
    /// kbps its line can send. 0: all it needs.
    #[serde(skip)]
    pub limit: i64,
}

/// The answer. The program has to be the same version as the server: the two draw the same pictures.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct Welcome {
    pub station: String,
    pub texts: BTreeMap<String, String>,
    pub fonts: Vec<String>,
    /// Get the program again, then come back.
    pub update: bool,
    /// "busy" or "off": come back later.
    pub wait: String,
}

#[derive(Serialize, Deserialize)]
struct Make {
    job: u32,
    quality: Quality,
    first: i64,
    /// Nobody watches it, so nobody is told about it.
    apart: bool,
}

#[derive(Serialize, Deserialize)]
struct Show {
    id: u32,
    version: u64,
    look: Look,
    card: look::Card,
    photo: String,
    logo: String,
    cover: String,
    start: f64,
    clip: Option<Located>, // with a name in the place of the path
}

fn message(kind: u8, parts: &[&[u8]]) -> Bytes {
    let mut b = BytesMut::with_capacity(1 + parts.iter().map(|p| p.len()).sum::<usize>());
    b.put_u8(kind);
    parts.iter().for_each(|p| b.put_slice(p));
    b.freeze()
}

/// A message with its content in JSON.
pub fn told(kind: u8, v: &impl Serialize) -> Bytes {
    message(kind, &[&serde_json::to_vec(v).unwrap_or_default()])
}

/// Reads the content of a message.
pub fn heard<T: DeserializeOwned>(kind: u8, b: &[u8]) -> Option<T> {
    serde_json::from_slice(b.strip_prefix(&[kind])?).ok()
}

/// Receives the pictures of a video, and at the end nothing.
pub type Give = Box<dyn Fn(Option<Made>) + Send>;

/// A computer that makes videos for this station.
pub struct Far {
    pub hello: Hello,
    pub since: Time,
    pub sent: Meter,
    pub got: Meter,
    out: Sender<Bytes>,
    over: watch::Sender<bool>,
    dismissed: AtomicBool, // away, by somebody of the station
    s: Mutex<Known>,
}

struct Job {
    /// What it is, when it is for who watches.
    q: Option<Quality>,
    give: Give,
    stop: Stop,
}

#[derive(Default)]
struct Known {
    gone: bool,
    jobs: HashMap<u32, Job>,
    job: u32,
    shown: VecDeque<(Arc<Shown>, u32)>, // the last ones, with their numbers
    show: u32,
    names: Vec<(Picture, String)>,
    there: HashSet<String>, // pictures it has
    clips: HashMap<String, String>,
    camera: Option<Arc<Camera>>,
    filmed: Mirror,
    taken: Vec<Arc<Take>>,
}

fn name_of(b: &[u8]) -> [u8; 16] {
    Sha256::digest(b)[..16].try_into().unwrap()
}

fn hex(b: &[u8]) -> String {
    b.iter().map(|b| format!("{b:02x}")).collect()
}

impl Far {
    /// `out` takes the messages to it: when it is full, the connection is of no use.
    pub fn new(hello: Hello, out: Sender<Bytes>) -> Arc<Far> {
        let since = Time::now();
        let over = watch::Sender::new(false);
        Arc::new(Far { hello, since, sent: Meter::default(), got: Meter::default(), out, over, dismissed: AtomicBool::new(false), s: Mutex::default() })
    }

    /// Becomes true when the connection has to be closed.
    pub fn over(&self) -> watch::Receiver<bool> {
        self.over.subscribe()
    }

    /// Sends it away. It may come back at once.
    pub fn dismiss(&self) {
        self.dismissed.store(true, Relaxed);
        self.over.send_replace(true);
    }

    pub fn dismissed(&self) -> bool {
        self.dismissed.load(Relaxed)
    }

    /// The connection is over: its videos end.
    pub fn leave(&self) {
        self.over.send_replace(true);
        let mut s = self.s.lock().unwrap();
        s.gone = true;
        let jobs = std::mem::take(&mut s.jobs);
        drop(s);
        for j in jobs.into_values() {
            j.stop.stop();
            (j.give)(None);
        }
    }

    /// The file behind a name that was given to the computer.
    pub fn clip(&self, name: &str) -> Option<String> {
        self.s.lock().unwrap().clips.get(name).cloned()
    }

    /// The newer codecs it can make.
    pub fn codecs(&self) -> Vec<Codec> {
        Codec::NEWER.into_iter().filter(|c| self.hello.newer.get(c.id()).is_some_and(|e| !e.is_empty())).collect()
    }

    /// Whether it can make a video like this.
    pub fn can_make(&self, q: &Quality) -> bool {
        (q.codec == Codec::H264 || self.codecs().contains(&q.codec)) && self.fits(q)
    }

    /// Whether the line of the computer can carry one more video. What goes out in H.264 in place of it is about to end.
    pub fn fits(&self, q: &Quality) -> bool {
        let s = self.s.lock().unwrap();
        let others = s.jobs.values().filter_map(|j| j.q).filter(|o| q.codec == Codec::H264 || *o != q.plain());
        self.hello.limit <= 0 || others.map(|o| o.video as i64).sum::<i64>() + q.video as i64 <= self.hello.limit
    }

    /// Handles a message of the computer.
    pub fn received(&self, b: &Bytes) -> Result<(), String> {
        self.got.add(b.len());
        let Some((kind, body)) = b.split_first() else { return Ok(()) };
        match *kind {
            VIDEO if body.len() >= 12 + 16 => {
                let tags = flv::split(b.slice(13..));
                let [t] = &tags[..] else { return Err("the video that arrives cannot be read".into()) };
                if t.kind() != flv::PICTURE || !t.setup() && !t.shown() {
                    return Err("the video that arrives cannot be read".into());
                }
                let (job, n) = (u32::from_be_bytes(*body.first_chunk().unwrap()), i64::from_be_bytes(body[4..12].try_into().unwrap()));
                let p = if t.setup() { Made::Setup(t.clone()) } else { Made::Picture(n, t.clone()) };
                if let Some(j) = self.s.lock().unwrap().jobs.get(&job) {
                    (j.give)(Some(p));
                }
            }
            END if body.len() >= 4 => {
                let why = String::from_utf8_lossy(&body[4..body.len().min(1000)]).into_owned();
                tracing::warn!("the computer {} could not make a video: {why}", self.hello.name);
                self.finish(u32::from_be_bytes(*body.first_chunk().unwrap()));
            }
            AGAIN => {
                let c = self.s.lock().unwrap().camera.clone();
                if let Some(c) = c {
                    c.again();
                }
            }
            _ => {}
        }
        Ok(())
    }

    fn finish(&self, job: u32) {
        let j = self.s.lock().unwrap().jobs.remove(&job);
        if let Some(j) = j {
            j.stop.stop();
            (j.give)(None);
        }
    }

    /// Sends a message, unless too many are waiting already: a connection that cannot carry them is of no use.
    fn tell(&self, b: Bytes) -> bool {
        let good = self.out.try_send(b).is_ok();
        if !good {
            self.over.send_replace(true);
        }
        good
    }

    /// Asks for the pictures of a video, from that moment on. They end when `Stop` is stopped, or by themselves. `apart`: they are not for
    /// who watches, and not moments of the broadcast.
    pub fn makes(self: &Arc<Self>, q: Quality, trail: Arc<Trail>, from: i64, apart: bool, give: Give) -> Stop {
        let stop = Stop::default();
        let mut s = self.s.lock().unwrap();
        if s.gone {
            drop(s);
            give(None);
            return stop;
        }
        s.job += 1;
        let job = s.job;
        s.jobs.insert(job, Job { q: (!apart).then_some(q), give, stop: stop.clone() });
        drop(s);
        self.tell(told(MAKE, &Make { job, quality: q, first: q.picture_at(from), apart }));
        let (f, it) = (self.clone(), stop.clone());
        thread("video-far", move || {
            trail.follow(from, &it, |t| f.moment(job, &t, q.fps() > FPS, apart));
            f.tell(message(ENOUGH, &[&job.to_be_bytes()]));
            f.s.lock().unwrap().jobs.remove(&job);
        });
        stop
    }

    /// Tells the computer what there is to see at a moment.
    fn moment(&self, job: u32, t: &Tick, quick: bool, apart: bool) -> bool {
        let mut s = self.s.lock().unwrap();
        let Some(show) = self.known(&mut s, &t.show) else { return false };
        if !apart {
            self.watch(&mut s, t);
        }
        let smooth = t.smooth.as_ref().filter(|_| quick);
        let bars = [t.levels.as_ref(), smooth.map(|s| &s[0]), smooth.map(|s| &s[1])];
        let mut b = BytesMut::with_capacity(40 + 4 * BANDS);
        b.put_u8(TICK);
        b.put_u32(job);
        b.put_u32(show);
        b.put_i64(t.n);
        b.put_i64(t.at.0);
        b.put_i64(t.camera.as_ref().map_or(0, |c| c.id));
        b.put_u8(bars.iter().enumerate().map(|(i, b)| (b.is_some() as u8) << i).sum());
        bars.iter().flatten().flat_map(|b| b.iter()).for_each(|v| b.put_f32(*v));
        self.tell(b.freeze())
    }

    /// The number of what is shown, after telling the computer about it if it is new.
    fn known(&self, s: &mut Known, show: &Arc<Shown>) -> Option<u32> {
        if let Some((_, n)) = s.shown.iter().find(|(o, _)| Arc::ptr_eq(o, show)) {
            return Some(*n);
        }
        s.show += 1;
        let (look, card) = (show.look.clone(), show.card.clone());
        let (photo, logo, cover) = (self.picture(s, &look.photo)?, self.picture(s, &look.logo)?, self.picture(s, &card.cover)?);
        let clip = show.clip.as_ref().map(|c| {
            let name = hex(&name_of(c.path.as_bytes()));
            if s.clips.len() > 200 {
                s.clips.clear();
            }
            s.clips.insert(name.clone(), c.path.clone());
            Located { path: name, ..(**c).clone() }
        });
        let m = Show { id: s.show, version: show.version, look, card, photo, logo, cover, start: show.start, clip };
        s.shown.push_back((show.clone(), s.show));
        if s.shown.len() > 8 {
            s.shown.pop_front();
        }
        self.tell(told(SHOW, &m)).then_some(m.id)
    }

    /// Sends a picture the computer does not have yet, and tells its name.
    fn picture(&self, s: &mut Known, img: &Option<Picture>) -> Option<String> {
        let Some(img) = img else { return Some(String::new()) };
        if let Some((_, n)) = s.names.iter().find(|(p, _)| Arc::ptr_eq(p, img)) {
            return Some(n.clone());
        }
        let mut b = vec![];
        let opaque = img.pixels().all(|p| p[3] == 255);
        let done = if opaque {
            let rgb = image::DynamicImage::ImageRgba8((**img).clone()).to_rgb8();
            rgb.write_with_encoder(image::codecs::jpeg::JpegEncoder::new_with_quality(&mut b, 95))
        } else {
            img.write_to(&mut Cursor::new(&mut b), image::ImageFormat::Png)
        };
        if done.is_err() {
            return Some(String::new());
        }
        let sum = name_of(&b);
        let name = hex(&sum);
        if s.names.len() > 60 {
            s.names.clear();
            s.there.clear();
        }
        s.names.push((img.clone(), name.clone()));
        if !s.there.insert(name.clone()) {
            return Some(name);
        }
        self.tell(message(IMAGE, &[&sum, &b])).then_some(name)
    }

    /// Keeps the camera of the computer the same as this one.
    fn watch(&self, s: &mut Known, t: &Tick) {
        let same = match (&s.camera, &t.camera) {
            (Some(a), Some(b)) => Arc::ptr_eq(a, b),
            (None, None) => true,
            _ => false,
        };
        if !same {
            if s.camera.is_some() {
                s.filmed.closed = true;
                self.tell(told(CAMERA, &s.filmed));
            }
            (s.camera, s.filmed) = (t.camera.clone(), Mirror::default());
            s.taken.clear();
        }
        let Some(c) = &t.camera else { return };
        c.moment(t.n, 0.0); // it also keeps the delay right
        let now = c.mirror();
        if (now.lag - s.filmed.lag).abs() >= 0.001 || (Mirror { lag: s.filmed.lag, ..now.clone() }) != s.filmed {
            self.tell(told(CAMERA, &now));
            s.filmed = now;
        }
        let takes = c.takes();
        s.taken.retain(|t| takes.iter().any(|k| Arc::ptr_eq(t, k)));
        for k in takes {
            if s.taken.iter().any(|t| Arc::ptr_eq(t, &k)) || !k.whole() {
                continue;
            }
            s.taken.push(k.clone());
            let head = [c.id.to_be_bytes(), k.at.to_bits().to_be_bytes()].concat();
            let (out, mut next) = (self.out.clone(), k.pieces());
            thread("video-far-camera", move || {
                while let Some(b) = next() {
                    if out.try_send(message(PIECE, &[&head, &[0], &b])).is_err() {
                        return;
                    }
                }
                let _ = out.try_send(message(PIECE, &[&head, &[1]]));
            });
        }
    }
}

/// What the program tells to who sits in front of it.
pub enum Work<'a> {
    Begins(&'a Quality),
    Ends(&'a Quality),
    Failed(&'a str),
}

/// The other side: the computer that draws and encodes.
pub struct There {
    codec: String,
    newer: BTreeMap<String, String>,          // see `Hello`
    clip: Box<dyn Fn(&str) -> String + Send>, // where the film of a track can be read from
    say: Arc<dyn Fn(Work) + Send + Sync>,
    out: Sender<Bytes>,
    jobs: HashMap<u32, (SyncSender<Tick>, Stop)>,
    images: HashMap<String, Picture>,
    order: VecDeque<String>,
    shows: BTreeMap<u32, Arc<Shown>>,
    cameras: HashMap<i64, Arc<Camera>>,
    /// Pictures.
    pub made: Arc<AtomicI64>,
}

impl There {
    pub fn new(hello: &Hello, out: Sender<Bytes>, clip: impl Fn(&str) -> String + Send + 'static, say: impl Fn(Work) + Send + Sync + 'static) -> There {
        There {
            codec: hello.codec.clone(),
            newer: hello.newer.clone(),
            clip: Box::new(clip),
            say: Arc::new(say),
            out,
            jobs: HashMap::new(),
            images: HashMap::new(),
            order: VecDeque::new(),
            shows: BTreeMap::new(),
            cameras: HashMap::new(),
            made: Arc::default(),
        }
    }

    /// Handles a message of the server.
    pub fn received(&mut self, b: &Bytes) -> Result<(), String> {
        let Some((kind, body)) = b.split_first() else { return Ok(()) };
        let mut r = body;
        fn read<T: DeserializeOwned>(b: &[u8]) -> Result<T, String> {
            serde_json::from_slice(b).map_err(|e| e.to_string())
        }
        match *kind {
            MAKE => {
                let m: Make = read(body)?;
                let (q, s) = (&m.quality, m.quality.size);
                let good = s.w.min(s.h) >= 16 && s.w.max(s.h) <= 4096 && (s.w | s.h) & 1 == 0;
                if !good || !(10..=60).contains(&q.fps()) || !(50..=100_000).contains(&q.video) || m.first < 0 {
                    return Err("a video that cannot be made".into());
                }
                self.start(m);
            }
            ENOUGH if body.len() == 4 => self.end(r.get_u32()),
            IMAGE if body.len() > 16 => {
                let mut i = image::ImageReader::new(Cursor::new(&body[16..])).with_guessed_format().map_err(|e| e.to_string())?;
                let mut limits = image::Limits::default();
                limits.max_alloc = Some(300 << 20);
                i.limits(limits);
                if let Ok(i) = i.decode() {
                    let name = hex(&body[..16]);
                    self.order.push_back(name.clone());
                    if self.order.len() > 200 {
                        // The server forgets them long before: see Far::picture.
                        self.images.remove(&self.order.pop_front().unwrap());
                    }
                    self.images.insert(name, Arc::new(i.into_rgba8()));
                }
            }
            SHOW => {
                let m: Show = read(body)?;
                let image = |n: &str| self.images.get(n).cloned();
                let look = Look { photo: image(&m.photo), logo: image(&m.logo), ..m.look };
                let card = look::Card { cover: image(&m.cover), ..m.card };
                let clip = m.clip.map(|c| Located { path: (self.clip)(&c.path), ..c });
                // The same film goes on: see Painter::paint.
                let clip = clip.map(|c| self.shows.values().filter_map(|o| o.clip.clone()).find(|o| **o == c).unwrap_or_else(|| Arc::new(c)));
                self.shows.insert(m.id, Arc::new(Shown { version: m.version, look, card, start: m.start, clip }));
                self.shows.retain(|id, _| id + 16 > m.id);
            }
            CAMERA => {
                let m: Mirror = read(body)?;
                let c = self.camera(m.id);
                let (id, closed) = (m.id, m.closed);
                c.follow(m);
                if closed {
                    c.close();
                    self.cameras.remove(&id);
                }
            }
            PIECE if body.len() >= 17 => {
                let c = self.camera(r.get_i64());
                let (at, over) = (f64::from_bits(r.get_u64()), r.get_u8() == 1);
                c.receive(at, b.slice(18..), over);
            }
            TICK if body.len() >= 33 => {
                let (job, show) = (r.get_u32(), r.get_u32());
                let (n, at, camera, parts) = (r.get_i64(), Time(r.get_i64()), r.get_i64(), r.get_u8());
                if r.len() < parts.count_ones() as usize * 4 * BANDS {
                    return Ok(());
                }
                let mut bars = |i: u8| (parts >> i & 1 == 1).then(|| -> Bars { std::array::from_fn(|_| r.get_f32()) });
                let (levels, before, now) = (bars(0), bars(1), bars(2));
                let smooth = before.zip(now).map(|(a, b)| Box::new([a, b]));
                let (Some((to, _)), Some(show)) = (self.jobs.get(&job), self.shows.get(&show)) else { return Ok(()) };
                let t = Tick { n, levels, smooth, after: 0.0, at, show: show.clone(), camera: self.cameras.get(&camera).cloned() };
                if to.try_send(t).is_err() {
                    // Too much for this computer: the server does it.
                    self.end(job);
                    let _ = self.out.try_send(message(END, &[&job.to_be_bytes(), b"too slow"]));
                }
            }
            _ => {}
        }
        Ok(())
    }

    fn camera(&mut self, id: i64) -> Arc<Camera> {
        let out = &self.out;
        let new = || {
            let out = out.clone();
            Camera::with(id, 0.0, move || {
                let _ = out.try_send(message(AGAIN, &[]));
            })
        };
        self.cameras.entry(id).or_insert_with(new).clone()
    }

    fn end(&mut self, job: u32) {
        if let Some((_, stop)) = self.jobs.remove(&job) {
            stop.stop();
        }
    }

    fn start(&mut self, m: Make) {
        let (to, ticks) = sync_channel(5 * FPS as usize);
        let stop = Stop::default();
        self.jobs.insert(m.job, (to, stop.clone()));
        let codec = if m.quality.codec == Codec::H264 { self.codec.clone() } else { self.newer.get(m.quality.codec.id()).cloned().unwrap_or_default() };
        let (out, say, made, quiet) = (self.out.clone(), self.say.clone(), self.made.clone(), m.apart);
        let say = move |w: Work| {
            if !quiet {
                say(w)
            }
        };
        thread("video-make", move || {
            say(Work::Begins(&m.quality));
            let said = Said::default();
            let q = Quality { steady: true, ..m.quality }; // every picture goes through the graphics card: it does not mind
            let mut n = m.first;
            let end = make(q, &codec, false, m.first, ticks, &stop, &said, |p| {
                // In order, without looking at the time: every one of them comes out.
                let (number, tag): (i64, Tag) = match p {
                    Made::Setup(t) => (-1, t),
                    Made::Picture(_, t) => {
                        n += 1;
                        made.fetch_add(1, Relaxed);
                        (n - 1, t)
                    }
                };
                out.blocking_send(message(VIDEO, &[&m.job.to_be_bytes(), &number.to_be_bytes(), &tag.0])).is_ok()
            });
            if stop.stopped() || out.is_closed() {
                return say(Work::Ends(&m.quality));
            }
            let why = Some(said.text()).filter(|w| !w.is_empty()).or(end.err().map(|e| e.to_string())).unwrap_or_default();
            say(Work::Failed(&why));
            let _ = out.blocking_send(message(END, &[&m.job.to_be_bytes(), why.as_bytes()]));
        });
    }
}

impl Drop for There {
    fn drop(&mut self) {
        self.jobs.values().for_each(|(_, stop)| stop.stop());
        self.cameras.values().for_each(|c| c.close());
    }
}
