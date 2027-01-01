//! Makes the video of one station, as long as somebody needs it.

use crate::encoder::{Encoder, Pcm};
use crate::jar::{Jar, RESERVE};
use crate::push::{Push, Source, State};
use crate::stage::{Beat, Beats, Song};
use base::Time;
use base::flv::Codec;
use base::rate::Reading;
use film::bars::Meter;
use film::far::Far;
use film::make::{Located, Shown, Tick};
use film::matching::{RATE_SLOW, SLOW, Slower, find};
use film::program::{Said, Stop, ffmpeg, thread};
use film::{Bars, Camera, Card, FPS, Look, Quality, RATE, STEP};
use serde::Serialize;
use sound::resample::Resampler;
use std::collections::HashMap;
use std::io::{ErrorKind, Read};
use std::os::unix::net::UnixStream;
use std::path::PathBuf;
use std::process::Stdio;
use std::sync::atomic::{AtomicBool, Ordering::Relaxed};
use std::sync::mpsc::channel;
use std::sync::{Arc, Mutex, MutexGuard};
use std::time::{Duration, Instant};

/// Where a video goes.
#[derive(Clone, Debug, PartialEq)]
pub enum To {
    /// rtmp:// or rtmps://, key included.
    Platform(String),
    /// A folder, for HLS.
    Page(PathBuf),
    /// The same, with the sound that the calls want: they send it as it is.
    Calls(PathBuf),
    /// A Matroska file. When it exists already, the rest goes in another one.
    File(PathBuf),
}

#[derive(Clone, Debug, PartialEq)]
pub struct Output {
    pub id: String,
    pub quality: Quality,
    pub to: To,
    /// Hidden from messages.
    pub secret: String,
}

/// The video of a track.
#[derive(Clone, Debug, PartialEq)]
pub struct Clip {
    pub path: String,
    pub started: Time,
    pub length: f64,
    /// Where the track begins inside the file.
    pub start: f64,
    /// Its picture is not wanted: only the position matters, for the lyrics.
    pub sound: bool,
}

/// What goes out to one output.
#[derive(Clone, Debug, Serialize)]
pub struct Flow {
    #[serde(flatten)]
    pub state: State,
    #[serde(skip)]
    pub quality: Quality,
    pub sent: Reading,
    /// Connections opened so far.
    pub times: i64,
}

#[derive(Clone, Debug, Serialize)]
pub struct EncoderFlow {
    #[serde(skip)]
    pub quality: Quality,
    pub sent: Reading,
    /// Pictures skipped because the processor could not keep up.
    pub late: i64,
    /// The computer that makes it, when it is not this server.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub by: String,
}

/// Follows the sound of the station: 16 bits, stereo, 44.1 kHz.
pub type Listen = Box<dyn Fn() -> Option<UnixStream> + Send + Sync>;

/// What the encoders ask for while they work.
#[derive(Default)]
pub struct Shared {
    s: Mutex<Asked>,
    expects: AtomicBool,
}

#[derive(Default)]
struct Asked {
    look: Look,
    pause: Card, // what the platforms show while OpenRegia is away
    looks: u64,  // grows when one of the two changes
    far: Option<Arc<Far>>,
}

impl Shared {
    pub fn away(&self) -> (Look, Card, u64) {
        let s = self.s.lock().unwrap();
        (s.look.clone(), s.pause.clone(), s.looks)
    }

    /// The computer that is connected, if there is one.
    pub fn helper(&self) -> Option<Arc<Far>> {
        self.s.lock().unwrap().far.clone()
    }

    pub fn expects(&self) -> bool {
        self.expects.load(Relaxed)
    }
}

pub struct Engine(Arc<Works>);

struct Works {
    listen: Listen,
    shared: Arc<Shared>,
    s: Mutex<Wanted>,
    beats: Beats,
    song: Mutex<Option<Song>>,
    long: Duration,
}

#[derive(Default)]
struct Wanted {
    look: Look,
    card: Card,
    clip: Option<Clip>,
    camera: Option<Arc<Camera>>,
    version: u64, // grows when look, card or clip change
    outputs: HashMap<String, Arc<Push>>,
    leaving: HashMap<String, Arc<Push>>, // the last one that was closed, by output
    encoders: HashMap<Quality, Arc<Encoder>>,
    clock: Option<Arc<AtomicBool>>, // becomes true when it has to stop
}

