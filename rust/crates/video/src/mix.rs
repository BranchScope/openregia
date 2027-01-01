//! The sound is made here, the pictures by this server or by a computer somewhere else (see `film::far`), and here the two go
//! together. If the computer disappears, this server draws the pictures from the very next one on, so who receives the video only
//! sees it wait for a moment. When the computer is back it takes over from one of its complete pictures.

use crate::encoder::{Encoder, Pcm};
use crate::pieces::{facts, sound_heading, tag};
use base::flv::{Codec, SOUND, Tag};
use film::far::Far;
use film::frame::Frame;
use film::h264::inside;
use film::make::{Made, SOFTWARE, Tick, dressed, make, still};
use film::program::{Said, Stop, gentle, thread};
use film::trail::Trail;
use film::{FPS, Quality, RATE};
use sound::encode::aac;
use std::collections::{HashMap, VecDeque};
use std::io::{BufReader, Write};
use std::sync::atomic::{AtomicBool, Ordering::Relaxed};
use std::sync::mpsc::{Receiver, RecvTimeoutError, SyncSender, sync_channel};
use std::sync::{Arc, LazyLock, Mutex};
use std::time::{Duration, Instant};

/// The moment of the first picture, in milliseconds: the sound begins a little before it.
pub const LEAD: i64 = 200;

const PATIENCE: Duration = Duration::from_millis(1200); // without pictures for this long, the computer is gone
pub(crate) const OPENING: Duration = Duration::from_secs(8); // the same, for the first one
const BEHIND: i64 = 4; // seconds: a computer that is later than this cannot keep up
const RETRY: Duration = Duration::from_secs(20); // before giving the work again to a computer that did not manage
const DOZE: Duration = Duration::from_secs(4); // with nobody receiving
const BEAT: Duration = Duration::from_millis(100);

enum News {
    /// None: there will be no more.
    Sound(Option<Tag>),
    /// From the maker with that number.
    Picture(u64, Option<Made>),
}

/// What a video of a quality says of itself before the first picture. It never changes for the same quality, and the platforms want it
/// to stay the same also when somebody else makes the pictures: a computer, or the program of before an update, 1.x too.
static HEADINGS: LazyLock<Mutex<HashMap<Quality, Tag>>> = LazyLock::new(Mutex::default);

fn heading(q: Quality) -> Result<Tag, String> {
    if let Some(t) = HEADINGS.lock().unwrap().get(&q) {
        return Ok(t.clone());
    }
    let t = still(&q, &Frame::new(q.size.w, q.size.h), 1)?.swap_remove(0).moved(0);
    HEADINGS.lock().unwrap().insert(q, t.clone());
    Ok(t)
}

/// Why a video stops.
pub enum Fault {
    /// There is no computer to make a video that this server cannot make.
    Away,
    Broken(String),
}

impl From<String> for Fault {
    fn from(why: String) -> Fault {
        Fault::Broken(why)
    }
}

/// Makes the video, until nobody wants it any more or something goes wrong.
pub fn encode(x: &Arc<Encoder>, ticks: &mut Receiver<(Tick, Pcm)>, until: Instant) -> Result<(), Fault> {
    let apart = x.q.codec != Codec::H264 || x.shared.expects() || x.shared.helper().is_some();
    x.apart.store(apart, Relaxed);
    x.begin();
    let (to, news) = sync_channel(4096);
    let (stop, said) = (Stop::default(), Said::default());
    let mut c = aac::program(RATE, x.q.audio, x.q.rate() as usize);
    gentle(&mut c, 5);
    let mut pipes = stop.start(&mut c, &said).map_err(|e| format!("{}: {e}", aac::PROGRAM))?;
    let mut input = pipes.input.take().unwrap();
    let mut frames = BufReader::new(pipes.output.take().unwrap());
    let (tell, rate) = (to.clone(), x.q.rate() as i64);
    thread("video-sound", move || {
        for i in 0.. {
            let Ok(f) = aac::frame(&mut frames) else { break };
            let at = LEAD + (i * 1024 - aac::DELAY) * 1000 / rate;
            if at >= 0 && tell.send(News::Sound(Some(tag(SOUND, at, &[&[0xaf, 1], &f[7..]].concat())))).is_err() {
                return;
            }
        }
        let _ = tell.send(News::Sound(None));
    });
    let (trail, over) = (Arc::new(Trail::default()), AtomicBool::new(false));
    let end = std::thread::scope(|s| {
        let (moments, seen, ended) = (&mut *ticks, &trail, &over);
        s.spawn(move || {
            while !ended.load(Relaxed) {
                match moments.recv_timeout(Duration::from_millis(200)) {
                    Ok((t, pcm)) => {
                        seen.add(t);
                        let bytes: Vec<u8> = pcm.iter().flatten().flat_map(|v| v.to_le_bytes()).collect();
                        if input.write_all(&bytes).is_err() {
                            return;
                        }
                        x.remember(pcm);
                    }
                    Err(RecvTimeoutError::Timeout) => {}
                    Err(RecvTimeoutError::Disconnected) => return,
                }
            }
        });
        let end = Mix::new(x, trail.clone(), to, apart, until).run(&news);
        over.store(true, Relaxed);
        trail.end();
        stop.stop();
        end
    });
    let _ = stop.wait();
    end
}

