//! How the volume goes from a value to another.

use crate::{Frame, RATE};
use std::f64::consts::PI;

#[derive(Clone, Copy, Debug, PartialEq)]
pub enum Shape {
    Linear,
    Sine,
    /// Slow at the start: music that rises under a voice.
    Exponential,
    /// Under many words: it stays low, and rises with the last ones.
    Under,
}

/// How loud the music stays under a long voice.
const LOW: f64 = 0.2;

impl Shape {
    fn at(self, x: f64) -> f64 {
        match self {
            Shape::Linear => x,
            Shape::Sine => (1.0 + ((x - 0.5) * PI).sin()) / 2.0,
            Shape::Exponential => ((3.0 * x - 1.0).exp() - (-1f64).exp()) / (2f64.exp() - (-1f64).exp()),
            Shape::Under => x, // see `gain`: it depends on how long it is
        }
    }
}

/// A fade that has begun, or is about to.
#[derive(Clone, Copy, Debug)]
pub struct Fade {
    shape: Shape,
    rising: bool,
    wait: usize, // before it begins
    long: usize,
    done: usize,
}

impl Fade {
    pub fn rise(shape: Shape, long: usize) -> Fade {
        Fade { shape, rising: true, wait: 0, long, done: 0 }
    }

    /// Goes down over the last part of a piece `left` long.
    pub fn fall(shape: Shape, long: usize, left: usize) -> Fade {
        let long = long.min(left);
        Fade { shape, rising: false, wait: left - long, long, done: 0 }
    }

    pub fn over(&self) -> bool {
        self.done >= self.wait + self.long
    }

    fn gain(&self, i: usize) -> f32 {
        if self.shape == Shape::Under {
            let part = |from: f64, long: f64| ((i as f64 / RATE as f64 - from) / long).clamp(0.0, 1.0);
            let words = self.long as f64 / RATE as f64;
            return (LOW * Shape::Sine.at(part(0.0, 0.5)) + (1.0 - LOW) * Shape::Exponential.at(part(words - 1.5, 1.5))) as f32;
        }
        let x = if i < self.wait {
            0.0
        } else if i >= self.wait + self.long {
            1.0
        } else {
            (i - self.wait) as f64 / self.long as f64
        };
        (if self.rising { self.shape.at(x) } else { self.shape.at(1.0 - x) }) as f32
    }

    /// Changes the volume of the next samples.
    pub fn apply(&mut self, sound: &mut [Frame]) {
        if self.over() {
            if !self.rising {
                sound.fill([0.0; 2]);
            }
            return;
        }
        for (i, f) in sound.iter_mut().enumerate() {
            let g = self.gain(self.done + i);
            f[0] *= g;
            f[1] *= g;
        }
        self.done += sound.len();
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn shapes() {
        for s in [Shape::Linear, Shape::Sine, Shape::Exponential] {
            assert!(s.at(0.0).abs() < 1e-9 && (s.at(1.0) - 1.0).abs() < 1e-9, "{s:?}");
            assert!((1..100).all(|i| s.at(i as f64 / 100.0) > s.at((i - 1) as f64 / 100.0)), "{s:?} always rises");
        }
        assert!(Shape::Exponential.at(0.5) < 0.2, "slow at the start");
    }

    #[test]
    fn falls_over_the_last_part() {
        let mut f = Fade::fall(Shape::Linear, 100, 300);
        let mut s = vec![[1.0f32; 2]; 400];
        let (a, b) = s.split_at_mut(130); // the pieces make no difference
        f.apply(a);
        f.apply(b);
        assert_eq!(s[200][0], 1.0);
        assert!((s[250][0] - 0.5).abs() < 1e-6 && s[299][0] > 0.0 && s[300][0] == 0.0 && f.over());
    }
}
