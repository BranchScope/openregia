//! What has to be done to the recording at each moment.

use crate::find::Voice;
use crate::sound::Stream;
use crate::{BINS, HOP, Job, RATE, SECOND, SIZE, db, most, share, window};
use base::fourier::{Complex, transform};
use std::io;
use std::sync::LazyLock;

/// dB: how loud a voice is made, before the whole is brought to its loudness.
const SPEECH: f64 = -20.0;
/// dB: how loud music is made when it is alone.
const MUSIC: f64 = -22.0;
/// dB: how much lower than a voice the music stays.
const UNDER: f64 = 16.0;

#[derive(Default)]
pub struct Plan {
    /// How loud it is,
    total: Vec<f64>,
    /// and without the voices that are cleaned apart.
    rest: Vec<f64>,
    /// As for a voice: used when there is nothing else.
    pub noise: Vec<Vec<f64>>,
    /// From 0 to 1: somebody is talking.
    pub talk: Vec<f64>,
    /// dB.
    pub level: Vec<f64>,
}

/// The bins are put together in bands, narrow at the bottom and wide at the top, as people hear them.
pub struct Bands {
    /// Where each begins, and where the last ends.
    from: Vec<usize>,
    /// The band of each bin.
    pub of: Vec<usize>,
    /// Of each bin.
    weight: Vec<f64>,
}

pub static BANDS: LazyLock<Bands> = LazyLock::new(|| {
    let (mut b, mut next) = (Bands { from: vec![], of: vec![], weight: vec![] }, 0.0);
    for i in 0..BINS {
        if i as f64 >= next {
            b.from.push(i);
            next = i as f64 + (i as f64 * 0.12).max(2.0);
        }
        b.of.push(b.from.len() - 1);
        let h = (i as f64 * RATE as f64 / SIZE as f64).powi(2);
        // As loud as it seems, more or less as in BS.1770.
        b.weight.push((1.0 + 1.5 * h / (h + 1700.0 * 1700.0)) * (h / (h + 60.0 * 60.0)).powi(2) / (SIZE * SIZE / 4) as f64);
    }
    b.from.push(BINS);
    b
});

impl Bands {
    fn many(&self) -> usize {
        self.from.len() - 1
    }

    /// Tells how loud the noise of a second is.
    fn loud(&self, noise: &[f64]) -> f64 {
        self.weight.iter().zip(&self.of).map(|(w, b)| noise[*b] * w).sum()
    }
}

/// The two channels together: half of what the two halves have.
pub fn both(x: &[Complex], i: usize) -> f64 {
    (x[i].power() + x[(SIZE - i) % SIZE].power()) / 4.0
}

/// How much of the power of the recording is left without the voices. They are taken away twice: what stays of a voice is heard as an echo of
/// the clean one.
pub fn remains(mix: f64, voices: f64) -> f64 {
    (1.0 - 2.5 * voices / (mix + 1e-12)).max(0.003)
}

/// What is written for a second, of what was measured a second at a time.
pub fn at<T>(l: &[T], frame: usize) -> &T {
    &l[(frame / SECOND).min(l.len() - 1)]
}

/// Goes through everything once, and writes down how loud it is.
pub fn survey(j: &Job, vs: &mut [Voice], n: usize, said: &mut dyn FnMut(f64)) -> io::Result<Plan> {
    let mut mix = Stream::open(&j.mix, 2)?;
    let mut tapes = vs.iter().map(|v| Ok((Stream::open(&v.file, 1)?, Quiet::default()))).collect::<io::Result<Vec<_>>>()?;
    vs.iter_mut().for_each(|v| v.total = vec![0.0; n]);
    let mut p = Plan { total: vec![0.0; n], rest: vec![0.0; n], ..Default::default() };
    let (win, weight, mut low) = (window(), &BANDS.weight, Quiet::default());
    let (mut x, mut m, mut w, mut sum) = (vec![Complex::default(); SIZE], vec![0.0; BINS], vec![0.0; BINS], vec![0.0; BINS]);
    for k in 0..n {
        if k % SECOND == 0 {
            said(k as f64 / n as f64);
        }
        mix.frame((k * HOP) as isize, &win, &mut x)?;
        transform(&mut x);
        sum.fill(0.0);
        for (i, m) in m.iter_mut().enumerate() {
            *m = both(&x, i);
            p.total[k] += *m * weight[i];
        }
        low.add(&m);
        for (v, (tape, low)) in vs.iter_mut().zip(&mut tapes) {
            tape.frame((k * HOP) as isize - v.lag[k], &win, &mut x)?;
            transform(&mut x);
            for (b, w) in w.iter_mut().enumerate() {
                *w = x[b].power();
                v.total[k] += *w * weight[b];
                if v.on[k] {
                    sum[b] += *w * v.gain * v.gain;
                }
            }
            low.add(&w);
        }
        p.rest[k] = (0..BINS).map(|i| m[i] * weight[i] * remains(m[i], sum[i])).sum();
    }
    for (v, (_, low)) in vs.iter_mut().zip(&tapes) {
        v.noise = low.done(4, 1.6);
    }
    // Music kept low under who talks is not a room: only the very least is sure.
    let (part, more) = if vs.is_empty() { (4, 1.6) } else { (9, 2.0) };
    p.noise = low.done(part, more);
    Ok(p)
}

