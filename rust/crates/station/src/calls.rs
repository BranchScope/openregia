//! The sound for the calls: Opus at its best, encoded once for all of them, and only while somebody is there.

use crate::Station;
use crate::mount::thread;
use crate::pour::pour_ogg;
use crate::tone::Ears;
use sound::encode::Opus;
use sound::frames;
use std::collections::VecDeque;
use std::sync::atomic::AtomicBool;
use std::sync::{Arc, Condvar, Mutex};
use std::time::{Duration, Instant};

const RESERVE: f64 = 2.0; // seconds that whoever arrives receives at once
const KEPT: usize = 10 * 50; // pages: ten seconds. Whoever is further behind has lost them
const REST: Duration = Duration::from_secs(10);

#[derive(Default)]
pub struct Calls {
    state: Mutex<State>,
    news: Condvar,
}

#[derive(Default)]
struct State {
    on: bool,
    turn: u64, // of the encoder: whoever listens to an old one starts again
    users: usize,
    left: Option<Instant>,
    head: Arc<Vec<u8>>,
    pages: VecDeque<Arc<Vec<u8>>>,
    first: u64,
}

impl Calls {
    /// Sends it until `put` says no, or the station stops.
    pub fn serve(self: &Arc<Self>, st: &Arc<Station>, mut put: impl FnMut(&[u8]) -> Result<(), ()>) -> Result<(), ()> {
        let mut s = self.state.lock().unwrap();
        if !s.on {
            *s = State { on: true, turn: s.turn + 1, users: s.users, ..State::default() };
            let (me, st, turn) = (self.clone(), st.clone(), s.turn);
            thread("calls", 512, move || me.encode(&st, turn));
        }
        s.users += 1;
        let turn = s.turn;
        let mut next = s.first + s.pages.len().saturating_sub((RESERVE * 50.0) as usize) as u64;
        let mut headed = false;
        let result = loop {
            let (now, late) = self
                .news
                .wait_timeout_while(s, Duration::from_secs(30), |s| s.on && s.turn == turn && (s.head.is_empty() || s.first + s.pages.len() as u64 <= next))
                .unwrap();
            s = now;
            if !s.on || s.turn != turn || late.timed_out() || next < s.first {
                break Err(());
            }
            let head = (!headed).then(|| s.head.clone());
            headed = true;
            let new: Vec<_> = s.pages.range((next - s.first) as usize..).cloned().collect();
            next += new.len() as u64;
            drop(s);
            let sent = head.iter().chain(&new).try_for_each(|p| put(p));
            s = self.state.lock().unwrap();
            if sent.is_err() {
                break Err(());
            }
        };
        s.users -= 1;
        s.left = Some(Instant::now());
        result
    }

    fn encode(&self, st: &Station, turn: u64) {
        let from = st.master.place() - frames(RESERVE) as i64;
        let stop = AtomicBool::new(false);
        let result = Opus::for_calls(sound::RATE).and_then(|e| {
            pour_ogg(&mut Ears::of_station(&st.master), Box::new(e), from, 1, false, &stop, &mut |p, _| {
                let mut s = self.state.lock().unwrap();
                if s.turn != turn || s.users == 0 && s.left.is_some_and(|l| l.elapsed() > REST) {
                    return false;
                }
                if p.head {
                    s.head = Arc::new(p.data);
                } else {
                    let mut rest = &p.data[..];
                    while let Some(n) = sound::encode::ogg::page(rest) {
                        s.pages.push_back(Arc::new(rest[..n].to_vec()));
                        rest = &rest[n..];
                    }
                    while s.pages.len() > KEPT {
                        s.pages.pop_front();
                        s.first += 1;
                    }
                }
                self.news.notify_all();
                true
            })
        });
        if let Err(why) = result {
            tracing::warn!(why, "the sound for the calls stopped");
        }
        let mut s = self.state.lock().unwrap();
        if s.turn == turn {
            s.on = false;
        }
        self.news.notify_all();
    }
}
