//! The sound that somebody sets by ear: six bands of equalizer, a volume that evens out, a compressor for the bass, one for the middle and one
//! for the treble, and a limiter. Its numbers can change while it plays. And the sounds of the addresses that do not sound like their station.

use crate::dynamics::{Chain, Compressor, Effect, Normalizer, Processing};
use crate::{Frame, RATE, SILENCE, from_db};
use serde::{Deserialize, Serialize};
use std::f64::consts::{FRAC_1_SQRT_2, TAU};

/// The centers of the bands of the equalizer, and where the bands of the compressor meet.
pub const HZ: [f64; 6] = [60.0, 150.0, 400.0, 1200.0, 3500.0, 10000.0];
pub const SPLIT: [f64; 2] = [200.0, 3000.0];
/// LUFS, where a station does not bring its tracks to a level of its own.
pub const LEVEL: f64 = -16.0;

#[derive(Clone, Copy, Debug, PartialEq, Serialize, Deserialize)]
pub struct Ear {
    /// dB, from the lowest sounds to the highest.
    pub eq: [f64; 6],
    /// 0 to 10: how much the loud moments come down, for the bass, the middle and the treble.
    pub squeeze: [f64; 3],
    /// 0 to 10: how soon they do.
    pub speed: f64,
    /// dB, before the limiter.
    pub louder: f64,
    /// What is quiet slowly comes up, and what is loud comes down.
    pub even: bool,
    /// How loud the music arrives, in LUFS.
    pub level: f64,
}

impl Default for Ear {
    fn default() -> Self {
        Ear { eq: [0.0; 6], squeeze: [0.0; 3], speed: 0.0, louder: 0.0, even: false, level: LEVEL }
    }
}

/// The numbers that move: equalizer, threshold, ratio and gain of each compressor, attack, release, volume before the limiter.
type Numbers = [f64; 18];

impl Ear {
    fn numbers(&self) -> Numbers {
        let mut n = [0.0; 18];
        n[..6].copy_from_slice(&self.eq);
        for (i, under) in [6.0, 6.0, 14.0].into_iter().enumerate() {
            // There is less in the treble. What comes down is given back: measured, it stays as loud as it was.
            let ratio = 1.0 + 0.3 * self.squeeze[i];
            n[6 + 3 * i..9 + 3 * i].copy_from_slice(&[self.level - under, ratio, 5.6 * (1.0 - 1.0 / ratio)]);
        }
        let slow = |from: f64, to: f64| from * (to / from).powf(self.speed / 10.0);
        n[15..].copy_from_slice(&[slow(40.0, 3.0), slow(400.0, 60.0), self.louder]);
        n
    }
}

/// A filter of the second order, for both sides.
#[derive(Clone, Copy, Default)]
struct Filter {
    b: [f64; 3],
    a: [f64; 2],
    s: [[f64; 2]; 2],
}

enum Kind {
    Low,
    High,
    All,
    Peak(f64),
}

impl Filter {
    fn new(kind: Kind, hz: f64, q: f64) -> Filter {
        let mut f = Filter::default();
        f.set(kind, hz, q);
        f
    }

    /// Other numbers: what it remembers of the sound stays.
    fn set(&mut self, kind: Kind, hz: f64, q: f64) {
        let (sin, cos) = (TAU * hz / RATE as f64).sin_cos();
        let alpha = sin / (2.0 * q);
        let (b, a0, a2) = match kind {
            Kind::Low => ([(1.0 - cos) / 2.0, 1.0 - cos, (1.0 - cos) / 2.0], 1.0 + alpha, 1.0 - alpha),
            Kind::High => ([(1.0 + cos) / 2.0, -1.0 - cos, (1.0 + cos) / 2.0], 1.0 + alpha, 1.0 - alpha),
            Kind::All => ([1.0 - alpha, -2.0 * cos, 1.0 + alpha], 1.0 + alpha, 1.0 - alpha),
            Kind::Peak(db) => {
                let g = 10f64.powf(db / 40.0);
                ([1.0 + alpha * g, -2.0 * cos, 1.0 - alpha * g], 1.0 + alpha / g, 1.0 - alpha / g)
            }
        };
        (self.b, self.a) = (b.map(|v| v / a0), [-2.0 * cos / a0, a2 / a0]);
    }

