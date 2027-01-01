//! How charged a track sounds, from 0 (a lullaby) to 100 (as loud and busy as it gets).

use crate::tempo::{RATE, Tempo, sound_of, tempo_of};
use crate::{Fail, Result};
use base::fourier::{Complex, hann, transform};
use std::path::Path;

/// Reads a track once and tells how charged it sounds and, for whoever asks, its tempo. A track without a beat has an energy all the same: the
/// error is about the tempo only. Below zero nobody can tell.
pub async fn listen(p: &Path, from: f64, to: f64, tempo: bool) -> Result<(f64, Option<Result<Tempo>>)> {
    let pcm = sound_of(p).await?;
    let work = move || {
        let t = tempo.then(|| tempo_of(&pcm, from, to));
        let long = pcm.len() as f64 / RATE as f64;
        let (from, to) = if to <= from || to > long { (from.min(long), long) } else { (from, to) };
        (energy_of(&pcm[(from * RATE as f64) as usize..((to * RATE as f64) as usize).min(pcm.len())]), t)
    };
    tokio::task::spawn_blocking(work).await.map_err(|e| Fail::Other(e.to_string()))
}

/// Looks at three things that do not depend on how high the volume of the file is: how little it breathes between loud and quiet, how much
/// happens every second, and how bright it is. A voice and a guitar are low in all three, a crowded dance floor is high.
fn energy_of(pcm: &[f64]) -> f64 {
    const SIZE: usize = 1024;
    const HOP: usize = 512;
    let n = pcm.len().saturating_sub(SIZE) / HOP;
    if n < 20 {
        return -1.0;
    }
    let loud: Vec<f64> = (0..n).map(|i| 10.0 * (pcm[i * HOP..i * HOP + SIZE].iter().map(|v| v * v).sum::<f64>() / SIZE as f64 + 1e-12).log10()).collect();
    let mut sorted = loud.clone();
    sorted.sort_by(f64::total_cmp);
    let top = sorted[n * 95 / 100];
    if top < -65.0 {
        return -1.0; // nothing in there
    }
    let gain = 10f64.powf((-15.0 - top) / 20.0); // as if they were all recorded at the same volume
    let (win, mut buf) = (hann(SIZE), vec![Complex::default(); SIZE]);
    let (mut last, mut now) = (vec![0.0; SIZE / 2], vec![0.0; SIZE / 2]);
    let (mut full, mut busy, mut bright, mut heard) = (0.0, 0.0, 0.0, 0);
    for i in 0..n {
        full += (loud[i] - top).max(-30.0);
        for (j, b) in buf.iter_mut().enumerate() {
            *b = Complex::new(pcm[i * HOP + j] * win[j] * gain, 0.0);
        }
        transform(&mut buf);
        let (mut all, mut high, mut more) = (0.0, 0.0, 0.0);
        for k in 1..SIZE / 2 {
            let a = buf[k].abs();
            all += a * a;
            if k > 170 {
                high += a * a; // from 1800 Hz
            }
            now[k] = a.ln_1p();
            if i > 0 {
                more += f64::max(0.0, now[k] - last[k]);
            }
        }
        std::mem::swap(&mut last, &mut now);
        busy += more / (SIZE / 2) as f64;
        if loud[i] > top - 30.0 {
            bright += (10.0 * (high / all + 1e-9).log10()).max(-45.0);
            heard += 1;
        }
    }
    let (full, busy, bright) = (full / n as f64, busy / n as f64, bright / heard.max(1) as f64);
    let score = |v: f64, middle: f64, wide: f64| 1.0 / (1.0 + ((middle - v) / wide).exp());
    let busy = score(busy, 0.09, 0.03);
    100.0 * (0.45 * busy + 0.3 * busy * score(full, -6.0, 2.0) + 0.25 * score(bright, -19.0, 5.0)) // one long note is full too, but it is calm
}

#[cfg(test)]
mod tests {
    use super::*;
    use rand::rngs::StdRng;
    use rand::{Rng, SeedableRng};
    use std::f64::consts::PI;

    /// Half a minute of something that looks like music: notes that fade away, and drums.
    fn tune(per_minute: f64, drums: f64, hats: f64, harmonics: usize, hold: f64, drive: f64) -> Vec<f64> {
        const SCALE: [f64; 5] = [220.0, 261.6, 329.6, 392.0, 440.0];
        let (mut rng, rate, beat) = (StdRng::seed_from_u64(1), RATE as f64, 60.0 / per_minute);
        let mut pcm = vec![0.0; 30 * RATE];
        for n in (0..).take_while(|n| (*n as f64) * beat < 29.0) {
            let (at, hz) = (n as f64 * beat, SCALE[n * 3 % 5]);
            for i in (at * rate) as usize..(((at + 4.0 * beat) * rate) as usize).min(pcm.len()) {
                let t = i as f64 / rate - at;
                for h in 1..=harmonics {
                    pcm[i] += 0.2 * (-t / hold).exp() * (2.0 * PI * hz * h as f64 * t).sin() / h as f64;
                }
                pcm[i] += drums * (-t / 0.12).exp() * (2.0 * PI * 55.0 * t).sin();
                if t < beat {
                    pcm[i] += hats * (-(t % (beat / 4.0)) / 0.03).exp() * (rng.random::<f64>() * 2.0 - 1.0);
                }
            }
        }
        pcm.iter().map(|v| (v * drive).tanh()).collect()
    }

    #[test]
    fn it_follows_the_music() {
        let e = [tune(50.0, 0.0, 0.0, 2, 0.8, 1.0), tune(76.0, 0.15, 0.02, 4, 1.0, 1.0), tune(112.0, 0.5, 0.12, 8, 1.2, 1.5), tune(138.0, 0.9, 0.4, 14, 2.0, 4.0)]
            .map(|t| energy_of(&t));
        assert!(e[0] >= 0.0 && e[0] + 4.0 < e[1] && e[1] + 8.0 < e[2] && e[2] + 8.0 < e[3] && e[3] <= 100.0, "a lullaby, a ballad, a pop song, dance: {e:?}");
        // A pad that never stops is as full as a crowded room, but nothing happens in it.
        let w = |hz: f64, i: usize| 0.3 * (2.0 * PI * hz * i as f64 / RATE as f64).sin();
        let pad = energy_of(&(0..30 * RATE).map(|i| w(220.0, i) + w(330.0, i)).collect::<Vec<_>>());
        assert!(pad >= 0.0 && pad <= e[0], "a pad has {pad}, a lullaby {}", e[0]);
    }

    /// The same recording at half the volume is not calmer.
    #[test]
    fn it_does_not_follow_the_volume() {
        let a = tune(112.0, 0.5, 0.12, 8, 1.2, 1.5);
        let b: Vec<f64> = a.iter().map(|v| v / 8.0).collect();
        assert!((energy_of(&a) - energy_of(&b)).abs() < 0.5);
        assert!(energy_of(&vec![0.0; 30 * RATE]) < 0.0, "silence has no energy");
        assert!(energy_of(&[0.0; 100]) < 0.0, "too short");
    }
}
