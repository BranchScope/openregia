//! Turns what a station plays into pictures: it draws a card with the track on air, moves it with the music, and has it encoded.
//! Nearly everything stays still from one picture to the next, which is what keeps it light.
//!
//! Nothing here knows where the video goes: that is for the crate `video`. It also runs on the computer of somebody, far from the
//! server: see `far`.

pub mod area;
pub mod bars;
pub mod camera;
pub mod cuts;
pub mod far;
pub mod frame;
pub mod h264;
pub mod icon;
pub mod layout;
pub mod look;
pub mod lyrics;
pub mod make;
pub mod matching;
mod notes;
pub mod painter;
pub mod poster;
pub mod program;
pub mod quality;
mod reader;
pub mod reel;
pub mod scene;
pub mod short;
pub mod text;
pub mod trail;

pub use area::{Picture, Rgb, color, open};
pub use camera::Camera;
pub use cuts::{Cut, Spot, Turn};
pub use look::{Card, Comment, Goal, Look, Poll, PollRow, Size};
pub use lyrics::{Line, read_lrc};
pub use poster::{Poster, poster_size};
pub use quality::Quality;
pub use scene::preview;
pub use short::{Short, Word};

/// Samples of the sound of a video in a second, in stereo.
pub const RATE: usize = 48000;
/// Steps of the clock in a second, and pictures too, unless a video wants more: see `Quality::frames`.
pub const FPS: i64 = 30;
/// Samples that go with one step.
pub const STEP: usize = RATE / FPS as usize;
/// Bars measured in the sound.
pub const BANDS: usize = 64;

pub type Bars = [f32; BANDS];
