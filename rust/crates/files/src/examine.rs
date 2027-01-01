//! Decodes a file once, for everything there is to find out about it: decoding is what takes time, looking at the sound is not.

use crate::xray::{self, Fault, Scan};
use crate::{ANALYSIS, Analysis, Fail, Format, MINUTE, Result, args, file, format_of, input, quietly, read_analysis, twin};
use regex::Regex;
use std::path::{Path, PathBuf};
use std::process::Stdio;
use std::sync::LazyLock;
use std::sync::atomic::{AtomicU64, Ordering::Relaxed};
use std::time::Duration;
use tokio::io::{AsyncBufReadExt, AsyncReadExt, BufReader};

/// What else to find out while the file is open.
#[derive(Clone, Debug, Default)]
pub struct Wish {
    /// Loudness and silence, as `analyze` does.
    pub analysis: bool,
    /// The fingerprint, as `twin::print` does, and how high the sound goes. It passes through this file.
    pub print: Option<PathBuf>,
    /// Of the waveform, as `waveform` does.
    pub points: usize,
}

/// What came out.
#[derive(Clone, Debug, Default)]
pub struct Examined {
    pub format: Format,
    pub faults: Vec<Fault>,
    pub analysis: Option<Analysis>,
    pub print: Vec<u8>,
    pub top: f64,
    pub wave: Vec<i64>,
}

static SAYS: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"Duration: (\d+):(\d\d):(\d\d\.\d+)").unwrap());
static HOLE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"\[error\].*(?:submitting packet to decoder|Decoding error|CRC mismatch)").unwrap());

/// What the program said on the way.
#[derive(Default)]
struct Said {
    log: String,
    says: f64,
    guess: bool,
    last: String,
    holes: Vec<f64>,
}

/// Decodes a file once and looks for what is wrong with it.
pub async fn examine(p: &Path, length: f64, w: &Wish) -> Result<Examined> {
    let f = format_of(p).await?;
    if f.rate < 8000 || f.channels < 1 {
        return Err(Fail::Other("unknown format".into()));
    }
    let limit = 15 * MINUTE + Duration::from_secs_f64((length / 10.0).clamp(0.0, 1e6));
    tokio::time::timeout(limit, decode(p, length, w, f)).await.map_err(|_| Fail::Other("ffmpeg: it took too long".into()))?
}

