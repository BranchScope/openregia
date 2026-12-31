use crate::{Fail, Result};
use rand::rngs::StdRng;
use rand::{Rng, SeedableRng};
use std::f64::consts::TAU;
use std::path::Path;

/// A track made on the fly: original music, free of rights, handy to try the station before uploading a real library.
#[derive(Clone, Debug)]
pub struct DemoTrack {
    pub title: &'static str,
    pub artist: &'static str,
    pub album: &'static str,
    pub genre: &'static str,
    bpm: f64,
    root: f64,
    /// Semitones, and whether the chord is minor.
    chords: [(i32, bool); 4],
    seed: u64,
    bars: usize,
}

const RATE: usize = 44100;

pub fn demo_tracks() -> Vec<DemoTrack> {
    let t = |title, artist, genre, bpm, root, chords, seed, bars| DemoTrack { title, artist, album: "Broadcast Tests", genre, bpm, root, chords, seed, bars };
    let (orchestra, generators) = ("Synthetic Orchestra", "The Generators");
    let (major, minor) = (false, true);
    vec![
        t("Dawn over the Harbor", orchestra, "Ambient", 84.0, 220.0, [(0, minor), (-4, major), (3, major), (-2, major)], 1, 18),
        t("Ring Road at Night", orchestra, "Electronic", 112.0, 196.0, [(0, minor), (5, minor), (-4, major), (-2, major)], 2, 24),
        t("Coffee at Seven", generators, "Lounge", 96.0, 261.6, [(0, major), (9, minor), (5, major), (7, major)], 3, 20),
        t("Sunday Afternoon", generators, "Lounge", 90.0, 233.1, [(0, major), (5, major), (2, minor), (7, major)], 4, 19),
        t("Time Signal", orchestra, "Electronic", 120.0, 174.6, [(0, minor), (3, major), (8, major), (10, major)], 5, 26),
        t("Rain in the Tunnel", "Binary Quartet", "Ambient", 76.0, 207.7, [(0, minor), (8, major), (5, minor), (7, major)], 6, 16),
    ]
}

/// One note: when it starts, how long it lasts, its pitch and volume, where it comes from, and how it begins.
struct Note {
    at: f64,
    long: f64,
    hz: f64,
    volume: f64,
    pan: f64,
    attack: f64,
}

struct Sheet {
    left: Vec<f64>,
    right: Vec<f64>,
}

impl Sheet {
    fn new(seconds: f64) -> Sheet {
        let n = (seconds * RATE as f64) as usize;
        Sheet { left: vec![0.0; n], right: vec![0.0; n] }
    }

    fn add(&mut self, at: f64, long: f64, mut wave: impl FnMut(f64) -> (f64, f64)) {
        let from = (at * RATE as f64) as usize;
        let end = (from + (long * RATE as f64) as usize).min(self.left.len());
        for i in from..end {
            let (l, r) = wave((i - from) as f64 / RATE as f64);
            self.left[i] += l;
            self.right[i] += r;
        }
    }

    fn note(&mut self, n: Note, shape: fn(f64) -> f64) {
        self.add(n.at, n.long, |x| {
            let loud = (x / n.attack).min(1.0) * (-2.2 * x / n.long).exp() * ((n.long - x) / 0.05).min(1.0);
            let v = shape(TAU * n.hz * x) * loud * n.volume;
            (v * (1.0 - n.pan), v * n.pan)
        });
    }

    async fn write(self, dst: &Path) -> Result<()> {
        let size = (self.left.len() * 4) as u32;
        let mut b = Vec::with_capacity(44 + size as usize);
        b.extend(b"RIFF");
        b.extend((36 + size).to_le_bytes());
        b.extend(b"WAVEfmt \x10\0\0\0\x01\0\x02\0");
        b.extend((RATE as u32).to_le_bytes());
        b.extend((RATE as u32 * 4).to_le_bytes());
        b.extend(b"\x04\0\x10\0data");
        b.extend(size.to_le_bytes());
        for (l, r) in self.left.iter().zip(&self.right) {
            for v in [l, r] {
                b.extend((((v * 1.3).tanh() * 30000.0) as i16).to_le_bytes());
            }
        }
        Ok(tokio::fs::write(dst, b).await?)
    }
}

