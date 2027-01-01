//! Sends the video to one place, and tries again when the connection breaks.

use crate::carry;
use crate::encoder::Encoder;
use crate::engine::{Flow, Output, To};
use crate::mix::Fault;
use crate::newer::{self, Begun, Choice};
use crate::reel::{self, Reel};
use base::Time;
use base::flv::{self, Codec, SOUND, Tag};
use base::rate::Meter;
use bytes::Bytes;
use film::program::{Said, Stop, thread};
use film::{Quality, RATE, preview};
use serde::Serialize;
use sound::encode::{Encoder as _, Opus};
use std::io::Write;
use std::net::Shutdown;
use std::os::fd::{AsRawFd, OwnedFd};
use std::os::unix::process::CommandExt;
use std::process::{Command, Stdio};
use std::sync::atomic::{AtomicBool, AtomicI64, Ordering::Relaxed};
use std::sync::mpsc::{RecvTimeoutError, channel};
use std::sync::{Arc, Condvar, Mutex};
use std::time::{Duration, Instant};

#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum Status {
    #[default]
    Connecting,
    OnAir,
    #[serde(rename = "error")]
    Failed,
}

impl Status {
    pub fn name(self) -> &'static str {
        match self {
            Status::Connecting => "connecting",
            Status::OnAir => "on_air",
            Status::Failed => "error",
        }
    }
}

#[derive(Clone, Debug, PartialEq, Serialize)]
pub struct State {
    pub status: Status,
    /// What ffmpeg said.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub error: String,
    pub since: Time,
    /// Why H.264 goes out in place of the codec that the live asked for: no "computer" makes it, or the "platform" did not take it.
    #[serde(skip_serializing_if = "str::is_empty")]
    pub instead: &'static str,
}

/// How long to stay away after a connection broke. The platform did not hear a goodbye, and keeps the old stream for a while (Telegram
/// for 10 seconds): coming back sooner shows an empty picture to everybody.
const VANISHED: Duration = Duration::from_secs(12);
/// How long a platform sees the card before the live ends, when OpenRegia does not come back.
const HELD: i64 = 600;
const POLL: Duration = Duration::from_millis(250);
/// How soon a live is handed over once OpenRegia leaves: until then the platform receives nothing.
const SOON: Duration = Duration::from_millis(20);

/// What fills a connection.
#[derive(Clone)]
pub enum Source {
    /// The video of the station, drawn and encoded here, and the same in the newer codec that the live asked for.
    Drawn(Arc<Encoder>, Option<Arc<Encoder>>),
    /// Videos that were prepared before.
    Ready(Arc<dyn Reel>),
}

pub struct Push {
    pub out: Output,
    pub sent: Meter,
    /// Connections opened so far.
    pub times: AtomicI64,
    /// How long a connection goes on: see `LONGEST`.
    long: Duration,
    /// It leaves because OpenRegia is about to start again: see `carry`.
    pub hold: AtomicBool,
    st: Mutex<(State, Quality)>,       // the quality is the one it sends now
    over: (Mutex<[bool; 2]>, Condvar), // it has to leave; it left
}

impl Push {
    /// Starts sending, once what was there before has left.
    pub fn new(out: Output, x: Source, before: Option<Arc<Push>>, long: Duration) -> Arc<Push> {
        let st = State { status: Status::Connecting, error: String::new(), since: Time::now(), instead: "" };
        let q = out.quality.plain();
        let p = Arc::new(Push {
            out,
            sent: Meter::default(),
            times: AtomicI64::new(0),
            long,
            hold: AtomicBool::new(false),
            st: Mutex::new((st, q)),
            over: Default::default(),
        });
        let it = p.clone();
        thread("video-push", move || {
            struct Gone(Arc<Push>);
            impl Drop for Gone {
                fn drop(&mut self) {
                    self.0.over.0.lock().unwrap()[1] = true;
                    self.0.over.1.notify_all();
                }
            }
            let it = Gone(it);
            if let Some(b) = before {
                b.gone();
            }
            it.0.run(&x);
        });
        p
    }

    pub fn close(&self) {
        self.over.0.lock().unwrap()[0] = true;
        self.over.1.notify_all();
    }

    fn over(&self) -> bool {
        self.over.0.lock().unwrap()[0]
    }

    /// Waits until it has left.
    pub fn gone(&self) {
        drop(self.over.1.wait_while(self.over.0.lock().unwrap(), |o| !o[1]));
    }

    /// Whether it has left.
    pub fn left(&self) -> bool {
        self.over.0.lock().unwrap()[1]
    }

    pub fn state(&self) -> State {
        self.st.lock().unwrap().0.clone()
    }

    pub fn flow(&self) -> Flow {
        let (state, quality) = self.st.lock().unwrap().clone();
        Flow { state, quality, sent: self.sent.read(), times: self.times.load(Relaxed) }
    }