    #[inline(always)]
    fn next(&mut self, x: [f64; 2]) -> [f64; 2] {
        let (b, a, s) = (&self.b, &self.a, &mut self.s);
        let y = [b[0] * x[0] + s[0][0], b[0] * x[1] + s[0][1]];
        s[0] = [b[1] * x[0] - a[0] * y[0] + s[1][0], b[1] * x[1] - a[0] * y[1] + s[1][1]];
        s[1] = [b[2] * x[0] - a[1] * y[0], b[2] * x[1] - a[1] * y[1]];
        y
    }

    /// It has forgotten the sound, and can rest as long as it changes nothing.
    fn still(&self) -> bool {
        self.s.iter().flatten().all(|v| v.abs() < 1e-9)
    }
}

/// Samples between a step and the next, while the numbers move, and how many steps: a fifth of a second in all. At once they would click.
const STEP: usize = 16;
const STEPS: usize = RATE / 5 / STEP;

/// The bands are divided by filters that, put back together, give what came in: 24 dB an octave, and the same delay for all three.
pub(crate) struct ByEar {
    now: Numbers,
    from: Numbers,
    to: Numbers,
    left: usize,
    eq: [Filter; 6],
    even: Normalizer,
    low: [Filter; 3],
    upper: [Filter; 2],
    middle: [Filter; 2],
    high: [Filter; 2],
    squeeze: [Compressor; 3],
    limiter: Compressor,
    bands: [Vec<Frame>; 3],
}

impl ByEar {
    pub fn new(e: &Ear) -> ByEar {
        let q = FRAC_1_SQRT_2;
        let (low, high) = (|hz| Filter::new(Kind::Low, hz, q), |hz| Filter::new(Kind::High, hz, q));
        let n = e.numbers();
        let mut x = ByEar {
            now: n,
            from: n,
            to: n,
            left: 0,
            eq: [Filter::default(); 6],
            even: Normalizer::new(e.level - 1.0, 6.0, 1.0, to(0.4), to(2.5)),
            low: [low(SPLIT[0]), low(SPLIT[0]), Filter::new(Kind::All, SPLIT[1], q)],
            upper: [high(SPLIT[0]); 2],
            middle: [low(SPLIT[1]); 2],
            high: [high(SPLIT[1]); 2],
            squeeze: std::array::from_fn(|_| Compressor::new(0.0, 1.0, 10.0, 100.0, 6.0, 0.0)),
            limiter: Compressor::new(-1.5, 20.0, 0.3, 80.0, 1.0, 0.0),
            bands: Default::default(),
        };
        x.even.rest(!e.even);
        x.tell();
        x
    }

    /// Gives the numbers to who uses them.
    fn tell(&mut self) {
        let n = &self.now;
        for (i, f) in self.eq.iter_mut().enumerate() {
            f.set(Kind::Peak(n[i]), HZ[i], 0.9);
        }
        for (i, c) in self.squeeze.iter_mut().enumerate() {
            c.set(n[6 + 3 * i], n[7 + 3 * i], n[15], n[16], n[8 + 3 * i]);
        }
    }

    fn piece(&mut self, sound: &mut [Frame]) {
        let mut on: Vec<&mut Filter> = (self.eq.iter_mut().zip(&self.now)).filter(|(f, db)| **db != 0.0 || !f.still()).map(|x| x.0).collect();
        if !on.is_empty() {
            for f in sound.iter_mut() {
                let x = on.iter_mut().fold(f.map(f64::from), |x, b| b.next(x));
                *f = x.map(|v| v as f32);
            }
        }
        self.even.apply(sound);
        self.bands.iter_mut().for_each(|b| b.resize(sound.len(), SILENCE));
        let [low, middle, high] = &mut self.bands;
        for (i, f) in sound.iter().enumerate() {
            let x = f.map(f64::from);
            let all = |l: &mut [Filter], x| l.iter_mut().fold(x, |x, b| b.next(x));
            low[i] = all(&mut self.low, x).map(|v| v as f32);
            let upper = all(&mut self.upper, x);
            middle[i] = all(&mut self.middle, upper).map(|v| v as f32);
            high[i] = all(&mut self.high, upper).map(|v| v as f32);
        }
        for (c, b) in self.squeeze.iter_mut().zip(&mut self.bands) {
            c.apply(b);
        }
        let (louder, [low, middle, high]) = (from_db(self.now[17]) as f32, &self.bands);
        for (i, f) in sound.iter_mut().enumerate() {
            *f = [0, 1].map(|s| (low[i][s] + middle[i][s] + high[i][s]) * louder);
        }
        self.limiter.apply(sound);
    }
}

