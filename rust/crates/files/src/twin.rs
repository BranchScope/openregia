//! Recognizes the same recording in two files from what they sound like, whatever their names, formats and volumes.
//!
//! The fingerprint of a file is the one of Chromaprint: a number of 32 bits for each moment, where each bit says something about the
//! notes that are heard. Two copies of a recording differ in a few bits out of a hundred, two songs in about half of them.

use crate::input::input;
use crate::{MINUTE, Result, args, run};
use base::fourier::{Complex, hann, transform};
use std::collections::HashMap;
use std::path::Path;

/// Seconds between two numbers.
pub const STEP: f64 = 1365.0 / 11025.0;
/// Seconds of sound that each one looks at.
const SPAN: f64 = (4096.0 + 15.0 * 1365.0) / 11025.0;
/// Numbers, less than five seconds: with fewer nobody can tell.
const SHORTEST: usize = 20;
/// See `Sound::marks`.
const MARKS: usize = 64;
/// A mark that this many tracks have says nothing.
const CROWD: usize = 50;
/// Numbers, a minute and a half: how much later the same music may begin in the other file.
const FAR_OFF: isize = 727;
/// Numbers, a second and a half: how closely two recordings are compared.
const WINDOW: usize = 12;
/// Wrong bits, on average, up to which it is the same recording.
const SAME_BITS: f64 = 0.105;
/// In a window: here they play something else.
const ODD_BITS: f64 = 0.19;
/// Seconds of music that a copy may miss at its ends.
const LACK_MOST: f64 = 12.0;

/// At most how much of a file is listened to, in seconds.
pub const LISTENED: f64 = 3.0 * 3600.0;

/// A file to compare. What is before `from` and after `to` is silence.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct Sound {
    pub print: Vec<u32>,
    /// Seconds.
    pub from: f64,
    pub to: f64,
    pub long: f64,
}

/// How two sounds are related.
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct Match {
    /// The same recording, from the beginning to the end.
    pub same: bool,
    /// They share a good part: another version, a piece cut out, a word covered.
    pub alike: bool,
    /// What one plays at a moment, the other plays this many seconds later.
    pub shift: f64,
    /// The share of wrong bits where they play together.
    pub far: f64,
    /// Seconds of music that the first one does not have, at its ends,
    pub lacks: f64,
    /// and the second one.
    pub more: f64,
    /// When they are alike: the second of the first one where they begin to differ. 0: nowhere.
    pub odd: f64,
}

pub fn pack(p: &[u32]) -> Vec<u8> {
    p.iter().flat_map(|v| v.to_le_bytes()).collect()
}

pub fn unpack(b: &[u8]) -> Vec<u32> {
    b.chunks_exact(4).map(|x| u32::from_le_bytes([x[0], x[1], x[2], x[3]])).collect()
}

/// Writes down what a file sounds like, as `unpack` reads it.
pub async fn print(p: &Path) -> Result<Vec<u8>> {
    let what = args!["-v error -t", LISTENED.to_string(), input(p), "-vn -ac 1 -ar 11025 -f chromaprint -fp_format raw -"];
    Ok(run("ffmpeg", 15 * MINUTE, what).await?.0)
}

/// The fingerprint of the first two minutes, as AcoustID wants it.
pub async fn recognizable(p: &Path) -> Result<String> {
    let what = args!["-v error -t 120", input(p), "-map 0:a:0 -ac 1 -ar 11025 -f chromaprint -fp_format base64 -"];
    Ok(String::from_utf8_lossy(&run("ffmpeg", 5 * MINUTE, what).await?.0).trim().into())
}

/// Says up to how many kHz a file has any sound. It tells a good copy from one that only looks good: a file saved again at a higher quality
/// does not get back what the first one had thrown away.
pub async fn top(p: &Path, length: f64) -> Result<f64> {
    const RATE: usize = 44100;
    let from = format!("{:.1}", (length / 2.0 - 10.0).max(0.0));
    let what = args!["-v error -ss", from, "-t 20", input(p), "-vn -ac 1 -ar 44100 -f f32le -"];
    let raw = run("ffmpeg", 2 * MINUTE, what).await?.0;
    let mut t = Topper::new(RATE, 0.0);
    raw.chunks_exact(4).for_each(|x| t.add(f32::from_le_bytes([x[0], x[1], x[2], x[3]])));
    Ok(t.top())
}