/// Whether two looks give the same pictures.
fn same(a: &Look, b: &Look) -> bool {
    let pic = |a: &Option<film::Picture>, b: &Option<film::Picture>| match (a, b) {
        (Some(a), Some(b)) => Arc::ptr_eq(a, b) || a == b,
        (None, None) => true,
        _ => false,
    };
    (&a.station, &a.tagline, &a.address, a.accent, a.bars) == (&b.station, &b.tagline, &b.address, b.accent, b.bars)
        && a.layouts == b.layouts
        && pic(&a.photo, &b.photo)
        && pic(&a.logo, &b.logo)
}

impl Engine {
    pub fn new(listen: Listen) -> Engine {
        Engine::lasting(listen, crate::LONGEST)
    }

    /// The same, with connections and encoders that start again after this long.
    pub fn lasting(listen: Listen, long: Duration) -> Engine {
        let works = Works { listen, shared: Arc::default(), s: Mutex::default(), beats: Beats::default(), song: Mutex::default(), long };
        Engine(Arc::new(works))
    }

    fn state(&self) -> MutexGuard<'_, Wanted> {
        self.0.s.lock().unwrap()
    }

    pub fn show(&self, look: Look, card: Card, clip: Option<Clip>) {
        let mut s = self.state();
        if !same(&look, &s.look) {
            let mut a = self.0.shared.s.lock().unwrap();
            a.look = look.clone();
            a.looks += 1;
        }
        (s.look, s.card, s.clip) = (look, card, clip);
        s.version += 1;
    }

    /// Sets the card that the platforms show while OpenRegia is started again.
    pub fn pause(&self, card: Card) {
        let mut a = self.0.shared.s.lock().unwrap();
        if (&a.pause.title, &a.pause.artist) != (&card.title, &card.artist) {
            a.pause = card;
            a.looks += 1;
        }
    }

    /// Shows a camera in the video, or no longer.
    pub fn film(&self, c: Option<Arc<Camera>>) {
        self.state().camera = c;
    }

    /// Starts and stops what is needed to serve exactly these outputs. With `watched` it also follows the sound for the devices that
    /// draw the video by themselves: see `beats`.
    pub fn set(&self, want: &[Output], watched: bool) {
        let mut s = self.state();
        let gone: Vec<String> = s.outputs.iter().filter(|(_, p)| !want.contains(&p.out)).map(|(id, _)| id.clone()).collect();
        for id in gone {
            let p = s.outputs.remove(&id).unwrap();
            p.close();
            s.leaving.insert(id, p);
        }
        for o in want {
            let mut encoder = |q: Quality| s.encoders.entry(q).or_insert_with(|| Encoder::new(q, self.0.shared.clone(), self.0.long)).clone();
            // Both when it asks for a newer codec: the one that nobody takes sleeps.
            let x = encoder(o.quality.plain());
            let newer = (o.quality.codec != Codec::H264).then(|| encoder(o.quality));
            if !s.outputs.contains_key(&o.id) {
                let before = s.leaving.get(&o.id).cloned();
                s.outputs.insert(o.id.clone(), Push::new(o.clone(), Source::Drawn(x, newer), before, self.0.long));
            }
        }
        s.encoders.retain(|q, x| {
            let used = want.iter().any(|o| o.quality == *q || o.quality.plain() == *q);
            if !used {
                x.close();
            }
            used
        });
        let needed = !want.is_empty() || watched;
        if needed && s.clock.is_none() {
            let over = Arc::new(AtomicBool::new(false));
            s.clock = Some(over.clone());
            let works = self.0.clone();
            thread("video-clock", move || {
                while !over.load(Relaxed) {
                    // The music goes on, whatever goes wrong here.
                    if std::panic::catch_unwind(std::panic::AssertUnwindSafe(|| works.work(&over))).is_err() {
                        tracing::error!("internal error in the video: it starts again");
                        std::thread::sleep(Duration::from_secs(1));
                    }
                }
            });
        } else if !needed && let Some(over) = s.clock.take() {
            over.store(true, Relaxed);
            *self.0.song.lock().unwrap() = None;
        }
    }

    /// Ends everything here, while the platforms keep the card that says it is coming back.
    pub fn leave(&self) {
        self.state().outputs.values().for_each(|p| p.hold.store(true, Relaxed));
        self.close();
    }

    /// The lives that go on without this program, and how many samples a second their sound has.
    pub fn lives(&self) -> Vec<(String, i64)> {
        if !crate::carry::apart() {
            return vec![];
        }
        self.state().outputs.values().filter(|p| matches!(p.out.to, To::Platform(_))).map(|p| (p.out.id.clone(), p.out.quality.rate() as i64)).collect()
    }

    /// Ends everything, and gives every platform the time to hear it.
    pub fn close(&self) {
        self.set(&[], false);
        let leaving: Vec<_> = self.state().leaving.values().cloned().collect();
        leaving.iter().for_each(|p| p.gone());
    }

    /// Gives an output that has just been taken away the time to finish.
    pub fn wait(&self, id: &str) {
        let p = self.state().leaving.get(id).cloned();
        if let Some(p) = p {
            p.gone();
        }
    }

    /// How each output is doing.
    pub fn states(&self) -> HashMap<String, State> {
        self.state().outputs.iter().map(|(id, p)| (id.clone(), p.state())).collect()
    }

    /// Counts the pictures skipped because the processor could not keep up.
    pub fn late(&self) -> i64 {
        self.state().encoders.values().map(|x| x.late.load(Relaxed)).sum()
    }

    /// What goes to each output.
    pub fn flows(&self) -> HashMap<String, Flow> {
        self.state().outputs.iter().map(|(id, p)| (id.clone(), p.flow())).collect()
    }

    /// How each encoder at work is doing, from the heaviest one.
    pub fn encoders(&self) -> Vec<EncoderFlow> {
        let s = self.state();
        let flow = |x: &Encoder| EncoderFlow {
            quality: x.q,
            sent: x.sent.read(),
            late: x.late.load(Relaxed),
            by: x.by.lock().unwrap().as_ref().map_or(String::new(), |f| f.hello.name.clone()),
        };
        let mut v: Vec<_> = s.encoders.values().filter(|x| !x.asleep()).map(|x| flow(x)).collect();
        v.sort_by_key(|f| std::cmp::Reverse(f.quality.video));
        v
    }

    /// Says that a computer may come: what is started from now on is ready for it, and nobody notices when it arrives.
    pub fn expect(&self, yes: bool) {
        self.0.shared.expects.store(yes, Relaxed);
    }

    /// The computer that is connected, if there is one.
    pub fn helper(&self) -> Option<Arc<Far>> {
        self.0.shared.helper()
    }

    /// Gives the videos of the station to a computer. The one that was there before is sent away: ask first whether it answers.
    pub fn serve(&self, far: Arc<Far>) {
        let old = self.0.shared.s.lock().unwrap().far.replace(far);
        if let Some(old) = old {
            old.leave();
        }
        self.state().encoders.values().for_each(|x| x.divide());
    }

    /// The computer went away.
    pub fn served(&self, far: &Arc<Far>) {
        self.0.shared.s.lock().unwrap().far.take_if(|f| Arc::ptr_eq(f, far));
        far.leave();
    }

    /// The beats measured after the first `seen` ones, and how many there are in all.
    pub fn beats(&self, seen: u64) -> (Vec<Beat>, u64) {
        self.0.beats.after(seen)
    }

    /// Changes when there are more of them.
    pub fn news(&self) -> tokio::sync::watch::Receiver<u64> {
        self.0.beats.news()
    }

    /// Where the track on air is, once something has been shown.
    pub fn song(&self) -> Option<Song> {
        self.0.song.lock().unwrap().clone()
    }
}