fn soft(p: f64) -> f64 {
    p.sin() + 0.25 * (2.0 * p).sin() + 0.08 * (3.0 * p).sin()
}

fn pluck(p: f64) -> f64 {
    p.sin() + 0.4 * (3.0 * p).sin() + 0.15 * (5.0 * p).sin()
}

impl DemoTrack {
    /// Writes it as a stereo WAV.
    pub async fn write(&self, dst: &Path) -> Result<()> {
        let t = self.clone();
        let sheet = tokio::task::spawn_blocking(move || t.play()).await.map_err(|e| Fail::Other(e.to_string()))?;
        sheet.write(dst).await
    }

    fn play(&self) -> Sheet {
        const SCALE: [usize; 8] = [0, 1, 2, 1, 0, 2, 1, 2];
        let mut r = StdRng::seed_from_u64(self.seed);
        let beat = 60.0 / self.bpm;
        let bar = beat * 4.0;
        let mut s = Sheet::new(bar * self.bars as f64 + 2.0);
        let hz = |semitones: i32| self.root * 2f64.powf(semitones as f64 / 12.0);
        for b in 0..self.bars {
            let at = b as f64 * bar;
            let (root, minor) = self.chords[b % 4];
            let chord = [root, root + if minor { 3 } else { 4 }, root + 7];
            for (i, n) in chord.iter().enumerate() {
                let i = i as f64;
                s.note(Note { at, long: bar * 1.15, hz: hz(*n), volume: 0.10, pan: 0.3 + 0.2 * i, attack: 0.35 }, soft);
                s.note(Note { at, long: bar * 1.15, hz: hz(*n) * 1.004, volume: 0.06, pan: 0.7 - 0.2 * i, attack: 0.5 }, soft);
            }
            s.note(Note { at, long: beat * 1.8, hz: hz(root - 24), volume: 0.26, pan: 0.5, attack: 0.01 }, soft);
            s.note(Note { at: at + 2.5 * beat, long: beat * 1.2, hz: hz(root - 24), volume: 0.2, pan: 0.5, attack: 0.01 }, soft);
            if b >= 2 {
                for i in 0..8 {
                    if r.random::<f64>() < 0.72 {
                        let high = 12 * r.random_range(0..2);
                        let pan = 0.25 + 0.5 * r.random::<f64>();
                        s.note(
                            Note { at: at + i as f64 * beat / 2.0, long: beat * 0.9, hz: hz(chord[SCALE[(i + b) % 8]] + high), volume: 0.12, pan, attack: 0.005 },
                            pluck,
                        );
                    }
                }
            }
            if b >= 4 && b + 2 < self.bars {
                for i in 0..4 {
                    let at = at + i as f64 * beat;
                    s.add(at, 1.0 / 6.0, |x| {
                        let v = (TAU * (48.0 * x + 4.0 * (1.0 - (-30.0 * x).exp()))).sin() * (-18.0 * x).exp() * 0.34;
                        (v, v)
                    });
                    s.add(at + beat / 2.0, 0.04, |x| {
                        let v = r.random_range(-1.0..1.0) * (-130.0 * x).exp() * 0.07;
                        (v, v * 0.8)
                    });
                }
            }
        }
        s
    }
}

/// Writes a short jingle.
pub async fn demo_jingle(dst: &Path) -> Result<()> {
    let mut s = Sheet::new(3.2);
    for (k, n) in [0, 4, 7, 12, 16].iter().enumerate() {
        let (hz, k) = (392.0 * 2f64.powf(*n as f64 / 12.0), k as f64);
        s.add(k * 0.14, 3.2, |x| {
            let v = ((TAU * hz * x).sin() + 0.3 * (2.0 * TAU * hz * x).sin()) * (-2.4 * x).exp() * (x / 0.004).min(1.0) * 0.2;
            (v * (1.0 - 0.15 * k), v * (0.4 + 0.15 * k))
        });
    }
    s.write(dst).await
}
