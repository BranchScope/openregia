//! The icon of the app, out of the picture of the station. Android cuts it in the shape that each phone likes: what matters stays in
//! the middle.

use crate::{Result, told};
use image::{DynamicImage, ImageFormat, Rgba, RgbaImage, imageops};
use std::io::Cursor;

/// Pictures in PNG.
pub struct Icons {
    /// What is behind and what is in front, 432 × 432: a phone shows 288 of them.
    pub back: Vec<u8>,
    pub front: Vec<u8>,
    /// For older phones, 192 × 192.
    pub whole: Vec<u8>,
    /// For the stores and the iPhone, 1024 × 1024, without anything to see through.
    pub big: Vec<u8>,
}

const SIDE: u32 = 432;
const SEEN: u32 = 288;

fn color(s: &str) -> Rgba<u8> {
    let n = u32::from_str_radix(s.trim_start_matches('#'), 16).ok().filter(|_| s.len() == 7).unwrap_or(0x00e4_572e);
    Rgba([(n >> 16) as u8, (n >> 8) as u8, n as u8, 255])
}

fn png(p: &RgbaImage, plain: bool) -> Result<Vec<u8>> {
    let mut b = Cursor::new(vec![]);
    let p = DynamicImage::ImageRgba8(p.clone());
    if plain { DynamicImage::ImageRgb8(p.to_rgb8()).write_to(&mut b, ImageFormat::Png) } else { p.write_to(&mut b, ImageFormat::Png) }.map_err(told)?;
    Ok(b.into_inner())
}

/// From the picture of the station and its color. Without a picture: a note on the color.
pub fn icons(picture: &[u8], accent: &str) -> Result<Icons> {
    let p = if picture.is_empty() { note() } else { image::load_from_memory(picture).map_err(told)?.to_rgba8() };
    let (w, h) = p.dimensions();
    let edge = [(0, 0), (w - 1, 0), (0, h - 1), (w - 1, h - 1)].map(|(x, y)| *p.get_pixel(x, y));
    // A picture that fills its square goes up to the edge, and its own color continues behind it.
    let full = w == h && edge.iter().all(|c| c[3] == 255);
    let back = if full { Rgba([0, 1, 2, 3].map(|i| (edge.iter().map(|c| c[i] as u32).sum::<u32>() / 4) as u8)) } else { color(accent) };
    let at = |side: u32, seen: u32| {
        let most = if full { seen } else { seen * 2 / 3 };
        let k = (most as f32 / w as f32).min(most as f32 / h as f32);
        let small = imageops::resize(&p, ((w as f32 * k) as u32).max(1), ((h as f32 * k) as u32).max(1), imageops::FilterType::Lanczos3);
        let mut out = RgbaImage::new(side, side);
        imageops::overlay(&mut out, &small, ((side - small.width()) / 2) as i64, ((side - small.height()) / 2) as i64);
        out
    };
    let on = |side: u32| {
        let mut out = RgbaImage::from_pixel(side, side, back);
        imageops::overlay(&mut out, &at(side, side), 0, 0);
        out
    };
    Ok(Icons { back: png(&RgbaImage::from_pixel(SIDE, SIDE, back), true)?, front: png(&at(SIDE, SEEN), false)?, whole: png(&on(192), true)?, big: png(&on(1024), true)? })
}

/// A white note.
fn note() -> RgbaImage {
    let inside = |x: f32, y: f32| {
        let stem = (0.55..0.65).contains(&x) && (0.1..0.75).contains(&y);
        let flag = (0.55..0.85).contains(&x) && (0.1..0.27).contains(&y);
        stem || flag || (x - 0.45).powi(2) + (y - 0.75).powi(2) < 0.2f32.powi(2)
    };
    RgbaImage::from_fn(600, 600, |x, y| {
        let n = (0..4).filter(|i| inside((x as f32 + (i % 2) as f32 * 0.5) / 600.0, (y as f32 + (i / 2) as f32 * 0.5) / 600.0)).count();
        Rgba([255, 255, 255, (n * 255 / 4) as u8])
    })
}