/// Who makes the pictures: this server or a computer.
struct Maker {
    n: u64,
    far: Option<Arc<Far>>,
    stop: Stop,
    setup: Vec<u8>,
    since: Instant,
    last: Option<Instant>, // when its last picture came
    whole: usize,          // complete pictures received
}

impl Maker {
    fn late(&self) -> bool {
        self.last.map_or(self.since.elapsed() > OPENING, |l| l.elapsed() > PATIENCE)
    }

    fn name(&self) -> &str {
        self.far.as_ref().map_or("", |f| &f.hello.name)
    }
}

impl Drop for Maker {
    fn drop(&mut self) {
        self.stop.stop();
    }
}

/// Puts sound and pictures together, and decides who makes the pictures.
struct Mix<'a> {
    until: Instant, // then it is too old
    x: &'a Arc<Encoder>,
    trail: Arc<Trail>,
    to: SyncSender<News>,
    apart: bool,
    told: bool, // how to read the video
    makers: u64,
    now: Option<Maker>,
    next: Option<Maker>,    // the computer, while it gets in step
    last: i64,              // the number of the last picture that left
    waiting: VecDeque<Tag>, // sound of pictures that are not here yet
    turn: Option<i64>,      // from this picture on the computer takes over
    held: Vec<(i64, Tag)>,  // pictures of now from the turn on, in case the computer lets us down
    ahead: Vec<(i64, Tag)>, // pictures of next from the turn on
    since: Instant,         // when everything before the turn had left
    again: Instant,         // not before this the computer is asked again
    left: Option<Arc<Far>>, // the one that went away
    falls: u32,             // how many times one did
    empty: Option<Instant>, // since when nobody receives
    over: bool,             // nobody can go on
}

