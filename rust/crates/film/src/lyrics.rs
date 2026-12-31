//! Lyrics that move with the song.

use crate::area::{Area, Canvas, Rgb};
use crate::frame::Frame;
use crate::text::Face;
use regex::Regex;
use serde::{Deserialize, Serialize};
use std::sync::LazyLock;

/// One line of the lyrics, with the second of the track where it starts.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
pub struct Line {
    pub at: f64,
    pub text: String,
}

// Longer than any song: whatever comes, drawing it must not fill the memory.
const LINES: usize = 300;
const LETTERS: usize = 160;

/// Reads lyrics in the LRC format, where every line says when it is sung. Anything else gives nothing.
pub fn read_lrc(s: &str) -> Vec<Line> {
    static TIME: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"^\s*\[(\d{1,3}):(\d{1,2})(?:[.:](\d{1,3}))?\]").unwrap());
    static WORD: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"<\d{1,3}:\d{1,2}(?:[.:]\d{1,3})?>").unwrap());
    static MOVE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"(?i)^\s*\[offset:\s*([+-]?\d+)\s*\]").unwrap());
    let mut out = vec![];
    let mut shift = 0.0;
    for mut row in s.split(['\r', '\n']) {
        if let Some(m) = MOVE.captures(row) {
            shift = m[1].parse::<f64>().unwrap_or(0.0) / 1000.0; // positive means earlier
            continue;
        }
        let mut at = vec![];
        while let Some(m) = TIME.captures(row) {
            let part = m.get(3).map_or(0.0, |p| format!("0.{}", p.as_str()).parse().unwrap_or(0.0));
            at.push(m[1].parse::<f64>().unwrap_or(0.0) * 60.0 + m[2].parse::<f64>().unwrap_or(0.0) + part);
            row = &row[m[0].len()..];
        }
        let text = WORD.replace_all(row, " ").split_whitespace().collect::<Vec<_>>().join(" ");
        let text: String = text.chars().take(LETTERS).collect();
        out.extend(at.into_iter().map(|at| Line { at, text: text.clone() }));
    }
    out.iter_mut().for_each(|l| l.at = (l.at - shift).max(0.0));
    out.sort_by(|a, b| a.at.total_cmp(&b.at));
    out.truncate(LINES);
    if out.iter().filter(|l| !l.text.is_empty()).count() < 2 { vec![] } else { out }
}

/// The whole text of a track, drawn once. A window slides over it.
pub struct Sheet {
    lines: Vec<Line>,
    rows: Vec<(i32, i32)>, // where each line starts and ends in the drawing
    mask: Vec<u8>,
    height: i32,
    /// The window, inside the scene.
    pub area: Area,
    shown: Option<(f64, f64)>, // what is on the screen now, to draw only when it changes
}

const DIMMED: f64 = 0.42; // lines that are not being sung
const GLIDE: f64 = 0.45; // seconds to slide to the next one

impl Sheet {
    pub fn new(lines: &[Line], area: Area, size: f64) -> Sheet {
        let f = Face::bold(size);
        let (step, gap) = ((size * 1.2) as i32, (size * 0.5) as i32);
        let (mut rows, mut texts, mut y) = (vec![], vec![], 0);
        for l in lines {
            let from = y;
            if l.text.is_empty() {
                y += step / 2;
            }
            for t in f.wrap(&l.text, area.w()) {
                y += step;
                texts.push((t, y - (size * 0.28) as i32));
            }
            rows.push((from, y));
            y += gap;
        }
        let (w, height) = (area.w(), y + step);
        let mut mask = vec![0; (w * height) as usize];
        for (t, y) in texts {
            f.dots(&t, 0, y, |x, y, k| {
                if x >= 0 && y >= 0 && x < w && y < height {
                    let p = &mut mask[(y * w + x) as usize];
                    *p = (*p).max((k * 255.0) as u8);
                }
            });
        }
        Sheet { lines: lines.to_vec(), rows, mask, height, area, shown: None }
    }

    /// Everything has to be drawn again.
    pub fn forget(&mut self) {
        self.shown = None;
    }

