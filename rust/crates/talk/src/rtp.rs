//! A packet of sound or of pictures, as it travels.

use std::sync::Arc;

#[derive(Clone, Debug, Default, PartialEq)]
pub struct Packet {
    pub kind: u8,
    pub mark: bool,
    pub seq: u16,
    pub ts: u32,
    pub ssrc: u32,
    pub body: Arc<[u8]>,
}

impl Packet {
    pub fn read(b: &[u8]) -> Option<Packet> {
        if b.len() < 12 || b[0] >> 6 != 2 {
            return None;
        }
        let n32 = |i: usize| u32::from_be_bytes(b[i..i + 4].try_into().unwrap());
        let mut at = 12 + 4 * (b[0] & 15) as usize;
        if b[0] & 0x10 != 0 {
            at += 4 + 4 * u16::from_be_bytes(b.get(at + 2..at + 4)?.try_into().unwrap()) as usize;
        }
        let mut end = b.len();
        if b[0] & 0x20 != 0 {
            end = end.checked_sub(b[end - 1] as usize)?;
        }
        let body = b.get(at..end)?.into();
        Some(Packet { kind: b[1] & 0x7f, mark: b[1] & 0x80 != 0, seq: u16::from_be_bytes([b[2], b[3]]), ts: n32(4), ssrc: n32(8), body })
    }

    pub fn write(&self) -> Vec<u8> {
        let mut b = Vec::with_capacity(12 + self.body.len());
        b.extend([0x80, self.kind | (self.mark as u8) << 7]);
        b.extend(self.seq.to_be_bytes());
        b.extend(self.ts.to_be_bytes());
        b.extend(self.ssrc.to_be_bytes());
        b.extend_from_slice(&self.body);
        b
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn nothing_that_arrives_breaks_it() {
        let ext = [0x90, 0x60, 0, 1, 0, 0, 0, 9, 1, 2, 3, 4, 0xbe, 0xde, 0, 1, 0x10, 5, 0, 0, 7, 7, 7];
        noise::spoil(&[&[0x80, 0x60, 0, 1, 0, 0, 0, 9, 1, 2, 3, 4, 7, 7, 7], &ext, &[0xa1, 0x60, 0, 1, 0, 0, 0, 9, 1, 2, 3, 4, 5, 5, 5, 5, 7, 2]], 50_000, |b| {
            drop(Packet::read(b))
        });
    }

    #[test]
    fn there_and_back() {
        let p = Packet { kind: 8, mark: true, seq: 65535, ts: 7, ssrc: 9, body: Arc::from(&b"abc"[..]) };
        assert_eq!(Packet::read(&p.write()), Some(p.clone()));
        // A source more, an extension and two bytes of padding.
        let mut b = p.write();
        b[0] = 0x80 | 0x20 | 0x10 | 1;
        b.splice(12..12, [1, 2, 3, 4, 0xbe, 0xde, 0, 1, 5, 5, 5, 5]);
        b.extend([0, 2]);
        assert_eq!(Packet::read(&b), Some(p));
        for bad in [&b[..11], &[0u8; 20], &[0x90, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff], &[0xa0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 9]] {
            assert_eq!(Packet::read(bad), None);
        }
    }
}
