//! Looks for what is wrong in the sound of a file, without listening to it: it passes over the samples once. Saying that a good file is bad
//! makes people throw it away, so wherever there is a doubt it keeps quiet.

use base::fourier::{Complex, hann, transform};

/// Saved again at a higher quality than the file it comes from. Value: the kbit/s of that one, more or less.
pub const FAKE: &str = "fake";
/// The file ends before it says. At: where. Value: how long it says it is.
pub const SHORT: &str = "short";
/// The music stops all at once. At: where.
pub const ABRUPT: &str = "abrupt";
/// Recorded too loud, with the tops cut off.
pub const CLIPPED: &str = "clipped";
/// A channel is silent. Value: 1 the left one, 2 the right one. At: from where, if not from the beginning.
pub const ONE_SIDE: &str = "one_side";
/// The two channels cancel each other in mono.
pub const OPPOSITE: &str = "opposite";
/// In the middle. At and to.
pub const SILENCE: &str = "silence";
/// Pieces that cannot be read. At: the first one. Value: how many.
pub const DAMAGED: &str = "damaged";
/// Nothing can be read.
pub const BROKEN: &str = "broken";

/// All of them, the worst first.
pub const KINDS: [&str; 9] = [BROKEN, SHORT, DAMAGED, ONE_SIDE, CLIPPED, FAKE, OPPOSITE, SILENCE, ABRUPT];

/// Something wrong in a file. The times are in seconds.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct Fault {
    pub kind: &'static str,
    pub at: f64,
    pub to: f64,
    pub value: f64,
    /// The other places.
    pub more: Vec<f64>,
}

impl Fault {
    pub fn of(kind: &'static str) -> Fault {
        Fault { kind, ..Default::default() }
    }
}

/// What is known about a file without listening to it.
#[derive(Clone, Debug, Default)]
pub struct File {
    pub codec: String,
    pub kbps: i64,
    pub lossless: bool,
    pub rate: usize,
    /// Of the samples given to `add`, 1 or 2.
    pub channels: usize,
    /// About.
    pub length: f64,
}

/// In a second.
const BLOCKS: usize = 4;
/// -60 dB: under this it is silence.
const QUIET: f32 = 1e-3;
/// -70 dB.
const DEAD: f32 = 3e-4;
/// -46 dB.
const HEARD: f32 = 5e-3;
/// Seconds of silence that are too many.
const PAUSE: f64 = 10.0;
/// Of the loudness, up to the loudest sound there can be.
const STEPS: usize = 50;
const TALLEST: usize = 2 * STEPS;
/// Parts of a step.
const FINE: usize = 8;
/// Seconds: under this it is a jingle, which may well stop all at once.
const SHORTEST: f64 = 30.0;

#[derive(Clone, Copy)]
struct Block {
    l: f32,
    r: f32,
    both: f32,
}

/// The work on one file.
pub struct Scan {
    f: File,
    n: usize,
    per: usize,
    l2: f64,
    r2: f64,
    lr: f64,
    blocks: Vec<Block>,
    tops: [Vec<u32>; 2],
    spec: Spectrum,
    flat: Flats,
    /// The last second and a half, in turn.
    tail: Vec<f32>,
}

impl Scan {
    pub fn new(f: File) -> Scan {
        Scan {
            n: 0,
            per: (f.rate / BLOCKS).max(1),
            l2: 0.0,
            r2: 0.0,
            lr: 0.0,
            blocks: vec![],
            tops: [vec![0; TALLEST * FINE], vec![0; TALLEST * FINE]],
            spec: Spectrum::new(f.rate, f.length),
            flat: Flats::new(f.rate),
            tail: vec![0.0; f.rate * 3 / 2],
            f,
        }
    }

