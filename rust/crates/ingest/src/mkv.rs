//! The pieces of WebRTC have no recording around them: this writes one, a Matroska file that never ends, with H.264 pictures and Opus sound.

use bytes::Bytes;

fn element(id: u32, parts: &[&[u8]]) -> Vec<u8> {
    let n: usize = parts.iter().map(|p| p.len()).sum();
    let mut b = name(id);
    b.extend((1 << 56 | n as u64).to_be_bytes());
    parts.iter().for_each(|p| b.extend_from_slice(p));
    b
}

fn name(id: u32) -> Vec<u8> {
    let b = id.to_be_bytes();
    b[id.leading_zeros() as usize / 8..].to_vec()
}

fn number(id: u32, v: u64) -> Vec<u8> {
    element(id, &[&v.to_be_bytes()])
}

/// The length of what nobody knows when it will end.
const ENDLESS: [u8; 8] = [1, 255, 255, 255, 255, 255, 255, 255];

/// Begins a recording. `conf` is the AVCDecoderConfigurationRecord, when there are pictures. The size written here does not count: the
/// pictures say theirs.
pub fn head(conf: Option<&[u8]>) -> Bytes {
    let ebml = [number(0x4286, 1), number(0x42f7, 1), number(0x42f2, 4), number(0x42f3, 8), element(0x4282, &[b"matroska"]), number(0x4287, 4), number(0x4285, 2)];
    let mut b = element(0x1a45dfa3, &[&ebml.concat()]);
    b.extend(name(0x18538067));
    b.extend(ENDLESS);
    b.extend(element(0x1549a966, &[&number(0x2ad7b1, 1_000_000), &element(0x4d80, &[b"OpenRegia"]), &element(0x5741, &[b"OpenRegia"])]));
    let opus = [&b"OpusHead"[..], &[1, 2, 0, 0, 0x80, 0xbb, 0, 0, 0, 0, 0]].concat();
    let sound = element(0xe1, &[&element(0xb5, &[&48000f64.to_be_bytes()]), &number(0x9f, 2)]);
    let track = |n: u64, kind: u64, codec: &[u8], conf: &[u8], more: &[u8]| {
        element(0xae, &[&number(0xd7, n), &number(0x73c5, n), &number(0x83, kind), &number(0x9c, 0), &element(0x86, &[codec]), &element(0x63a2, &[conf]), more])
    };
    let mut tracks = track(1, 2, b"A_OPUS", &opus, &sound);
    if let Some(conf) = conf {
        tracks.extend(track(2, 1, b"V_MPEG4/ISO/AVC", conf, &element(0xe0, &[&number(0xb0, 1920), &number(0xba, 1080)])));
    }
    b.extend(element(0x1654ae6b, &[&tracks]));
    b.into()
}

/// Writes a piece. Each one lives in a group of its own, so a recording can start at any complete picture.
pub fn block(picture: bool, key: bool, at: i64, b: &[u8]) -> Bytes {
    let track = if picture { 0x82 } else { 0x81 };
    let flags = if key || !picture { 0x80 } else { 0 };
    element(0x1f43b675, &[&number(0xe7, at.max(0) as u64), &element(0xa3, &[&[track, 0, 0, flags], b])]).into()
}