    fn set(&self, status: Status, error: String, since: Time) {
        let st = &mut self.st.lock().unwrap().0;
        if (st.status, &st.error) != (status, &error) {
            (st.status, st.error, st.since) = (status, error, since);
        }
    }

    /// Says which encoder a connection gets.
    fn uses(&self, c: &mut Choice, x: &Arc<Encoder>) {
        tracing::info!("the video for {} goes out in {}", self.out.id, x.q.codec.name());
        let mut st = self.st.lock().unwrap();
        (st.0.instead, st.1) = (c.on(x), x.q);
    }

    fn run(&self, x: &Source) {
        let mut wait = Duration::from_secs(3);
        let mut good = Instant::now(); // the last time it was on air
        let mut choice = match x {
            Source::Drawn(_, Some(x)) => Some(Choice::new(x.clone())),
            _ => None,
        };
        while !self.over() {
            let at = Instant::now();
            let said = match &self.out.to {
                To::Platform(url) => self.carry(url, x, &mut choice),
                _ => match x {
                    Source::Drawn(x, _) => Some(self.write(x)),
                    Source::Ready(_) => return,
                },
            };
            if self.over() {
                return;
            }
            let Some(mut said) = said else {
                self.set(Status::Connecting, String::new(), Time::now());
                continue;
            };
            let now = self.state();
            if let Some(c) = &mut choice {
                // Otherwise nobody was there to judge the codec.
                if !said.contains("Cannot open connection") {
                    c.ended(now.status == Status::OnAir && now.since.ago() > 30.0);
                }
                c.forget();
            }
            if now.status == Status::OnAir {
                good = Instant::now();
                if at.elapsed() > Duration::from_secs(60) {
                    wait = Duration::from_secs(3);
                }
                if matches!(self.out.to, To::Platform(_)) && said != "closed" {
                    wait = wait.max(VANISHED);
                }
            }
            if !self.out.secret.is_empty() {
                said = said.replace(&self.out.secret, "…");
            }
            tracing::warn!("the video for {} stopped: {said}; again in {wait:?}", self.out.id);
            self.set(Status::Failed, said, Time::now());
            drop(self.over.1.wait_timeout_while(self.over.0.lock().unwrap(), wait, |o| !o[0]));
            wait = (wait * 2).min(Duration::from_secs(60));
            if good.elapsed() > Duration::from_secs(1800) {
                wait = Duration::from_secs(300); // the live is over there, perhaps, or the key has expired
            }
        }
    }

    /// Writes the video in a folder, for HLS, or in a file.
    fn write(&self, x: &Arc<Encoder>) -> String {
        struct Clean(Option<std::path::PathBuf>);
        impl Drop for Clean {
            fn drop(&mut self) {
                self.0.iter().for_each(|d| drop(std::fs::remove_dir_all(d)));
            }
        }
        let mut c = Command::new("ffmpeg");
        c.args("-hide_banner -loglevel error -nostats -progress pipe:1 -stats_period 1 -f flv -probesize 4M -analyzeduration 3M -i pipe:0".split(' '));
        let calls = matches!(self.out.to, To::Calls(_));
        if calls {
            // The calls send this sound as it is.
            c.args("-thread_queue_size 1024 -probesize 32k -analyzeduration 0 -f ogg -i pipe:3 -map 0:v:0 -map 1:a:0 -c copy".split(' '));
        } else {
            c.args("-map 0:v:0 -map 0:a:0 -c copy".split(' '));
        }
        let mut clean = Clean(None);
        match &self.out.to {
            To::Page(d) | To::Calls(d) => {
                let _ = std::fs::remove_dir_all(d);
                if let Err(e) = std::fs::create_dir_all(d) {
                    return e.to_string();
                }
                clean.0 = Some(d.clone());
                c.args("-f hls -hls_time 1 -hls_list_size 12 -hls_delete_threshold 6".split(' '));
                c.args(["-hls_flags", "delete_segments+independent_segments+omit_endlist+temp_file", "-hls_segment_filename"]);
                c.arg(d.join(format!("video{}_%d.ts", base::time::unix()))).arg(d.join("video.m3u8"));
            }
            To::File(f) => {
                if f.metadata().is_ok_and(|m| m.len() > 0) {
                    return "stopped".into(); // the encoder started again: what is already there is not touched
                }
                c.args(["-f", "matroska"]).arg(f);
            }
            To::Platform(_) => unreachable!(),
        }
        let (stop, said) = (Stop::default(), Said::default());
        let mut plain: Option<OwnedFd> = None;
        let mut pipe = None;
        if calls {
            let Ok((r, w)) = std::io::pipe() else { return "no pipes left".into() };
            (pipe, plain) = (Some(w), Some(r.into()));
            let fd = plain.as_ref().unwrap().as_raw_fd();
            // SAFETY: both may be called between fork and exec.
            unsafe {
                c.pre_exec(move || {
                    if fd == 3 {
                        libc::fcntl(3, libc::F_SETFD, 0)
                    } else {
                        libc::dup2(fd, 3)
                    };
                    Ok(())
                });
            }
        }
        let mut pipes = match stop.start(c.stdin(Stdio::piped()).stdout(Stdio::piped()), &said) {
            Ok(p) => p,
            Err(e) => return format!("ffmpeg: {e}"),
        };
        drop(plain);
        self.times.fetch_add(1, Relaxed);
        let mut input = pipes.input.take().unwrap();
        let progress = pipes.output.take().unwrap();
        let slow = AtomicBool::new(false);
        let end = std::thread::scope(|s| {
            let mut join = x.join(calls);
            if let (Some(pcm), Some(mut to)) = (join.pcm.take(), pipe) {
                thread("video-opus", move || {
                    let Ok(mut opus) = Opus::for_calls(RATE) else { return };
                    let mut out = vec![];
                    for p in pcm {
                        if opus.encode(&p[..], &mut out).is_err() || out.drain(..).any(|p| to.write_all(&p.data).is_err()) {
                            return;
                        }
                    }
                });
            }
            let (slow, sent) = (&slow, &self.sent);
            s.spawn(move || {
                loop {
                    match join.pieces.recv_timeout(POLL) {
                        Ok(b) if input.write_all(&b).is_ok() => sent.add(b.len()),
                        Err(RecvTimeoutError::Timeout) if !self.over() => {}
                        Err(RecvTimeoutError::Disconnected) => return slow.store(true, Relaxed),
                        _ => return,
                    }
                    if self.over() {
                        return;
                    }
                }
            });
            crate::carry::follow(progress, || self.set(Status::OnAir, String::new(), Time::now()));
            stop.wait()
        });
        let said = said.text();
        match end {
            _ if !said.is_empty() => said,
            _ if slow.load(Relaxed) => "too slow".into(),
            Ok(s) if s.success() => "closed".into(),
            Ok(s) => format!("ffmpeg: {s}"),
            Err(e) => e.to_string(),
        }
    }

