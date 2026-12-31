//! Reads the pieces of a live video, the way RTMP carries them.

use bytes::Bytes;
use std::io::{self, Read};

/// How a stream with sound and pictures begins.
pub const OPENING: &[u8] = b"FLV\x01\x05\x00\x00\x00\x09\x00\x00\x00\x00";

pub const SOUND: u8 = 8;
pub const PICTURE: u8 = 9;
pub const FACTS: u8 = 18;

/// One piece of sound or one picture: 11 bytes of heading, the content, and 4 bytes with its length.
#[derive(Clone, Debug, PartialEq)]
pub struct Tag(pub Bytes);

/// How long a whole piece is, from its heading.
pub fn length(h: &[u8]) -> usize {
    11 + ((h[1] as usize) << 16 | (h[2] as usize) << 8 | h[3] as usize) + 4
}

/// Takes the next piece.
pub fn read(r: &mut impl Read) -> io::Result<Tag> {
    let mut h = [0; 11];
    r.read_exact(&mut h)?;
    let mut t = vec![0; length(&h)];
    t[..11].copy_from_slice(&h);
    r.read_exact(&mut t[11..])?;
    Ok(Tag(t.into()))
}

/// Divides a block made of whole pieces. What is left over at the end is dropped.
pub fn split(mut b: Bytes) -> Vec<Tag> {
    let mut out = Vec::new();
    while b.len() >= 15 {
        let n = length(&b);
        if n > b.len() {
            break;
        }
        out.push(Tag(b.split_to(n)));
    }
    out
}

impl Tag {
    pub fn kind(&self) -> u8 {
        self.0[0] & 0x1f
    }

    /// Tells whether it says how to read what comes next, instead of being sound or a picture.
    pub fn setup(&self) -> bool {
        self.kind() == FACTS || matches!(self.kind(), SOUND | PICTURE) && self.0.len() > 16 && self.0[12] == 0
    }

    /// Tells whether it is a complete picture, from which the video can start.
    pub fn whole(&self) -> bool {
        self.kind() == PICTURE && !self.setup() && self.0[11] >> 4 == 1
    }

    pub fn content(&self) -> &[u8] {
        &self.0[11..self.0.len() - 4]
    }

    /// Its moment, in thousandths of a second.
    pub fn at(&self) -> i64 {
        let t = &self.0;
        (t[7] as i64) << 24 | (t[4] as i64) << 16 | (t[5] as i64) << 8 | t[6] as i64
    }

    /// A copy that goes at another moment.
    pub fn moved(&self, at: i64) -> Tag {
        let mut t = self.0.to_vec();
        t[4] = (at >> 16) as u8;
        t[5] = (at >> 8) as u8;
        t[6] = at as u8;
        t[7] = (at >> 24) as u8;
        Tag(t.into())
    }
}
