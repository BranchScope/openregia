//! The devices that draw the video by themselves receive the camera alone, as soon as it is filmed, and show each picture when they
//! hear the sound that goes with it. It arrives before that sound does, so even a few words are seen from the first to the last,
//! and the server does not have to draw and encode the whole video for them.

use crate::FPS;
use crate::area::area;
use crate::camera::{Camera, Take};
use crate::program::{ffmpeg, thread};
use crate::reader::{camera_shape, pour};
use base::{Time, flv};
use bytes::Bytes;
use std::io::{BufReader, Read};
use std::process::Stdio;
use std::sync::{Arc, Mutex};
use std::time::Duration;

/// One picture of the camera, or what a decoder must know before the ones that follow.
#[derive(Clone, Debug, PartialEq)]
pub struct Shot {
    /// Seconds, by the clock of the camera.
    pub at: f64,
    /// Complete: a decoder can begin here.
    pub key: bool,
    pub setup: bool,
    /// H.264, each piece after its length.
    pub data: Bytes,
}

pub const WIDTH: i32 = 1280;
pub const HEIGHT: i32 = 720;
const KBPS: &str = "2000k";
const KEPT: f64 = 25.0; // seconds: nobody hears the radio later than this

/// Encodes the recordings of a camera once, for all the devices.
#[derive(Default)]
pub struct Reel(Mutex<State>);

#[derive(Default)]
struct State {
    on: bool,
    list: Vec<Shot>,
    gone: usize, // shots no longer kept
}

impl State {
    /// The last place from which one can begin and see that moment.
    fn from(&self, at: f64) -> usize {
        self.list.iter().rposition(|x| x.setup && x.at <= at).unwrap_or(0)
    }
}

impl Reel {
    fn add(&self, x: Shot) {
        let mut s = self.0.lock().unwrap();
        let (key, at) = (x.key, x.at);
        s.list.push(x);
        if key && at - s.list[0].at > KEPT * 1.5 {
            let from = s.from(at - KEPT); // from a complete picture, with what comes before it
            s.gone += from;
            s.list.drain(..from);
        }
    }
}

impl Camera {
    /// The pictures from number n on, and the number of the next one. `changes` tells when there is something new.
    pub fn shots(self: &Arc<Self>, n: usize) -> (Vec<Shot>, usize) {
        let mut s = self.reel.0.lock().unwrap();
        if !s.on {
            s.on = true;
            let c = self.clone();
            thread("camera-reel", move || c.roll());
        }
        let from = n.saturating_sub(s.gone).min(s.list.len());
        (s.list[from..].to_vec(), s.gone + s.list.len())
    }

    /// Changes together with the shots and with the script.
    pub fn changes(&self) -> tokio::sync::watch::Receiver<u64> {
        self.news.subscribe()
    }

    /// The number of the shot from which who hears a moment of the broadcast must begin.
    pub fn begin(&self, moment: Option<Time>) -> usize {
        let at = self.script().zero.zip(moment).map_or(-1.0, |(zero, m)| m.since(zero));
        let s = self.reel.0.lock().unwrap();
        s.gone + s.from(at)
    }

    /// Encodes one recording after the other.
    fn roll(&self) {
        let mut last = -1.0;
        while !self.closed() {
            let (now, over) = self.heard_until();
            if let Some(t) = self.after(last, now).first() {
                last = t.at;
                self.roll_one(t);
                continue;
            }
            if over {
                return;
            }
            if last < 0.0 {
                self.again(); // the one there is began too long ago
            }
            std::thread::sleep(Duration::from_millis(60));
        }
    }

    fn roll_one(&self, t: &Arc<Take>) {
        let stop = self.program();
        let mut c = ffmpeg(3);
        c.args(["-v", "error", "-threads", "2", "-analyzeduration", "500000"]).args(files::from_pipe());
        let gop = FPS.to_string();
        c.args(["-an", "-vf", &camera_shape(area(0, 0, WIDTH, HEIGHT), FPS)]);
        c.args(["-c:v", "libx264", "-preset", "superfast", "-tune", "zerolatency", "-profile:v", "main", "-threads", "2"]);
        c.args(["-g", &gop, "-keyint_min", &gop, "-sc_threshold", "0", "-b:v", KBPS, "-maxrate", KBPS, "-bufsize", KBPS]);
        c.args(crate::make::colors("yuv420p")).args(crate::make::AS_FLV);
        let Ok(mut pipes) = stop.start(c.stdin(Stdio::piped()).stdout(Stdio::piped()), &self.said) else { return };
        let (input, pieces) = (pipes.input.take().unwrap(), t.pieces());
        thread("camera-in", move || pour(input, pieces));
        let mut r = BufReader::with_capacity(1 << 16, pipes.output.take().unwrap());
        let mut setup = Bytes::new();
        if r.read_exact(&mut [0; flv::OPENING.len()]).is_ok() {
            while let Ok(tag) = flv::read(&mut r) {
                let Some(s) = shot(&tag, t.at) else { continue };
                if s.setup {
                    setup = s.data;
                    continue;
                }
                if s.key {
                    // Each second can be the first one for somebody.
                    self.reel.add(Shot { at: s.at, key: false, setup: true, data: setup.clone() });
                }
                self.reel.add(s);
                self.news.send_modify(|n| *n += 1);
            }
        }
        let _ = stop.end();
    }
}

/// Reads a picture out of a piece of FLV.
fn shot(tag: &flv::Tag, from: f64) -> Option<Shot> {
    let c = tag.content();
    if tag.kind() != flv::PICTURE || c.len() < 6 || c[1] > 1 {
        return None;
    }
    Some(Shot { at: from + tag.at() as f64 / 1000.0, key: c[0] >> 4 == 1, setup: c[1] == 0, data: tag.0.slice(16..tag.0.len() - 4) })
}
