//! Where the singing starts. A voice hardly ever stays on one pitch: it slides into a note and trembles on it, with all its overtones together,
//! and its color changes at every syllable. Keys, plucked strings and drums do neither. A violin or a saxophone that plays alone does both, and
//! is taken for a voice: this is why people can always correct the point.

use crate::{Fail, MINUTE, Result, args, input, run};
use base::fourier::{Complex, hann, transform};
use std::path::Path;

const RATE: usize = 16000;
const SIZE: usize = 1024;
/// 16 ms.
const HOP: usize = 256;
/// Seconds listened to: whoever sings later than that leaves time to talk anyway.
const LISTENED: usize = 180;

/// At what second of a file somebody starts to sing. Negative: nobody was heard.
pub async fn singing(p: &Path) -> Result<f64> {
    let what = args!["-v error -t", LISTENED.to_string(), input(p), "-vn -ac 2 -ar", RATE.to_string(), "-f s16le -"];
    let raw = run("ffmpeg", 3 * MINUTE, what).await?.0;
    let work = move || {
        let side = |at: usize| raw.chunks_exact(4).map(|x| i16::from_le_bytes([x[at], x[at + 1]]) as f64 / 32768.0).collect::<Vec<f64>>();
        first_words(&signs(&side(0), &side(2)))
    };
    tokio::task::spawn_blocking(work).await.map_err(|e| Fail::Other(e.to_string()))
}

/// One of the frequencies that stand out, followed from a step to the next.
#[derive(Clone, Copy, Default)]
struct Overtone {
    hz: f64,
    amp: f64,
    /// The last ones, as logarithms.
    pitch: [f64; 4],
    db: [f64; 4],
    age: usize,
}

/// What a moment has of a voice: how much of the sound slides together, and how much its color changes.
#[derive(Clone, Copy, Default)]
struct Sign {
    slides: f64,
    color: f64,
}

struct Slide {
    by: f64,
    amp: f64,
    slack: f64,
}

fn signs(l: &[f64], r: &[f64]) -> Vec<Sign> {
    const LOW: usize = 13; // from 200 to 4500 Hz
    const HIGH: usize = 288;
    let (win, mut buf) = (hann(SIZE), vec![Complex::default(); SIZE]);
    let mut db = [0.0f64; HIGH + 13];
    let (mut last, mut now) = (Vec::<Overtone>::new(), Vec::<Overtone>::new());
    let mut slides: Vec<Slide> = vec![];
    let step = |i: usize| {
        // The middle of the stereo image and its sides, in one transform.
        for (j, v) in buf.iter_mut().enumerate() {
            let (a, b) = (l[i * HOP + j], r[i * HOP + j]);
            *v = Complex::new((a + b) * win[j] / 2.0, (a - b) * win[j] / 2.0);
        }
        transform(&mut buf);
        for k in 1..db.len() {
            let (x, y) = (buf[k], buf[SIZE - k]);
            db[k] = 10.0 * (Complex::new(x.re + y.re, x.im - y.im).power() / 4.0 + 1e-9).log10();
        }
        now.clear();
        slides.clear();
        for k in LOW..HIGH {
            let (a, b, c) = (db[k - 1], db[k], db[k + 1]);
            if b <= a || b < c || b < -45.0 || b < db[k - 12..k + 13].iter().sum::<f64>() / 25.0 + 5.0 {
                continue;
            }
            let (x, y) = (buf[k], buf[SIZE - k]);
            let side = Complex::new(x.im + y.im, y.re - x.re).power() / 4.0;
            if 10f64.powf(b / 10.0) < 5.0 * side {
                continue; // who sings is in the middle
            }
            let top = (a - c) / (2.0 * (a - 2.0 * b + c)); // between two frequencies
            let mut o = Overtone { hz: (k as f64 + top) * RATE as f64 / SIZE as f64, amp: 10f64.powf(b / 20.0), ..Default::default() };
            let mut near = 0.045;
            for was in &last {
                let d = (was.hz / o.hz).ln().abs();
                if d < near {
                    (near, o.pitch, o.db, o.age) = (d, was.pitch, was.db, was.age + 1);
                }
            }
            o.pitch.copy_within(1.., 0);
            o.db.copy_within(1.., 0);
            (o.pitch[3], o.db[3]) = (o.hz.ln(), b - (a - c) * top / 4.0);
            now.push(o);
        }
        let (mut all, mut sum, mut squares) = (0.0, 0.0, 0.0);
        for o in now.iter().filter(|o| o.age >= 3) {
            let d = (o.db[3] - o.db[0]).clamp(-12.0, 12.0);
            (all, sum, squares) = (all + o.amp, sum + d * o.amp, squares + d * d * o.amp);
            let (by, slack) = (o.pitch[3] - o.pitch[0], 1.5 / o.hz);
            let straight = |j: usize| (o.pitch[j] - o.pitch[0] - by * j as f64 / 3.0).abs() < by.abs() / 3.0 + slack;
            if by.abs() > f64::max(0.012, 3.0 / o.hz) && straight(1) && straight(2) {
                slides.push(Slide { by, amp: o.amp, slack });
            }
        }
        let mut most = 0.0f64;
        for a in &slides {
            let near = || slides.iter().filter(|b| (a.by - b.by).abs() < a.by.abs() / 4.0 + b.slack);
            if near().count() > 1 {
                most = most.max(near().map(|b| b.amp).sum());
            }
        }
        std::mem::swap(&mut last, &mut now);
        if all > 0.0 { Sign { slides: most / all, color: (squares / all - sum * sum / all / all).max(0.0).sqrt() } } else { Sign::default() }
    };
    (0..l.len().saturating_sub(SIZE) / HOP).map(step).collect()
}

