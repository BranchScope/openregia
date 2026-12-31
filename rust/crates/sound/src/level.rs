//! Measures how loud a station is while it goes out, following ITU-R BS.1770.

use crate::RATE;
use std::f64::consts::PI;

const BLOCK: usize = RATE / 10; // a tenth of a second
/// What silence reads, in dB.
pub const FLOOR: f64 = -90.0;

/// One tenth of a second of sound.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Reading {
    /// The highest samples, in dB below full scale.
    pub left: f64,
    pub right: f64,
    /// Of the last three seconds, in LUFS.
    pub loudness: f64,
    /// Samples at full scale so far: many in a row mean the sound is cut.
    pub full: i64,
}

impl Default for Reading {
    fn default() -> Self {
        Reading { left: FLOOR, right: FLOOR, loudness: FLOOR, full: 0 }
    }
}

#[derive(Clone, Copy, Default)]
struct Biquad {
    b: [f64; 3],
    a: [f64; 2],
    x: [f64; 2],
    y: [f64; 2],
}

impl Biquad {
    fn next(&mut self, x: f64) -> f64 {
        let y = self.b[0] * x + self.b[1] * self.x[0] + self.b[2] * self.x[1] - self.a[0] * self.y[0] - self.a[1] * self.y[1];
        (self.x, self.y) = ([x, self.x[0]], [y, self.y[0]]);
        y
    }
}

/// The two filters of the standard, worked out for this sample rate.
fn filters() -> [Biquad; 2] {
    let (f, g, q) = (1681.974450955533, 3.999843853973347, 0.7071752369554196);
    let k = (PI * f / RATE as f64).tan();
    let vh = 10f64.powf(g / 20.0);
    let vb = vh.powf(0.4996667741545416);
    let n = 1.0 + k / q + k * k;
    let shelf = Biquad {
        b: [(vh + vb * k / q + k * k) / n, 2.0 * (k * k - vh) / n, (vh - vb * k / q + k * k) / n],
        a: [2.0 * (k * k - 1.0) / n, (1.0 - k / q + k * k) / n],
        ..Default::default()
    };
    let (f, q) = (38.13547087602444, 0.5003270373238773);
    let k = (PI * f / RATE as f64).tan();
    let n = 1.0 + k / q + k * k;
    let high = Biquad { b: [1.0, -2.0, 1.0], a: [2.0 * (k * k - 1.0) / n, (1.0 - k / q + k * k) / n], ..Default::default() };
    [shelf, high]
}

#[derive(Clone, Copy)]
struct Channel {
    filters: [Biquad; 2],
    peak: f64,
    sum: f64,
}

pub struct Meter {
    ch: [Channel; 2],
    n: usize,
    recent: [f64; 30], // power of the last three seconds, a tenth each
    filled: usize,
    now: Reading,
}

impl Default for Meter {
    fn default() -> Self {
        Meter { ch: [Channel { filters: filters(), peak: 0.0, sum: 0.0 }; 2], n: 0, recent: [0.0; 30], filled: 0, now: Reading::default() }
    }
}

fn db(k: f64, v: f64) -> f64 {
    if v <= 0.0 { FLOOR } else { FLOOR.max(k * v.log10()) }
}

impl Meter {
    /// Takes samples, and gives a reading for each tenth of a second that they complete.
    pub fn add(&mut self, pcm: &[[i16; 2]], mut each: impl FnMut(Reading)) {
        for f in pcm {
            for (c, s) in self.ch.iter_mut().zip(f) {
                self.now.full += (*s == i16::MAX || *s == i16::MIN) as i64;
                let x = *s as f64 / 32768.0;
                c.peak = c.peak.max(x.abs());
                let y = c.filters[0].next(x);
                let y = c.filters[1].next(y);
                c.sum += y * y;
            }
            self.n += 1;
            if self.n == BLOCK {
                self.recent.rotate_right(1);
                self.recent[0] = (self.ch[0].sum + self.ch[1].sum) / BLOCK as f64;
                self.filled = (self.filled + 1).min(self.recent.len());
                let mean = self.recent[..self.filled].iter().sum::<f64>() / self.filled as f64;
                (self.now.left, self.now.right) = (db(20.0, self.ch[0].peak), db(20.0, self.ch[1].peak));
                self.now.loudness = FLOOR.max(db(10.0, mean) - 0.691);
                self.ch.iter_mut().for_each(|c| (c.peak, c.sum) = (0.0, 0.0));
                self.n = 0;
                each(self.now);
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_known_tone() {
        // The standard says that a tone of 997 Hz at -20 dB on both sides reads -20 LUFS.
        let a = 32768.0 * 10f64.powf(-1.0);
        let tone: Vec<_> = (0..RATE * 4).map(|i| [((2.0 * PI * 997.0 * i as f64 / RATE as f64).sin() * a) as i16; 2]).collect();
        let (mut m, mut all) = (Meter::default(), vec![]);
        m.add(&tone, |r| all.push(r));
        let r = all.last().unwrap();
        assert_eq!(all.len(), 40);
        assert!((r.loudness + 20.0).abs() < 0.1 && (r.left + 20.0).abs() < 0.1 && r.full == 0, "{r:?}");
        m.add(&[[i16::MAX, i16::MIN]; RATE], |r| all.push(r));
        assert_eq!(all.last().unwrap().full, 2 * RATE as i64);
        let mut m = Meter::default();
        m.add(&[[0, 0]; RATE], |r| assert_eq!(r, Reading::default()));
    }
}