impl Works {
    /// Keeps the jar full.
    fn follow(&self, jar: &Jar, over: &AtomicBool) {
        while !over.load(Relaxed) {
            if let Some(s) = (self.listen)() {
                self.pour(s, jar, over);
            }
            for _ in 0..5 {
                if !over.load(Relaxed) {
                    std::thread::sleep(Duration::from_millis(200));
                }
            }
        }
    }

    fn pour(&self, mut from: UnixStream, jar: &Jar, over: &AtomicBool) {
        let _ = from.set_read_timeout(Some(Duration::from_millis(500)));
        self.beats.restart();
        let mut rate = Resampler::new(sound::RATE, RATE);
        let (mut buf, mut have, mut last) = (vec![0; 16384], 0, Instant::now());
        let mut out = vec![];
        while !over.load(Relaxed) {
            match from.read(&mut buf[have..]) {
                Ok(0) => return,
                Ok(n) => {
                    have += n;
                    last = Instant::now();
                }
                Err(e) if matches!(e.kind(), ErrorKind::WouldBlock | ErrorKind::TimedOut | ErrorKind::Interrupted) => {
                    if last.elapsed() > Duration::from_secs(15) {
                        return; // the station stopped
                    }
                    continue;
                }
                Err(_) => return,
            }
            let whole = have / 4 * 4; // the two channels stay together
            let frames: Vec<[f32; 2]> =
                buf[..whole].chunks_exact(4).map(|b| [i16::from_le_bytes([b[0], b[1]]), i16::from_le_bytes([b[2], b[3]])].map(|v| v as f32 / 32768.0)).collect();
            buf.copy_within(whole..have, 0);
            have -= whole;
            out.clear();
            rate.push(&frames, &mut out);
            let pcm: Vec<[i16; 2]> = out.iter().map(|f| f.map(|v: f32| (v * 32768.0).round().clamp(-32768.0, 32767.0) as i16)).collect();
            jar.put(&pcm);
            self.beats.put(&pcm, Time::now());
        }
    }

