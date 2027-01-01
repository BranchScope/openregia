//! Holds the lives.

use super::platform::{News, Platform, connect};
use super::{BYE, CARD, Event, ORDER, Order, PIECE, START, receive};
use crate::pieces::tag;
use base::Time;
use base::flv::{self, Codec, FACTS, PICTURE, SOUND, Tag};
use bytes::Bytes;
use film::program::thread;
use porter::Porter;
use std::collections::HashMap;
use std::io::{BufReader, Write};
use std::net::Shutdown;
use std::os::unix::net::{UnixListener, UnixStream};
use std::sync::atomic::{AtomicU64, Ordering::Relaxed};
use std::sync::mpsc::{Receiver, RecvTimeoutError, Sender, SyncSender, channel, sync_channel};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

const QUIET: Duration = Duration::from_secs(3); // without news from OpenRegia for this long, the card goes on air
const CLAIMED: Duration = Duration::from_secs(90); // how long OpenRegia has to ask for its lives, once it is back
const BEAT: Duration = Duration::from_millis(15);

type Open = Arc<dyn Fn(&str, Codec, Sender<News>) -> std::io::Result<Box<dyn Platform>> + Send + Sync>;

pub struct Server(Arc<Lives>);

struct Lives {
    lines: Mutex<HashMap<String, Handle>>,
    count: AtomicU64,
    open: Open,
    /// Who looks after the listeners: only in the separate program.
    porter: Option<Arc<Porter>>,
}

/// How to reach the thread of a line.
#[derive(Clone)]
struct Handle {
    n: u64,
    order: Order,
    to: SyncSender<Message>,
    /// Empty, until the line is gone.
    gone: Arc<Mutex<()>>,
}

enum Message {
    Attach(Source),
    Claim,
    Quit,
    /// From the source with that number.
    Piece(u64, u8, Bytes),
    /// It went away without a word.
    Lost(u64),
}

/// A connection from OpenRegia.
struct Source {
    n: u64,
    conn: UnixStream,
}

impl Source {
    fn tell(&mut self, e: &Event) {
        let mut b = serde_json::to_vec(e).unwrap_or_default();
        b.push(b'\n');
        let _ = self.conn.write_all(&b);
    }
}

impl Default for Server {
    fn default() -> Self {
        Server::with(Arc::new(connect), None)
    }
}

impl Server {
    /// The one that looks after the listeners too.
    pub fn with_porter(p: Arc<Porter>) -> Server {
        Server::with(Arc::new(connect), Some(p))
    }

    fn with(open: Open, porter: Option<Arc<Porter>>) -> Server {
        Server(Arc::new(Lives { lines: Mutex::default(), count: AtomicU64::new(1), open, porter }))
    }

    /// Answers OpenRegia, for ever.
    pub fn serve(&self, at: &UnixListener) -> std::io::Result<()> {
        loop {
            let (c, _) = at.accept()?;
            let s = Server(self.0.clone());
            thread("carry", move || s.handle(c));
        }
    }

    /// Says goodbye to every platform.
    pub fn close(&self) {
        let all: Vec<Handle> = self.0.lines.lock().unwrap().values().cloned().collect();
        all.iter().for_each(|l| drop(l.to.send(Message::Quit)));
        all.iter().for_each(|l| drop(l.gone.lock()));
    }

    pub(super) fn handle(&self, conn: UnixStream) {
        let Ok(c) = conn.try_clone() else { return };
        let _ = c.set_write_timeout(Some(Duration::from_secs(2)));
        let mut r = BufReader::with_capacity(1 << 16, conn);
        let Ok((kind, b)) = receive(&mut r) else { return };
        match (kind, &self.0.porter) {
            (ORDER, _) => {}
            (porter::STOCK_IN, Some(p)) => return p.take_in(&c, &mut r),
            (porter::STOCK_OUT, Some(p)) => return p.give_out(&c),
            _ => return,
        }
        let Ok(o) = serde_json::from_slice::<Order>(&b) else { return };
        if o.id.is_empty() {
            // OpenRegia started again.
            for l in self.0.lines.lock().unwrap().values() {
                let _ = l.to.try_send(Message::Claim);
            }
            return;
        }
        let n = self.0.count.fetch_add(1, Relaxed);
        let to = self.0.clone().give(&o, Source { n, conn: c });
        loop {
            let m = match receive(&mut r) {
                Ok((kind, b)) => Message::Piece(n, kind, b.into()),
                Err(_) => {
                    let _ = to.send(Message::Lost(n));
                    return;
                }
            };
            if to.send(m).is_err() {
                return;
            }
        }
    }
}