/// Finds what never stops in a sound, such as a hiss or a fan: in each band, the least there is for a few seconds.
#[derive(Default)]
struct Quiet {
    smooth: Vec<f64>,
    /// Frames: all,
    n: usize,
    /// and since the line was opened.
    open: usize,
    /// The least of each second.
    list: Vec<Vec<f64>>,
}

impl Quiet {
    fn add(&mut self, p: &[f64]) {
        let b = &*BANDS;
        self.smooth.resize(b.many(), 0.0);
        if self.n.is_multiple_of(SECOND) {
            self.list.push(vec![f64::INFINITY; b.many()]);
        }
        self.n += 1;
        let mean: Vec<f64> = b.from.windows(2).map(|w| p[w[0]..w[1]].iter().sum::<f64>() / (w[1] - w[0]) as f64).collect();
        // Below -80 dB: a line that is closed is not a quiet room.
        if mean.iter().sum::<f64>() < 3e-4 {
            self.open = 0;
            return;
        }
        let Some(least) = self.list.last_mut() else { return };
        for ((s, l), mean) in self.smooth.iter_mut().zip(least).zip(&mean) {
            if self.open == 0 {
                *s = *mean;
            }
            *s = 0.6 * *s + 0.4 * mean;
            if self.open > 5 {
                *l = l.min(*s);
            }
        }
        self.open += 1;
    }

    /// Gives the noise of each second: the least of the ones around, and a little more, because the least is less than the usual. One `part` of
    /// them, the quietest, does not count: a sound that fades into silence is for a moment below the room.
    fn done(&self, part: usize, more: f64) -> Vec<Vec<f64>> {
        let of = |i: usize, b: usize| {
            let around = &self.list[i.saturating_sub(4)..self.list.len().min(i + 5)];
            let mut near: Vec<f64> = around.iter().map(|s| s[b]).filter(|v| v.is_finite()).collect();
            near.sort_unstable_by(f64::total_cmp);
            near.get(near.len().saturating_sub(1) / part).map_or(0.0, |v| v * more)
        };
        (0..self.list.len()).map(|i| (0..BANDS.many()).map(|b| of(i, b)).collect()).collect()
    }
}

/// From a little before a moment to a little after.
fn around(k: usize, before: usize, after: usize, n: usize) -> std::ops::Range<usize> {
    k.saturating_sub(before)..n.min(k + after)
}

const LONG: f64 = HOP as f64 / RATE as f64;