    fn work(self: &Arc<Self>, over: &Arc<AtomicBool>) {
        let jar = Arc::new(Jar::default());
        // The one that follows the sound ends with this one, also after a mistake.
        struct End(Arc<AtomicBool>);
        impl Drop for End {
            fn drop(&mut self) {
                self.0.store(true, Relaxed);
            }
        }
        let ended = End(Arc::new(AtomicBool::new(false)));
        let (it, j, e) = (self.clone(), jar.clone(), ended.0.clone());
        thread("video-ear", move || it.follow(&j, &e));

        let (mut meter, mut quick) = (Meter::new(false), Meter::new(true));
        let step = |n: i64| Duration::from_nanos((n * 1_000_000_000 / FPS) as u64);
        let mut start = Instant::now();
        let mut heard: Vec<f32> = vec![]; // the last seconds of sound, at 4 kHz
        let mut thin = Slower::default();
        let mut show: Option<Arc<Shown>> = None;
        let mut levels: Option<Bars> = None;
        let mut smooth: [Option<Bars>; 2] = [None; 2];
        let (tell, found) = channel::<Option<Located>>();
        let mut next: Option<Instant> = None; // when to look for the position of the video
        let mut tries = 0;
        let mut late = RESERVE as f64 / RATE as f64; // seconds between the broadcast and this picture
        for n in 0.. {
            if over.load(Relaxed) {
                return;
            }
            let at = start + step(n);
            std::thread::sleep(at.saturating_duration_since(Instant::now()));
            if at.elapsed() > Duration::from_secs(5) {
                start = Instant::now() - step(n); // the computer was asleep
            }
            late += (jar.held().max(0.5) - late) / (3 * FPS) as f64;
            let mut pcm = [[0i16; 2]; STEP];
            jar.take(&mut pcm);
            meter.add(&pcm);
            if heard.len() >= 12 * RATE_SLOW {
                heard.drain(..6 * RATE_SLOW);
            }
            thin.add(&pcm, &mut heard);
            if n % 2 == 0 {
                // The bars move 15 times a second: the eye is happy and the encoder works less.
                levels = Some(meter.measure());
            }
            let s = self.s.lock().unwrap();
            if show.as_ref().is_none_or(|o| o.version != s.version) {
                let mut new = Shown { version: s.version, look: s.look.clone(), card: s.card.clone(), start: 0.0, clip: None };
                if let Some(c) = &s.clip {
                    new.start = c.start;
                    let old = show.as_ref().filter(|o| o.card.started == s.card.started).and_then(|o| o.clip.clone());
                    new.clip = old.filter(|o| o.path == c.path && o.mute == c.sound); // only something around it changed
                    if new.clip.is_none() {
                        (next, tries) = (Some(Instant::now() + Duration::from_secs(4)), 0);
                    }
                } else {
                    next = None;
                }
                show = Some(Arc::new(new));
            }
            let (clip, camera) = (s.clip.clone(), s.camera.clone());
            let list: Vec<_> = s.encoders.values().filter(|x| !x.asleep()).cloned().collect();
            drop(s);
            if list.iter().any(|x| x.q.fps() > FPS) {
                quick.add(&pcm);
                smooth = [smooth[1], Some(quick.measure())];
            }
            if let Some(c) = camera.as_ref().filter(|_| n % (FPS / 2) == 0) {
                c.compare(&heard, n);
            }
            if let Some(c) = clip.clone().filter(|_| next.is_some_and(|t| Instant::now() > t)) {
                next = None;
                tries += 1;
                if tries <= 4 {
                    let piece = heard[heard.len().saturating_sub(RATE_SLOW * 5 / 2)..].to_vec();
                    let tell = tell.clone();
                    thread("video-find", move || drop(tell.send(locate(&c, &piece, n))));
                }
            }
            match found.try_recv() {
                Ok(Some(l)) => {
                    if clip.is_some_and(|c| c.path == l.path && c.sound == l.mute) {
                        show = show.map(|s| Arc::new(Shown { clip: Some(Arc::new(l)), ..(*s).clone() }));
                    }
                }
                Ok(None) => next = Some(Instant::now() + Duration::from_secs(5)),
                Err(_) => {}
            }
            let smooth = smooth[0].zip(smooth[1]).map(|(a, b)| Box::new([a, b]));
            let t = Tick { n, levels, smooth, after: 0.0, at: Time::now().plus(-late), show: show.clone().unwrap(), camera };
            if n % (FPS / 2) == 0 {
                if let Some(c) = &t.camera {
                    c.place(n, t.at);
                }
                let card = &t.show.card;
                let mut song = self.song.lock().unwrap();
                let same = song.take().map(|s| s.lyrics).filter(|l| **l == card.lyrics);
                let lyrics = same.unwrap_or_else(|| Arc::new(card.lyrics.clone()));
                *song = Some(Song { started: card.started, at: t.at, position: t.position(), lyrics });
            }
            let pcm: Pcm = Arc::new(pcm);
            list.iter().for_each(|x| x.moment(t.clone(), pcm.clone()));
        }
    }
}

