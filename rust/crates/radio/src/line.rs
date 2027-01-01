//! A live show over a line that drops, as from a phone.
//!
//! The browser numbers the pieces of its recording, and keeps each until it is told that it has arrived: after a drop it goes on from the
//! one that is missing, so the sound here has no holes. Listeners are a few seconds behind, and hear nothing of a drop shorter than that.
//! After a longer one the show goes on from now, but what was said in the meantime arrives all the same, and it is in the recording.
//!
//! What arrives is kept as it is, one file for each time the browser started to record: `lines/<id>/<number>.part`. The recording of the
//! show is made from these, at the end.

use crate::engine::Engine;
use crate::leftover::Kind;
use crate::live::{Coming, Live};
use crate::{App, Noted, Result, other, refuse};
use base::note;
use base::time::seconds;
use data::{LiveSession, Streamer};
use serde::{Deserialize, Serialize};
use std::collections::{HashMap, HashSet};
use std::fs::{File, OpenOptions};
use std::io::Write;
use std::path::{Path, PathBuf};
use std::process::Stdio;
use std::sync::{Arc, Mutex};
use std::time::Duration;
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::process::Command;
use tokio::sync::{mpsc, watch};
use tokio::task::AbortHandle;
use tokio::time::{Instant, sleep, sleep_until, timeout};

/// Bytes a second, once decoded: 44100 times a second, two channels, two bytes.
const SECOND: usize = 44100 * 4;
const PIECE: usize = SECOND / 20;
/// Without sound for so long, the music comes back.
const DRY: Duration = Duration::from_millis(1500);
/// Without news for so long, the show is over.
const FORGETS: Duration = Duration::from_secs(600);
/// What is missing can still arrive.
const KEEPS: Duration = Duration::from_secs(48 * 3600);
/// Bytes of one show.
const MOST: u64 = 6 << 30;
/// What a browser may send.
const FORMATS: [&str; 4] = ["-format_whitelist", "matroska,mov,ogg,flv", "-i", "pipe:0"];
const QUIET: [&str; 3] = ["-hide_banner", "-loglevel", "error"];
const RAW: [&str; 7] = ["-vn", "-ac", "2", "-ar", "44100", "-f", "s16le"];

/// One of these shows.
pub struct Line {
    id: String,
    /// Seconds of reserve.
    held: f64,
    e: Arc<Engine>,
    dj: Streamer,
    dir: PathBuf,
    s: Mutex<State>,
    news: watch::Sender<()>,
}

struct State {
    now: Kept,
    part: Option<File>,
    /// This part cannot grow any more.
    full: bool,
    /// Decoded, not on air yet.
    sound: Vec<u8>,
    dec: Option<Arc<Decoder>>,
    /// The one before may still have something to say.
    last: Option<Arc<Decoder>>,
    /// The last sign of life.
    seen: Instant,
    conn: u64,
    after: String,
    airing: bool,
    why: Option<String>,
    live: Option<Arc<Live>>,
    kicked: bool,
    /// Nothing else goes on air.
    ended: bool,
}

/// What a new start of the program has to know.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
struct Kept {
    station: i64,
    dj: i64,
    session: i64,
    /// Pieces, in order.
    have: i64,
    parts: i64,
    /// Of the last part.
    size: i64,
    /// How many they are, when the show is over.
    total: i64,
    /// How many are in the recording.
    saved: i64,
    /// The station records its shows.
    keep: bool,
}

/// What the browser shows.
#[derive(Clone, Debug, Serialize)]
pub struct LineState {
    pub have: i64,
    pub air: bool,
    /// Seconds in reserve.
    pub kept: f64,
    /// Somebody closed the show.
    pub ended: bool,
    /// It cannot be on air.
    #[serde(skip)]
    pub error: Option<String>,
}

/// What happens to a piece.
pub struct Taken {
    pub have: i64,
    /// A new recording is needed: this one cannot be understood from here.
    pub again: bool,
}

pub(crate) type Lines = Mutex<HashMap<String, Arc<Line>>>;

fn is_id(s: &str) -> bool {
    (16..=40).contains(&s.len()) && s.bytes().all(|b| b.is_ascii_lowercase() || b.is_ascii_digit())
}

fn part_name(dir: &Path, n: i64) -> PathBuf {
    dir.join(format!("{n:04}.part"))
}

fn read_note(dir: &Path) -> Option<Kept> {
    serde_json::from_slice(&std::fs::read(dir.join("line.json")).ok()?).ok()
}

