//! Short videos for social media: a piece of a show, with the words in large letters while they are said.

use crate::area::{Area, Canvas, LIGHT, Picture, Rgb, area, blend, ink_on};
use crate::bars::Meter;
use crate::frame::Frame;
use crate::look::{Look, Size};
use crate::program::{Said, Stop, ffmpeg};
use crate::scene::Scene;
use crate::text::{Face, Weight, fit};
use crate::{BANDS, Bars, FPS, RATE, STEP};
use serde::{Deserialize, Serialize};
use std::io::{Read, Write};
use std::path::{Path, PathBuf};
use std::process::Stdio;

/// One word of what was said, with its times in seconds from the beginning of the video.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Word {
    pub from: f64,
    pub to: f64,
    pub text: String,
}

/// What a short video shows.
#[derive(Clone, Default)]
pub struct Short {
    pub look: Look,
    /// Name of the show.
    pub show: String,
    pub cover: Option<Picture>,
    pub words: Vec<Word>,
    pub size: Size,
    /// The file of the recording.
    pub audio: PathBuf,
    /// Seconds into it.
    pub from: f64,
    pub long: f64,
}

/// Divides the words into groups that are read at a glance: at most a few words, never across two sentences.
fn screens(words: &[Word]) -> Vec<Vec<Word>> {
    let (mut out, mut now, mut letters) = (vec![], Vec::<Word>::new(), 0);
    for (i, w) in words.iter().enumerate() {
        let n = w.text.chars().count();
        if now.last().is_some_and(|last| letters + n > 26 || now.len() >= 6 || w.from - last.to > 0.9) {
            out.push(std::mem::take(&mut now));
            letters = 0;
        }
        now.push(w.clone());
        letters += n + 1;
        if w.text.ends_with(['.', '?', '!', '。', '？']) || i == words.len() - 1 || now.len() > 2 && w.text.ends_with(',') {
            out.push(std::mem::take(&mut now));
            letters = 0;
        }
    }
    out
}

struct Stage {
    scene: Scene,
    groups: Vec<Vec<Word>>,
    text: Area,
    ink: Rgb,
    k: f64,
    shown: Option<Option<(usize, usize)>>,
}

impl Stage {
    fn new(s: &Short) -> Stage {
        let (l, size) = (&s.look, s.size);
        let k = size.scale();
        let px = |v: f64| (v * k).round() as i32;
        let mut m = Canvas::new(size.w, size.h);
        let full = m.area();
        let ink = match &l.photo {
            Some(photo) => {
                m.cover(full, photo);
                m.shade(full);
                LIGHT
            }
            None => {
                m.fill(full, l.accent);
                ink_on(l.accent)
            }
        };
        let mut scene = Scene::bare(size);
        let (name, station) = (Face::bold(34.0 * k), Face::medium(24.0 * k));
        let right = size.w - px(64.0);
        let (art, text, bars);
        if size.tall() {
            // The apps cover the top and the bottom with their own buttons.
            art = area(px(64.0), px(150.0), px(214.0), px(300.0));
            text = area(px(56.0), px(380.0), size.w - px(56.0), px(900.0));
            bars = area(px(64.0), px(930.0), right, px(1010.0));
            scene.count = 36;
        } else {
            art = area(px(64.0), px(48.0), px(174.0), px(158.0));
            text = area(px(64.0), px(180.0), right, px(590.0));
            bars = area(px(64.0), px(610.0), right, px(690.0));
            scene.count = BANDS;
        }
        match &s.cover {
            Some(c) => m.cover(art, c),
            None => m.drawn_cover(art, &l.station, l.accent),
        }
        let (left, middle) = (art.x1 + px(26.0), (art.y0 + art.y1) / 2);
        let title = if s.show.is_empty() { &l.station } else { &s.show };
        m.write(&name, &name.cut(title, right - left), left, middle - px(4.0), ink);
        if !s.show.is_empty() {
            m.write(&station, &station.cut(&l.station, right - left), left, middle + px(32.0), ink);
        }
        let text = scene.stage.even(text);
        scene.bars = scene.stage.even(bars);
        scene.keep(m);
        scene.set_ink(ink);
        Stage { scene, groups: screens(&s.words), text, ink, k, shown: None }
    }

