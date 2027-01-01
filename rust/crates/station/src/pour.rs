//! Encodes the master from a moment on, and says which moment of the broadcast every piece belongs to.

use crate::ads::Ad;
use crate::frame::{Frame, frame};
use crate::master::{Block, Shown};
use crate::tone::Ears;
use sound::encode::{Codec, Encoder, Piece, encoder};
use std::collections::VecDeque;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Duration;

/// Frames that are encoded and thrown away: the first ones of an encoder start from silence.
pub const PREROLL: i64 = 4;
pub const LONGEST: i64 = 2048; // samples of a frame

/// Samples of a frame.
pub fn size(codec: Codec) -> i64 {
    match codec {
        Codec::Mp3 => 1152,
        Codec::AacPlus => 2048,
        _ => 1024,
    }
}

/// What an encoder hears before the first sound that counts.
pub fn lead(codec: Codec) -> i64 {
    let size = size(codec);
    (PREROLL * LONGEST + size - 1) / size * size
}

pub struct Place {
    /// Of the first sample.
    pub from: i64,
    pub samples: i64,
    /// When the last one was ready, in milliseconds.
    pub at: i64,
    pub shown: Arc<Shown>,
    /// Who is in some areas hears something else here.
    pub ad: Option<Arc<Ad>>,
}

/// How the sound of the master and what came out of an encoder correspond.
#[derive(Default)]
struct Marks {
    list: VecDeque<(i64, Arc<Block>)>, // samples given to the encoder up to the end of a block
    fed: i64,
    out: i64,
}

impl Marks {
    fn fed(&mut self, b: &Arc<Block>, samples: usize) {
        self.fed += samples as i64;
        self.list.push_back((self.fed, b.clone()));
    }

    /// The place of the next samples that come out.
    fn next(&mut self, samples: i64) -> Place {
        while self.list.len() > 1 && self.list[0].0 < self.out + samples {
            self.list.pop_front();
        }
        let (fed, b) = &self.list[0];
        let from = b.till() - (fed - self.out);
        let p = Place { from, samples, at: b.at, shown: b.shown.clone(), ad: b.ad.as_ref().filter(|a| a.covers(from)).cloned() };
        self.out += samples;
        p
    }
}

/// Encodes frame by frame. It wakes up when the broadcast gets to a multiple of `step`, so what ends there leaves at once. It goes on until `each` answers no, or `stop` is true.
pub fn pour(ears: &mut Ears, codec: Codec, kbps: u32, from: i64, step: i64, stop: &AtomicBool, each: &mut dyn FnMut(&[u8], Place) -> bool) -> Result<(), String> {
    let mut e = encoder(codec, kbps)?;
    // The frames begin exactly at `from`, and at every frame before and after it.
    let mut next = (from - lead(codec)).max(0);
    let mut marks = Marks::default();
    let (mut out, mut data) = (vec![], Vec::with_capacity(8192));
    while !stop.load(Ordering::Relaxed) {
        let blocks = ears.master.read_ahead(next, (next / step + 1) * step, Duration::from_secs(2));
        let Some(last) = blocks.last() else { continue };
        for b in &blocks {
            let skip = (next - b.from).clamp(0, b.pcm.len() as i64) as usize;
            marks.fed(b, b.pcm.len() - skip);
            next = b.till();
            e.encode(&ears.hear(b)[skip..], &mut out)?;
        }
        e.settle(&mut out);
        debug_assert_eq!(next, last.till());
        data.extend(out.drain(..).flat_map(|p| p.data));
        let mut at = 0;
        loop {
            match frame(&data[at..]) {
                Frame::Short => break,
                Frame::No => at += 1, // it never happens with our encoders
                Frame::Whole(size, samples) => {
                    let p = marks.next(samples);
                    if p.from >= from - samples / 2 && !each(&data[at..at + size], p) {
                        return Ok(());
                    }
                    at += size;
                }
            }
        }
        data.drain(..at);
    }
    Ok(())
}

/// The same for what carries its titles inside: it starts from now, and every title begins a new stream.
pub fn pour_ogg(
    ears: &mut Ears,
    mut e: Box<dyn Encoder>,
    from: i64,
    step: i64,
    titles: bool,
    stop: &AtomicBool,
    each: &mut dyn FnMut(Piece, Place) -> bool,
) -> Result<(), String> {
    let (mut next, mut done) = (from, from);
    let mut shown: Option<Arc<Shown>> = None;
    let mut out = vec![];
    while !stop.load(Ordering::Relaxed) {
        for b in ears.master.read_ahead(next, next + step, Duration::from_secs(2)) {
            if titles && shown.as_ref() != Some(&b.shown) {
                e.title(&b.shown.names, &mut out)?;
                shown = Some(b.shown.clone());
            }
            let skip = (next - b.from).clamp(0, b.pcm.len() as i64) as usize;
            next = b.till();
            e.encode(&ears.hear(&b)[skip..], &mut out)?;
            for p in out.drain(..) {
                let place = Place { from: done, samples: if p.head { 0 } else { next - done }, at: b.at, shown: b.shown.clone(), ad: None };
                if !p.head {
                    done = next;
                }
                if !each(p, place) {
                    return Ok(());
                }
            }
        }
    }
    Ok(())
}