    /// Hands the video to who keeps the connection with the platform: see `carry`. None: the live goes on with another codec, and wants
    /// another connection at once.
    fn carry(&self, url: &str, x: &Source, choice: &mut Option<Choice>) -> Option<String> {
        let q = &self.out.quality;
        let order = carry::Order { id: self.out.id.clone(), to: url.into(), hold: HELD, fps: q.fps(), rate: q.rate() as i64 };
        let line = match carry::Line::open(&order) {
            Ok(l) => l,
            Err(e) => return Some(e.to_string()),
        };
        self.times.fetch_add(1, Relaxed);
        let over = &AtomicBool::new(false);
        let gone = &|| over.load(Relaxed) || self.over();
        let born = &Mutex::new(None::<Time>);
        let old = &|| born.lock().unwrap().is_some_and(|t| t.ago() > self.long.as_secs_f64());
        let stop = &|| gone() || old();
        let (told, said) = channel();
        let (tell, was) = channel();
        std::thread::scope(|s| {
            let line = &line;
            s.spawn(move || {
                // The end of the connection is a goodbye too.
                let mut last = "closed".to_string();
                for e in line.events.lock().unwrap().iter() {
                    if e.here {
                        let _ = tell.send(e.codec);
                    }
                    if e.on_air {
                        // Decided by the platform, and it may have begun before this program did.
                        let since = e.since.unwrap_or(Time::now());
                        *born.lock().unwrap() = Some(since);
                        self.set(Status::OnAir, String::new(), since);
                    }
                    if e.closed {
                        if !e.said.is_empty() {
                            last = e.said;
                        }
                        break;
                    }
                }
                over.store(true, Relaxed);
                let _ = told.send(last);
            });
            let mut turn = false; // the live goes on with another codec, or for another while, on another connection
            match x {
                Source::Drawn(plain, _) => {
                    let mut from = Begun::of(plain);
                    if let Some(c) = choice {
                        let was = was.recv_timeout(Duration::from_secs(6)).ok().flatten();
                        from = c.choose(plain, was, gone);
                        if !gone() {
                            self.uses(c, &from.x);
                        }
                        turn = was.is_some_and(|k| k != from.x.q.codec);
                    }
                    let it = from.x.clone();
                    s.spawn(move || self.refresh_card(gone, &it, line));
                    while !gone() && !turn {
                        // Again when the encoder starts over: the platform does not notice.
                        match self.feed(stop, &mut from, line, choice.as_mut()) {
                            Err(_) => break,
                            Ok(back) => turn = (back || old() || choice.as_mut().is_some_and(|c| c.lost(&from.x, plain, gone))) && !gone(),
                        }
                    }
                    if let Some(c) = choice {
                        c.leave();
                    }
                }
                Source::Ready(r) => {
                    while !stop() && reel::feed(&**r, stop, &self.sent, line).is_ok() {}
                    turn = old() && !gone();
                }
            }
            let answer = |said: &std::sync::mpsc::Receiver<String>| said.recv_timeout(Duration::from_secs(6)).unwrap_or("closed".into());
            let leaves = self.over() || turn;
            let end = if leaves && line.apart && self.hold.load(Relaxed) {
                Some(String::new())
            } else {
                if leaves {
                    let _ = line.bye();
                }
                let end = answer(&said);
                (!turn).then_some(end)
            };
            over.store(true, Relaxed);
            line.hang_up(Shutdown::Both);
            end
        })
    }

