//! What opens the sound of a live show, where the rest cannot be read without: if the process of the station dies in the middle, the next one
//! hears it once more. MP3 and AAC can be read from any point, and for them there is nothing to keep.

/// With the cover of a track inside.
const LONGEST: usize = 1 << 20;
const CLUSTER: [u8; 4] = [0x1f, 0x43, 0xb6, 0x75];

#[derive(Clone, Copy, PartialEq)]
enum Kind {
    Free,
    Ogg,
    Webm,
}

pub struct Beginning {
    kind: Kind,
    open: bool,
    head: Vec<u8>,
    rest: Vec<u8>,
}

fn kind_of(kind: &str) -> Kind {
    match kind {
        k if k.contains("matroska") || k.contains("webm") => Kind::Webm,
        k if k.contains("ogg") || k.contains("opus") => Kind::Ogg,
        _ => Kind::Free,
    }
}

fn find(b: &[u8], what: &[u8]) -> Option<usize> {
    b.windows(what.len()).position(|w| w == what)
}

impl Beginning {
    /// `middle`: the beginning has gone by already.
    pub fn of(kind: &str, middle: bool) -> Beginning {
        let kind = kind_of(kind);
        Beginning { kind, open: kind == Kind::Webm && !middle, head: vec![], rest: vec![] }
    }

    /// Reads what goes by, and gives what opens it each time that there is another one.
    pub fn see(&mut self, b: &[u8]) -> Option<&[u8]> {
        match self.kind {
            Kind::Free => None,
            Kind::Webm if !self.open => None,
            Kind::Webm => {
                // Everything before the first group of packets.
                self.rest.extend_from_slice(b);
                let at = find(&self.rest, &CLUSTER);
                if at.is_none() && self.rest.len() <= LONGEST {
                    return None;
                }
                let mut head = std::mem::take(&mut self.rest);
                head.truncate(at.unwrap_or(0));
                (self.head, self.open) = (head, false);
                Some(&self.head)
            }
            Kind::Ogg => {
                self.rest.extend_from_slice(b);
                let mut ready = false;
                while self.rest.len() >= 27 {
                    match find(&self.rest, b"OggS") {
                        Some(0) => {}
                        i => {
                            self.rest.drain(..i.unwrap_or(self.rest.len() - 3));
                            continue;
                        }
                    }
                    let table = 27 + self.rest[26] as usize;
                    let Some(sizes) = self.rest.get(27..table) else { break };
                    let n = table + sizes.iter().map(|s| *s as usize).sum::<usize>();
                    if self.rest.len() < n {
                        break;
                    }
                    let page: Vec<u8> = self.rest.drain(..n).collect();
                    let first = page[5] & 2 != 0;
                    let at = i64::from_le_bytes(page[6..14].try_into().expect("eight bytes"));
                    if first && !self.open {
                        (self.head, self.open) = (page, true); // another stream: each track may be one
                    } else if self.open && (first || at <= 0) && self.head.len() < LONGEST {
                        self.head.extend(page);
                    } else {
                        ready |= std::mem::replace(&mut self.open, false);
                    }
                }
                ready.then_some(&self.head)
            }
        }
    }
}

/// Who comes in the middle starts where something begins.
pub struct Skip(Option<Kind>, Vec<u8>);

impl Skip {
    pub fn new(kind: &str, middle: bool) -> Skip {
        Skip(Some(kind_of(kind)).filter(|k| middle && *k != Kind::Free), vec![])
    }

    /// What is left of a piece.
    pub fn pass(&mut self, b: &[u8]) -> Option<Vec<u8>> {
        let kind = self.0?;
        self.1.extend_from_slice(b);
        let mark: &[u8] = if kind == Kind::Ogg { b"OggS" } else { &CLUSTER };
        match find(&self.1, mark) {
            Some(i) => {
                self.0 = None;
                let mut all = std::mem::take(&mut self.1);
                all.drain(..i);
                Some(all)
            }
            None => {
                let old = self.1.len().saturating_sub(3);
                self.1.drain(..old);
                Some(vec![])
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn page(kind: u8, at: i64, body: &[u8]) -> Vec<u8> {
        let mut p = b"OggS\0".to_vec();
        p.push(kind);
        p.extend(at.to_le_bytes());
        p.extend([0; 12]);
        p.extend([1, body.len() as u8]);
        p.extend(body);
        p
    }

    #[test]
    fn what_opens_an_ogg() {
        let (one, two) = ([page(2, 0, b"head"), page(0, 0, b"tags")].concat(), [page(2, 0, b"HEAD"), page(0, 0, b"TAGS")].concat());
        let all = [b"xx".to_vec(), one.clone(), page(0, 960, b"sound"), page(4, 1920, b"sound"), two.clone(), page(0, 960, b"more")].concat();
        for size in [1, 7, 1000] {
            let mut b = Beginning::of("application/ogg", false);
            let mut heads: Vec<Vec<u8>> = all.chunks(size).filter_map(|c| b.see(c).map(<[u8]>::to_vec)).collect();
            heads.dedup();
            assert_eq!(heads.last(), Some(&two), "by {size}");
            assert!(size == 1000 || heads[0] == one);
        }
    }

    #[test]
    fn what_opens_a_webm_and_where_one_comes_in() {
        let all = [b"ebml and tracks".to_vec(), CLUSTER.to_vec(), b"sound".to_vec(), CLUSTER.to_vec(), b"more".to_vec()].concat();
        let mut b = Beginning::of("audio/webm", false);
        let heads: Vec<Vec<u8>> = all.chunks(4).filter_map(|c| b.see(c).map(<[u8]>::to_vec)).collect();
        assert_eq!(heads, [b"ebml and tracks"]);
        let mut s = Skip::new("audio/webm", true);
        let left: Vec<u8> = all[21..].chunks(2).flat_map(|c| s.pass(c).unwrap_or(c.to_vec())).collect();
        assert_eq!(left, all[24..]);
        assert!(Beginning::of("audio/mpeg", false).see(&all).is_none() && Skip::new("audio/mpeg", true).pass(&all).is_none());
    }
}
