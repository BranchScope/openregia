//! What makes a station sound the same from a track to another: automatic volume, compressor, limiter, Stereo Tool.

use crate::ear::{ByEar, Ear};
use crate::{Frame, RATE, from_db, power};
use serde::{Deserialize, Serialize};
use std::collections::VecDeque;
use std::ffi::{CString, c_char, c_int, c_void};

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Processing {
    #[default]
    None,
    Soft,
    Radio,
    Voice,
    Ear(Ear),
    StereoTool {
        library: String,
        key: String,
        preset: String,
    },
}

pub struct Chain {
    how: Processing,
    effects: Effects,
    /// What is going away, and how many samples it still has.
    old: Option<(Effects, usize)>,
    spare: Vec<Frame>,
}

type Effects = Vec<Box<dyn Effect>>;

/// Samples in which a sound takes the place of another.
const JOIN: usize = RATE / 20;

pub(crate) trait Effect: Send {
    fn apply(&mut self, sound: &mut [Frame]);

    /// Takes other numbers without beginning again. No: it cannot.
    fn tune(&mut self, _e: &Ear) -> bool {
        false
    }
}

impl Chain {
    pub fn new(p: &Processing) -> Chain {
        Chain { how: p.clone(), effects: Chain::made_of(p), old: None, spare: vec![] }
    }

    fn made_of(p: &Processing) -> Effects {
        let agc = |target, up, down, low, high| Box::new(Normalizer::new(target, up, down, low, high)) as Box<dyn Effect>;
        let comp = |threshold, ratio, attack, release, knee, gain| Box::new(Compressor::new(threshold, ratio, attack, release, knee, gain)) as Box<dyn Effect>;
        match p {
            Processing::Ear(e) => vec![Box::new(ByEar::new(e))],
            Processing::None => vec![],
            Processing::Soft => vec![agc(-15.0, 8.0, 1.0, -6.0, 6.0), comp(-1.5, 20.0, 5.0, 80.0, 1.0, 0.0)],
            Processing::Radio => vec![agc(-14.0, 4.0, 0.5, -8.0, 8.0), comp(-18.0, 3.0, 15.0, 180.0, 4.0, 4.0), comp(-1.0, 20.0, 3.0, 60.0, 1.0, 0.0)],
            Processing::Voice => vec![Box::new(HighPass::new(75.0)), comp(-20.0, 4.0, 8.0, 150.0, 3.0, 5.0), comp(-1.5, 20.0, 3.0, 60.0, 1.0, 0.0)],
            Processing::StereoTool { library, key, preset } => match StereoTool::load(library, key, preset) {
                Ok(s) => vec![Box::new(s)],
                Err(e) => {
                    tracing::error!(err = e, "Stereo Tool does not start: the sound goes out as it is");
                    vec![]
                }
            },
        }
    }

    /// Changes the character while it plays: nobody hears a jump.
    pub fn set(&mut self, p: &Processing) {
        if *p == self.how {
            return;
        }
        let tuned = matches!((p, &self.how), (Processing::Ear(e), Processing::Ear(_)) if self.effects.iter_mut().all(|x| x.tune(e)));
        if !tuned {
            self.old = Some((std::mem::replace(&mut self.effects, Chain::made_of(p)), JOIN));
        }
        self.how = p.clone();
    }

    pub fn apply(&mut self, sound: &mut [Frame]) {
        let mut old = self.old.take();
        if let Some((l, _)) = &mut old {
            self.spare.clear();
            self.spare.extend_from_slice(sound);
            l.iter_mut().for_each(|e| e.apply(&mut self.spare));
        }
        self.effects.iter_mut().for_each(|e| e.apply(sound));
        if let Some((l, left)) = old {
            for (i, (f, o)) in sound.iter_mut().zip(&self.spare).enumerate() {
                let k = left.saturating_sub(i) as f32 / JOIN as f32;
                *f = [o[0] * k + f[0] * (1.0 - k), o[1] * k + f[1] * (1.0 - k)];
            }
            self.old = left.checked_sub(sound.len()).filter(|n| *n > 0).map(|n| (l, n));
        }
    }
}

/// Brings the sound towards a volume, quickly when it is too loud and slowly when it is too quiet. It goes on from a track to the next:
/// beginning again at each one, as Liquidsoap does, makes the volume jump.
pub(crate) struct Normalizer {
    /// It lets the sound go as it is.
    resting: bool,
    target: f64,
    up: f64,
    down: f64,
    low: f64,
    high: f64,
    gain: f64,
    recent: VecDeque<(usize, f64)>, // power of the last half a second, a block each
    held: usize,
    sum: f64,
}

