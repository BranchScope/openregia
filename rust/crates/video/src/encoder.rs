//! One quality of the video, shared by all the outputs that want it. While nobody receives, nothing is drawn: a platform that refuses
//! the video must not keep a processor busy.

use crate::engine::Shared;
use crate::pieces::SILENT;
use base::flv::{self, FACTS, PICTURE, SOUND, Tag};
use base::rate::Meter;
use bytes::Bytes;
use film::far::Far;
use film::make::Tick;
use film::program::thread;
use film::{FPS, Quality, STEP};
use std::collections::{HashMap, VecDeque};
use std::sync::atomic::{AtomicBool, AtomicI64, Ordering::Relaxed};
use std::sync::mpsc::{Receiver, SyncSender, TrySendError, sync_channel};
use std::sync::{Arc, Condvar, Mutex};
use std::time::{Duration, Instant};

/// The samples of one step.
pub type Pcm = Arc<[[i16; 2]; STEP]>;

/// The samples are kept for so many steps: many more than those inside the encoder.
const REMEMBERED: usize = 4 * FPS as usize;

pub struct Encoder {
    pub q: Quality,
    pub shared: Arc<Shared>,
    ticks: SyncSender<(Tick, Pcm)>,
    /// Moments skipped because the processor could not keep up.
    pub late: AtomicI64,
    pub sent: Meter,
    /// The computer that makes the pictures, when it is not this server.
    pub by: Mutex<Option<Arc<Far>>>,
    /// The work can be divided with a computer.
    pub apart: AtomicBool,
    /// How long it goes on: see `LONGEST`.
    long: Duration,
    /// It has to start again.
    pub again: AtomicBool,
    s: Mutex<State>,
    wake: Condvar,
}

#[derive(Default)]
struct State {
    asleep: bool,
    over: bool,
    count: u64,
    out: HashMap<u64, Place>,
    head: HashMap<u8, Tag>, // what must be known before anything else, by kind
    pcm: VecDeque<Pcm>,     // the samples of the last steps, for who wants a sound made on its own
    first: i64,             // the number of the oldest
}

struct Place {
    going: bool, // it received its first complete picture
    to: SyncSender<Bytes>,
    pcm: Option<SyncSender<Pcm>>,
}

/// The video, as it comes. It ends when the encoder starts again, or when who receives is too slow.
pub struct Joined {
    pub pieces: Receiver<Bytes>,
    /// The samples, from the first picture on, for who does not take the sound that comes along.
    pub pcm: Option<Receiver<Pcm>>,
    encoder: Arc<Encoder>,
    n: u64,
}

impl Drop for Joined {
    fn drop(&mut self) {
        self.encoder.s.lock().unwrap().out.remove(&self.n);
    }
}

impl Encoder {
    pub fn new(q: Quality, shared: Arc<Shared>, long: Duration) -> Arc<Encoder> {
        let (ticks, moments) = sync_channel(FPS as usize / 2);
        let x = Arc::new(Encoder {
            q,
            shared,
            ticks,
            late: AtomicI64::new(0),
            sent: Meter::default(),
            by: Mutex::default(),
            apart: AtomicBool::new(false),
            long,
            again: AtomicBool::new(false),
            s: Mutex::new(State { asleep: true, ..Default::default() }),
            wake: Condvar::new(),
        });
        let it = x.clone();
        thread("video-encoder", move || it.run(moments));
        x
    }

    pub fn close(&self) {
        self.s.lock().unwrap().over = true;
        self.wake.notify_all();
    }

    pub fn over(&self) -> bool {
        self.s.lock().unwrap().over
    }

    pub fn asleep(&self) -> bool {
        self.s.lock().unwrap().asleep
    }

    /// A moment to draw. Sound and picture skip together, so they stay in step.
    pub fn moment(&self, t: Tick, pcm: Pcm) {
        if let Err(TrySendError::Full(_)) = self.ticks.try_send((t, pcm)) {
            self.late.fetch_add(1, Relaxed);
        }
    }

    pub fn join(self: &Arc<Self>, plain: bool) -> Joined {
        let (to, pieces) = sync_channel(1536); // 20 seconds, for a network that stops and starts again
        let (give, pcm) = sync_channel(20 * FPS as usize);
        let mut s = self.s.lock().unwrap();
        s.count += 1;
        let n = s.count;
        s.out.insert(n, Place { going: false, to, pcm: plain.then_some(give) });
        self.wake.notify_all();
        Joined { pieces, pcm: plain.then_some(pcm), encoder: self.clone(), n }
    }