    /// Takes the next samples, one channel after the other.
    pub fn add(&mut self, pcm: &[f32]) {
        for s in pcm.chunks_exact(self.f.channels) {
            let (x, y) = (s[0] as f64, s[s.len() - 1] as f64);
            (self.l2, self.r2, self.lr) = (self.l2 + x * x, self.r2 + y * y, self.lr + x * y);
            let (a, b) = (x.abs(), y.abs());
            let step = |v: f64| ((v * (STEPS * FINE) as f64) as usize).min(TALLEST * FINE - 1);
            self.tops[0][step(a)] += 1;
            self.tops[1][step(b)] += 1;
            self.flat.add(a);
            self.spec.add(x, y);
            let at = self.n % self.tail.len();
            self.tail[at] = a.max(b) as f32;
            self.n += 1;
            if self.n.is_multiple_of(self.per) {
                let n = self.per as f64;
                let d = (self.l2 * self.r2).sqrt();
                let both = if d > 0.0 { self.lr / d } else { 0.0 };
                self.blocks.push(Block { l: (self.l2 / n).sqrt() as f32, r: (self.r2 / n).sqrt() as f32, both: both as f32 });
                (self.l2, self.r2, self.lr) = (0.0, 0.0, 0.0);
            }
        }
    }

    /// How much was listened to.
    pub fn seconds(&self) -> f64 {
        self.n as f64 / self.f.rate as f64
    }

    /// Says what is wrong. `says` is the length written in the file, 0 if there is none or it is only a guess; `errors` where the decoder
    /// could not go on.
    pub fn end(&self, says: f64, errors: &[f64]) -> Vec<Fault> {
        let long = self.seconds();
        if long < 0.5 {
            return vec![Fault::of(BROKEN)];
        }
        let mut out = vec![];
        let mut bad: Vec<f64> = vec![];
        for &at in errors {
            // The first piece and the last one are often only what other programs wrote around the music.
            if at > 1.0 && at < long - 2.0 && bad.last().is_none_or(|b| at - b > 3.0) {
                bad.push(at);
            }
        }
        // A damaged piece takes away a moment of its own.
        let missing = if bad.is_empty() { (says / 100.0).max(2.0) } else { (says / 20.0).max(5.0) };
        let short = says > 0.0 && says - long > missing;
        if short {
            out.push(Fault { at: long, value: says, ..Fault::of(SHORT) });
        }
        if let Some((first, more)) = bad.split_first() {
            out.push(Fault { at: *first, value: bad.len() as f64, more: more[..more.len().min(19)].to_vec(), ..Fault::of(DAMAGED) });
        }
        if let Some(f) = self.one_side() {
            out.push(f);
        } else if self.opposite() {
            out.push(Fault::of(OPPOSITE));
        }
        if self.clipped() {
            out.push(Fault::of(CLIPPED));
        }
        let was = self.came_from();
        if was > 0 {
            out.push(Fault { value: was as f64, ..Fault::of(FAKE) });
        }
        out.extend(self.silences());
        if !short && self.abrupt() {
            out.push(Fault { at: long, ..Fault::of(ABRUPT) });
        }
        out
    }

    /// At how many kbit/s the sound was saved once, if it was at fewer than the file pretends.
    fn came_from(&self) -> i64 {
        if self.f.rate < 44100 {
            return 0;
        }
        // What the file claims. The cuts are the ones of the encoders that people use, measured one by one.
        let good = match &*self.f.codec {
            "mp3" => [224, 256, 300],
            "aac" | "opus" | "vorbis" | "wmav2" | "wmapro" => [192, 224, 300],
            _ if self.f.lossless => [0; 3],
            _ => return 0,
        };
        let (e, kbps) = (self.spec.cut(), self.f.kbps);
        if e.level < -88.0 || e.same < 0.75 || e.sharp < 25.0 {
            return 0;
        }
        match e.khz {
            k if k <= 16.95 && kbps >= good[0] => 128,
            k if k > 16.95 && k <= 17.75 && kbps >= good[1] => 160,
            k if k > 17.75 && k <= 19.1 && e.sharp >= 32.0 && kbps >= good[2] => 192,
            _ => 0,
        }
    }

