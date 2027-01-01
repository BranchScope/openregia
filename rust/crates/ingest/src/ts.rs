//! Reads MPEG-TS, which is what comes with SRT, as it arrives: H.264 pictures and AAC sound, nothing else. The show begins with the first
//! complete picture, without waiting to look at some seconds of it as other programs do.

use crate::tags::tag;
use base::flv::{PICTURE, SOUND, Tag};
use base::ts::{AAC, Block, Blocks, H264, near, parts};

const CLOCK: i64 = 90; // ticks in a thousandth of a second
/// So nothing comes before the beginning.
const ROOM: i64 = 10_000;

/// What else may be there that belongs to a show: HEVC, the older sounds, AAC with another heading, and what is described apart.
const OTHERS: [u8; 7] = [0x24, 0x02, 0x03, 0x04, 0x11, 0x81, 0x06];

#[derive(Default)]
pub struct Ts {
    blocks: Blocks,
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

impl Ts {
    /// What there is, once it is known.
    pub fn known(&self) -> Option<Known> {
        let l = self.blocks.kinds.as_ref()?;
        let strange = l.iter().any(|x| OTHERS.contains(x)) && !(l.contains(&H264) && l.contains(&AAC));
        Some(if strange { Known::Other } else { Known::Mine })
    }

    /// Takes what has arrived, and gives the pieces that are whole.
    pub fn put(&mut self, b: &[u8]) -> Vec<Tag> {
        let l = self.blocks.put(b);
        self.read(l)
    }

    /// What was waiting for something else.
    pub fn end(&mut self) -> Vec<Tag> {
        let l = self.blocks.end();
        self.read(l)
    }

    fn read(&mut self, l: Vec<Block>) -> Vec<Tag> {
        let mut out = vec![];
        for b in l.iter().filter(|b| b.kind == H264 || b.kind == AAC) {
            let at = self.at(b.read);
            if b.kind == H264 { self.picture(at, near(0, b.shown - b.read) / CLOCK, &b.body, &mut out) } else { self.voice(at, &b.body, &mut out) }
        }
        out
    }

    /// The moment, in thousandths of a second. The clock begins again after a day.
    fn at(&mut self, ticks: i64) -> i64 {
        let last = *self.last.get_or_insert_with(|| {
            self.zero = ticks;
            ticks
        });
        let now = near(last, ticks);
        self.last = Some(now);
        ((now - self.zero) / CLOCK + ROOM).max(0)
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

#[cfg(test)]
mod tests {
    use super::*;
    use std::process::Command;

    #[test]
    fn nothing_that_arrives_breaks_it() {
        let film = film(&["-c:v", "libx264", "-g", "30", "-c:a", "aac", "-t", "0.3"]);
        noise::spoil(&[&film[..film.len().min(30 * 188)]], 3000, |b| {
            let mut x = Ts::default();
            b.chunks(1316).for_each(|b| drop(x.put(b)));
            x.end();
            x.known();
        });
    }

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

    /// The times of this form start again from zero after 26 hours and a half.
    #[test]
    fn after_a_day() {
        let b = film(&["-c:v", "libx264", "-g", "30", "-bf", "0", "-c:a", "aac", "-output_ts_offset", "95442"]);
        let mut x = Ts::default();
        let mut l: Vec<Tag> = b.chunks(1316).flat_map(|b| x.put(b)).collect();
        l.extend(x.end());
        for kind in [PICTURE, SOUND] {
            let at: Vec<i64> = l.iter().filter(|t| t.kind() == kind && t.content()[1] != 0).map(|t| t.at()).collect();
            assert!(at.len() >= 90 && at.windows(2).all(|t| (0..60).contains(&(t[1] - t[0]))), "{kind}: {at:?}");
        }
    }

    #[test]
    fn a_film_in_pieces() {
        // With pictures that are shown in another order than the one they come in.
        let b = film(&["-c:v", "libx264", "-g", "60", "-bf", "2", "-c:a", "aac"]);
        let mut x = Ts::default();
        let mut l: Vec<Tag> = b.chunks(1316).flat_map(|b| x.put(b)).collect();
        l.extend(x.end());
        assert_eq!(x.known(), Some(Known::Mine));
        let [a, b, c, d] = told(&l);
        assert_eq!((a, b, c), (1, 90, 1));
        assert!((129..=132).contains(&d), "{d}");
        // It is the same film that ffmpeg makes of it.
        let dir = tempfile::tempdir().unwrap();
        let f = dir.path().join("x.flv");
        std::fs::write(&f, [base::flv::OPENING, &l.iter().flat_map(|t| t.0.to_vec()).collect::<Vec<_>>()].concat()).unwrap();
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
        assert_eq!(x.known(), Some(Known::Other));
        assert!(Ts::default().put(&[0x47; 1000]).is_empty());
        assert!(Ts::default().put(&(0..=255).cycle().take(5000).collect::<Vec<u8>>()).is_empty());
    }
}
