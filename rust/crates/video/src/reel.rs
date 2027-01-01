//! A video that is already prepared goes to a platform as it is: nothing is encoded, it only changes its wrapping.

use crate::carry::Line;
use base::Time;
use base::flv::{self, FACTS, OPENING, PICTURE, SOUND, Tag};
use base::rate::Meter;
use film::program::{Said, Stop, ffmpeg};
use std::io::{self, BufReader, Read, Seek, SeekFrom, Write};
use std::path::PathBuf;
use std::process::Stdio;
use std::sync::atomic::{AtomicBool, Ordering::Relaxed};
use std::time::{Duration, Instant};

/// Videos cut in pieces, each with its moment.
pub trait Reel: Send + Sync {
    /// What comes after a piece, or what is on air now. None: nothing yet.
    fn next(&self, after: Option<i64>) -> Option<Piece>;
}

/// A piece of MPEG-TS that begins with a whole picture.
#[derive(Clone, Debug, PartialEq)]
pub struct Piece {
    pub n: i64,
    pub at: Time,
    /// Size and pictures a second: when it changes, the platform has to start over.
    pub kind: String,
    pub file: PathBuf,
    pub from: u64,
    pub len: u64,
}

/// Seconds: who is later than this jumps to what is on air.
const BEHIND: f64 = 15.0;
/// Without a new piece for so long, the channel has nothing to show.
const NOTHING: Duration = Duration::from_secs(12);
const LOOK: Duration = Duration::from_millis(250);
/// The platform keeps this much in reserve.
const EARLY: Duration = Duration::from_secs(1);

impl Piece {
    fn read(&self) -> io::Result<Vec<u8>> {
        let mut f = std::fs::File::open(&self.file)?;
        f.seek(SeekFrom::Start(self.from))?;
        let mut b = vec![0; self.len as usize];
        f.read_exact(&mut b)?;
        Ok(b)
    }
}

/// Gives the videos to a line at their own speed, until one of the two ends.
pub(crate) fn feed(r: &dyn Reel, over: &(dyn Fn() -> bool + Sync), sent: &Meter, line: &Line) -> io::Result<()> {
    let first = loop {
        match r.next(None) {
            Some(p) => break p,
            None if over() => return Ok(()),
            None => std::thread::sleep(LOOK),
        }
    };
    let (stop, said, done) = (Stop::default(), Said::default(), AtomicBool::new(false));
    let mut c = ffmpeg(0);
    c.args("-hide_banner -loglevel fatal -nostats -analyzeduration 2M -f mpegts -i pipe:0 -map 0:v:0 -map 0:a:0 -c copy".split(' '));
    c.args("-flvflags no_duration_filesize -flush_packets 1 -f flv pipe:1".split(' '));
    let mut pipes = stop.start(c.stdin(Stdio::piped()).stdout(Stdio::piped()), &said)?;
    let (mut input, output) = (pipes.input.take().unwrap(), pipes.output.take().unwrap());
    let mut p = Pace { began: None, heads: vec![], held: vec![], sent, line };
    let end = std::thread::scope(|s| {
        s.spawn(|| {
            let (done, mut p) = (|| done.load(Relaxed) || over(), first);
            let kind = p.kind.clone();
            while !done() && p.kind == kind && Time::now().since(p.at) < BEHIND && p.read().and_then(|b| input.write_all(&b)).is_ok() {
                let since = Instant::now();
                p = loop {
                    match r.next(Some(p.n)) {
                        Some(p) => break p,
                        None if done() || since.elapsed() > NOTHING => break Piece { kind: String::new(), ..p },
                        None => std::thread::sleep(LOOK),
                    }
                };
            }
            drop(input);
        });
        let end = p.follow(output, over);
        done.store(true, Relaxed);
        stop.stop();
        end
    });
    let _ = stop.wait();
    if p.began.is_none() && end.is_ok() && !over() {
        tracing::warn!("the TV could not be read: {}", said.text());
        std::thread::sleep(Duration::from_secs(1));
    }
    end
}

struct Pace<'a> {
    /// When the first picture left, and its moment in the video.
    began: Option<(Instant, i64)>,
    heads: Vec<Tag>,
    held: Vec<Tag>,
    sent: &'a Meter,
    line: &'a Line,
}

impl Pace<'_> {
    fn follow(&mut self, output: impl Read, over: &dyn Fn() -> bool) -> io::Result<()> {
        let mut from = BufReader::with_capacity(1 << 16, output);
        if from.read_exact(&mut [0; OPENING.len()]).is_err() {
            return Ok(());
        }
        while let (false, Ok(t)) = (over(), flv::read(&mut from)) {
            match self.began {
                _ if t.kind() == PICTURE && t.content().get(1) == Some(&2) => {} // the end: the platform would believe it
                Some(_) if t.setup() => {}
                Some(began) => self.send(began, &t, over)?,
                None if t.setup() => self.heads.push(t),
                None => self.held.push(t),
            }
            if self.began.is_none() {
                self.begin(over)?;
            }
        }
        Ok(())
    }

    /// Starts as soon as a whole picture is there, with what it takes to read it and the sound.
    fn begin(&mut self, over: &dyn Fn() -> bool) -> io::Result<()> {
        let head = |kind| self.heads.iter().rfind(|t| t.kind() == kind);
        let (Some(picture), Some(sound), Some(i)) = (head(PICTURE), head(SOUND), self.held.iter().position(Tag::whole)) else { return Ok(()) };
        let first: Vec<&[u8]> = head(FACTS).into_iter().chain([picture, sound, &self.held[i]]).map(|t| &t.0[..]).collect();
        self.line.start(&first.concat())?;
        let began = (Instant::now(), self.held[i].at());
        self.began = Some(began);
        for t in self.held.split_off(i + 1) {
            self.send(began, &t, over)?;
        }
        Ok(())
    }

    fn send(&self, (from, zero): (Instant, i64), t: &Tag, over: &dyn Fn() -> bool) -> io::Result<()> {
        let due = from + Duration::from_millis((t.at() - zero).max(0) as u64);
        while let Some(wait) = due.checked_duration_since(Instant::now() + EARLY).filter(|d| !d.is_zero() && !over()) {
            std::thread::sleep(wait.min(LOOK));
        }
        self.sent.add(t.0.len());
        self.line.piece(&t.0)
    }
}