    /// Looks for a channel that is silent while the other plays: always, or from some point to the end.
    fn one_side(&self) -> Option<Fault> {
        if self.f.channels < 2 {
            return None;
        }
        let (mut off, mut playing, mut last) = ([0; 2], 0, [None::<usize>; 2]);
        for (i, b) in self.blocks.iter().enumerate().filter(|(_, b)| b.l.max(b.r) >= HEARD) {
            playing += 1;
            for (c, v) in [b.l, b.r].into_iter().enumerate() {
                if v < DEAD {
                    off[c] += 1;
                } else {
                    last[c] = Some(i); // where each channel was last heard
                }
            }
        }
        for c in 0..2 {
            let value = (c + 1) as f64;
            if playing >= 5 * BLOCKS && off[c] * 10 >= playing * 9 {
                return Some(Fault { value, ..Fault::of(ONE_SIDE) });
            }
            let (Some(here), Some(there)) = (last[c], last[1 - c]) else { continue };
            let missing = (there as f64 - here as f64) / BLOCKS as f64;
            if missing >= 30.0 && missing * 8.0 >= self.seconds() {
                return Some(Fault { at: (here + 1) as f64 / BLOCKS as f64, value, ..Fault::of(ONE_SIDE) });
            }
        }
        None
    }

    fn opposite(&self) -> bool {
        if self.f.channels < 2 {
            return false;
        }
        let both = || self.blocks.iter().filter(|b| b.l > HEARD && b.r > HEARD);
        let (n, against) = (both().count(), both().filter(|b| b.both < -0.85).count());
        n >= 5 * BLOCKS && against * 10 >= n * 7
    }

    fn silences(&self) -> Vec<Fault> {
        let (mut out, mut from, mut sounded) = (vec![], 0, false);
        for (i, b) in self.blocks.iter().enumerate().filter(|(_, b)| b.l.max(b.r) >= QUIET) {
            if sounded && (i - from) as f64 / BLOCKS as f64 >= PAUSE {
                out.push(Fault { at: from as f64 / BLOCKS as f64, to: i as f64 / BLOCKS as f64, ..Fault::of(SILENCE) });
            }
            let _ = b;
            (from, sounded) = (i + 1, true);
        }
        out
    }

    /// Whether the music stops while it is as loud as it usually is.
    fn abrupt(&self) -> bool {
        if self.seconds() < SHORTEST {
            return false;
        }
        let at = self.n % self.tail.len();
        let t: Vec<f64> = self.tail[at..].iter().chain(&self.tail[..at]).map(|v| *v as f64).collect();
        let mut end = t.len();
        while end > t.len() - self.f.rate / 7 && t[end - 1] < DEAD as f64 {
            end -= 1; // encoders put a moment of nothing at the end
        }
        let t = &t[..end];
        let rms = |l: &[f64]| (l.iter().map(|v| v * v).sum::<f64>() / l.len().max(1) as f64).sqrt();
        let back = |ms: usize| t.len().saturating_sub(ms * (self.f.rate / 1000));
        let usual: Vec<f64> = self.blocks.iter().map(|b| b.l.max(b.r) as f64).collect();
        let (end, before, middle) = (rms(&t[back(20)..]), rms(&t[back(1000)..back(20)]), rank(&usual, 50.0));
        middle > HEARD as f64 && end > middle * 0.7 && before > middle * 0.7
    }

