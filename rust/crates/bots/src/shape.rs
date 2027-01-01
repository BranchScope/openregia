//! Where some words are in the sound of a sentence, and what to do with them: stress them, or put others in their place.

use realfft::RealFftPlanner;

pub const RATE: usize = 44100;
/// 10 ms, the step of everything that looks at the sound.
const HOP: usize = 441;
const BANDS: usize = 32;
const POINTS: usize = 2048;

/// A window that begins and ends at zero.
fn window(n: usize) -> Vec<f32> {
    (0..n).map(|i| (0.5 - 0.5 * (2.0 * std::f64::consts::PI * i as f64 / (n - 1) as f64).cos()) as f32).collect()
}

/// What a sound looks like, every 10 ms.
fn looks(x: &[f32]) -> Vec<[f32; BANDS]> {
    let (w, win) = (4 * HOP, window(4 * HOP));
    let mut wide = vec![0f32; w / 2];
    wide.extend_from_slice(x);
    wide.resize(x.len() + w + HOP, 0.0);
    let edge = |i: usize| {
        let (lo, hi) = ((80.0f32 / 700.0).ln_1p(), (7600.0f32 / 700.0).ln_1p());
        700.0 * (lo + (hi - lo) * i as f32 / (BANDS + 1) as f32).exp_m1()
    };
    let bank: Vec<Vec<(usize, f32)>> = (0..BANDS)
        .map(|k| {
            let (a, b, c) = (edge(k), edge(k + 1), edge(k + 2));
            let rise = |i: usize| (i as f32 * RATE as f32 / POINTS as f32 - a) / (b - a);
            let fall = |i: usize| (c - i as f32 * RATE as f32 / POINTS as f32) / (c - b);
            (0..=POINTS / 2).map(|i| (i, rise(i).min(fall(i)))).filter(|x| x.1 > 0.0).collect()
        })
        .collect();
    let fft = RealFftPlanner::<f32>::new().plan_fft_forward(POINTS);
    let (mut input, mut out) = (fft.make_input_vec(), fft.make_output_vec());
    (0..=(wide.len() - w) / HOP)
        .map(|i| {
            input.fill(0.0);
            input.iter_mut().zip(&wide[i * HOP..i * HOP + w]).zip(&win).for_each(|((to, x), w)| *to = x * w);
            fft.process(&mut input, &mut out).expect("the sizes are those it asked for");
            let mut row = [0f32; BANDS];
            row.iter_mut().zip(&bank).for_each(|(r, b)| *r = (b.iter().map(|(i, k)| out[*i].norm_sqr() * k).sum::<f32>() + 1e-6).ln());
            let mean = row.iter().sum::<f32>() / BANDS as f32;
            row.map(|r| r - mean)
        })
        .collect()
}

/// Without the silence around it.
pub fn trim(x: &[f32]) -> &[f32] {
    let half = HOP / 2;
    let mut sum: f64 = x.iter().take(half).map(|v| f64::from(v * v)).sum();
    let loud: Vec<f64> = (0..x.len())
        .map(|i| {
            sum += x.get(i + half).map_or(0.0, |v| f64::from(v * v));
            sum -= i.checked_sub(half + 1).map_or(0.0, |k| f64::from(x[k] * x[k]));
            sum
        })
        .collect();
    let floor = loud.iter().fold(0.0, |a: f64, b| a.max(*b)) * 1e-3;
    match (loud.iter().position(|v| *v > floor), loud.iter().rposition(|v| *v > floor)) {
        (Some(a), Some(b)) => &x[a..b],
        _ => x,
    }
}

/// Where the words of part are, in samples: the same voice says them alone, and the most similar stretch is looked for around the place
/// where they should be, from 0 to 1.
pub fn find(whole: &[f32], part: &[f32], near: f32) -> Option<(usize, usize)> {
    const SPREAD: f32 = 0.12;
    let (a, b) = (looks(part), looks(whole));
    let at = |x: f32| (x * b.len() as f32) as isize;
    let (lo, hi) = ((at(near - SPREAD) - a.len() as isize / 2).max(0) as usize, (at(near + SPREAD) + a.len() as isize / 2).clamp(0, b.len() as isize) as usize);
    let b = b.get(lo..hi)?;
    if a.len() < 5 || b.len() < a.len() / 2 + 3 {
        return None;
    }
    let far = |x: &[f32; BANDS], y: &[f32; BANDS]| (x.iter().zip(y).map(|(x, y)| (x - y) * (x - y)).sum::<f32>() / BANDS as f32).sqrt();
    let mut cost: Vec<(f32, usize)> = b.iter().enumerate().map(|(i, y)| (far(&a[0], y), i)).collect();
    for x in &a[1..] {
        // At most twice as fast, and as slow as it likes.
        cost = (0..b.len())
            .map(|i| {
                let mut best = (cost[i].0 + 0.3, cost[i].1);
                for (back, more) in [(1, 0.0), (2, 0.3)] {
                    if let Some(c) = i.checked_sub(back).map(|k| cost[k]).filter(|c| c.0 + more < best.0) {
                        best = (c.0 + more, c.1);
                    }
                }
                (best.0 + far(x, &b[i]), best.1)
            })
            .collect();
    }
    let (end, (_, start)) = cost.iter().enumerate().min_by(|a, b| a.1.0.total_cmp(&b.1.0))?;
    Some(((start + lo) * HOP, ((end + 3 + lo) * HOP).min(whole.len())))
}

