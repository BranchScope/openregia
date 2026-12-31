use crate::{Fail, Result, samples};
use base::fourier::{Complex, hann, transform};
use serde::Serialize;
use std::path::Path;
use std::time::Duration;

/// What a DJ needs to know about a track: how fast it goes, in which key, and where its beats are when it starts and when it ends.
/// Times are in seconds from the beginning of the file.
#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct Tempo {
    pub bpm: f64,
    /// Such as "C" or "Am", empty when nobody can tell.
    pub key: String,
    /// The first beat that is easy to hear, and the time between two beats there.
    pub r#in: f64,
    pub in_period: f64,
    /// A beat near the end.
    pub out: f64,
    pub out_period: f64,
    /// Until when the beats go on.
    pub out_end: f64,
    /// Both ends have beats one can count on.
    pub steady: bool,
}

const RATE: usize = 11025;
const HOP: usize = 128;
const WINDOW: usize = 512;
/// Seconds of a step.
const STEP: f64 = HOP as f64 / RATE as f64;
/// A beat shows up as soon as it enters the window, this long before it is in the middle.
const EARLY: f64 = 0.028;

/// Finds the tempo and the key of a track. `from` and `to` are where it starts and ends on air.
pub async fn measure(p: &Path, from: f64, to: f64) -> Result<Tempo> {
    let mut pcm = vec![];
    let read = samples(p, RATE as u32, 1200, |s| pcm.extend(s.iter().map(|v| *v as f64 / 32768.0)));
    tokio::time::timeout(Duration::from_secs(300), read).await.map_err(|_| Fail::Other("ffmpeg: it took too long".into()))??;
    tokio::task::spawn_blocking(move || tempo_of(&pcm, from, to)).await.map_err(|e| Fail::Other(e.to_string()))?
}

