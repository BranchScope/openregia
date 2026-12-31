//! Where every piece of the video goes. A picture is laid out on 1280 x 720 points, or 720 x 1280 when it stands up, and there is
//! one arrangement for the tracks without lyrics and one for those that have them.

use crate::area::{Area, Canvas, DARK, LIGHT, Rgb, area, blend};
use crate::look::{Card, Look, Size};
use crate::scene::{Scene, clock};
use crate::text::{Face, Weight, fit_box};
use crate::{BANDS, quality};
use base::Piece;
use std::collections::BTreeMap;

pub const ARRANGEMENTS: [&str; 4] = ["wide", "tall", "wide_lyrics", "tall_lyrics"];

/// The things that can be in the picture, in the order in which they are drawn.
const PIECES: [&str; 11] = ["cover", "logo", "station", "tagline", "address", "song", "progress", "next", "lyrics", "bars", "note"];

pub fn arrangement(size: Size, sing: bool) -> &'static str {
    ARRANGEMENTS[size.tall() as usize + 2 * sing as usize]
}

/// The arrangement of a station that did not choose its own: the editor begins from here.
pub fn usual(name: &str) -> Vec<Piece> {
    let p = |id: &str, [x, y, w, h, size]: [i32; 5], align: &str| {
        let [x, y, w, h, size] = [x, y, w, h, size].map(f64::from);
        Piece { id: id.into(), x, y, w, h, size, align: align.into(), text: String::new() }
    };
    match name {
        "wide" => vec![
            p("cover", [64, 128, 392, 392, 0], ""),
            p("station", [64, 36, 740, 46, 32], ""),
            p("address", [826, 44, 390, 34, 22], "right"),
            p("song", [504, 122, 712, 310, 72], ""),
            p("progress", [504, 458, 712, 36, 22], ""),
            p("next", [504, 500, 712, 34, 22], ""),
            p("bars", [0, 590, 1280, 130, 0], ""),
        ],
        "tall" => vec![
            p("cover", [64, 184, 592, 592, 0], ""),
            p("station", [64, 94, 592, 46, 32], ""),
            p("tagline", [64, 138, 592, 34, 22], ""),
            p("song", [64, 798, 592, 200, 54], ""),
            p("progress", [64, 1004, 592, 36, 22], ""),
            p("next", [64, 1046, 592, 34, 22], ""),
            p("bars", [0, 1116, 720, 164, 0], ""),
        ],
        "wide_lyrics" => vec![
            p("cover", [64, 112, 200, 200, 0], ""),
            p("station", [64, 36, 740, 46, 32], ""),
            p("address", [826, 44, 390, 34, 22], "right"),
            p("song", [64, 330, 380, 170, 36], ""),
            p("progress", [64, 510, 380, 36, 22], ""),
            p("next", [64, 550, 380, 34, 22], ""),
            p("lyrics", [500, 112, 716, 452, 44], ""),
            p("bars", [0, 590, 1280, 130, 0], ""),
        ],
        "tall_lyrics" => vec![
            p("cover", [64, 184, 236, 236, 0], ""),
            p("station", [64, 94, 592, 46, 32], ""),
            p("tagline", [64, 138, 592, 34, 22], ""),
            p("song", [324, 178, 332, 170, 36], ""),
            p("progress", [324, 354, 332, 36, 22], ""),
            p("next", [324, 394, 332, 34, 22], ""),
            p("lyrics", [64, 460, 592, 612, 48], ""),
            p("bars", [0, 1116, 720, 164, 0], ""),
        ],
        _ => vec![],
    }
}

/// Keeps what makes sense of the arrangements that arrive from outside.
pub fn clean(mut all: BTreeMap<String, Vec<Piece>>) -> BTreeMap<String, Vec<Piece>> {
    let mut out = BTreeMap::new();
    for name in ARRANGEMENTS {
        let (w, h) = if name.starts_with("tall") { (720.0, 1280.0) } else { (1280.0, 720.0) };
        let mut list: Vec<Piece> = vec![];
        for mut p in all.remove(name).unwrap_or_default() {
            if !PIECES.contains(&&*p.id) || list.iter().any(|x| x.id == p.id) {
                continue;
            }
            let near = |v: f64, lo: f64, hi: f64| if v.is_nan() { lo } else { v.clamp(lo, hi).round() };
            let least = if p.id == "progress" { 260.0 } else { 40.0 }; // two times and a line between them
            (p.w, p.h) = (near(p.w, least, w), near(p.h, 20.0, h));
            (p.x, p.y) = (near(p.x, 0.0, w - p.w), near(p.y, 0.0, h - p.h));
            if p.size != 0.0 {
                p.size = near(p.size, 14.0, 200.0);
            }
            if p.align != "center" && p.align != "right" {
                p.align.clear();
            }
            p.text = if p.id == "note" { p.text.chars().take(200).collect() } else { String::new() };
            list.push(p);
        }
        if !list.is_empty() && list != usual(name) {
            out.insert(name.into(), list);
        }
    }
    out
}

