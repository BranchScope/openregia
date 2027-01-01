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

pub use engine::{Clip, EncoderFlow, Engine, Flow, Output, To};
pub use film::program::Stop;
pub use push::{Push, Source, State, Status};
pub use reel::{Piece, Reel};
pub use stage::{Beat, Song};
