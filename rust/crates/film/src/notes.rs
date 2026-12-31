//! What goes over the picture for a while: a comment, a vote, a goal.

use crate::area::{Area, Canvas, DARK, LIGHT, Rgb, area, blend};
use crate::frame::Frame;
use crate::look::{Comment, Goal, Poll, Size};
use crate::text::{Face, Weight, fit};

/// A drawing, and the place where it goes.
pub struct Note {
    pub pic: Frame,
    pub at: Area,
}

fn ink_over(back: Rgb) -> Rgb {
    if back == LIGHT { DARK } else { LIGHT }
}

fn over(m: &Canvas, x: i32, y: i32) -> Note {
    let mut pic = Frame::new(m.w, m.h);
    pic.set(m, m.area());
    Note { pic, at: area(x, y, x + m.w, y + m.h) }
}

/// Where a note ends in a vertical video: over the cover, or over the lyrics, or over the video of the track.
fn bottom(sing: bool, clip: bool) -> f64 {
    if sing {
        1080.0
    } else if clip {
        650.0
    } else {
        790.0
    }
}

/// The vote goes where a comment would: side by side in a horizontal video, one under the other in a vertical one.
pub fn poll(size: Size, p: &Poll, back: Rgb, sing: bool, clip: bool) -> Note {
    let k = size.scale();
    let px = |v: f64| (v * k).round() as i32;
    let n = p.rows.len().max(1) as i32;
    let (w, columns, bottom) = if size.tall() { (size.w - 2 * px(40.0), 1, px(bottom(sing, clip))) } else { (size.w - 2 * px(64.0), n, size.h - px(26.0)) };
    let ink = ink_over(back);
    let (row, gap, side) = (px(84.0), px(14.0), px(24.0));
    let h = px(56.0) + (row + gap) * ((n + columns - 1) / columns) + px(8.0);
    let mut m = Canvas::new(w & !1, h & !1);
    let w = m.w;
    m.fill(m.area(), back);
    let (head, title, artist) = (Face::bold(24.0 * k), Face::bold(26.0 * k), Face::medium(22.0 * k));
    m.write(&head, &head.cut(&p.label, w - 2 * side), side, px(37.0), blend(back, ink, 0.8));
    let cell = (w - 2 * side - gap * (columns - 1)) / columns;
    for (i, r) in p.rows.iter().enumerate() {
        let i = i as i32;
        let (x, y) = (side + i % columns * (cell + gap), px(56.0) + i / columns * (row + gap));
        m.fill(area(x, y, x + cell, y + row), blend(back, ink, 0.12));
        let part = match p.winner {
            w if w == i => 0.45,
            w if w >= 0 => 0.16,
            _ => 0.3,
        };
        m.fill(area(x, y, x + (cell as f64 * r.share.clamp(0.0, 1.0)) as i32, y + row), blend(back, ink, part));
        let votes = r.votes.to_string();
        m.write(&head, &(i + 1).to_string(), x + px(16.0), y + px(51.0), ink);
        let (from, to) = (x + px(48.0), x + cell - px(16.0) - head.width(&votes));
        m.write(&head, &votes, to, y + px(51.0), ink);
        m.write(&title, &title.cut(&r.title, to - from - px(12.0)), from, y + px(37.0), ink);
        m.write(&artist, &artist.cut(&r.artist, to - from - px(12.0)), from, y + px(66.0), blend(back, ink, 0.75));
    }
    over(&m, ((size.w - w) / 2) & !1, (bottom - m.h) & !1)
}

/// The goal goes from one side to the other: under the bars in a horizontal video, over them in a vertical one.
pub fn goal(size: Size, g: &Goal, back: Rgb) -> Note {
    let k = size.scale();
    let px = |v: f64| (v * k).round() as i32;
    let side = px(64.0);
    let (h, y) = if size.tall() { (px(60.0) & !1, px(1092.0) & !1) } else { (px(56.0) & !1, (size.h - px(56.0)) & !1) };
    let ink = ink_over(back);
    let mut m = Canvas::new(size.w & !1, h);
    let w = m.w;
    m.fill(m.area(), back);
    m.fill(area(0, 0, (w as f64 * g.share.clamp(0.0, 1.0)) as i32, h), blend(back, ink, 0.24));
    let (title, small, line) = (Face::bold(26.0 * k), Face::medium(22.0 * k), h / 2 + px(9.0));
    let out = w - side - title.width(&g.left);
    m.write(&title, &g.left, out, line, ink);
    let mut room = out - side - px(28.0);
    let n = small.width(&g.sum);
    if title.width(&g.title) + n + px(28.0) <= room {
        // When there is no room for all, the sum is what goes.
        m.write(&small, &g.sum, out - px(28.0) - n, line, blend(back, ink, 0.75));
        room -= n + px(28.0);
    }
    m.write(&title, &title.cut(&g.title, room), side, line, ink);
    over(&m, 0, y)
}

/// The comment goes where it covers the least, large enough for a phone.
pub fn comment(size: Size, c: &Comment, back: Rgb, sing: bool, clip: bool) -> Note {
    let k = size.scale();
    let px = |v: f64| (v * k).round() as i32;
    let (w, lines, bottom) = if size.tall() {
        (size.w - 2 * px(40.0), 4, px(bottom(sing, clip)))
    } else {
        (size.w - 2 * px(64.0), 2, size.h - px(26.0)) // in place of the bars
    };
    let ink = ink_over(back);
    let (f, rows) = fit(Weight::Bold, &c.text, w - px(56.0), lines, 36.0 * k, 24.0 * k);
    let step = f.size * 1.16;
    let h = px(42.0) + (rows.len() as f64 * step) as i32 + px(24.0);
    let mut m = Canvas::new(w & !1, h & !1);
    m.fill(m.area(), back);
    let name = Face::medium(24.0 * k);
    m.write(&name, &name.cut(&c.author, w - px(56.0)), px(28.0), px(36.0), blend(back, ink, 0.75));
    let mut y = px(40.0);
    for r in rows {
        y += step as i32;
        m.write(&f, &r, px(28.0), y, ink);
    }
    over(&m, ((size.w - m.w) / 2) & !1, (bottom - m.h) & !1)
}