/// Whether a text is written over the cover, or most of it is.
fn on_cover(p: &Piece, list: &[Piece]) -> bool {
    if matches!(&*p.id, "cover" | "logo" | "bars" | "lyrics") {
        return false;
    }
    list.iter().find(|c| c.id == "cover").is_some_and(|c| {
        let w = (p.x + p.w).min(c.x + c.w) - p.x.max(c.x);
        let h = (p.y + p.h).min(c.y + c.h) - p.y.max(c.y);
        w > 0.0 && h > 0.0 && w * h > p.w * p.h * 0.3
    })
}

/// How the texts of a piece are placed and colored.
struct Place<'a> {
    r: Area,
    align: &'a str,
    size: f64,
    k: f64,
    ink: Rgb,
}

impl Place<'_> {
    /// Where a line of this width begins.
    fn at(&self, w: i32) -> i32 {
        match self.align {
            "center" => self.r.x0 + (self.r.w() - w) / 2,
            "right" => self.r.x1 - w,
            _ => self.r.x0,
        }
    }

    /// Writes a text on as many lines as there is room for.
    fn write(&self, m: &mut Canvas, w: Weight, text: &str, ink: Rgb) {
        let (f, rows) = fit_box(w, text, self.r.w(), self.r.h(), self.size, 14.0 * self.k);
        for (i, x) in rows.iter().enumerate() {
            m.write(&f, x, self.at(f.width(x)), self.r.y0 + (f.size * (0.92 + 1.12 * i as f64)) as i32, ink);
        }
    }
}

impl Scene {
    /// Lays the picture out as the station wants it.
    pub(crate) fn arrange(&mut self, m: &mut Canvas, l: &Look, c: &Card, list: &[Piece], ink: Rgb, soft: Rgb, back: Rgb, clip: bool) {
        let k = self.size.scale();
        let px = |v: f64| (v * k).round() as i32;
        for p in list {
            let r = area(px(p.x), px(p.y), px(p.x + p.w), px(p.y + p.h));
            let (mut ink, mut soft, mut back) = (ink, soft, back);
            if on_cover(p, list) && !(clip && self.size.tall()) {
                m.shade(r.grown(px(12.0))); // it stays readable over any cover
                (ink, soft, back) = (LIGHT, blend(DARK, LIGHT, 0.8), DARK);
            }
            let size = if p.size == 0.0 { 22.0 } else { p.size } * k;
            let at = Place { r, align: &p.align, size, k, ink };
            match &*p.id {
                "cover" => {
                    if clip && self.size.tall() {
                        // The video of the track goes where the cover is.
                        self.clip = quality::across(self.size, (r.y0 + r.y1 - self.size.w * 9 / 16) / 2);
                        continue;
                    }
                    self.art = r;
                    match &c.cover {
                        Some(pic) => m.cover(r, pic),
                        None => m.drawn_cover(r, &l.station, l.accent),
                    }
                }
                "logo" => {
                    if let Some(pic) = &l.logo {
                        m.contain(r, pic, &p.align);
                    }
                }
                "station" => at.write(m, Weight::Bold, &l.station, ink),
                "tagline" => at.write(m, Weight::Medium, &l.tagline, soft),
                "address" => at.write(m, Weight::Medium, &l.address, soft),
                "next" => at.write(m, Weight::Medium, &c.next, soft),
                "note" => at.write(m, Weight::Medium, &p.text, ink),
                "song" => self.song(m, c, &at),
                "progress" if c.length > 0.0 => {
                    let f = Face::medium(size);
                    let whole = clock(c.length);
                    let w = f.width("00:00").max(f.width(&whole));
                    let (line, base) = ((r.y0 + r.y1) / 2, (size * 0.36) as i32);
                    self.track = area(r.x0 + w + px(14.0), line - px(3.0), r.x1 - w - px(14.0), line + px(3.0));
                    if self.track.w() < 4 {
                        self.track = Area::default();
                    }
                    self.time = (r.x0, line + base);
                    m.fill(self.track, blend(back, ink, 0.28));
                    self.line = ink;
                    m.write(&f, &whole, r.x1 - f.width(&whole), line + base, soft);
                    let half = (size * 0.8) as i32;
                    self.patch = self.stage.even(area(r.x0 - 2, line - half, r.x0 + w + px(8.0), line + half));
                    self.small = Some(f);
                }
                "bars" if l.bars => {
                    self.bars = self.stage.even(r);
                    self.count = ((p.w / 20.0) as usize).clamp(8, BANDS);
                }
                "lyrics" if !c.lyrics.is_empty() && !clip => (self.words, self.letters) = (r, size),
                _ => {}
            }
        }
    }

