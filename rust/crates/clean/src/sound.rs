//! Files of sound, as they come in and as they go out.

use crate::{HOP, Job, RATE, SIZE};
use base::fourier::Complex;
use regex::Regex;
use std::fs::File;
use std::io::{self, BufReader, BufWriter, Read, Write};
use std::os::unix::fs::FileExt;
use std::os::unix::process::CommandExt;
use std::path::{Path, PathBuf};
use std::process::{Child, ChildStdin, ChildStdout, Command, Stdio};
use std::sync::LazyLock;
use std::sync::atomic::{AtomicU32, Ordering};

/// LUFS: what podcasts are made for.
const TARGET: f64 = -16.0;
/// No sample goes beyond: a compressed file adds a little.
const PEAK: f64 = 0.84;
/// Samples a second, of what things are found in.
pub const SMALL: usize = 11025;

/// It ends with us.
fn ffmpeg() -> Command {
    let mut c = Command::new("ffmpeg");
    c.args(["-nostdin", "-hide_banner", "-v", "error"]).stdin(Stdio::null());
    // SAFETY: one call to the system, and nothing else.
    unsafe {
        c.pre_exec(|| {
            libc::prctl(libc::PR_SET_PDEATHSIG, libc::SIGKILL);
            Ok(())
        });
    }
    c
}

fn file(p: &Path) -> String {
    format!("file:{}", p.display())
}

fn ended(c: &mut Child, what: &str, said: impl FnOnce() -> String) -> io::Result<()> {
    let s = c.wait()?;
    if s.success() { Ok(()) } else { Err(io::Error::other(format!("{what}: {s}: {}", said().trim().chars().take(300).collect::<String>()))) }
}

/// A file decoded as it goes: samples can be taken again for a while after they have been read.
pub struct Stream {
    child: Child,
    from_child: BufReader<ChildStdout>,
    channels: usize,
    /// The first sample in `buf`.
    from: isize,
    buf: Vec<f32>,
    over: bool,
}

impl Stream {
    pub fn open(p: &Path, channels: usize) -> io::Result<Stream> {
        let mut c = ffmpeg();
        c.args(files::input(p)).args(["-vn", "-ac", &channels.to_string(), "-ar", &RATE.to_string(), "-f", "f32le", "-"]);
        let mut child = c.stdout(Stdio::piped()).spawn()?;
        let out = child.stdout.take().ok_or_else(|| io::Error::other("no output"))?;
        Ok(Stream { child, from_child: BufReader::with_capacity(1 << 18, out), channels, from: 0, buf: vec![], over: false })
    }

    fn have(&self) -> isize {
        (self.buf.len() / self.channels) as isize
    }

    fn more(&mut self, at: isize) -> io::Result<()> {
        let want = 4 * self.channels * HOP * 8;
        let mut raw = Vec::with_capacity(want);
        let n = self.from_child.by_ref().take(want as u64).read_to_end(&mut raw)?;
        self.over = n < want;
        self.buf.extend(raw.chunks_exact(4).map(|b| f32::from_le_bytes([b[0], b[1], b[2], b[3]])));
        // The delay of a voice may step back a little.
        let old = (at - 3 * RATE as isize - self.from).min(self.have());
        if old > RATE as isize {
            self.buf.drain(..old as usize * self.channels);
            self.from += old;
        }
        Ok(())
    }

    /// Gives the samples around a moment, windowed: the first channel in the real part, the second in the imaginary one.
    pub fn frame(&mut self, at: isize, win: &[f64], to: &mut [Complex]) -> io::Result<()> {
        while !self.over && self.from + self.have() < at + SIZE as isize {
            self.more(at)?;
        }
        for (i, (c, w)) in to.iter_mut().zip(win).enumerate() {
            let k = at + i as isize - self.from;
            *c = if k < 0 || k >= self.have() {
                Complex::default()
            } else {
                let s = &self.buf[k as usize * self.channels..];
                Complex::new(s[0] as f64 * w, if self.channels == 2 { s[1] as f64 * w } else { 0.0 })
            };
        }
        Ok(())
    }
}

impl Drop for Stream {
    fn drop(&mut self) {
        let _ = self.child.kill();
        let _ = self.child.wait();
    }
}

/// Where the new recording waits for its loudness.
fn made(j: &Job) -> PathBuf {
    j.dir.join("made.flac")
}

/// Writes down what is made.
pub struct Writer {
    child: Child,
    to: BufWriter<ChildStdin>,
    notes: PathBuf,
}

