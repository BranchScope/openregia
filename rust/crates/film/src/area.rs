//! Rectangles, colors, and pictures as they are drawn.

use crate::text::Face;
use image::RgbaImage;
use image::imageops::{FilterType, crop_imm, resize};
use std::sync::Arc;

/// A picture that somebody uploaded.
pub type Picture = Arc<RgbaImage>;

pub type Rgb = [u8; 3];

#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Hash)]
pub struct Area {
    pub x0: i32,
    pub y0: i32,
    pub x1: i32,
    pub y1: i32,
}

pub const fn area(x0: i32, y0: i32, x1: i32, y1: i32) -> Area {
    Area { x0, y0, x1, y1 }
}

impl Area {
    pub fn w(&self) -> i32 {
        self.x1 - self.x0
    }

    pub fn h(&self) -> i32 {
        self.y1 - self.y0
    }

    pub fn empty(&self) -> bool {
        self.x0 >= self.x1 || self.y0 >= self.y1
    }

    pub fn meet(&self, o: Area) -> Area {
        let r = area(self.x0.max(o.x0), self.y0.max(o.y0), self.x1.min(o.x1), self.y1.min(o.y1));
        if r.empty() { Area::default() } else { r }
    }

    /// Wider on every side.
    pub fn grown(&self, n: i32) -> Area {
        area(self.x0 - n, self.y0 - n, self.x1 + n, self.y1 + n)
    }

    pub fn size(&self) -> i64 {
        self.w() as i64 * self.h() as i64
    }
}

/// The letters: dark or light, whichever can be read.
pub const DARK: Rgb = [0x12, 0x18, 0x1b];
pub const LIGHT: Rgb = [255, 255, 255];

pub fn luminance(c: Rgb) -> f64 {
    let f = |v: u8| {
        let x = v as f64 / 255.0;
        if x <= 0.04045 { x / 12.92 } else { ((x + 0.055) / 1.055).powf(2.4) }
    };
    0.2126 * f(c[0]) + 0.7152 * f(c[1]) + 0.0722 * f(c[2])
}

pub fn ink_on(c: Rgb) -> Rgb {
    let l = luminance(c);
    if (l + 0.05) / (luminance(DARK) + 0.05) >= 1.05 / (l + 0.05) { DARK } else { LIGHT }
}

pub fn blend(a: Rgb, b: Rgb, k: f64) -> Rgb {
    std::array::from_fn(|i| (a[i] as f64 * (1.0 - k) + b[i] as f64 * k) as u8)
}

/// "#e4572e", or that one when it is not a color.
pub fn color(s: &str) -> Rgb {
    let n = s.strip_prefix('#').filter(|s| s.len() == 6).and_then(|s| u32::from_str_radix(s, 16).ok()).unwrap_or(0xe4572e);
    [(n >> 16) as u8, (n >> 8) as u8, n as u8]
}

/// Something to draw on. What is outside of it gets lost.
#[derive(Clone)]
pub struct Canvas {
    pub w: i32,
    pub h: i32,
    pub dots: Vec<Rgb>,
}

impl Canvas {
    pub fn new(w: i32, h: i32) -> Canvas {
        Canvas { w, h, dots: vec![[0; 3]; (w.max(0) * h.max(0)) as usize] }
    }

    pub fn area(&self) -> Area {
        area(0, 0, self.w, self.h)
    }

    pub fn at(&self, x: i32, y: i32) -> Rgb {
        if x < 0 || y < 0 || x >= self.w || y >= self.h { [0; 3] } else { self.dots[(y * self.w + x) as usize] }
    }

    pub fn row(&self, y: i32, x0: i32, x1: i32) -> &[Rgb] {
        &self.dots[(y * self.w + x0) as usize..(y * self.w + x1) as usize]
    }

    fn row_mut(&mut self, y: i32, x0: i32, x1: i32) -> &mut [Rgb] {
        &mut self.dots[(y * self.w + x0) as usize..(y * self.w + x1) as usize]
    }

    /// A part of it, on its own.
    pub fn part(&self, r: Area) -> Canvas {
        let r = r.meet(self.area());
        let mut c = Canvas { w: r.w(), h: r.h(), dots: Vec::with_capacity(r.size() as usize) };
        (r.y0..r.y1).for_each(|y| c.dots.extend_from_slice(self.row(y, r.x0, r.x1)));
        c
    }

    pub fn touch(&mut self, x: i32, y: i32, c: Rgb, k: f64) {
        if x >= 0 && y >= 0 && x < self.w && y < self.h {
            let p = &mut self.dots[(y * self.w + x) as usize];
            *p = blend(*p, c, k);
        }
    }

    pub fn fill(&mut self, r: Area, c: Rgb) {
        let r = r.meet(self.area());
        (r.y0..r.y1).for_each(|y| self.row_mut(y, r.x0, r.x1).fill(c));
    }