impl Normalizer {
    const WINDOW: usize = RATE / 2;
    const THRESHOLD: f64 = 0.01; // -40 dB: under it the sound is a pause, not a quiet track

    pub fn rest(&mut self, on: bool) {
        self.resting = on;
    }

    pub fn aim(&mut self, db: f64) {
        self.target = from_db(db);
    }

    pub fn new(target: f64, up: f64, down: f64, low: f64, high: f64) -> Self {
        Normalizer { resting: false, target: from_db(target), up, down, low: from_db(low), high: from_db(high), gain: 1.0, recent: VecDeque::new(), held: 0, sum: 0.0 }
    }
}

impl Effect for Normalizer {
    fn apply(&mut self, sound: &mut [Frame]) {
        let n = sound.len();
        let p = power(sound) * n as f64;
        self.recent.push_back((n, p));
        self.held += n;
        self.sum += p;
        while self.held > Self::WINDOW && self.recent.len() > 1 {
            let (n, p) = self.recent.pop_front().unwrap();
            self.held -= n;
            self.sum -= p;
        }
        let rms = (self.sum.max(0.0) / self.held as f64).sqrt();
        let before = self.gain;
        if self.resting {
            if before == 1.0 {
                return;
            }
            self.gain += (1.0 - (-(n as f64) / RATE as f64 / 0.2).exp()) * (1.0 - before);
            if (self.gain - 1.0).abs() < 1e-5 {
                self.gain = 1.0;
            }
        } else if rms >= Self::THRESHOLD {
            let slow = if self.gain * rms <= self.target { self.up } else { self.down };
            let k = 1.0 - (-(n as f64) / RATE as f64 / slow).exp();
            self.gain = (self.gain + k * (self.target / rms - self.gain)).clamp(self.low, self.high);
        }
        let (mut g, step) = (before as f32, ((self.gain - before) / n as f64) as f32); // no steps between a block and the next
        for f in sound {
            f[0] *= g;
            f[1] *= g;
            g += step;
        }
    }
}

/// Makes the loud parts less loud. With a high ratio it is a limiter.
pub(crate) struct Compressor {
    threshold: f32,
    slope: f32,
    attack: f32,
    release: f32,
    knee: f32,
    makeup: f32,
    gain: f32, // dB
}

impl Compressor {
    pub fn new(threshold: f64, ratio: f64, attack: f64, release: f64, knee: f64, makeup: f64) -> Self {
        let mut c = Compressor { threshold: 0.0, slope: 0.0, attack: 0.0, release: 0.0, knee: knee as f32, makeup: 0.0, gain: 0.0 };
        c.set(threshold, ratio, attack, release, makeup);
        c
    }

    /// Other numbers: the sound goes on.
    pub fn set(&mut self, threshold: f64, ratio: f64, attack: f64, release: f64, makeup: f64) {
        let k = |ms: f64| (1.0 - (-1.0 / (ms / 1000.0 * RATE as f64)).exp()) as f32;
        (self.threshold, self.slope, self.makeup) = (threshold as f32, (1.0 / ratio - 1.0) as f32, makeup as f32);
        (self.attack, self.release) = (k(attack), k(release));
    }
}

impl Effect for Compressor {
    fn apply(&mut self, sound: &mut [Frame]) {
        const TO_DB: f32 = 20.0 * std::f32::consts::LOG10_2;
        let (quiet, half) = (10f32.powf((self.threshold - self.knee / 2.0) / 20.0), self.knee / 2.0);
        for f in sound {
            let x = f[0].abs().max(f[1].abs());
            let target = if x <= quiet {
                0.0
            } else {
                let over = x.log2() * TO_DB - self.threshold;
                if over < half { self.slope * (over + half) * (over + half) / (2.0 * self.knee) } else { self.slope * over }
            };
            self.gain += (if self.gain > target { self.attack } else { self.release }) * (target - self.gain);
            let g = ((self.gain + self.makeup) / TO_DB).exp2();
            f[0] *= g;
            f[1] *= g;
        }
    }
}

/// Takes away what is under a frequency (Butterworth, second order).
struct HighPass {
    b: [f64; 3],
    a: [f64; 2],
    s: [[f64; 2]; 2],
}

impl HighPass {
    fn new(hz: f64) -> Self {
        let w = std::f64::consts::TAU * hz / RATE as f64;
        let (sin, cos) = w.sin_cos();
        let alpha = sin / std::f64::consts::SQRT_2;
        let a0 = 1.0 + alpha;
        HighPass { b: [(1.0 + cos) / 2.0 / a0, -(1.0 + cos) / a0, (1.0 + cos) / 2.0 / a0], a: [-2.0 * cos / a0, (1.0 - alpha) / a0], s: [[0.0; 2]; 2] }
    }
}