    /// Which line is being sung (-1 before the first), and how far the slide towards it is, from 0 to 1.
    fn at(&self, pos: f64) -> (i32, f64) {
        let n = self.lines.partition_point(|l| l.at <= pos);
        if n == 0 {
            return (-1, 1.0);
        }
        let x = ((pos - self.lines[n - 1].at) / GLIDE).clamp(0.0, 1.0);
        (n as i32 - 1, x * x * (3.0 - 2.0 * x))
    }

    /// Whether one line is giving way to the next.
    pub fn moving(&self, pos: f64) -> bool {
        let moved = self.at(pos).1;
        moved > 0.0 && moved < 1.0
    }

    /// Writes the part of the text for this moment, over the background. Nothing to do if it is already there.
    pub fn draw(&mut self, f: &mut Frame, back: &Canvas, ink: Rgb, pos: f64) {
        let (line, moved) = self.at(pos);
        let middle = |i: i32| {
            let (from, to) = self.rows[i.max(0) as usize];
            (from + to) as f64 / 2.0
        };
        let y = if line == 0 { middle(0) } else { middle(line - 1) + (middle(line) - middle(line - 1)) * moved };
        let now = Some((y, line as f64 + moved));
        if now == self.shown {
            return;
        }
        self.shown = now;
        let (w, h) = (self.area.w(), self.area.h());
        let mut m = back.part(self.area);
        let top = y.round() as i32 - h * 2 / 5; // a little above the middle: what comes next matters more
        let edge = h as f64 / 7.0;
        let mut near = 0;
        for dy in 0..h {
            let sy = top + dy;
            if sy < 0 || sy >= self.height {
                continue;
            }
            while near < self.rows.len() - 1 && sy >= self.rows[near].1 {
                near += 1;
            }
            let mut light = DIMMED;
            if near as i32 == line {
                light += (1.0 - DIMMED) * moved;
            } else if near as i32 == line - 1 {
                light += (1.0 - DIMMED) * (1.0 - moved);
            }
            light *= (dy as f64 / edge).min((h - 1 - dy) as f64 / edge).min(1.0);
            let k = (light * 256.0) as i32;
            let row = &self.mask[(sy * w) as usize..][..w as usize];
            for (p, a) in m.dots[(dy * w) as usize..][..w as usize].iter_mut().zip(row).filter(|(_, a)| **a > 0) {
                let v = *a as i32 * k;
                *p = std::array::from_fn(|i| (p[i] as i32 + (ink[i] as i32 - p[i] as i32) * v / 65280) as u8);
            }
        }
        f.set_at(&m, self.area, (self.area.x0, self.area.y0));
    }
}

#[cfg(test)]
pub(crate) const SONG: &str = "[ti:Rain in the Tunnel]
[offset:+500]
[00:20.50]The lights go out one by one
[00:25.00]and I count the drops on the window
[00:30.00]
[00:33.5][01:10.00]Rain in the tunnel, rain in my shoes
[00:38.00]the last train sings the same old blues, and nobody on the platform knows the words
[00:44.20]<00:44.20>Wait <00:44.90>for <00:45.10>me
[00:50.00]at the end of the line";

#[cfg(test)]
mod tests {
    use super::*;
    use crate::area::area;

    #[test]
    fn reads_and_follows() {
        let l = read_lrc(SONG);
        assert_eq!(l.iter().map(|l| l.at).collect::<Vec<_>>(), [20.0, 24.5, 29.5, 33.0, 37.5, 43.7, 49.5, 69.5]);
        assert_eq!((&l[7].text, &*l[5].text, &*l[2].text), (&l[3].text, "Wait for me", ""));
        for s in ["", "Just words\nwithout times", "[Chorus]\nla la", "[00:10.00]only one line"] {
            assert_eq!(read_lrc(s), [], "{s}");
        }
        let s = Sheet::new(&l, area(0, 0, 400, 300), 30.0);
        for (pos, want) in [(0.0, -1), (20.0, 0), (24.4, 0), (24.6, 1), (500.0, 7)] {
            assert_eq!(s.at(pos).0, want, "at {pos}");
        }
        assert_eq!(s.at(24.5).1, 0.0, "the slide starts with the line");
    }
}