    /// Looks at how many samples there are of each loudness. The louder, the fewer; when the tops were cut off they all pile up at the same
    /// height instead, also after the file was made smaller or quieter.
    fn clipped(&self) -> bool {
        let mut most = 0.0f64;
        for all in &self.tops {
            let total: u64 = all.iter().map(|n| *n as u64).sum();
            if total == 0 {
                continue;
            }
            let mut run = 0u64;
            // The height that almost nothing goes beyond.
            let last = all.iter().position(|n| {
                run += *n as u64;
                run as f64 >= 0.9999 * total as f64
            });
            let last = last.unwrap_or_default();
            if last < STEPS * FINE / 10 {
                continue;
            }
            let wide = ((last + STEPS / 2) / STEPS).clamp(1, FINE); // a file that was made quieter has smaller steps
            let mut h = [0u64; TALLEST];
            for (i, n) in all.iter().enumerate() {
                h[(i / wide).min(TALLEST - 1)] += *n as u64;
            }
            let last = last / wide;
            let smooth = |i: usize| (h[i - 1] + h[i] + h[(i + 1).min(TALLEST - 1)]) as f64 / 3.0;
            let mut left = total - h[..4].iter().sum::<u64>();
            let (mut fewest, hushed) = (smooth(3), (h[0] + h[1]) as f64 / 2.0);
            for i in 5..last.min(TALLEST - 2) {
                left -= h[i - 1];
                fewest = fewest.min(smooth(i - 2));
                if (left + h[i - 1]) as f64 > 0.002 * total as f64 {
                    let pile = smooth(i) / fewest.max(1.0);
                    if pile < 60.0 && hushed > 1.3 * fewest {
                        most = most.max(pile); // otherwise it is a tone made by a machine
                    }
                }
            }
        }
        let limit = match &self.f {
            f if f.lossless => 5.0,
            f if f.kbps >= 250 => 3.5,
            _ => 2.2,
        };
        most >= limit && !self.flat.always()
    }
}

/// Tells the sounds that are flat by nature, like the ones of the old video games, from those that became flat because they were too loud:
/// the first ones are flat also where they are quiet.
struct Flats {
    win: Vec<f64>,
    long: usize,
    all: [u32; TALLEST],
    flat: [u32; TALLEST],
}

impl Flats {
    fn new(rate: usize) -> Flats {
        Flats { win: vec![], long: (rate / 100).max(1), all: [0; TALLEST], flat: [0; TALLEST] }
    }

    #[inline]
    fn add(&mut self, v: f64) {
        self.win.push(v);
        if self.win.len() < self.long {
            return;
        }
        let top = self.win.iter().copied().fold(0.0, f64::max);
        if top > 0.02 {
            let high = self.win.iter().filter(|v| **v >= 0.89 * top).count();
            let under = self.win.iter().filter(|v| **v >= 0.79 * top).count() - high;
            let at = ((top * STEPS as f64) as usize).min(TALLEST - 1);
            self.all[at] += 1;
            self.flat[at] += u32::from(high > 6 * under.max(1));
        }
        self.win.clear();
    }

    fn always(&self) -> bool {
        let total: u32 = self.all.iter().sum();
        let mut run = 0;
        let top = self.all.iter().position(|n| {
            run += n;
            run * 200 >= total * 199
        });
        let top = top.unwrap_or_default();
        let share = |from: usize, to: usize| {
            let sum = |l: &[u32]| l.get(from..to).map_or(0, |l| l.iter().sum::<u32>());
            let (all, flat) = (sum(&self.all), sum(&self.flat));
            all > 20 && flat * 4 > all
        };
        share(top * 3 / 10, top * 65 / 100) && share(top * 9 / 10, TALLEST)
    }
}

const SIZE: usize = 2048;
/// Frequencies in a band: about 110 Hz.
const BINS: usize = 5;
/// At most, spread over the track: a show of three hours takes as long as a song.
const LOOKS: f64 = 6000.0;
/// With fewer there is too little to judge.
const LEAST: usize = 400;

/// Keeps how loud each band was at each moment, in decibels below the loudest sound there can be.
struct Spectrum {
    /// Samples between two looks.
    every: usize,
    wait: usize,
    buf: Vec<Complex>,
    n: usize,
    win: Vec<f64>,
    rows: Vec<[u8; SIZE / 2 / BINS]>,
    /// Width of a band.
    hz: f64,
}

