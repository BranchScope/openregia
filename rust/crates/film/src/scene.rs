//! A card laid out for one size. The parts that stay still are drawn once: that is what keeps a video light.

use crate::area::{Area, Canvas, LIGHT, Rgb, area, blend, ink_on, luminance};
use crate::cuts::{Placed, Scaler};
use crate::frame::Frame;
use crate::layout::{arrangement, usual};
use crate::look::{Card, Look, Size};
use crate::lyrics::Sheet;
use crate::notes::{self, Note};
use crate::quality::across;
use crate::text::Face;
use crate::{BANDS, Bars};

pub struct Scene {
    pub(crate) size: Size,
    note: Option<Note>, // over everything else
    still: Canvas,      // what is behind the moving parts
    base: Frame,
    pub(crate) stage: Frame,
    ink: Rgb,
    pub(crate) started: base::Time,
    pub(crate) length: f64,
    pub(crate) bars: Area, // empty without bars
    pub(crate) count: usize,
    pub(crate) track: Area,       // progress line
    pub(crate) time: (i32, i32),  // where the elapsed time is written
    pub(crate) small: Option<Face>,
    pub(crate) line: Rgb,         // of the progress
    pub(crate) patch: Area,
    pub(crate) clip: Area,        // where the video of the track goes
    pub(crate) art: Area,         // where the cover is
    strip: Option<Frame>,         // title shown for a while over a full screen video
    stamp: String,                // elapsed time already drawn
    pub(crate) sheet: Option<Sheet>,
    pub(crate) words: Area,
    pub(crate) letters: f64,
    pub(crate) light: Vec<Frame>, // the words that say who is on air, with their dot: from bright to dim
    pub(crate) light_at: Area,
    /// Nothing is written over the camera.
    pub bare: bool,
}

const BLINK: f64 = 1.6; // seconds from bright to bright

pub(crate) fn clock(seconds: f64) -> String {
    let n = seconds as i64;
    if n >= 3600 { format!("{}:{:02}:{:02}", n / 3600, n / 60 % 60, n % 60) } else { format!("{}:{:02}", n / 60, n % 60) }
}

impl Scene {
    pub(crate) fn bare(size: Size) -> Scene {
        Scene {
            size,
            note: None,
            still: Canvas::new(0, 0),
            base: Frame::new(size.w, size.h),
            stage: Frame::new(size.w, size.h),
            ink: LIGHT,
            started: base::Time::default(),
            length: 0.0,
            bars: Area::default(),
            count: BANDS,
            track: Area::default(),
            time: (0, 0),
            small: None,
            line: LIGHT,
            patch: Area::default(),
            clip: Area::default(),
            art: Area::default(),
            strip: None,
            stamp: String::new(),
            sheet: None,
            words: Area::default(),
            letters: 0.0,
            light: vec![],
            light_at: Area::default(),
            bare: false,
        }
    }

    /// `clip`: there is room for a moving picture.
    pub fn new(size: Size, l: &Look, c: &Card, clip: bool) -> Scene {
        let mut s = Scene::bare(size);
        (s.started, s.length) = (c.started, c.length);
        let full = area(0, 0, size.w, size.h);
        let mut m = Canvas::new(size.w, size.h);
        let (ink, bars, back);
        if let Some(photo) = &l.photo {
            m.cover(full, photo);
            m.dots.iter_mut().for_each(|p| *p = p.map(|v| v / 3)); // the text must stay readable on any photo
            (ink, back) = (LIGHT, [40; 3]);
            bars = if luminance(l.accent) < 0.12 { LIGHT } else { l.accent };
        } else {
            m.fill(full, l.accent);
            (ink, back) = (ink_on(l.accent), l.accent);
            bars = ink;
        }
        let name = arrangement(size, !c.lyrics.is_empty() && !clip);
        let usual = usual(name);
        let list = l.layouts.get(name).filter(|l| !l.is_empty()).unwrap_or(&usual);
        s.arrange(&mut m, l, c, list, ink, blend(back, ink, 0.78), back, clip);
        s.finish(m, l, c, ink, clip);
        s.ink = bars;
        s
    }