impl Lives {
    /// Hands the connection to the line of that live, or starts one. The live that was there before may have to say goodbye first.
    fn give(self: Arc<Self>, o: &Order, mut c: Source) -> SyncSender<Message> {
        loop {
            let mut lines = self.lines.lock().unwrap();
            let l = lines.entry(o.id.clone()).or_insert_with(|| self.start(o)).clone();
            drop(lines);
            if l.order.to == o.to && l.order.rate == o.rate {
                match l.to.send(Message::Attach(c)) {
                    Ok(()) => return l.to,
                    Err(e) => {
                        let Message::Attach(back) = e.0 else { unreachable!() };
                        c = back;
                    }
                }
            } else {
                let _ = l.to.send(Message::Quit);
            }
            drop(l.gone.lock());
            self.forget(&o.id, l.n);
        }
    }

    fn start(self: &Arc<Self>, o: &Order) -> Handle {
        let (to, from) = sync_channel(64);
        let gone = Arc::new(Mutex::new(()));
        let h = Handle { n: self.count.fetch_add(1, Relaxed), order: o.clone(), to, gone: gone.clone() };
        let (ready, begun) = channel();
        let (s, o, n) = (self.clone(), o.clone(), h.n);
        thread("carry-line", move || {
            let _here = gone.lock();
            let _ = ready.send(());
            Line::new(o.clone(), s.open.clone(), s.porter.clone()).run(from);
            s.forget(&o.id, n);
        });
        let _ = begun.recv();
        h
    }

    fn forget(&self, id: &str, n: u64) {
        let mut l = self.lines.lock().unwrap();
        if l.get(id).is_some_and(|l| l.n == n) {
            l.remove(id);
        }
    }
}

/// The card: a couple of seconds that repeat, and one piece of silence.
struct Still {
    pictures: Vec<Bytes>,
    silence: Bytes,
}

impl Still {
    fn read(b: Bytes) -> Option<Still> {
        let (mut pictures, mut silence) = (vec![], None);
        for t in flv::split(b) {
            let content = || t.0.slice(11..t.0.len() - 4);
            if t.setup() {
                continue;
            }
            if t.kind() == PICTURE && (!pictures.is_empty() || t.whole()) {
                pictures.push(content());
            } else if t.kind() == SOUND {
                silence = Some(content()); // the last one: the first ones may still carry the noise of the start
            }
        }
        Some(Still { pictures, silence: silence? }).filter(|s| !s.pictures.is_empty())
    }
}

/// One live.
struct Line {
    order: Order,
    open: Open,
    porter: Option<Arc<Porter>>,
    news: (Sender<News>, Receiver<News>),
    out: Option<Box<dyn Platform>>,
    codec: Option<Codec>,
    heads: [Option<Bytes>; 2], // how to read the pictures and the sound
    src: Option<Source>,
    ready: bool, // the source said how to read its video
    on: bool,    // what it sends is on air
    pace: Pace,
    still: Option<Still>,
    since: Option<Time>, // on air
    began: Instant,      // the moment zero of what the platform receives
    shift: i64,          // from the time of the source to that of the platform
    last: i64,           // the last picture sent, and the last piece of sound
    last_sound: i64,
    lag: f64,      // how late a picture leaves, usually: the time of the platform must neither slow down nor run
    fed: Instant,  // the last piece from the source that went on air
    resting: bool, // the card is on air
    drawn: i64,    // how many of its pictures were sent, from which moment
    from: i64,
    hushed: i64, // the same for the silence
    hush: i64,
    voice: std::vec::IntoIter<Vec<u8>>, // the sound of the station, in the place of the silence: what is still to be sent
    until: Option<Instant>,
}