    /// Draws the picture of a moment.
    fn at(&mut self, t: f64, levels: &Bars) -> &Frame {
        // Between a group and the next, nobody is speaking for a while.
        let g = self.groups.iter().rposition(|g| t >= g[0].from - 0.08).filter(|g| t <= self.groups[*g].last().unwrap().to + 1.2);
        let now = g.map(|g| (g, self.groups[g].iter().rposition(|w| t >= w.from - 0.04).unwrap_or(0)));
        if self.shown != Some(now) {
            self.shown = Some(now);
            self.write(now);
        }
        self.scene.render(0.0, 0.0, Some(levels), None, |_| {})
    }

    /// Puts a group of words in the middle, with the one being said brighter than the others.
    fn write(&mut self, now: Option<(usize, usize)>) {
        let r = self.text;
        self.scene.clear(r);
        let Some((g, now)) = now else { return };
        let all: Vec<&str> = self.groups[g].iter().map(|w| w.text.as_str()).collect();
        let (f, rows) = fit(Weight::Bold, &all.join(" "), r.w(), 4, 84.0 * self.k, 40.0 * self.k);
        let mut m = self.scene.still().part(r);
        let quiet = blend(m.at(0, 0), self.ink, 0.55);
        let step = (f.size * 1.14) as i32;
        let mut y = (r.h() - step * rows.len() as i32) / 2 - (f.size * 0.2) as i32;
        let mut i = 0;
        for row in rows {
            y += step;
            let mut at = (r.w() - f.width(&row)) / 2;
            for word in row.split_whitespace() {
                m.write(&f, word, at, y, if i == now { self.ink } else { quiet });
                at += f.width(&format!("{word} "));
                i += 1;
            }
        }
        self.scene.stage.set_at(&m, r, (r.x0, r.y0));
    }
}