    /// Prepares the parts that move, on top of what has been drawn.
    fn finish(&mut self, m: Canvas, l: &Look, c: &Card, ink: Rgb, clip: bool) {
        let size = self.size;
        if clip && !size.tall() {
            self.clip = across(size, 0);
        } else if clip && self.clip.empty() {
            self.clip = across(size, (size.h - size.w * 9 / 16) / 2); // the cover, which it takes the place of, is not there
        }
        let sing = !self.words.empty();
        self.note = match (&c.comment, &c.poll) {
            (Some(x), _) => Some(notes::comment(size, x, ink, sing, clip)),
            (_, Some(x)) => Some(notes::poll(size, x, ink, sing, clip)),
            _ => None,
        };
        if let Some(n) = &self.note {
            if 2 * n.at.meet(self.bars).size() > self.bars.size() {
                self.bars = Area::default(); // what is left of them would only distract
            }
        } else if let Some(g) = &c.goal {
            let n = notes::goal(size, g, ink);
            let over = n.at.meet(self.bars);
            if !over.empty() {
                // The bars stand on it, or under it.
                if n.at.y1 >= self.bars.y1 {
                    self.bars.y1 = over.y0;
                } else {
                    self.bars.y0 = over.y1;
                }
                if self.bars.h() < (24.0 * size.scale()) as i32 {
                    self.bars = Area::default();
                }
            }
            self.note = Some(n);
        }
        if clip && !size.tall() {
            self.strip = Some(strip(size, l, c));
        }
        if sing {
            self.sheet = Some(Sheet::new(&c.lyrics, self.stage.even(self.words), self.letters));
        }
        self.keep(m);
        if !self.clip.empty() && self.strip.is_none() {
            self.base.fill(self.clip, [0; 3]);
            self.stage.fill(self.clip, [0; 3]);
        }
    }

    /// What has been drawn becomes the background.
    pub(crate) fn keep(&mut self, m: Canvas) {
        self.base.set(&m, m.area());
        self.stage.pix.copy_from_slice(&self.base.pix);
        self.still = m;
    }

    pub(crate) fn set_ink(&mut self, ink: Rgb) {
        self.ink = ink;
    }

    pub(crate) fn still(&self) -> &Canvas {
        &self.still
    }

    /// Puts the background back in an area.
    pub(crate) fn clear(&mut self, r: Area) {
        self.stage.copy_from(&self.base, r);
    }

    /// Updates the moving parts. `elapsed` is in seconds, and so is `position`, which counts from the beginning of the file; `clip`, if
    /// there is one, is the picture of the video of the track. `over` draws something else, under the comments.
    pub fn render(&mut self, elapsed: f64, position: f64, levels: Option<&Bars>, clip: Option<&Frame>, over: impl FnOnce(&mut Frame)) -> &Frame {
        let fitted;
        let clip = match clip {
            // Just after the camera changed its place.
            Some(c) if (c.w, c.h) != (self.clip.w(), self.clip.h()) => {
                fitted = self.fit(c);
                Some(&fitted)
            }
            c => c,
        };
        let f = &mut self.stage;
        match (clip, &self.strip) {
            (Some(clip), Some(strip)) => {
                let all = f.area();
                f.copy_from(clip, all);
                if !self.bare && (elapsed < 9.0 || self.length > 30.0 && self.length - elapsed < 7.0) {
                    let (x, y) = (f.w / 20 & !1, (f.h - strip.h - f.h / 12) & !1);
                    f.paste(strip, area(x, y, x + strip.w, y + strip.h), (0, 0));
                }
            }
            _ => {
                if let Some(clip) = clip {
                    f.paste(clip, self.clip, (0, 0));
                }
                self.moving(elapsed, position, levels);
            }
        }
        over(&mut self.stage);
        if let Some(n) = &self.note {
            self.stage.paste(&n.pic, n.at, (0, 0));
        }
        &self.stage
    }

