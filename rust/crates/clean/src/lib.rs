//! Makes the recording of a show sound better: no hiss, less room, every voice as loud as the others, the music lower under who talks. It
//! works on files, in more than one pass: to decide what to do at a moment it knows what comes after.
//!
//! With the voices one by one, each is cleaned on its own and put back in the place of the one in the recording. Without them there is only
//! the recording, where everything is already mixed: then it does less, so as not to do harm.

mod find;
mod plan;
mod render;
mod sound;

use base::fourier::{Complex, hann};
use serde::{Deserialize, Serialize};
use std::io::{self, Read, Write};
use std::path::PathBuf;

const RATE: usize = 44100;
/// Samples looked at together.
const SIZE: usize = 2048;
const HOP: usize = SIZE / 2;
const BINS: usize = SIZE / 2 + 1;
/// In frames.
const SECOND: usize = RATE / HOP;

/// A recording to clean. Files are on this disk.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct Job {
    pub mix: PathBuf,
    pub voices: Vec<PathBuf>,
    /// Seconds.
    pub length: f64,
    pub out: PathBuf,
    /// How to write it, for ffmpeg.
    pub encoder: Vec<String>,
    /// For what is needed in the meantime.
    pub dir: PathBuf,
}

/// What was done.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Report {
    /// voices or mix.
    pub way: String,
    /// Voices that were found in the recording.
    pub used: usize,
    /// Seconds of talk that were worked on.
    pub talk: f64,
    /// dB: how much the music was lowered under who talks, on average.
    pub ducked: f64,
}

/// Does it. `said` is called with the progress, from 0 to 1.
pub fn run(j: &Job, said: &mut dyn FnMut(f64)) -> io::Result<Report> {
    let n = (j.length * RATE as f64 / HOP as f64) as usize;
    if n < 100 {
        return Err(io::Error::other("too short"));
    }
    said(0.0);
    let mut vs = if j.voices.is_empty() { vec![] } else { find::find(j, n, &mut |p| said(p * 0.3))? };
    let mut r = Report { way: if vs.is_empty() { "mix" } else { "voices" }.into(), used: vs.len(), ..Default::default() };
    let mut p = plan::survey(j, &mut vs, n, &mut |p| said(0.3 + p * 0.3))?;
    (r.talk, r.ducked) = p.decide(&mut vs);
    render::render(j, &vs, &p, &mut |p| said(0.6 + p * 0.3))?;
    sound::finish(j)?;
    Ok(r)
}

/// For a program apart: the job comes in, the progress goes out a line at a time, and then the report.
pub fn aside(from: impl Read, mut to: impl Write) -> io::Result<()> {
    let j: Job = serde_json::from_reader(from)?;
    let mut last = -1.0;
    let r = run(&j, &mut |p| {
        if p >= last + 0.005 {
            last = p;
            let _ = writeln!(to, "{p:.3}").and_then(|_| to.flush());
        }
    })?;
    writeln!(to, "{}", serde_json::to_string(&r)?)?;
    to.flush()
}

/// The one that added to itself half a length later gives one, when it is used twice.
fn window() -> Vec<f64> {
    hann(SIZE).into_iter().map(f64::sqrt).collect()
}

fn db(p: f64) -> f64 {
    10.0 * (p + 1e-12).log10()
}

fn amp(d: f64) -> f64 {
    10f64.powf(d / 20.0)
}

fn power(x: &[f64]) -> f64 {
    x.iter().map(|v| v * v).sum::<f64>() / x.len() as f64
}

/// The value below which a share of a list stays.
fn share(mut l: Vec<f64>, of: f64) -> f64 {
    l.sort_unstable_by(f64::total_cmp);
    l.get(((of * l.len() as f64) as usize).min(l.len().saturating_sub(1))).copied().unwrap_or(0.0)
}

/// Upside down, so that the same transform brings it back.
fn conj(c: Complex) -> Complex {
    Complex::new(c.re, -c.im)
}

fn times(c: Complex, n: f64) -> Complex {
    Complex::new(c.re * n, c.im * n)
}