enum End {
    /// With what must be told.
    Say(String),
    /// The platform has already gone.
    Gone(String),
    /// It says goodbye, and that is what must be told.
    Bye,
}

impl Line {
    fn new(order: Order, open: Open, porter: Option<Arc<Porter>>) -> Line {
        let now = Instant::now();
        Line {
            order,
            open,
            porter,
            news: channel(),
            out: None,
            codec: None,
            heads: [None, None],
            src: None,
            ready: false,
            on: false,
            pace: Pace::default(),
            still: None,
            since: None,
            began: now,
            shift: 0,
            last: 0,
            last_sound: 0,
            lag: 0.0,
            fed: now,
            resting: false,
            drawn: 0,
            from: 0,
            hushed: 0,
            hush: 0,
            voice: vec![].into_iter(),
            until: None,
        }
    }

    fn fps(&self) -> i64 {
        if self.order.fps > 0 { self.order.fps } else { 30 }
    }

    fn step(&self) -> i64 {
        1000 / self.fps()
    }

    fn picture(&self, n: i64) -> i64 {
        n * 1000 / self.fps()
    }

    fn rate(&self) -> i64 {
        if self.order.rate > 0 { self.order.rate } else { 48000 }
    }

    fn sound(&self, n: i64) -> i64 {
        n * 1024 * 1000 / self.rate()
    }

    fn now(&self) -> i64 {
        self.began.elapsed().as_millis() as i64
    }

    fn run(&mut self, from: Receiver<Message>) {
        let mut beat = Instant::now();
        let end = loop {
            let m = match from.recv_timeout(BEAT.saturating_sub(beat.elapsed())) {
                Ok(m) => Some(m),
                Err(RecvTimeoutError::Timeout) => None,
                Err(RecvTimeoutError::Disconnected) => break End::Bye,
            };
            if let Some(m) = m
                && let Err(end) = self.handle(m)
            {
                break end;
            }
            if beat.elapsed() >= BEAT {
                beat = Instant::now();
                if let Err(end) = self.beat() {
                    break end;
                }
            }
        };
        let said = match end {
            End::Say(why) => {
                self.goodbye();
                why
            }
            End::Gone(why) => why,
            End::Bye => self.goodbye(),
        };
        if let Some(mut s) = self.src.take() {
            s.tell(&Event { closed: true, said, ..Default::default() });
            let _ = s.conn.shutdown(Shutdown::Both);
        }
    }

    fn goodbye(&mut self) -> String {
        self.out.as_mut().map_or(String::new(), |o| o.close(Duration::from_secs(4)))
    }

    fn handle(&mut self, m: Message) -> Result<(), End> {
        match m {
            Message::Quit => return Err(End::Bye),
            Message::Attach(mut c) => {
                c.tell(&Event { here: true, codec: self.codec, on_air: self.since.is_some(), since: self.since, ..Default::default() });
                if let Some(old) = self.src.replace(c) {
                    let _ = old.conn.shutdown(Shutdown::Both);
                }
                (self.ready, self.on, self.fed, self.until) = (false, false, Instant::now(), None);
            }
            Message::Claim => {
                if self.src.is_none() {
                    let most = Instant::now() + CLAIMED;
                    self.until = Some(self.until.map_or(most, |u| u.min(most)));
                }
            }
            Message::Piece(n, kind, b) if self.src.as_ref().is_some_and(|s| s.n == n) => {
                if kind == BYE {
                    return Err(End::Bye);
                }
                return self.take(kind, b);
            }
            Message::Lost(n) if self.src.as_ref().is_some_and(|s| s.n == n) => {
                // It is coming back.
                self.src = None;
                if self.out.is_none() || self.still.is_none() || self.rest().is_err() {
                    return Err(End::Bye);
                }
                self.until = Some(Instant::now() + Duration::from_secs(self.order.hold.max(0) as u64));
                tracing::info!("OpenRegia is away: the card is on air in {}", self.order.id);
            }
            _ => {} // of a source that was let go
        }
        Ok(())
    }

