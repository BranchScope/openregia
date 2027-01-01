//! Keeps the connections with the video platforms open while OpenRegia is restarted. A small program of its own does it: OpenRegia
//! hands it the video, and when OpenRegia goes away for a moment the platforms keep receiving a card that says so.

mod line;
mod platform;
pub(crate) use platform::follow;
mod server;

pub use line::Line;
pub use server::Server;

use base::Time;
use base::flv::Codec;
use serde::{Deserialize, Serialize};
use std::io::{self, Read, Write};
use std::os::unix::net::UnixStream;
use std::path::PathBuf;
use std::sync::LazyLock;

/// Goes in the name of the image. An update replaces the program only when this number changes, so change it only when something in
/// this module, or in the image, really has to change: that update interrupts the lives.
pub const PROTOCOL: i64 = 2;

/// Where the program waits. Only the containers with that volume can get there.
pub fn socket() -> PathBuf {
    static AT: LazyLock<PathBuf> = LazyLock::new(|| std::env::var("CARRIER").ok().filter(|s| !s.is_empty()).unwrap_or("/carrier/lives.sock".into()).into());
    AT.clone()
}

/// Says where a video goes.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Order {
    pub id: String,
    /// rtmp:// or rtmps://, key included: it stays in memory.
    pub to: String,
    /// For how many seconds the card may stay on air.
    pub hold: i64,
    pub fps: i64,
    /// Samples of sound a second.
    pub rate: i64,
}

/// What OpenRegia gets to know.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Event {
    /// The answer to an order, before anything else, with the codec of what the platform was already receiving, if it was.
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    pub here: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub codec: Option<Codec>,
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    pub on_air: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub since: Option<Time>,
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    pub closed: bool,
    /// By the platform, or by ffmpeg.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub said: String,
}

const ORDER: u8 = b'O';
/// How to read the video, then its first complete picture.
const START: u8 = b'S';
const PIECE: u8 = b'T';
const CARD: u8 = b'C';
const BYE: u8 = b'B';

const BIGGEST: usize = 32 << 20;

fn send(w: &mut impl Write, kind: u8, b: &[u8]) -> io::Result<()> {
    let mut m = Vec::with_capacity(5 + b.len());
    m.push(kind);
    m.extend_from_slice(&(b.len() as u32).to_be_bytes());
    m.extend_from_slice(b);
    w.write_all(&m)
}

fn receive(r: &mut impl Read) -> io::Result<(u8, Vec<u8>)> {
    let mut h = [0; 5];
    r.read_exact(&mut h)?;
    let n = u32::from_be_bytes([h[1], h[2], h[3], h[4]]) as usize;
    if n > BIGGEST {
        return Err(io::ErrorKind::InvalidData.into());
    }
    let mut b = vec![0; n];
    r.read_exact(&mut b)?;
    Ok((h[0], b))
}

/// Whether the separate program is there: only then a live outlives OpenRegia.
pub fn apart() -> bool {
    UnixStream::connect(socket()).is_ok()
}

/// Tells the program that OpenRegia is back: what nobody asks for within a couple of minutes ends.
pub fn hello() {
    hello_at(&socket());
}

fn hello_at(at: &std::path::Path) {
    if let Ok(mut c) = UnixStream::connect(at) {
        let _ = send(&mut c, ORDER, b"{}");
    }
}

/// The pieces of a sound made of AAC, without what comes before each.
pub fn raw_sound(mut b: &[u8]) -> impl Iterator<Item = &[u8]> {
    std::iter::from_fn(move || {
        let h = b.get(..7).filter(|h| h[0] == 0xFF && h[1] & 0xF0 == 0xF0)?;
        let (head, long) = (if h[1] & 1 == 0 { 9 } else { 7 }, (h[3] as usize & 3) << 11 | (h[4] as usize) << 3 | h[5] as usize >> 5);
        let piece = b.get(head..long)?;
        b = &b[long..];
        Some(piece)
    })
}