/// The biggest one around a place.
fn most(l: &[f64]) -> f64 {
    l.iter().copied().fold(f64::NEG_INFINITY, f64::max)
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::path::Path;
    use std::process::{Command, Stdio};

    /// Made-up chance, always the same.
    pub(crate) struct Dice(pub u64);

    impl Dice {
        fn next(&mut self) -> u64 {
            self.0 = self.0.wrapping_add(0x9E37_79B9_7F4A_7C15);
            let z = (self.0 ^ self.0 >> 30).wrapping_mul(0xBF58_476D_1CE4_E5B9);
            let z = (z ^ z >> 27).wrapping_mul(0x94D0_49BB_1331_11EB);
            z ^ z >> 31
        }
        /// From 0 to 1.
        pub fn roll(&mut self) -> f64 {
            (self.next() >> 11) as f64 / (1u64 << 53) as f64
        }
        pub fn below(&mut self, n: usize) -> usize {
            (self.next() % n as u64) as usize
        }
        /// Around 0, as noise does.
        pub fn bell(&mut self) -> f64 {
            (0..12).map(|_| self.roll()).sum::<f64>() - 6.0
        }
    }

    /// A made-up voice: notes that slide, with breaks as between words.
    pub(crate) fn babble(seed: u64, rate: usize, n: usize, loud: f64) -> Vec<f64> {
        use std::f64::consts::PI;
        let (mut r, mut out, mut at) = (Dice(seed), vec![0.0; n], 0);
        while at < n {
            let (long, hz, up) = (rate / 10 + r.below(rate / 4), 110.0 + r.roll() * 120.0, r.roll() * 60.0 - 30.0);
            let (tone, mut ph) = (2.0 + r.roll() * 12.0, 0.0);
            for (i, o) in out[at..].iter_mut().take(long).enumerate() {
                let x = i as f64 / long as f64;
                ph += 2.0 * PI * (hz + up * x) / rate as f64;
                *o += (1..22).map(|k| k as f64).map(|k| loud * (k * ph).sin() * (-(k - tone).abs() / 3.0).exp() * (PI * x).sin()).sum::<f64>();
            }
            at += long + rate / 25 + r.below(rate / 8);
        }
        out
    }

    pub(crate) fn pcm(x: &[f64]) -> Vec<u8> {
        x.iter().flat_map(|v| ((v.clamp(-1.0, 1.0) * 32767.0) as i16).to_le_bytes()).collect()
    }

    fn wav(file: &Path, x: &[f64]) {
        let args = ["-v", "error", "-f", "s16le", "-ar", "44100", "-ac", "1", "-i", "-", "-y"];
        let mut c = Command::new("ffmpeg").args(args).arg(file).stdin(Stdio::piped()).spawn().unwrap();
        c.stdin.take().unwrap().write_all(&pcm(x)).unwrap();
        assert!(c.wait().unwrap().success());
    }

    /// The whole of it, with two voices: one loud, one faint, and a hiss.
    #[test]
    fn two_voices_and_a_hiss() {
        if Command::new("ffmpeg").arg("-version").output().is_err() {
            return; // not here
        }
        let n = 40 * RATE;
        let (dir, mut r) = (tempfile::tempdir().unwrap(), Dice(5));
        let (mut a, mut b) = (babble(11, RATE, n, 0.15), babble(12, RATE, n, 0.03));
        for i in 0..n {
            let s = i / RATE % 20;
            if !(10..=17).contains(&s) {
                b[i] = 0.0;
            }
            if s > 8 {
                a[i] = 0.0;
            }
            a[i] += 0.002 * r.bell();
            b[i] += 0.002 * r.bell();
        }
        let mix: Vec<f64> = a.iter().zip(&b).map(|(a, b)| a + b).collect();
        let at = |name: &str| dir.path().join(name);
        let j = Job {
            mix: at("mix.wav"),
            voices: vec![at("a.wav"), at("b.wav")],
            length: 40.0,
            out: at("out.wav"),
            encoder: vec!["-c:a".into(), "pcm_s16le".into()],
            dir: dir.path().into(),
        };
        wav(&j.mix, &mix);
        wav(&j.voices[0], &a);
        wav(&j.voices[1], &b);
        let report = run(&j, &mut |_| {}).unwrap();
        assert!(report.way == "voices" && report.used == 2, "{report:?}");
        let raw = Command::new("ffmpeg").args(["-v", "error", "-i"]).arg(&j.out).args(["-ac", "1", "-f", "s16le", "-"]).output().unwrap().stdout;
        assert!((raw.len() / 2).abs_diff(n) <= RATE / 20, "{}", raw.len() / 2);
        let x: Vec<f64> = raw.chunks_exact(2).map(|b| i16::from_le_bytes([b[0], b[1]]) as f64 / 32768.0).collect();
        let loud = |from: f64, to: f64| db(power(&x[(from * RATE as f64) as usize..(to * RATE as f64) as usize]));
        let (one, two, none) = (loud(22.0, 27.0), loud(31.0, 36.0), loud(18.5, 19.5));
        assert!((one - two).abs() <= 3.0 && none <= one - 40.0, "voices {one:.1} and {two:.1} dB, in between {none:.1}");
        let mut left: Vec<_> = std::fs::read_dir(dir.path()).unwrap().map(|f| f.unwrap().file_name()).collect();
        left.sort();
        assert_eq!(left, ["a.wav", "b.wav", "encoder.txt", "mix.wav", "out.wav"]); // the encoder leaves its notes
    }
}