/// Lasts k times longer, with the same pitch.
fn stretch(x: &[f32], k: f64) -> Vec<f32> {
    let (n, hop) = (4 * HOP, 2 * HOP);
    let win = window(n + 1);
    let mut out = vec![0f32; (x.len() as f64 * k) as usize + 2 * n];
    let mut wide = vec![0f32; n];
    wide.extend_from_slice(x);
    wide.resize(x.len() + 4 * n, 0.0);
    let (mut at, mut last) = (0, None::<usize>);
    while at + n < out.len() {
        let mut p = (at as f64 / k) as usize + n;
        if p + 2 * n > wide.len() {
            break;
        }
        if let Some(last) = last {
            // The wave goes on from where it was.
            let want = &wide[last + hop..last + hop + n];
            let like = |q: usize| want.iter().zip(&wide[q..q + n]).step_by(3).map(|(a, b)| a * b).sum::<f32>();
            let ways = (p.saturating_sub(HOP)..(p + HOP).min(wide.len() - n)).step_by(4).map(|q| (like(q), q));
            p = ways.reduce(|a, b| if b.0 > a.0 { b } else { a }).map_or(p, |x| x.1);
        }
        out[at..at + n].iter_mut().zip(&wide[p..p + n]).zip(&win).for_each(|((o, x), w)| *o += x * w);
        (at, last) = (at + hop, Some(p));
    }
    out
}

/// Puts y in the place of a stretch of x, without a click.
pub fn put(x: &[f32], a: usize, b: usize, mut y: Vec<f32>) -> Vec<f32> {
    const EDGE: usize = HOP;
    let (a, b) = (a.max(EDGE), b.min(x.len().saturating_sub(EDGE)));
    if b < a + 4 * EDGE || y.len() < 4 * EDGE {
        return x.to_vec();
    }
    let end = y.len() - 2 * EDGE;
    for i in 0..2 * EDGE {
        let f = i as f32 / (2 * EDGE - 1) as f32;
        y[i] = y[i] * f + x[a - EDGE + i] * (1.0 - f);
        y[end + i] = y[end + i] * (1.0 - f) + x[b - EDGE + i] * f;
    }
    [&x[..a - EDGE], &y, &x[b + EDGE..]].concat()
}

/// The way a speaker stresses some words: slower, higher and louder.
pub fn stress(x: &[f32], a: usize, b: usize) -> Vec<f32> {
    const LONGER: f64 = 1.16;
    let (higher, louder) = (2f64.powf(1.4 / 12.0), 10f32.powf(3.0 / 20.0) - 1.0);
    let (a, b) = (a.max(HOP), b.min(x.len().saturating_sub(HOP)));
    if b < a + 4 * HOP {
        return x.to_vec();
    }
    let n = ((b - a + 2 * HOP) as f64 * LONGER) as usize;
    let long = stretch(&x[a - HOP..b + HOP], LONGER * higher);
    let y = (0..n)
        .map(|i| {
            let p = (i as f64 * higher).min((long.len() - 1) as f64);
            let (k, f) = (p as usize, p.fract() as f32);
            let v = long[k] * (1.0 - f) + long[(k + 1).min(long.len() - 1)] * f;
            let rise = (i.min(n - 1 - i) as f32 / (4 * HOP) as f32).min(1.0);
            v * (1.0 + louder * (0.5 - 0.5 * (std::f32::consts::PI * rise).cos()))
        })
        .collect();
    put(x, a, b, y)
}

/// Every voice as loud as the others, whatever they say.
pub fn level(x: &mut [f32]) {
    let (sum, n) = x.iter().filter(|v| v.abs() > 0.01).fold((0f64, 0), |(s, n), v| (s + f64::from(v * v), n + 1));
    if n > 0 {
        let g = (0.14 / (sum / f64::from(n)).sqrt()) as f32;
        for v in x {
            *v *= g;
            if v.abs() > 0.7 {
                *v = v.signum() * (0.7 + 0.27 * ((v.abs() - 0.7) / 0.27).tanh()); // the peaks bend, and never break
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn tone(hz: f32, seconds: f32) -> Vec<f32> {
        (0..(RATE as f32 * seconds) as usize).map(|i| 0.3 * (2.0 * std::f32::consts::PI * hz * i as f32 / RATE as f32).sin()).collect()
    }

    fn near(a: usize, seconds: f32, within: f32) -> bool {
        (a as f32 / RATE as f32 - seconds).abs() < within
    }

    /// A word is found where it is, and what replaces it or stresses it leaves the rest alone.
    #[test]
    fn a_word_in_the_middle() {
        let word = [tone(700.0, 0.2), tone(1800.0, 0.2)].concat();
        let whole = [tone(300.0, 0.5), word.clone(), tone(450.0, 0.6)].concat();
        let (a, b) = find(&whole, &word, 0.47).unwrap();
        assert!(near(a, 0.5, 0.05) && near(b, 0.9, 0.05), "{a} {b}");
        let other = put(&whole, a, b, tone(1000.0, 0.7));
        assert!(near(other.len(), (whole.len() - (b - a)) as f32 / RATE as f32 + 0.7, 0.05));
        assert!(other.windows(2).all(|w| (w[1] - w[0]).abs() < 0.12));
        let strong = stress(&whole, a, b);
        assert!(strong.len() > whole.len() && strong.iter().all(|v| v.abs() < 0.5) && strong[..a - 2000] == whole[..a - 2000]);
        assert!(near(trim(&stretch(&tone(500.0, 0.5), 1.2)).len(), 0.6, 0.07));
        assert_eq!(find(&whole, &word[..800], 0.5), None);
    }

    #[test]
    fn as_loud_as_the_others() {
        for k in [0.1, 1.0, 3.0] {
            let mut x: Vec<f32> = tone(400.0, 0.5).iter().map(|v| v * k).collect();
            level(&mut x);
            let rms = (x.iter().map(|v| v * v).sum::<f32>() / x.len() as f32).sqrt();
            assert!((0.12..0.145).contains(&rms), "{rms}");
        }
        level(&mut []);
    }
}
