//! Pictures in the format that encoders want: full brightness, color at a quarter of the resolution (BT.709, limited range).

use crate::area::{Area, Canvas, Rgb, area};

#[derive(Clone)]
pub struct Frame {
    pub w: i32,
    pub h: i32,
    /// Brightness, then the two colors.
    pub pix: Vec<u8>,
}

pub fn to_yuv([r, g, b]: [i32; 3]) -> [u8; 3] {
    [
        ((11966 * r + 40254 * g + 4064 * b + (16 << 16) + 32768) >> 16) as u8,
        ((-6596 * r - 22189 * g + 28784 * b + (128 << 16) + 32768) >> 16) as u8,
        ((28784 * r - 26145 * g - 2639 * b + (128 << 16) + 32768) >> 16) as u8,
    ]
}

/// Compresses a picture: three bytes for each point.
pub fn jpeg(rgb: &[u8], w: u32, h: u32, quality: u8) -> Vec<u8> {
    let mut out = vec![];
    let how = image::codecs::jpeg::JpegEncoder::new_with_quality(&mut out, quality);
    // It can fail only while writing, and there is always memory.
    let _ = image::ImageEncoder::write_image(how, rgb, w, h, image::ExtendedColorType::Rgb8);
    out
}

impl Frame {
    pub fn new(w: i32, h: i32) -> Frame {
        let n = (w * h) as usize;
        let mut pix = vec![16; n * 3 / 2];
        pix[n..].fill(128);
        Frame { w, h, pix }
    }

    pub fn area(&self) -> Area {
        area(0, 0, self.w, self.h)
    }

    /// The three planes, each with its width.
    pub fn planes(&self) -> [(&[u8], usize); 3] {
        let (y, c) = self.pix.split_at((self.w * self.h) as usize);
        let (u, v) = c.split_at(c.len() / 2);
        let w = self.w as usize;
        [(y, w), (u, w / 2), (v, w / 2)]
    }

    pub fn planes_mut(&mut self) -> [(&mut [u8], usize); 3] {
        let w = self.w as usize;
        let (y, c) = self.pix.split_at_mut((self.w * self.h) as usize);
        let (u, v) = c.split_at_mut(c.len() / 2);
        [(y, w), (u, w / 2), (v, w / 2)]
    }

    /// Widens an area to even coordinates, and keeps it inside the picture.
    pub fn even(&self, r: Area) -> Area {
        area(r.x0 & !1, r.y0 & !1, (r.x1 + 1) & !1, (r.y1 + 1) & !1).meet(self.area())
    }

    /// Copies an area of a drawing that has the same coordinates.
    pub fn set(&mut self, m: &Canvas, r: Area) {
        self.set_at(m, r, (0, 0));
    }

    /// The same, when the drawing begins at a point of the picture.
    pub fn set_at(&mut self, m: &Canvas, r: Area, (ox, oy): (i32, i32)) {
        let r = self.even(r).meet(area(ox, oy, ox + m.w, oy + m.h));
        if r.empty() {
            return;
        }
        let [(luma, w), (us, half), (vs, _)] = self.planes_mut();
        let at = r.x0 as usize;
        for y in (r.y0..r.y1 - 1).step_by(2) {
            let above = m.row(y - oy, r.x0 - ox, r.x1 - ox);
            let below = m.row(y + 1 - oy, r.x0 - ox, r.x1 - ox);
            for (dy, row) in [above, below].into_iter().enumerate() {
                let to = &mut luma[(y as usize + dy) * w + at..][..row.len()];
                for (to, p) in to.iter_mut().zip(row) {
                    let [r, g, b] = p.map(|v| v as u32);
                    *to = ((11966 * r + 40254 * g + 4064 * b + (16 << 16) + 32768) >> 16) as u8;
                }
            }
            let i = y as usize / 2 * half + at / 2;
            for (x, (a, b)) in above.chunks_exact(2).zip(below.chunks_exact(2)).enumerate() {
                let sum = std::array::from_fn(|c| (a[0][c] as i32 + a[1][c] as i32 + b[0][c] as i32 + b[1][c] as i32) / 4);
                let [_, u, v] = to_yuv(sum);
                (us[i + x], vs[i + x]) = (u, v);
            }
        }
    }