impl Short {
    /// Writes the video in an MP4 file that every app accepts. `progress` goes from 0 to 1.
    pub fn render(&self, out: &Path, stop: &Stop, progress: impl Fn(f64)) -> Result<(), String> {
        let said = Said::default();
        let fail = |e: std::io::Error| if said.text().is_empty() { e.to_string() } else { said.text() };
        let (from, long) = (format!("{:.3}", self.from), format!("{:.3}", self.long));
        let mut c = ffmpeg(19);
        c.args(["-v", "error", "-ss", &from, "-t", &long]).args(files::input(&self.audio));
        c.args(["-vn", "-ac", "2", "-ar", &RATE.to_string(), "-f", "s16le", "pipe:1"]);
        let mut pipes = stop.start(c.stdin(Stdio::null()).stdout(Stdio::piped()), &said).map_err(fail)?;
        let mut raw = vec![];
        pipes.output.take().unwrap().read_to_end(&mut raw).map_err(fail)?;
        if !stop.wait().map_err(fail)?.success() {
            return Err(fail(std::io::Error::other("ffmpeg")));
        }
        let pcm: Vec<[i16; 2]> = raw.chunks_exact(4).map(|b| [i16::from_le_bytes([b[0], b[1]]), i16::from_le_bytes([b[2], b[3]])]).collect();
        let n = (self.long.min(pcm.len() as f64 / RATE as f64) * FPS as f64) as usize;
        if n < FPS as usize {
            return Err("there is no sound there".into());
        }
        let seconds = n as f64 / FPS as f64;
        let size = format!("{}x{}", self.size.w, self.size.h);
        // As loud as the others there.
        let sound = format!("loudnorm=I=-14:TP=-1:LRA=11,afade=t=in:d=0.12,afade=t=out:st={:.3}:d=0.25,aresample=48000", (seconds - 0.25).max(0.0));
        let mut c = ffmpeg(19);
        c.args(["-y", "-v", "error", "-f", "rawvideo", "-pix_fmt", "yuv420p", "-video_size", &size, "-framerate", &FPS.to_string(), "-i", "pipe:0"]);
        c.args(["-ss", &from, "-t", &long]).args(files::input(&self.audio)).args(["-map", "0:v", "-map", "1:a"]);
        c.args(["-vf", "setparams=range=tv:colorspace=bt709:color_primaries=bt709:color_trc=bt709", "-af", &sound]);
        c.args(["-c:v", "libx264", "-preset", "veryfast", "-crf", "20", "-profile:v", "high", "-threads", "4"]).args(crate::make::colors("yuv420p"));
        c.args(["-c:a", "aac", "-b:a", "192k", "-t", &format!("{seconds:.3}"), "-movflags", "+faststart", "-f", "mp4"]).arg(out);
        let mut pipes = stop.start(c.stdin(Stdio::piped()), &said).map_err(fail)?;
        let mut to = pipes.input.take().unwrap();
        let (mut stage, mut meter) = (Stage::new(self), Meter::new(false));
        for i in 0..n {
            if let Some(step) = pcm.get(i * STEP..(i + 1) * STEP) {
                meter.add(step);
            }
            if to.write_all(&stage.at(i as f64 / FPS as f64, &meter.measure()).pix).is_err() {
                break;
            }
            if i % FPS as usize == 0 {
                progress(i as f64 / n as f64);
            }
        }
        drop(to);
        let end = stop.wait().map_err(fail)?;
        if end.success() && !stop.stopped() {
            return Ok(());
        }
        let _ = std::fs::remove_file(out);
        Err(fail(std::io::Error::other(format!("ffmpeg: {end}"))))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn word(from: f64, to: f64, text: &str) -> Word {
        Word { from, to, text: text.into() }
    }

    #[test]
    fn words_in_groups() {
        let at = |i: usize| i as f64 * 0.4;
        let text = "Good evening everybody, this is the show. Tonight we talk about antidisestablishmentarianism at length and more";
        let words: Vec<_> = text.split(' ').enumerate().map(|(i, t)| word(at(i), at(i) + 0.35, t)).collect();
        let groups = screens(&words);
        let rows: Vec<String> = groups.iter().map(|g| g.iter().map(|w| w.text.as_str()).collect::<Vec<_>>().join(" ")).collect();
        assert_eq!(rows[..2], ["Good evening everybody,", "this is the show."]);
        assert!(rows.iter().all(|r| r.chars().count() <= 30), "{rows:?}");
        assert_eq!(rows.join(" "), text);
        assert_eq!(screens(&[word(0.0, 0.3, "One"), word(3.0, 3.2, "two")]).len(), 2, "a silence divides");
        assert!(screens(&[]).is_empty());
    }

    #[test]
    fn the_words_change() {
        for size in [Size::new(720, 1280), Size::new(720, 720), Size::new(1280, 720)] {
            let look = Look { station: "Radio Milky Way".into(), accent: [0x22, 0x55, 0xaa], ..Default::default() };
            let words = vec![word(0.0, 0.4, "Welcome"), word(0.5, 0.9, "back,"), word(3.0, 3.4, "everybody!")];
            let mut s = Stage::new(&Short { look, show: "The Morning".into(), words, size, ..Default::default() });
            let levels = [0.4; BANDS];
            let a = s.at(0.2, &levels).pix.clone();
            assert!(s.at(0.6, &levels).pix != a);
            let silent = s.at(2.6, &levels).pix.clone();
            assert!(silent != a && s.at(3.1, &levels).pix != silent && s.at(0.2, &levels).pix == a);
            if let Ok(dir) = std::env::var("SCENES") {
                s.at(0.5, &levels).image().save(format!("{dir}/short-{}x{}.png", size.w, size.h)).unwrap();
            }
        }
    }

    #[test]
    fn a_whole_video() {
        let dir = tempfile::tempdir().unwrap();
        let sound = dir.path().join("a.mp3");
        let made = std::process::Command::new("ffmpeg").args(["-v", "error", "-f", "lavfi", "-i", "sine=d=8", "-b:a", "128k"]).arg(&sound).status().unwrap();
        assert!(made.success());
        let s = Short { size: Size::new(320, 568), audio: sound, from: 2.0, long: 3.0, words: vec![word(0.5, 1.0, "Hello")], ..Default::default() };
        let out = dir.path().join("out.mp4");
        s.render(&out, &Stop::default(), |p| assert!((0.0..=1.0).contains(&p))).unwrap();
        let o = std::process::Command::new("ffprobe").args(["-v", "error", "-show_entries", "stream=codec_name,duration", "-of", "csv=p=0"]).arg(&out).output().unwrap();
        let told = String::from_utf8(o.stdout).unwrap();
        assert!(told.contains("h264,3.0") && told.contains("aac,3.0"), "{told}");
        let long = Short { from: 7.5, ..s };
        assert!(long.render(&out, &Stop::default(), |_| {}).is_err(), "there is less than a second");
    }
}
