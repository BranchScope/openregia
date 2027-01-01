//! The sound of the station before any encoder. The engine writes it, and whoever needs it reads it at their own pace.

use crate::ads::Ad;
use sound::encode::Names;
use sound::{RATE, frames};
use std::collections::VecDeque;
use std::sync::{Arc, Mutex};
use std::thread::Thread;
use std::time::{Duration, Instant};

/// Samples that are made together: as many as an AAC frame holds.
pub const BLOCK: usize = 1024;

/// What people see while some sound plays.
#[derive(Debug, Default, PartialEq)]
pub struct Shown {
    pub text: String,
    pub names: Names,
}

impl Shown {
    pub fn new(names: Names) -> Shown {
        let text = [names.artist.trim(), names.title.trim()].into_iter().filter(|s| !s.is_empty()).collect::<Vec<_>>().join(" - ");
        Shown { text, names }
    }
}

pub struct Block {
    /// The place of its first sample in the broadcast. It never goes back, not even when the station restarts.
    pub from: i64,
    /// When its last sample was ready, in milliseconds.
    pub at: i64,
    pub pcm: Vec<[i16; 2]>,
    pub shown: Arc<Shown>,
    /// The ad that may be on air, when it is not the same everywhere.
    pub ad: Option<Arc<Ad>>,
}

impl Block {
    pub fn till(&self) -> i64 {
        self.from + self.pcm.len() as i64
    }
}

#[derive(Default)]
pub struct Master(Mutex<State>);

#[derive(Default)]
struct State {
    ring: VecDeque<Arc<Block>>,
    at: i64,
    keep: usize,
    on: bool,
    last: Option<Instant>,
    holes: i64,
    silent: Duration,
    waiting: Vec<(i64, Thread)>,
}

/// A gap longer than this means that the station was off, not in trouble.
const OFF: Duration = Duration::from_secs(90);

impl Master {
    /// The station goes on air, or off.
    pub fn set_on(&self, on: bool) {
        let mut s = self.0.lock().unwrap();
        s.on = on;
        if on {
            // The pieces of the automatic quality take their numbers from here.
            s.at = s.at.max(base::Time::now().millis() * RATE as i64 / 1000);
        }
        s.ring.clear();
        s.wake(i64::MAX);
    }

    pub fn on(&self) -> bool {
        self.0.lock().unwrap().on
    }

    /// Sets aside this many seconds.
    pub fn keep(&self, seconds: f64) {
        self.0.lock().unwrap().keep = frames(seconds);
    }

    pub fn push(&self, pcm: Vec<[i16; 2]>, shown: &Arc<Shown>, ad: Option<Arc<Ad>>) {
        let now = Instant::now();
        let mut s = self.0.lock().unwrap();
        if let Some(gap) = s.last.map(|l| now - l).filter(|g| *g >= Duration::from_secs(1) && *g < OFF) {
            s.holes += 1;
            s.silent += gap;
        }
        s.last = Some(now);
        let b = Block { from: s.at, at: base::Time::now().millis(), pcm, shown: shown.clone(), ad };
        s.at = b.till();
        s.ring.push_back(Arc::new(b));
        while s.ring.len() * BLOCK > s.keep + BLOCK {
            s.ring.pop_front();
        }
        let at = s.at;
        s.wake(at);
    }

    /// The place of the sound that has not come yet.
    pub fn place(&self) -> i64 {
        self.0.lock().unwrap().at
    }

    /// The place of the first sample still set aside.
    pub fn oldest(&self) -> i64 {
        let s = self.0.lock().unwrap();
        s.ring.front().map_or(s.at, |b| b.from)
    }

    /// The sound from a place on, once there is some up to `till`. After a while without any, it gives what there is.
    pub fn read(&self, from: i64, till: i64, patience: Duration) -> Vec<Arc<Block>> {
        let late = Instant::now() + patience;
        let mut s = self.0.lock().unwrap();
        loop {
            let now = Instant::now();
            if s.at >= till || now >= late {
                let first = s.ring.partition_point(|b| b.till() <= from);
                return s.ring.range(first..).cloned().collect();
            }
            s.waiting.push((till, std::thread::current()));
            drop(s);
            std::thread::park_timeout(late - now);
            s = self.0.lock().unwrap();
            let me = std::thread::current().id();
            s.waiting.retain(|(_, t)| t.id() != me);
        }
    }

    /// Lets go of whoever is waiting.
    pub fn shake(&self) {
        self.0.lock().unwrap().wake(i64::MAX);
    }

    /// Times that the sound stopped, and for how long in all (milliseconds).
    pub fn trouble(&self) -> (i64, i64) {
        let s = self.0.lock().unwrap();
        (s.holes, s.silent.as_millis() as i64)
    }
}

impl State {
    fn wake(&mut self, at: i64) {
        self.waiting.retain(|(till, t)| {
            let ready = *till <= at;
            if ready {
                t.unpark();
            }
            !ready
        });
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn whoever_waits_is_called_when_there_is_enough() {
        let m = Arc::new(Master::default());
        m.keep(1.0);
        m.set_on(true);
        let start = m.place();
        let reader = {
            let m = m.clone();
            std::thread::spawn(move || m.read(start + 100, start + 5000, Duration::from_secs(5)))
        };
        let shown = Arc::new(Shown::default());
        for _ in 0..100 {
            m.push(vec![[1, 1]; BLOCK], &shown, None);
            std::thread::sleep(Duration::from_micros(200));
        }
        let got = reader.join().unwrap();
        assert!(got[0].from == start && got.last().unwrap().till() >= start + 5000);
        assert!(m.place() - m.oldest() < frames(1.1) as i64);
        assert!(got.windows(2).all(|w| w[0].till() == w[1].from));
        assert!(m.read(0, i64::MAX, Duration::from_millis(1)).len() > 40);
    }
}
