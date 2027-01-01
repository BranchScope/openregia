//! The little of DER that a signature needs.

/// A piece with its heading.
pub fn piece(kind: u8, parts: &[&[u8]]) -> Vec<u8> {
    let b = parts.concat();
    let mut out = vec![kind];
    match b.len() {
        n @ 0..0x80 => out.push(n as u8),
        n => {
            let l: Vec<u8> = n.to_be_bytes().into_iter().skip_while(|x| *x == 0).collect();
            out.push(0x80 | l.len() as u8);
            out.extend(l);
        }
    }
    out.extend(b);
    out
}

pub fn list(parts: &[&[u8]]) -> Vec<u8> {
    piece(0x30, parts)
}

/// Takes the next piece, heading included, and says where its content begins.
fn next<'a>(b: &mut &'a [u8]) -> Option<(&'a [u8], usize)> {
    let (n, head) = match *b.get(1)? {
        n @ 0..0x80 => (n as usize, 2),
        n => {
            let k = (n & 0x7f) as usize;
            (b.get(2..2 + k)?.iter().fold(0, |s, x| s << 8 | *x as usize), 2 + k)
        }
    };
    let (one, rest) = b.split_at_checked(head + n)?;
    *b = rest;
    Some((one, head))
}

/// Of a certificate: its number, who made it, and its public key.
pub fn certificate(c: &[u8]) -> Option<[&[u8]; 3]> {
    let mut c = c;
    for _ in 0..2 {
        let (b, head) = next(&mut c)?;
        c = &b[head..];
    }
    let mut l = vec![];
    while let Some((b, _)) = next(&mut c) {
        l.push(b);
    }
    // version, number, algorithm, who made it, how long, whose it is, key
    Some([l.get(1)?, l.get(3)?, l.get(6)?])
}