impl Effect for HighPass {
    fn apply(&mut self, sound: &mut [Frame]) {
        for f in sound {
            for (v, s) in f.iter_mut().zip(&mut self.s) {
                let x = *v as f64;
                let y = self.b[0] * x + s[0];
                s[0] = self.b[1] * x - self.a[0] * y + s[1];
                s[1] = self.b[2] * x - self.a[1] * y;
                *v = y as f32;
            }
        }
    }
}

/// The program of Thimeo, for whoever has it: a library that is loaded only when asked.
struct StereoTool {
    process: unsafe extern "C" fn(*mut c_void, *mut f32, i32, i32, i32),
    delete: unsafe extern "C" fn(*mut c_void),
    it: *mut c_void,
    _library: libloading::Library, // last: it goes away after what uses it
}

// SAFETY: one thread at a time uses it, and the library keeps nothing for each thread.
unsafe impl Send for StereoTool {}

impl StereoTool {
    fn load(library: &str, key: &str, preset: &str) -> Result<StereoTool, String> {
        let text = |s: &str| CString::new(s).map_err(|e| e.to_string());
        let (key, file) = (text(key)?, text(preset)?);
        const ALL_SETTINGS: c_int = 16383;
        // SAFETY: the names and the arguments are those of the header that comes with the library.
        unsafe {
            let l = libloading::Library::new(library).map_err(|e| e.to_string())?;
            let create = *l.get::<unsafe extern "C" fn(*const c_char) -> *mut c_void>(b"stereoTool_Create").map_err(|e| e.to_string())?;
            let delete = *l.get::<unsafe extern "C" fn(*mut c_void)>(b"stereoTool_Delete").map_err(|e| e.to_string())?;
            let preset = *l.get::<unsafe extern "C" fn(*mut c_void, *const c_char, c_int) -> bool>(b"stereoTool_LoadPreset").map_err(|e| e.to_string())?;
            let process = *l.get::<unsafe extern "C" fn(*mut c_void, *mut f32, i32, i32, i32)>(b"stereoTool_Process").map_err(|e| e.to_string())?;
            let it = create(key.as_ptr());
            if it.is_null() {
                return Err("the library does not start".into());
            }
            let s = StereoTool { process, delete, it, _library: l };
            if !file.is_empty() && !preset(it, file.as_ptr(), ALL_SETTINGS) {
                return Err("the preset cannot be read".into());
            }
            Ok(s)
        }
    }
}

impl Effect for StereoTool {
    fn apply(&mut self, sound: &mut [Frame]) {
        // SAFETY: the samples are one after the other, two for each moment.
        unsafe { (self.process)(self.it, sound.as_mut_ptr().cast(), sound.len() as i32, 2, RATE as i32) }
    }
}

impl Drop for StereoTool {
    fn drop(&mut self) {
        // SAFETY: made by the same library, still loaded.
        unsafe { (self.delete)(self.it) }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::to_db;

    fn tone(db: f64, seconds: usize) -> Vec<Frame> {
        let a = from_db(db) as f32;
        (0..seconds * RATE).map(|i| [a * (std::f32::consts::TAU * 440.0 * (i % 4410) as f32 / RATE as f32).sin(); 2]).collect()
    }

    fn level(mut s: Vec<Frame>, p: &Processing) -> f64 {
        let mut c = Chain::new(p);
        for b in s.chunks_mut(441) {
            c.apply(b);
        }
        to_db(power(&s[s.len() - RATE..]).sqrt())
    }

    #[test]
    fn quiet_and_loud_get_closer() {
        for p in [Processing::Soft, Processing::Radio, Processing::Voice] {
            let (quiet, loud) = (level(tone(-24.0, 40), &p), level(tone(-1.0, 40), &p));
            assert!(loud - quiet < 14.0, "{p:?}: {quiet:.1} and {loud:.1} dB");
            assert!(loud < -3.0, "{p:?}: {loud:.1} dB");
        }
        assert!((level(tone(-24.0, 5), &Processing::None) + 27.0).abs() < 0.1);
    }

    #[test]
    fn a_limiter_stops_at_its_threshold() {
        let mut s = tone(0.0, 2);
        Compressor::new(-1.5, 20.0, 3.0, 60.0, 1.0, 0.0).apply(&mut s);
        let peak = s[RATE..].iter().fold(0f32, |m, f| m.max(f[0].abs()));
        assert!((to_db(peak as f64) + 1.45).abs() < 0.4, "{}", to_db(peak as f64));
    }
}
