//! Takes in the sound and the video of a program such as OBS, in whichever way it sends them: RTMP, SRT or WebRTC (WHIP). Nothing is
//! encoded again on the way.

mod mkv;
mod rtmp;
mod srt;
mod tags;
mod ts;
mod whip;

pub use rtmp::rtmp;
pub use srt::Srt;
pub use whip::Program;

use bytes::Bytes;
use std::net::SocketAddr;
use tokio_util::sync::CancellationToken;

/// A bit of sound or a picture, already written the way the recording wants it.
#[derive(Clone, Debug, PartialEq)]
pub struct Piece {
    /// Thousandths of a second, from the beginning.
    pub at: i64,
    pub picture: bool,
    /// A complete picture: a recording can start here.
    pub key: bool,
    pub data: Bytes,
}

/// Who receives it. When it is dropped, the show is over.
pub trait Feed: Send + 'static {
    /// How a recording begins, and the kind of the sound, if there is any. Again when something changes.
    fn head(&mut self, b: Bytes, sound: Option<&'static str>);
    /// The sound alone, ready to go on air. It waits when they send faster than it is played.
    fn sound(&mut self, b: Bytes) -> impl Future<Output = ()> + Send;
    fn piece(&mut self, p: Piece);
}

/// Decides whether a program may come in.
pub trait Door: Clone + Send + Sync + 'static {
    type Feed: Feed;

    /// `leave` sends the program away. The error is what it is told.
    fn open(&self, how: &'static str, station: &str, key: &str, from: SocketAddr, leave: CancellationToken) -> impl Future<Output = Result<Self::Feed, String>> + Send;
}
