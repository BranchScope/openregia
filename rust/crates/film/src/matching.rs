//! Finds a piece of sound inside a longer one. It works at 4000 samples a second.

use crate::RATE;
use base::fourier::{Complex, transform};
use std::ops::Range;

/// The comparison takes one sample out of so many.
pub const SLOW: usize = 12;
pub const RATE_SLOW: usize = RATE / SLOW;

/// Averages stereo sound down to mono. What is not enough for one more sample waits for the next piece: leaving it out would make
/// the sound run faster than it is.
#[derive(Default)]
pub struct Slower {
    sum: i64,
    n: usize,
}

impl Slower {
    pub fn add(&mut self, pcm: &[[i16; 2]], out: &mut Vec<f32>) {
        for [l, r] in pcm {
            self.sum += *l as i64 + *r as i64;
            self.n += 1;
            if self.n == SLOW {
                out.push(self.sum as f32 / (2 * SLOW * 32768) as f32);
                (self.sum, self.n) = (0, 0);
            }
        }
    }
}

/// Where the piece is inside the longer sound, in samples, and how sure it is from 0 to 1. Volume does not matter, so it also works
/// after loudness and processing.
pub fn find(piece: &[f32], sound: &[f32]) -> (usize, f64) {
    search(piece, sound, 0..0)[0]
}

/// The best place of all, and the best one among those that are `near`.
pub fn search(piece: &[f32], sound: &[f32], near: Range<usize>) -> [(usize, f64); 2] {
    let n = piece.len();
    let power = |s: &[f32]| s.iter().map(|v| *v as f64 * *v as f64).sum::<f64>();
    if n == 0 || sound.len() < n || power(piece) / (n as f64) < 1e-6 {
        return [(0, 0.0); 2]; // silence matches everything
    }
    let (own, mut energy) = (power(piece), power(&sound[..n]));
    let mut best = [(0, 0.0); 2];
    for (i, dot) in slide(piece, sound).into_iter().enumerate() {
        if energy > 1e-6 {
            let score = dot / (own * energy).sqrt();
            for (b, here) in best.iter_mut().zip([true, near.contains(&i)]) {
                if here && score > b.1 {
                    *b = (i, score);
                }
            }
        }
        if let Some(next) = sound.get(i + n) {
            energy += *next as f64 * *next as f64 - sound[i] as f64 * sound[i] as f64;
        }
    }
    best
}

/// Multiplies the piece by every part of the sound. Through the frequencies it takes a hundredth of the time.
fn slide(piece: &[f32], sound: &[f32]) -> Vec<f64> {
    let size = (sound.len() + piece.len()).next_power_of_two();
    // Both are real: one goes in the place of the other half of the numbers.
    let mut a = vec![Complex::default(); size];
    a.iter_mut().zip(sound).for_each(|(a, v)| a.re = *v as f64);
    a.iter_mut().zip(piece).for_each(|(a, v)| a.im = *v as f64);
    transform(&mut a);
    let both: Vec<Complex> = (0..size)
        .map(|i| {
            let (x, y) = (a[i], a[(size - i) % size]);
            let sound = Complex::new((x.re + y.re) / 2.0, (x.im - y.im) / 2.0);
            let piece = Complex::new((x.im + y.im) / 2.0, (y.re - x.re) / 2.0);
            let p = sound * Complex::new(piece.re, -piece.im);
            Complex::new(p.re, -p.im) // of the conjugate: it is the way back
        })
        .collect();
    a = both;
    transform(&mut a);
    a[..sound.len() - piece.len() + 1].iter().map(|c| c.re / size as f64).collect()
}

pub fn energy(s: &[f32]) -> f64 {
    s.iter().map(|v| *v as f64 * *v as f64).sum::<f64>() / s.len().max(1) as f64
}

#[cfg(test)]
mod tests {
    use super::*;

    fn random() -> impl FnMut() -> f64 {
        let mut x = 0x2545_f491_4f6c_dd1du64;
        move || {
            x ^= x << 13;
            x ^= x >> 7;
            x ^= x << 17;
            (x >> 11) as f64 / (1u64 << 53) as f64
        }
    }

    #[test]
    fn finds_a_piece_of_sound() {
        let mut r = random();
        let mut v = 0.0;
        let sound: Vec<f32> = (0..4000 * 14)
            .map(|_| {
                v = v * 0.9 + (r() - 0.5) * 0.2;
                v as f32
            })
            .collect();
        // Quieter, squashed and with some noise, as after the sound processing of a station.
        let piece: Vec<f32> = sound[23456..][..10000].iter().map(|v| ((*v as f64 * 2.0).tanh() * 0.3 + (r() - 0.5) * 0.03) as f32).collect();
        let (at, score) = find(&piece, &sound);
        assert!(at == 23456 && score > 0.6, "{at} {score}");
        let other: Vec<f32> = piece.iter().map(|_| (r() - 0.5) as f32).collect();
        assert!(find(&other, &sound).1 < 0.3);
        let (at, score) = find(&sound[4321..5555], &sound[..9000]);
        assert!(at == 4321 && score > 0.999, "{at} {score}");
    }

    #[test]
    fn slides() {
        let mut r = random();
        let sound: Vec<f32> = (0..900).map(|_| r() as f32 - 0.5).collect();
        let piece = &sound[432..555];
        for (i, v) in slide(piece, &sound).into_iter().enumerate() {
            let dot: f64 = piece.iter().zip(&sound[i..]).map(|(a, b)| *a as f64 * *b as f64).sum();
            assert!((dot - v).abs() < 1e-5, "{i}: {dot} {v}");
        }
    }

    #[test]
    fn nothing_is_left_out() {
        let (mut s, mut out) = (Slower::default(), vec![]);
        (0..300).for_each(|_| s.add(&[[0; 2]; crate::STEP], &mut out));
        assert_eq!(out.len(), 10 * RATE_SLOW);
    }
}
