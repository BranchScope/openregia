//! Looks for each voice in the recording: when it is on air, and how much later it is heard. What somebody says with the microphone closed,
//! or while they wait to be put through, is on their tape and not in the recording: it must never come out.

use crate::sound::{SMALL, Small};
use crate::{HOP, Job, SIZE, conj, db, power, share, times};
use base::fourier::{Complex, transform};
use std::io;
use std::path::PathBuf;

/// What one person said, on their own microphone, from before they went on air until after.
#[derive(Default)]
pub struct Voice {
    pub file: PathBuf,
    /// For each frame of the recording, how many samples later than here it is heard there.
    pub lag: Vec<isize>,
    /// It is in the recording.
    pub on: Vec<bool>,
    pub gain: f64,
    /// How loud each frame is.
    pub total: Vec<f64>,
    /// What never stops, band by band, a second at a time.
    pub noise: Vec<Vec<f64>>,
    /// What the plan gives to each frame, from 0 to 1,
    pub open: Vec<f64>,
    /// and how much louder it is made, in dB.
    pub level: Vec<f64>,
}

/// A second and a half of a voice.
const HEARD: usize = 1 << 14;
const LONG: isize = HEARD as isize;
const EARLY: isize = SMALL as isize;
/// How much the right place stands out: by chance nothing goes beyond six.
const SHARP: f64 = 9.0;
/// A third of a second: is it there, and how strong.
const PIECE: usize = 4096;
const STEP: usize = 1024;
/// Samples the delay may move by.
const LOOSE: isize = 60;

pub fn find(j: &Job, frames: usize, said: &mut dyn FnMut(f64)) -> io::Result<Vec<Voice>> {
    let mix = Small::of(&j.mix, &j.dir)?;
    let (mut vs, n) = (vec![], j.voices.len() as f64);
    for (i, file) in j.voices.iter().enumerate() {
        let tape = Small::of(file, &j.dir)?;
        if let Some(v) = place(&mix, &tape, frames, &mut |p| said((i as f64 + p) / n)) {
            vs.push(Voice { file: file.clone(), ..v });
        }
    }
    Ok(vs)
}

/// Slides a second and a half of a voice over n samples of the recording, which begin `before` it. Only when things happen counts, not how loud
/// they are: the music does not hide it. It gives the best delay between two, and how much it stands out.
fn seek(mix: &Small, tape: &Small, at: isize, before: isize, n: usize, from: isize, to: isize) -> (isize, f64) {
    let (mut x, mut y) = (vec![0.0; HEARD], vec![0.0; n]);
    tape.read(at, &mut x);
    mix.read(at - before, &mut y);
    x.resize(n, 0.0);
    let mut a: Vec<Complex> = x.iter().map(|v| Complex::new(*v, 0.0)).collect();
    let mut b: Vec<Complex> = y.iter().map(|v| Complex::new(*v, 0.0)).collect();
    transform(&mut a);
    transform(&mut b);
    for (i, (a, b)) in a.iter_mut().zip(&b).enumerate() {
        let c = *a * conj(*b);
        let (m, hz) = (c.re.hypot(c.im), i.min(n - i) * SMALL / n);
        *a = if !(200..=4500).contains(&hz) || m == 0.0 { Complex::default() } else { times(c, 1.0 / m) };
    }
    transform(&mut a);
    let (mut best, mut sum) = ((before + from) as usize, 0.0);
    for i in 0..n - HEARD {
        sum += a[i].re * a[i].re;
        if i as isize >= before + from && i as isize <= before + to && a[i].re > a[best].re {
            best = i;
        }
    }
    (best as isize - before, a[best].re / (sum / (n - HEARD) as f64 + 1e-12).sqrt())
}

/// A moment of a tape, and how much later it is heard in the recording.
#[derive(Clone, Copy)]
struct Seen {
    at: isize,
    lag: isize,
}

fn roughly(mix: &Small, tape: &Small, usual: f64, off: isize) -> Vec<Seen> {
    let (mut all, mut x) = (vec![], vec![0.0; HEARD]);
    for at in (0..tape.len).step_by(2 * HEARD) {
        tape.read(at, &mut x);
        if db(power(&x)) < usual - 8.0 {
            continue;
        }
        let (lag, clear) = seek(mix, tape, at, EARLY - off, 4 * HEARD, off - EARLY, off + 3 * LONG - EARLY - 1);
        if clear > SHARP {
            all.push(Seen { at, lag });
        }
    }
    // The ones around have to agree.
    let agree = |(i, p): (usize, &Seen)| {
        let around = i.saturating_sub(4)..all.len().min(i + 5);
        let near = around.filter(|k| *k != i && (all[*k].lag - p.lag).abs() < EARLY / 20).count();
        (near > 1 || near > 0 && all.len() < 4).then_some(*p)
    };
    all.iter().enumerate().filter_map(agree).collect()
}

