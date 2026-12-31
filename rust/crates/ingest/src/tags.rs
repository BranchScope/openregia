//! Turns the pieces of RTMP, or of anything that became FLV, into those of a feed.

use crate::{Feed, Piece};
use base::flv::{FACTS, OPENING, PICTURE, SOUND, Tag};
use bytes::{BufMut, BytesMut};

#[derive(Default)]
pub struct Tags {
    facts: Option<Tag>,
    video: Option<Tag>,
    audio: Option<Tag>,
    /// How the sound is made.
    aac: Vec<u8>,
    first: Option<i64>,
}

impl Tags {
    fn head(&self, to: &mut impl Feed) {
        let mut b = BytesMut::from(OPENING);
        for t in [&self.facts, &self.video, &self.audio].into_iter().flatten() {
            b.put_slice(&t.0);
        }
        to.head(b.freeze(), self.audio.is_some().then_some("audio/aac"));
    }

    pub async fn put(&mut self, t: Tag, to: &mut impl Feed) {
        if t.0.len() < 17 {
            return;
        }
        if t.kind() == FACTS {
            self.facts = Some(t.moved(0));
            return;
        }
        let at = (t.at() - *self.first.get_or_insert(t.at())).max(0);
        let body = t.content();
        match t.kind() {
            // Only AAC, which is what every program sends.
            SOUND if body[0] >> 4 == 10 => {
                if body[1] == 0 {
                    if self.aac != body[2..] {
                        self.aac = body[2..].to_vec();
                        self.audio = Some(t.moved(0));
                        self.head(to);
                    }
                    return;
                }
                if let Some(h) = adts(&self.aac, body.len() - 2) {
                    to.sound([&h[..], &body[2..]].concat().into()).await;
                }
                to.piece(Piece { at, picture: false, key: false, data: t.moved(at).0 });
            }
            PICTURE => {
                let (setup, key) = picture(body);
                if !setup {
                    return to.piece(Piece { at, picture: true, key, data: t.moved(at).0 });
                }
                if self.video.as_ref().is_none_or(|v| v.content() != body) {
                    self.video = Some(t.moved(0));
                    self.head(to);
                }
            }
            _ => {}
        }
    }
}

/// Whether it says how to read the ones that follow, and whether it is complete. The newer codecs (HEVC, AV1) say it in another way.
fn picture(b: &[u8]) -> (bool, bool) {
    if b[0] & 0x80 != 0 {
        let kind = b[0] & 0x0f;
        return (kind == 0, b[0] >> 4 & 7 == 1 && (kind == 1 || kind == 3));
    }
    (b[1] == 0 && b[0] & 0x0f == 7, b[0] >> 4 == 1)
}

/// What goes before each piece of AAC when nothing else says how to read it.
fn adts(conf: &[u8], n: usize) -> Option<[u8; 7]> {
    let (a, b) = (*conf.first()?, *conf.get(1)?);
    let (kind, rate, ch) = (a >> 3, (a & 7) << 1 | b >> 7, b >> 3 & 0x0f);
    if rate > 12 || kind == 0 {
        return None;
    }
    let kind = if kind > 4 { 2 } else { kind }; // the efficient kinds say the plain one inside
    let n = n + 7;
    Some([0xff, 0xf1, (kind - 1) << 6 | rate << 2 | ch >> 2, ch << 6 | (n >> 11) as u8, (n >> 3) as u8, (n << 5) as u8 | 0x1f, 0xfc])
}

/// Writes a piece the way FLV does.
pub fn tag(kind: u8, at: u32, b: &[u8]) -> Tag {
    let mut t = BytesMut::with_capacity(b.len() + 15);
    t.put_u8(kind);
    t.put_uint(b.len() as u64, 3);
    t.put_uint(at as u64 & 0xff_ffff, 3);
    t.put_u8((at >> 24) as u8);
    t.put_slice(&[0; 3]);
    t.put_slice(b);
    t.put_u32(b.len() as u32 + 11);
    Tag(t.freeze())
}

#[cfg(test)]
pub mod tests {
    use super::*;
    use bytes::Bytes;

    /// Keeps what it receives.
    #[derive(Default)]
    pub struct Shelf {
        pub heads: Vec<(Bytes, Option<&'static str>)>,
        pub heard: Vec<Bytes>,
        pub pieces: Vec<Piece>,
    }

    impl Feed for Shelf {
        fn head(&mut self, b: Bytes, sound: Option<&'static str>) {
            self.heads.push((b, sound));
        }
        async fn sound(&mut self, b: Bytes) {
            self.heard.push(b);
        }
        fn piece(&mut self, p: Piece) {
            self.pieces.push(p);
        }
    }

    #[tokio::test]
    async fn from_flv() {
        let (mut x, mut s) = (Tags::default(), Shelf::default());
        for (kind, at, b) in [
            (FACTS, 0, &b"\x02\0\x0aonMetaData"[..]),
            (PICTURE, 5000, &[0x17, 0, 0, 0, 0, 1, 2]),
            (SOUND, 5000, &[0xaf, 0, 0x11, 0x90]),
            (SOUND, 5000, &[0xaf, 0, 0x11, 0x90]),
            (PICTURE, 5010, &[0x17, 1, 0, 0, 0, 9]),
            (SOUND, 5023, &[0xaf, 1, 7, 8, 9]),
            (PICTURE, 5043, &[0x27, 1, 0, 0, 0, 9]),
            (SOUND, 5050, &[0x2f, 1, 7]),
        ] {
            x.put(tag(kind, at, b), &mut s).await;
        }
        assert_eq!(s.heads.iter().map(|h| h.1).collect::<Vec<_>>(), [None, Some("audio/aac")], "the same setup says nothing new");
        assert!(s.heads[1].0.starts_with(OPENING));
        assert_eq!(s.heard, [Bytes::from_static(&[0xff, 0xf1, 0x4c, 0x80, 0x01, 0x5f, 0xfc, 7, 8, 9])]);
        assert_eq!(s.pieces.iter().map(|p| (p.at, p.picture, p.key)).collect::<Vec<_>>(), [(10, true, true), (23, false, false), (43, true, false)]);
    }

    #[test]
    fn newer_codecs() {
        assert_eq!((picture(&[0x90, 0]), picture(&[0x91, 0]), picture(&[0xa1, 0])), ((true, false), (false, true), (false, false)));
    }
}