    /// Writes what is on air, the title and the artist, one below the other.
    fn song(&mut self, m: &mut Canvas, c: &Card, p: &Place) {
        let (r, k) = (p.r, p.k);
        let (label, artist) = (Face::medium((p.size / 3.0).max(20.0 * k)), Face::medium((p.size * 0.45).max(20.0 * k)));
        let (mut y, mut room) = (r.y0, r.h());
        if !c.label.is_empty() {
            let gap = sign_gap(&label);
            let text = label.cut(&c.label, r.w() - gap);
            y += label.size as i32;
            self.sign(m, &label, &text, p.at(label.width(&text) + gap), y);
            y += (label.size * 0.6) as i32;
        }
        if !c.artist.is_empty() {
            room -= (artist.size * 1.45) as i32;
        }
        let (f, rows) = fit_box(Weight::Bold, &c.title, r.w(), room - (y - r.y0), p.size, 20.0 * k);
        for x in rows {
            y += (f.size * 1.08) as i32;
            m.write(&f, &x, p.at(f.width(&x)), y, p.ink);
        }
        if !c.artist.is_empty() {
            let text = artist.cut(&c.artist, r.w());
            m.write(&artist, &text, p.at(artist.width(&text)), y + (artist.size * 1.4) as i32, p.ink);
        }
    }

    /// Writes who is on air on the line y, in red, and gets ready to make it blink. The dot grows with the light.
    fn sign(&mut self, m: &Canvas, f: &Face, text: &str, x: i32, y: i32) {
        const STEPS: usize = 12;
        let (r, gap) = (f.size * 0.3125, sign_gap(f));
        let [left, up, down] = [0.2, 1.05, 0.4].map(|v| (f.size * v) as i32);
        self.light.clear();
        self.light_at = self.stage.even(area(x - left, y - up, x + gap + f.width(text) + 2, y + down));
        if self.light_at.empty() {
            return;
        }
        let (ox, oy) = (self.light_at.x0, self.light_at.y0);
        let back = m.part(self.light_at);
        let red = red_on(back.at(back.w / 2, 0));
        for i in 0..STEPS {
            let k = i as f64 / (STEPS - 1) as f64;
            let mut p = back.clone();
            p.dot(x - ox + r as i32, y - oy - (f.size * 0.33) as i32, r * (1.35 - 0.6 * k), red);
            p.write(f, text, x - ox + gap, y - oy, red);
            for (d, b) in p.dots.iter_mut().zip(&back.dots) {
                *d = blend(*d, *b, 0.7 * k);
            }
            let mut o = crate::frame::Frame::new(p.w, p.h);
            o.set(&p, p.area());
            self.light.push(o);
        }
    }
}

/// The room of the dot before the words.
fn sign_gap(f: &Face) -> i32 {
    (f.size * 1.08) as i32
}

/// Reds for the light. The devices that draw the video by themselves use the same: frontend/src/public/color.ts.
const REDS: [Rgb; 7] =
    [[0xe3, 0x17, 0x0a], [0xff, 0x3b, 0x2f], [0xc0, 0x10, 0x06], [0xff, 0x6a, 0x5e], [0x9c, 0x0a, 0x03], [0xff, 0x8f, 0x86], [0x7d, 0x08, 0x03]];

/// The first one that can be told from what is behind it.
fn red_on(back: Rgb) -> Rgb {
    let far = |c: &Rgb| {
        let (a, b) = (crate::area::luminance(*c), crate::area::luminance(back));
        (a.max(b) + 0.05) / (a.min(b) + 0.05)
    };
    REDS.iter().find(|c| far(c) >= 2.3).or_else(|| REDS.iter().max_by(|a, b| far(a).total_cmp(&far(b)))).copied().unwrap()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn cleans() {
        let p = |id: &str, x, y, w, h| Piece { id: id.into(), x, y, w, h, ..Default::default() };
        let mut song = p("song", f64::NAN, 0.0, 1e9, 200.0);
        (song.size, song.align, song.text) = (9000.0, "left".into(), "x".into());
        let got = clean(BTreeMap::from([
            ("wide".into(), vec![p("cover", -50.0, 9999.0, 100.0, 100.0), p("cover", 0.0, 0.0, 50.0, 50.0), p("virus", 0.0, 0.0, 50.0, 50.0), song]),
            ("tall".into(), usual("tall")),
            ("square".into(), vec![p("cover", 0.0, 0.0, 100.0, 100.0)]),
        ]));
        let mut song = p("song", 0.0, 0.0, 1280.0, 200.0);
        song.size = 200.0;
        assert_eq!(got, BTreeMap::from([("wide".into(), vec![p("cover", 0.0, 620.0, 100.0, 100.0), song])]));
    }
}
