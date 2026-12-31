//! Measures how much data goes through a point, second by second.

use crate::time::unix;
use serde::{Deserialize, Serialize};
use std::sync::Mutex;

const SECONDS: usize = 61; // the last minute, and the second in progress

/// Ready to use as it is.
pub struct Meter(Mutex<State>);

struct State {
    first: i64, // the second it started
    total: i64,
    at: [i64; SECONDS],
    bytes: [i64; SECONDS],
}

/// What a meter says.
#[derive(Clone, Copy, Debug, Default, PartialEq, Serialize, Deserialize)]
pub struct Reading {
    /// Over the last ten seconds.
    pub kbps: i64,
    /// Kilobytes in the heaviest second of the last minute.
    pub peak: i64,
    /// Bytes.
    pub total: i64,
}

impl Default for Meter {
    fn default() -> Self {
        Meter(Mutex::new(State { first: 0, total: 0, at: [0; SECONDS], bytes: [0; SECONDS] }))
    }
}

impl Meter {
    pub fn add(&self, n: usize) {
        self.add_at(n, unix());
    }

    fn add_at(&self, n: usize, now: i64) {
        let mut m = self.0.lock().unwrap();
        if m.first == 0 {
            m.first = now;
        }
        let i = now.rem_euclid(SECONDS as i64) as usize;
        if m.at[i] != now {
            m.at[i] = now;
            m.bytes[i] = 0;
        }
        m.bytes[i] += n as i64;
        m.total += n as i64;
    }

    pub fn read(&self) -> Reading {
        self.read_at(unix())
    }

    fn read_at(&self, now: i64) -> Reading {
        let m = self.0.lock().unwrap();
        let mut r = Reading { total: m.total, ..Default::default() };
        if m.first == 0 || m.first >= now {
            return r;
        }
        let span = (now - m.first).min(10); // the second in progress does not count
        let mut sum = 0;
        for (&at, &bytes) in m.at.iter().zip(&m.bytes) {
            if at >= now || at < now - SECONDS as i64 + 1 {
                continue;
            }
            if at >= now - span {
                sum += bytes;
            }
            r.peak = r.peak.max(bytes / 1024);
        }
        r.kbps = sum * 8 / 1000 / span;
        r
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn meter() {
        let m = Meter::default();
        assert_eq!(m.read_at(100), Reading::default(), "nothing went through");
        for s in 100..200 {
            let n = if s == 170 { 400 * 1024 } else { 40_000 }; // 320 kbps
            m.add_at(n / 2, s);
            m.add_at(n / 2, s);
        }
        let r = m.read_at(200);
        assert_eq!((r.kbps, r.peak), (320, 400));
        assert_eq!(m.read_at(203).kbps, 224, "three seconds of nothing");
        let r = m.read_at(300);
        assert!(r.kbps == 0 && r.peak == 0 && r.total > 0);
    }
}
