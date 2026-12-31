//! The last moments of a video, for more than one who draws them.

use crate::FPS;
use crate::make::Tick;
use crate::program::Stop;
use std::collections::VecDeque;
use std::sync::{Condvar, Mutex};
use std::time::Duration;

/// What a server needs to go on from where a computer stopped.
const KEPT: usize = 8 * FPS as usize;

#[derive(Default)]
pub struct Trail {
    s: Mutex<State>,
    more: Condvar,
}

#[derive(Default)]
struct State {
    list: VecDeque<Tick>,
    first: i64, // the number of the oldest
    over: bool,
}

impl Trail {
    pub fn add(&self, t: Tick) {
        let mut s = self.s.lock().unwrap();
        s.list.push_back(t);
        if s.list.len() > KEPT {
            s.list.pop_front();
            s.first += 1;
        }
        self.more.notify_all();
    }

    pub fn end(&self) {
        self.s.lock().unwrap().over = true;
        self.more.notify_all();
    }

    /// The number of the moment that has not come yet.
    pub fn next(&self) -> i64 {
        let s = self.s.lock().unwrap();
        s.first + s.list.len() as i64
    }

    pub fn oldest(&self) -> i64 {
        self.s.lock().unwrap().first
    }

    /// Hands out every moment from that one on. It ends when `take` does not want any more, or one is no longer there.
    pub fn follow(&self, from: i64, stop: &Stop, mut take: impl FnMut(Tick) -> bool) {
        let mut n = from;
        loop {
            let mut s = self.s.lock().unwrap();
            let t = loop {
                if s.over || stop.stopped() || n < s.first {
                    return;
                }
                if let Some(t) = s.list.get((n - s.first) as usize) {
                    break t.clone();
                }
                s = self.more.wait_timeout(s, Duration::from_millis(300)).unwrap().0;
            };
            drop(s);
            if !take(t) {
                return;
            }
            n += 1;
        }
    }
}
