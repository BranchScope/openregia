//! Changes the number of samples per second. Every new sample is made of the ones around its place, weighed by the usual
//! windowed sine; the weights are worked out once for each pair of rates.

use crate::Frame;
use std::collections::HashMap;
use std::f64::consts::PI;
use std::sync::{Arc, LazyLock, Mutex};

const PLACES: usize = 512; // between two samples; in the middle of two places, the weights are too
const TAPS: usize = 64;
const ONE: u64 = 1 << 32;

pub struct Resampler {
    step: u64, // how many samples of the old rate for each new one, with 32 bits after the point
    weights: Arc<Weights>,
    kept: Vec<Frame>,
    at: u64, // of the next new sample, from the first one kept
}

struct Weights {
    taps: usize,
    table: Vec<f32>, // taps for each place, plus one place more
}

fn bessel(x: f64) -> f64 {
    let (mut sum, mut part) = (1.0, 1.0);
    for i in 1..40 {
        part *= (x / 2.0 / i as f64).powi(2);
        sum += part;
    }
    sum
}

/// `cut` is the highest frequency to keep, over the highest that the old rate can hold.
fn weights(cut: f64) -> Arc<Weights> {
    static KNOWN: LazyLock<Mutex<HashMap<u64, Arc<Weights>>>> = LazyLock::new(Default::default);
    let mut known = KNOWN.lock().unwrap();
    known
        .entry(cut.to_bits())
        .or_insert_with(|| {
            let taps = ((TAPS as f64 / cut).ceil() as usize).next_multiple_of(8);
            let half = taps as f64 / 2.0;
            let mut table = vec![0f32; (PLACES + 1) * taps];
            let mut w = vec![0f64; taps];
            for (p, to) in table.chunks_exact_mut(taps).enumerate() {
                for (i, w) in w.iter_mut().enumerate() {
                    let x = i as f64 - (half - 1.0) - p as f64 / PLACES as f64;
                    let edge = x / half;
                    let sinc = if x == 0.0 { 1.0 } else { (PI * x * cut).sin() / (PI * x * cut) };
                    *w = if edge.abs() < 1.0 { sinc * bessel(9.0 * (1.0 - edge * edge).sqrt()) } else { 0.0 };
                }
                let sum: f64 = w.iter().sum();
                for (to, w) in to.iter_mut().zip(&w) {
                    *to = (w / sum) as f32;
                }
            }
            Arc::new(Weights { taps, table })
        })
        .clone()
}

impl Resampler {
    pub fn new(from: usize, to: usize) -> Resampler {
        // A little below the limit, so that what is above does not come back as another note.
        let cut = if to < from { to as f64 / from as f64 * 0.97 } else { 0.97 };
        let weights = weights(cut);
        let kept = vec![[0.0; 2]; weights.taps / 2 - 1]; // silence before the beginning, so that nothing arrives later than it did
        let mut r = Resampler { step: 0, weights, kept, at: 0 };
        r.set_ratio(from as f64 / to as f64);
        r
    }

    /// How many samples of the old rate make one of the new. It may change along the way: a little faster, a little slower.
    pub fn set_ratio(&mut self, ratio: f64) {
        self.step = (ratio * ONE as f64).round() as u64;
    }

    pub fn push(&mut self, sound: &[Frame], out: &mut Vec<Frame>) {
        self.kept.extend_from_slice(sound);
        let taps = self.weights.taps;
        out.reserve((sound.len() as u64 * ONE / self.step.max(1)) as usize + 2);
        loop {
            let first = (self.at >> 32) as usize;
            if first + taps > self.kept.len() {
                break;
            }
            let place = (self.at & (ONE - 1)) as f64 / ONE as f64 * PLACES as f64;
            let p = place as usize;
            let b = (place - p as f64) as f32;
            let lo = &self.weights.table[p * taps..(p + 1) * taps];
            let hi = &self.weights.table[(p + 1) * taps..(p + 2) * taps];
            out.push(mix(&self.kept[first..first + taps], lo, hi, b));
            self.at += self.step;
        }
        let gone = ((self.at >> 32) as usize).min(self.kept.len());
        self.kept.drain(..gone);
        self.at -= (gone as u64) << 32;
    }

    /// Hands over what is left at the end of the sound.
    pub fn finish(&mut self, out: &mut Vec<Frame>) {
        self.push(&vec![[0.0; 2]; self.weights.taps / 2], out);
    }
}

#[inline]
fn mix(sound: &[Frame], lo: &[f32], hi: &[f32], b: f32) -> Frame {
    const N: usize = 8;
    let (mut l, mut r) = ([0f32; N], [0f32; N]);
    for ((s, lo), hi) in sound.chunks_exact(N).zip(lo.chunks_exact(N)).zip(hi.chunks_exact(N)) {
        for i in 0..N {
            let w = lo[i] + (hi[i] - lo[i]) * b;
            l[i] += s[i][0] * w;
            r[i] += s[i][1] * w;
        }
    }
    [l.iter().sum(), r.iter().sum()]
}

#[cfg(test)]
mod tests {
    use super::*;

    fn tone(hz: f64, rate: usize, n: usize) -> Vec<Frame> {
        (0..n).map(|i| [(2.0 * PI * hz * i as f64 / rate as f64).sin() as f32 * 0.5; 2]).collect()
    }

    #[test]
    fn a_tone_stays_the_same() {
        for (from, to) in [(48000, 44100), (22050, 44100), (96000, 44100), (44100, 48000), (8000, 44100)] {
            for hz in [220.0, 3000.0] {
                let mut r = Resampler::new(from, to);
                let mut out = Vec::new();
                for part in tone(hz, from, from).chunks(777) {
                    r.push(part, &mut out);
                }
                r.finish(&mut out);
                assert!(out.len().abs_diff(to) <= 2, "{from} to {to}: {} samples", out.len());
                let want = tone(hz, to, to);
                let worst = (200..to - 200).map(|i| (out[i][0] - want[i][0]).abs()).fold(0.0, f32::max);
                assert!(worst < 2e-4, "{from} to {to}, {hz} Hz: off by {worst}"); // under what 12 bits can tell
            }
        }
    }

    #[test]
    fn what_does_not_fit_disappears() {
        let mut r = Resampler::new(96000, 44100);
        let mut out = Vec::new();
        r.push(&tone(30000.0, 96000, 96000), &mut out);
        assert!(crate::power(&out[500..]).sqrt() < 1e-3, "{}", crate::power(&out[500..]).sqrt());
    }
}
