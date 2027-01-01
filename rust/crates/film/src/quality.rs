//! What an encoder makes.

use crate::FPS;
use crate::area::{Area, area};
use crate::look::Size;
use base::flv::Codec;
use serde::{Deserialize, Serialize};

/// Every output with the same quality shares the encoder.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Hash, Serialize, Deserialize)]
pub struct Quality {
    pub size: Size,
    /// kbps
    pub video: u32,
    /// kbps
    pub audio: u32,
    /// Every second stands on its own: see `gop`.
    pub seconds: bool,
    /// Its complete pictures must stay small: see `burst`.
    pub even: bool,
    /// Always the same weight, even when the picture hardly moves: what some platforms ask for.
    pub steady: bool,
    /// Samples of the sound in a second. 0: the usual ones.
    pub rate: u32,
    /// Pictures a second. 0: as many as `FPS`.
    pub frames: u32,
    /// Only a computer makes the newer ones.
    pub codec: Codec,
}

/// The rate of the sound in a video, unless the platform wants another one.
pub const USUAL: u32 = crate::RATE as u32;

impl Quality {
    /// The same video in H.264, which this server can make too.
    pub fn plain(self) -> Quality {
        Quality { codec: Codec::H264, ..self }
    }

    pub fn fps(&self) -> i64 {
        if self.frames > 0 { self.frames as i64 } else { FPS }
    }

    pub fn rate(&self) -> u32 {
        if self.rate > 0 { self.rate } else { USUAL }
    }

    /// The distance between two complete pictures. Telegram, the calls and the public page hand the video out in pieces of one second.
    pub fn gop(&self) -> i64 {
        if self.seconds { self.fps() } else { 2 * self.fps() }
    }

    /// How much the encoder may send at once, in kbits. Where every second travels on its own, one that weighs much more than the
    /// others arrives late. In a call the pictures behind a complete one wait until it has gone through, and the video stops for a
    /// moment: there it must be small. Elsewhere that would only show, as a flicker every second in what stands still.
    pub fn burst(&self) -> u32 {
        if self.even {
            self.video / 8
        } else if self.seconds {
            self.video / 2
        } else {
            self.video * 3 / 2
        }
    }

    /// The step in which a picture begins.
    pub fn step(&self, picture: i64) -> i64 {
        picture * FPS / self.fps()
    }

    /// The first picture that begins in a step.
    pub fn picture_at(&self, step: i64) -> i64 {
        (step * self.fps() + FPS - 1) / FPS
    }
}

/// As many threads as the picture needs: every one of them costs a little more work.
pub fn threads(s: Size) -> usize {
    match s.w * s.h {
        ..=921_600 => 2,
        921_601..=2_073_600 => 4,
        _ => std::thread::available_parallelism().map_or(4, |n| n.get()).clamp(4, 12),
    }
}

/// The place of a moving picture: everywhere, or across a vertical video at that height.
pub fn across(s: Size, y: i32) -> Area {
    if !s.tall() {
        return area(0, 0, s.w, s.h);
    }
    let h = (s.w * 9 / 16) & !1;
    let y = y.clamp(0, s.h - h) & !1;
    area(0, y, s.w, y + h)
}