/// Looks at twenty seconds in the middle of a file, to tell how high its sound goes.
pub(crate) struct Topper {
    rate: usize,
    from: usize,
    n: usize,
    hann: Vec<f64>,
    sum: Vec<f64>,
    buf: Vec<Complex>,
}

impl Topper {
    const SIZE: usize = 4096;
    const LONG: usize = 20;

    pub fn new(rate: usize, length: f64) -> Topper {
        let from = ((length / 2.0 - Self::LONG as f64 / 2.0).max(0.0) * rate as f64) as usize;
        Topper { rate, from, n: 0, hann: hann(Self::SIZE), sum: vec![0.0; Self::SIZE / 2], buf: Vec::with_capacity(Self::SIZE) }
    }

    pub fn add(&mut self, v: f32) {
        self.n += 1;
        if self.n <= self.from || self.n > self.from + Self::LONG * self.rate {
            return;
        }
        self.buf.push(Complex::new(v as f64 * self.hann[self.buf.len()], 0.0));
        if self.buf.len() == Self::SIZE {
            transform(&mut self.buf);
            self.sum.iter_mut().zip(&self.buf).for_each(|(s, b)| *s += b.power());
            self.buf.clear();
        }
    }

    pub fn top(&self) -> f64 {
        top_of(&self.sum, self.rate as f64 / 2.0)
    }
}

/// Finds where a spectrum falls into nothing. Encoders cut everything above a point: up to there something is always heard.
fn top_of(sum: &[f64], most: f64) -> f64 {
    const WIDE: usize = 24; // 250 Hz at a time: a single whistle is not music
    let n = sum.len();
    let middle = &sum[n / 22..n / 4]; // from 1 to 5 kHz
    let usual = middle.iter().sum::<f64>() / middle.len() as f64;
    let heard = |i: &usize| sum[*i..i + WIDE].iter().sum::<f64>() / WIDE as f64 > usual * 1e-6;
    let at = (1..=n - WIDE).rev().find(heard).filter(|_| usual > 0.0);
    at.map_or(0.0, |i| ((i + WIDE) as f64 / n as f64 * most / 100.0).round() / 10.0)
}

fn wrong(a: u32, b: u32) -> usize {
    (a ^ b).count_ones() as usize
}

impl Sound {
    /// The part with sound, and where it begins.
    fn inside(&self) -> (&[u32], usize) {
        let (mut a, mut b) = (0, self.print.len());
        if self.to > self.from {
            a = ((self.from / STEP + 0.99) as usize).min(b);
            b = (((self.to - SPAN) / STEP) as isize + 1).clamp(a as isize, b as isize) as usize;
        }
        (&self.print[a..b], a)
    }

    /// The numbers to look a sound up by: always the same ones out of those it has, wherever it begins. Silence, or a single note, has
    /// none: everything would look like it.
    pub fn marks(&self) -> Option<Vec<u32>> {
        let (p, _) = self.inside();
        let mix = |v: u32| {
            let v = (v ^ v >> 15).wrapping_mul(0x9E37_79B1);
            v ^ v >> 13
        };
        let mut all = p.to_vec();
        all.sort_unstable_by_key(|v| (mix(*v), *v));
        all.dedup();
        if p.len() < SHORTEST || all.len() < 12 || all.len() < p.len() / 20 {
            return None;
        }
        all.truncate(MARKS);
        Some(all)
    }
}

/// Finds the sounds that are worth comparing, without comparing each with each: those that have some marks in common. `list` has the marks
/// of every one, and only the pairs with a fresh one are given.
pub fn pairs(list: &[Vec<u32>], fresh: impl Fn(usize) -> bool, mut give: impl FnMut(usize, usize)) {
    let mut book: Vec<u64> = list.iter().enumerate().flat_map(|(i, m)| m.iter().map(move |v| (*v as u64) << 32 | i as u64)).collect(); // mark, then whose it is
    book.sort_unstable();
    let mut count = HashMap::<usize, usize>::new();
    for (i, m) in list.iter().enumerate().filter(|(i, _)| fresh(*i)) {
        count.clear();
        for v in m {
            let at = book.partition_point(|b| *b < (*v as u64) << 32);
            let same = book[at..].iter().take(CROWD + 1).take_while(|b| (**b >> 32) as u32 == *v).count();
            if same > CROWD {
                continue;
            }
            for j in book[at..at + same].iter().map(|b| *b as u32 as usize) {
                if j != i && (j > i || !fresh(j)) {
                    *count.entry(j).or_default() += 1;
                }
            }
        }
        let mut l: Vec<usize> = count.iter().filter(|(_, k)| **k > 1).map(|(j, _)| *j).collect();
        l.sort_unstable();
        l.into_iter().for_each(|j| give(i, j));
    }
}

