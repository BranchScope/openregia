//! Sound that arrives from the network: a DJ, another radio. It is kept in reserve for a moment, because it comes in fits and starts.

use crate::decode::Decoder;
use crate::fifo::Fifo;
use crate::{Frame, frames, seconds};
use std::sync::mpsc::{Receiver, SyncSender, TryRecvError, sync_channel};

pub type Tags = Vec<(String, String)>;

pub enum Arrival {
    Sound(Vec<Frame>),
    Tags(Tags),
    /// The connection is there.
    Began,
    /// The connection is gone.
    Ended,
}

pub struct Line {
    arrivals: Receiver<Arrival>,
    sound: Fifo,
    reserve: usize,
    most: usize,
    flowing: bool,
    connected: bool,
    closed: bool,
    tags: Option<Tags>,
    fresh: bool, // tags nobody has seen yet
    played: usize,
}

/// The two ends of a line. `reserve` and `most` are in seconds: how much sound before it starts, and the most it may lag.
pub fn line(reserve: f64, most: f64) -> (SyncSender<Arrival>, Line) {
    let (tx, arrivals) = sync_channel(256);
    let line = Line {
        arrivals,
        sound: Fifo::default(),
        reserve: frames(reserve),
        most: frames(most.max(reserve + 0.1)),
        flowing: false,
        connected: false,
        closed: false,
        tags: None,
        fresh: false,
        played: 0,
    };
    (tx, line)
}

/// Decodes a connection up to its end. It answers false if nobody listens any more.
pub fn pump(d: &mut dyn Decoder, to: &SyncSender<Arrival>) -> bool {
    loop {
        let mut piece = Vec::with_capacity(4608);
        let more = d.more(&mut piece);
        if !piece.is_empty() && to.send(Arrival::Sound(piece)).is_err() {
            return false;
        }
        match more {
            Ok(true) => {}
            Ok(false) => return true,
            Err(e) => {
                tracing::info!(why = e, "a stream has ended");
                return true;
            }
        }
    }
}

impl Line {
    /// Takes in what has arrived.
    pub fn fill(&mut self) {
        loop {
            match self.arrivals.try_recv() {
                Ok(Arrival::Sound(p)) => {
                    self.connected = true;
                    self.sound.push(&p);
                }
                Ok(Arrival::Tags(t)) => {
                    if self.tags.as_ref() != Some(&t) {
                        self.tags = Some(t);
                        self.fresh = true;
                    }
                }
                Ok(Arrival::Began) => self.connected = true,
                Ok(Arrival::Ended) => self.connected = false,
                Err(TryRecvError::Empty) => break,
                Err(TryRecvError::Disconnected) => {
                    self.connected = false;
                    self.closed = true;
                    break;
                }
            }
        }
        if self.sound.len() > self.most {
            self.jump(self.sound.len() - self.reserve);
        }
        if !self.flowing && self.sound.len() >= self.reserve.max(1) {
            self.flowing = true;
            self.played = 0;
        }
    }

    /// Leaves out some sound, melting the two sides so nobody hears a click.
    fn jump(&mut self, n: usize) {
        let melt = 441.min(self.sound.len() - n);
        let before = self.sound.as_slice()[..melt].to_vec();
        self.sound.drop_first(n);
        let rest = self.sound.as_slice().to_vec();
        self.sound.clear();
        let mut rest = rest;
        for (i, (f, b)) in rest.iter_mut().zip(&before).enumerate() {
            let k = i as f32 / melt as f32;
            f[0] = f[0] * k + b[0] * (1.0 - k);
            f[1] = f[1] * k + b[1] * (1.0 - k);
        }
        self.sound.push(&rest);
    }

    /// There is sound to put on air now.
    pub fn ready(&self) -> bool {
        self.flowing
    }

    pub fn connected(&self) -> bool {
        self.connected
    }

    /// Nothing will ever come from here again.
    pub fn over(&self) -> bool {
        self.closed && self.sound.is_empty()
    }

    pub fn tags(&self) -> Option<&Tags> {
        self.tags.as_ref()
    }

    pub fn new_tags(&mut self) -> Option<Tags> {
        if !std::mem::take(&mut self.fresh) {
            return None;
        }
        self.tags.clone()
    }

    /// Seconds of sound since it started.
    pub fn playing(&self) -> f64 {
        if self.flowing { seconds(self.played) } else { 0.0 }
    }

    /// Sound that passes without being heard, such as the one before a show begins.
    pub fn pass(&mut self, n: usize) {
        let n = n.min(self.sound.len());
        self.sound.drop_first(n);
        self.played += n;
        if self.sound.is_empty() {
            self.flowing = false;
        }
    }

    /// Adds the next samples to a piece that starts silent. Where the line has nothing, silence stays.
    pub fn read(&mut self, out: &mut [Frame]) {
        let n = out.len().min(self.sound.len());
        out[..n].copy_from_slice(&self.sound.as_slice()[..n]);
        self.pass(n);
        if n < out.len() {
            self.flowing = false;
        }
    }
}
