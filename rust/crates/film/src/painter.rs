//! Draws the pictures of one encoder.

use crate::FPS;
use crate::area::{Area, area};
use crate::camera::Camera;
use crate::cuts::{Scaler, Spot, Turn};
use crate::frame::Frame;
use crate::look::Size;
use crate::make::{Shown, Tick};
use crate::quality::across;
use crate::reader::{Film, pour};
use crate::reel::{HEIGHT, WIDTH};
use crate::scene::Scene;
use base::Time;
use std::sync::Arc;
use std::thread::JoinHandle;

const FADE: i64 = 14; // steps

pub struct Painter {
    size: Size,
    fps: i64,
    show: Option<Arc<Shown>>,
    now: Option<Scene>,
    wait: Option<JoinHandle<Scene>>, // the next scene, while it is being laid out
    was: Frame,                      // the picture before the change
    mix: Frame,
    fade: i64,
    mixed: bool, // the last picture was in the middle of a change
    film: Option<Film>,
    lens: Option<Lens>,
    seen: Option<Time>,       // since when the camera is there
    with: bool,               // the scene has room for a moving picture
    cuts: Vec<Scaler>,        // the faces that are in it
    held: Option<Arc<Frame>>, // the last one, while the scene changes
}

impl Painter {
    pub fn new(size: Size, fps: i64) -> Painter {
        Painter {
            size,
            fps,
            show: None,
            now: None,
            wait: None,
            was: Frame::new(0, 0),
            mix: Frame::new(size.w, size.h),
            fade: 0,
            mixed: true,
            film: None,
            lens: None,
            seen: None,
            with: false,
            cuts: vec![],
            held: None,
        }
    }

    /// Whether nothing in the picture moves faster than the bars, which change every second frame.
    pub fn calm(&self, t: &Tick) -> bool {
        let Some(now) = &self.now else { return false };
        let still = self.fade == 0 && self.film.is_none() && self.held.is_none() && self.cuts.is_empty();
        still
            && self.show.as_ref().is_some_and(|s| Arc::ptr_eq(s, &t.show))
            && !t.camera.as_ref().is_some_and(|c| c.soon(t.n).on)
            && !now.sheet.as_ref().is_some_and(|s| s.moving(t.position()))
    }

    /// The last picture once more.
    pub fn again(&self) -> &Frame {
        match &self.now {
            Some(now) if !self.mixed => &now.stage,
            _ => &self.mix,
        }
    }

    pub fn paint(&mut self, t: &Tick) -> &Frame {
        let mut changed = false;
        if !self.show.as_ref().is_some_and(|s| Arc::ptr_eq(s, &t.show)) {
            let old = self.show.replace(t.show.clone());
            let was = old.as_ref().and_then(|o| o.clip.as_ref());
            if !was.zip(t.show.clip.as_ref()).is_some_and(|(a, b)| Arc::ptr_eq(a, b)) {
                let clip = t.show.clip.as_ref().filter(|c| !c.mute);
                self.film = clip.map(|c| Film::new(c, across(self.size, 0), t.picture(self.fps), self.fps));
            }
            changed = old.is_none_or(|o| o.version != t.show.version);
        }
        let mut pic = None;
        if let Some(f) = &mut self.film {
            let there = f.go(t.picture(self.fps));
            if f.ended {
                self.film = None;
            } else if there {
                pic = f.last();
            }
        }
        let (filmed, turn) = self.filmed(t);
        let mut faces = None;
        if filmed.is_some() && turn.spot == Spot::Large {
            pic = filmed;
            self.seen.get_or_insert(t.at);
        } else {
            faces = filmed;
            self.seen = None;
        }
        let soon = t.camera.as_ref().is_some_and(|c| {
            let x = c.soon(t.n);
            x.on && x.spot == Spot::Large
        });
        let with = pic.is_some() || soon;
        if changed || with != self.with {
            self.with = with;
            let (show, size) = (t.show.clone(), self.size);
            // Aside, so the video never waits for it.
            self.wait = std::thread::Builder::new().name("video-scene".into()).spawn(move || Scene::new(size, &show.look, &show.card, with)).ok();
        }
        // The room for the camera is made when its first picture is there. Only the very first scene is waited for.
        let early = self.with && pic.is_none() && self.now.is_some();
        if let Some(w) = self.wait.take_if(|w| self.now.is_none() || !early && w.is_finished())
            && let Ok(s) = w.join()
        {
            self.change();
            self.now = Some(s);
            self.cuts.clear();
        }
        let Some(now) = &self.now else {
            self.mixed = true;
            return &self.mix;
        };
        if now.clip.empty() {
            pic = None;
        } else if pic.is_none() {
            pic = self.held.take();
        }
        self.held = pic.clone();
        let mut elapsed = t.at.since(now.started);
        if let Some(seen) = self.seen.filter(|_| now.length == 0.0) {
            elapsed = elapsed.min(t.at.since(seen)); // who is speaking is written again when the camera is turned on
        }
        self.cut(faces.as_deref(), &turn);
        let (now, cuts) = (self.now.as_mut().unwrap(), &mut self.cuts);
        now.bare = turn.bare;
        let stage = now.render(elapsed, t.position(), t.bars(self.fps).as_ref(), pic.as_deref(), |f| {
            if let Some(faces) = &faces {
                cuts.iter_mut().for_each(|x| x.draw(f, faces));
            }
        });
        self.mixed = self.fade > 0;
        if self.mixed {
            self.fade -= 1;
            self.mix.mix(stage, &self.was, (256 * self.fade / (FADE * self.fps / FPS)) as u16);
        }
        self.again()
    }

