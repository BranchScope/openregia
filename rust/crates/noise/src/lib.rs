//! For the tests of whatever reads data from outside: the same data, spoiled in every way. What reads it may say no, and must not break.

/// Always the same numbers, so that what fails once fails again.
pub struct Luck(u64);

impl Luck {
    pub fn new(seed: u64) -> Luck {
        Luck(seed | 1)
    }

    fn next(&mut self) -> u64 {
        self.0 ^= self.0 << 13;
        self.0 ^= self.0 >> 7;
        self.0 ^= self.0 << 17;
        self.0
    }

    /// From 0 to n, without n.
    pub fn below(&mut self, n: usize) -> usize {
        (self.next() >> 11) as usize % n.max(1)
    }
}

/// Bytes that are often the limit of something.
const EDGES: [u8; 8] = [0, 1, 0x7f, 0x80, 0xfe, 0xff, b'\n', b'<'];

/// Hands over each of the samples whole, cut at every length up to 300 bytes, and then `times` of them spoiled.
pub fn spoil(samples: &[&[u8]], times: usize, mut f: impl FnMut(&[u8])) {
    for s in samples {
        f(s);
        (0..s.len().min(300)).for_each(|n| f(&s[..n]));
    }
    let mut luck = Luck::new(0x9e37_79b9_7f4a_7c15);
    for _ in 0..times {
        let mut b = samples[luck.below(samples.len())].to_vec();
        for _ in 0..=luck.below(6) {
            let (i, n) = (luck.below(b.len() + 1), luck.below(12));
            let end = (i + n).min(b.len());
            match luck.below(7) {
                0 => b.truncate(i),
                1 => drop(b.drain(i..end)),
                2 => b = [&b[..i], &b[i..end], &b[i..]].concat(), // twice the same
                3 => {
                    let other = samples[luck.below(samples.len())];
                    let from = luck.below(other.len());
                    b.splice(i..i, other[from..].iter().copied().take(64));
                }
                4 => b[i..end].fill(EDGES[luck.below(EDGES.len())]),
                5 => b[i..end].iter_mut().for_each(|x| *x = luck.below(256) as u8),
                _ => b.get_mut(i).into_iter().for_each(|x| *x ^= 1 << luck.below(8)),
            }
        }
        f(&b);
    }
}