/// Writes a piece: all of it, or nothing.
fn keep(part: &mut Option<File>, path: &Path, b: &[u8]) -> Result<()> {
    if part.is_none() {
        *part = Some(OpenOptions::new().create(true).append(true).open(path)?);
    }
    let mut p = part.as_ref().expect("just opened");
    let at = p.metadata()?.len();
    if at > MOST {
        return Err(other("too long"));
    }
    p.write_all(b).inspect_err(|_| drop(p.set_len(at)))?;
    Ok(())
}

/// The shows that have given a sign of life in the last minutes, or that somebody is looking after.
pub(crate) fn open(dir: &Path, busy: impl Fn(&str) -> bool) -> HashSet<i64> {
    let l = std::fs::read_dir(dir).into_iter().flatten().flatten();
    let fresh = |p: &Path| p.metadata().and_then(|m| m.modified()).is_ok_and(|t| t.elapsed().unwrap_or_default() < FORGETS);
    l.filter(|f| busy(&f.file_name().to_string_lossy()) || fresh(&f.path().join("line.json"))).filter_map(|f| Some(read_note(&f.path())?.session)).collect()
}

/// What came after the last note will come again.
fn cut_back(dir: &Path, now: &Kept) {
    if now.parts > 0
        && now.keep
        && let Ok(f) = OpenOptions::new().write(true).open(part_name(dir, now.parts))
    {
        let _ = f.set_len(now.size as u64);
    }
}

impl Engine {
    /// Finds the show that a browser is sending, or begins it. `late`: the show is over, and what is missing from its recording arrives now.
    /// None: it has everything already, or nothing is known of it, and the browser can forget it.
    pub async fn line(self: &Arc<Self>, dj: &Streamer, id: &str, held: f64, late: bool) -> Result<Option<Arc<Line>>> {
        if !is_id(id) {
            refuse!("invalid_upload");
        }
        let mut all = self.app.lines.lock().unwrap();
        if let Some(l) = all.get(id) {
            if l.dj.id != dj.id || l.e.id != self.id {
                refuse!("invalid_upload");
            }
            if late {
                l.leave();
            }
            return Ok(Some(l.clone()));
        }
        let dir = self.app.path("lines").join(id);
        let now = match read_note(&dir) {
            Some(n) => {
                if n.dj != dj.id || n.station != self.id {
                    refuse!("invalid_upload");
                }
                cut_back(&dir, &n);
                n
            }
            None if late => return Ok(None),
            None => {
                std::fs::create_dir_all(&dir).noted("the show will not be recorded");
                Kept { station: self.id, dj: dj.id, keep: self.st().broadcast.record_streams, ..Default::default() }
            }
        };
        if !late {
            // The page was opened again: the show of before is over.
            all.values().filter(|o| o.dj.id == dj.id).for_each(|o| o.leave());
        }
        let l = Arc::new(Line::new(id, held, self.clone(), dj.clone(), dir, now, late));
        all.insert(id.into(), l.clone());
        tokio::spawn(l.clone().watch());
        Ok(Some(l))
    }
}

impl Engine {
    /// Whether a show may come back on air: its browser is still sending it.
    pub(crate) fn show_goes_on(&self, session: i64) -> bool {
        self.app.lines.lock().unwrap().values().any(|l| l.e.id == self.id && l.s.lock().unwrap().now.session == session && !l.is_over())
    }
}

impl Line {
    fn new(id: &str, held: f64, e: Arc<Engine>, dj: Streamer, dir: PathBuf, now: Kept, ended: bool) -> Line {
        let s = State {
            now,
            part: None,
            full: false,
            sound: vec![],
            dec: None,
            last: None,
            seen: Instant::now(),
            conn: 0,
            after: String::new(),
            airing: false,
            why: None,
            live: None,
            kicked: false,
            ended,
        };
        Line { id: id.into(), held: held.clamp(1.0, 20.0), e, dj, dir, s: Mutex::new(s), news: watch::Sender::new(()) }
    }

    fn told(&self) {
        self.news.send_replace(());
    }

    fn save(&self, s: &mut State) {
        if let Some(n) = s.part.as_ref().and_then(|p| p.metadata().ok()) {
            s.now.size = n.len() as i64;
        }
        let tmp = self.dir.join("line.json.tmp");
        if let Ok(b) = serde_json::to_vec(&s.now)
            && std::fs::write(&tmp, b).is_ok()
        {
            let _ = std::fs::rename(&tmp, self.dir.join("line.json"));
        }
    }

