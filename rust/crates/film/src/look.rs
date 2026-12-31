//! What a video shows.

use crate::area::{Picture, Rgb};
use crate::lyrics::Line;
use base::Time;
use base::Piece;
use serde::{Deserialize, Serialize};
use std::collections::BTreeMap;

/// The resolution of a video.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Hash, Serialize, Deserialize)]
pub struct Size {
    pub w: i32,
    pub h: i32,
}

impl Size {
    pub const fn new(w: i32, h: i32) -> Size {
        Size { w, h }
    }

    pub fn tall(self) -> bool {
        self.h > self.w
    }

    /// How large a point of the arrangements is.
    pub fn scale(self) -> f64 {
        self.w.min(self.h) as f64 / 720.0
    }
}

/// What stays the same from one track to the next.
#[derive(Clone, Default, Serialize, Deserialize)]
pub struct Look {
    pub station: String,
    pub tagline: String,
    pub address: String,
    pub accent: Rgb,
    /// Behind everything.
    #[serde(skip)]
    pub photo: Option<Picture>,
    /// They move with the music.
    pub bars: bool,
    #[serde(skip)]
    pub logo: Option<Picture>,
    /// Where the pieces go, when the station does not want the usual places.
    pub layouts: BTreeMap<String, Vec<Piece>>,
}

/// What changes with every track.
#[derive(Clone, Default, Serialize, Deserialize)]
pub struct Card {
    pub label: String,
    pub title: String,
    pub artist: String,
    pub next: String,
    /// None draws one with the initials of the station.
    #[serde(skip)]
    pub cover: Option<Picture>,
    pub started: Time,
    /// Seconds. 0 when nobody knows.
    pub length: f64,
    pub lyrics: Vec<Line>,
    pub comment: Option<Comment>,
    /// Under the comment.
    pub poll: Option<Poll>,
    /// Under both.
    pub goal: Option<Goal>,
}

/// What somebody wrote, chosen to be shown to everybody.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
pub struct Comment {
    pub author: String,
    pub text: String,
}

/// A vote among a few tracks.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
pub struct Poll {
    pub label: String,
    pub rows: Vec<PollRow>,
    /// -1 without.
    pub winner: i32,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
pub struct PollRow {
    pub title: String,
    pub artist: String,
    pub share: f64,
    pub votes: i64,
}

/// What the station needs money for, and how far it is.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
pub struct Goal {
    pub title: String,
    /// "40 € to go"
    pub left: String,
    /// "160 € / 200 €"
    pub sum: String,
    pub share: f64,
}
