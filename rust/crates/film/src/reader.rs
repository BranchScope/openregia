//! Reads the pictures of a video, already at the right size, and gives the one for each moment of the broadcast.

use crate::area::Area;
use crate::frame::Frame;
use crate::program::{Said, Stop, ffmpeg, thread};
use crate::{FPS, make::Located};
use std::io::{Read, Write};
use std::process::{ChildStdin, Stdio};
use std::sync::Arc;
use std::sync::mpsc::{Receiver, Sender, TryRecvError, channel, sync_channel};

pub struct Film {
    from: i64, // the picture of the broadcast where the first one goes
    pics: Receiver<Arc<Frame>>,
    spare: Sender<Arc<Frame>>, // used ones, to be filled again
    last: Option<Arc<Frame>>,
    pub count: i64,
    pub ended: bool,
    stop: Stop,
}

/// Turns pictures into the size and the colors of the video.
fn shape(area: Area, fps: i64, start: &str, whole: bool) -> String {
    let (w, h) = (area.w(), area.h());
    let (way, rest) = if whole {
        ("decrease:force_divisible_by=2", format!("pad={w}:{h}:(ow-iw)/2:(oh-ih)/2"))
    } else {
        ("increase", format!("crop={w}:{h}"))
    };
    format!("fps={fps}{start},scale={w}:{h}:force_original_aspect_ratio={way}:out_color_matrix=bt709:out_range=tv,{rest},setsar=1")
}

/// What turns a recording of the camera into pictures of this size.
pub(crate) fn camera_shape(area: Area, fps: i64) -> String {
    shape(area, fps, ":start_time=0", false)
}

impl Film {
    /// The video of a track, from picture n on.
    pub fn new(c: &Located, area: Area, n: i64, fps: i64) -> Film {
        let from = n + 2 * fps; // two seconds to open the file
        let at = c.at + from as f64 / fps as f64 - c.n as f64 / FPS as f64;
        let mut cmd = ffmpeg(5);
        cmd.args(["-v", "error", "-threads", "2", "-ss", &format!("{at:.3}")]).args(c.input());
        cmd.args(["-map", "0:v:0", "-an", "-sn", "-vf", &shape(area, fps, "", true), "-pix_fmt", "yuv420p", "-f", "rawvideo", "pipe:1"]);
        cmd.stdin(Stdio::null());
        Film::read(from, cmd, area, &Said::default(), |_| {})
    }

    /// The pictures of a recording that is still coming. `feed` writes it.
    pub fn from_camera(area: Area, fps: i64, said: &Said, feed: impl FnOnce(ChildStdin) + Send + 'static) -> Film {
        let mut cmd = ffmpeg(2);
        cmd.args(["-v", "error", "-threads", "2", "-analyzeduration", "500000"]).args(files::from_pipe());
        cmd.args(["-an", "-vf", &camera_shape(area, fps), "-pix_fmt", "yuv420p", "-f", "rawvideo", "pipe:1"]);
        cmd.stdin(Stdio::piped());
        Film::read(0, cmd, area, said, feed)
    }

    /// Starts the program and takes its pictures as they are needed.
    fn read(from: i64, mut cmd: std::process::Command, area: Area, said: &Said, feed: impl FnOnce(ChildStdin) + Send + 'static) -> Film {
        let (tx, pics) = sync_channel(6);
        let (spare, used) = channel::<Arc<Frame>>();
        let (stop, said) = (Stop::default(), said.clone());
        let it = stop.clone();
        thread("film", move || {
            let Ok(mut pipes) = it.start(cmd.stdout(Stdio::piped()), &said) else { return };
            if let Some(i) = pipes.input.take() {
                thread("film-in", move || feed(i));
            }
            let mut out = pipes.output.take().unwrap();
            crate::program::roomy(&out);
            loop {
                let old = used.try_recv().ok().and_then(|p| Arc::try_unwrap(p).ok()); // unless somebody still looks at it
                let mut p = old.unwrap_or_else(|| Frame::new(area.w(), area.h()));
                if out.read_exact(&mut p.pix).is_err() || tx.send(Arc::new(p)).is_err() {
                    break;
                }
            }
            drop((out, tx));
            let _ = it.end();
        });
        Film { from, pics, spare, last: None, count: 0, ended: false, stop }
    }

    /// Moves to picture n, and tells whether there is one to show. Until the next one is ready, the last stays a little longer.
    pub fn go(&mut self, n: i64) -> bool {
        while !self.ended && self.count <= n - self.from {
            match self.pics.try_recv() {
                Ok(p) => {
                    if let Some(old) = self.last.replace(p) {
                        let _ = self.spare.send(old);
                    }
                    self.count += 1;
                }
                Err(TryRecvError::Disconnected) => self.ended = true,
                Err(TryRecvError::Empty) => break,
            }
        }
        n >= self.from && self.last.is_some()
    }

    pub fn last(&self) -> Option<Arc<Frame>> {
        self.last.clone()
    }
}

impl Drop for Film {
    fn drop(&mut self) {
        self.stop.stop();
    }
}

/// Writes until the other side has had enough.
pub(crate) fn pour(mut to: impl Write, mut next: impl FnMut() -> Option<bytes::Bytes>) {
    while let Some(b) = next() {
        if to.write_all(&b).is_err() {
            return;
        }
    }
}
