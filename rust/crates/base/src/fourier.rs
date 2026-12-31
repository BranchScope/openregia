//! Tells which frequencies are in a sound.

use std::collections::HashMap;
use std::f64::consts::PI;
use std::ops::{Add, Mul, Sub};
use std::sync::{Arc, LazyLock, RwLock};

#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct Complex {
    pub re: f64,
    pub im: f64,
}

impl Complex {
    pub const fn new(re: f64, im: f64) -> Self {
        Complex { re, im }
    }
    pub fn turn(angle: f64) -> Self {
        Complex::new(angle.cos(), angle.sin())
    }
    /// How strong a frequency is, squared: finding the strongest one does not take the root.
    #[inline]
    pub fn power(self) -> f64 {
        self.re * self.re + self.im * self.im
    }
    pub fn abs(self) -> f64 {
        self.power().sqrt()
    }
}

impl Add for Complex {
    type Output = Complex;
    #[inline]
    fn add(self, o: Complex) -> Complex {
        Complex::new(self.re + o.re, self.im + o.im)
    }
}

impl Sub for Complex {
    type Output = Complex;
    #[inline]
    fn sub(self, o: Complex) -> Complex {
        Complex::new(self.re - o.re, self.im - o.im)
    }
}

impl Mul for Complex {
    type Output = Complex;
    #[inline]
    fn mul(self, o: Complex) -> Complex {
        Complex::new(self.re * o.re - self.im * o.im, self.re * o.im + self.im * o.re)
    }
}

/// The usual window: a piece of sound fades in and out, so its ends don't look like a noise.
pub fn hann(n: usize) -> Vec<f64> {
    (0..n).map(|i| 0.5 - 0.5 * (2.0 * PI * i as f64 / n as f64).cos()).collect()
}

/// Works in place; the length is a power of two.
pub fn transform(a: &mut [Complex]) {
    let n = a.len();
    let mut j = 0;
    for i in 1..n {
        let mut bit = n >> 1;
        while j & bit != 0 {
            j ^= bit;
            bit >>= 1;
        }
        j ^= bit;
        if i < j {
            a.swap(i, j);
        }
    }
    let turns = turns_of(n);
    let mut size = 2;
    while size <= n {
        let (half, every) = (size / 2, n / size);
        for part in a.chunks_exact_mut(size) {
            let (lo, hi) = part.split_at_mut(half);
            for ((l, h), &t) in lo.iter_mut().zip(hi).zip(turns.iter().step_by(every)) {
                let (u, v) = (*l, *h * t);
                *l = u + v;
                *h = u - v;
            }
        }
        size <<= 1;
    }
}

/// The angles of every step, worked out once for each length.
fn turns_of(n: usize) -> Arc<[Complex]> {
    static KNOWN: LazyLock<RwLock<HashMap<usize, Arc<[Complex]>>>> = LazyLock::new(Default::default);
    if let Some(t) = KNOWN.read().unwrap().get(&n) {
        return t.clone();
    }
    let t: Arc<[Complex]> = (0..n / 2).map(|i| Complex::turn(-2.0 * PI * i as f64 / n as f64)).collect();
    KNOWN.write().unwrap().insert(n, t.clone());
    t
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn same_as_the_definition() {
        for n in [2usize, 8, 512] {
            let mut a: Vec<_> = (0..n).map(|i| Complex::new(((i * i) as f64).sin(), 0.0)).collect();
            let want: Vec<_> = (0..n)
                .map(|k| a.iter().enumerate().fold(Complex::default(), |sum, (i, &v)| sum + v * Complex::turn(-2.0 * PI * (i * k % n) as f64 / n as f64)))
                .collect();
            transform(&mut a);
            for (k, (got, want)) in a.iter().zip(&want).enumerate() {
                assert!((*got - *want).abs() < 1e-9, "{n} points, frequency {k}: {got:?}, not {want:?}");
            }
        }
    }
}