impl<'a> Mix<'a> {
    fn new(x: &'a Arc<Encoder>, trail: Arc<Trail>, to: SyncSender<News>, apart: bool, until: Instant) -> Mix<'a> {
        let now = Instant::now();
        Mix {
            until,
            x,
            trail,
            to,
            apart,
            told: false,
            makers: 0,
            now: None,
            next: None,
            last: -1,
            waiting: VecDeque::new(),
            turn: None,
            held: vec![],
            ahead: vec![],
            since: now,
            again: now,
            left: None,
            falls: 0,
            empty: None,
            over: false,
        }
    }

    /// Whether this server could make it.
    fn plain(&self) -> bool {
        self.x.q.codec == Codec::H264
    }

    /// Says how to read the video. In a newer codec the pictures tell it by themselves: it comes from who makes them.
    fn tell(&mut self, picture: Option<&Tag>) {
        self.told = true;
        let picture = picture.map(|t| t.moved(0));
        [Some(&facts(&self.x.q)), picture.as_ref(), Some(&sound_heading(&self.x.q))].into_iter().flatten().for_each(|t| self.x.share(t));
    }

    fn run(mut self, news: &Receiver<News>) -> Result<(), Fault> {
        let far = self.x.shared.helper().filter(|f| self.apart && f.can_make(&self.x.q));
        if !self.plain() {
            if far.is_none() {
                return Err(Fault::Away);
            }
            self.tell(None);
        } else if self.apart {
            self.tell(Some(&heading(self.x.q)?));
        }
        self.now = Some(match far {
            Some(f) => self.far(f, 0),
            None => self.here(0),
        });
        let mut beat = Instant::now();
        while !self.over {
            match news.recv_timeout(BEAT.saturating_sub(beat.elapsed())) {
                Ok(News::Sound(Some(t))) => {
                    self.waiting.push_back(t);
                    if self.waiting.len() > 1500 {
                        self.waiting.drain(..500); // half a minute: who would want it
                    }
                }
                Ok(News::Sound(None)) => return Err("the sound of the video stopped".to_string().into()),
                Ok(News::Picture(n, p)) if self.now.as_ref().is_some_and(|m| m.n == n) => match p {
                    Some(p) => self.take(p),
                    None if self.now.as_ref().unwrap().far.is_none() => return Err("the pictures of the video stopped".to_string().into()),
                    None => self.take_over("it went away"),
                },
                Ok(News::Picture(n, p)) if self.next.as_ref().is_some_and(|m| m.n == n) => match p {
                    Some(p) => self.prepare(p),
                    None => self.give_up("it went away"),
                },
                Ok(_) => {} // of somebody who no longer matters
                Err(_) => {
                    beat = Instant::now();
                    if self.x.over() || self.x.again.load(Relaxed) || beat > self.until || self.dozes() {
                        return Ok(());
                    }
                    self.look();
                }
            }
        }
        Err(Fault::Away)
    }

    /// Whether nobody has been receiving for a few seconds.
    fn dozes(&mut self) -> bool {
        if !self.x.alone() {
            self.empty = None;
            return false;
        }
        self.empty.get_or_insert_with(Instant::now).elapsed() > DOZE && self.x.sleep()
    }

    fn maker(&mut self, far: Option<Arc<Far>>, stop: Stop) -> Maker {
        Maker { n: self.makers, far, stop, setup: vec![], since: Instant::now(), last: None, whole: 0 }
    }

    /// Makes the pictures on this server.
    fn here(&mut self, first: i64) -> Maker {
        self.makers += 1;
        // Where a computer may help, the pictures that are the same as the one before cost nothing.
        let q = Quality { steady: self.x.q.steady && !self.apart, ..self.x.q };
        let light = self.apart && q.size.w * q.size.h > 1920 * 1080;
        let (moments, ticks) = sync_channel(FPS as usize);
        let (stop, trail) = (Stop::default(), self.trail.clone());
        let it = stop.clone();
        thread("video-follow", move || trail.follow(q.step(first), &it, |t| moments.send(t).is_ok()));
        let (n, to, it) = (self.makers, self.to.clone(), stop.clone());
        thread("video-make", move || {
            let said = Said::default();
            let end = make(q, SOFTWARE, light, first, ticks, &it, &said, |p| to.send(News::Picture(n, Some(p))).is_ok());
            if !it.stopped() {
                tracing::error!("the pictures of a video stopped: {end:?} {}", said.text());
            }
            let _ = to.send(News::Picture(n, None));
        });
        self.maker(None, stop)
    }

    /// Asks a computer for them.
    fn far(&mut self, f: Arc<Far>, from: i64) -> Maker {
        self.makers += 1;
        let (n, to) = (self.makers, self.to.clone());
        // With nobody taking them they are thrown away: whoever decides sees that they do not arrive.
        let stop = f.makes(self.x.q, self.trail.clone(), from, false, Box::new(move |p| drop(to.try_send(News::Picture(n, p)))));
        self.maker(Some(f), stop)
    }

    /// The number of the picture that should be ready at about now.
    fn due(&self) -> i64 {
        self.x.q.picture_at(self.trail.next())
    }

    /// Handles a picture of who is making them.
    fn take(&mut self, p: Made) {
        let now = self.now.as_mut().unwrap();
        let (n, t) = match p {
            Made::Setup(t) if t.codec() == Some(Codec::H264) => {
                now.setup = inside(&t);
                if !self.told {
                    self.tell(Some(&t));
                }
                return;
            }
            Made::Setup(t) => return self.x.share(&t.moved(0)),
            Made::Picture(n, t) => (n, t),
        };
        now.last = Some(Instant::now());
        if self.turn.is_some_and(|turn| n >= turn) {
            if self.held.is_empty() {
                self.since = Instant::now();
            }
            self.held.push((n, t));
            return;
        }
        self.leave(n, &t);
        self.cross();
    }

    /// Hands a picture to who receives the video, after the sound that goes before it.
    fn leave(&mut self, n: i64, t: &Tag) {
        if n <= self.last {
            return;
        }
        let at = LEAD + n * 1000 / self.x.q.fps();
        while let Some(s) = self.waiting.pop_front_if(|s| s.at() <= at) {
            self.x.share(&s);
        }
        self.x.share(&dressed(t, at, &self.now.as_ref().unwrap().setup));
        self.last = n;
    }

    /// Handles a picture of the computer before its turn has come.
    fn prepare(&mut self, p: Made) {
        let (due, fps, gop) = (self.due(), self.x.q.fps(), self.x.q.gop());
        let k = self.next.as_mut().unwrap();
        let (n, t) = match p {
            Made::Setup(t) => return k.setup = inside(&t),
            Made::Picture(n, t) => (n, t),
        };
        k.last = Some(Instant::now());
        let turn = match self.turn {
            Some(turn) => turn,
            None => {
                if !t.whole() {
                    return;
                }
                k.whole += 1;
                if k.whole < 2 || due - n > 2 * fps {
                    return;
                }
                // In step: from here on, or from the first of its complete pictures that has not left yet.
                *self.turn.insert(if n > self.last { n } else { n + ((self.last - n) / gop + 1) * gop })
            }
        };
        if n < turn {
            return;
        }
        if n == turn && !t.whole() {
            return self.give_up("its pictures are not in order");
        }
        self.ahead.push((n, t));
        self.cross();
    }

    /// Gives the turn to the computer, once everything before it has left and its first picture is here.
    fn cross(&mut self) {
        if self.ahead.is_empty() || self.turn.is_none_or(|t| self.last < t - 1) {
            return;
        }
        self.now = self.next.take();
        (self.turn, self.held) = (None, vec![]);
        for (n, t) in std::mem::take(&mut self.ahead) {
            self.leave(n, &t);
        }
        let now = self.now.as_ref().unwrap();
        *self.x.by.lock().unwrap() = now.far.clone();
        tracing::info!("the computer {} makes the video of {} lines now", now.name(), self.x.q.size.h);
    }

    /// Goes on without the computer, for a while.
    fn give_up(&mut self, why: &str) {
        let Some(k) = self.next.take() else { return };
        tracing::warn!("the computer {} does not make the video: {why}", k.name());
        self.left = k.far.clone();
        self.rest();
        (self.ahead, self.turn) = (vec![], None);
        for (n, t) in std::mem::take(&mut self.held) {
            self.leave(n, &t);
        }
    }

    /// Leaves the computer alone for a while, longer every time.
    fn rest(&mut self) {
        if self.left.as_ref().is_some_and(|f| f.dismissed()) {
            return; // not its fault
        }
        self.falls += 1;
        self.again = Instant::now() + self.falls.min(6) * RETRY;
    }

    /// Makes the pictures here, from the one after the last that left.
    fn take_over(&mut self, why: &str) {
        let old = self.now.take().unwrap();
        if !self.plain() {
            // This server cannot: who receives it goes on with another one, see `Choice::lost`.
            tracing::warn!("the computer {} does not make the video in {} any more: {why}", old.name(), self.x.q.codec.name());
            self.over = true;
            return;
        }
        tracing::warn!("the server makes the video in place of the computer {}: {why}", old.name());
        self.left = old.far.clone();
        drop(old);
        let mut first = self.last + 1;
        let (next, from) = (self.trail.next(), self.x.q.step(first));
        if next - from > 6 * FPS || from < self.trail.oldest() {
            first = self.x.q.picture_at((next - FPS).max(0)); // too much to catch up with
        }
        self.now = Some(self.here(first));
        self.rest();
        *self.x.by.lock().unwrap() = None;
    }

    /// Checks that nobody is late.
    fn look(&mut self) {
        let now = self.now.as_ref().unwrap();
        if now.far.is_some() {
            let old = now.since.elapsed();
            if now.late() {
                self.take_over("no pictures arrive");
            } else if self.last >= 0 && self.due() - self.last > BEHIND * self.x.q.fps() && old > 2 * OPENING {
                self.take_over("it cannot keep up");
            } else if self.last >= 0 {
                let mut by = self.x.by.lock().unwrap();
                if by.is_none() {
                    *by = now.far.clone();
                }
                if old > Duration::from_secs(600) {
                    self.falls = 0;
                }
            }
            return;
        }
        if let Some(next) = &self.next {
            if next.late() || !self.held.is_empty() && self.since.elapsed() > Duration::from_secs(2) {
                self.give_up("no pictures arrive");
            } else if self.turn.is_none() && next.since.elapsed() > 2 * OPENING {
                self.give_up("it cannot keep up");
            }
        } else if self.last >= 0
            && let Some(f) = self.x.shared.helper().filter(|f| self.apart && f.fits(&self.x.q))
        {
            // It is another one, or it just came back.
            let new = self.falls < 4 && self.left.as_ref().is_none_or(|l| !Arc::ptr_eq(l, &f));
            if new || Instant::now() > self.again {
                let from = self.trail.next();
                self.next = Some(self.far(f, from));
            }
        }
    }
}