    /// How to read its pictures, once somebody has made one.
    pub fn setup(&self) -> Option<Tag> {
        self.s.lock().unwrap().head.get(&PICTURE).cloned()
    }

    /// Whether nobody is receiving.
    pub fn alone(&self) -> bool {
        self.s.lock().unwrap().out.is_empty()
    }

    /// Falls asleep, unless somebody has just come.
    pub fn sleep(&self) -> bool {
        let mut s = self.s.lock().unwrap();
        s.asleep = s.out.is_empty();
        s.asleep
    }

    /// Waits until somebody wants the video. False when it is over.
    fn awake(&self, ticks: &Receiver<(Tick, Pcm)>) -> bool {
        let mut s = self.s.lock().unwrap();
        while s.out.is_empty() && !s.over {
            s.asleep = true;
            s = self.wake.wait(s).unwrap();
        }
        if s.asleep {
            ticks.try_iter().for_each(drop); // from before it fell asleep
        }
        s.asleep = false;
        !s.over
    }

    fn run(self: Arc<Self>, mut ticks: Receiver<(Tick, Pcm)>) {
        while self.awake(&ticks) {
            self.again.store(false, Relaxed);
            let began = Instant::now();
            let end = crate::mix::encode(&self, &mut ticks, began + self.long);
            *self.by.lock().unwrap() = None;
            if self.asleep() {
                continue;
            }
            if let Err(crate::mix::Fault::Broken(e)) = end {
                tracing::error!("the video encoder stopped: {e}");
            }
            let mut s = self.s.lock().unwrap();
            s.out.clear(); // whoever was receiving starts over with the new encoder
            // Without waiting, if it starts again to divide the work with a computer that has just come, or because of its age.
            let wait = if self.again.load(Relaxed) || began.elapsed() >= self.long { Duration::ZERO } else { Duration::from_secs(2) };
            drop(self.wake.wait_timeout_while(s, wait, |s| !s.over));
        }
    }

    /// Starts again, if it is doing all the work by itself while a computer could help.
    pub fn divide(&self) {
        if !self.apart.load(Relaxed) {
            self.again.store(true, Relaxed);
        }
    }

    /// Begins to share another video.
    pub fn begin(&self) {
        let mut s = self.s.lock().unwrap();
        s.head.clear();
        s.pcm.clear();
        s.first = 0;
    }

    /// Sets aside the samples of a step, and hands them to who wants them plain.
    pub fn remember(&self, pcm: Pcm) {
        let mut s = self.s.lock().unwrap();
        s.out.retain(|_, r| match &r.pcm {
            Some(to) if r.going => to.try_send(pcm.clone()).is_ok(),
            _ => true,
        });
        s.pcm.push_back(pcm);
        if s.pcm.len() > REMEMBERED {
            s.pcm.pop_front();
            s.first += 1;
        }
    }

    /// Hands out a piece of the video. Whoever just joined starts from the first complete picture.
    pub fn share(&self, t: &Tag) {
        self.sent.add(t.0.len());
        let mut s = self.s.lock().unwrap();
        if t.setup() {
            s.head.insert(t.kind(), t.clone());
        }
        let State { out, head, pcm, first, .. } = &mut *s;
        let start = t.whole() && head.contains_key(&SOUND) && head.contains_key(&PICTURE);
        let heads = |sound: bool| -> Vec<u8> {
            let kinds = [Some(FACTS), Some(PICTURE), sound.then_some(SOUND)];
            kinds.iter().flatten().filter_map(|k| head.get(k)).chain([t]).flat_map(|t| t.0.iter().copied()).collect()
        };
        // The samples from this moment on. It is where a second begins, so a step begins there too.
        let step = ((t.at() - crate::mix::LEAD) as f64 * FPS as f64 / 1000.0).round() as i64;
        out.retain(|_, r| {
            if r.pcm.is_some() && t.kind() == SOUND {
                return true;
            }
            let mut piece = t.0.clone();
            if !r.going {
                if !start {
                    return true;
                }
                piece = match &r.pcm {
                    None => [flv::OPENING, &heads(true)].concat().into(),
                    Some(to) => {
                        let Ok(from) = usize::try_from(step - *first) else { return true };
                        pcm.range(from.min(pcm.len())..).for_each(|p| drop(to.try_send(p.clone())));
                        [SILENT, &heads(false)].concat().into()
                    }
                };
                r.going = true;
            }
            // Who takes it too slowly has better start over than receive broken pictures.
            r.to.try_send(piece).is_ok()
        });
    }
}
