//! Letters. The font of the interface covers the Latin alphabets; the fonts of the system help with the others: Cyrillic,
//! Greek and Arabic letters, then Chinese and Japanese, then Korean.

use ab_glyph_rasterizer::{Point, Rasterizer, point};
use std::path::PathBuf;
use std::sync::{LazyLock, OnceLock};
use ttf_parser::gpos::{PairAdjustment, PositioningSubtable};
use ttf_parser::{GlyphId, OutlineBuilder, Tag};

type Font = ttf_parser::Face<'static>;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Weight {
    Medium,
    Bold,
}

/// Where the fonts of the system are, when it is not the usual place.
pub static FOLDER: OnceLock<PathBuf> = OnceLock::new();

const HELP: [[&str; 3]; 2] = [
    ["dejavu/DejaVuSans.ttf", "droid/DroidSansFallbackFull.ttf", "nanum/NanumGothic.ttf"],
    ["dejavu/DejaVuSans-Bold.ttf", "droid/DroidSansFallbackFull.ttf", "nanum/NanumGothicBold.ttf"],
];

/// The fonts of the system that the videos need.
pub fn system_fonts() -> Vec<&'static str> {
    let mut l = HELP.concat();
    l.sort();
    l.dedup();
    l
}

/// Where they are.
pub fn folder() -> PathBuf {
    FOLDER.get().cloned().unwrap_or_else(|| "/usr/share/fonts/truetype".into())
}

fn own(w: Weight) -> &'static [Font] {
    static OWN: LazyLock<[Vec<Font>; 2]> = LazyLock::new(|| {
        let read = |l: [&'static [u8]; 2]| l.into_iter().filter_map(|b| Font::parse(b, 0).ok()).collect();
        [
            read([include_bytes!("../fonts/archivo-medium-latin.ttf"), include_bytes!("../fonts/archivo-medium-latin-ext.ttf")]),
            read([include_bytes!("../fonts/archivo-bold-latin.ttf"), include_bytes!("../fonts/archivo-bold-latin-ext.ttf")]),
        ]
    });
    &OWN[w as usize]
}

/// Read the first time that a letter needs it: they are large, and most radios never do.
fn help(w: Weight, n: usize) -> Option<&'static Font> {
    static HELPERS: [[OnceLock<Option<Font>>; 3]; 2] = [const { [const { OnceLock::new() }; 3] }; 2];
    let font = HELPERS[w as usize][n].get_or_init(|| {
        let b = std::fs::read(folder().join(HELP[w as usize][n])).ok()?;
        Font::parse(Box::leak(b.into_boxed_slice()), 0).ok()
    });
    font.as_ref()
}

/// Writes at one size, taking each letter from the first font that has it.
pub struct Face {
    weight: Weight,
    pub size: f64,
}

struct Glyph {
    font: &'static Font,
    id: GlyphId,
    x: f32,
    scale: f32,
}

/// Neither a letter nor a space: marks that only tell how to draw another one.
fn silent(c: char) -> bool {
    c.is_control() || matches!(c, '\u{200d}' | '\u{fe00}'..='\u{fe0f}' | '\u{180b}'..='\u{180d}' | '\u{e0100}'..='\u{e01ef}')
}

/// How much closer or farther two letters go.
fn kern(f: &Font, a: GlyphId, b: GlyphId) -> i16 {
    if let Some(gpos) = f.tables().gpos {
        let kern = gpos.features.into_iter().filter(|f| f.tag == Tag::from_bytes(b"kern")).flat_map(|f| f.lookup_indices);
        for l in kern.filter_map(|i| gpos.lookups.get(i)) {
            for t in l.subtables.into_iter::<PositioningSubtable>() {
                let PositioningSubtable::Pair(pair) = t else { continue };
                let Some(i) = pair.coverage().get(a) else { continue };
                let v = match pair {
                    PairAdjustment::Format1 { sets, .. } => sets.get(i).and_then(|s| s.get(b)),
                    PairAdjustment::Format2 { classes, matrix, .. } => matrix.get((classes.0.get(a), classes.1.get(b))),
                };
                if let Some((v, _)) = v {
                    return v.x_advance;
                }
            }
        }
        return 0;
    }
    let tables = f.tables().kern.iter().flat_map(|k| k.subtables).filter(|t| t.horizontal && !t.variable);
    tables.filter_map(|t| t.glyphs_kerning(a, b)).next().unwrap_or(0)
}