/// Where the sound stops all at once, as if cut with a knife.
#[derive(Clone, Copy, Debug, Default)]
struct Edge {
    khz: f64,
    /// How deep the fall is, in decibels.
    sharp: f64,
    /// Of what there is just before it, in decibels: near the noise floor nothing can be told.
    level: f64,
    /// In how much of the track it stays where it is, from 0 to 1.
    same: f64,
}

impl Spectrum {
    fn new(rate: usize, length: f64) -> Spectrum {
        let every = ((length * rate as f64 / LOOKS) as usize).max(SIZE);
        let hz = rate as f64 / SIZE as f64 * BINS as f64;
        Spectrum { every, wait: 0, buf: vec![Complex::default(); SIZE], n: 0, win: hann(SIZE), rows: vec![], hz }
    }

    /// Takes one sample of the two channels: both fit in one transform.
    #[inline]
    fn add(&mut self, l: f64, r: f64) {
        if self.wait > 0 {
            self.wait -= 1;
            return;
        }
        self.buf[self.n] = Complex::new(l * self.win[self.n], r * self.win[self.n]);
        self.n += 1;
        if self.n < SIZE {
            return;
        }
        (self.n, self.wait) = (0, self.every - SIZE);
        transform(&mut self.buf);
        let mut row = [0; SIZE / 2 / BINS];
        for (b, v) in row.iter_mut().enumerate() {
            let p: f64 = (b * BINS + 1..=b * BINS + BINS).map(|k| self.buf[k].power() + self.buf[(SIZE - k) % SIZE].power()).sum();
            *v = (-20.0 * (p.sqrt() / (SIZE / 2) as f64 + 1e-13).log10()).clamp(0.0, 255.0) as u8;
        }
        self.rows.push(row);
    }

    /// Looks for the edge. Encoders throw away everything above a point that depends on the quality they were asked for, and saving the file
    /// again at a higher one does not bring it back.
    fn cut(&self) -> Edge {
        if self.rows.len() < LEAST {
            return Edge::default();
        }
        let power: Vec<f64> = (0..256).map(|i| 10f64.powf(-(i as f64) / 10.0)).collect();
        let (a, b) = ((1000.0 / self.hz) as usize, (5000.0 / self.hz) as usize);
        let loud: Vec<f64> = self.rows.iter().map(|r| r[a..b].iter().map(|v| power[*v as usize]).sum()).collect();
        let (n, floor) = (self.rows.len(), rank(&loud, 40.0));
        let find = |from: usize, to: usize| {
            let (mut sum, mut n) = ([0.0; SIZE / 2 / BINS], 0);
            for (r, _) in self.rows[from..to].iter().zip(&loud[from..to]).filter(|(_, l)| **l > floor) {
                n += 1;
                sum.iter_mut().zip(r).for_each(|(s, v)| *s += power[*v as usize]);
            }
            if n < 10 {
                return None;
            }
            Some(self.edge_in(&sum.map(|s| 10.0 * (s / n as f64 + 1e-13).log10())))
        };
        let Some(mut e) = find(0, n) else { return Edge::default() };
        if e.sharp < 15.0 {
            return e;
        }
        let parts: Vec<Edge> = (0..8).filter_map(|p| find(n * p / 8, n * (p + 1) / 8)).collect();
        let same = parts.iter().filter(|x| x.sharp > 12.0 && (x.khz - e.khz).abs() < 0.35).count();
        e.same = same as f64 / parts.len().max(1) as f64;
        e
    }

    fn edge_in(&self, sum: &[f64]) -> Edge {
        let k = |hz: f64| (hz / self.hz).round() as usize;
        let mut best = Edge { khz: 1.0, ..Default::default() };
        for i in k(9000.0)..=k(20600.0).min(sum.len().saturating_sub(k(1150.0))) {
            let near = &sum[i - k(1000.0)..i - k(150.0)];
            let before = rank(near, 30.0);
            // Music fades out by itself up there: it does not count.
            let falling = (rank(&sum[i - k(2600.0)..i - k(1400.0)], 50.0) - rank(near, 50.0)).max(0.0);
            let d = before - rank(&sum[i + k(250.0)..i + k(1100.0)], 80.0) - falling;
            if d > best.sharp {
                best = Edge { khz: i as f64 * self.hz / 1000.0, sharp: d, level: before, same: 0.0 };
            }
        }
        best
    }
}