/// Where two fingerprints are over each other, when the second one is moved.
fn together(x: &[u32], y: &[u32], shift: isize) -> (usize, usize) {
    let from = (-shift).max(0);
    let to = (x.len() as isize).min(y.len() as isize - shift);
    (from as usize, to.max(from) as usize)
}

/// Puts one fingerprint over the other where they agree best, and says the share of bits that differ there, in thousandths. None: they never
/// overlap enough.
fn fit(x: &[u32], y: &[u32]) -> Option<(isize, usize)> {
    let (short, long) = (x.len().min(y.len()), x.len().max(y.len()));
    let least = SHORTEST.max(short * 2 / 5);
    // Shift, wrong, cost.
    let attempt = |shift: isize, every: usize| {
        let (i, j) = together(x, y, shift);
        if j - i < least {
            return None;
        }
        let there = &y[(i as isize + shift) as usize..];
        let (mut n, mut bad) = (0, 0);
        for (a, b) in x[i..j].iter().zip(there).step_by(every) {
            bad += wrong(*a, *b);
            n += 1;
        }
        let bad = bad * 1000 / (n * 32);
        Some((shift, bad, bad + 250 * (long - j + i) / long)) // music goes round and round: of two places that fit, the one that leaves less out
    };
    let mut best: Vec<(isize, usize, usize)> = vec![];
    for p in (-FAR_OFF..=FAR_OFF).filter_map(|s| attempt(s, 1 + short / 60)) {
        let at = best.iter().position(|b| p.2 < b.2).unwrap_or(best.len());
        if at < 3 {
            best.insert(at, p);
            best.truncate(3);
        }
    }
    best.into_iter().filter_map(|p| attempt(p.0, 1)).min_by_key(|p| p.2).map(|p| (p.0, p.1))
}

/// Goes through the two together, a window at a time: how many of them play the same, and the first that does not.
fn walk(x: &[u32], y: &[u32], shift: isize) -> (usize, Option<usize>) {
    let (i, j) = together(x, y, shift);
    let off = |k: usize| wrong(x[k], y[(k as isize + shift) as usize]);
    let (mut sum, mut good, mut odd) = (0, 0, None);
    for k in i..j {
        sum += off(k);
        if k - i >= WINDOW {
            sum -= off(k - WINDOW);
        }
        if k - i < WINDOW - 1 {
            continue;
        }
        if sum as f64 / (WINDOW as f64 * 32.0) <= ODD_BITS {
            good += 1;
        } else if odd.is_none() {
            odd = Some(k - WINDOW / 2);
        }
    }
    (good, odd)
}

/// Puts one sound over the other where they fit best, and looks at what they have in common.
pub fn compare(a: &Sound, b: &Sound) -> Match {
    let mut m = Match::default();
    let ((x, x_at), (y, y_at)) = (a.inside(), b.inside());
    let (short, long) = (x.len().min(y.len()), x.len().max(y.len()));
    if short < SHORTEST {
        return m;
    }
    let Some((shift, bad)) = fit(x, y) else { return m };
    let (good, mut odd) = walk(x, y, shift);
    let (i, j) = together(x, y, shift);
    let apart = x.len() + y.len() - 2 * (j - i);
    m.shift = (shift + y_at as isize - x_at as isize) as f64 * STEP;
    m.far = bad as f64 / 1000.0;
    (m.lacks, m.more) = (lacks(a, b, m.shift), lacks(b, a, -m.shift));
    m.same = odd.is_none() && m.far <= SAME_BITS && apart as f64 * STEP <= LACK_MOST.min((long as f64 * STEP / 10.0).max(1.0));
    m.alike = !m.same && good * 5 >= short * 2;
    if !m.alike {
        return m;
    }
    // Twenty seconds. What they share may be the end: where do they part, from the beginning on?
    if let Some(start) = x.get(..160).filter(|s| s.len() < x.len()) {
        let head = fit(start, y).map_or(0, |f| f.0);
        odd = odd.max(walk(x, y, head).1);
    }
    if let Some(o) = odd {
        m.odd = (o + x_at) as f64 * STEP + SPAN / 2.0;
    }
    m
}