    fn beat(&mut self) -> Result<(), End> {
        for n in self.news.1.try_iter().collect::<Vec<_>>() {
            match n {
                News::OnAir => {
                    let since = *self.since.get_or_insert_with(Time::now);
                    if let Some(s) = &mut self.src {
                        s.tell(&Event { on_air: true, since: Some(since), ..Default::default() });
                    }
                }
                News::Ended(why) => return Err(End::Gone(why)),
            }
        }
        if self.out.is_none() {
            return if self.src.is_none() { Err(End::Bye) } else { Ok(()) };
        }
        if self.until.is_some_and(|u| Instant::now() > u) {
            tracing::info!("OpenRegia did not come back: {} ends", self.order.id);
            return Err(End::Bye);
        }
        if self.resting {
            return self.show();
        }
        if self.still.is_some() && self.fed.elapsed() > QUIET {
            (self.on, self.pace) = (false, Pace::default()); // when it is back it will first run after the lost time
            return self.rest();
        }
        Ok(())
    }

    fn write(&mut self, b: Bytes) -> Result<(), End> {
        if self.out.as_mut().is_some_and(|o| o.write(b)) { Ok(()) } else { Err(End::Say("too slow".into())) }
    }

    /// Puts on air what comes from OpenRegia.
    fn take(&mut self, kind: u8, b: Bytes) -> Result<(), End> {
        match kind {
            CARD => {
                if let Some(s) = Still::read(b) {
                    self.still = Some(s);
                }
            }
            START => {
                let mut tags = flv::split(b);
                let Some(first) = tags.pop().filter(|t| t.whole()) else { return Ok(()) };
                let head = |kind| tags.iter().rfind(|t| t.kind() == kind).map(|t| Bytes::copy_from_slice(t.content()));
                let heads = [head(PICTURE), head(SOUND)];
                if self.out.is_none() {
                    let codec = first.codec().unwrap_or_default();
                    match (self.open)(&self.order.to, codec, self.news.0.clone()) {
                        Ok(o) => (self.out, self.codec) = (Some(o), Some(codec)),
                        Err(e) => return Err(End::Say(e.to_string())),
                    }
                    (self.heads, self.began, self.last, self.last_sound) = (heads, Instant::now(), -self.step(), -1);
                    let mut b = flv::OPENING.to_vec();
                    tags.iter().filter(|t| matches!(t.kind(), FACTS | PICTURE | SOUND)).for_each(|t| b.extend_from_slice(&t.moved(0).0));
                    self.write(b.into())?;
                } else if heads != self.heads {
                    return Err(End::Say(String::new())); // another kind of video: the platform has to start over
                }
                (self.ready, self.on, self.pace) = (true, self.last < 0, Pace::default());
                if self.on {
                    return self.join(&first);
                }
            }
            PIECE => {
                let t = Tag(b);
                if t.0.len() < 16 || !self.ready || t.setup() {
                    return Ok(());
                }
                if self.on {
                    return self.pass(&t);
                }
                if t.kind() == PICTURE && self.pace.steady(self.now() - t.at()) && t.whole() {
                    return self.join(&t);
                }
            }
            _ => {}
        }
        Ok(())
    }

    /// Starts from a complete picture, where the platform would expect it now.
    fn join(&mut self, t: &Tag) -> Result<(), End> {
        self.shift = (self.last + self.step()).max(self.now() - self.lag as i64) - t.at();
        (self.on, self.resting) = (true, false);
        self.pass(t)
    }

    fn pass(&mut self, t: &Tag) -> Result<(), End> {
        self.fed = Instant::now();
        let at = t.at() + self.shift;
        let last = if t.kind() == SOUND { &mut self.last_sound } else { &mut self.last };
        if at <= *last {
            return Ok(());
        }
        *last = at;
        if t.kind() != SOUND {
            self.lag += ((self.now() - at) as f64 - self.lag) / 60.0;
        }
        self.write(t.moved(at).0)
    }

