//! Takes MPEG-TS apart as it arrives: the blocks of the streams inside, each whole and with its moments.

use bytes::{Bytes, BytesMut};

const PACKET: usize = 188;
const LONGEST: usize = 8 << 20;

pub const H264: u8 = 0x1b;
pub const AAC: u8 = 0x0f;
/// Something described apart: for OpenRegia it is Opus.
pub const PRIVATE: u8 = 0x06;

/// The moments are in ticks: 90 in a thousandth of a second. They begin again after a day.
pub struct Block {
    pub kind: u8,
    /// When it has to be read.
    pub read: i64,
    /// When it has to be shown.
    pub shown: i64,
    pub body: Vec<u8>,
}

#[derive(Default)]
pub struct Blocks {
    rest: BytesMut,
    /// Where the list of what there is comes, once it is known.
    list: Option<u16>,
    /// The kinds of what there is, once they are known.
    pub kinds: Option<Vec<u8>>,
    /// Only the first of each kind.
    ways: Vec<Way>,
}

#[derive(Default)]
struct Way {
    kind: u8,
    id: u16,
    turn: Option<u8>,
    /// The content so far. None: its beginning was lost.
    body: Option<Vec<u8>>,
}

impl Blocks {
    /// Takes what has arrived, and gives the blocks that are whole.
    pub fn put(&mut self, b: &[u8]) -> Vec<Block> {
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
    pub fn end(&mut self) -> Vec<Block> {
        self.ways.iter_mut().filter_map(|w| whole(w.kind, w.body.take()?)).collect()
    }

    fn packet(&mut self, p: &Bytes, out: &mut Vec<Block>) {
        let (id, begins, turn) = (u16::from_be_bytes([p[1] & 0x1f, p[2]]), p[1] & 0x40 != 0, p[3] & 0x0f);
        let from = if p[3] & 0x20 != 0 { 5 + p[4] as usize } else { 4 };
        if p[1] & 0x80 != 0 || p[3] & 0x10 == 0 || from >= PACKET {
            return;
        }
        let body = &p[from..];
        if id == 0 || Some(id) == self.list {
            if begins && self.kinds.is_none() {
                self.table(id == 0, body);
            }
            return;
        }
        let Some(w) = self.ways.iter_mut().find(|w| w.id == id) else { return };
        match w.turn.replace(turn) {
            Some(t) if t == turn => return, // the same one again
            Some(t) if (t + 1) & 0x0f != turn => w.body = None,
            _ => {}
        }
        if begins {
            out.extend(w.body.replace(body.to_vec()).and_then(|b| whole(w.kind, b)));
        } else if let Some(b) = w.body.as_mut().filter(|b| b.len() < LONGEST) {
            b.extend_from_slice(body);
        }
        // When it says how long it is, there is no need to wait for what follows.
        let all = |b: &mut Vec<u8>| b.len() >= 6 && b[4..6] != [0, 0] && b.len() >= 6 + u16::from_be_bytes([b[4], b[5]]) as usize;
        out.extend(w.body.take_if(all).and_then(|b| whole(w.kind, b)));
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
        self.kinds = Some(l.iter().map(|x| x.0).collect());
        for (kind, id) in l {
            if !self.ways.iter().any(|w| w.kind == kind) {
                self.ways.push(Way { kind, id, ..Way::default() });
            }
        }
    }
}

/// The heading comes off.
fn whole(kind: u8, b: Vec<u8>) -> Option<Block> {
    if b.len() < 14 || b[..3] != [0, 0, 1] || b[7] & 0x80 == 0 || b[7] & 0x40 != 0 && b.len() < 19 {
        return None;
    }
    let ticks = |b: &[u8]| (b[0] as i64 >> 1 & 7) << 30 | (b[1] as i64) << 22 | (b[2] as i64 >> 1) << 15 | (b[3] as i64) << 7 | b[4] as i64 >> 1;
    let shown = ticks(&b[9..]);
    let read = if b[7] & 0x40 != 0 { ticks(&b[14..]) } else { shown };
    Some(Block { kind, read, shown, body: b.get(9 + b[8] as usize..)?.to_vec() })
}

/// The moment near `last` that these ticks are, across the point where the clock begins again.
pub fn near(last: i64, ticks: i64) -> i64 {
    last + ((ticks - last) << 31 >> 31)
}

/// The parts of a picture in H.264, each after its mark.
pub fn parts(b: &[u8]) -> impl Iterator<Item = &[u8]> {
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
