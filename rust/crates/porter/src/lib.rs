//! Keeps the music going for who listens while OpenRegia is being replaced.
//!
//! The doors where listeners come in belong to the carrier, a small program that an update leaves alone. Whoever knocks is handed to OpenRegia
//! together with their connection, which from then on does not pass through the carrier. When OpenRegia is about to be replaced it hands the
//! connections back, with a stock of sound; the new one takes them again, between two tracks.

mod doors;
pub mod gob;
mod porter;
mod stock;
mod titles;

pub use doors::{Arrival, Doors, STREAM, WEB, store, stored};
pub use porter::{ADDRESSES, Porter};
pub use stock::{File, Moment, Piece, RESERVE, Reel, SECOND, Stock, moment};
pub use titles::{TITLE_EVERY, Titles, title_block};

use base::Time;
use serde::{Deserialize, Serialize};

/// The letters that the connection of the carrier understands, besides those of the lives.
pub const STOCK_IN: u8 = b'P';
pub const STOCK_OUT: u8 = b'G';

/// Somebody who listens, on the way from one program to the other.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Listener {
    pub station: String,
    /// station/mount: the name of the reel.
    pub mount: String,
    pub titled: bool,
    pub titles: Titles,
    pub bytes: i64,
    /// They arrived while OpenRegia was away.
    pub new: bool,
    /// For those: when, and the request they made.
    pub since: Time,
    #[serde(with = "base64_or_null")]
    pub asked: Vec<u8>,
    /// They wait in silence: no reel is for them.
    pub held: bool,
    /// What OpenRegia knows of them.
    pub note: serde_json::Value,
}

mod base64_or_null {
    use base64::prelude::{BASE64_STANDARD, Engine};
    use serde::{Deserialize, Deserializer, Serializer, de::Error};

    pub fn serialize<S: Serializer>(b: &[u8], s: S) -> Result<S::Ok, S::Error> {
        s.serialize_str(&BASE64_STANDARD.encode(b))
    }

    pub fn deserialize<'a, D: Deserializer<'a>>(d: D) -> Result<Vec<u8>, D::Error> {
        let s = Option::<String>::deserialize(d)?.unwrap_or_default();
        BASE64_STANDARD.decode(s).map_err(D::Error::custom)
    }
}
