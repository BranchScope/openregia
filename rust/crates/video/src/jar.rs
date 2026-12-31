//! Holds the sound between the station, which sends it in bursts, and the video, which takes it at a steady pace.

use film::RATE;
use std::collections::VecDeque;
use std::sync::{Mutex, MutexGuard};

/// One second, kept aside against small hiccups.
pub const RESERVE: usize = RATE;
/// Beyond three seconds the oldest sound is dropped.
const MOST: usize = 3 * RATE;

#[derive(Default)]
pub struct Jar(Mutex<State>);

#[derive(Default)]
struct State {
    sound: VecDeque<[i16; 2]>,
    ready: bool, // false until the reserve is full, after silence too
}

impl Jar {
    fn state(&self) -> MutexGuard<'_, State> {
        self.0.lock().unwrap()
    }

    pub fn put(&self, s: &[[i16; 2]]) {
        let mut j = self.state();
        j.sound.extend(s);
        if j.sound.len() > MOST {
            let gone = j.sound.len() - RESERVE;
            j.sound.drain(..gone);
        }
        j.ready |= j.sound.len() >= RESERVE;
    }

    /// Seconds of sound that are waiting.
    pub fn held(&self) -> f64 {
        self.state().sound.len() as f64 / RATE as f64
    }

    /// Fills it, and says whether it is real sound: otherwise it is silence.
    pub fn take(&self, out: &mut [[i16; 2]]) -> bool {
        let mut j = self.state();
        j.ready &= j.sound.len() >= out.len();
        if !j.ready {
            out.fill([0; 2]);
            return false;
        }
        let n = out.len();
        out.iter_mut().zip(j.sound.drain(..n)).for_each(|(o, s)| *o = s);
        true
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn waits_for_the_reserve() {
        let (j, mut out) = (Jar::default(), [[0; 2]; film::STEP]);
        j.put(&[[7; 2]; RESERVE - 1]);
        assert!(!j.take(&mut out), "too early");
        j.put(&[[7; 2]; 10]);
        assert!(j.take(&mut out) && out[0] == [7; 2]);
        let mut n = 0;
        while j.take(&mut out) {
            n += 1;
        }
        assert!((29..=30).contains(&n) && out == [[0; 2]; film::STEP]);
        j.put(&[[7; 2]; film::STEP]);
        assert!(!j.take(&mut out), "after silence the reserve is filled again");
        j.put(&[[1; 2]; 4 * RATE]);
        assert!((j.held() - 1.0).abs() < 1e-6, "too much is dropped: {}", j.held());
    }
}