async fn decode(p: &Path, length: f64, w: &Wish, f: Format) -> Result<Examined> {
    let (ch, rate) = (f.channels.min(2) as usize, f.rate as usize);
    let mut a = args!["-hide_banner -nostats -loglevel repeat+level+info -y", input(p), "-map 0:a:0 -ac", ch.to_string(), "-f f32le pipe:1"];
    if w.analysis {
        a.extend(args!["-map 0:a:0 -af", ANALYSIS, "-f null -"]);
    }
    if let Some(to) = &w.print {
        a.extend(args!["-map 0:a:0 -t", twin::LISTENED.to_string(), "-ac 1 -ar 11025 -f chromaprint -fp_format raw", file(to)]);
    }
    let mut child = quietly("ffmpeg").args(a).stdout(Stdio::piped()).stderr(Stdio::piped()).spawn()?;
    let (Some(mut out), Some(err)) = (child.stdout.take(), child.stderr.take()) else { return Err(Fail::Other("no output".into())) };
    let at = AtomicU64::new(0);
    let listen = async {
        let (mut s, mut lines) = (Said::default(), BufReader::new(err).split(b'\n'));
        while let Ok(Some(l)) = lines.next_segment().await {
            let l = String::from_utf8_lossy(&l);
            if s.log.len() < 4 << 20 {
                s.log.push_str(&l);
                s.log.push('\n');
            }
            if s.says == 0.0
                && let Some(m) = SAYS.captures(&l)
            {
                let n = |i: usize| m[i].parse::<f64>().unwrap_or(0.0);
                s.says = n(1) * 3600.0 + n(2) * 60.0 + n(3);
            }
            s.guess |= l.contains("Estimating duration");
            if l.contains("[error]") || l.contains("[fatal]") {
                s.last = l.chars().take(300).collect();
            }
            if s.holes.len() < 100_000 && HOLE.is_match(&l) {
                s.holes.push(at.load(Relaxed) as f64 / rate as f64);
            }
        }
        s
    };
    let about = xray::File { codec: f.codec.clone(), kbps: f.kbps, lossless: f.lossless, rate, channels: ch, length };
    let look = async {
        let mut scan = Scan::new(about);
        let mut wave = (w.points > 0).then(|| Waver { per: ((length * rate as f64) as usize / w.points).max(1), wide: (rate / 8000).max(1), ..Default::default() });
        let mut high = w.print.is_some().then(|| twin::Topper::new(rate, length));
        let (mut raw, mut have, mut pcm, mut n) = (vec![0; 1 << 16], 0, vec![], 0u64);
        loop {
            let k = out.read(&mut raw[have..]).await.unwrap_or(0);
            if k == 0 {
                break;
            }
            have += k;
            let whole = have - have % (4 * ch);
            pcm.clear();
            pcm.extend(raw[..whole].chunks_exact(4).map(|x| {
                let v = f32::from_le_bytes([x[0], x[1], x[2], x[3]]);
                if v.is_nan() || v.abs() > 8.0 { 0.0 } else { v } // a damaged file can say anything
            }));
            scan.add(&pcm);
            if wave.is_some() || high.is_some() {
                for s in pcm.chunks_exact(ch) {
                    let mono = (s[0] + s[ch - 1]) / 2.0;
                    if let Some(w) = &mut wave {
                        w.add(mono);
                    }
                    if let Some(h) = &mut high {
                        h.add(mono);
                    }
                }
            }
            n += (pcm.len() / ch) as u64;
            at.store(n, Relaxed);
            raw.copy_within(whole..have, 0);
            have -= whole;
            tokio::task::yield_now().await;
        }
        (scan, wave, high, n)
    };
    let ((scan, wave, high, n), said) = tokio::join!(look, listen);
    let done = child.wait().await?;
    if !done.success() && n == 0 && !said.last.is_empty() {
        return Err(Fail::Other(format!("ffmpeg: {}", said.last)));
    }
    let mut x = Examined { faults: scan.end(if said.guess { 0.0 } else { said.says }, &said.holes), format: f, ..Default::default() };
    if w.analysis && n > 0 {
        x.analysis = Some(read_analysis(&said.log, length));
    }
    if let Some(from) = &w.print {
        x.print = tokio::fs::read(from).await.unwrap_or_default();
        let _ = tokio::fs::remove_file(from).await;
    }
    x.wave = wave.map(Waver::end).unwrap_or_default();
    x.top = high.map_or(0.0, |h| h.top());
    Ok(x)
}

/// Keeps the peaks of each piece, without the highest notes: a cymbal would hide everything else.
#[derive(Default)]
struct Waver {
    per: usize,
    n: usize,
    /// Samples that count as one.
    wide: usize,
    sum: f32,
    peak: f32,
    out: Vec<i64>,
}

impl Waver {
    fn add(&mut self, v: f32) {
        self.sum += v;
        if self.n % self.wide == self.wide - 1 {
            self.peak = self.peak.max((self.sum / self.wide as f32).abs());
            self.sum = 0.0;
        }
        self.n += 1;
        if self.n == self.per {
            self.push();
        }
    }

    fn push(&mut self) {
        self.out.push((self.peak.min(1.0) * 100.0) as i64);
        (self.n, self.sum, self.peak) = (0, 0.0, 0.0);
    }

    fn end(mut self) -> Vec<i64> {
        if self.n > 0 {
            self.push();
        }
        self.out
    }
}
