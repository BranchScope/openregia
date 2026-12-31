//! Measures how loud the sound of a station is while it goes out, by ITU-R BS.1770.

use std::f64::consts::PI;

const RATE: f64 = 44100.0;
const BLOCK: usize = 4410; // a tenth of a second
/// What silence reads, in dB.
pub const FLOOR: f64 = -90.0;

/// One tenth of a second of sound.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Reading {
    /// Highest samples, in dB below full scale.
    pub left: f64,
    pub right: f64,
    /// Of the last three seconds, in LUFS.
    pub loudness: f64,
    /// Samples at full scale so far: many in a row mean the sound is cut.
    pub full: i64,
}

#[derive(Clone, Copy, Default)]
struct Biquad {
    b: [f64; 3],
    a: [f64; 2],
    s: [f64; 2],
}

impl Biquad {
    #[inline]
    fn next(&mut self, x: f64) -> f64 {
        let y = self.b[0] * x + self.s[0];
        self.s[0] = self.b[1] * x - self.a[0] * y + self.s[1];
        self.s[1] = self.b[2] * x - self.a[1] * y;
        y
    }
}

/// The two filters of the standard, worked out for this sample rate.
fn filters() -> (Biquad, Biquad) {
    let (f0, g, q) = (1681.974450955533, 3.999843853973347, 0.7071752369554196);
    let k = (PI * f0 / RATE).tan();
    let vh = 10f64.powf(g / 20.0);
    let vb = vh.powf(0.4996667741545416);
    let a0 = 1.0 + k / q + k * k;
    let shelf = Biquad {
        b: [(vh + vb * k / q + k * k) / a0, 2.0 * (k * k - vh) / a0, (vh - vb * k / q + k * k) / a0],
        a: [2.0 * (k * k - 1.0) / a0, (1.0 - k / q + k * k) / a0],
        s: [0.0; 2],
    };
    let (f1, q1) = (38.13547087602444, 0.5003270373238773);
    let k = (PI * f1 / RATE).tan();
    let a0 = 1.0 + k / q1 + k * k;
    let high = Biquad { b: [1.0, -2.0, 1.0], a: [2.0 * (k * k - 1.0) / a0, (1.0 - k / q1 + k * k) / a0], s: [0.0; 2] };
    (shelf, high)
}

struct Channel {
    shelf: Biquad,
    high: Biquad,
    peak: f64,
    sum: f64,
}

/// Give it samples of 16 bits, in stereo, 44100 per second.
pub struct Meter {
    ch: [Channel; 2],
    n: usize,
    recent: [f64; 30], // power of the last three seconds, a tenth each
    at: usize,
    filled: usize,
    now: Reading,
}

impl Default for Meter {
    fn default() -> Self {
        let ch = || {
            let (shelf, high) = filters();
            Channel { shelf, high, peak: 0.0, sum: 0.0 }
        };
        Meter { ch: [ch(), ch()], n: 0, recent: [0.0; 30], at: 0, filled: 0, now: Reading { left: FLOOR, right: FLOOR, loudness: FLOOR, full: 0 } }
    }
}

impl Meter {
    pub fn now(&self) -> Reading {
        self.now
    }

    /// Goes through some sound, and hands over every reading that is ready.
    pub fn add(&mut self, pcm: &[[i16; 2]], mut each: impl FnMut(Reading)) {
        for frame in pcm {
            for (c, &s) in self.ch.iter_mut().zip(frame) {
                if s == i16::MAX || s == i16::MIN {
                    self.now.full += 1;
                }
                let x = s as f64 / 32768.0;
                c.peak = c.peak.max(x.abs());
                let y = c.high.next(c.shelf.next(x));
                c.sum += y * y;
            }
            self.n += 1;
            if self.n == BLOCK {
                self.close();
                each(self.now);
            }
        }
    }

    fn close(&mut self) {
        self.recent[self.at] = (self.ch[0].sum + self.ch[1].sum) / BLOCK as f64;
        self.at = (self.at + 1) % self.recent.len();
        self.filled = (self.filled + 1).min(self.recent.len());
        let sum: f64 = self.recent[..self.filled].iter().sum();
        self.now.left = db(20.0, self.ch[0].peak);
        self.now.right = db(20.0, self.ch[1].peak);
        self.now.loudness = FLOOR.max(db(10.0, sum / self.filled as f64) - 0.691);
        for c in &mut self.ch {
            c.peak = 0.0;
            c.sum = 0.0;
        }
        self.n = 0;
    }
}

fn db(k: f64, v: f64) -> f64 {
    if v <= 0.0 { FLOOR } else { FLOOR.max(k * v.log10()) }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn tone(hz: f64, amp: f64, seconds: usize) -> Vec<[i16; 2]> {
        (0..seconds * 44100)
            .map(|i| {
                let s = (amp * 32767.0 * (2.0 * PI * hz * i as f64 / RATE).sin()).round() as i16;
                [s, s]
            })
            .collect()
    }

    #[test]
    fn loudness() {
        let mut m = Meter::default();
        assert_eq!(m.now().loudness, FLOOR, "silence at the start");
        m.add(&tone(997.0, 0.1, 4), |_| {}); // by the standard, in stereo this reads -20 LUFS
        let r = m.now();
        assert!((r.loudness + 20.0).abs() < 0.1 && (r.left + 20.0).abs() < 0.05 && (r.right + 20.0).abs() < 0.05 && r.full == 0, "{r:?}");
        m.add(&tone(997.0, 1.0, 1), |_| {});
        assert!(m.now().left > -0.01 && m.now().full > 0, "{:?}", m.now());
    }
}