/// Looks for a few pieces of a tape in the whole recording.
fn elsewhere(mix: &Small, tape: &Small, usual: f64) -> Vec<Seen> {
    let (mut x, mut tried, mut at) = (vec![0.0; HEARD], 0, 0);
    while at < tape.len && tried < 6 {
        tape.read(at, &mut x);
        if db(power(&x)) < usual - 3.0 {
            at += LONG;
            continue;
        }
        let (mut off, mut most) = (0, SHARP);
        for from in (0..mix.len).step_by(3 * HEARD) {
            let (lag, clear) = seek(mix, tape, at, at - from, 4 * HEARD, from - at, from - at + 3 * LONG - 1);
            if clear > most {
                (off, most) = (lag, clear);
            }
        }
        if most > SHARP {
            let sure = roughly(mix, tape, usual, off);
            if sure.len() > 1 {
                return sure;
            }
        }
        at += tape.len / 8 + LONG;
        tried += 1;
    }
    vec![]
}

/// Where exactly a piece is, and how strong.
#[derive(Clone, Copy, Default)]
struct Found {
    lag: isize,
    gain: f64,
    /// How strong the two are.
    voice: f64,
    mix: f64,
}

/// None: this voice was never on air.
pub fn place(mix: &Small, tape: &Small, frames: usize, said: &mut dyn FnMut(f64)) -> Option<Voice> {
    let mut x = vec![0.0; PIECE];
    let loud: Vec<f64> = (0..tape.len / PIECE as isize)
        .map(|i| {
            tape.read(i * PIECE as isize, &mut x);
            power(&x)
        })
        .collect();
    let mean = loud.iter().sum::<f64>() / loud.len().max(1) as f64;
    if mean < 1e-8 {
        return None;
    }
    let usual = db(share(loud.into_iter().filter(|p| *p >= mean).collect(), 0.5)); // of who talks, when they do

    // First, roughly how late it is, every few seconds.
    let mut sure = roughly(mix, tape, usual, 0);
    if sure.len() < 2 {
        sure = elsewhere(mix, tape, usual); // a show that was broken off: the voices begin again with its second part
    }
    if sure.len() < 2 {
        return None;
    }

    // Then, piece by piece, where exactly it is and how strong.
    let n = frames * HOP / 4 / STEP + 1;
    let (mut l, mut gains, mut m) = (vec![Found::default(); n], vec![], vec![0.0; PIECE + 2 * LOOSE as usize]);
    let (mut lag, mut k) = (sure[0].lag, 0);
    for (i, f) in l.iter_mut().enumerate() {
        if i % 256 == 0 {
            said(0.1 + 0.9 * i as f64 / n as f64);
        }
        let at = (i * STEP) as isize; // of the recording
        let far = |s: &Seen| (s.at + s.lag - at).abs();
        while k + 1 < sure.len() && far(&sure[k + 1]) <= far(&sure[k]) {
            k += 1;
        }
        if (lag - sure[k].lag).abs() > LOOSE / 2 {
            lag = sure[k].lag;
        }
        f.lag = lag;
        tape.read(at - lag, &mut x);
        let e = power(&x) * PIECE as f64;
        if db(e / PIECE as f64) < usual - 16.0 {
            continue;
        }
        mix.read(at - LOOSE, &mut m);
        let all = power(&m) * PIECE as f64;
        let fit = |to: isize| {
            let (mut best, mut most) = (0, 0.0);
            for d in -to..=to {
                let c = x.iter().zip(&m[(LOOSE + d) as usize..]).map(|(a, b)| a * b).sum::<f64>();
                if c > most {
                    (best, most) = (d, c);
                }
            }
            (best, most)
        };
        let (mut d, mut c) = fit(3);
        if c * c < 0.3 * e * all {
            let (d2, c2) = fit(LOOSE);
            if c2 > c * 1.1 {
                (d, c) = (d2, c2);
            }
        }
        *f = Found { lag: lag + d, gain: c / e, voice: e, mix: all };
        if c * c > 0.1 * e * all {
            lag += d;
            gains.push(c / e);
        }
    }
    if gains.len() < 5 {
        return None;
    }
    let gain = share(gains, 0.6);

    // Whether it is on air. Under music, and next to a note of it, anything looks a little like a voice: unless the voice is what is heard most,
    // it takes a longer look. One that is missed is only cleaned less, while one too many would be something that nobody had to hear.
    let yes = |(i, f): (usize, &Found)| {
        if gain * gain * f.voice > 0.09 * f.mix {
            let sure = f.gain * f.gain * f.voice > 0.3 * f.mix;
            if sure || f.gain <= gain * 0.55 {
                return sure && f.gain > gain * 0.55;
            }
        }
        let at = (i * STEP) as isize - f.lag + (PIECE / 2) as isize - LONG / 2;
        seek(mix, tape, at, LONG / 2 - f.lag, 2 * HEARD, f.lag - 20, f.lag + 20).1 > 6.0
    };
    let sayers: Vec<(usize, bool)> = l.iter().enumerate().filter(|(_, f)| f.voice != 0.0).map(|(i, f)| (i, yes((i, f)))).collect();
    let (mut on, mut last) = (vec![false; n], None::<(usize, bool)>);
    for (k, (i, _)) in sayers.iter().enumerate() {
        let around = &sayers[k.saturating_sub(2)..sayers.len().min(k + 3)];
        let is = around.iter().filter(|o| o.1).count() * 2 > around.len();
        let from = match last {
            Some((at, true)) if is => at,                                    // in between nobody spoke
            _ if is => last.map_or(0, |x| x.0 + 1).max(i.saturating_sub(3)), // the first word begins softly
            _ => *i,
        };
        on[from..=*i].fill(is);
        last = Some((*i, is));
    }
    // The piece around each frame.
    let around = |f: usize| (((f * HOP + SIZE / 2) as isize - 2 * PIECE as isize) / 4 / STEP as isize).clamp(0, n as isize - 1) as usize;
    let (lag, on) = (0..frames).map(around).map(|i| (l[i].lag * 4, on[i])).unzip();
    Some(Voice { lag, on, gain, ..Default::default() })
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::RATE;
    use crate::tests::{Dice, babble, pcm};
    use std::f64::consts::PI;

    /// Somebody talks for a minute, and is on air only for some of it, later than on their tape and under music.
    #[test]
    fn found_when_on_air_and_only_then() {
        let n = 60 * SMALL;
        let (said, mut r, dir) = (babble(1, SMALL, n, 0.2), Dice(3), tempfile::tempdir().unwrap());
        let music: Vec<f64> = (0..n)
            .map(|i| i as f64 / SMALL as f64)
            .map(|s| 0.1 * (2.0 * PI * 220.0 * s).sin() + 0.1 * (2.0 * PI * 331.0 * s * (1.0 + 0.0001 * s)).sin() + 0.02 * (r.roll() * 2.0 - 1.0))
            .collect();
        let tape = |name: &str, x: &[f64]| {
            let at = dir.path().join(name);
            std::fs::write(&at, pcm(x)).unwrap();
            Small::at(at).unwrap()
        };
        let on_air = |s: f64| s > 10.0 && s < 25.0 || s > 40.0 && s < 52.0;
        let small = SMALL as isize;
        for late in [small / 4, 3 * small, -small / 2, 20 * small] {
            let mix: Vec<f64> = (0..n as isize + late.max(0))
                .map(|i| {
                    let k = i - late;
                    let here = k >= 0 && k < n as isize && on_air(k as f64 / SMALL as f64);
                    music[i as usize % n] + if here { 0.5 * said[k as usize] } else { 0.0 }
                })
                .collect();
            let frames = mix.len() * 4 / HOP;
            let v = place(&tape("mix", &mix), &tape("said", &said), frames, &mut |_| {}).unwrap_or_else(|| panic!("{late}: not found"));
            let mut wrong = 0;
            for (f, on) in v.on.iter().enumerate() {
                let s = (f * HOP + SIZE / 2) as f64 / RATE as f64 - late as f64 / SMALL as f64;
                if [10.0, 25.0, 40.0, 52.0].iter().any(|e: &f64| (s - e).abs() < 0.5) {
                    continue;
                }
                wrong += usize::from(*on != on_air(s));
                assert!(!*on || !on_air(s) || (v.lag[f] - late * 4).abs() <= 12, "{late}: at {s:.1} s it is {} samples late", v.lag[f]);
            }
            assert_eq!(wrong, 0, "{late}: frames wrong of {frames}");
            assert!((0.45..=0.55).contains(&v.gain), "{late}: gain {:.2}", v.gain);
        }
        let place = |mix: &[f64], said: &[f64]| place(&tape("mix", mix), &tape("said", said), n * 4 / HOP, &mut |_| {});
        assert!(place(&music, &said).is_none(), "somebody who was never on air was found");
        assert!(place(&music, &vec![0.0; n]).is_none(), "silence was found");
    }
}
