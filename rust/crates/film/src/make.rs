//! Draws and encodes the pictures of a video.

use crate::camera::Camera;
use crate::h264::{Passing, Repeats, picture_tag};
use crate::look::{Card, Look, Size};
use crate::painter::Painter;
use crate::program::{Said, Stop, ffmpeg, roomy, thread};
use crate::quality::{Quality, threads};
use crate::{Bars, FPS};
use base::Time;
use base::flv::{self, Codec, Tag};
use std::io::{BufReader, Read, Write};
use std::process::Stdio;
use std::sync::Arc;
use std::sync::mpsc::{Receiver, sync_channel};
use std::time::Duration;

/// A moment of the video, without its sound.
#[derive(Clone)]
pub struct Tick {
    pub n: i64,
    pub levels: Option<Bars>,
    /// Where the bars were one step ago and where they are now, for the videos with more pictures.
    pub smooth: Option<Box<[Bars; 2]>>,
    /// Seconds from the beginning of the step, for the same videos.
    pub after: f64,
    /// The moment of the broadcast shown in this frame.
    pub at: Time,
    pub show: Arc<Shown>,
    pub camera: Option<Arc<Camera>>,
}

/// What the encoders must draw, until something changes.
#[derive(Clone, Default)]
pub struct Shown {
    pub version: u64,
    pub look: Look,
    pub card: Card,
    /// Where the track begins inside the file.
    pub start: f64,
    pub clip: Option<Arc<Located>>,
}

/// A video whose position was found by comparing its sound with the one on air.
#[derive(Clone, Debug, PartialEq, serde::Serialize, serde::Deserialize)]
pub struct Located {
    /// A file, or an address of this same computer.
    pub path: String,
    /// Seconds into the file at frame n.
    pub at: f64,
    pub n: i64,
    /// No picture: only the position matters, for the lyrics.
    pub mute: bool,
}

impl Located {
    pub(crate) fn input(&self) -> Vec<String> {
        if self.path.starts_with("http:") { files::input_from(&self.path) } else { files::input(self.path.as_ref()) }
    }
}

impl Tick {
    /// A later moment inside the same step.
    fn later(&self, after: f64) -> Tick {
        Tick { after, at: self.at.plus(after), ..self.clone() }
    }

    /// The number of the picture of this moment, in a video with so many of them in a second.
    pub fn picture(&self, fps: i64) -> i64 {
        ((self.n as f64 / FPS as f64 + self.after) * fps as f64 + 0.01).floor() as i64
    }

    /// How high the bars are at this moment. With more pictures they move at every one of them.
    pub fn bars(&self, fps: i64) -> Option<Bars> {
        match &self.smooth {
            Some(s) if fps > FPS => Some(std::array::from_fn(|i| s[0][i] + (s[1][i] - s[0][i]) * (self.after * FPS as f64) as f32)),
            _ => self.levels,
        }
    }

    /// How far into its file the track is, in this frame.
    pub fn position(&self) -> f64 {
        match &self.show.clip {
            Some(l) => l.at + (self.n - l.n) as f64 / FPS as f64 + self.after,
            None => self.at.since(self.show.card.started) + self.show.start,
        }
    }
}

pub const SOFTWARE: &str = "libx264";
/// The encoders of the graphics cards, from the best one, and at the end the one that uses the processor.
pub const CODECS: [&str; 6] = ["h264_nvenc", "h264_qsv", "h264_amf", "h264_videotoolbox", "h264_vaapi", SOFTWARE];

/// Those of the newer codecs, from the best one. What uses the processor is not among them, because it takes too much of it: it has to
/// be asked for.
pub fn newer(codec: Codec) -> &'static [&'static str] {
    match codec {
        Codec::H264 => &[],
        Codec::Hevc => &["hevc_nvenc", "hevc_qsv", "hevc_amf", "hevc_videotoolbox", "hevc_vaapi"],
        Codec::Av1 => &["av1_nvenc", "av1_qsv", "av1_amf", "av1_vaapi"],
    }
}

/// The codec that an encoder makes.
pub fn family(encoder: &str) -> Codec {
    match encoder {
        "libx265" => Codec::Hevc,
        "libsvtav1" => Codec::Av1,
        _ => Codec::NEWER.into_iter().find(|c| encoder.strip_prefix(c.id()).is_some_and(|rest| rest.starts_with('_'))).unwrap_or_default(),
    }
}

/// How a program of ours wants to receive a video.
pub(crate) const AS_FLV: [&str; 7] = ["-flush_packets", "1", "-flvflags", "no_duration_filesize", "-f", "flv", "pipe:1"];