    /// Puts the card on air, from the next picture on.
    fn rest(&mut self) -> Result<(), End> {
        self.resting = true;
        self.from = (self.last + self.step()).max(self.now() - self.lag as i64);
        self.hush = (self.last_sound + self.sound(1)).max(self.from);
        (self.drawn, self.hushed) = (0, 0);
        if let Some(p) = &self.porter {
            let ago = (self.now() - self.hush - self.lag as i64) as f64 / 1000.0;
            self.voice = p.voice(&self.order.id, self.rate(), Time::now().plus(-ago)).into_iter();
        }
        self.show()
    }

    /// Sends the pictures of the card, and the silence, that are due by now.
    fn show(&mut self) -> Result<(), End> {
        let now = self.now() - self.lag as i64;
        let Some(s) = self.still.take() else { return Ok(()) };
        let mut send = || {
            loop {
                let at = self.from + self.picture(self.drawn);
                if at > now {
                    break;
                }
                self.write(tag(PICTURE, at, &s.pictures[self.drawn as usize % s.pictures.len()]).0)?;
                self.last = at;
                self.drawn += 1;
            }
            loop {
                let at = self.hush + self.sound(self.hushed);
                if at > now {
                    return Ok(());
                }
                let said = self.voice.next();
                self.write(tag(SOUND, at, said.as_deref().unwrap_or(&s.silence)).0)?;
                self.last_sound = at;
                self.hushed += 1;
            }
        };
        let done = send();
        self.still = Some(s);
        done
    }
}

/// Tells when a video that has just started comes at its own speed. At first it runs, to make up for the time it took to start:
/// joining it then would push the live further and further from the moment it shows.
#[derive(Default)]
struct Pace(Option<(i64, Instant)>);