    fn moving(&mut self, elapsed: f64, position: f64, levels: Option<&Bars>) {
        let f = &mut self.stage;
        let ink_for = |r: Area| ink_on(self.still.at(r.x0, r.y0)); // light or dark letters, for what is behind them
        if let Some(small) = self.small.as_ref().filter(|_| self.length > 0.0 && !self.patch.empty()) {
            let e = elapsed.clamp(0.0, self.length);
            let mut done = self.track;
            done.x1 = done.x0 + (done.w() as f64 * e / self.length) as i32;
            f.fill(done, self.line);
            let t = clock(e);
            if t != self.stamp {
                let (r, (x, y)) = (self.patch, self.time);
                let mut m = self.still.part(r);
                m.write(small, &t, x - r.x0, y - r.y0, ink_for(r));
                f.set_at(&m, r, (r.x0, r.y0));
                self.stamp = t;
            }
        }
        if let Some(s) = &mut self.sheet {
            s.draw(f, &self.still, ink_for(s.area), position);
        }
        if let Some(levels) = levels.filter(|_| !self.bars.empty()) {
            f.copy_from(&self.base, self.bars);
            let step = self.bars.w() as f64 / self.count as f64;
            for i in 0..self.count {
                let from = i * BANDS / self.count;
                let to = ((i + 1) * BANDS / self.count).max(from + 1);
                let v = levels[from..to].iter().fold(0f32, |a, b| a.max(*b));
                let h = ((v as f64 * self.bars.h() as f64) as i32).max(4);
                let x = self.bars.x0 + (i as f64 * step + step * 0.14) as i32;
                f.fill(area(x, self.bars.y1 - h, x + (step * 0.72) as i32, self.bars.y1), self.ink);
            }
        }
        if !self.light.is_empty() {
            let dim = (1.0 - (std::f64::consts::TAU * elapsed / BLINK).cos()) / 2.0;
            f.paste(&self.light[(dim * (self.light.len() - 1) as f64).round() as usize], self.light_at, (0, 0));
        }
    }

    /// Goes back to the picture without anything that moves: the next one draws all of it again.
    pub fn wipe(&mut self) {
        self.stage.pix.copy_from_slice(&self.base.pix);
        self.stamp.clear();
        if let Some(s) = &mut self.sheet {
            s.forget();
        }
    }

    /// Resizes a moving picture to the room there is for it.
    fn fit(&self, m: &Frame) -> Frame {
        let mut out = Frame::new(self.clip.w(), self.clip.h());
        if out.w > 0 {
            let to = out.area();
            Scaler::new(Placed { from: area(0, 0, m.w & !1, m.h & !1), to }).draw(&mut out, m);
        }
        out
    }
}

/// The title that shows up over a full screen video.
fn strip(size: Size, l: &Look, c: &Card) -> Frame {
    let k = size.scale();
    let px = |v: f64| (v * k) as i32;
    let (f, a) = (Face::bold(30.0 * k), Face::medium(24.0 * k));
    let w = (f.width(&c.title).max(a.width(&c.artist)) + px(48.0)).min(size.w * 3 / 4) & !1;
    let mut m = Canvas::new(w, px(104.0) & !1);
    let ink = ink_on(l.accent);
    m.fill(m.area(), l.accent);
    m.write(&f, &f.cut(&c.title, w - px(44.0)), px(24.0), px(46.0), ink);
    m.write(&a, &a.cut(&c.artist, w - px(44.0)), px(24.0), px(80.0), ink);
    let mut s = Frame::new(m.w, m.h);
    s.set(&m, m.area());
    s
}

/// The video as it is now, with the bars at a standstill.
pub fn preview(size: Size, l: &Look, c: &Card) -> Frame {
    let mut s = Scene::new(size, l, c, false);
    let v: Bars = std::array::from_fn(|i| {
        let x = i as f64;
        (0.5 + 0.22 * (x * 0.9).sin() + 0.2 * (x * 0.37 + 1.0).sin() - x / BANDS as f64 * 0.25) as f32
    });
    let at = (c.started.ago() / BLINK).trunc() * BLINK; // while the light is bright
    s.render(at, at, l.bars.then_some(&v), None, |_| {}).clone()
}