    /// Keeps the picture there is, which leaves its place little by little to the next one.
    fn change(&mut self) {
        if let Some(now) = &self.now {
            self.was.clone_from(&now.stage);
            self.fade = FADE * self.fps / FPS;
        }
    }

    /// Gets ready to put each face in its place, when they are not where they were.
    fn cut(&mut self, faces: Option<&Frame>, t: &Turn) {
        let Some(now) = &self.now else { return };
        let list = faces.map_or(vec![], |f| now.places(t, f.w, f.h));
        if list.iter().eq(self.cuts.iter().map(|c| &c.place)) || self.cuts.is_empty() && self.wait.is_some() {
            return; // or the scene they go in is not here yet
        }
        if !list.iter().map(|p| p.to).eq(self.cuts.iter().map(|c| c.place.to)) {
            if self.fade == 0 {
                self.change();
            }
            if !self.cuts.is_empty() {
                self.now.as_mut().unwrap().wipe();
            }
        }
        self.cuts = list.into_iter().map(Scaler::new).collect();
    }

    /// The picture of the camera, when it must be seen, and where it goes.
    fn filmed(&mut self, t: &Tick) -> (Option<Arc<Frame>>, Turn) {
        let Some(c) = &t.camera else {
            self.lens = None;
            return (None, Turn::default());
        };
        if self.lens.as_ref().is_none_or(|l| !Arc::ptr_eq(&l.camera, c)) {
            self.lens = Some(Lens::new(c.clone(), across(self.size, 0), self.fps));
        }
        let (at, turn) = c.moment(t.n, t.after);
        let pic = self.lens.as_mut().unwrap().picture(at); // also when nobody sees it: opening a recording takes a while
        (pic.filter(|_| turn.on), turn)
    }
}

/// Gives one encoder the pictures of the camera, at its size.
pub struct Lens {
    camera: Arc<Camera>,
    area: Area,
    fps: i64,
    views: Vec<View>,
    last: Option<Arc<Frame>>,
    when: f64,  // the moment of the last picture
    until: f64, // the beginning of the last recording that was opened
}

struct View {
    film: Film,
    at: f64,
    fps: f64,
}

impl View {
    fn go(&mut self, at: f64) -> bool {
        self.film.go(((at - self.at) * self.fps) as i64)
    }
}

impl Lens {
    pub fn new(camera: Arc<Camera>, area: Area, fps: i64) -> Lens {
        Lens { camera, area, fps, views: vec![], last: None, when: 0.0, until: -1.0 }
    }

