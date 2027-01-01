//! Reads the pieces of a live video, the way RTMP carries them.

use bytes::Bytes;
use serde::{Deserialize, Serialize};
use std::io::{self, Read};

/// How a stream with sound and pictures begins.
pub const OPENING: &[u8] = b"FLV\x01\x05\x00\x00\x00\x09\x00\x00\x00\x00";

pub const SOUND: u8 = 8;
pub const PICTURE: u8 = 9;
pub const FACTS: u8 = 18;

/// How pictures are encoded. The newer codecs weigh half for a picture that looks almost the same.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Codec {
    #[default]
    H264,
    Hevc,
    Av1,
}

impl Codec {
    pub const NEWER: [Codec; 2] = [Codec::Hevc, Codec::Av1];

    /// How people call it.
    pub fn name(self) -> &'static str {
        match self {
            Codec::H264 => "H.264",
            Codec::Hevc => "HEVC",
            Codec::Av1 => "AV1",
        }
    }

    /// How the programs call it.
    pub fn id(self) -> &'static str {
        match self {
            Codec::H264 => "h264",
            Codec::Hevc => "hevc",
            Codec::Av1 => "av1",
        }
    }

    /// One of the newer ones, by its id.
    pub fn newer(id: &str) -> Option<Codec> {
        Codec::NEWER.into_iter().find(|c| c.id() == id)
    }

    /// The name of a newer one in Enhanced RTMP, which carries them: https://github.com/veovera/enhanced-rtmp
    pub fn code(self) -> Option<&'static str> {
        match self {
            Codec::H264 => None,
            Codec::Hevc => Some("hvc1"),
            Codec::Av1 => Some("av01"),
        }
    }
}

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

    /// What the first byte of a picture in one of the newer codecs says: 0 how to read the pictures, 1 and 3 a picture, the others
    /// something about them.
    fn newer(&self) -> Option<u8> {
        (self.kind() == PICTURE && self.0.len() >= 20 && self.0[11] & 0x80 != 0).then(|| self.0[11] & 0x0f)
    }

    /// The one of a picture. None: one that nobody here knows.
    pub fn codec(&self) -> Option<Codec> {
        match self.newer() {
            None => Some(Codec::H264),
            Some(_) => Codec::NEWER.into_iter().find(|c| c.code().is_some_and(|n| n.as_bytes() == &self.0[12..16])),
        }
    }

    /// Tells whether it says how to read what comes next, instead of being sound or a picture.
    pub fn setup(&self) -> bool {
        match self.newer() {
            Some(n) => n == 0,
            None => self.kind() == FACTS || matches!(self.kind(), SOUND | PICTURE) && self.0.len() > 16 && self.0[12] == 0,
        }
    }

    /// Tells whether it is a picture, and not something about the pictures.
    pub fn shown(&self) -> bool {
        match self.newer() {
            Some(n) => n == 1 || n == 3,
            None => self.kind() == PICTURE && self.0.len() > 16 && self.0[12] == 1,
        }
    }

    /// Tells whether it is a complete picture, from which the video can start.
    pub fn whole(&self) -> bool {
        self.shown() && self.0[11] >> 4 & 7 == 1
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

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn nothing_that_arrives_breaks_it() {
        let sound = [&[8, 0, 0, 4, 0, 0, 9, 0, 0, 0, 0, 0xaf, 0, 0x12, 0x10][..], &15u32.to_be_bytes()].concat();
        let picture = [&[9, 0, 0, 6, 0, 0, 9, 0, 0, 0, 0, 0x17, 1, 0, 0, 0, 7][..], &17u32.to_be_bytes()].concat();
        noise::spoil(&[&sound, &picture, &[&sound[..], &picture, &sound].concat()], 50_000, |b| {
            split(Bytes::copy_from_slice(b)).iter().for_each(|t| _ = (t.kind(), t.at(), t.content().len()));
            let mut r = b;
            while let Ok(t) = read(&mut r) {
                let _ = (t.kind(), t.at(), t.content().len());
            }
        });
    }

    #[test]
    fn pictures() {
        let tag = |content: &[u8]| {
            let n = content.len() as u8;
            Tag([&[PICTURE, 0, 0, n, 0, 0, 5, 0, 0, 0, 0], content, &[0, 0, 0, 11 + n]].concat().into())
        };
        let named = |first: u8, code: &str| tag(&[&[first], code.as_bytes(), &[1, 2, 3, 4]].concat());
        let (h264, hevc, av1) = (Some(Codec::H264), Some(Codec::Hevc), Some(Codec::Av1));
        for (what, t, codec, setup, shown, whole) in [
            ("H.264, how to read it", tag(&[0x17, 0, 0, 0, 0, 1]), h264, true, false, false),
            ("H.264, complete", tag(&[0x17, 1, 0, 0, 0, 1]), h264, false, true, true),
            ("H.264, one of the others", tag(&[0x27, 1, 0, 0, 0, 1]), h264, false, true, false),
            ("H.264, the end", tag(&[0x17, 2, 0, 0, 0, 0]), h264, false, false, false),
            ("HEVC, how to read it", named(0x90, "hvc1"), hevc, true, false, false),
            ("HEVC, complete, shown later", named(0x91, "hvc1"), hevc, false, true, true),
            ("HEVC, complete", named(0x93, "hvc1"), hevc, false, true, true),
            ("HEVC, one of the others", named(0xa3, "hvc1"), hevc, false, true, false),
            ("HEVC, the end", named(0x92, "hvc1"), hevc, false, false, false),
            ("HEVC, its colors", named(0xd4, "hvc1"), hevc, false, false, false),
            ("AV1, complete", named(0x91, "av01"), av1, false, true, true),
            ("another one", named(0x93, "vp09"), None, false, true, true),
        ] {
            assert_eq!((t.codec(), t.setup(), t.shown(), t.whole(), t.at()), (codec, setup, shown, whole, 5), "{what}");
        }
    }
}