/// The value under which there is that percentage of the list.
pub(crate) fn rank(l: &[f64], percent: f64) -> f64 {
    let mut s = l.to_vec();
    s.sort_by(f64::total_cmp);
    let Some(last) = s.len().checked_sub(1) else { return 0.0 };
    let at = percent / 100.0 * last as f64;
    let i = at as usize;
    s[i] + (s[(i + 1).min(last)] - s[i]) * (at - i as f64)
}

#[cfg(test)]
mod tests {
    use super::*;
    use rand::rngs::StdRng;
    use rand::{Rng, SeedableRng};
    use std::f64::consts::PI;

    const RATE: usize = 44100;

    /// Not music, but loud and quiet, low and high like it: noise that goes down with the frequency, louder on each beat, up to where `top`
    /// says.
    fn music(seconds: usize, top: f64, seed: u64) -> Vec<f64> {
        const N: usize = 4096;
        let mut rng = StdRng::seed_from_u64(seed);
        let (total, win) = (seconds * RATE, hann(N));
        let mut out = vec![0.0; total + N];
        for at in (0..total).step_by(N / 2) {
            let mut b = vec![Complex::default(); N];
            for k in 4..N / 2 {
                let hz = (k * RATE) as f64 / N as f64;
                if hz > top {
                    break;
                }
                // How far a walk of random steps gets: near enough to the bell curve.
                let bell: f64 = (0..12).map(|_| rng.random::<f64>()).sum::<f64>() - 6.0;
                let (a, p) = (bell.abs() / (1.0 + hz / 400.0), rng.random::<f64>() * 2.0 * PI);
                b[k] = Complex::new(a * p.cos(), a * p.sin());
                b[N - k] = Complex::new(b[k].re, -b[k].im);
            }
            transform(&mut b);
            (0..N).for_each(|i| out[at + i] += b[i].re * win[i]);
        }
        let beat = |i: usize| 0.25 + 0.75 * (-((i % (RATE / 2)) as f64) / (RATE / 8) as f64).exp();
        out.iter_mut().enumerate().for_each(|(i, v)| *v *= beat(i));
        let peak = out.iter().fold(0.0f64, |a, v| a.max(v.abs()));
        out.truncate(total);
        times(&out, 0.9 / peak)
    }

    fn times(l: &[f64], by: f64) -> Vec<f64> {
        l.iter().map(|v| v * by).collect()
    }

    fn fade_out(mut l: Vec<f64>) -> Vec<f64> {
        let n = l.len();
        (0..3 * RATE).for_each(|i| l[n - 1 - i] *= i as f64 / (3 * RATE) as f64);
        l
    }

    fn find(f: &File, l: &[f64], r: &[f64], says: f64, errors: &[f64]) -> Vec<Fault> {
        let mut s = Scan::new(File { rate: RATE, channels: 2, length: l.len() as f64 / RATE as f64, ..f.clone() });
        let pcm: Vec<f32> = l.iter().zip(r).flat_map(|(a, b)| [*a as f32, *b as f32]).collect();
        pcm.chunks(8192).for_each(|p| s.add(p));
        s.end(says, errors)
    }

