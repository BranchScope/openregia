//! A track that is playing, or about to. A thread decodes it ahead of time, so the mixer never waits for the disk.

use crate::decode::{self, Decoder};
use crate::fifo::Fifo;
use crate::{Frame, frames};
use std::sync::mpsc::{Receiver, SyncSender, TryRecvError, sync_channel};

const PIECE: usize = 4410; // a tenth of a second at a time
const AHEAD: usize = 100; // pieces between the thread and the mixer: ten seconds, in which the disk may do without answering

pub struct Feed {
    pieces: Receiver<Result<Vec<Frame>, String>>,
    sound: Fifo,
    over: bool,
    failed: Option<String>,
}

impl Feed {
    /// Starts decoding a file, from a moment to another (in seconds). Zero: up to the end.
    pub fn open(file: &str, from: f64, to: f64) -> Feed {
        let long = if to > from { frames(to - from) } else { usize::MAX };
        let file = file.to_string();
        Feed::spawn(move || decode::open(&file, from), long)
    }

    pub fn spawn(open: impl FnOnce() -> Result<Box<dyn Decoder>, String> + Send + 'static, long: usize) -> Feed {
        let (tx, pieces) = sync_channel(AHEAD);
        let work = move || {
            if let Err(e) = decode_to(open, long, &tx) {
                let _ = tx.send(Err(e));
            }
        };
        if let Err(e) = std::thread::Builder::new().name("decoder".into()).stack_size(512 << 10).spawn(work) {
            tracing::error!(err = %e, "no thread for the decoder");
        }
        Feed { pieces, sound: Fifo::default(), over: false, failed: None }
    }

    /// Takes in what has been decoded, until `want` samples are ready. With `wait` it does not come back before.
    pub fn fill(&mut self, want: usize, wait: bool) {
        while !self.over && self.sound.len() < want {
            let piece = if wait { self.pieces.recv().map_err(|_| TryRecvError::Disconnected) } else { self.pieces.try_recv() };
            match piece {
                Ok(Ok(p)) => self.sound.push(&p),
                Ok(Err(e)) => self.failed = Some(e),
                Err(TryRecvError::Disconnected) => self.over = true,
                Err(TryRecvError::Empty) => break,
            }
        }
    }

    pub fn sound(&self) -> &[Frame] {
        self.sound.as_slice()
    }

    pub fn drop_first(&mut self, n: usize) {
        self.sound.drop_first(n);
    }

    /// How many samples are left, once it is known.
    pub fn left(&self) -> Option<usize> {
        self.over.then(|| self.sound.len())
    }

    /// Why there is nothing to hear, if so.
    pub fn failed(&self) -> Option<&str> {
        self.failed.as_deref()
    }

    /// There is something to play. A file that opens and has no sound is never ready, and is over.
    pub fn ready(&self) -> bool {
        !self.sound.is_empty()
    }
}

fn decode_to(open: impl FnOnce() -> Result<Box<dyn Decoder>, String>, mut left: usize, tx: &SyncSender<Result<Vec<Frame>, String>>) -> Result<(), String> {
    let mut d = open()?;
    let mut piece = Vec::with_capacity(PIECE + 4096);
    loop {
        let more = d.more(&mut piece)?;
        if piece.len() < PIECE && more && piece.len() < left {
            continue;
        }
        piece.truncate(left);
        left -= piece.len();
        let next = Vec::with_capacity(PIECE + 4096);
        if tx.send(Ok(std::mem::replace(&mut piece, next))).is_err() || !more || left == 0 {
            return Ok(()); // nobody wants it any more, or it is over
        }
    }
}
