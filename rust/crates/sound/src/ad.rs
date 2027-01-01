//! Prepares a recording that takes the place of another for some listeners: with the character of the station, and in all its qualities.

use crate::dynamics::{Chain, Processing};
use crate::encode::{Codec, encoder};
use crate::{Frame, RATE, SILENCE, bytes_of, frames, from_db, to_16};
use serde::{Deserialize, Serialize};
use std::io::{Error, Result};
use std::path::Path;

/// Samples that the station makes together.
const BLOCK: usize = 1024;
/// Seconds of silence around the recording while it goes through the processing, and how much of it stays before it.
const AROUND: f64 = 0.3;
const BEFORE: f64 = 0.1;
/// The end of what is too long fades in a moment.
const FADE: f64 = 0.05;

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
pub struct Job {
    /// Samples of 16 bits, without silence around them.
    pub from: String,
    /// It lasts this many samples at most, and a moment to fade.
    pub most: usize,
    /// dB.
    pub gain: f64,
    pub processing: Processing,
    pub to: Vec<(Codec, u32, String)>,
}

pub fn make(j: &Job) -> Result<()> {
    let sound = on_air(read(Path::new(&j.from))?, j);
    for (codec, kbps, file) in &j.to {
        std::fs::write(file, encode(&sound, *codec, *kbps).map_err(Error::other)?)?;
    }
    Ok(())
}

fn read(file: &Path) -> Result<Vec<[i16; 2]>> {
    let b = std::fs::read(file)?;
    Ok(b.chunks_exact(4).map(|c| [i16::from_le_bytes([c[0], c[1]]), i16::from_le_bytes([c[2], c[3]])]).collect())
}

/// The sound as the station would give it.
fn on_air(mut raw: Vec<[i16; 2]>, j: &Job) -> Vec<[i16; 2]> {
    let fade = frames(FADE);
    let fades = raw.len() > j.most + fade;
    raw.truncate(j.most + fade);
    let (gain, n, around) = (from_db(j.gain) as f32 / 32768.0, raw.len(), frames(AROUND));
    let once = || {
        let sound = raw.iter().enumerate().map(|(i, f)| {
            let down = if fades { ((n - i - 1) as f32 / fade as f32).min(1.0) } else { 1.0 };
            f.map(|v| v as f32 * gain * down)
        });
        std::iter::repeat_n(SILENCE, around).chain(sound).chain(std::iter::repeat_n(SILENCE, around))
    };
    // Twice: what sets the volume by itself has settled by the second time.
    let mut all: Vec<Frame> = once().chain(once()).collect();
    let mut chain = Chain::new(&j.processing);
    all.chunks_mut(BLOCK).for_each(|b| chain.apply(b));
    let mut out = vec![];
    to_16(&all[n + 2 * around + around - frames(BEFORE)..], &mut out);
    out
}

/// Its frames, one after the other. It ends with half a second of silence.
fn encode(sound: &[[i16; 2]], codec: Codec, kbps: u32) -> std::result::Result<Vec<u8>, String> {
    let (mut e, mut out) = (encoder(codec, kbps)?, vec![]);
    for b in sound.chunks(BLOCK).chain(vec![[0; 2]; RATE / 2].chunks(BLOCK)) {
        e.encode(b, &mut out)?;
    }
    e.settle(&mut out);
    Ok(out.into_iter().flat_map(|p| p.data).collect())
}

/// Writes the samples of a file with silence around them.
pub fn surround(from: &Path, to: &Path, before: usize, after: usize) -> Result<()> {
    write_wav(to, before, &read(from)?, after)
}

/// Writes some samples with silence around them.
pub fn write_wav(to: &Path, before: usize, pcm: &[[i16; 2]], after: usize) -> Result<()> {
    let size = (before + pcm.len() + after) as u32 * 4;
    let mut b = Vec::with_capacity(size as usize + 44);
    b.extend_from_slice(b"RIFF");
    b.extend_from_slice(&(size + 36).to_le_bytes());
    b.extend_from_slice(b"WAVEfmt \x10\0\0\0\x01\0\x02\0");
    for v in [RATE as u32, RATE as u32 * 4, 4 | 16 << 16] {
        b.extend_from_slice(&v.to_le_bytes());
    }
    b.extend_from_slice(b"data");
    b.extend_from_slice(&size.to_le_bytes());
    b.resize(b.len() + before * 4, 0);
    b.extend_from_slice(bytes_of(pcm));
    b.resize(b.len() + after * 4, 0);
    std::fs::write(to, b)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn comes_out_as_on_air() {
        let dir = std::env::temp_dir().join(format!("ad-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let file = |n: &str| dir.join(n).to_string_lossy().into_owned();
        let tone: Vec<[i16; 2]> = (0..RATE * 2).map(|i| [((i as f32 * 0.06).sin() * 8000.0) as i16; 2]).collect();
        std::fs::write(file("raw"), bytes_of(&tone)).unwrap();
        let j = Job { from: file("raw"), most: RATE, gain: 6.0, processing: Processing::Radio, to: vec![(Codec::Mp3, 128, file("mp3"))] };
        let sound = on_air(tone.clone(), &j);
        assert_eq!(sound.len(), frames(BEFORE) + RATE + frames(FADE) + frames(AROUND));
        let loud = |r: std::ops::Range<usize>| sound[r].iter().map(|f| f[0].unsigned_abs()).max().unwrap();
        assert_eq!(loud(0..frames(BEFORE)), 0);
        assert!(loud(frames(BEFORE)..frames(BEFORE) + 2000) > 6000, "its volume has to be right from the start");
        assert!(loud(frames(BEFORE) + RATE + frames(FADE) - 20..sound.len()) < 200);
        make(&j).unwrap();
        let b = std::fs::read(file("mp3")).unwrap();
        assert!((28_000..33_000).contains(&b.len()), "{}", b.len()); // about two seconds

        let wav = dir.join("air.wav");
        write_wav(&wav, 100, &tone, 50).unwrap();
        let all = crate::decode::all(&file("air.wav"), 0.0, 10.0).unwrap();
        assert_eq!(all.len(), 100 + tone.len() + 50);
        std::fs::remove_dir_all(dir).unwrap();
    }
}
