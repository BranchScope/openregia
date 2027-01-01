//! The live video of a station: it follows the sound, has the pictures drawn and encoded (see the crate `film`), and sends the
//! result to the platforms, the calls and the public page.

pub mod carry;
mod encoder;
mod engine;
mod jar;
mod mix;
mod newer;
mod pieces;
mod push;
mod reel;
pub mod stage;

/// How long an encoder goes on, and a connection with a platform: after 24 days and 20 hours the times of an FLV start again from zero, and
/// who receives the video would take everything that follows for old.
pub const LONGEST: std::time::Duration = std::time::Duration::from_secs(24 * 86400);

pub use engine::{Clip, EncoderFlow, Engine, Flow, Output, To};
pub use film::program::Stop;
pub use push::{Push, Source, State, Status};
pub use reel::{Piece, Reel};
pub use stage::{Beat, Song};
