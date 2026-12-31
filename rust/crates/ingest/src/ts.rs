//! Reads MPEG-TS, which is what comes with SRT, as it arrives: H.264 pictures and AAC sound, nothing else. The show begins with the first
//! complete picture, without waiting to look at some seconds of it as other programs do.

use crate::tags::tag;
use base::flv::{PICTURE, SOUND, Tag};
use bytes::{Bytes, BytesMut};

const PACKET: usize = 188;
const CLOCK: i64 = 90; // ticks in a thousandth of a second
const LONGEST: usize = 8 << 20;
/// So nothing comes before the beginning.
const ROOM: i64 = 10_000;

const H264: u8 = 0x1b;
const AAC: u8 = 0x0f;
/// What else may be there that belongs to a show: HEVC, the older sounds, AAC with another heading, and what is described apart.
const OTHERS: [u8; 7] = [0x24, 0x02, 0x03, 0x04, 0x11, 0x81, 0x06];

#[derive(Default)]
pub struct Ts {
    rest: BytesMut,
    /// Where the list of what there is comes, once it is known.
    list: Option<u16>,
    /// What there is.
    pub known: Option<Known>,
    view: Way,
    sound: Way,
    conf: Vec<u8>,
    begun: bool,
    aac: [u8; 2],
    last: Option<i64>,
    zero: i64,
}

#[derive(Clone, Copy, Debug, PartialEq)]
pub enum Known {
    /// It can be read here.
    Mine,
    /// There is something else inside.
    Other,
}

#[derive(Default)]
struct Way {
    id: Option<u16>,
    turn: Option<u8>,
    /// The content so far. None: its beginning was lost.
    body: Option<Vec<u8>>,
}

impl Ts {
    /// Takes what has arrived, and gives the pieces that are whole.
    pub fn put(&mut self, b: &[u8]) -> Vec<Tag> {
        let mut out = vec![];
        self.rest.extend_from_slice(b);
        loop {
            match self.rest.iter().position(|b| *b == 0x47) {
                Some(n) => drop(self.rest.split_to(n)),
                None => self.rest.clear(),
            }
            if self.rest.len() < PACKET {
                return out;
            }
            if self.rest.get(PACKET).is_some_and(|b| *b != 0x47) {
                drop(self.rest.split_to(1)); // it was not a beginning
                continue;
            }
            let p = self.rest.split_to(PACKET).freeze();
            self.packet(&p, &mut out);
        }
    }

    /// What was waiting for something else.
    pub fn end(&mut self) -> Vec<Tag> {
        let mut out = vec![];
        for view in [true, false] {
            let b = if view { self.view.body.take() } else { self.sound.body.take() };
            self.whole(view, b, &mut out);
        }
        out
    }

    fn packet(&mut self, p: &Bytes, out: &mut Vec<Tag>) {
        let (id, begins, turn) = (u16::from_be_bytes([p[1] & 0x1f, p[2]]), p[1] & 0x40 != 0, p[3] & 0x0f);
        let from = if p[3] & 0x20 != 0 { 5 + p[4] as usize } else { 4 };
        if p[1] & 0x80 != 0 || p[3] & 0x10 == 0 || from >= PACKET {
            return;
        }
        let body = &p[from..];
        if id == 0 || Some(id) == self.list {
            if begins && self.known.is_none() {
                self.table(id == 0, body);
            }
            return;
        }
        let view = Some(id) == self.view.id;
        if !view && Some(id) != self.sound.id {
            return;
        }
        let w = if view { &mut self.view } else { &mut self.sound };
        match w.turn.replace(turn) {
            Some(t) if t == turn => return, // the same one again
            Some(t) if (t + 1) & 0x0f != turn => w.body = None,
            _ => {}
        }
        if begins {
            let b = w.body.replace(body.to_vec());
            self.whole(view, b, out);
        } else if let Some(b) = w.body.as_mut().filter(|b| b.len() < LONGEST) {
            b.extend_from_slice(body);
        }
        // The sound says how long it is: there is no need to wait for what follows.
        if !view {
            let b = self.sound.body.take_if(|b| b.len() >= 6 && b[4..6] != [0, 0] && b.len() >= 6 + u16::from_be_bytes([b[4], b[5]]) as usize);
            self.whole(false, b, out);
        }
    }