    /// What was filmed at a moment, if there is anything.
    pub fn picture(&mut self, at: f64) -> Option<Arc<Frame>> {
        for t in self.camera.after(self.until, at) {
            self.until = t.at;
            let size = if self.camera.cuts(&t) { area(0, 0, WIDTH, HEIGHT) } else { self.area }; // each face gets its own size later
            let pieces = t.pieces();
            let film = Film::from_camera(size, self.fps, &self.camera.said, move |to| pour(to, pieces));
            self.views.push(View { film, at: t.at, fps: self.fps as f64 });
        }
        while self.views.len() > 1 && self.views[1].at <= at {
            let next = &mut self.views[1];
            next.go(at);
            if next.film.last().is_none() && !next.film.ended {
                break; // still opening: the last picture stays a little longer
            }
            self.views.remove(0);
        }
        let alone = self.views.len() == 1;
        match self.views.first_mut() {
            None if at > 0.0 => self.camera.again(),
            Some(v) if at >= v.at => {
                let there = v.go(at);
                if there && !v.film.ended && v.film.count > ((at - v.at) * v.fps) as i64 - self.fps / 5 {
                    // Not while it catches up.
                    let pic = v.film.last();
                    if pic.as_ref().zip(self.last.as_ref()).is_none_or(|(a, b)| !Arc::ptr_eq(a, b)) {
                        self.camera.seen_one();
                    }
                    (self.last, self.when) = (pic, at);
                } else if v.film.ended && alone {
                    self.views.clear();
                }
            }
            _ => {}
        }
        if at - self.when > 3.0 {
            self.last = None; // it froze
        }
        self.last.clone()
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::cuts::{Cut, Placed};
    use crate::look::{Card, Comment, Goal, Look, Poll, PollRow};
    use crate::lyrics::{SONG, read_lrc};
    use crate::{BANDS, Bars, layout};
    use base::Piece;
    use std::collections::BTreeMap;
    use std::time::{Duration, Instant};

    fn look() -> Look {
        Look {
            station: "Radio Milky Way".into(),
            tagline: "Testing, one, two".into(),
            address: "radio.example.com".into(),
            accent: [0xe4, 0x57, 0x2e],
            bars: true,
            ..Default::default()
        }
    }

    fn card(label: &str, title: &str, artist: &str, length: f64) -> Card {
        let next = "Next: The Generators, Coffee at Seven".into();
        Card { label: label.into(), title: title.into(), artist: artist.into(), next, length, ..Default::default() }
    }

    fn levels() -> Bars {
        std::array::from_fn(|i| (0.5 + 0.45 * (i as f64 / 4.0).sin()) as f32)
    }

    fn save(name: &str, f: &Frame) {
        if let Ok(dir) = std::env::var("SCENES") {
            f.image().save(format!("{dir}/{name}-{}.png", f.w)).unwrap();
        }
    }

    /// The usual arrangements and one of a station, with everything that can be in them. With SCENES=folder it saves them, to look at
    /// them.
    #[test]
    fn scenes() {
        let p = |id: &str, [x, y, w, h, size]: [i32; 5], align: &str, text: &str| {
            let [x, y, w, h, size] = [x, y, w, h, size].map(f64::from);
            Piece { id: id.into(), x, y, w, h, size, align: align.into(), text: text.into() }
        };
        let own = BTreeMap::from([
            (
                "wide".to_string(),
                vec![
                    p("bars", [340, 420, 600, 90, 0], "", ""),
                    p("song", [140, 520, 1000, 170, 60], "center", ""),
                    p("cover", [490, 90, 300, 300, 0], "", ""),
                    p("note", [900, 30, 340, 80, 26], "right", "Every day from 8 to 20, on DAB and here"),
                    p("progress", [1000, 660, 100, 30, 0], "", ""),
                ],
            ),
            (
                "tall".to_string(),
                vec![p("cover", [0, 0, 720, 720, 0], "", ""), p("song", [40, 760, 640, 300, 80], "right", ""), p("bars", [40, 640, 640, 80, 0], "", "")],
            ),
        ]);
        let plain = card("On air now", "Rain in the Tunnel", "Binary Quartet", 214.0);
        let sung = Card { lyrics: read_lrc(SONG), ..plain.clone() };
        let comment = |author: &str, text: &str| Some(Comment { author: author.into(), text: text.into() });
        let row = |title: &str, share, votes| PollRow { title: title.into(), artist: "Somebody".into(), share, votes };
        let poll = Poll { label: "What next?".into(), rows: vec![row("One", 0.5, 4), row("Two", 0.3, 2), row("Three", 0.2, 1)], winner: -1 };
        let goal = Goal { title: "A new microphone".into(), left: "40 € to go".into(), sum: "160 € / 200 €".into(), share: 0.8 };
        let long = "Песня с очень длинным названием, которое не помещается in one line of this video at all, whatever we do";
        let cards = [
            ("short", plain.clone()),
            ("long", card("Live with Mary", long, "多摩川の音楽隊 & Friends", 3754.0)),
            ("lyrics", sung.clone()),
            ("empty", Card { title: "We'll be right back".into(), ..Default::default() }),
            (
                "comment",
                Card {
                    comment: comment("Anna from Lyon", "This song always takes me back to that summer on the lake. Thank you for playing it tonight!"),
                    ..plain.clone()
                },
            ),
            ("comment-lyrics", Card { comment: comment("多摩川", "Ciao!"), ..sung }),
            ("poll", Card { poll: Some(poll), ..plain.clone() }),
            ("goal", Card { goal: Some(goal), ..plain.clone() }),
        ];
        let v = levels();
        for (which, layouts) in [("usual", BTreeMap::new()), ("own", own)] {
            let look = Look { layouts, ..look() };
            for (name, c) in &cards {
                for size in [Size::new(1280, 720), Size::new(720, 1280), Size::new(854, 480), Size::new(1920, 1080)] {
                    let at = Instant::now();
                    let mut s = Scene::new(size, &look, c, false);
                    let built = at.elapsed();
                    let at = Instant::now();
                    for i in 0..100 {
                        let e = 41.0 + i as f64 / 30.0;
                        s.render(e, e, Some(&v), None, |_| {});
                    }
                    let each = at.elapsed() / 100;
                    println!("{which} {name} {size:?}: {built:?} to lay out, {each:?} for each picture");
                    assert!(each < Duration::from_millis(50), "{which} {name} {size:?}: {each:?}");
                    save(&format!("{which}-{name}"), &s.stage);
                }
            }
            // With the video of a track.
            for (w, h) in [(1280, 720), (720, 1280), (480, 854), (360, 640), (640, 360), (1080, 1920), (1440, 2560)] {
                let size = Size::new(w, h);
                let room = across(size, 0);
                let mut s = Scene::new(size, &look, &plain, true);
                let even = s.stage.even(s.clip);
                assert_eq!((even.w(), even.h()), (room.w(), room.h()), "{which} {size:?}");
                let mut clip = Frame::new(room.w(), room.h());
                clip.fill(clip.area(), [0, 90, 160]);
                s.render(12.0, 12.0, Some(&v), Some(&clip), |_| {});
                save(&format!("{which}-clip"), &s.stage);
            }
        }
    }

    fn near(a: u8, b: u8) -> bool {
        a.abs_diff(b) <= 2
    }

    #[test]
    fn faces() {
        let mut filmed = Frame::new(WIDTH, HEIGHT); // the first face is white, the second one black
        filmed.fill(area(0, 0, WIDTH / 2, HEIGHT), [255; 3]);
        let cut = |src, wide, tall| Cut { src, wide, tall };
        let (first, second) = ([0.0, 0.0, 0.497, 1.0], [0.503, 0.0, 0.497, 1.0]);
        let free = vec![cut(first, [0.7, 0.1, 0.25, 0.25], [0.05, 0.2, 0.4, 0.13]), cut(second, [0.7, 0.4, 0.25, 0.25], [0.55, 0.2, 0.4, 0.13])];
        let (up, down) = ([0.0, 0.0, 1.0, 0.5], [0.0, 0.5, 1.0, 0.5]);
        let turn = |spot, cuts| Turn { on: true, spot, cuts, ..Default::default() };
        let turns = [turn(Spot::Placed, free.clone()), turn(Spot::Cover, vec![cut(first, up, up), cut(second, down, down)])];
        let v = [0.8; BANDS];
        for size in [Size::new(1280, 720), Size::new(720, 1280), Size::new(2560, 1440)] {
            let mut p = Painter::new(size, FPS);
            let c = Card { started: Time::now(), ..card("On air", "Somebody", "", 0.0) };
            let mut s = Scene::new(size, &look(), &c, false);
            assert!(!s.art.empty());
            let plain = s.render(20.0, 20.0, Some(&v), None, |_| {}).pix.clone();
            p.now = Some(s);
            for x in &turns {
                p.cut(Some(&filmed), x);
                assert!(p.cuts.len() == 2 && p.fade > 0);
                let s = p.now.as_mut().unwrap();
                s.render(20.0, 20.0, Some(&v), None, |f| p.cuts.iter_mut().for_each(|c| c.draw(f, &filmed)));
                for (i, c) in p.cuts.iter().enumerate() {
                    let r = c.place.to;
                    let [(y, w), (u, half), _] = s.stage.planes();
                    for (py, px) in (r.y0..r.y1).flat_map(|y| (r.x0..r.x1).map(move |x| (y as usize, x as usize))) {
                        let good = near(y[py * w + px], [235, 16][i]) && near(u[py / 2 * half + px / 2], 128);
                        assert!(good, "{size:?} {:?} face {i}: {px},{py} is {}", x.spot, y[py * w + px]);
                    }
                }
                p.fade = 0;
                p.cut(None, &Turn::default());
                assert!(p.cuts.is_empty() && p.fade > 0, "still there");
                assert!(p.now.as_mut().unwrap().render(20.0, 20.0, Some(&v), None, |_| {}).pix == plain, "{size:?}: something is left");
            }
        }
        // What makes no sense is not taken.
        let whole = [0.0, 0.0, 1.0, 1.0];
        for c in [Cut::default(), cut(whole, [0.9, 0.0, 0.5, 0.5], whole), cut([0.0, 0.0, f64::NAN, 1.0], whole, whole)] {
            let x = turn(Spot::Placed, vec![c]).clean();
            assert!(x.spot == Spot::Large && x.cuts.is_empty(), "{x:?}");
        }
        let x: Turn = serde_json::from_str(r#"{"at":3,"on":true,"spot":"elsewhere","cuts":[{"src":[0,0,1,1]}]}"#).unwrap();
        assert!(x.clone().clean() == Turn { at: 3.0, on: true, ..Default::default() }, "{x:?}");
        let x = serde_json::to_string(&turns[1]).unwrap();
        assert!(x.contains(r#""spot":"cover""#) && serde_json::from_str::<Turn>(&x).unwrap() == turns[1], "{x}");
    }

    /// A face keeps its proportions and its details, larger or smaller.
    #[test]
    fn scaler() {
        let mut from = Frame::new(640, 360);
        for (i, v) in from.pix[..640 * 360].iter_mut().enumerate() {
            *v = (40 + i % 640 / 4 + i / 640 / 8) as u8;
        }
        for r in [area(10, 20, 170, 110), area(0, 0, 1280, 720), area(2, 2, 642, 362)] {
            let mut to = Frame::new(1280, 720);
            Scaler::new(Placed { from: from.area(), to: r }).draw(&mut to, &from);
            let k = r.w() as f64 / 640.0;
            for y in (r.y0 + 8..r.y1 - 8).step_by(7) {
                for x in (r.x0 + 8..r.x1 - 8).step_by(5) {
                    let want = 40.0 + ((x - r.x0) as f64 + 0.5) / k / 4.0 + ((y - r.y0) as f64 + 0.5) / k / 8.0;
                    let got = to.pix[(y * 1280 + x) as usize] as f64;
                    assert!((got - want).abs() <= 2.0, "{r:?}: {x},{y} is {got} instead of {want:.1}");
                }
            }
        }
    }

    /// A picture that cannot be drawn does not stop the video: it goes on with what it had, or with black.
    #[test]
    fn mistakes() {
        let mut p = Painter::new(Size::new(640, 360), FPS);
        let show = |title: &str| Arc::new(Shown { card: card("", title, "", 0.0), ..Default::default() });
        let good = show("One");
        let tick = |s: &Arc<Shown>| Tick { n: 1, levels: None, smooth: None, after: 0.0, at: Time::now(), show: s.clone(), camera: None };
        p.show = Some(good.clone());
        for broken in [true, true, false, true] {
            p.wait = Some(std::thread::spawn(move || if broken { panic!("a broken cover") } else { Scene::bare(Size::new(640, 360)) }));
            for _ in 0..40 {
                assert_eq!(p.paint(&tick(&good)).w, 640);
                std::thread::sleep(Duration::from_millis(1));
            }
            assert!(p.wait.is_none());
        }
        assert!(p.now.is_some());
        assert_eq!(layout::usual("tall").len(), 7);
    }
}
