//! Sends the video to one place, and tries again when the connection breaks.

use crate::carry;
use crate::encoder::Encoder;
use crate::engine::{Flow, Output, To};
use crate::reel::{self, Reel};
use base::Time;
use base::flv::{self, SOUND, Tag};
use base::rate::Meter;
use film::program::{Said, Stop, thread};
use film::{RATE, preview};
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
    /// The video of the station, drawn and encoded here.
    Drawn(Arc<Encoder>),
    /// Videos that were prepared before.
    Ready(Arc<dyn Reel>),
}

pub struct Push {
    pub out: Output,
    pub sent: Meter,
    /// Connections opened so far.
    pub times: AtomicI64,
    /// It leaves because OpenRegia is about to start again: see `carry`.
    pub hold: AtomicBool,
    st: Mutex<State>,
    over: (Mutex<[bool; 2]>, Condvar), // it has to leave; it left
}

impl Push {
    /// Starts sending, once what was there before has left.
    pub fn new(out: Output, x: Source, before: Option<Arc<Push>>) -> Arc<Push> {
        let st = State { status: Status::Connecting, error: String::new(), since: Time::now() };
        let p = Arc::new(Push { out, sent: Meter::default(), times: AtomicI64::new(0), hold: AtomicBool::new(false), st: Mutex::new(st), over: Default::default() });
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
        self.st.lock().unwrap().clone()
    }

    pub fn flow(&self) -> Flow {
        Flow { state: self.state(), quality: self.out.quality, sent: self.sent.read(), times: self.times.load(Relaxed) }
    }

    fn set(&self, status: Status, error: String, since: Time) {
        let mut st = self.st.lock().unwrap();
        if (st.status, &st.error) != (status, &error) {
            *st = State { status, error, since };
        }
    }

    fn run(&self, x: &Source) {
        let mut wait = Duration::from_secs(3);
        let mut good = Instant::now(); // the last time it was on air
        while !self.over() {
            let at = Instant::now();
            let mut said = match &self.out.to {
                To::Platform(url) => self.carry(url, x),
                _ => match x {
                    Source::Drawn(x) => self.write(x),
                    Source::Ready(_) => return,
                },
            };
            if self.over() {
                return;
            }
            if self.state().status == Status::OnAir {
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

    /// Hands the video to who keeps the connection with the platform: see `carry`.
    fn carry(&self, url: &str, x: &Source) -> String {
        let q = &self.out.quality;
        let order = carry::Order { id: self.out.id.clone(), to: url.into(), hold: HELD, fps: q.fps(), rate: q.rate() as i64 };
        let line = match carry::Line::open(&order) {
            Ok(l) => l,
            Err(e) => return e.to_string(),
        };
        self.times.fetch_add(1, Relaxed);
        let over = &AtomicBool::new(false);
        let (told, said) = channel();
        std::thread::scope(|s| {
            let line = &line;
            s.spawn(move || {
                // The end of the connection is a goodbye too.
                let mut last = "closed".to_string();
                for e in line.events.lock().unwrap().iter() {
                    if e.on_air {
                        // Decided by the platform, and it may have begun before this program did.
                        self.set(Status::OnAir, String::new(), e.since.unwrap_or(Time::now()));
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
            if let Source::Drawn(x) = x {
                s.spawn(move || self.refresh_card(over, x, line));
            }
            while !over.load(Relaxed) && !self.over() {
                // Again when the encoder starts over: the platform does not notice.
                let fed = match x {
                    Source::Drawn(x) => self.feed(over, x, line),
                    Source::Ready(r) => reel::feed(&**r, &|| over.load(Relaxed) || self.over(), &self.sent, line),
                };
                if fed.is_err() {
                    break;
                }
            }
            let answer = |said: &std::sync::mpsc::Receiver<String>| said.recv_timeout(Duration::from_secs(6)).unwrap_or("closed".into());
            let end = if self.over() && line.apart && self.hold.load(Relaxed) {
                String::new()
            } else {
                if self.over() {
                    let _ = line.bye();
                }
                answer(&said)
            };
            over.store(true, Relaxed);
            line.hang_up(Shutdown::Both);
            end
        })
    }

    /// Gives the video of an encoder to a line, until one of the two ends.
    fn feed(&self, over: &AtomicBool, x: &Arc<Encoder>, line: &carry::Line) -> std::io::Result<()> {
        let join = x.join(false);
        let mut first = true;
        while !over.load(Relaxed) && !self.over() {
            match join.pieces.recv_timeout(SOON) {
                Ok(b) => {
                    if std::mem::take(&mut first) { line.start(&b[flv::OPENING.len()..]) } else { line.piece(&b) }?;
                    self.sent.add(b.len());
                }
                Err(RecvTimeoutError::Timeout) => {}
                Err(RecvTimeoutError::Disconnected) => return Ok(()),
            }
        }
        Ok(())
    }

    /// Keeps ready what the platform shows while OpenRegia is away, with the look the video has now.
    fn refresh_card(&self, over: &AtomicBool, x: &Arc<Encoder>, line: &carry::Line) {
        let mut made = None;
        let mut next = Instant::now() + Duration::from_secs(2);
        while !over.load(Relaxed) && !self.over() {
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
            match still_with_silence(x, &preview(x.q.size, &look, &card)) {
                Ok(b) => {
                    if line.card(&b).is_err() {
                        return;
                    }
                    made = Some(n);
                }
                Err(e) => tracing::warn!("the card for the updates could not be made: {e}"),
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