    /// The first list says where the second one is, and that one says what there is.
    fn table(&mut self, first: bool, b: &[u8]) {
        let read = || -> Option<Vec<(u8, u16)>> {
            let b = b.get(1 + b[0] as usize..)?;
            let n = u16::from_be_bytes([b.get(1)? & 0x0f, *b.get(2)?]) as usize;
            let b = b.get(8..3 + n.checked_sub(4)?)?;
            let id = |b: &[u8]| u16::from_be_bytes([b[0] & 0x1f, b[1]]);
            if first {
                return Some(b.chunks_exact(4).filter(|c| c[..2] != [0, 0]).map(|c| (0, id(&c[2..]))).collect());
            }
            let mut b = b.get(4 + (id(b.get(2..4)?) & 0x0fff) as usize..)?;
            let mut l = vec![];
            while b.len() >= 5 {
                l.push((b[0], id(&b[1..])));
                b = b.get(5 + (u16::from_be_bytes([b[3], b[4]]) & 0x0fff) as usize..).unwrap_or_default();
            }
            Some(l)
        };
        let Some(l) = read() else { return };
        if first {
            self.list = l.first().map(|x| x.1);
            return;
        }
        let of = |kind: u8| l.iter().find(|x| x.0 == kind).map(|x| x.1);
        (self.view.id, self.sound.id) = (of(H264), of(AAC));
        let strange = l.iter().any(|x| OTHERS.contains(&x.0)) && (self.view.id.is_none() || self.sound.id.is_none());
        self.known = Some(if strange { Known::Other } else { Known::Mine });
    }

    /// The moment, in thousandths of a second. The clock begins again after a day.
    fn at(&mut self, ticks: i64) -> i64 {
        let last = *self.last.get_or_insert_with(|| {
            self.zero = ticks;
            ticks
        });
        let near = last + ((ticks - last) << 31 >> 31);
        self.last = Some(near);
        ((near - self.zero) / CLOCK + ROOM).max(0)
    }

    /// A whole block, with its heading.
    fn whole(&mut self, view: bool, b: Option<Vec<u8>>, out: &mut Vec<Tag>) {
        let Some(b) = b.filter(|b| b.len() > 9 && b[..3] == [0, 0, 1] && b[7] & 0x80 != 0) else { return };
        let Some(body) = b.get(9 + b[8] as usize..).filter(|_| b.len() >= 19 || b[7] & 0x40 == 0 && b.len() >= 14) else { return };
        let ticks = |b: &[u8]| (b[0] as i64 >> 1 & 7) << 30 | (b[1] as i64) << 22 | (b[2] as i64 >> 1) << 15 | (b[3] as i64) << 7 | b[4] as i64 >> 1;
        let shown = ticks(&b[9..]);
        let read = if b[7] & 0x40 != 0 { ticks(&b[14..]) } else { shown };
        let at = self.at(read);
        if view { self.picture(at, ((shown - read) << 31 >> 31) / CLOCK, body, out) } else { self.voice(at, body, out) }
    }

    fn picture(&mut self, at: i64, later: i64, b: &[u8], out: &mut Vec<Tag>) {
        let (mut sps, mut pps, mut key) = (None, None, false);
        let mut all = vec![0x27, 1, (later >> 16) as u8, (later >> 8) as u8, later as u8];
        for part in parts(b) {
            match part[0] & 0x1f {
                7 if part.len() > 3 => sps = Some(part),
                8 => pps = Some(part),
                9 | 12 => continue, // marks and filling
                kind => key |= kind == 5,
            }
            all.extend((part.len() as u32).to_be_bytes());
            all.extend_from_slice(part);
        }
        if let (Some(sps), Some(pps)) = (sps, pps) {
            let long = |p: &[u8]| (p.len() as u16).to_be_bytes();
            let conf = [&[0x17, 0, 0, 0, 0, 1, sps[1], sps[2], sps[3], 0xff, 0xe1], &long(sps)[..], sps, &[1], &long(pps), pps].concat();
            if self.conf != conf {
                out.push(tag(PICTURE, at as u32, &conf));
                self.conf = conf;
            }
        }
        // Nothing can be seen before a complete one.
        self.begun |= key && !self.conf.is_empty();
        if self.begun && all.len() > 5 {
            all[0] = if key { 0x17 } else { 0x27 };
            out.push(tag(PICTURE, at as u32, &all));
        }
    }

    fn voice(&mut self, at: i64, mut b: &[u8], out: &mut Vec<Tag>) {
        let mut done = 0;
        while b.len() >= 7 && b[0] == 0xff && b[1] & 0xf6 == 0xf0 {
            let n = (b[3] as usize & 3) << 11 | (b[4] as usize) << 3 | b[5] as usize >> 5;
            let from = if b[1] & 1 == 1 { 7 } else { 9 };
            let Some(body) = b.get(from..n) else { return };
            let (kind, rate, ch) = ((b[2] >> 6) + 1, b[2] >> 2 & 0x0f, (b[2] & 1) << 2 | b[3] >> 6);
            let conf = [kind << 3 | rate >> 1, rate << 7 | ch << 3];
            if self.aac != conf {
                self.aac = conf;
                out.push(tag(SOUND, at as u32, &[0xaf, 0, conf[0], conf[1]]));
            }
            const RATES: [i64; 13] = [96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350];
            let at = at + done * 1_024_000 / RATES.get(rate as usize).copied().unwrap_or(48000);
            out.push(tag(SOUND, at as u32, &[&[0xaf, 1], body].concat()));
            done += 1;
            b = &b[n..];
        }
    }
}