fn to(gain: f64) -> f64 {
    crate::to_db(gain)
}

impl Effect for ByEar {
    fn apply(&mut self, sound: &mut [Frame]) {
        let mut rest = sound;
        while self.left > 0 && !rest.is_empty() {
            self.left -= 1;
            let k = 1.0 - self.left as f64 / STEPS as f64;
            self.now = std::array::from_fn(|i| if self.left == 0 { self.to[i] } else { self.from[i] + (self.to[i] - self.from[i]) * k });
            self.tell();
            let (a, b) = rest.split_at_mut(STEP.min(rest.len()));
            self.piece(a);
            rest = b;
        }
        if !rest.is_empty() {
            self.piece(rest);
        }
    }

    fn tune(&mut self, e: &Ear) -> bool {
        (self.from, self.to, self.left) = (self.now, e.numbers(), STEPS);
        self.even.rest(!e.even);
        self.even.aim(e.level - 1.0);
        true
    }
}

/// How an address sounds.
#[derive(Clone, Copy, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Tone {
    #[default]
    Station,
    /// Nothing changes the music.
    Plain,
    Ear(Ear),
}

impl Tone {
    /// As the sound of a station that gives it to everybody.
    pub fn processing(&self, station: &Processing) -> Processing {
        match self {
            Tone::Station => station.clone(),
            Tone::Plain => Processing::None,
            Tone::Ear(e) => Processing::Ear(*e),
        }
    }
}

/// Makes the sound of an address, from that of the station and the one that nothing has changed.
pub struct Toner {
    tone: Tone,
    ear: Option<Chain>,
    /// What one heard before, going away.
    left: Option<(Tone, usize)>,
    out: Vec<Frame>,
    other: Vec<Frame>,
}

/// Samples in which a sound takes the place of another.
const JOIN: usize = RATE * 3 / 100;

impl Toner {
    pub fn new(tone: Tone) -> Toner {
        let mut t = Toner { tone: Tone::Station, ear: None, left: None, out: vec![], other: vec![] };
        t.set(tone);
        t.left = None;
        t
    }

    /// It takes the place of the station now.
    pub fn come(&mut self) {
        self.left = Some((Tone::Station, JOIN));
    }

    pub fn set(&mut self, tone: Tone) {
        if tone == self.tone {
            return;
        }
        if let Tone::Ear(e) = tone {
            match &mut self.ear {
                Some(c) => c.set(&Processing::Ear(e)),
                None => self.ear = Some(Chain::new(&Processing::Ear(e))),
            }
        }
        if !matches!((&tone, &self.tone), (Tone::Ear(_), Tone::Ear(_))) {
            self.left = Some((self.tone, JOIN));
        }
        self.tone = tone;
    }

    /// Whether it gives the sound of the station, and nothing else.
    pub fn idle(&self) -> bool {
        self.tone == Tone::Station && self.left.is_none()
    }