    /// A new connection of the browser: its number, and how many pieces are here. Then, whether the browser has to begin a new recording,
    /// because the old one cannot be understood from the middle.
    pub fn join(&self, after: &str) -> (u64, i64, bool) {
        let mut s = self.s.lock().unwrap();
        s.conn += 1;
        (s.seen, s.after) = (Instant::now(), after.into());
        self.told();
        (s.conn, s.now.have, s.dec.is_none() && s.now.have > 0)
    }

    /// A connection is gone.
    pub fn leave_conn(&self, conn: u64) {
        let mut s = self.s.lock().unwrap();
        if s.conn == conn {
            s.seen = Instant::now();
        }
    }

    /// Receives a piece. The ones that are not next in line are not taken.
    pub async fn take(self: &Arc<Self>, conn: u64, n: i64, begins: bool, b: Vec<u8>) -> Result<Taken> {
        let dec = {
            let mut s = self.s.lock().unwrap();
            if s.conn != conn {
                return Err(other("another connection took its place"));
            }
            s.seen = Instant::now();
            if n != s.now.have + 1 {
                return Ok(Taken { have: s.now.have, again: false });
            }
            if begins || s.now.parts == 0 {
                (s.part, s.now.size, s.full) = (None, 0, false);
                s.now.parts += 1;
            }
            if s.now.keep && !s.full {
                let path = part_name(&self.dir, s.now.parts);
                if let Err(e) = keep(&mut s.part, &path, &b) {
                    // The disk is full, perhaps: the show is on air all the same.
                    tracing::error!(station = self.e.id, err = %e, "recording interrupted");
                    s.full = true;
                }
            }
            s.now.have = n;
            if s.ended {
                return Ok(Taken { have: n, again: false }); // only for the recording
            }
            if begins {
                self.decode(&mut s);
            }
            match s.dec.clone() {
                Some(d) => d,
                None => return Ok(Taken { have: n, again: n > 1 && !begins }),
            }
        };
        let good = dec.put(b).await;
        if !good {
            let mut s = self.s.lock().unwrap();
            if s.dec.as_ref().is_some_and(|d| Arc::ptr_eq(d, &dec)) {
                s.dec = None;
            }
        }
        Ok(Taken { have: n, again: !good })
    }

    /// The show is made of these pieces and no more.
    pub fn over(&self, total: i64) {
        let mut s = self.s.lock().unwrap();
        s.now.total = total.max(1);
        self.save(&mut s);
        if s.now.have >= s.now.total
            && let Some(d) = &s.dec
        {
            d.end();
        }
        self.told();
    }

    /// Whether nothing else of it goes on air.
    fn is_over(&self) -> bool {
        let s = self.s.lock().unwrap();
        s.ended || s.now.total > 0 && s.now.have >= s.now.total
    }

    /// Ends a show that nobody is sending anymore. What is missing can still arrive.
    fn leave(&self) {
        let live = {
            let mut s = self.s.lock().unwrap();
            s.ended = true;
            if let Some(d) = &s.dec {
                d.end();
            }
            self.told();
            s.live.clone()
        };
        if let Some(l) = live {
            self.e.close_live(&l);
        }
    }

    /// The show that a break has interrupted. None: it has not begun yet.
    async fn session(&self) -> Option<LiveSession> {
        let id = self.s.lock().unwrap().now.session;
        if id == 0 { None } else { self.e.app.db.get(id).await.noted("a show that goes on").flatten() }
    }

    /// What is told to the browser, which forgets what has arrived: it is on the disk by then.
    pub fn state(&self) -> LineState {
        let mut s = self.s.lock().unwrap();
        self.save(&mut s);
        LineState { have: s.now.have, air: s.live.is_some(), kept: s.sound.len() as f64 / SECOND as f64, ended: s.kicked, error: s.why.clone() }
    }

    fn decode(self: &Arc<Self>, s: &mut State) {
        let before = match s.dec.take() {
            Some(d) => {
                d.end();
                Some(d)
            }
            None => s.last.take(),
        };
        let d = Decoder::start(self.clone(), before);
        (s.dec, s.last) = (Some(d.clone()), Some(d));
    }

    // ------------------------------------------------------------ on air

