//! Sound that is made before its time: what people will hear while OpenRegia is replaced. It is in a file, because the next OpenRegia needs
//! it too. The encoders read it as soon as it is there; for everybody else it goes on air when it is due.

use crate::ads::Ad;
use crate::master::{BLOCK, Block, Shown};
use sound::{Frame, RATE, bytes_of};
use std::fs::File;
use std::io::{Result, Write};
use std::os::unix::fs::FileExt;
use std::path::{Path, PathBuf};
use std::sync::{Arc, Condvar, Mutex};
use std::time::{Duration, Instant};

/// A moment when the sound can change hands.
#[derive(Clone, Copy, Debug)]
pub struct Turn {
    pub place: i64,
    /// Which one of the songs is on.
    pub song: usize,
    /// Where it is, in seconds of its file.
    pub offset: f64,
}

pub struct Tape {
    file: File,
    /// The samples before the station changed them, if some address has a sound of its own.
    raw: Option<File>,
    /// The place of the first sample of the file, and of the first that nobody has heard yet.
    pub opens: i64,
    pub start: i64,
    at: i64,
    state: Mutex<State>,
    more: Condvar,
}

#[derive(Default)]
struct State {
    notes: Vec<(Arc<Shown>, Option<Arc<Ad>>)>, // of each block
    turns: Vec<Turn>,
    full: bool,
}

impl Tape {
    /// It begins with what has just been heard. `at`: when the next block is due, in milliseconds.
    pub fn create(path: &Path, heard: &[Arc<Block>], start: i64, at: i64) -> Result<Tape> {
        let mut file = File::options().read(true).write(true).create(true).truncate(true).open(path)?;
        let other = untouched(path);
        let _ = std::fs::remove_file(&other);
        let mut raw = match heard.last() {
            Some(b) if b.raw.is_some() => Some(File::options().read(true).write(true).create(true).truncate(true).open(other)?),
            _ => None,
        };
        for b in heard {
            file.write_all(bytes_of(&b.pcm))?;
            if let Some(f) = &mut raw {
                write_raw(f, b.raw.as_deref(), &b.pcm)?;
            }
        }
        Ok(Tape { file, raw, opens: heard.first().map_or(start, |b| b.from), start, at, state: Mutex::default(), more: Condvar::new() })
    }

    /// When the sound up to a place has been on air, in milliseconds.
    pub fn when(&self, till: i64) -> i64 {
        self.at + (till - BLOCK as i64 - self.start) * 1000 / RATE as i64
    }

    /// Adds a block.
    pub fn push(&self, pcm: &[[i16; 2]], raw: Option<&[Frame]>, shown: Arc<Shown>, ad: Option<Arc<Ad>>) -> Result<()> {
        (&self.file).write_all(bytes_of(pcm))?;
        if let Some(mut f) = self.raw.as_ref() {
            write_raw(&mut f, raw, pcm)?;
        }
        self.state.lock().unwrap().notes.push((shown, ad));
        self.more.notify_all();
        Ok(())
    }

    pub fn end(&self) -> i64 {
        self.start + (self.state.lock().unwrap().notes.len() * BLOCK) as i64
    }

    /// Nothing else comes.
    pub fn close(&self) {
        self.state.lock().unwrap().full = true;
        self.more.notify_all();
    }

    pub fn full(&self) -> bool {
        self.state.lock().unwrap().full
    }

    pub fn add_turn(&self, t: Turn) {
        self.state.lock().unwrap().turns.push(t);
    }

    pub fn turns(&self) -> Vec<Turn> {
        self.state.lock().unwrap().turns.clone()
    }

    /// Whether the sound can change hands after a place, and not later than another.
    pub fn turns_in(&self, after: i64, till: i64) -> bool {
        self.state.lock().unwrap().turns.iter().any(|t| t.place > after && t.place <= till)
    }

    /// The block that begins at a place.
    pub fn block(&self, from: i64) -> Option<Block> {
        let i = ((from - self.start) / BLOCK as i64) as usize;
        let (shown, ad) = self.state.lock().unwrap().notes.get(i)?.clone();
        let from = self.start + (i * BLOCK) as i64;
        let pcm = read(&self.file, from - self.opens, BLOCK).ok()?;
        let raw = self.raw.as_ref().and_then(|f| read_raw(f, from - self.opens, BLOCK).ok());
        Some(Block { from, at: self.when(from + BLOCK as i64), pcm, raw, shown, ad })
    }

    /// The same as `Master::read`.
    pub fn read(&self, from: i64, till: i64, patience: Duration) -> Vec<Arc<Block>> {
        let late = Instant::now() + patience;
        let mut s = self.state.lock().unwrap();
        loop {
            let left = late.saturating_duration_since(Instant::now());
            if self.start + (s.notes.len() * BLOCK) as i64 >= till || s.full || left.is_zero() {
                break;
            }
            s = self.more.wait_timeout(s, left).unwrap().0;
        }
        drop(s);
        let (mut all, mut at) = (vec![], from);
        while at < till
            && let Some(b) = self.block(at)
        {
            at = b.till();
            all.push(Arc::new(b));
        }
        if all.is_empty() {
            std::thread::sleep(late.saturating_duration_since(Instant::now()).min(Duration::from_millis(200))); // it is over
        }
        all
    }
}

/// Where the other samples are, next to a tape.
pub fn untouched(path: &Path) -> PathBuf {
    path.with_extension("untouched")
}

fn write_raw(to: &mut impl Write, raw: Option<&[Frame]>, pcm: &[[i16; 2]]) -> Result<()> {
    let all: Vec<u8> = match raw {
        Some(r) => r.iter().flatten().flat_map(|v| v.to_le_bytes()).collect(),
        None => pcm.iter().flatten().flat_map(|v| (*v as f32 / 32767.0).to_le_bytes()).collect(),
    };
    to.write_all(&all)
}

pub fn read_raw(f: &File, from: i64, samples: usize) -> Result<Vec<Frame>> {
    let mut b = vec![0; samples * 8];
    f.read_exact_at(&mut b, from as u64 * 8)?;
    let v = |c: &[u8]| f32::from_le_bytes([c[0], c[1], c[2], c[3]]);
    Ok(b.chunks_exact(8).map(|c| [v(&c[..4]), v(&c[4..])]).collect())
}

/// Some samples of a file like this, from a place on.
pub fn read(f: &File, from: i64, samples: usize) -> Result<Vec<[i16; 2]>> {
    let mut b = vec![0; samples * 4];
    f.read_exact_at(&mut b, from as u64 * 4)?;
    Ok(b.chunks_exact(4).map(|c| [i16::from_le_bytes([c[0], c[1]]), i16::from_le_bytes([c[2], c[3]])]).collect())
}