impl Plan {
    /// Turns what was measured into what to do. It gives the seconds of talk, and how much the music was lowered.
    pub fn decide(&mut self, vs: &mut [Voice]) -> (f64, f64) {
        if vs.is_empty() {
            return (self.alone(), 0.0);
        }
        let n = self.total.len();
        // How loud each voice is, without the noise, and how loud it usually is.
        let spoken = |v: &Voice| {
            let floor: Vec<f64> = v.noise.iter().map(|s| BANDS.loud(s)).collect();
            let (mut said, mut l) = (vec![0.0; n], vec![]);
            for (k, s) in said.iter_mut().enumerate() {
                let f = *at(&floor, k);
                *s = db((v.total[k] - f).max(0.0));
                if v.total[k] > f * 10.0 && v.on[k] {
                    l.push(*s);
                } else if v.total[k] < f * 6.0 {
                    *s = -120.0;
                }
            }
            (said, share(l, 0.6))
        };
        let all: Vec<(Vec<f64>, f64)> = vs.iter().map(spoken).collect();
        self.talk = vec![0.0; n];
        for (i, v) in vs.iter_mut().enumerate() {
            let (said, usual) = &all[i];
            let talks: Vec<bool> = (0..n)
                .map(|k| {
                    // Somebody else, heard from the speakers or across the table.
                    let covered =
                        |(o, (other, loud)): (usize, &(Vec<f64>, f64))| o != i && most(&other[k.saturating_sub(SECOND / 2)..=k]) - loud >= said[k] - usual + 13.0;
                    v.on[k] && said[k] > usual - 24.0 && !all.iter().enumerate().any(covered)
                })
                .collect();
            v.open = soft(&hold(&talks, 3, 4, 10), 2, 8);
            let mut level = even(said, &talks, 6 * SECOND, SPEECH, *usual, 20.0);
            // The loudest words a little lower, the quietest a little higher.
            for (l, s) in level.iter_mut().zip(said) {
                let d = s + *l - SPEECH;
                *l -= 0.5 * d.max(0.0) + 0.25 * (d + 3.0).clamp(-8.0, 0.0);
            }
            v.level = glide(&level, 2);
            self.talk.iter_mut().zip(&v.open).for_each(|(t, o)| *t = t.max(*o));
        }
        let someone: Vec<bool> = self.talk.iter().map(|v| *v > 0.5).collect();
        let talk = someone.iter().filter(|s| **s).count() as f64 * LONG;
        let someone = hold(&someone, 0, SECOND / 3, SECOND * 3 / 4);
        let rest: Vec<f64> = self.rest.iter().map(|p| db(*p)).collect();
        let hiss: Vec<bool> = (0..n).map(|k| rest[k] < -30.0 && self.rest[k] < 5.0 * BANDS.loud(at(&self.noise, k))).collect();
        let plays: Vec<bool> = (0..n).map(|k| !someone[k] && !hiss[k] && rest[k] > -50.0).collect();
        let mut bed = even(&rest, &plays, 6 * SECOND, MUSIC, MUSIC, 6.0);
        let (mut ducked, mut count) = (0.0, 0);
        for (k, b) in bed.iter_mut().enumerate() {
            let near = most(&rest[around(k, SECOND / 3, SECOND / 3 + 1, n)]);
            if someone[k] && near > -60.0 {
                let low = b.min(SPEECH - UNDER - near);
                (ducked, count) = (ducked + *b - low, count + 1);
                *b = low;
            }
            if hiss[k] {
                *b = b.min(0.0) - 22.0; // an open microphone, and nobody talks
            }
        }
        self.level = glide(&bed, SECOND / 4);
        (talk, ducked / count.max(1) as f64)
    }

    /// For when there is only the recording: it tells who talks from the music, and evens both out.
    fn alone(&mut self) -> f64 {
        let n = self.total.len();
        let l: Vec<f64> = self.total.iter().map(|p| db(*p)).collect();
        let mut talks = vec![false; n];
        for k in 0..n {
            talks[k] = if k.is_multiple_of(SECOND / 4) {
                let part = &self.total[around(k, 2 * SECOND, 2 * SECOND, n)];
                let mean = part.iter().sum::<f64>() / part.len() as f64;
                let low = part.iter().filter(|v| **v < mean * 0.06).count(); // who talks stops all the time, music does not
                low as f64 > 0.16 * part.len() as f64 && mean > 1e-6
            } else {
                talks[k - 1]
            };
        }
        let plays: Vec<bool> = (0..n).map(|k| !talks[k] && l[k] > -50.0).collect();
        let talks = hold(&talks, SECOND, 0, 0);
        let words: Vec<bool> = (0..n).map(|k| talks[k] && l[k] > db(most(&self.total[around(k, 2 * SECOND, 2 * SECOND, n)])) - 18.0).collect();
        self.talk = soft(&talks, SECOND / 2, SECOND / 2);
        let (a, b) = (even(&l, &words, SECOND * 3 / 2, SPEECH, SPEECH, 12.0), even(&l, &plays, 6 * SECOND, MUSIC, MUSIC, 6.0));
        let level: Vec<f64> = (0..n)
            .map(|k| {
                let nobody = self.total[k] < 5.0 * BANDS.loud(at(&self.noise, k)) && l[k] < -36.0; // for a moment
                let of = |v: f64| if nobody { v.min(0.0) - 6.0 } else { v };
                of(a[k]) * self.talk[k] + of(b[k]) * (1.0 - self.talk[k])
            })
            .collect();
        self.level = glide(&level, SECOND / 4);
        talks.iter().filter(|t| **t).count() as f64 * LONG
    }
}

/// Keeps something on through short gaps, from a little before to a little after. What lasts less than `least` is a click.
fn hold(l: &[bool], least: usize, before: usize, after: usize) -> Vec<bool> {
    let (mut out, mut i) = (vec![false; l.len()], 0);
    for run in l.chunk_by(|a, b| a == b) {
        let end = i + run.len();
        if run[0] && run.len() >= least {
            out[i.saturating_sub(before)..l.len().min(end + after)].fill(true);
        }
        i = end;
    }
    out
}