impl Writer {
    pub fn new(j: &Job) -> io::Result<Writer> {
        let notes = j.dir.join("encoder.txt");
        let mut c = ffmpeg();
        c.args(["-y", "-f", "f32le", "-ar", &RATE.to_string(), "-ac", "2", "-i", "-", "-c:a", "flac", "-compression_level", "2", &file(&made(j))]);
        let mut child = c.stdin(Stdio::piped()).stderr(File::create(&notes)?).spawn()?;
        let to = child.stdin.take().ok_or_else(|| io::Error::other("no input"))?;
        Ok(Writer { child, to: BufWriter::with_capacity(1 << 18, to), notes })
    }

    /// If it is broken, `close` says why.
    pub fn put(&mut self, left: f64, right: f64) {
        let (l, r) = ((left as f32).to_le_bytes(), (right as f32).to_le_bytes());
        let _ = self.to.write_all(&[l[0], l[1], l[2], l[3], r[0], r[1], r[2], r[3]]);
    }

    pub fn close(self) -> io::Result<()> {
        let Writer { mut child, mut to, notes } = self;
        let sent = to.flush();
        drop(to);
        ended(&mut child, "ffmpeg", || std::fs::read_to_string(notes).unwrap_or_default())?;
        sent
    }
}

static INTEGRATED: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"I:\s+(-?[\d.]+) LUFS").unwrap());

/// Brings the whole to its loudness, in the format it has to have.
pub fn finish(j: &Job) -> io::Result<()> {
    let it = made(j);
    let run = |c: &mut Command| -> io::Result<String> {
        let out = c.stdout(Stdio::null()).output()?;
        let said = String::from_utf8_lossy(&out.stderr).into_owned();
        if out.status.success() { Ok(said) } else { Err(io::Error::other(format!("ffmpeg: {}: {}", out.status, said.trim().chars().take(300).collect::<String>()))) }
    };
    let said = run(ffmpeg().args(["-v", "info", "-nostats", "-i", &file(&it), "-af", "ebur128=framelog=quiet", "-f", "null", "-"]))?;
    let loud = INTEGRATED.captures_iter(&said).last().and_then(|m| m[1].parse::<f64>().ok()).filter(|l| *l > -60.0);
    let gain = loud.map_or(0.0, |l| (TARGET - l).min(20.0));
    let how = format!("volume={gain:.2}dB,alimiter=limit={PEAK}:attack=4:release=60:level=0:latency=1,aresample={RATE}");
    run(ffmpeg().args(["-y", "-i", &file(&it), "-af", &how]).args(&j.encoder).arg(file(&j.out)))?;
    std::fs::remove_file(it)
}

/// A copy of a file good for finding things: mono, 11025 samples a second, without the lowest notes.
pub struct Small {
    f: File,
    at: PathBuf,
    pub len: isize,
}

impl Small {
    pub fn of(p: &Path, dir: &Path) -> io::Result<Small> {
        static NEXT: AtomicU32 = AtomicU32::new(0);
        let at = dir.join(format!("small-{}", NEXT.fetch_add(1, Ordering::Relaxed)));
        let mut c = ffmpeg();
        c.args(files::input(p)).args(["-vn", "-ac", "1", "-ar", &SMALL.to_string(), "-af", "highpass=f=150", "-f", "s16le", "-"]);
        let mut child = c.stdout(File::create(&at)?).spawn()?;
        ended(&mut child, &p.file_name().unwrap_or_default().to_string_lossy(), String::new)?;
        Small::at(at)
    }

    pub fn at(at: PathBuf) -> io::Result<Small> {
        let f = File::open(&at)?;
        let len = (f.metadata()?.len() / 2) as isize;
        Ok(Small { f, at, len })
    }

    /// Outside there is silence.
    pub fn read(&self, at: isize, to: &mut [f64]) {
        let skip = at.min(0).unsigned_abs();
        if skip >= to.len() {
            return to.fill(0.0);
        }
        let mut b = vec![0; to.len() * 2];
        let (mut have, from) = (skip * 2, (at + skip as isize) as u64 * 2);
        while let Ok(n @ 1..) = self.f.read_at(&mut b[have..], from + (have - skip * 2) as u64) {
            have += n;
        }
        for (v, b) in to.iter_mut().zip(b.chunks_exact(2)) {
            *v = i16::from_le_bytes([b[0], b[1]]) as f64 / 32768.0;
        }
    }
}

impl Drop for Small {
    fn drop(&mut self) {
        let _ = std::fs::remove_file(&self.at);
    }
}