    pub fn apply<'a>(&'a mut self, station: &'a [Frame], raw: &'a [Frame]) -> &'a [Frame] {
        if let Some(c) = &mut self.ear {
            // Also when nobody hears it: it is ready for when they do.
            self.out.clear();
            self.out.extend_from_slice(raw);
            c.apply(&mut self.out);
        }
        let Some((old, left)) = self.left.take() else {
            return match self.tone {
                Tone::Station => station,
                Tone::Plain => raw,
                Tone::Ear(_) => &self.out,
            };
        };
        let of = |t: &Tone, i: usize| match t {
            Tone::Station => station[i],
            Tone::Plain => raw[i],
            Tone::Ear(_) => self.out[i],
        };
        self.other = (0..station.len())
            .map(|i| {
                let (a, b, k) = (of(&old, i), of(&self.tone, i), left.saturating_sub(i) as f32 / JOIN as f32);
                [a[0] * k + b[0] * (1.0 - k), a[1] * k + b[1] * (1.0 - k)]
            })
            .collect();
        self.left = left.checked_sub(station.len()).filter(|l| *l > 0).map(|l| (old, l));
        &self.other
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Some tones together, with their levels in dB.
    fn chord(tones: &[(f64, f64)], seconds: f64) -> Vec<Frame> {
        let at = |i: usize| tones.iter().map(|(hz, db)| from_db(*db) * (TAU * hz * i as f64 / RATE as f64).sin()).sum::<f64>() as f32;
        (0..crate::frames(seconds)).map(|i| [at(i); 2]).collect()
    }

    /// How loud a tone is in the last second, in dB.
    fn level(s: &[Frame], hz: f64) -> f64 {
        let s = &s[s.len() - RATE..];
        let (mut a, mut b) = (0.0, 0.0);
        for (i, f) in s.iter().enumerate() {
            let (sin, cos) = (TAU * hz * i as f64 / RATE as f64).sin_cos();
            (a, b) = (a + f[0] as f64 * sin, b + f[0] as f64 * cos);
        }
        crate::to_db((a * a + b * b).sqrt() * 2.0 / RATE as f64)
    }

    fn through(e: Ear, mut s: Vec<Frame>) -> Vec<Frame> {
        let mut c = Chain::new(&Processing::Ear(e));
        s.chunks_mut(1024).for_each(|b| c.apply(b));
        s
    }

    #[test]
    fn nothing_moved_nothing_changes() {
        let tones = [(60.0, -20.0), (200.0, -20.0), (1000.0, -22.0), (3000.0, -24.0), (9000.0, -26.0)];
        let out = through(Ear::default(), chord(&tones, 2.0));
        for (hz, db) in tones {
            assert!((level(&out, hz) - db).abs() < 0.05, "{hz}: {} instead of {db}", level(&out, hz));
        }
    }

    #[test]
    fn each_slider_moves_its_band() {
        for (i, hz) in HZ.into_iter().enumerate() {
            let mut e = Ear::default();
            e.eq[i] = 6.0;
            let up = level(&through(e, chord(&[(hz, -24.0)], 2.0)), hz);
            e.eq[i] = -12.0;
            let down = level(&through(e, chord(&[(hz, -24.0)], 2.0)), hz);
            assert!((up + 18.0).abs() < 0.1 && (down + 36.0).abs() < 0.1, "{hz}: {up} and {down}");
        }
    }

    #[test]
    fn never_over_the_top() {
        let e = Ear { eq: [6.0; 6], squeeze: [10.0; 3], speed: 10.0, louder: 8.0, even: true, level: LEVEL };
        let out = through(e, chord(&[(80.0, -8.0), (900.0, -9.0), (7000.0, -12.0)], 6.0));
        let top = out[RATE..].iter().fold(0f32, |m, f| m.max(f[0].abs()));
        assert!(top < 1.0, "{top}");
    }

    #[test]
    fn it_moves_without_a_click() {
        let mut s = chord(&[(300.0, -20.0)], 2.0);
        let mut c = Chain::new(&Processing::Ear(Ear::default()));
        for (i, b) in s.chunks_mut(1024).enumerate() {
            if i == 40 {
                c.set(&Processing::Ear(Ear { eq: [-12.0, 6.0, 9.0, 0.0, 0.0, -9.0], louder: 3.0, ..Default::default() }));
            }
            c.apply(b);
        }
        let bend = |s: &[Frame]| s.windows(3).map(|w| (w[2][0] - 2.0 * w[1][0] + w[0][0]).abs()).fold(0.0, f32::max);
        let (before, moving, after) = (bend(&s[20000..40000]), bend(&s[40900..52000]), bend(&s[60000..]));
        assert!(moving <= before.max(after) * 1.6, "{before} {moving} {after}");
        assert!(level(&s, 300.0) > -16.0);
    }

    #[test]
    fn an_address_goes_from_a_sound_to_another() {
        let (station, raw) = (vec![[0.5; 2]; 4096], vec![[0.1; 2]; 4096]);
        let mut t = Toner::new(Tone::Plain);
        assert_eq!(t.apply(&station, &raw)[0], [0.1; 2]);
        t.set(Tone::Station);
        assert!(!t.idle());
        let out = t.apply(&station, &raw).to_vec();
        assert!(out[0][0] < 0.11 && out[4095][0] == 0.5 && out.windows(2).all(|w| (w[1][0] - w[0][0]).abs() < 0.001));
        assert!(t.idle());
    }
}
