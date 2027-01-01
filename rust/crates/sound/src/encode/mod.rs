//! Turns the sound of a station into what travels: MP3, AAC, Ogg.

pub mod aac;
mod flac;
mod mp3;
pub mod ogg;
pub mod opus;
mod vorbis;

pub use aac::Aac;
pub use flac::Flac;
pub use mp3::Mp3;
pub use opus::Opus;
pub use vorbis::Vorbis;

use serde::{Deserialize, Serialize};

#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Codec {
    Mp3,
    Aac,
    /// HE-AAC: half of the sound is rebuilt from the other half. For low bitrates.
    AacPlus,
    /// Vorbis, in Ogg.
    Ogg,
    Opus,
    Flac,
}

impl Codec {
    /// What a player is told it is about to receive.
    pub fn content_type(self) -> &'static str {
        match self {
            Codec::Mp3 => "audio/mpeg",
            Codec::Aac => "audio/aac",
            Codec::AacPlus => "audio/aacp",
            Codec::Ogg | Codec::Opus | Codec::Flac => "application/ogg",
        }
    }

    /// Its titles travel with the sound, and every title begins with headers of its own.
    pub fn is_ogg(self) -> bool {
        matches!(self, Codec::Ogg | Codec::Opus | Codec::Flac)
    }
}

/// What people see of a track.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Names {
    pub title: String,
    pub artist: String,
    pub album: String,
}

/// Whole frames (MPEG), or whole pages (Ogg): it can always be cut between a piece and the next.
#[derive(Debug, PartialEq)]
pub struct Piece {
    /// Whoever arrives later needs the last piece like this before any other.
    pub head: bool,
    pub data: Vec<u8>,
}

pub trait Encoder: Send {
    /// What was heard just before, by who hears this next: it makes no sound, but some formats need it to begin in the middle of one.
    fn before(&mut self, _pcm: &[[i16; 2]]) {}

    fn encode(&mut self, pcm: &[[i16; 2]], out: &mut Vec<Piece>) -> Result<(), String>;

    /// Waits for what is still being encoded, if this one works on its own: before a pause, so that nothing stays behind until the next turn.
    fn settle(&mut self, _out: &mut Vec<Piece>) {}

    /// From here on another track plays. Only the formats that carry titles do something.
    fn title(&mut self, _names: &Names, _out: &mut Vec<Piece>) -> Result<(), String> {
        Ok(())
    }
}

/// An encoder with the settings of a station. Programs that it starts end with the thread that calls this.
pub fn encoder(codec: Codec, kbps: u32) -> Result<Box<dyn Encoder>, String> {
    // A database can still have a bitrate from before they were looked at.
    let near = |format| base::bitrate::closest(format, kbps as i64) as u32;
    Ok(match codec {
        Codec::Mp3 => Box::new(Mp3::new(near("mp3"))?),
        Codec::Aac => Box::new(Aac::new(kbps, false)?),
        Codec::AacPlus => Box::new(Aac::new(near("aacplus"), true)?),
        Codec::Ogg => Box::new(Vorbis::new(near("ogg"))?),
        Codec::Opus => Box::new(Opus::new(kbps)?),
        Codec::Flac => Box::new(Flac::new()?),
    })
}

fn piece(head: bool, data: Vec<u8>, out: &mut Vec<Piece>) {
    if !data.is_empty() {
        out.push(Piece { head, data });
    }
}