/// Finds the moment from which the signs of a voice keep coming, more than the song has of its own. The numbers come from songs made up by a
/// program, with voices whose beginning was known.
fn first_words(signs: &[Sign]) -> f64 {
    const AROUND: usize = 15; // steps: half a second, and four
    const PIECE: usize = 250;
    let n = signs.len();
    if n < PIECE {
        return -1.0;
    }
    let (mut color, mut voice) = (vec![0.0; n + 1], vec![0.0; n + 1]); // running totals
    for (i, s) in signs.iter().enumerate() {
        color[i + 1] = color[i] + s.color;
    }
    for (i, s) in signs.iter().enumerate() {
        let (a, b) = (i.saturating_sub(AROUND), (i + AROUND).min(n));
        let mut weight = [0.0, 0.05, 0.1, 0.2].iter().filter(|step| s.slides > **step).count() as f64 * 0.5;
        if s.slides > 0.4 {
            weight += 1.0;
        }
        voice[i + 1] = voice[i] + weight * (((color[b] - color[a]) / (b - a) as f64 - 2.0) / 1.5).clamp(0.0, 1.0);
    }
    let mut pieces: Vec<f64> = (0..=n - PIECE).step_by(PIECE / 4).map(|a| (voice[a + PIECE] - voice[a]) / PIECE as f64).collect();
    pieces.sort_by(f64::total_cmp);
    let usual = 0.06 + 2.2 * pieces[pieces.len() / 20];
    let (mut sum, mut from) = (0.0, 0);
    for i in 0..n {
        if sum <= 0.0 {
            (sum, from) = (0.0, i);
        }
        sum += voice[i + 1] - voice[i] - usual;
        if sum > 12.0 {
            return (from * HOP) as f64 / RATE as f64;
        }
    }
    -1.0
}

#[cfg(test)]
mod tests {
    use super::*;
    use rand::rngs::StdRng;
    use rand::{Rng, SeedableRng};
    use std::f64::consts::PI;

    /// A track with a bass drum, plucked chords and, from a moment on, somebody who sings: notes reached from below, that tremble, with a new
    /// vowel at each syllable.
    fn sung(long: f64, from: f64) -> (Vec<f64>, Vec<f64>) {
        let (mut rng, rate) = (StdRng::seed_from_u64(7), RATE as f64);
        let n = (long * rate) as usize;
        let (mut l, mut r) = (vec![0.0; n], vec![0.0; n]);
        let mut put = |at: f64, length: f64, v: &mut dyn FnMut(f64) -> f64, right: f64| {
            for i in 0..(length * rate) as usize {
                let (j, x) = ((at * rate) as usize + i, v(i as f64 / rate));
                if j < n {
                    l[j] += x;
                    r[j] += x * right;
                }
            }
        };
        const CHORDS: [[f64; 3]; 3] = [[220.0, 261.63, 329.63], [174.61, 220.0, 261.63], [196.0, 246.94, 293.66]];
        for n in (0..).take_while(|n| *n as f64 * 0.5 < long) {
            let at = n as f64 * 0.5;
            put(at, 0.2, &mut |t| 0.4 * (2.0 * PI * 55.0 * t).sin() * (-t * 18.0).exp(), 1.0);
            for hz in CHORDS[n / 4 % 3] {
                put(at, 0.5, &mut |t| 0.05 * (1..9).map(|k| (2.0 * PI * hz * k as f64 * t).sin() / k as f64).sum::<f64>() * (-t * 5.0).exp(), 0.8);
            }
        }
        if from >= 0.0 {
            const VOWELS: [[f64; 2]; 4] = [[750.0, 1200.0], [300.0, 2300.0], [450.0, 900.0], [500.0, 1800.0]];
            let (mut at, mut n) = (from, 0);
            while at < long {
                let note = 220.0 * 2f64.powf(rng.random_range(0..8) as f64 / 12.0);
                let (length, v, mut phase) = (0.35 + 0.3 * rng.random::<f64>(), VOWELS[rng.random_range(0..4)], 0.0);
                let mut word = |t: f64| {
                    let hz = note * (1.0 - 0.09 * (-t * 14.0).exp() + 0.018 * (2.0 * PI * 5.5 * t).sin());
                    phase += 2.0 * PI * hz / rate;
                    let near = |k: f64, f: f64| (-((k * hz - f) / 160.0).powi(2)).exp();
                    let x: f64 = (1..).map(f64::from).take_while(|k| k * hz < 4500.0).map(|k| (k * phase).sin() * (0.15 / k + near(k, v[0]) + 0.6 * near(k, v[1]))).sum();
                    0.16 * x * f64::min(1.0, (t * 30.0).min((length - t) * 30.0))
                };
                put(at, length, &mut word, 1.0);
                at += length + if n % 6 == 5 { 0.5 } else { 0.0 };
                n += 1;
            }
        }
        (l, r)
    }

    #[test]
    fn where_the_voice_comes() {
        let hear = |long: f64, from: f64| {
            let (l, r) = sung(long, from);
            first_words(&signs(&l, &r))
        };
        for from in [5.0, 12.5, 21.0] {
            let at = hear(60.0, from);
            assert!((at - from).abs() <= 1.0, "the voice comes at {from} s: heard at {at:.2}");
        }
        assert!(hear(60.0, -1.0) < 0.0, "nobody sings");
        assert!(hear(2.0, -1.0) < 0.0, "two seconds are not enough");
        assert!(first_words(&signs(&[], &[])) < 0.0);
    }
}
