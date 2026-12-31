//! Everybody who is filmed arrives in one picture, one next to the other. It can take the place of the whole video, or each face
//! can be cut out of it and put where the host wants, with the rest of the video around it.

use crate::area::{Area, area};
use crate::frame::Frame;
use crate::look::Size;
use crate::scene::Scene;
use serde::{Deserialize, Serialize};

/// An area as x, y, width and height, each from 0 to 1.
pub type Part = [f64; 4];

/// Takes a face from the picture of the camera and puts it in the video.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Cut {
    pub src: Part,
    /// In the horizontal video.
    pub wide: Part,
    /// And in the vertical one.
    pub tall: Part,
}

/// Where the faces go.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
pub enum Spot {
    /// In place of the cover: the places are parts of it.
    #[serde(rename = "cover")]
    Cover,
    /// Where the host put them: the places are parts of the video.
    #[serde(rename = "free")]
    Placed,
    /// The camera takes the whole video, or goes across a vertical one: there is nothing to cut.
    #[default]
    #[serde(rename = "", other)]
    Large,
}

/// Shows the camera, or hides it, from a moment on.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Turn {
    pub at: f64,
    pub on: bool,
    #[serde(skip_serializing_if = "large")]
    pub spot: Spot,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub cuts: Vec<Cut>,
    /// The picture as it comes, without writing who is on air over it.
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    pub bare: bool,
}

fn large(s: &Spot) -> bool {
    *s == Spot::Large
}

const CUTS: usize = 8;

fn good(p: &Part) -> bool {
    p.iter().all(|v| (0.0..=1.0).contains(v)) && p[2] >= 0.02 && p[3] >= 0.02 && p[0] + p[2] < 1.001 && p[1] + p[3] < 1.001
}

fn part(p: &Part, a: Area) -> Area {
    let x = |v: f64| a.x0 + (v * a.w() as f64).round() as i32;
    let y = |v: f64| a.y0 + (v * a.h() as f64).round() as i32;
    area(x(p[0]), y(p[1]), x(p[0] + p[2]), y(p[1] + p[3]))
}

impl Turn {
    /// Takes away what makes no sense: this comes from the browser of the host.
    pub fn clean(mut self) -> Turn {
        if self.spot != Spot::Large {
            self.cuts.truncate(CUTS);
            self.cuts.retain(|c| good(&c.src) && good(&c.wide) && good(&c.tall));
        }
        if self.spot == Spot::Large || self.cuts.is_empty() {
            (self.spot, self.cuts) = (Spot::Large, vec![]);
        }
        self
    }
}

/// A face in the picture of one scene.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Placed {
    pub from: Area,
    pub to: Area,
}

/// Where who should be on the cover goes when there is no cover. The same as in frontend/src/lib/places.ts.
fn corner(s: Size) -> Area {
    let (w, x, y) = if s.tall() { (s.w * 2 / 5, s.w / 18, s.h / 6) } else { (s.h * 2 / 5, s.w / 25, s.h / 14) };
    area(s.w - x - w, s.h - y - w, s.w - x, s.h - y)
}

impl Scene {
    /// Works out where the faces go. The size is that of the picture they come from.
    pub(crate) fn places(&self, t: &Turn, w: i32, h: i32) -> Vec<Placed> {
        let all = match t.spot {
            Spot::Large => return vec![],
            Spot::Placed => self.stage.area(),
            Spot::Cover if self.art.empty() => corner(self.size),
            Spot::Cover => self.art,
        };
        let mut out = vec![];
        for c in &t.cuts {
            let to = self.stage.even(part(if self.size.tall() { &c.tall } else { &c.wide }, all));
            if to.empty() {
                continue;
            }
            let mut from = part(&c.src, area(0, 0, w, h));
            // The same proportions: what is left over is cut away.
            let (width, height) = (from.h() * to.w() / to.h(), from.w() * to.h() / to.w());
            if width < from.w() - 2 {
                from.x0 += (from.w() - width) / 2;
                from.x1 = from.x0 + width;
            } else if height < from.h() - 2 {
                from.y0 += (from.h() - height) / 2;
                from.y1 = from.y0 + height;
            }
            let from = area(from.x0 & !1, from.y0 & !1, from.x1 & !1, from.y1 & !1);
            if from.w() >= 4 && from.h() >= 4 {
                out.push(Placed { from, to });
            }
        }
        out
    }
}

/// Resizes a part of a picture into a part of another one. What it has to know is worked out once.
pub struct Scaler {
    pub place: Placed,
    /// Across and down, for the brightness and for the colors.
    taps: [[Vec<Taps>; 2]; 2],
    row: Vec<u32>,
}

/// The points that make one, and how much each of them counts, out of 16384.
struct Taps {
    from: usize,
    w: Vec<u32>,
}

/// Makes n points out of m: each one looks at all those it covers, so nothing flickers when a face gets smaller.
fn taps(m: i32, n: i32) -> Vec<Taps> {
    let k = m as f64 / n as f64;
    let wide = k.max(1.0);
    let one = |i: i32| {
        let mid = (i as f64 + 0.5) * k - 0.5;
        let (from, to) = (((mid - wide).ceil() as i32).max(0), ((mid + wide).floor() as i32).min(m - 1));
        let w: Vec<f64> = (from..=to).map(|x| (1.0 - (x as f64 - mid).abs() / wide).max(0.0)).collect();
        let sum: f64 = w.iter().sum();
        let mut w: Vec<u32> = w.iter().map(|v| (v / sum * 16384.0) as u32).collect();
        let left = 16384 - w.iter().sum::<u32>();
        *w.iter_mut().max().unwrap() += left;
        Taps { from: from as usize, w }
    };
    (0..n).map(one).collect()
}

impl Scaler {
    pub fn new(place: Placed) -> Scaler {
        let Placed { from, to } = place;
        let both = |k: i32| [taps(from.w() / k, to.w() / k), taps(from.h() / k, to.h() / k)];
        Scaler { place, taps: [both(1), both(2)], row: vec![0; from.w() as usize] }
    }

    pub fn draw(&mut self, to: &mut Frame, from: &Frame) {
        let (src, dst) = (self.place.from, self.place.to);
        for (i, ((to, tw), (pix, fw))) in to.planes_mut().into_iter().zip(from.planes()).enumerate() {
            let k = 1 + (i > 0) as i32;
            let [sx, sy, dx, dy, n] = [src.x0, src.y0, dst.x0, dst.y0, src.w()].map(|v| (v / k) as usize);
            let [across, down] = &self.taps[(i > 0) as usize];
            let row = &mut self.row[..n];
            for (y, t) in down.iter().enumerate() {
                row.fill(0);
                for (j, w) in t.w.iter().enumerate() {
                    let line = &pix[(sy + t.from + j) * fw + sx..][..n];
                    row.iter_mut().zip(line).for_each(|(r, v)| *r += *v as u32 * w);
                }
                let out = &mut to[(dy + y) * tw + dx..][..across.len()];
                for (o, a) in out.iter_mut().zip(across) {
                    let sum: u32 = row[a.from..][..a.w.len()].iter().zip(&a.w).map(|(p, w)| (p >> 8) * w).sum();
                    *o = ((sum + (1 << 19)) >> 20) as u8;
                }
            }
        }
    }
}
