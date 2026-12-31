//! The two ways the telephone network has to write the sound (G.711). Every phone knows one of them, nearly all of them both.

/// As they are called in RTP.
pub const MU: u8 = 0;
pub const A: u8 = 8;

const fn tables() -> ([u8; 256], [u8; 256]) {
    let (mut a, mut mu) = ([0; 256], [0; 256]);
    let mut i = 0;
    while i < 256 {
        a[i] = write_a(read_mu(i as u8));
        mu[i] = write_mu(read_a(i as u8));
        i += 1;
    }
    (a, mu)
}

static TABLES: ([u8; 256], [u8; 256]) = tables();

/// Writes in one way what was written in the other.
pub fn turn(b: &[u8], to: u8) -> Vec<u8> {
    let t = if to == A { &TABLES.0 } else { &TABLES.1 };
    b.iter().map(|x| t[*x as usize]).collect()
}

/// A sample of silence.
pub const fn silence(law: u8) -> u8 {
    if law == A { 0xd5 } else { 0xff }
}

pub const fn read_mu(b: u8) -> i32 {
    let b = !b;
    let v = (((b & 0x0f) as i32) << 3 | 0x84) << (b >> 4 & 7);
    if b & 0x80 != 0 { 0x84 - v } else { v - 0x84 }
}

pub const fn read_a(b: u8) -> i32 {
    let b = b ^ 0x55;
    let mut v = (((b & 0x0f) as i32) << 4) + 8;
    let e = b >> 4 & 7;
    if e > 0 {
        v = (v + 0x100) << (e - 1);
    }
    if b & 0x80 == 0 { -v } else { v }
}

/// The highest bit in use, from 0x4000 down.
const fn exponent(v: i32) -> u8 {
    let (mut e, mut m) = (7, 0x4000);
    while e > 0 && v & m == 0 {
        (m, e) = (m >> 1, e - 1);
    }
    e
}

pub const fn write_mu(v: i32) -> u8 {
    let (s, v) = if v < 0 { (0x80, -v) } else { (0, v) };
    let v = (if v > 32635 { 32635 } else { v }) + 0x84;
    let e = exponent(v);
    !(s | e << 4 | (v >> (e + 3) & 0x0f) as u8)
}

pub const fn write_a(v: i32) -> u8 {
    let (s, v) = if v < 0 { (0, -v - 1) } else { (0x80, v) };
    let v = if v > 32767 { 32767 } else { v };
    let e = exponent(v);
    let b = if e > 0 { v >> (e + 3) } else { v >> 4 };
    (s | e << 4 | (b & 0x0f) as u8) ^ 0x55
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn samples() {
        for (b, want) in [(0x00, -32124), (0x80, 32124), (0xff, 0), (0xef, 132)] {
            assert_eq!(read_mu(b), want, "mu-law {b:x}");
        }
        for (b, want) in [(0x2a, -32256), (0xaa, 32256), (0xd5, 8), (0x55, -8)] {
            assert_eq!(read_a(b), want, "A-law {b:x}");
        }
        for b in 0..=255u8 {
            assert_eq!(write_a(read_a(b)), b);
            assert!(write_mu(read_mu(b)) == b || b == 0x7f, "{b:x}");
        }
        assert_eq!((turn(&[0xff], A), turn(&[silence(A)], MU)), (vec![0xd5], vec![0xfe]));
    }
}
