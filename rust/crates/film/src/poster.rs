//! A picture that announces a show.

use crate::area::{Canvas, Picture, Rgb, area, blend, ink_on};
use crate::look::Size;
use crate::text::{Face, Weight, fit};

#[derive(Default)]
pub struct Poster {
    pub when: String,
    pub name: String,
    pub hosts: String,
    pub station: String,
    pub address: String,
    pub accent: Rgb,
    /// None draws one with the initials of the show.
    pub picture: Option<Picture>,
}

/// The sizes that the social networks show whole.
pub fn poster_size(name: &str) -> Option<Size> {
    match name {
        "square" => Some(Size::new(1080, 1080)),
        "story" => Some(Size::new(1080, 1920)),
        "wide" => Some(Size::new(1200, 630)),
        _ => None,
    }
}

impl Poster {
    /// The picture of the show, and next to it a plain area with large letters.
    pub fn draw(&self, size: Size) -> image::RgbImage {
        let mut m = Canvas::new(size.w, size.h);
        let mut k = size.w.min(size.h) as f64 / 1080.0;
        let split = size.h * 52 / 100;
        let (mut pic, mut text) = (area(0, 0, size.w, split), area(0, split, size.w, size.h));
        let (mut letters, mut bottom) = (112.0, 64.0);
        if size.w > size.h {
            k *= 1.35;
            let split = size.h * 9 / 10;
            (pic, text) = (area(0, 0, split, size.h), area(split, 0, size.w, size.h));
            letters = 96.0;
        } else if size.h > size.w * 5 / 4 {
            // The apps cover the bottom of a story with their own buttons.
            (pic, text) = (area(0, 0, size.w, size.w), area(0, size.w, size.w, size.h));
            (letters, bottom) = (150.0, 230.0);
        }
        let px = |v: f64| (v * k).round() as i32;
        m.fill(text, self.accent);
        match &self.picture {
            Some(p) => m.cover(pic, p),
            None => m.drawn_cover(pic, &self.name, self.accent),
        }
        let ink = ink_on(self.accent);
        let soft = blend(self.accent, ink, 0.82);
        let (x, w) = (text.x0 + px(64.0), text.w() - 2 * px(64.0));
        let when = Face::bold(46.0 * k);
        let mut y = text.y0 + px(64.0) + px(38.0);
        m.write(&when, &when.cut(&self.when, w), x, y, ink);
        y += px(20.0);
        let end = text.y1 - px(bottom);
        let mut room = end - px(70.0) - y; // above the name of the station
        if !self.hosts.is_empty() {
            room -= px(66.0);
        }
        let tall = |f: &Face, rows: &[String]| rows.len() as f64 * f.size * 1.06 > room as f64;
        let (mut f, mut rows) = fit(Weight::Bold, &self.name, w, 4, letters * k, 44.0 * k);
        while letters > 50.0 && tall(&f, &rows) {
            letters -= 6.0;
            (f, rows) = fit(Weight::Bold, &self.name, w, 4, letters * k, 44.0 * k);
        }
        while rows.len() > 1 && tall(&f, &rows) {
            let last = rows.split_off(rows.len() - 2).join(" ");
            rows.push(f.cut(&last, w));
        }
        for r in rows {
            y += (f.size * 1.06) as i32;
            m.write(&f, &r, x, y, ink);
        }
        if !self.hosts.is_empty() {
            let h = Face::medium(42.0 * k);
            y += px(66.0);
            m.write(&h, &h.cut(&self.hosts, w), x, y, ink);
        }
        let (station, address) = (Face::bold(36.0 * k), Face::medium(34.0 * k));
        let left = x + m.write(&station, &station.cut(&self.station, w), x, end, ink);
        if !self.address.is_empty() {
            let at = text.x1 - px(64.0) - address.width(&self.address);
            if at > left + px(28.0) {
                m.write(&address, &self.address, at, end, soft);
            } else if end - px(48.0) > y + px(20.0) {
                m.write(&address, &address.cut(&self.address, w), x, end + px(46.0), soft); // on a line of its own
            }
        }
        m.image()
    }

    /// The same, as a file.
    pub fn jpeg(&self, size: Size) -> Vec<u8> {
        let m = self.draw(size);
        crate::frame::jpeg(&m, m.width(), m.height(), 90)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// With SCENES=folder it saves them, to look at them.
    #[test]
    fn posters() {
        let p = Poster {
            when: "Every Friday at 9 PM".into(),
            name: "The Long Night of the Radio Theater, with All of Its Actors on the Stage and in the Audience".into(),
            hosts: "with Mary & John".into(),
            station: "Radio Milky Way".into(),
            address: "radio.example.com/milky".into(),
            accent: [0x2a, 0x6f, 0x97],
            picture: None,
        };
        for name in ["square", "story", "wide"] {
            let size = poster_size(name).unwrap();
            let m = p.draw(size);
            assert_eq!((m.width() as i32, m.height() as i32), (size.w, size.h));
            if let Ok(dir) = std::env::var("SCENES") {
                m.save(format!("{dir}/poster-{name}.png")).unwrap();
            }
        }
        assert_eq!(poster_size("round"), None);
    }
}