/// Compares the last sound on air, which ended at frame n, with the file.
fn locate(c: &Clip, piece: &[f32], n: i64) -> Option<Located> {
    let from = (c.started.ago() + c.start - 9.0).max(0.0);
    let (stop, late) = (Stop::default(), Stop::default());
    let mut cmd = ffmpeg(5);
    cmd.args(["-v", "error", "-ss", &format!("{from:.3}"), "-t", "14"]).args(files::input(c.path.as_ref()));
    cmd.args(["-map", "0:a:0", "-f", "s16le", "-ar", &RATE.to_string(), "-ac", "2", "pipe:1"]);
    let mut out = stop.start(cmd.stdin(Stdio::null()).stdout(Stdio::piped()), &Said::default()).ok()?.output?;
    let (end, over) = channel::<()>();
    let (it, l) = (stop.clone(), late.clone());
    thread("video-late", move || {
        if over.recv_timeout(Duration::from_secs(20)) == Err(std::sync::mpsc::RecvTimeoutError::Timeout) {
            l.stop();
            it.stop();
        }
    });
    let mut raw = vec![];
    let read = out.read_to_end(&mut raw);
    drop(end);
    if read.is_err() || !stop.wait().ok()?.success() || late.stopped() {
        return None;
    }
    let pcm: Vec<[i16; 2]> = raw.chunks_exact(4).map(|b| [i16::from_le_bytes([b[0], b[1]]), i16::from_le_bytes([b[2], b[3]])]).collect();
    let mut sound = vec![];
    Slower::default().add(&pcm, &mut sound);
    let (at, score) = find(piece, &sound);
    let at = from + ((at + piece.len()) * SLOW) as f64 / RATE as f64;
    (score >= 0.5).then(|| Located { path: c.path.clone(), at, n, mute: c.sound })
}
