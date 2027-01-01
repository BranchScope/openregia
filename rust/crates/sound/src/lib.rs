//! The sound engine of a station: it mixes tracks, live shows and relayed streams, and encodes the result.
//!
//! It does not know what time it is. Whoever uses it asks for a certain number of samples and gives it the pace: the clock on
//! air, no clock at all in a simulation.

pub mod ad;
pub mod deck;
pub mod decode;
pub mod dynamics;
pub mod ear;
pub mod encode;
pub mod fade;
pub mod fifo;
pub mod level;
pub mod line;
pub mod mixer;
pub mod resample;
pub mod silence;

pub use mixer::{Engine, Event, Settings, Track};

pub const RATE: usize = 44100;
/// A sample for each side.
pub type Frame = [f32; 2];
pub const SILENCE: Frame = [0.0; 2];

pub fn frames(seconds: f64) -> usize {
    (seconds.max(0.0) * RATE as f64).round() as usize
}

pub fn seconds(frames: usize) -> f64 {
    frames as f64 / RATE as f64
}

pub fn from_db(db: f64) -> f64 {
    10f64.powf(db / 20.0)
}

pub fn to_db(v: f64) -> f64 {
    if v <= 0.0 { -200.0 } else { 20.0 * v.log10() }
}

/// The power of some sound, averaged between the two sides.
pub fn power(sound: &[Frame]) -> f64 {
    if sound.is_empty() {
        return 0.0;
    }
    sound.iter().map(|f| (f[0] * f[0] + f[1] * f[1]) as f64).sum::<f64>() / (2 * sound.len()) as f64
}

/// Turns the sound into samples of 16 bits, as the encoders and the listeners of the master want it.
pub fn to_16(sound: &[Frame], out: &mut Vec<[i16; 2]>) {
    out.extend(sound.iter().map(|f| f.map(|v| (v * 32767.0).round_ties_even() as i16))); // the conversion stops at the limits by itself
}

/// The bytes of some samples, as they travel. This program only runs on little-endian computers.
pub fn bytes_of(pcm: &[[i16; 2]]) -> &[u8] {
    // SAFETY: any bytes are good, and an array of samples has no holes.
    unsafe { std::slice::from_raw_parts(pcm.as_ptr().cast(), size_of_val(pcm)) }
}

/// A program that ends together with the thread that starts it, even if nobody has the time to close it.
#[cfg(target_os = "linux")]
pub fn tied(c: &mut std::process::Command) -> &mut std::process::Command {
    use std::os::unix::process::CommandExt;
    // SAFETY: prctl may be called between fork and exec: it does not take memory.
    unsafe {
        c.pre_exec(|| {
            libc::prctl(libc::PR_SET_PDEATHSIG, libc::SIGKILL);
            Ok(())
        })
    }
}