fn tempo_of(pcm: &[f64], from: f64, to: f64) -> Result<Tempo> {
    let long = pcm.len() as f64 / RATE as f64;
    let to = if to <= from || to > long { long } else { to };
    if to - from < 20.0 {
        return Err(Fail::Other("too short to have a tempo".into()));
    }
    let on = onsets(pcm);
    let (a, b) = ((from / STEP) as usize, ((to / STEP) as usize).min(on.len()));
    let guess = beat_period(&on[a..b]);
    if guess == 0.0 {
        return Err(Fail::Other("no beat".into()));
    }
    let mut t = Tempo { key: key_of(&pcm[(from * RATE as f64) as usize..((to * RATE as f64) as usize).min(pcm.len())]), ..Tempo::default() };
    // Three pieces: the beginning, the end, and the one in the middle that gives the tempo people read.
    let half = ((30.0 / STEP) as usize).min((b - a) / 2);
    let (_, mid, _) = grid(&on[a + (b - a) / 2 - half / 2..a + (b - a) / 2 + half / 2], guess);
    t.bpm = (600.0 / mid).round() / 10.0;
    let near = |p: f64| (p - mid).abs() / mid < 0.02;
    let step = (4.0 / STEP) as usize; // how much of an intro without beats can be left out at a time
    let piece = (16.0 / STEP) as usize;
    let good = |i: usize| Some(grid(&on[i..i + piece], guess)).filter(|(_, p, sure)| *sure > 1.9 && near(*p)).map(|(first, p, _)| (i as f64 * STEP + first + EARLY, p));
    let start = (0..=2).map(|n| a + n * step).take_while(|i| i + piece <= b).find_map(good);
    let end = (0..=6).map_while(|n| b.checked_sub(n * step + piece).filter(|i| *i >= a)).find_map(|i| good(i).map(|(at, p)| (at, p, (i + piece) as f64 * STEP)));
    t.steady = start.is_some() && end.is_some();
    (t.r#in, t.in_period) = start.unwrap_or_default();
    (t.out, t.out_period, t.out_end) = end.unwrap_or_default();
    Ok(t)
}

/// Tells, step by step, how much new sound begins: the beats are where it does.
fn onsets(pcm: &[f64]) -> Vec<f64> {
    let n = pcm.len().saturating_sub(WINDOW) / HOP;
    let (mut all, mut bass) = (vec![0.0; n], vec![0.0; n]);
    let w = hann(WINDOW);
    let mut buf = vec![Complex::default(); WINDOW];
    let mut last = [0.0; WINDOW / 2];
    for i in 0..n {
        for (j, b) in buf.iter_mut().enumerate() {
            *b = Complex::new(pcm[i * HOP + j] * w[j], 0.0);
        }
        transform(&mut buf);
        for k in 1..WINDOW / 2 {
            let now = (200.0 * buf[k].abs() / WINDOW as f64).ln_1p();
            let d = now - last[k];
            last[k] = now;
            if d > 0.0 && i > 0 {
                all[i] += d;
                if k < 8 {
                    bass[i] += d; // up to 160 Hz
                }
            }
        }
    }
    // The bass drum decides where the beat is, more than what plays between a beat and the next.
    let (mut all, bass) = (stands_out(&all), stands_out(&bass));
    let (x, y) = (all.iter().sum::<f64>() / n as f64, bass.iter().sum::<f64>() / n as f64);
    for (a, b) in all.iter_mut().zip(&bass) {
        if x > 0.0 {
            *a /= x;
        }
        if y > 0.0 {
            *a += 2.5 * b / y;
        }
    }
    all
}

/// Leaves only what is above its surroundings.
fn stands_out(l: &[f64]) -> Vec<f64> {
    const AROUND: usize = 43;
    let (mut flat, mut sum) = (vec![0.0; l.len()], 0.0);
    for i in 0..l.len() {
        sum += l[i];
        if i >= 2 * AROUND {
            sum -= l[i - 2 * AROUND];
        }
        if i >= AROUND {
            flat[i - AROUND] = (l[i - AROUND] - sum / (i + 1).min(2 * AROUND) as f64).max(0.0);
        }
    }
    flat
}

/// The time between two beats, in seconds, from how the sound repeats itself.
fn beat_period(on: &[f64]) -> f64 {
    let (lo, hi) = ((60.0 / 185.0 / STEP) as usize, (60.0 / 62.0 / STEP) as usize);
    if on.len() < hi * 8 {
        return 0.0;
    }
    let mut score = vec![0.0; hi * 4 + 2];
    for (lag, s) in score.iter_mut().enumerate().skip(lo) {
        *s = on[lag..].iter().zip(on).map(|(a, b)| a * b).sum::<f64>() / (on.len() - lag) as f64;
    }
    let top = |r: std::ops::RangeInclusive<usize>| score[r].iter().copied().fold(f64::MIN, f64::max);
    let (mut best, mut most) = (0, 0.0);
    for (lag, &own) in score.iter().enumerate().take(hi + 1).skip(lo) {
        let d = (60.0 / (lag as f64 * STEP) / 122.0).log2();
        let v = (own + 0.5 * top(2 * lag - 1..=2 * lag + 1) + 0.25 * top(4 * lag - 2..=4 * lag + 1)) * (-0.5 * d * d / (0.65 * 0.65)).exp();
        if v > most {
            (best, most) = (lag, v);
        }
    }
    best as f64 * STEP
}

/// Lays evenly spaced beats over a piece of a track: the first one, the time between them, and how much more happens on the beats than
/// elsewhere.
fn grid(on: &[f64], guess: f64) -> (f64, f64, f64) {
    let mean = on.iter().sum::<f64>() / on.len().max(1) as f64;
    if mean == 0.0 || guess == 0.0 {
        return (0.0, guess, 0.0);
    }
    let at = |x: f64| {
        let x = x / STEP;
        if x < 0.0 || x as usize + 1 >= on.len() {
            return 0.0;
        }
        let (i, f) = (x as usize, x.fract());
        on[i] * (1.0 - f) + on[i + 1] * f
    };
    let long = on.len() as f64 * STEP;
    let mut best = (0.0, 0.0, 0.0);
    let mut look = |from: f64, to: f64, step: f64, phases: Option<(f64, f64)>, fine: f64| {
        let mut p = from;
        while p <= to {
            let (mut ph, end) = phases.unwrap_or((0.0, p));
            while ph < end {
                let (mut s, mut n, mut x) = (0.0, 0, ph);
                while x < long {
                    s += at(x) + 0.5 * (at(x - STEP) + at(x + STEP));
                    n += 1;
                    x += p;
                }
                let v = s / n.max(1) as f64 / 2.0 / mean;
                if v > best.2 {
                    best = (ph, p, v);
                }
                ph += fine;
            }
            p += step;
        }
        best
    };
    let (f, p, _) = look(guess * 0.975, guess * 1.025, guess * 0.0015, None, STEP);
    look(p * 0.9985, p * 1.0015, p * 0.00015, Some(((f - STEP * 1.5).max(0.0), f + STEP * 1.5)), STEP / 4.0)
}

/// The keys as they sound to people, from the experiments of Krumhansl and Kessler.
const MAJOR: [f64; 12] = [6.35, 2.23, 3.48, 2.33, 4.38, 4.09, 2.52, 5.19, 2.39, 3.66, 2.29, 2.88];
const MINOR: [f64; 12] = [6.33, 2.68, 3.52, 5.38, 2.60, 3.53, 2.54, 4.75, 3.98, 2.69, 3.34, 3.17];
const NOTES: [&str; 12] = ["C", "C#", "D", "Eb", "E", "F", "F#", "G", "Ab", "A", "Bb", "B"];

fn key_of(pcm: &[f64]) -> String {
    const SIZE: usize = 4096;
    let w = hann(SIZE);
    let mut buf = vec![Complex::default(); SIZE];
    let mut chroma = [0.0; 12];
    let mut at = 0;
    while at + SIZE <= pcm.len() {
        for (j, b) in buf.iter_mut().enumerate() {
            *b = Complex::new(pcm[at + j] * w[j], 0.0);
        }
        transform(&mut buf);
        let mut here = [0.0; 12];
        for (k, b) in buf.iter().enumerate().take(740).skip(40) {
            // 108 to 2000 Hz
            let note = 12.0 * (k as f64 * RATE as f64 / SIZE as f64 / 261.6256).log2();
            if (note - note.round()).abs() < 0.35 {
                here[(note.round() as i64).rem_euclid(12) as usize] += b.abs();
            }
        }
        let s: f64 = here.iter().sum();
        if s > 0.5 {
            // A quiet moment counts as much as a loud one, silence doesn't.
            for (c, h) in chroma.iter_mut().zip(here) {
                *c += h / s;
            }
        }
        at += SIZE * 2;
    }
    let mut best = (0.35, String::new());
    for (r, note) in NOTES.iter().enumerate() {
        for (profile, low) in [(&MAJOR, ""), (&MINOR, "m")] {
            let c = alike(&chroma, profile, r);
            if c >= best.0 && (c > best.0 || best.1.is_empty()) {
                best = (c, format!("{note}{low}"));
            }
        }
    }
    best.1
}

fn alike(chroma: &[f64; 12], profile: &[f64; 12], root: usize) -> f64 {
    let (ma, mb) = (chroma.iter().sum::<f64>() / 12.0, profile.iter().sum::<f64>() / 12.0);
    let (mut ab, mut aa, mut bb) = (0.0, 0.0, 0.0);
    for i in 0..12 {
        let (x, y) = (chroma[(i + root) % 12] - ma, profile[i] - mb);
        (ab, aa, bb) = (ab + x * y, aa + x * x, bb + y * y);
    }
    if aa == 0.0 { -1.0 } else { ab / (aa * bb).sqrt() }
}

/// How well two keys go together: 0 the same, 1 a neighbor, 2 far apart or unknown.
pub fn near_keys(a: &str, b: &str) -> usize {
    let (Some(x), Some(y)) = (wheel(a), wheel(b)) else { return 2 };
    if x == y {
        return 0;
    }
    let h = (x % 12 + 12 - y % 12) % 12;
    if h == 0 || x / 12 == y / 12 && (h == 1 || h == 11) { 1 } else { 2 } // relative, or one fifth away
}

/// The place of a key on the circle of fifths: minors sit next to the major with the same notes.
fn wheel(k: &str) -> Option<usize> {
    let (k, low) = k.strip_suffix('m').map_or((k, false), |k| (k, true));
    let i = NOTES.iter().position(|n| *n == k)?;
    Some(if low { (i + 3) % 12 * 7 % 12 + 12 } else { i * 7 % 12 })
}

#[cfg(test)]
mod tests {
    use super::*;
    use rand::rngs::StdRng;
    use rand::{Rng, SeedableRng};
    use std::f64::consts::TAU;

    /// Makes up a track: a bass drum on every beat, a hi-hat in between, chords of a key, and some noise.
    fn song(bpm: f64, first: f64, long: f64) -> Vec<f64> {
        const CHORDS: [[f64; 3]; 4] = [[261.63, 329.63, 392.0], [349.23, 440.0, 523.25], [392.0, 493.88, 587.33], [261.63, 329.63, 392.0]];
        let mut r = StdRng::seed_from_u64(1);
        let mut x = vec![0.0; (long * RATE as f64) as usize];
        let p = 60.0 / bpm;
        let mut at = first;
        while at < long {
            for (at, amp, hz, decay) in [(at, 0.7, 55.0, 18.0), (at + p / 2.0, 0.15, 4000.0, 60.0)] {
                let from = (at * RATE as f64) as usize;
                for (i, v) in x.iter_mut().skip(from).take(RATE / 4).enumerate() {
                    let t = i as f64 / RATE as f64;
                    let s = if hz > 3000.0 { r.random_range(-1.0..1.0) } else { (TAU * hz * t).sin() };
                    *v += amp * s * (-t * decay).exp();
                }
            }
            at += p;
        }
        for (i, v) in x.iter_mut().enumerate() {
            let t = i as f64 / RATE as f64;
            *v += CHORDS[(t / (p * 4.0)) as usize % 4].iter().map(|hz| 0.06 * (TAU * hz * t).sin()).sum::<f64>() + 0.01 * r.random_range(-1.0..1.0);
        }
        x
    }

    #[test]
    fn tempo_and_beats() {
        for (bpm, first) in [(124.0, 0.31), (128.0, 1.1), (98.5, 0.6), (140.0, 0.2), (87.0, 0.9), (172.0, 0.4)] {
            let m = tempo_of(&song(bpm, first, 120.0), 0.0, 120.0).unwrap();
            let k = m.bpm / bpm;
            assert!((k - 1.0).abs() < 0.004 || (k - 0.5).abs() < 0.002 || (k - 2.0).abs() < 0.008, "{bpm}: found {}", m.bpm);
            assert!(m.steady && m.key == "C", "{bpm}: {m:?}");
            let p = 60.0 / bpm;
            let off = |at: f64| {
                let d = (at - first).rem_euclid(p);
                d.min(p - d)
            };
            assert!(off(m.r#in) < 0.008 && off(m.out) < 0.008, "{bpm}: beats off by {} and {}", off(m.r#in), off(m.out));
            let last = m.out + ((m.out_end - m.out) / m.out_period).floor() * m.out_period;
            assert!(off(last) < 0.02, "{bpm}: after a while the beats are off by {}", off(last));
        }
        assert!(tempo_of(&vec![0.0; 60 * RATE], 0.0, 60.0).map_or(true, |m| !m.steady), "silence has no beats");
    }

    #[test]
    fn keys_that_go_together() {
        for (a, b, n) in [
            ("C", "C", 0),
            ("C", "Am", 1),
            ("C", "G", 1),
            ("C", "F", 1),
            ("C", "F#", 2),
            ("Am", "Em", 1),
            ("Am", "C", 1),
            ("C", "", 2),
            ("Bb", "Gm", 1),
            ("D", "Bm", 1),
            ("D", "Am", 2),
        ] {
            assert_eq!(near_keys(a, b), n, "{a} and {b}");
        }
    }
}
