//! The pages of Ogg: whatever is inside, they are cut and signed in the same way.

use super::Names;
use std::sync::atomic::{AtomicU32, Ordering};

const NOTHING_ENDS: u64 = u64::MAX;

pub struct Pages {
    serial: u32,
    number: u32,
    lengths: Vec<u8>,
    body: Vec<u8>,
    moment: u64,
    continues: bool, // the page begins in the middle of a packet
}

const TABLE: [u32; 256] = {
    let mut t = [0; 256];
    let mut i = 0;
    while i < 256 {
        let mut v = (i as u32) << 24;
        let mut bit = 0;
        while bit < 8 {
            v = v << 1 ^ if v >> 31 == 1 { 0x04C1_1DB7 } else { 0 };
            bit += 1;
        }
        t[i] = v;
        i += 1;
    }
    t
};

fn sum(page: &[u8]) -> u32 {
    page.iter().fold(0, |s, b| s << 8 ^ TABLE[(s >> 24) as usize ^ *b as usize])
}

/// Every stream needs a number that the one before does not have.
pub fn serial() -> u32 {
    static NEXT: AtomicU32 = AtomicU32::new(0);
    let n = NEXT.fetch_add(1, Ordering::Relaxed);
    (base::Time::now().0 as u32).wrapping_mul(0x9E37_79B1).wrapping_add(n)
}

impl Default for Pages {
    fn default() -> Self {
        Pages { serial: serial(), number: 0, lengths: vec![], body: vec![], moment: NOTHING_ENDS, continues: false }
    }
}

impl Pages {
    /// Adds a packet to the page. `moment` is where the sound is at its end, in samples.
    pub fn packet(&mut self, data: &[u8], moment: u64, out: &mut Vec<u8>) {
        let mut data = data;
        loop {
            if self.lengths.len() == 255 {
                self.close(false, out);
                self.continues = true;
            }
            let n = data.len().min(255);
            self.lengths.push(n as u8);
            self.body.extend_from_slice(&data[..n]);
            data = &data[n..];
            if n < 255 {
                break;
            }
        }
        self.moment = moment;
    }

    /// Nothing has been written yet.
    pub fn is_new(&self) -> bool {
        self.number == 0
    }

    /// Ends a stream with an empty page.
    pub fn end(&mut self, moment: u64, out: &mut Vec<u8>) {
        self.moment = moment;
        self.close(true, out);
    }

    /// Writes the page. The last one of a stream says so.
    pub fn close(&mut self, last: bool, out: &mut Vec<u8>) {
        if self.lengths.is_empty() && !last {
            return;
        }
        let from = out.len();
        out.extend_from_slice(b"OggS\0");
        out.push(self.continues as u8 | ((self.number == 0) as u8) << 1 | (last as u8) << 2);
        out.extend_from_slice(&self.moment.to_le_bytes());
        out.extend_from_slice(&self.serial.to_le_bytes());
        out.extend_from_slice(&self.number.to_le_bytes());
        out.extend_from_slice(&[0; 4]);
        out.push(self.lengths.len() as u8);
        out.append(&mut self.lengths);
        out.append(&mut self.body);
        let sum = sum(&out[from..]);
        out[from + 22..from + 26].copy_from_slice(&sum.to_le_bytes());
        self.number += 1;
        self.moment = NOTHING_ENDS;
        self.continues = false;
    }
}

/// The names of a track, as Vorbis, Opus and FLAC write them.
pub fn comments(n: &Names) -> Vec<u8> {
    let list: Vec<String> =
        [("TITLE", &n.title), ("ARTIST", &n.artist), ("ALBUM", &n.album)].into_iter().filter(|(_, v)| !v.is_empty()).map(|(k, v)| format!("{k}={v}")).collect();
    let mut b = vec![];
    let mut text = |s: &str| {
        b.extend_from_slice(&(s.len() as u32).to_le_bytes());
        b.extend_from_slice(s.as_bytes());
    };
    text("OpenRegia");
    let mut rest = vec![];
    for l in &list {
        rest.extend_from_slice(&(l.len() as u32).to_le_bytes());
        rest.extend_from_slice(l.as_bytes());
    }
    b.extend_from_slice(&(list.len() as u32).to_le_bytes());
    b.append(&mut rest);
    b
}

/// The length of the page at the beginning of some data, when there is a whole one.
pub fn page(data: &[u8]) -> Option<usize> {
    if data.len() < 27 || &data[..4] != b"OggS" {
        return None;
    }
    let head = 27 + data[26] as usize;
    let long = head + data.get(27..head)?.iter().map(|n| *n as usize).sum::<usize>();
    (data.len() >= long).then_some(long)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn long_packets_go_on_in_the_next_page() {
        let mut p = Pages::default();
        let mut out = vec![];
        p.packet(&[1; 10], 0, &mut out);
        p.close(false, &mut out);
        p.packet(&[7; 100_000], 960, &mut out);
        p.close(true, &mut out);
        let mut pages = vec![];
        let mut rest = &out[..];
        while let Some(n) = page(rest) {
            let mut one = rest[..n].to_vec();
            let signed = u32::from_le_bytes(one[22..26].try_into().unwrap());
            one[22..26].fill(0);
            assert_eq!(sum(&one), signed);
            pages.push((one[5], i64::from_le_bytes(one[6..14].try_into().unwrap())));
            rest = &rest[n..];
        }
        assert!(rest.is_empty());
        assert_eq!(pages, [(2, 0), (0, -1), (5, 960)]);
    }
}