/// The parts of a picture, each after its mark.
fn parts(b: &[u8]) -> impl Iterator<Item = &[u8]> {
    let mut marks: Vec<usize> = vec![];
    let mut i = 0;
    while i + 3 <= b.len() {
        if b[i + 2] > 1 {
            i += 3;
        } else if b[i..i + 3] == [0, 0, 1] {
            marks.push(i);
            i += 3;
        } else {
            i += 1;
        }
    }
    let ends: Vec<usize> = marks.iter().skip(1).copied().chain([b.len()]).collect();
    marks.into_iter().zip(ends).filter_map(|(from, to)| {
        let mut p = &b[from + 3..to];
        while let [rest @ .., 0] = p {
            p = rest;
        }
        (!p.is_empty()).then_some(p)
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::process::Command;

    /// Makes a file with ffmpeg.
    fn film(more: &[&str]) -> Vec<u8> {
        let d = tempfile::tempdir().unwrap();
        let f = d.path().join("x.ts");
        let mut c = Command::new("ffmpeg");
        c.args(["-v", "error", "-f", "lavfi", "-i", "testsrc=s=320x180:r=30:d=3", "-f", "lavfi", "-i", "sine=440:r=44100:d=3", "-ac", "2", "-pix_fmt", "yuv420p"]);
        assert!(c.args(more).args(["-f", "mpegts"]).arg(&f).status().unwrap().success());
        std::fs::read(f).unwrap()
    }

    fn told(l: &[Tag]) -> [usize; 4] {
        let n = |kind: u8, setup: bool| l.iter().filter(|t| t.kind() == kind && (t.content()[1] == 0) == setup).count();
        [n(PICTURE, true), n(PICTURE, false), n(SOUND, true), n(SOUND, false)]
    }

    #[test]
    fn a_film_in_pieces() {
        // With pictures that are shown in another order than the one they come in.
        let b = film(&["-c:v", "libx264", "-g", "60", "-bf", "2", "-c:a", "aac"]);
        let mut x = Ts::default();
        let mut l: Vec<Tag> = b.chunks(1316).flat_map(|b| x.put(b)).collect();
        l.extend(x.end());
        assert_eq!(x.known, Some(Known::Mine));
        let [a, b, c, d] = told(&l);
        assert_eq!((a, b, c), (1, 90, 1));
        assert!((129..=132).contains(&d), "{d}");
        // It is the same film that ffmpeg makes of it.
        let dir = tempfile::tempdir().unwrap();
        let f = dir.path().join("x.flv");
        std::fs::write(&f, [&base::flv::OPENING[..], &l.iter().flat_map(|t| t.0.to_vec()).collect::<Vec<_>>()].concat()).unwrap();
        let o = Command::new("ffmpeg").args(["-v", "error", "-i"]).arg(&f).args(["-map", "0:v", "-f", "framemd5", "-"]).output().unwrap();
        let said = String::from_utf8_lossy(&o.stderr);
        assert!(o.status.success() && said.is_empty(), "{said}");
        assert_eq!(String::from_utf8_lossy(&o.stdout).lines().filter(|l| !l.starts_with('#')).count(), 90);
    }

    #[test]
    fn from_the_middle_and_with_holes() {
        let b = film(&["-c:v", "libx264", "-g", "30", "-bf", "0", "-c:a", "aac", "-mpegts_flags", "+resend_headers", "-pat_period", "0.2"]);
        let from = b.len() / 3 / 188 * 188 + 50; // not even at the beginning of a packet
        let mut x = Ts::default();
        let l = x.put(&b[from..]);
        let first = l.iter().find(|t| t.kind() == PICTURE && t.content()[1] == 1).unwrap();
        assert_eq!(first.content()[0], 0x17, "it begins with a complete picture");
        let mut holes = b.clone();
        holes.drain(b.len() / 2 / 188 * 188..(b.len() / 2 / 188 + 3) * 188);
        let mut x = Ts::default();
        let n = told(&x.put(&holes));
        assert!((80..90).contains(&n[1]), "{n:?}");
    }

    #[test]
    fn something_else() {
        let mut x = Ts::default();
        assert!(x.put(&film(&["-c:v", "libx264", "-c:a", "mp2"])).iter().all(|t| t.kind() != SOUND));
        assert_eq!(x.known, Some(Known::Other));
        assert!(Ts::default().put(&[0x47; 1000]).is_empty());
        assert!(Ts::default().put(&(0..=255).cycle().take(5000).collect::<Vec<u8>>()).is_empty());
    }
}
