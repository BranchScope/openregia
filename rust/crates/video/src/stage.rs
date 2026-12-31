//! On the public page the picture can be drawn by the device of whoever is watching, over the same sound the radio player is already
//! playing. The server only says how high the bars are, and which line is being sung, together with the moment of the broadcast they
//! belong to: a few hundred bytes a second instead of a whole video.

use base::Time;
use film::bars::{Meter, WINDOW};
use film::{BANDS, Line, RATE};
use std::collections::VecDeque;
use std::sync::{Arc, Mutex};
use tokio::sync::watch;

/// Beats, like the bars of the video.
pub const PER_SECOND: usize = 15;
const BLOCK: usize = RATE / PER_SECOND; // samples measured at a time
const KEPT: usize = PER_SECOND * 40;

/// The height of the bars at one moment of the broadcast.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Beat {
    pub at: Time,
    pub bars: [u8; BANDS],
}

/// Where the track on air is, for the lyrics.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct Song {
    pub started: Time,
    /// At this moment of the broadcast...
    pub at: Time,
    /// ...the track was this many seconds into its file.
    pub position: f64,
    pub lyrics: Arc<Vec<Line>>,
}

/// Measures the sound as soon as it arrives, without the reserve that the video keeps.
pub struct Beats {
    s: Mutex<State>,
    /// How many were measured since the beginning.
    news: watch::Sender<u64>,
}

struct State {
    meter: Meter,
    part: Vec<[i16; 2]>,
    n: i64,
    // When the first sample arrived. The sound comes in bursts, so the earliest estimate is the right one: of the previous seconds,
    // and of these ones.
    early: [Option<Time>; 2],
    turn: Option<Time>,
    ring: VecDeque<Beat>,
}

fn seconds(samples: i64) -> f64 {
    samples as f64 / RATE as f64
}

impl Default for Beats {
    fn default() -> Self {
        let s = State { meter: Meter::new(false), part: vec![], n: 0, early: [None; 2], turn: None, ring: VecDeque::new() };
        Beats { s: Mutex::new(s), news: watch::Sender::new(0) }
    }
}

impl Beats {
    /// Begins a new count, when the sound comes from another connection.
    pub fn restart(&self) {
        let mut b = self.s.lock().unwrap();
        b.part.clear();
        (b.n, b.early, b.turn) = (0, [None; 2], None);
    }

    pub fn put(&self, s: &[[i16; 2]], now: Time) {
        let mut b = self.s.lock().unwrap();
        b.part.extend_from_slice(s);
        let zero = now.plus(-seconds(b.n * BLOCK as i64 + b.part.len() as i64));
        if b.turn.is_none_or(|t| now.since(t) > 10.0) {
            b.early = [b.early[1].or(Some(zero)), Some(zero)];
            b.turn = Some(now);
        }
        b.early[1] = b.early[1].min(Some(zero));
        let zero = b.early[0].min(b.early[1]).unwrap_or(zero);
        let mut fresh = 0;
        while b.part.len() >= BLOCK {
            b.n += 1;
            let since = seconds(b.n * BLOCK as i64);
            let rest = b.part.split_off(BLOCK);
            let part = std::mem::replace(&mut b.part, rest);
            b.meter.add(&part[BLOCK - WINDOW..]);
            let bars = b.meter.measure().map(|v| (v * 255.0 + 0.5) as u8);
            b.ring.push_back(Beat { at: zero.plus(since - seconds(WINDOW as i64 / 2)), bars });
            if b.ring.len() > KEPT {
                b.ring.pop_front();
            }
            fresh += 1;
        }
        drop(b);
        if fresh > 0 {
            self.news.send_modify(|n| *n += fresh);
        }
    }

    /// What was measured after the first `seen` beats, and how many there are in all.
    pub fn after(&self, seen: u64) -> (Vec<Beat>, u64) {
        let b = self.s.lock().unwrap();
        let total = *self.news.borrow();
        let have = (total.saturating_sub(seen) as usize).min(b.ring.len());
        (b.ring.range(b.ring.len() - have..).copied().collect(), total)
    }

    /// Changes when there are more.
    pub fn news(&self) -> watch::Receiver<u64> {
        self.news.subscribe()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// The sound arrives in bursts, and late: each beat keeps its place all the same.
    #[test]
    fn beats_in_their_place() {
        let b = Beats::default();
        let t0 = Time::from_unix(1_700_000_000);
        let news = b.news();
        for i in 0..100 {
            // 200 ms at a time, up to 150 ms late.
            let loud = i >= 50;
            let pcm: Vec<[i16; 2]> = (0..RATE / 5).map(|k| [if loud { ((k as f64 * 0.13).sin() * 20000.0) as i16 } else { 0 }; 2]).collect();
            let late = [0.0, 0.15, 0.05, 0.1][i % 4];
            b.put(&pcm, t0.plus((i + 1) as f64 * 0.2 + late));
        }
        assert!(news.has_changed().unwrap());
        let (list, total) = b.after(0);
        assert_eq!((list.len(), total), (300, 300));
        for (i, x) in list.iter().enumerate() {
            let want = t0.plus((i + 1) as f64 / 15.0 - 1024.0 / 48000.0);
            assert!(x.at.since(want).abs() < 0.002, "{i}: {}", x.at.since(want));
        }
        assert!(list[..148].iter().all(|x| x.bars == [0; BANDS]) && list[155].bars.iter().any(|v| *v > 100));
        assert_eq!(b.after(298).0, list[298..]);
        assert!(b.after(300).0.is_empty() && b.after(999).0.is_empty());
    }
}