/// Opens and closes without a click.
fn soft(l: &[bool], opens: usize, closes: usize) -> Vec<f64> {
    let (mut now, mut next) = (0.0f64, None::<usize>);
    (0..l.len())
        .map(|k| {
            if next.is_none_or(|n| n < k) {
                next = l[k..].iter().position(|v| *v).map(|i| k + i).or(Some(usize::MAX));
            }
            let soon = next.is_some_and(|n| n < k + opens);
            now = if soon { (now + 1.0 / opens as f64).min(1.0) } else { (now - 1.0 / closes as f64).max(0.0) };
            now
        })
        .collect()
}

/// Says how many dB bring something to a target, looking at it for a while before and after. `limit` is the most.
fn even(l: &[f64], on: &[bool], wide: usize, target: f64, usual: f64, limit: f64) -> Vec<f64> {
    let mut sums = vec![(0.0, 0.0)];
    let (mut sum, mut n) = (0.0, 0.0);
    for (d, on) in l.iter().zip(on) {
        if *on {
            sum += 10f64.powf(d / 10.0);
            n += 1.0;
        }
        sums.push((sum, n));
    }
    let few = wide as f64 / 6.0; // as if there were some of the usual: one word does not decide
    (0..l.len())
        .map(|k| {
            let r = around(k, wide, wide, l.len());
            let (a, b) = (sums[r.start], sums[r.end]);
            let sure = b.1 - a.1;
            let gain = if sure > 0.0 { sure * (target - db((b.0 - a.0) / sure)) } else { 0.0 };
            ((gain + few * (target - usual)) / (sure + few)).clamp(-limit, limit)
        })
        .collect()
}

/// The average of what is around.
fn glide(l: &[f64], wide: usize) -> Vec<f64> {
    let (mut sums, mut sum) = (vec![0.0], 0.0);
    for v in l {
        sum += v;
        sums.push(sum);
    }
    (0..l.len()).map(|k| around(k, wide, wide + 1, l.len())).map(|r| (sums[r.end] - sums[r.start]) / r.len() as f64).collect()
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::tests::Dice;

    #[test]
    fn held() {
        let mut l = vec![false; 30];
        l[3] = true; // a click
        l[10..15].fill(true);
        for (i, v) in hold(&l, 3, 2, 4).into_iter().enumerate() {
            assert_eq!(v, (8..19).contains(&i), "{i}");
        }
        assert_eq!(soft(&l[8..18], 2, 4), [0.0, 0.5, 1.0, 1.0, 1.0, 1.0, 1.0, 0.75, 0.5, 0.25]);
    }

    #[test]
    fn evened() {
        let n = 60 * SECOND;
        let on: Vec<bool> = (0..n).map(|k| k % 3 > 0).collect();
        let l: Vec<f64> = (0..n)
            .map(|k| {
                if !on[k] {
                    -70.0
                } else if k > 30 * SECOND {
                    -16.0
                } else {
                    -30.0
                }
            })
            .collect();
        let g = even(&l, &on, 6 * SECOND, -20.0, -20.0, 20.0);
        assert!((g[15 * SECOND] - 10.0).abs() <= 1.5 && (g[50 * SECOND] + 4.0).abs() <= 1.0, "{} {}", g[15 * SECOND], g[50 * SECOND]);
        let g = even(&l, &vec![false; n], 6 * SECOND, -20.0, -20.0, 20.0);
        assert!(g[100].abs() <= 0.1, "nobody talks, and it moves: {}", g[100]);
    }

    #[test]
    fn what_never_stops() {
        let (mut r, mut q) = (Dice(1), Quiet::default());
        for k in 0..20 * SECOND {
            let p: Vec<f64> = (0..BINS)
                .map(|_| {
                    let mut v = -0.01 * (1.0 - r.roll()).ln();
                    if k % 60 > 15 && k / SECOND != 13 {
                        v += 5.0; // a voice over a hiss
                    }
                    if k < 3 * SECOND {
                        v = 0.0; // a closed line
                    }
                    if let Some(d) = k.checked_sub(14 * SECOND).filter(|d| *d < SECOND / 2) {
                        v *= 0.5f64.powi(d as i32); // it fades into silence for a moment
                    }
                    v
                })
                .collect();
            q.add(&p);
        }
        for (s, n) in q.done(4, 1.6).iter().enumerate().skip(9) {
            for (b, v) in n.iter().enumerate() {
                assert!((0.003..=0.03).contains(v), "second {s}, band {b}: {v:.4}");
            }
        }
    }
}