    #[test]
    fn what_is_wrong_in_a_file() {
        let (a, b) = (fade_out(music(40, 22000.0, 1)), fade_out(music(40, 22000.0, 2)));
        let low = fade_out(music(40, 16000.0, 1));
        let loud: Vec<f64> = a.iter().map(|v| (v * 5.0).clamp(-1.0, 1.0) * 0.98).collect();
        let hole = [&a[..], &vec![0.0; 15 * RATE], &a].concat();
        let mut half = b.clone();
        half[5 * RATE..].fill(0.0);
        let flac = File { codec: "flac".into(), lossless: true, kbps: 900, ..Default::default() };
        let mp3 = File { codec: "mp3".into(), kbps: 320, ..Default::default() };
        let (small, old) = (File { kbps: 128, ..mp3.clone() }, File { codec: "mp2".into(), kbps: 384, ..Default::default() });
        let (none, quieter, against) = (vec![0.0; a.len()], times(&loud, 0.5), times(&a, -1.0));
        let (cut, unknown) = (&a[..30 * RATE], &a[..30 * RATE + RATE / 50]);
        type Case<'a> = (&'a str, &'a File, &'a [f64], &'a [f64], f64, &'a [f64], &'a [&'a str]);
        let all: [Case; 16] = [
            ("nothing wrong", &flac, &a, &b, 40.0, &[], &[]),
            ("the ends of a file are not damaged", &mp3, &a, &b, 40.0, &[0.0, 0.2, 39.0], &[]),
            ("a flac made from a small file", &flac, &low, &low, 40.0, &[], &[FAKE]),
            ("a 320 made from a small file", &mp3, &low, &low, 40.0, &[], &[FAKE]),
            ("a small file that says so", &small, &low, &low, 40.0, &[], &[]),
            ("an encoder nobody measured", &old, &low, &low, 40.0, &[], &[]),
            ("distorted", &flac, &loud, &loud, 40.0, &[], &[CLIPPED]),
            ("distorted, then made quieter", &flac, &quieter, &quieter, 40.0, &[], &[CLIPPED]),
            ("only the left channel", &flac, &a, &none, 40.0, &[], &[ONE_SIDE]),
            ("the right channel dies", &flac, &a, &half, 40.0, &[], &[ONE_SIDE]),
            ("one against the other", &flac, &a, &against, 40.0, &[], &[OPPOSITE]),
            ("a long silence", &flac, &hole, &hole, 95.0, &[], &[SILENCE]),
            ("cut", &mp3, cut, cut, 40.0, &[], &[SHORT]),
            ("cut, and the file does not know", &mp3, unknown, unknown, 0.0, &[], &[ABRUPT]),
            ("damaged", &mp3, &a, &b, 40.0, &[10.0, 10.1, 11.0, 25.0], &[DAMAGED]),
            ("empty", &mp3, &[], &[], 40.0, &[], &[BROKEN]),
        ];
        for (name, f, l, r, says, errors, want) in all {
            let got = find(f, l, r, says, errors);
            assert_eq!(got.iter().map(|f| f.kind).collect::<Vec<_>>(), want, "{name}: {got:?}");
            let good = match name {
                "the right channel dies" => got[0].value == 2.0 && (4.5..=5.5).contains(&got[0].at),
                "a long silence" => (38.0..=40.3).contains(&got[0].at) && (54.7..=55.3).contains(&got[0].to),
                "damaged" => got[0].at == 10.0 && got[0].value == 2.0 && got[0].more == [25.0],
                "a flac made from a small file" => got[0].value == 128.0,
                _ => true,
            };
            assert!(good, "{name}: {got:?}");
        }
    }

    /// A tone, or the square waves of a game of forty years ago, are flat by nature.
    #[test]
    fn tones_are_not_distorted() {
        let flac = File { codec: "flac".into(), lossless: true, ..Default::default() };
        let tone: Vec<f64> = (0..30 * RATE).map(|i| 0.9 * (2.0 * PI * 440.0 * i as f64 / RATE as f64).sin()).collect();
        let game = (0..30 * RATE).map(|i| {
            let v = 0.9 * (-((i % (RATE / 4)) as f64) / (RATE / 8) as f64).exp();
            if (i as f64 * 330.0 / RATE as f64).fract() < 0.5 { -v } else { v }
        });
        for l in [tone, game.collect()] {
            let got = find(&flac, &l, &l, 0.0, &[]);
            assert!(!got.iter().any(|f| f.kind == CLIPPED || f.kind == FAKE), "{got:?}");
        }
    }
}
