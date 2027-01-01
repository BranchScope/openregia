//! The picture of a station for other platforms, which often cut it round.

use crate::area::{Canvas, LIGHT, Rgb, area, initials, ink_on};
use crate::text::Face;
use image::{RgbImage, RgbaImage};

/// The logo on a color that lets it be seen or, without a logo, the initials of the name.
pub fn icon(name: &str, accent: Rgb, logo: Option<&RgbaImage>, w: i32, h: i32) -> RgbImage {
    let (mut c, short) = (Canvas::new(w, h), w.min(h));
    match logo.filter(|l| !l.is_empty()) {
        Some(l) => {
            let side = short * 7 / 10; // what a circle doesn't cut
            let (x, y) = ((w - side) / 2, (h - side) / 2);
            c.fill(c.area(), ink_on(average(l)));
            c.contain(area(x, y, x + side, y + side), l, "center");
        }
        None => {
            c.fill(c.area(), accent);
            let size = short as f64 * 0.42;
            let (f, s) = (Face::bold(size), initials(name));
            c.write(&f, &s, (w - f.width(&s)) / 2, h / 2 + (size * 0.36) as i32, ink_on(accent));
        }
    }
    c.image()
}

/// The color of a picture seen from far away, without what is transparent.
fn average(m: &RgbaImage) -> Rgb {
    let step = (m.width().max(m.height()) / 64).max(1) as usize;
    let mut sum = [0u64; 4];
    for y in (0..m.height()).step_by(step) {
        for x in (0..m.width()).step_by(step) {
            let [r, g, b, a] = m.get_pixel(x, y).0.map(u64::from);
            for (s, v) in sum.iter_mut().zip([r * a, g * a, b * a, a]) {
                *s += v;
            }
        }
    }
    match sum {
        [.., 0] => LIGHT,
        [r, g, b, a] => [r, g, b].map(|v| (v / a) as u8),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::area::DARK;
    use image::Rgba;

    /// A white logo needs something dark behind, a dark one something light, and what is transparent does not count.
    #[test]
    fn logo_that_can_be_seen() {
        for (ink, back) in [([250, 250, 250, 255], DARK), ([10, 10, 30, 255], LIGHT)] {
            let l = RgbaImage::from_fn(300, 100, |x, _| Rgba(if x < 150 { ink } else { [128, 128, 128, 0] }));
            let m = icon("Radio Example", [228, 87, 46], Some(&l), 512, 512);
            assert_eq!(m.get_pixel(2, 2).0, back);
            assert_eq!(m.get_pixel(120, 256).0[..], ink[..3]);
        }
    }

    #[test]
    fn letters_without_a_logo() {
        let m = icon("Radio Example", [228, 87, 46], None, 1024, 640);
        assert_eq!((m.width(), m.height(), m.get_pixel(0, 0).0), (1024, 640, [228, 87, 46]));
        let dots = m.pixels().filter(|p| p.0 == ink_on([228, 87, 46])).count();
        assert!(dots > 5000, "{dots}");
    }
}
