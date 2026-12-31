//! Notices when nothing can be heard on air.

use crate::{Frame, frames};

const THRESHOLD: f64 = 1e-5; // -50 dB, as a power
const NOISE: f64 = 1.0; // seconds of sound that end a silence

pub struct Silence {
    limit: usize,
    silent: bool,
    count: usize, // how long it has been the opposite
}

impl Silence {
    pub fn new(seconds: f64) -> Silence {
        Silence { limit: frames(seconds), silent: false, count: 0 }
    }

    /// Goes through a block. It answers when something changes: true, silence has begun.
    pub fn hear(&mut self, sound: &[Frame]) -> Option<bool> {
        let (mut l, mut r) = (0f64, 0f64);
        for f in sound {
            l += (f[0] * f[0]) as f64;
            r += (f[1] * f[1]) as f64;
        }
        let noise = l.max(r) > THRESHOLD * sound.len() as f64;
        if noise != self.silent {
            self.count = 0;
            return None;
        }
        self.count += sound.len();
        if self.count <= if self.silent { frames(NOISE) } else { self.limit } {
            return None;
        }
        self.silent = !self.silent;
        self.count = 0;
        Some(self.silent)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn begins_and_ends() {
        let mut s = Silence::new(5.0);
        let mut at = 0.0;
        let mut heard = vec![];
        for (level, long) in [(0.1, 10.0), (0.0, 4.0), (0.1, 2.0), (0.0005, 8.0), (0.1, 0.5), (0.0, 1.0), (0.1, 3.0)] {
            for _ in 0..(long * 100.0) as usize {
                at += 0.01;
                if let Some(on) = s.hear(&[[level; 2]; 441]) {
                    heard.push((on, (at * 10.0f64).round() / 10.0));
                }
            }
        }
        assert_eq!(heard, [(true, 21.0), (false, 26.5)]);
    }
}