impl Face {
    pub fn new(weight: Weight, size: f64) -> Face {
        Face { weight, size }
    }

    pub fn bold(size: f64) -> Face {
        Face::new(Weight::Bold, size)
    }

    pub fn medium(size: f64) -> Face {
        Face::new(Weight::Medium, size)
    }

    fn pick(&self, c: char) -> (&'static Font, GlyphId) {
        let own = own(self.weight);
        let helpers = (0..3).filter_map(|n| help(self.weight, n));
        let found = own.iter().chain(helpers).find_map(|f| Some((f, f.glyph_index(c).filter(|g| g.0 != 0)?)));
        found.unwrap_or((&own[0], GlyphId(0)))
    }

    fn each(&self, s: &str, mut with: impl FnMut(Glyph)) -> f32 {
        let mut x = 0.0;
        let mut last: Option<(&Font, GlyphId)> = None;
        for c in s.chars().filter(|c| !silent(*c)) {
            let (font, id) = self.pick(c);
            let scale = self.size as f32 / font.units_per_em() as f32;
            if let Some((_, before)) = last.filter(|l| std::ptr::eq(l.0, font)) {
                x += kern(font, before, id) as f32 * scale;
            }
            with(Glyph { font, id, x, scale });
            x += font.glyph_hor_advance(id).unwrap_or(0) as f32 * scale;
            last = Some((font, id));
        }
        x
    }

    pub fn width(&self, s: &str) -> i32 {
        self.each(s, |_| {}).ceil() as i32
    }

    /// Tells each point that the letters cover, and how much of it. The baseline is at y. Returns the width.
    pub fn dots(&self, s: &str, x: i32, y: i32, mut with: impl FnMut(i32, i32, f32)) -> i32 {
        let w = self.each(s, |g| {
            let Some(b) = g.font.glyph_bounding_box(g.id) else { return };
            let left = g.x + b.x_min as f32 * g.scale;
            let (ox, top) = (left.floor() - 1.0, (b.y_max as f32 * g.scale).ceil() + 1.0);
            let (w, h) = ((g.x + b.x_max as f32 * g.scale - ox).ceil() as usize + 2, (top - b.y_min as f32 * g.scale).ceil() as usize + 2);
            let mut pen = Pen { to: Rasterizer::new(w, h), at: point(0.0, 0.0), from: point(0.0, 0.0), move_by: (g.x - ox, top), scale: g.scale };
            g.font.outline_glyph(g.id, &mut pen);
            pen.to.for_each_pixel_2d(|px, py, k| {
                if k > 0.002 {
                    with(x + ox as i32 + px as i32, y - top as i32 + py as i32, k.min(1.0));
                }
            });
        });
        w.ceil() as i32
    }

    /// Shortens a text that does not fit.
    pub fn cut(&self, s: &str, most: i32) -> String {
        if self.width(s) <= most {
            return s.into();
        }
        let mut s = s;
        while let Some((i, _)) = s.char_indices().next_back().filter(|(i, _)| *i > 0) {
            s = &s[..i];
            let t = format!("{}…", s.trim_end_matches([' ', ',', '.', '-']));
            if self.width(&t) <= most {
                return t;
            }
        }
        "…".into()
    }

    /// Splits a text in lines. Words that are too long, and writing systems without spaces, break anywhere.
    pub fn wrap(&self, s: &str, most: i32) -> Vec<String> {
        let mut lines = vec![];
        let mut line = String::new();
        for w in s.split_whitespace() {
            let t = if line.is_empty() { w.into() } else { format!("{line} {w}") };
            if self.width(&t) <= most {
                line = t;
                continue;
            }
            if !line.is_empty() {
                lines.push(std::mem::take(&mut line));
            }
            for c in w.chars() {
                line.push(c);
                if line.chars().nth(1).is_some() && self.width(&line) > most {
                    line.pop();
                    lines.push(std::mem::replace(&mut line, c.into()));
                }
            }
        }
        if !line.is_empty() {
            lines.push(line);
        }
        lines
    }
}

struct Pen {
    to: Rasterizer,
    at: Point,
    from: Point,
    move_by: (f32, f32),
    scale: f32,
}

