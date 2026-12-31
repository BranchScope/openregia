//! Turns the sound into the height of the bars.

use crate::{BANDS, Bars, RATE};
use base::fourier::{Complex, hann, transform};
use std::sync::LazyLock;

/// Samples looked at together.
pub const WINDOW: usize = 2048;

static FADE: LazyLock<Vec<f64>> = LazyLock::new(|| hann(WINDOW));
/// Where each bar begins: from 45 Hz to 14 kHz, each one a bit higher than the previous.
static EDGES: LazyLock<[usize; BANDS + 1]> = LazyLock::new(|| {
    let mut e = std::array::from_fn(|i| (45.0 * (14000.0f64 / 45.0).powf(i as f64 / BANDS as f64) * WINDOW as f64 / RATE as f64) as usize);
    for i in 1..e.len() {
        e[i] = e[i].max(e[i - 1] + 1);
    }
    e
});

pub struct Meter {
    /// Read at every step, not every second one: the bars must fall as fast.
    quick: bool,
    last: Vec<f64>,
    levels: Bars,
    work: Vec<Complex>,
}

impl Meter {
    pub fn new(quick: bool) -> Meter {
        Meter { quick, last: vec![0.0; WINDOW], levels: [0.0; BANDS], work: vec![Complex::default(); WINDOW] }
    }

    pub fn add(&mut self, pcm: &[[i16; 2]]) {
        let pcm = &pcm[pcm.len().saturating_sub(WINDOW)..];
        self.last.copy_within(pcm.len().., 0);
        let from = WINDOW - pcm.len();
        self.last[from..].iter_mut().zip(pcm).for_each(|(to, [l, r])| *to = (*l as f64 + *r as f64) / 65536.0);
    }

    pub fn measure(&mut self) -> Bars {
        for ((to, v), k) in self.work.iter_mut().zip(&self.last).zip(FADE.iter()) {
            *to = Complex::new(v * k, 0.0);
        }
        transform(&mut self.work);
        let (rise, fall) = if self.quick { (1.0 - 0.3f64.sqrt(), 0.0275) } else { (0.7, 0.055) };
        let whole = (WINDOW / 4 * (WINDOW / 4)) as f64;
        for (b, old) in self.levels.iter_mut().enumerate() {
            let p = self.work[EDGES[b]..EDGES[b + 1]].iter().map(|c| c.power()).fold(0.0, f64::max);
            let db = 10.0 * (p / whole + 1e-18).log10() + 15.0 * b as f64 / BANDS as f64; // high notes carry less energy
            let v = ((db + 58.0) / 54.0).clamp(0.0, 1.0) as f32;
            *old = if v < *old { v.max(*old - fall as f32) } else { *old + (v - *old) * rise as f32 };
        }
        self.levels
    }
}