pub(crate) fn colors(format: &str) -> [&str; 10] {
    ["-pix_fmt", format, "-color_range", "tv", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709"]
}

/// What makes a video without sound. `light` asks for less work: it is for a server that has to do it in place of a computer that
/// went away.
fn encoder(q: &Quality, codec: &str, light: bool) -> Vec<String> {
    let (fps, gop) = (q.fps(), q.gop());
    let kbps = |n: u32| format!("{n}k");
    let mut args = vec![];
    let mut add = |a: &[&str]| args.extend(a.iter().map(|a| a.to_string()));
    add(&["-hide_banner", "-loglevel", "error", "-nostats"]);
    if codec.ends_with("_vaapi") {
        add(&["-vaapi_device", "/dev/dri/renderD128"]);
    }
    add(&["-thread_queue_size", "4", "-probesize", "32", "-analyzeduration", "0"]);
    if q.steady {
        add(&["-f", "rawvideo", "-pix_fmt", "yuv420p", "-video_size", &format!("{}x{}", q.size.w, q.size.h), "-framerate", &fps.to_string()]);
    } else {
        add(&["-f", "ivf"]); // every picture says when it goes: see Repeats
    }
    add(&["-i", "pipe:0", "-an"]);
    // What they already are: otherwise ffmpeg converts them.
    let mut filter = "setparams=range=tv:colorspace=bt709:color_primaries=bt709:color_trc=bt709".to_string();
    let (mut format, gops) = ("yuv420p", format!("expr:gte(t,n_forced*{})", gop / fps));
    let ahead;
    let how: Vec<&str> = match codec {
        "h264_nvenc" | "hevc_nvenc" | "av1_nvenc" => {
            ahead = (fps / 3).to_string();
            let quality = ["-preset", "p5", "-tune", "hq", "-rc", "vbr", "-spatial-aq", "1", "-temporal-aq", "1", "-rc-lookahead", &ahead];
            [&quality[..], &["-no-scenecut", "1", "-forced-idr", "1"]].concat()
        }
        "h264_qsv" | "hevc_qsv" | "av1_qsv" => {
            format = "nv12";
            vec!["-preset", "slower", "-forced_idr", "1"]
        }
        "h264_amf" => vec!["-usage", "transcoding", "-quality", "quality", "-rc", "vbr_peak", "-vbaq", "1", "-forced_idr", "1"],
        // Without forced_idr, which the older versions of ffmpeg do not have here.
        "hevc_amf" => vec!["-usage", "transcoding", "-quality", "quality", "-rc", "vbr_peak", "-vbaq", "1"],
        "av1_amf" => vec!["-usage", "transcoding", "-quality", "quality", "-rc", "vbr_peak", "-aq_mode", "caq"],
        "h264_videotoolbox" => vec!["-realtime", "1", "-allow_sw", "1"],
        "hevc_videotoolbox" => vec!["-realtime", "1"],
        "libx265" => {
            ahead = format!("log-level=error:bframes=0:scenecut=0:open-gop=0:rc-lookahead={}", 5 * fps / FPS);
            vec!["-preset", "superfast", "-forced-idr", "1", "-x265-params", &ahead]
        }
        "libsvtav1" => vec!["-preset", "11", "-svtav1-params", "pred-struct=1:rc=2:scd=0"],
        "h264_vaapi" | "hevc_vaapi" | "av1_vaapi" => {
            filter += ",format=nv12,hwupload";
            format = "vaapi";
            vec!["-rc_mode", "VBR"]
        }
        _ => {
            // Looking half a second ahead gives the quality of a slower preset for the price of this one.
            let n = if q.steady {
                15
            } else if light {
                5
            } else {
                10
            };
            ahead = format!("rc-lookahead={}:mbtree=1{}", n * fps / FPS, if q.steady { ":nal-hrd=cbr:force-cfr=1" } else { "" });
            vec!["-preset", if light { "ultrafast" } else { "superfast" }, "-x264-params", &ahead, "-sc_threshold", "0"]
        }
    };
    add(&["-vf", &filter, "-fps_mode", "passthrough", "-enc_time_base:v", &format!("1:{fps}"), "-force_key_frames", &gops]);
    add(&["-c:v", codec, "-bf", "0"]);
    match family(codec) {
        Codec::H264 => add(&["-profile:v", "high"]),
        Codec::Hevc => add(&["-profile:v", "main"]),
        // YouTube wants a picture this large in at least two columns. Where nothing is written the card does it as it wants.
        Codec::Av1 if q.size.w * q.size.h >= 3840 * 2160 => match codec {
            "av1_nvenc" => add(&["-tile-columns", "2"]),
            "av1_qsv" => add(&["-tile_cols", "2"]),
            "av1_vaapi" => add(&["-tiles", "2x1"]),
            _ => {}
        },
        Codec::Av1 => {}
    }
    add(&how);
    if codec == SOFTWARE {
        add(&["-keyint_min", &gop.to_string(), "-threads", &threads(q.size).to_string()]);
    }
    add(&["-g", &gop.to_string(), "-b:v", &kbps(q.video), "-bufsize", &kbps(q.burst())]);
    if codec != "libsvtav1" {
        add(&["-maxrate", &kbps(q.video)]); // that one does not take a limit together with a rate
    }
    add(&colors(format));
    add(&AS_FLV);
    args
}

/// A picture ready to go, or what says how to read the ones after it.
#[derive(Clone, Debug)]
pub enum Made {
    Setup(Tag),
    /// With its number in the video.
    Picture(i64, Tag),
}

/// Gives a picture its moment, and to a complete one what is needed to read it: the pictures before it may be the work of somebody
/// else. The newer codecs have only one who makes them, from the beginning to the end.
pub fn dressed(t: &Tag, at: i64, setup: &[u8]) -> Tag {
    if t.codec() != Some(Codec::H264) {
        return t.moved(at);
    }
    let c = t.content();
    picture_tag(c[0], 1, at, &[if t.whole() { setup } else { &[] }, &c[5..]])
}

/// The beginning of a stream of plain pictures, each with its own time.
fn ivf(s: Size, fps: i64) -> Vec<u8> {
    let mut b = b"DKIF\x00\x00\x20\x00I420".to_vec();
    b.extend_from_slice(&(s.w as u16).to_le_bytes());
    b.extend_from_slice(&(s.h as u16).to_le_bytes());
    b.extend_from_slice(&(fps as u32).to_le_bytes());
    b.extend_from_slice(&1u32.to_le_bytes());
    b.extend_from_slice(&[0; 8]);
    b
}

/// What goes before every picture.
fn ivf_heading(size: usize, n: i64) -> [u8; 12] {
    let mut b = [0; 12];
    b[..4].copy_from_slice(&(size as u32).to_le_bytes());
    b[4..].copy_from_slice(&n.to_le_bytes());
    b
}

/// Makes the pictures and sends them to the encoder, except those that would be the same as the one before. The first moment that
/// arrives is the one in which that picture of the video begins.
fn draw(q: &Quality, ticks: Receiver<Tick>, first: i64, same: &Repeats, mut to: impl Write) -> std::io::Result<()> {
    let fps = q.fps();
    let mut p = Painter::new(q.size, fps);
    if !q.steady {
        to.write_all(&ivf(q.size, fps))?;
    }
    let (mut step, mut n, mut begun) = (q.step(first), first, false);
    for now in ticks {
        // The pictures that begin in this step.
        while n * FPS < (step + 1) * fps {
            let t = now.later(n as f64 / fps as f64 - step as f64 / FPS as f64);
            let calm = n % 2 == 1 && begun && p.calm(&t);
            if calm && !q.steady {
                same.skip(n - first);
                n += 1;
                continue;
            }
            let pic = if calm { p.again() } else { p.paint(&t) };
            begun = true;
            if !q.steady {
                to.write_all(&ivf_heading(pic.pix.len(), n - first))?;
            }
            to.write_all(&pic.pix)?;
            n += 1;
        }
        step += 1;
    }
    Ok(())
}

/// Draws and encodes the moments that arrive, from the one in which that picture begins, until they end or something goes wrong. It
/// works in the thread that calls it.
pub fn make(q: Quality, codec: &str, light: bool, first: i64, ticks: Receiver<Tick>, stop: &Stop, said: &Said, mut out: impl FnMut(Made) -> bool) -> std::io::Result<()> {
    let mut c = ffmpeg(5);
    let mut pipes = stop.start(c.args(encoder(&q, codec, light)).stdin(Stdio::piped()).stdout(Stdio::piped()), said)?;
    let input = pipes.input.take().unwrap();
    roomy(&input);
    let same = Arc::new(Repeats::new(q.fps()));
    let (mine, it) = (same.clone(), stop.clone());
    thread("video-draw", move || {
        // The encoder hears that the pictures are over also when drawing one of them went wrong.
        if let Err(e) = draw(&q, ticks, first, &mine, input)
            && !it.stopped()
            && e.kind() != std::io::ErrorKind::BrokenPipe
        {
            tracing::error!("the pictures of a video did not reach the encoder: {e}");
        }
    });
    let mut r = BufReader::with_capacity(1 << 16, pipes.output.take().unwrap());
    let (mut passing, mut base, mut going) = (Passing::default(), None, true);
    if r.read_exact(&mut [0; flv::OPENING.len()]).is_ok() {
        while going && let Ok(tag) = flv::read(&mut r) {
            if tag.kind() != flv::PICTURE || !tag.setup() && !tag.shown() {
                continue;
            }
            same.pass(&mut passing, tag, |t| {
                let p = if t.setup() {
                    Made::Setup(t)
                } else {
                    let at = t.at() - *base.get_or_insert(t.at());
                    Made::Picture(first + (at as f64 * q.fps() as f64 / 1000.0).round() as i64, t)
                };
                going = going && out(p);
            });
        }
    }
    drop(r);
    let ended = stop.stopped() || !going;
    let status = if ended { stop.end() } else { stop.wait() }?;
    if status.success() || ended { Ok(()) } else { Err(std::io::Error::other(format!("ffmpeg: {status}"))) }
}

/// Makes a second of video with an encoder, to see if it works on this computer.
pub fn attempt(codec: &str) -> Result<(), String> {
    let q = Quality { size: Size::new(1280, 720), video: 3000, audio: 128, steady: true, ..Default::default() };
    let (tx, ticks) = sync_channel(FPS as usize);
    let show = Arc::new(Shown { card: Card { title: "OpenRegia".into(), ..Default::default() }, ..Default::default() });
    for n in 0..FPS {
        let _ = tx.send(Tick { n, levels: None, smooth: None, after: 0.0, at: Time::now(), show: show.clone(), camera: None });
    }
    drop(tx);
    let (stop, said) = (Stop::default(), Said::default());
    let late = stop.clone();
    let (done, wait) = std::sync::mpsc::channel::<()>();
    thread("video-late", move || {
        if wait.recv_timeout(Duration::from_secs(30)) == Err(std::sync::mpsc::RecvTimeoutError::Timeout) {
            late.stop();
        }
    });
    let mut made = 0;
    let end = make(q, codec, false, 0, ticks, &stop, &said, |p| {
        made += matches!(p, Made::Picture(_, t) if t.codec() == Some(family(codec))) as i64;
        true
    });
    drop(done);
    if made < FPS - 3 {
        return Err(format!("{codec}: {made} pictures. {} {}", said.text(), end.err().map(|e| e.to_string()).unwrap_or_default()));
    }
    Ok(())
}

/// Makes a few seconds of video out of one picture. The first piece says how to read the ones after it.
pub fn still(q: &Quality, f: &crate::frame::Frame, seconds: i64) -> Result<Vec<Tag>, String> {
    let q = *q;
    let (stop, said) = (Stop::default(), Said::default());
    let fail = |e: String| format!("the video could not be prepared: {e} {}", said.text());
    let mut c = ffmpeg(5);
    let mut pipes = stop.start(c.args(encoder(&q, SOFTWARE, false)).stdin(Stdio::piped()).stdout(Stdio::piped()), &said).map_err(|e| fail(e.to_string()))?;
    let mut to = pipes.input.take().unwrap();
    let mut data = Vec::with_capacity(f.pix.len() + 12);
    data.extend_from_slice(&[0; 12]);
    data.extend_from_slice(&f.pix);
    thread("video-still", move || {
        if !q.steady && to.write_all(&ivf(q.size, q.fps())).is_err() {
            return;
        }
        for i in 0..seconds * q.fps() {
            let size = data.len() - 12;
            data[..12].copy_from_slice(&ivf_heading(size, i));
            if to.write_all(&data[if q.steady { 12 } else { 0 }..]).is_err() {
                return;
            }
        }
    });
    let mut r = BufReader::with_capacity(1 << 16, pipes.output.take().unwrap());
    let mut out = vec![];
    if r.read_exact(&mut [0; flv::OPENING.len()]).is_ok() {
        while let Ok(t) = flv::read(&mut r) {
            if t.kind() == flv::PICTURE && (t.setup() || t.shown()) {
                out.push(t);
            }
        }
    }
    let end = stop.wait().map_err(|e| fail(e.to_string()))?;
    if !end.success() || out.len() < 2 || !out[0].setup() || !out[1].whole() {
        return Err(fail(end.to_string()));
    }
    Ok(out)
}