    /// Darkens an area.
    pub fn shade(&mut self, r: Area) {
        let r = r.meet(self.area());
        for y in r.y0..r.y1 {
            self.row_mut(y, r.x0, r.x1).iter_mut().for_each(|p| *p = p.map(|v| (v as u32 * 2 / 5) as u8));
        }
    }

    /// Draws a picture as large as the area.
    fn stretch(&mut self, r: Area, src: &RgbaImage, from: (u32, u32, u32, u32)) {
        if r.empty() || from.2 == 0 || from.3 == 0 {
            return;
        }
        let part = crop_imm(src, from.0, from.1, from.2, from.3);
        let pic = resize(&*part, r.w() as u32, r.h() as u32, FilterType::CatmullRom);
        let to = r.meet(self.area());
        for y in to.y0..to.y1 {
            for x in to.x0..to.x1 {
                let [red, green, blue, a] = pic.get_pixel((x - r.x0) as u32, (y - r.y0) as u32).0;
                let p = &mut self.dots[(y * self.w + x) as usize];
                *p = if a == 255 { [red, green, blue] } else { blend(*p, [red, green, blue], a as f64 / 255.0) };
            }
        }
    }

    /// Scales a picture until it fills the area, and trims what is left over.
    pub fn cover(&mut self, r: Area, src: &RgbaImage) {
        let (w, h) = (src.width() as f64, src.height() as f64);
        if r.empty() || src.is_empty() {
            return;
        }
        let k = (w / r.w() as f64).min(h / r.h() as f64);
        let (pw, ph) = ((r.w() as f64 * k) as u32, (r.h() as f64 * k) as u32);
        self.stretch(r, src, ((src.width() - pw) / 2, (src.height() - ph) / 2, pw, ph));
    }

    /// Draws a whole picture inside the area, which may have more room than it needs.
    pub fn contain(&mut self, r: Area, src: &RgbaImage, align: &str) {
        let (w, h) = (src.width() as f64, src.height() as f64);
        if r.empty() || src.is_empty() {
            return;
        }
        let k = (r.w() as f64 / w).min(r.h() as f64 / h);
        let (w, h) = ((w * k) as i32, (h * k) as i32);
        let x = r.x0
            + match align {
                "center" => (r.w() - w) / 2,
                "right" => r.w() - w,
                _ => 0,
            };
        let y = r.y0 + (r.h() - h) / 2;
        self.stretch(area(x, y, x + w, y + h), src, (0, 0, src.width(), src.height()));
    }

    /// The cover of what does not have one: waves, and the initials of a name.
    pub fn drawn_cover(&mut self, r: Area, name: &str, accent: Rgb) {
        let back = blend(accent, DARK, 0.82);
        let n = r.w() as f64;
        let to = r.meet(self.area());
        for y in to.y0..to.y1 {
            for x in to.x0..to.x1 {
                let d = ((x - r.x0) as f64).hypot((r.y1 - y) as f64) / n; // from the bottom left corner
                let mut c = back;
                for ring in [0.25, 0.45, 0.65, 0.85] {
                    let e = (d - ring).abs() * n;
                    if e < 0.028 * n {
                        c = blend(back, accent, (0.028 * n - e).min(1.0));
                    }
                }
                self.dots[(y * self.w + x) as usize] = c;
            }
        }
        let f = Face::bold(n * 0.3);
        let s = initials(name);
        self.write(&f, &s, r.x1 - (n * 0.07) as i32 - f.width(&s), r.y0 + (n * 0.32) as i32, LIGHT);
    }

    /// Writes with the baseline at y, and returns the width.
    pub fn write(&mut self, f: &Face, s: &str, x: i32, y: i32, c: Rgb) -> i32 {
        f.dots(s, x, y, |x, y, k| self.touch(x, y, c, k as f64))
    }

    /// A small full circle with smooth edges.
    pub fn dot(&mut self, cx: i32, cy: i32, r: f64, c: Rgb) {
        let n = r as i32 + 1;
        for dy in -n..=n {
            for dx in -n..=n {
                let k = (r + 0.5 - (dx as f64).hypot(dy as f64)).clamp(0.0, 1.0);
                self.touch(cx + dx, cy + dy, c, k);
            }
        }
    }

    pub fn image(&self) -> image::RgbImage {
        image::RgbImage::from_raw(self.w as u32, self.h as u32, self.dots.concat()).unwrap_or_default()
    }
}

/// The letters on the cover of the tracks that do not have one.
pub(crate) fn initials(name: &str) -> String {
    name.split_whitespace().filter_map(|w| w.chars().next()).take(2).flat_map(|c| c.to_uppercase()).collect()
}

/// Reads a picture from a file. Nothing if it cannot be read.
pub fn open(path: &std::path::Path) -> Option<Picture> {
    let r = image::ImageReader::open(path).ok()?.with_guessed_format().ok()?;
    Some(Arc::new(r.decode().ok()?.into_rgba8()))
}