    /// Gives the video of an encoder to a line, until one of the two ends, or until the newer codec is ready to take its place: then it
    /// is true.
    fn feed(&self, gone: &dyn Fn() -> bool, from: &mut Begun, line: &carry::Line, choice: Option<&mut Choice>) -> std::io::Result<bool> {
        let mut back = choice.filter(|c| !c.is(&from.x));
        // The next time it starts over.
        let (join, first) = from.started.take().map_or_else(|| (from.x.join(false), None), |(j, b)| (j, Some(b)));
        let mut started = false;
        let mut pass = |b: Bytes| {
            self.sent.add(b.len());
            if std::mem::replace(&mut started, true) { line.piece(&b) } else { line.start(&b[flv::OPENING.len()..]) }
        };
        first.map_or(Ok(()), &mut pass)?;
        while !gone() {
            match join.pieces.recv_timeout(SOON) {
                Ok(b) => pass(b)?,
                Err(RecvTimeoutError::Timeout) => {}
                Err(RecvTimeoutError::Disconnected) => return Ok(false),
            }
            if back.as_mut().is_some_and(|c| c.come_back()) {
                return Ok(true);
            }
        }
        Ok(false)
    }

    /// Keeps ready what the platform shows while OpenRegia is away, with the look the video has now.
    fn refresh_card(&self, gone: &dyn Fn() -> bool, x: &Arc<Encoder>, line: &carry::Line) {
        let mut made = None;
        let mut next = Instant::now() + Duration::from_secs(2);
        while !gone() {
            std::thread::sleep(POLL);
            if Instant::now() < next {
                continue;
            }
            next = Instant::now() + Duration::from_secs(60);
            let (mut look, mut card, n) = x.shared.away();
            if made == Some(n) || card.title.is_empty() {
                continue;
            }
            look.bars = false;
            card.started = Time::now();
            let b = match x.q.codec {
                Codec::H264 => still_with_silence(x, &preview(x.q.size, &look, &card)).map_err(Fault::Broken),
                _ => newer::card(x, look, card, gone).and_then(|b| Ok([&b[..], &silence(x)?.0].concat())),
            };
            match b {
                Ok(b) => {
                    if line.card(&b).is_err() {
                        return;
                    }
                    made = Some(n);
                }
                Err(Fault::Away) => next = Instant::now() + Duration::from_secs(2), // the computer is about to come
                Err(Fault::Broken(_)) if gone() => {}
                Err(Fault::Broken(e)) => tracing::warn!("the card for the updates could not be made: {e}"),
            }
        }
    }
}

/// A couple of seconds of video, and a piece of silence.
fn still_with_silence(x: &Encoder, f: &film::frame::Frame) -> Result<Vec<u8>, String> {
    let tags = film::make::still(&x.q, f, 2)?;
    // The last pictures the platform received may have been made by a computer.
    let setup = film::h264::inside(&tags[0]);
    let mut b: Vec<u8> = tags[1..].iter().flat_map(|t| film::make::dressed(t, t.at(), &setup).0).collect();
    b.extend_from_slice(&silence(x)?.0);
    Ok(b)
}

fn silence(x: &Encoder) -> Result<Tag, String> {
    use sound::encode::aac;
    let (stop, said) = (Stop::default(), Said::default());
    let mut pipes = stop.start(&mut aac::program(RATE, x.q.audio, x.q.rate() as usize), &said).map_err(|e| e.to_string())?;
    let mut to = pipes.input.take().unwrap();
    thread("video-silence", move || drop(to.write_all(&vec![0; RATE / 2 * 4])));
    let mut r = std::io::BufReader::new(pipes.output.take().unwrap());
    let last = std::iter::from_fn(|| aac::frame(&mut r).ok()).last();
    let _ = stop.wait();
    let f = last.ok_or_else(|| format!("no silence: {}", said.text()))?;
    Ok(crate::pieces::tag(SOUND, 0, &[&[0xaf, 1], &f[7..]].concat()))
}