/// How much of the music of b is not in a. A file that is long enough and quieter at its ends is only quieter.
fn lacks(a: &Sound, b: &Sound, shift: f64) -> f64 {
    const FADE: f64 = 6.0;
    let (mut sec, before, after) = (0.0, a.from - (b.from - shift), b.to - shift - a.to);
    if before > FADE || b.from - shift < -1.0 {
        sec += before.max(0.0);
    }
    if after > FADE || b.to - shift > a.long + 1.0 {
        sec += after.max(0.0);
    }
    sec
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::time::Instant;

    /// Made-up chance, always the same.
    struct Dice(u64);

    impl Dice {
        fn next(&mut self) -> u64 {
            self.0 = self.0.wrapping_add(0x9E37_79B9_7F4A_7C15);
            let z = (self.0 ^ self.0 >> 30).wrapping_mul(0xBF58_476D_1CE4_E5B9);
            let z = (z ^ z >> 27).wrapping_mul(0x94D0_49BB_1331_11EB);
            z ^ z >> 31
        }
        fn below(&mut self, n: u64) -> u64 {
            self.next() % n
        }
    }

    /// Makes up the fingerprint of a song: neighbors differ by a few bits, as in the real ones.
    fn tune(seed: u64, n: usize) -> Vec<u32> {
        let mut r = Dice(seed * 7919 + 7);
        let mut v = r.next() as u32;
        let mut step = || {
            for _ in 0..r.below(7) {
                v ^= 1 << r.below(32);
            }
            v
        };
        (0..n).map(|_| step()).collect()
    }

    /// The same recording through another encoder: a few bits out of a hundred are wrong.
    fn again(p: &[u32], wrong: f64, seed: u64) -> Vec<u32> {
        let mut r = Dice(seed * 104729 + 9);
        let most = (wrong * 1e6) as u64;
        p.iter().map(|v| (0..32).fold(*v, |v, b| if r.below(1_000_000) < most { v ^ 1 << b } else { v })).collect()
    }

    fn sound(p: &[u32]) -> Sound {
        let l = p.len() as f64 * STEP + SPAN;
        Sound { print: p.to_vec(), from: 0.0, to: l, long: l }
    }

    #[test]
    fn compared() {
        let a = tune(1, 1600);
        let noise = |n| again(&tune(99, n), 0.5, 3);
        let cut = |n: i32| n as f64 * STEP;
        let near = |a: f64, b: f64| (a - b).abs() < 0.2;
        for (name, b, same, alike, shift, lacks, more) in [
            ("another encoder", again(&a, 0.05, 1), true, false, 0.0, 0.0, 0.0),
            ("without the first 3 seconds", again(&a[24..], 0.03, 1), true, false, -cut(24), 0.0, cut(24)),
            ("without the last 6", again(&a[..1550], 0.03, 1), true, false, 0.0, 0.0, cut(50)),
            ("without a whole minute", again(&a[500..], 0.01, 1), false, true, -cut(500), 0.0, cut(500)),
            ("a piece cut out in the middle", [&a[..700], &a[950..]].concat(), false, true, 0.0, 0.0, 0.0),
            ("another ending", [&a[..1200], &noise(400)].concat(), false, true, 0.0, 0.0, 0.0),
            ("a word covered", [&a[..600], &noise(14), &a[614..]].concat(), false, true, 0.0, 0.0, 0.0),
            ("another song", tune(2, 1600), false, false, 0.0, 0.0, 0.0),
            ("a few seconds of it", a[100..110].to_vec(), false, false, 0.0, 0.0, 0.0),
        ] {
            let m = compare(&sound(&a), &sound(&b));
            assert!(m.same == same && m.alike == alike, "{name}: {m:?}");
            assert!(!same || near(m.shift, shift) && near(m.lacks, lacks) && near(m.more, more), "{name}: {m:?}");
            let back = compare(&sound(&b), &sound(&a));
            assert!(
                back.same == m.same && back.alike == m.alike && (!back.same || back.lacks == m.more && back.more == m.lacks),
                "{name}, the other way round: {m:?}, {back:?}"
            );
        }
        let m = compare(&sound(&a), &sound(&[&a[..500], &a[900..]].concat())); // the longer part is the second one
        assert!(m.odd >= cut(480) && m.odd <= cut(530), "they part at {}", m.odd);
        // Five seconds of silence first, and the end that fades out earlier because it is quieter.
        let mut b = sound(&[vec![0; 40], again(&a, 0.02, 2)].concat());
        (b.from, b.to) = (cut(40), b.long - 4.0);
        let m = compare(&sound(&a), &b);
        assert!(m.same && m.lacks == 0.0 && m.more == 0.0 && m.shift >= cut(39) && m.shift <= cut(41), "silence first: {m:?}");
        // A song that goes round and round fits in more than one place.
        let round = [&a[..400], &a[..400], &a[..400], &a[..300]].concat();
        let m = compare(&sound(&round), &sound(&again(&round, 0.06, 4)));
        assert!(m.same && m.shift == 0.0, "a loop: {m:?}");
    }

    #[test]
    fn marked() {
        let a = tune(3, 1500);
        let (x, y) = (sound(&a).marks().unwrap(), sound(&again(&a[200..], 0.02, 1)).marks().unwrap());
        let both = x.iter().filter(|v| y.contains(v)).count();
        assert!(x.len() == MARKS && both >= 5, "{} marks, {both} in common", x.len());
        for (name, p) in [("silence", vec![0; 900]), ("a tone", [1, 2, 3, 4].repeat(300)), ("a click", a[..5].to_vec())] {
            assert_eq!(sound(&p).marks(), None, "{name}");
        }
        assert_eq!(unpack(&pack(&a)), a);
    }

    #[test]
    fn paired() {
        let mut list: Vec<Vec<u32>> = (0..40).map(|i| sound(&tune(i, 800)).marks().unwrap()).collect();
        list[30] = list[3].clone();
        list.iter_mut().for_each(|l| l.extend([77, 78]));
        list.extend(vec![vec![77, 78]; CROWD]); // two numbers that everybody has say nothing
        let find = |fresh: &dyn Fn(usize) -> bool| {
            let mut out = vec![];
            pairs(&list, fresh, |a, b| out.push((a, b)));
            out
        };
        assert_eq!(find(&|_| true), [(3, 30)]);
        assert_eq!(find(&|i| i == 30), [(30, 3)]);
        assert_eq!(find(&|i| i == 5), []);
    }

    /// Fifty thousand tracks, one in ten there twice: `cargo test --release -p files -- --ignored --nocapture large`.
    #[test]
    #[ignore = "long"]
    fn a_large_library() {
        const N: u64 = 50_000;
        let make = |i: u64| if i % 10 == 9 { sound(&again(&tune(i - 1, 1600), 0.03, i)) } else { sound(&tune(i, 1600)) };
        let list: Vec<Vec<u32>> = (0..N).map(|i| make(i).marks().unwrap()).collect();
        let (began, mut l) = (Instant::now(), vec![]);
        pairs(&list, |_| true, |a, b| l.push((a as u64, b as u64)));
        let search = began.elapsed();
        let (mut found, began) = (0, Instant::now());
        for (a, b) in &l {
            if compare(&make(*a), &make(*b)).same {
                found += 1;
                assert!(a / 10 == b / 10 && a % 10 == 8, "{a} and {b} are not the same");
            }
        }
        println!("{N} tracks: {} pairs to compare found in {search:?}, compared in {:?}", l.len(), began.elapsed());
        assert!(found >= N / 10 * 999 / 1000, "{found} doubles out of {}", N / 10);
    }

    #[test]
    fn where_the_sound_ends() {
        let spectrum = |cut: f64| -> Vec<f64> {
            let at = |i: i32| {
                let khz = i as f64 / 2048.0 * 22.05;
                if khz > cut { 1e-9 } else { 10f64.powf(-khz / 5.0) } // what an encoder leaves above its limit
            };
            (0..2048).map(at).collect()
        };
        for cut in [11.0, 16.0, 17.0, 19.0, 20.5] {
            let got = top_of(&spectrum(cut), 22050.0);
            assert!(got >= cut - 0.1 && got <= cut + 0.35, "{got} kHz instead of {cut}"); // it looks at 250 Hz at a time, from above
        }
        assert_eq!(top_of(&vec![0.0; 2048], 22050.0), 0.0);
    }
}
