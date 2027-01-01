//! The video travels as FLV, which is what RTMP carries: the first thing every platform reads is then complete. In an MPEG
//! transport stream the format of the sound is known only at the first piece of sound: ffmpeg opened the RTMP stream without it,
//! Telegram took 44.1 kHz for granted, and played 48 kHz sound slowed down.

use base::flv::{FACTS, SOUND, Tag};
use film::Quality;

/// How a stream with pictures alone begins.
pub const SILENT: &[u8] = b"FLV\x01\x01\x00\x00\x00\x09\x00\x00\x00\x00";

pub fn tag(kind: u8, at: i64, content: &[u8]) -> Tag {
    let n = content.len() as u32;
    let mut b = Vec::with_capacity(content.len() + 15);
    b.push(kind);
    b.extend_from_slice(&n.to_be_bytes()[1..]);
    b.extend_from_slice(&(at as u32).to_be_bytes()[1..]);
    b.extend_from_slice(&[(at >> 24) as u8, 0, 0, 0]);
    b.extend_from_slice(content);
    b.extend_from_slice(&(n + 11).to_be_bytes());
    Tag(b.into())
}

/// Says how to read the sound: AAC-LC, stereo. Who does not know takes it for 44.1 kHz, and plays it slowed down.
pub fn sound_heading(q: &Quality) -> Tag {
    const RATES: [u32; 9] = [96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000];
    let i = RATES.iter().position(|r| *r == q.rate()).unwrap_or(3) as u16;
    let how = (2 << 11 | i << 7 | 2 << 3u16).to_be_bytes();
    tag(SOUND, 0, &[0xaf, 0, how[0], how[1]])
}

/// Says what is in the video before anything else.
pub fn facts(q: &Quality) -> Tag {
    let list: [(&str, f64); 9] = [
        ("width", q.size.w as f64),
        ("height", q.size.h as f64),
        ("framerate", q.fps() as f64),
        ("videocodecid", q.codec.code().map_or(7.0, |c| u32::from_be_bytes(c.as_bytes().try_into().unwrap()) as f64)),
        ("videodatarate", q.video as f64),
        ("audiocodecid", 10.0),
        ("audiodatarate", q.audio as f64),
        ("audiosamplerate", q.rate() as f64),
        ("audiosamplesize", 16.0),
    ];
    let mut b = b"\x02\x00\x0aonMetaData\x08".to_vec();
    b.extend_from_slice(&(list.len() as u32 + 1).to_be_bytes());
    let name = |b: &mut Vec<u8>, n: &str| {
        b.extend_from_slice(&(n.len() as u16).to_be_bytes());
        b.extend_from_slice(n.as_bytes());
    };
    for (n, v) in list {
        name(&mut b, n);
        b.push(0);
        b.extend_from_slice(&v.to_be_bytes());
    }
    name(&mut b, "stereo");
    b.extend_from_slice(b"\x01\x01\x00\x00\x09");
    tag(FACTS, 0, &b)
}