    /// Puts the show on air for as long as it lasts, with the breaks that the line forces on it. Only the first call does something: the
    /// show does not end with the connection that began it.
    pub async fn air(self: &Arc<Self>, ready: impl Fn(&Arc<Live>) + Send + Sync) {
        {
            let mut s = self.s.lock().unwrap();
            if s.ended || s.airing {
                return;
            }
            s.airing = true;
        }
        while self.enough().await {
            self.back_on_air().await;
            let went = self.once(&ready).await;
            let mut s = self.s.lock().unwrap();
            s.live = None;
            self.told();
            match went {
                Ok(l) if l.closed_by_others() && !l.can_return() && !s.ended => (s.kicked, s.ended) = (true, true),
                Ok(_) => {}
                Err(e) => (s.why, s.ended) = (Some(e.pack()), true),
            }
            if s.ended {
                return;
            }
        }
    }

    /// A station that starts again takes a moment: a show that was on air waits for it.
    async fn back_on_air(&self) {
        for _ in 0..100 {
            let waits = {
                let s = self.s.lock().unwrap();
                s.now.session > 0 && !s.ended
            };
            if !waits || self.e.running() {
                return;
            }
            tokio::time::sleep(Duration::from_millis(200)).await;
        }
    }

    /// Waits for the reserve to be there. False: the show is over.
    async fn enough(&self) -> bool {
        let mut news = self.news.subscribe();
        loop {
            news.borrow_and_update();
            {
                let mut s = self.s.lock().unwrap();
                let long = s.sound.len() as f64 / SECOND as f64;
                let all = s.now.total > 0 && s.now.have >= s.now.total;
                if s.ended {
                    return false;
                }
                if long >= self.held || all && long > 0.2 {
                    return true;
                }
                if all && s.said_all() {
                    s.ended = true;
                    self.told();
                    return false;
                }
            }
            let _ = timeout(Duration::from_secs(1), news.changed()).await;
        }
    }

    async fn once(&self, ready: &(impl Fn(&Arc<Live>) + Send + Sync)) -> Result<Arc<Live>> {
        let (ours, theirs) = std::os::unix::net::UnixStream::pair()?;
        ours.set_nonblocking(true)?;
        let after = self.s.lock().unwrap().after.clone();
        let show = Coming {
            kind: sound::decode::PCM.into(),
            client: note("browser_studio", &[]),
            after,
            socket: theirs.into(),
            head: vec![],
            hello: vec![],
            held: self.held,
            session: self.session().await,
            recorded_elsewhere: true,
        };
        let live = self.e.go_live(&self.dj, show).await?;
        {
            let mut s = self.s.lock().unwrap();
            (s.now.session, s.live) = (live.session, Some(live.clone()));
            self.save(&mut s);
            self.told();
        }
        ready(&live);
        self.feed(tokio::net::UnixStream::from_std(ours)?, &live).await;
        live.ended().await;
        Ok(live)
    }

    /// Gives out the sound at the speed of a clock, a few seconds after it has come.
    async fn feed(&self, mut to: tokio::net::UnixStream, live: &Live) {
        let mut news = self.news.subscribe();
        let over = live.ended();
        tokio::pin!(over);
        let (mut began, mut given) = (Instant::now(), 0usize);
        loop {
            let due = began + seconds(given as f64 / SECOND as f64);
            tokio::select! {
                _ = sleep_until(due) => {}
                _ = &mut over => return,
            }
            let dry = Instant::now() + DRY;
            let piece = loop {
                news.borrow_and_update();
                let done = {
                    let mut s = self.s.lock().unwrap();
                    let most = ((self.held * 1.5 + 2.0) * SECOND as f64) as usize;
                    if s.sound.len() > most {
                        // After a long drop: it goes on from now.
                        let old = s.sound.len() - (self.held * 44100.0) as usize * 4;
                        s.sound.drain(..old / 4 * 4);
                    }
                    let n = (s.sound.len() / 4 * 4).min(PIECE);
                    if n > 0 {
                        break s.sound.drain(..n).collect::<Vec<u8>>();
                    }
                    s.ended |= s.now.total > 0 && s.now.have >= s.now.total && s.said_all();
                    s.ended
                };
                if done || Instant::now() >= dry {
                    return;
                }
                tokio::select! {
                    _ = news.changed() => {}
                    _ = sleep_until(dry) => {}
                    _ = &mut over => return,
                }
            };
            given += piece.len();
            let late = due.elapsed();
            if late > Duration::from_millis(200) {
                began += late; // the clock starts again after a wait
            }
            if to.write_all(&piece).await.is_err() {
                return;
            }
        }
    }

    // ------------------------------------------------------------ the recording

