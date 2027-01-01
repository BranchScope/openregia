//! The sound of a station on its way to a call: it arrives in bursts, and leaves at a steady pace.

use crate::api::Api;
use std::collections::VecDeque;
use std::io::{self, Read, Seek, SeekFrom};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::{Duration, Instant};
use tokio::time::{sleep, timeout};

pub const RATE: usize = 44100;
/// Set aside against small hiccups.
const RESERVE: usize = RATE;
/// Beyond this the oldest sound is dropped.
const MOST: usize = 3 * RATE;
/// Of a WAV file.
const HEADER: usize = 44;

/// Stereo samples that wait for their turn. Who takes them never waits: when there are none, it is silence.
#[derive(Clone, Default)]
pub struct Jar(Arc<Mutex<State>>);

#[derive(Default)]
struct State {
    sound: VecDeque<[f32; 2]>,
    ready: bool, // false until the reserve is full, after silence too
}

impl Jar {
    fn state(&self) -> MutexGuard<'_, State> {
        self.0.lock().unwrap_or_else(PoisonError::into_inner)
    }

    pub fn put(&self, sound: impl Iterator<Item = [f32; 2]>) {
        let mut j = self.state();
        j.sound.extend(sound);
        if j.sound.len() > MOST {
            let gone = j.sound.len() - RESERVE;
            j.sound.drain(..gone);
        }
        j.ready |= j.sound.len() >= RESERVE;
    }

    fn clear(&self) {
        *self.state() = State::default();
    }

    pub fn take(&self) -> [f32; 2] {
        let mut j = self.state();
        let one = if j.ready { j.sound.pop_front() } else { None };
        j.ready = one.is_some();
        one.unwrap_or_default()
    }

    /// Keeps it full with what a station sends, as an endless WAV file. It comes back when the station has been away for a while.
    pub async fn fill(&self, api: &Api, url: &str) {
        const PATIENCE: Duration = Duration::from_secs(30);
        let mut good = Instant::now();
        while good.elapsed() < PATIENCE {
            if let Ok(Ok(mut r)) = timeout(Duration::from_secs(10), api.http.get(url).send()).await
                && r.status() == 200
            {
                self.clear(); // it begins with the last seconds, which have already been heard
                let (mut skip, mut rest) = (HEADER, vec![]);
                while let Ok(Ok(Some(b))) = timeout(Duration::from_secs(10), r.chunk()).await {
                    let head = skip.min(b.len());
                    skip -= head;
                    rest.extend_from_slice(&b[head..]);
                    let whole = rest.len() / 4 * 4;
                    let level = |lo: u8, hi: u8| i16::from_le_bytes([lo, hi]) as f32 / 32768.0;
                    self.put(rest[..whole].chunks_exact(4).map(|b| [level(b[0], b[1]), level(b[2], b[3])]));
                    rest.drain(..whole);
                    good = Instant::now();
                }
            }
            sleep(Duration::from_secs(1)).await;
        }
    }
}

/// The jar as a file without an end, with samples of 32 bits.
pub struct Endless {
    jar: Jar,
    rest: VecDeque<u8>,
}

impl Endless {
    pub fn new(jar: Jar) -> Self {
        Self { jar, rest: VecDeque::new() }
    }
}

impl Read for Endless {
    fn read(&mut self, out: &mut [u8]) -> io::Result<usize> {
        while self.rest.len() < out.len() {
            self.rest.extend(self.jar.take().into_iter().flat_map(f32::to_le_bytes));
        }
        let n = out.len();
        out.iter_mut().zip(self.rest.drain(..n)).for_each(|(o, b)| *o = b);
        Ok(n)
    }
}

impl Seek for Endless {
    fn seek(&mut self, _: SeekFrom) -> io::Result<u64> {
        Err(io::ErrorKind::Unsupported.into())
    }
}
