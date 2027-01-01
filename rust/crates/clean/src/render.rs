//! Makes the new recording.

use crate::find::Voice;
use crate::plan::{BANDS, Plan, at, both, remains};
use crate::sound::{Stream, Writer};
use crate::{BINS, HOP, Job, RATE, SECOND, SIZE, amp, conj, times, window};
use base::fourier::{Complex, transform};
use std::io;

/// Takes away from a voice what never stops and the tail of the room.
struct Denoise {
    /// How little of a sound may stay.
    least: f64,
    /// How much of what was there a moment ago is still heard. 0: leave it.
    room: f64,
    /// Power of the last frame, after.
    clean: Vec<f64>,
    tail: [Vec<f64>; 3],
}

impl Denoise {
    fn new(least: f64, room: f64) -> Denoise {
        Denoise { least, room, clean: vec![0.0; BINS], tail: std::array::from_fn(|_| vec![0.0; BINS]) }
    }

    /// Says how much of each bin stays. It follows who talks slowly enough not to leave drops of sound behind.
    fn gains(&mut self, p: &[f64], noise: &[f64], g: &mut [f64]) {
        self.tail.rotate_left(1);
        let [_, last, late] = &mut self.tail;
        for i in 0..BINS {
            let n = noise[BANDS.of[i]] + self.room * late[i] + 1e-12;
            let snr = 0.9 * self.clean[i] / n + 0.1 * (p[i] / n - 1.0).max(0.0);
            g[i] = (snr / (1.0 + snr)).max(self.least);
            self.clean[i] = g[i] * g[i] * p[i];
            late[i] = 0.5 * last[i] + 0.5 * p[i]; // it is the newest from now on
        }
    }
}

pub fn render(j: &Job, vs: &[Voice], p: &Plan, said: &mut dyn FnMut(f64)) -> io::Result<()> {
    let mut mix = Stream::open(&j.mix, 2)?;
    let mut tapes = vs.iter().map(|v| Ok((v, Stream::open(&v.file, 1)?, Denoise::new(amp(-20.0), 0.3)))).collect::<io::Result<Vec<_>>>()?;
    let mut out = Writer::new(j)?;
    let (mut alone, win) = (Denoise::new(amp(-12.0), 0.0), window());
    let (mut x, mut v, mut done) = (vec![Complex::default(); SIZE], vec![Complex::default(); SIZE], vec![Complex::default(); SIZE]);
    let (mut m, mut w, mut sum, mut g) = (vec![0.0; BINS], vec![0.0; BINS], vec![0.0; BINS], vec![0.0; BINS]);
    let mut voices = vec![0.0; SIZE];
    // The lowest notes of a microphone are bumps and traffic.
    let fade: Vec<f64> = (0..BINS).map(|i| ((i as f64 * RATE as f64 / SIZE as f64 - 60.0) / 40.0).clamp(0.0, 1.0)).collect();
    let n = p.level.len();
    for k in 0..n {
        if k % SECOND == 0 {
            said(k as f64 / n as f64);
        }
        voices.fill(0.0);
        sum.fill(0.0);
        for (a, tape, den) in &mut tapes {
            tape.frame((k * HOP) as isize - a.lag[k], &win, &mut v)?;
            transform(&mut v);
            for b in 0..BINS {
                w[b] = v[b].power();
                if a.on[k] {
                    sum[b] += w[b] * a.gain * a.gain;
                }
            }
            den.gains(&w, at(&a.noise, k), &mut g);
            if a.open[k] == 0.0 {
                continue;
            }
            // The inverse is the same transform of the conjugate.
            for b in 0..BINS {
                let c = times(v[b], g[b] * fade[b]);
                v[b] = conj(c);
                if b > 0 && b < SIZE / 2 {
                    v[SIZE - b] = c;
                }
            }
            transform(&mut v);
            let l = amp(a.level[k]) * a.open[k] / SIZE as f64;
            voices.iter_mut().zip(&v).zip(&win).for_each(|((s, v), w)| *s += v.re * w * l);
        }
        mix.frame((k * HOP) as isize, &win, &mut x)?;
        transform(&mut x);
        m.iter_mut().enumerate().for_each(|(b, m)| *m = both(&x, b));
        if vs.is_empty() {
            alone.gains(&m, at(&p.noise, k), &mut g);
            g.iter_mut().for_each(|g| *g = 1.0 - p.talk[k] * (1.0 - *g)); // the music is left as it is
        } else {
            g.iter_mut().zip(&m).zip(&sum).for_each(|((g, m), sum)| *g = remains(*m, *sum).sqrt());
        }
        for (b, g) in g.iter().enumerate() {
            x[b] = times(x[b], *g);
            if b > 0 && b < SIZE / 2 {
                x[SIZE - b] = times(x[SIZE - b], *g);
            }
        }
        x.iter_mut().for_each(|c| *c = conj(*c));
        transform(&mut x);
        let l = amp(p.level[k]) / SIZE as f64;
        for (((d, x), w), voice) in done.iter_mut().zip(&x).zip(&win).zip(&voices) {
            d.re += x.re * w * l + voice;
            d.im += -x.im * w * l + voice;
        }
        done[..HOP].iter().for_each(|c| out.put(c.re, c.im));
        done.copy_within(HOP.., 0);
        done[HOP..].fill(Complex::default());
    }
    out.close()
}
