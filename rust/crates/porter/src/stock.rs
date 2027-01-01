//! What the listeners of a station hear while OpenRegia is being replaced. OpenRegia prepares all of it before leaving: the carrier only
//! knows when each thing is due, and nothing about radios.

use base::Time;
use std::collections::BTreeMap;
use std::time::Duration;

/// A moment of the stock, in nanoseconds from when it began. What people had heard already is below zero.
pub type Moment = i64;

pub const SECOND: Moment = 1_000_000_000;

pub fn moment(d: Duration) -> Moment {
    d.as_nanos() as Moment
}

#[derive(Clone, Debug, Default, PartialEq)]
pub struct Stock {
    /// The short name: the first part of the addresses.
    pub station: String,
    /// The reel of who does not choose one.
    pub main: String,
    /// Everything below counts from here.
    pub began: Time,
    pub reels: BTreeMap<String, Reel>,
    pub files: Vec<File>,
    /// The sound of each live video while the card is on, one piece of AAC after the other.
    pub lives: BTreeMap<String, Vec<Vec<u8>>>,
    /// The moments between two tracks: the sound can change hands here.
    pub marks: Vec<Moment>,
    /// What OpenRegia writes to itself, in JSON.
    pub note: Vec<u8>,
}

/// How much of what has just been on air goes to who arrives now.
pub const RESERVE: Moment = 6 * SECOND;

/// The sound of an address, already encoded.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct Reel {
    /// What answers who arrives now.
    pub head: String,
    /// The same for who wants the titles too. Empty: there are none.
    pub titled: String,
    /// The last seconds before all this, for who arrives at the beginning.
    pub before: Vec<Piece>,
    pub pieces: Vec<Piece>,
    /// Pieces that begin with something a player needs: who starts from a later one gets it first.
    pub opens: BTreeMap<i64, Vec<u8>>,
    /// The piece that begins at each of the marks of the stock.
    pub marks: Vec<i64>,
}

/// A bit of sound, which goes out all together.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct Piece {
    pub at: Moment,
    pub data: Vec<u8>,
    pub title: String,
}

/// Answers an address from a moment to another.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct File {
    pub path: String,
    pub kind: String,
    pub from: Moment,
    /// Zero: to the end.
    pub until: Moment,
    /// Of a list that grows: a player may ask to wait for the one with this number.
    pub mark: i64,
    pub data: Vec<u8>,
}

/// For a file that is about to be there.
const PATIENCE: Moment = 3 * SECOND;

impl Stock {
    /// Which moment it is.
    pub fn now(&self) -> Moment {
        (self.began.ago() * SECOND as f64) as Moment
    }

    /// The sound of a live video from a moment on.
    pub fn voice(&self, id: &str, rate: i64, at: Moment) -> &[Vec<u8>] {
        let Some(v) = self.lives.get(id) else { return &[] };
        let n = at.max(0) as i128 * rate as i128 / 1024 / SECOND as i128;
        &v[(n as usize).min(v.len())..]
    }

    /// How long it lasts.
    pub fn length(&self) -> Moment {
        let reels = self.reels.values().filter_map(|r| match r.pieces.as_slice() {
            [.., a, b] => Some(2 * b.at - a.at),
            _ => None,
        });
        reels.chain(self.files.iter().map(|f| f.from)).max().unwrap_or(0).max(0)
    }

    /// What an address says now, and how long to wait if it is about to say something.
    pub fn find(&self, path: &str, mark: i64) -> Option<(&File, Duration)> {
        let now = self.now();
        let good = |f: &&File| f.path == path && !(f.until > 0 && f.until <= now) && !(mark > 0 && f.mark < mark);
        let f = self.files.iter().filter(good).min_by_key(|f| f.from)?;
        let wait = f.from - now;
        (wait <= PATIENCE).then(|| (f, Duration::from_nanos(wait.max(0) as u64)))
    }

    /// Whether an address is one of the reels, without what comes before on the web.
    pub fn direct(&self, path: &str) -> bool {
        path.len() > 1 && self.reels.contains_key(&path[1..])
    }

    /// Whether an address belongs to this station.
    pub fn about(&self, path: &str) -> bool {
        let mine = |before: &str| path.strip_prefix(before).is_some_and(|r| r.split('/').next() == Some(&*self.station));
        self.direct(path) || mine("/listen/") || mine("/hls/") || self.files.iter().any(|f| f.path == path)
    }
}

impl Reel {
    /// What comes before a piece for who starts from there.
    pub fn opening(&self, n: i64) -> &[u8] {
        match self.opens.range(..=n).next_back() {
            Some((i, b)) if *i != n => b,
            _ => &[],
        }
    }

    /// The first piece that is due at a moment or later.
    pub fn at(&self, d: Moment) -> usize {
        self.pieces.partition_point(|p| p.at < d)
    }
}