impl Pace {
    fn steady(&mut self, late: i64) -> bool {
        match self.0 {
            Some((low, since)) if late >= low - 50 => since.elapsed() > Duration::from_secs(1),
            _ => {
                self.0 = Some((late, Instant::now()));
                false
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::super::{Line as Way, hello_at};
    use super::*;
    use std::path::{Path, PathBuf};
    use std::process::Command;

    /// A platform that writes down what it receives, and when.
    #[derive(Default)]
    struct Paper {
        b: Vec<u8>,
        at: Vec<Instant>,
        bye: bool,
        news: Option<Sender<News>>,
    }

    struct Hand(Arc<Mutex<Paper>>);

    impl Platform for Hand {
        fn write(&mut self, b: Bytes) -> bool {
            let mut p = self.0.lock().unwrap();
            if p.b.is_empty() {
                p.news.as_ref().unwrap().send(News::OnAir).unwrap();
            } else {
                p.at.push(Instant::now());
            }
            p.b.extend_from_slice(&b);
            true
        }

        fn close(&mut self, _: Duration) -> String {
            self.0.lock().unwrap().bye = true;
            String::new()
        }
    }

    struct City {
        seen: Arc<Mutex<Vec<Arc<Mutex<Paper>>>>>,
        at: PathBuf,
        dir: tempfile::TempDir,
    }

    impl City {
        fn new() -> City {
            City::with(None)
        }

        fn with(porter: Option<Arc<Porter>>) -> City {
            let dir = tempfile::tempdir().unwrap();
            let at = dir.path().join("s");
            let l = UnixListener::bind(&at).unwrap();
            let seen: Arc<Mutex<Vec<Arc<Mutex<Paper>>>>> = Arc::default();
            let s = seen.clone();
            let server = Server::with(
                Arc::new(move |_, _, news| {
                    let p = Arc::new(Mutex::new(Paper { news: Some(news), ..Default::default() }));
                    s.lock().unwrap().push(p.clone());
                    Ok(Box::new(Hand(p)) as Box<dyn Platform>)
                }),
                porter,
            );
            std::thread::spawn(move || server.serve(&l));
            City { seen, at, dir }
        }

        fn film(&self, picture: &str, size: &str, seconds: &str) -> Vec<Tag> {
            film(self.dir.path(), picture, size, seconds)
        }

        fn visits(&self) -> usize {
            self.seen.lock().unwrap().len()
        }

        fn gone(&self, i: usize) -> bool {
            self.seen.lock().unwrap()[i].lock().unwrap().bye
        }

        fn begin(&self, o: &Order, f: &[Tag], card: Option<&[u8]>) -> Arc<Way> {
            let l = Arc::new(Way::open_at(&self.at, o).unwrap());
            let (it, f) = (l.clone(), f.to_vec());
            std::thread::spawn(move || play(&it, &f, 0));
            sleep(500);
            if let Some(c) = card {
                let _ = l.card(c); // it may be closed already
            }
            sleep(1500);
            l
        }
    }

    fn sleep(ms: u64) {
        std::thread::sleep(Duration::from_millis(ms));
    }

    fn film(dir: &Path, picture: &str, size: &str, seconds: &str) -> Vec<Tag> {
        let to = dir.join("film.flv");
        let from = format!("{picture}s={size}:r=30");
        let mut c = Command::new("ffmpeg");
        c.args(["-v", "error", "-y", "-f", "lavfi", "-i", &from, "-f", "lavfi", "-i", "sine=r=48000", "-t", seconds, "-c:v", "libx264"]);
        c.args("-preset superfast -pix_fmt yuv420p -g 30 -sc_threshold 0 -bf 0 -c:a aac -flvflags no_duration_filesize -f flv".split(' '));
        assert!(c.arg(&to).status().unwrap().success());
        flv::split(std::fs::read(to).unwrap().split_off(flv::OPENING.len()).into())
    }

    /// Sends a film as OpenRegia does: the first second runs, as after every start. It stops for `stall` milliseconds after five
    /// seconds, and ends when the line does.
    fn play(l: &Way, tags: &[Tag], stall: u64) {
        let (from, mut heads, mut started, mut stalled) = (Instant::now(), vec![], false, stall == 0);
        for t in tags {
            if t.setup() {
                heads.extend_from_slice(&t.0);
                continue;
            }
            if t.at() > 5000 && !stalled {
                stalled = true;
                sleep(stall);
            }
            let at = Duration::from_millis((t.at() - 700).max(0) as u64); // the encoder takes that long to start
            std::thread::sleep((from + at).saturating_duration_since(Instant::now()));
            let sent = if !started && t.whole() {
                started = true;
                l.start(&[&heads[..], &t.0].concat())
            } else if started {
                l.piece(&t.0)
            } else {
                Ok(())
            };
            if sent.is_err() {
                return;
            }
        }
    }

    fn raw(tags: &[Tag]) -> Vec<u8> {
        tags.iter().flat_map(|t| t.0.iter().copied()).collect()
    }

    fn order(id: &str, to: &str, hold: i64) -> Order {
        Order { id: id.into(), to: to.into(), hold, fps: 30, rate: 48000 }
    }

    fn closed(l: &Way, within: u64) -> Option<String> {
        let end = Instant::now() + Duration::from_millis(within);
        loop {
            match l.events.lock().unwrap().recv_timeout(end.saturating_duration_since(Instant::now())) {
                Ok(e) if e.closed => return Some(e.said),
                Ok(_) => {}
                Err(RecvTimeoutError::Disconnected) => return Some(String::new()),
                Err(RecvTimeoutError::Timeout) => return None,
            }
        }
    }

    /// Reads what a platform received: every moment must follow the one before, at the pace of a clock.
    fn look(p: &Paper, dir: &Path) -> usize {
        let mut last: HashMap<u8, i64> = HashMap::new();
        let (mut pictures, mut setups, mut i, mut late) = (0, 0, 0, vec![]);
        for t in flv::split(Bytes::copy_from_slice(&p.b[flv::OPENING.len()..])) {
            if t.setup() {
                setups += 1;
                continue;
            }
            if let Some(was) = last.insert(t.kind(), t.at()) {
                assert!((1..=60).contains(&(t.at() - was)), "kind {}: from {was} to {} ms", t.kind(), t.at());
            }
            if t.kind() == PICTURE && i < p.at.len() {
                pictures += 1;
                if pictures >= 60 {
                    late.push((p.at[i] - p.at[0]).as_millis() as i64 - t.at()); // it has settled
                }
            }
            i += 1;
        }
        let (low, high) = (late.iter().min().unwrap() - late[0], late.iter().max().unwrap() - late[0]);
        println!("{pictures} pictures, {last:?} ms; against the clock: from {low} to {high} ms");
        assert_eq!(setups, 3, "how to read the video is told once");
        assert!(low >= -120 && high <= 150, "the platform sees the time run or slow down");
        let to = dir.join("seen.flv");
        std::fs::write(&to, &p.b).unwrap();
        let o = Command::new("ffmpeg").args(["-v", "warning", "-i"]).arg(to).args(["-f", "null", "-"]).output().unwrap();
        assert!(o.stderr.is_empty(), "a player complains: {}", String::from_utf8_lossy(&o.stderr));
        pictures
    }

    /// An update: OpenRegia goes away for a while and comes back. The platform must see one stream, with the card in between.
    #[test]
    fn an_update() {
        let c = City::new();
        let (live, card) = (c.film("testsrc2=", "320x180", "20"), raw(&c.film("color=c=navy:", "320x180", "2")));
        for round in 0..3 {
            let l = Arc::new(Way::open_at(&c.at, &order("7", "rtmp://x/y", 60)).unwrap());
            assert!(l.apart);
            let (it, f) = (l.clone(), live.clone());
            let playing = std::thread::spawn(move || play(&it, &f, 0));
            sleep(1000);
            l.card(&card).unwrap();
            sleep(5000);
            if round < 2 {
                l.hang_up(Shutdown::Both);
                playing.join().unwrap();
                sleep(4000);
                hello_at(&c.at);
            } else {
                l.bye().unwrap();
                sleep(300);
            }
        }
        assert_eq!(c.visits(), 1, "the platform was called more than once");
        assert!(c.gone(0), "nobody said goodbye");
        let p = c.seen.lock().unwrap()[0].clone();
        let n = look(&p.lock().unwrap(), c.dir.path());
        assert!(n >= 730, "only {n} pictures in 26 seconds");
    }

    /// Little stops are nobody's business; a long one shows the card, then the live goes on.
    /// While the card is on, the music of the station goes on: each piece at its time.
    #[test]
    fn the_music_goes_on() {
        let porter = Arc::new(Porter::default());
        let pieces = (0..2000i32).map(|n| [&[0xaf, 1, 0x77][..], &n.to_be_bytes()].concat()).collect();
        let began = Time::now();
        porter.put(porter::Stock { station: "demo".into(), began, lives: [("7".into(), pieces)].into(), ..Default::default() });
        let c = City::with(Some(porter));
        let (live, card) = (c.film("testsrc2=", "320x180", "8"), raw(&c.film("color=c=navy:", "320x180", "2")));
        let l = c.begin(&order("7", "a", 60), &live, Some(&card));
        let left = began.ago();
        l.hang_up(Shutdown::Both);
        sleep(3000);
        let p = c.seen.lock().unwrap()[0].clone();
        let all = flv::split(Bytes::copy_from_slice(&p.lock().unwrap().b[flv::OPENING.len()..]));
        let said: Vec<i32> =
            all.iter().filter(|t| t.kind() == SOUND && t.0.get(13) == Some(&0x77)).map(|t| i32::from_be_bytes(t.0[14..18].try_into().unwrap())).collect();
        assert!(said.len() > 90 && said.windows(2).all(|w| w[1] == w[0] + 1), "{said:?}");
        let first = said[0] as f64 * 1024.0 / 48000.0;
        assert!((left - 1.5..left + 0.3).contains(&first), "it began from {first:.2} s, and the program left after {left:.2} s");
    }

    #[test]
    fn a_stall() {
        let c = City::new();
        let (live, card) = (c.film("testsrc2=", "320x180", "20"), raw(&c.film("color=c=navy:", "320x180", "2")));
        let l = Way::open_at(&c.at, &order("7", "rtmp://x/y", 60)).unwrap();
        l.card(&card).unwrap();
        play(&l, &live, 6000);
        l.bye().unwrap();
        sleep(300);
        assert_eq!(c.visits(), 1);
        let p = c.seen.lock().unwrap()[0].clone();
        let p = p.lock().unwrap();
        let at: Vec<i64> = flv::split(Bytes::copy_from_slice(&p.b[flv::OPENING.len()..])).iter().filter(|t| t.kind() == PICTURE && !t.setup()).map(|t| t.at()).collect();
        let worst = at.windows(2).map(|w| w[1] - w[0]).max().unwrap();
        let last = *at.last().unwrap();
        assert!(worst <= 3300 && (18500..=20500).contains(&last), "{last} ms in all, the longest step is {worst} ms");
    }

    /// The ways a live ends.
    #[test]
    fn ends() {
        let c = City::new();
        let (live, card) = (c.film("testsrc2=", "320x180", "8"), raw(&c.film("color=c=navy:", "320x180", "2")));
        let other = c.film("testsrc2=", "640x360", "8");
        let card = Some(&card[..]);
        let leave = |l: Arc<Way>| l.hang_up(Shutdown::Both);

        // OpenRegia does not come back.
        leave(c.begin(&order("1", "a", 2), &live, card));
        sleep(1000);
        assert!(!c.gone(0), "it did not wait");
        sleep(1500);
        assert!(c.gone(0), "it waits forever");
        // It goes away before the card is ready: better to say goodbye than to freeze.
        leave(c.begin(&order("2", "a", 60), &live, None));
        sleep(200);
        assert!(c.gone(1), "frozen");
        // It comes back with another address, or another quality: the platform starts over.
        leave(c.begin(&order("3", "a", 60), &live, card));
        let l = c.begin(&order("3", "b", 60), &live, card);
        assert!(c.visits() == 4 && c.gone(2) && !c.gone(3), "another address: {}", c.visits());
        leave(l);
        let l = c.begin(&order("3", "b", 60), &other, card);
        assert!(closed(&l, 1000).is_some() && c.gone(3), "another quality on the same connection");
        // The platform hangs up, and OpenRegia gets to know what it said.
        let l = c.begin(&order("4", "a", 60), &live, card);
        let p = c.seen.lock().unwrap().last().unwrap().clone();
        p.lock().unwrap().news.as_ref().unwrap().send(News::Ended("bad key".into())).unwrap();
        assert_eq!(closed(&l, 1000).as_deref(), Some("bad key"));
        // Two at once with the same name: the last one stays.
        let a = c.begin(&order("5", "a", 60), &live, card);
        let n = c.visits();
        let b = c.begin(&order("5", "a", 60), &live, card);
        assert!(closed(&a, 1000).is_some() && closed(&b, 200).is_none() && c.visits() == n, "two at once");
        b.bye().unwrap();
        assert!(closed(&b, 1000).is_some(), "no answer to the goodbye");
    }

    /// Without the separate program the same work is done here.
    #[test]
    fn alone() {
        let dir = tempfile::tempdir().unwrap();
        let l = Arc::new(Way::open_at(Path::new("/nowhere"), &order("1", "rtmp://127.0.0.1:1/x", 0)).unwrap());
        assert!(!l.apart);
        let (it, f) = (l.clone(), film(dir.path(), "testsrc2=", "320x180", "8"));
        std::thread::spawn(move || play(&it, &f, 0));
        let said = closed(&l, 15000).unwrap_or_default();
        assert!(said.contains("refused"), "nobody said that the platform refused: {said}");
    }
}