    /// The picture in colors that anything can show.
    pub fn rgb(&self) -> Vec<u8> {
        let [(luma, w), (us, half), (vs, _)] = self.planes();
        let mut out = Vec::with_capacity(luma.len() * 3);
        for (y, row) in luma.chunks_exact(w).enumerate() {
            for (x, l) in row.iter().enumerate() {
                let i = y / 2 * half + x / 2;
                let (l, u, v) = ((*l as i32 - 16) * 76309, us[i] as i32 - 128, vs[i] as i32 - 128);
                out.extend([l + 117489 * v, l - 13975 * u - 34925 * v, l + 138438 * u].map(|c| ((c + 32768) >> 16).clamp(0, 255) as u8));
            }
        }
        out
    }

    pub fn jpeg(&self, quality: u8) -> Vec<u8> {
        jpeg(&self.rgb(), self.w as u32, self.h as u32, quality)
    }

    /// Takes an area from a frame of the same size.
    pub fn copy_from(&mut self, o: &Frame, r: Area) {
        let r = self.even(r);
        if r == self.area() {
            self.pix.copy_from_slice(&o.pix);
        } else {
            self.paste(o, r, (r.x0, r.y0));
        }
    }

    /// Copies a frame, or the part of it that fits, into an area. It is read from that point on.
    pub fn paste(&mut self, o: &Frame, r: Area, from: (i32, i32)) {
        let r = self.even(r);
        let (n, rows) = (r.w().min(o.w - from.0), r.h().min(o.h - from.1));
        if n <= 0 || rows <= 0 {
            return;
        }
        for (i, ((to, tw), (src, sw))) in self.planes_mut().into_iter().zip(o.planes()).enumerate() {
            let k = 1 + (i > 0) as usize;
            let [n, rows, x, y, fx, fy] = [n, rows, r.x0, r.y0, from.0, from.1].map(|v| v as usize / k);
            for l in 0..rows {
                to[(y + l) * tw + x..][..n].copy_from_slice(&src[(fy + l) * sw + fx..][..n]);
            }
        }
    }

    pub fn fill(&mut self, r: Area, c: Rgb) {
        let r = self.even(r);
        let color = to_yuv(c.map(i32::from));
        for (i, (to, w)) in self.planes_mut().into_iter().enumerate() {
            let k = 1 + (i > 0) as i32;
            for y in r.y0 / k..r.y1 / k {
                to[y as usize * w + (r.x0 / k) as usize..y as usize * w + (r.x1 / k) as usize].fill(color[i]);
            }
        }
    }

    /// Blends two frames: k goes from 0 (all a) to 256 (all b).
    pub fn mix(&mut self, a: &Frame, b: &Frame, k: u16) {
        for ((to, a), b) in self.pix.iter_mut().zip(&a.pix).zip(&b.pix) {
            *to = ((*a as u16 * (256 - k) + *b as u16 * k) >> 8) as u8;
        }
    }

    /// Back to a normal picture, for previews.
    pub fn image(&self) -> image::RgbImage {
        let [(ys, w), (us, half), (vs, _)] = self.planes();
        image::RgbImage::from_fn(self.w as u32, self.h as u32, |x, y| {
            let (x, y) = (x as usize, y as usize);
            let i = y / 2 * half + x / 2;
            let (l, u, v) = ((ys[y * w + x] as i32 - 16) * 76309 + 32768, us[i] as i32 - 128, vs[i] as i32 - 128);
            image::Rgb([l + 117489 * v, l - 13975 * u - 34925 * v, l + 138438 * u].map(|v| (v >> 16).clamp(0, 255) as u8))
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn colors() {
        for (c, want) in [([0; 3], [16, 128, 128]), ([255; 3], [235, 128, 128]), ([255, 0, 0], [63, 102, 240]), ([0, 0, 255], [32, 240, 118])] {
            let got = to_yuv(c);
            assert!(got.iter().zip(want).all(|(a, b)| (*a as i32 - b).abs() <= 1), "{c:?}: {got:?}");
        }
    }
}