    /// Looks after a show until everything about it is in its place.
    async fn watch(self: Arc<Self>) {
        let whole = loop {
            sleep(Duration::from_secs(1)).await;
            let mut s = self.s.lock().unwrap();
            let whole = s.now.total > 0 && s.now.have >= s.now.total;
            let quiet = s.seen.elapsed();
            if quiet > FORGETS && !s.ended {
                s.ended = true;
                self.told();
            }
            if s.ended && s.live.is_none() && (whole || quiet > Duration::from_secs(30)) {
                (s.part, s.now.size) = (None, s.part.as_ref().and_then(|p| p.metadata().ok()).map_or(s.now.size, |m| m.len() as i64));
                if let Some(d) = &s.dec {
                    d.end();
                }
                self.save(&mut s);
                break whole;
            }
        };
        self.e.app.lines.lock().unwrap().remove(&self.id);
        // The pieces of what could not be saved stay: later somebody tries again.
        if self.finish().await.noted("the recording of a show over a shaky line").is_some() && whole {
            let _ = tokio::fs::remove_dir_all(&self.dir).await;
        }
    }

    /// Makes the recording of the show, with everything that has come.
    async fn finish(&self) -> Result<()> {
        let now = self.s.lock().unwrap().now.clone();
        let app = &self.e.app;
        let Some(show) = self.session().await else { return Ok(()) };
        self.e.keep_show(&show).await; // if the show ended during a break, nobody else did it
        if !now.keep || now.saved >= now.have {
            return Ok(());
        }
        if now.saved > 0 && show.recording_path.is_empty() && !app.waits(show.id, Kind::Recording) {
            return Ok(()); // somebody has deleted it in the meantime
        }
        let out = app.path("tmp").join(format!("made-{}.mp3", crate::token(8)));
        let made = timeout(Duration::from_secs(2 * 3600), self.join_parts(&now, &out)).await.unwrap_or_else(|_| Err(other("it takes too long")));
        if let Err(e) = made {
            let _ = tokio::fs::remove_file(&out).await;
            return Err(e);
        }
        // What was missing may have come later: then it takes the place of the one before.
        let saved = self.e.save_recording(show.id, self.dj.id, out.clone()).await;
        let _ = tokio::fs::remove_file(&out).await; // the pieces are still here
        saved?;
        let mut s = self.s.lock().unwrap();
        s.now.saved = now.have;
        self.save(&mut s);
        Ok(())
    }

    async fn join_parts(&self, now: &Kept, out: &Path) -> Result<()> {
        fn nice(c: &mut Command) -> &mut Command {
            c.args(["-n", "10", "ffmpeg"]).args(QUIET).kill_on_drop(true).stderr(Stdio::null()).stdout(Stdio::null()).stdin(Stdio::piped())
        }
        let mut enc = nice(&mut Command::new("nice"))
            .args(["-f", "s16le", "-ar", "44100", "-ac", "2", "-i", "pipe:0", "-c:a", "libmp3lame", "-b:a", "320k", "-f", "mp3", "-y"])
            .arg(out)
            .spawn()?;
        let mut to = enc.stdin.take().ok_or_else(|| other("no way in"))?;
        for i in 1..=now.parts {
            let Ok(part) = File::open(part_name(&self.dir, i)) else { continue };
            let mut dec = nice(&mut Command::new("nice")).args(FORMATS).args(RAW).arg("pipe:1").stdin(Stdio::from(part)).stdout(Stdio::piped()).spawn()?;
            if let Some(mut from) = dec.stdout.take() {
                tokio::io::copy(&mut from, &mut to).await?;
            }
            if !dec.wait().await?.success() {
                tracing::warn!(station = self.e.id, "a part of the recording has something wrong"); // cut at the end, it is still worth keeping
            }
        }
        drop(to);
        if enc.wait().await?.success() { Ok(()) } else { Err(other("ffmpeg cannot make the recording")) }
    }
}

impl State {
    /// The sound that has arrived is all decoded.
    fn said_all(&self) -> bool {
        self.dec.as_ref().is_none_or(|d| *d.done.borrow())
    }
}

/// Turns a recording of the browser into sound, while it comes.
struct Decoder {
    /// None: nothing else is coming.
    to: Mutex<Option<mpsc::Sender<Vec<u8>>>>,
    /// It has said everything.
    done: watch::Receiver<bool>,
    task: AbortHandle,
}

/// Whatever happens to it, it is over when this goes away.
struct Done(watch::Sender<bool>);

impl Drop for Done {
    fn drop(&mut self) {
        self.0.send_replace(true);
    }
}