impl Pen {
    fn p(&self, x: f32, y: f32) -> Point {
        point(x * self.scale + self.move_by.0, self.move_by.1 - y * self.scale)
    }
}

impl OutlineBuilder for Pen {
    fn move_to(&mut self, x: f32, y: f32) {
        self.at = self.p(x, y);
        self.from = self.at;
    }

    fn line_to(&mut self, x: f32, y: f32) {
        let to = self.p(x, y);
        self.to.draw_line(self.at, to);
        self.at = to;
    }

    fn quad_to(&mut self, x1: f32, y1: f32, x: f32, y: f32) {
        let to = self.p(x, y);
        self.to.draw_quad(self.at, self.p(x1, y1), to);
        self.at = to;
    }

    fn curve_to(&mut self, x1: f32, y1: f32, x2: f32, y2: f32, x: f32, y: f32) {
        let to = self.p(x, y);
        self.to.draw_cubic(self.at, self.p(x1, y1), self.p(x2, y2), to);
        self.at = to;
    }

    fn close(&mut self) {
        self.to.draw_line(self.at, self.from);
        self.at = self.from;
    }
}

/// The letters of the languages without spaces, where a line can end anywhere.
fn unbound(c: char) -> bool {
    matches!(c, '\u{2e80}'..='\u{2fdf}' | '\u{3005}'..='\u{3007}' | '\u{3021}'..='\u{3029}' | '\u{3041}'..='\u{30ff}' | '\u{31f0}'..='\u{31ff}'
        | '\u{3400}'..='\u{9fff}' | '\u{f900}'..='\u{faff}' | '\u{ff66}'..='\u{ff9d}' | '\u{1b000}'..='\u{1b16f}' | '\u{20000}'..='\u{3ffff}')
}

/// The largest size at which a text takes at most `rows(size)` lines. If none is small enough, the text is shortened.
pub fn fit_rows(w: Weight, s: &str, width: i32, rows: impl Fn(f64) -> usize, largest: f64, smallest: f64) -> (Face, Vec<String>) {
    let mut size = largest;
    loop {
        let f = Face::new(w, size.max(smallest));
        let n = rows(f.size);
        // A word cut in half is worse than smaller letters.
        let broken = s.split_whitespace().any(|w| !w.contains(unbound) && f.width(w) > width);
        if !broken || size <= smallest {
            let mut lines = f.wrap(s, width);
            if lines.len() <= n {
                return (f, lines);
            }
            if size <= smallest {
                let rest = lines.split_off(n.max(1) - 1).join(" ");
                lines.push(f.cut(&rest, width));
                return (f, lines);
            }
        }
        size *= 0.92;
    }
}

pub fn fit(w: Weight, s: &str, width: i32, n: usize, largest: f64, smallest: f64) -> (Face, Vec<String>) {
    fit_rows(w, s, width, |_| n, largest, smallest)
}

/// Makes a text smaller until all of it is in the box, on as many lines as fit.
pub fn fit_box(w: Weight, s: &str, width: i32, height: i32, largest: f64, smallest: f64) -> (Face, Vec<String>) {
    if s.trim().is_empty() {
        return (Face::new(w, smallest), vec![]);
    }
    fit_rows(w, s, width, |size| ((height as f64 / (size * 1.1)) as usize).max(1), largest, smallest.min(largest))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn lines() {
        let f = Face::medium(30.0);
        assert!(f.width("AVAVAV") < 6 * f.width("A"), "letters are not brought together");
        assert_eq!(f.width(""), 0);
        let l = f.wrap("the last train sings the same old blues", 200);
        assert!(l.len() > 2 && l.iter().all(|l| f.width(l) <= 200), "{l:?}");
        assert_eq!(l.join(" "), "the last train sings the same old blues");
        let cut = f.cut("the last train sings", 150);
        assert!(cut.ends_with('…') && f.width(&cut) <= 150, "{cut}");
        let (small, l) = fit(Weight::Bold, "Unbreakablelongwordthatdoesnotfit and more", 300, 2, 60.0, 10.0);
        assert!(small.size < 30.0 && l.len() <= 2, "{} {l:?}", small.size);
        let (_, l) = fit(Weight::Bold, "one two three four five six seven eight nine ten", 200, 2, 40.0, 30.0);
        assert!(l.len() == 2 && l[1].ends_with('…'), "{l:?}");
    }
}