impl Decoder {
    fn start(l: Arc<Line>, before: Option<Arc<Decoder>>) -> Arc<Decoder> {
        let (to, from) = mpsc::channel(4096);
        let (tell, done) = watch::channel(false);
        let work = async move {
            let _end = Done(tell);
            if let Err(e) = Decoder::run(&l, from, before).await {
                tracing::error!(err = %e, "the sound of a live show cannot be read");
            }
            l.told();
        };
        Arc::new(Decoder { to: Mutex::new(Some(to)), done, task: tokio::spawn(work).abort_handle() })
    }

    async fn run(l: &Line, mut from: mpsc::Receiver<Vec<u8>>, before: Option<Arc<Decoder>>) -> Result<()> {
        let mut c = Command::new("ffmpeg");
        c.args(QUIET).args(["-fflags", "+nobuffer", "-probesize", "4096", "-analyzeduration", "0"]).args(FORMATS).args(RAW);
        let mut p = c.args(["-flush_packets", "1", "pipe:1"]).stdin(Stdio::piped()).stdout(Stdio::piped()).stderr(Stdio::null()).kill_on_drop(true).spawn()?;
        let (Some(mut to), Some(mut out)) = (p.stdin.take(), p.stdout.take()) else { return Err(other("no way in")) };
        let give = async move {
            while let Some(b) = from.recv().await {
                if to.write_all(&b).await.is_err() {
                    break;
                }
            }
        };
        let hear = async {
            if let Some(b) = before {
                let _ = b.done.clone().wait_for(|d| *d).await;
            }
            let mut b = vec![0; 32768];
            while let Ok(n) = out.read(&mut b).await {
                if n == 0 {
                    break;
                }
                l.s.lock().unwrap().sound.extend_from_slice(&b[..n]);
                l.told();
            }
        };
        tokio::join!(give, hear);
        p.wait().await?;
        Ok(())
    }

    fn end(&self) {
        self.to.lock().unwrap().take();
    }

    async fn put(&self, b: Vec<u8>) -> bool {
        let to = self.to.lock().unwrap().clone();
        let Some(to) = to.filter(|_| !*self.done.borrow()) else { return false };
        match timeout(Duration::from_secs(5), to.send(b)).await {
            Ok(r) => r.is_ok(),
            Err(_) => {
                self.task.abort(); // it is stuck
                false
            }
        }
    }
}

impl App {
    /// Forgets the shows whose missing pieces never came, and finishes those cut by a restart.
    pub(crate) async fn clean_lines(&self) {
        for f in std::fs::read_dir(self.path("lines")).into_iter().flatten().flatten() {
            let (dir, id) = (f.path(), f.file_name().to_string_lossy().into_owned());
            let age = std::fs::metadata(dir.join("line.json")).and_then(|m| m.modified()).ok().map(|t| t.elapsed().unwrap_or_default());
            if age.is_some_and(|a| a < FORGETS) || self.lines.lock().unwrap().contains_key(&id) {
                continue;
            }
            if age.is_none_or(|a| a > KEEPS) {
                let _ = std::fs::remove_dir_all(&dir);
                continue;
            }
            let Some(now) = read_note(&dir).filter(|n| n.saved < n.have) else { continue };
            let Some(dj) = self.db.get::<Streamer>(now.dj).await.noted("the DJ of a show").flatten() else { continue };
            cut_back(&dir, &now);
            let l = Line::new(&id, 1.0, self.engine(now.station), dj, dir, now, true);
            if let Err(e) = l.finish().await {
                tracing::error!(station = l.e.id, err = %e, "recording not saved");
            }
        }
    }

    /// Writes down how far each one has got, before the program ends: the browser comes back when it is on again.
    pub(crate) fn keep_lines(&self) {
        let all: Vec<Arc<Line>> = self.lines.lock().unwrap().values().cloned().collect();
        for l in all {
            l.save(&mut l.s.lock().unwrap());
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn names() {
        assert!(is_id("0123456789abcdef") && !is_id("0123456789abcde") && !is_id("0123456789ABCDEF") && !is_id("../../0123456789"));
        assert_eq!(part_name(Path::new("a"), 7), Path::new("a/0007.part"));
    }

    #[test]
    fn a_note_of_1x() {
        let k: Kept = serde_json::from_str(r#"{"station":1,"dj":2,"session":3,"have":40,"parts":2,"size":900,"total":0,"saved":0,"keep":true}"#).unwrap();
        assert_eq!((k.station, k.dj, k.session, k.have, k.parts, k.size, k.keep), (1, 2, 3, 40, 2, 900, true));
    }
}
