//! What is done to files of sound and pictures: read, study, convert, cut. The work is of ffmpeg, which takes only the processor time
//! that nobody else wants: studying new music must never disturb what is on air.

mod cut;
mod demo;
mod id3;
mod input;
mod ladder;
pub mod tempo;
pub mod twin;

pub use cut::{Cut, take_out, tidy};
pub use demo::{DemoTrack, demo_jingle, demo_tracks};
pub use input::{from_pipe, input, input_from};
pub use ladder::{COPIES, PIECE, Pieces, SOUND, heaviest, still, two_copies, weight};
pub use tempo::{Tempo, measure, near_keys};

use base::{Message, err};
use input::{file, picture};
use regex::Regex;
use serde::{Deserialize, Serialize};
use std::collections::HashMap;
use std::ffi::OsStr;
use std::fmt;
use std::path::Path;
use std::process::Stdio;
use std::sync::LazyLock;
use std::time::Duration;
use tokio::io::AsyncReadExt;
use tokio::process::Command;

/// The program that makes AAC sound: see `sound/aac.c`. At 320 kbps the encoder of ffmpeg takes as much of the processor as the
/// picture of a video.
pub const AAC: &str = "/opt/aac/aac";

#[derive(Clone, Debug, PartialEq)]
pub enum Fail {
    /// Written for people.
    Said(Message),
    /// What the program said.
    Other(String),
}

impl fmt::Display for Fail {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Fail::Said(m) => write!(f, "{}", m.say("en")),
            Fail::Other(s) => write!(f, "{s}"),
        }
    }
}

impl std::error::Error for Fail {}

impl From<std::io::Error> for Fail {
    fn from(e: std::io::Error) -> Fail {
        Fail::Other(e.to_string())
    }
}

impl From<Message> for Fail {
    fn from(m: Message) -> Fail {
        Fail::Said(m)
    }
}

pub type Result<T> = std::result::Result<T, Fail>;

fn mime_by_ending(ending: &str) -> Option<&'static str> {
    Some(match ending {
        "mp3" => "audio/mpeg",
        "m4a" | "mp4" => "audio/mp4",
        "aac" => "audio/aac",
        "ogg" | "oga" | "opus" => "audio/ogg",
        "flac" => "audio/flac",
        "wav" => "audio/wav",
        "aif" | "aiff" => "audio/aiff",
        "wma" => "audio/x-ms-wma",
        "wv" => "audio/x-wavpack",
        "mpc" => "audio/x-musepack",
        "ape" => "audio/x-ape",
        "m4v" => "video/mp4",
        "mov" => "video/quicktime",
        "mkv" => "video/x-matroska",
        "webm" => "video/webm",
        _ => return None,
    })
}

/// The ending of a name, in lower case and without the dot.
pub fn ending(p: &str) -> String {
    let name = p.rsplit('/').next().unwrap_or(p);
    name.rsplit_once('.').map_or(String::new(), |x| x.1.to_lowercase())
}

pub fn is_audio(p: &str) -> bool {
    mime_by_ending(&ending(p)).is_some()
}

pub fn mime(p: &str) -> &'static str {
    mime_by_ending(&ending(p)).unwrap_or("application/octet-stream")
}

/// A program that takes only the time nobody else wants. It ends with whoever was waiting for it.
pub fn quietly(name: &str) -> Command {
    let mut c = Command::new("nice");
    c.args(["-n", "19", name]).stdin(Stdio::null()).kill_on_drop(true);
    c
}

/// Runs a program to its end, and gives back what it wrote. The error is its last line.
pub async fn run<S: AsRef<OsStr>>(name: &str, limit: Duration, args: impl IntoIterator<Item = S>) -> Result<(Vec<u8>, Vec<u8>)> {
    let mut c = quietly(name);
    c.args(args);
    finish(name, limit, c).await
}

async fn finish(name: &str, limit: Duration, mut c: Command) -> Result<(Vec<u8>, Vec<u8>)> {
    let out = tokio::time::timeout(limit, c.output()).await.map_err(|_| Fail::Other(format!("{name}: it took too long")))??;
    if out.status.success() {
        return Ok((out.stdout, out.stderr));
    }
    let said = String::from_utf8_lossy(&out.stderr);
    let last = said.trim().rsplit('\n').next().unwrap_or_default();
    let last = &last[..last.floor_char_boundary(300)];
    Err(Fail::Other(if last.is_empty() { format!("{name}: {}", out.status) } else { format!("{name}: {last}") }))
}

const MINUTE: Duration = Duration::from_secs(60);

/// Puts together arguments of different kinds.
macro_rules! args {
    ($($x:expr),* $(,)?) => {{
        let mut v: Vec<String> = vec![];
        $(v.extend($crate::Args::list($x));)*
        v
    }};
}
pub(crate) use args;

pub(crate) trait Args {
    fn list(self) -> Vec<String>;
}
impl Args for &str {
    fn list(self) -> Vec<String> {
        self.split_whitespace().map(String::from).collect()
    }
}
impl Args for String {
    fn list(self) -> Vec<String> {
        vec![self]
    }
}
impl Args for Vec<String> {
    fn list(self) -> Vec<String> {
        self
    }
}

#[derive(Clone, Debug, Default)]
pub struct Info {
    pub duration: f64,
    /// Names in lower case.
    pub tags: HashMap<String, String>,
    pub has_art: bool,
    /// Moving pictures, not a cover.
    pub has_video: bool,
    pub codec: String,
    /// The stream that the cover is in.
    cover: i64,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Probed {
    format: Whole,
    streams: Vec<Stream>,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Whole {
    duration: String,
    bit_rate: String,
    tags: HashMap<String, String>,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Stream {
    index: i64,
    codec_type: String,
    codec_name: String,
    duration: String,
    tags: HashMap<String, String>,
    avg_frame_rate: String,
    disposition: HashMap<String, i64>,
    sample_rate: String,
    channels: i64,
    bits_per_sample: i64,
    bits_per_raw_sample: String,
    bit_rate: String,
}

async fn ffprobe(p: &Path, limit: Duration, what: &str) -> Result<Probed> {
    let (out, _) = run("ffprobe", limit, args!["-v error -format_whitelist", input::SOUNDS, "-protocol_whitelist file", what, "-of json", file(p)]).await?;
    serde_json::from_slice(&out).map_err(|e| Fail::Other(e.to_string()))
}

/// Reads what a file says of itself.
pub async fn probe(p: &Path) -> Result<Info> {
    let r = ffprobe(p, MINUTE, "-show_format -show_streams").await?;
    let mut i = Info { duration: r.format.duration.parse().unwrap_or(0.0), ..Info::default() };
    let lower = |t: HashMap<String, String>| t.into_iter().map(|(k, v)| (k.to_lowercase(), v));
    for s in r.streams {
        match &*s.codec_type {
            "audio" if i.codec.is_empty() => {
                i.codec = s.codec_name;
                if i.duration == 0.0 {
                    i.duration = s.duration.parse().unwrap_or(0.0);
                }
                i.tags.extend(lower(s.tags)); // Ogg and Opus keep the tags in the stream
            }
            "video" => {
                let cover = s.disposition.get("attached_pic") == Some(&1) || matches!(&*s.codec_name, "mjpeg" | "png" | "gif") || s.avg_frame_rate.starts_with("0/");
                if !cover {
                    i.has_video = true;
                } else if !i.has_art {
                    (i.has_art, i.cover) = (true, s.index);
                }
            }
            _ => {}
        }
    }
    i.tags.extend(lower(r.format.tags));
    let path = p.to_path_buf();
    let (artist, artists) = tokio::task::spawn_blocking(move || id3::artists(&path)).await.unwrap_or_default();
    for (k, l) in [("artist", artist), ("artists", artists)] {
        if l.len() > 1 {
            i.tags.insert(k.into(), l.join(";"));
        }
    }
    if i.codec.is_empty() {
        return Err(err("the_file_has_no_audio", &[]).into());
    }
    if i.duration <= 0.0 {
        // FLAC without a length in its header: it is measured by decoding.
        i.duration = decoded_length(p).await.unwrap_or(0.0);
    }
    if i.duration <= 0.0 {
        return Err(err("no_length_the_file_is_empty", &[]).into());
    }
    Ok(i)
}

/// How the sound of a file is stored.
#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct Format {
    pub codec: String,
    pub kbps: i64,
    pub rate: i64,
    pub channels: i64,
    /// Of each sample, 0 where it makes no sense.
    pub bits: i64,
    pub lossless: bool,
}

pub async fn format_of(p: &Path) -> Result<Format> {
    let what = "-select_streams a:0 -show_entries stream=codec_name,sample_rate,channels,bits_per_sample,bits_per_raw_sample,bit_rate:format=bit_rate";
    let mut r = ffprobe(p, MINUTE / 2, what).await?;
    if r.streams.is_empty() {
        return Err(err("the_file_has_no_audio", &[]).into());
    }
    let s = r.streams.swap_remove(0);
    let number = |s: &str| s.parse::<i64>().unwrap_or(0);
    let plain = s.codec_name.starts_with("pcm_");
    let bps = Some(number(&s.bit_rate)).filter(|n| *n > 0).unwrap_or(number(&r.format.bit_rate));
    Ok(Format {
        lossless: plain || matches!(&*s.codec_name, "flac" | "alac" | "wavpack" | "ape"),
        codec: if plain { "wav".into() } else { s.codec_name },
        kbps: (bps + 500) / 1000,
        rate: number(&s.sample_rate),
        channels: s.channels,
        bits: Some(number(&s.bits_per_raw_sample)).filter(|n| *n > 0).unwrap_or(s.bits_per_sample),
    })
}

async fn decoded_length(p: &Path) -> Result<f64> {
    let (out, _) = run("ffmpeg", 5 * MINUTE, args!["-v error", input(p), "-vn -f null -progress pipe:1 -"]).await?;
    let out = String::from_utf8_lossy(&out);
    Ok(out.lines().filter_map(|l| l.strip_prefix("out_time_us=")?.trim().parse::<f64>().ok()).next_back().unwrap_or(0.0) / 1e6)
}

/// Saves the cover that is inside a file. A video has none: a moment of it will do.
pub async fn extract_art(src: &Path, dst: &Path, i: &Info) -> Result<()> {
    // Seeking, even to zero, skips the cover of the files whose sound starts a little later.
    let from = if i.has_art { args![input(src), "-map", format!("0:{}", i.cover)] } else { args!["-ss", format!("{:.1}", i.duration / 4.0), input(src), "-map 0:v:0"] };
    let small = "scale='min(1200,iw)':'min(1200,ih)':force_original_aspect_ratio=decrease";
    run("ffmpeg", MINUTE, args!["-v error -y", from, "-an -frames:v 1 -vf", small, "-f image2 -c:v mjpeg -q:v 3", file(dst)]).await?;
    Ok(())
}

/// What an uploaded picture becomes.
#[derive(Clone, Copy, PartialEq)]
pub enum Picture {
    Jpeg,
    /// It keeps transparency.
    Png,
    /// This too, in a file as small as a JPEG.
    WebP,
}

/// Makes a clean picture out of whatever was uploaded, no larger than `most`.
pub async fn clean_picture(src: &Path, dst: &Path, most: u32, kind: Picture) -> Result<()> {
    let codec = match kind {
        Picture::Jpeg => "mjpeg -q:v 3",
        Picture::Png => "png",
        Picture::WebP => "libwebp -quality 86",
    };
    let small = format!("scale='min({most},iw)':'min({most},ih)':force_original_aspect_ratio=decrease");
    run("ffmpeg", MINUTE, args!["-v error -y", picture(src), "-frames:v 1 -vf", small, "-f image2 -c:v", codec, file(dst)]).await?;
    Ok(())
}

#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct Analysis {
    /// LUFS, and dBFS.
    pub loudness: f64,
    pub true_peak: f64,
    pub cue_in: f64,
    pub cue_out: f64,
}

static LOUDNESS: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"I:\s+(-?[\d.]+|-inf|nan) LUFS").unwrap());
static PEAK: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"Peak:\s+(-?[\d.]+|-inf|nan) dBFS").unwrap());
static QUIET_FROM: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"silence_start: (-?[\d.]+)").unwrap());
static QUIET_TO: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"silence_end: (-?[\d.]+)").unwrap());

fn numbers(r: &Regex, s: &str) -> Vec<f64> {
    r.captures_iter(s).filter_map(|c| c[1].parse().ok()).collect()
}

/// Measures how loud a file sounds (EBU R128), and the silence at its two ends, in one pass.
pub async fn analyze(p: &Path, duration: f64) -> Result<Analysis> {
    let look = "-vn -af silencedetect=noise=-48dB:d=0.25,ebur128=peak=true:framelog=quiet -f null -";
    let (_, said) = run("ffmpeg", 15 * MINUTE, args!["-hide_banner -nostats", input(p), look]).await?;
    Ok(read_analysis(&String::from_utf8_lossy(&said), duration))
}

/// Listens to a stream for a while and says how loud it is, in LUFS.
pub async fn hear(address: &str, seconds: f64) -> Result<f64> {
    let limit = Duration::from_secs_f64(seconds + 20.0);
    let a = args![
        "-hide_banner -nostats -user_agent OpenRegia-checkup-bot -i",
        address.to_string(),
        "-t",
        format!("{seconds:.1}"),
        "-vn -af ebur128=framelog=quiet -f null -"
    ];
    let (_, said) = run("ffmpeg", limit, a).await?;
    numbers(&LOUDNESS, &String::from_utf8_lossy(&said)).pop().ok_or_else(|| Fail::Other("no sound".into()))
}

fn read_analysis(s: &str, duration: f64) -> Analysis {
    let last = |r| numbers(r, s).pop().filter(|v| v.is_finite());
    let mut a = Analysis { loudness: last(&LOUDNESS).unwrap_or(-16.0), true_peak: last(&PEAK).unwrap_or(0.0), cue_in: 0.0, cue_out: duration };
    let (starts, ends) = (numbers(&QUIET_FROM, s), numbers(&QUIET_TO, s));
    if starts.first().is_some_and(|s| *s <= 0.05)
        && let Some(e) = ends.first()
    {
        a.cue_in = (e - 0.05).max(0.0);
    }
    if let Some(l) = starts.last()
        && (ends.len() < starts.len() || ends.last().is_some_and(|e| *e >= duration - 0.1))
    {
        a.cue_out = duration.min(l + 0.15);
    }
    if a.cue_out - a.cue_in < f64::min(3.0, duration / 2.0) {
        // A track that is almost all silence: leave it alone.
        (a.cue_in, a.cue_out) = (0.0, duration);
    }
    a
}

/// The samples of a file, one channel of 16 bits, as they are decoded.
pub(crate) async fn samples(p: &Path, rate: u32, most_seconds: u32, mut each: impl FnMut(&[i16])) -> Result<()> {
    let mut c = quietly("ffmpeg");
    c.args(args!["-v error -t", most_seconds.to_string(), input(p), "-vn -ac 1 -ar", rate.to_string(), "-f s16le -"]);
    let mut child = c.stdout(Stdio::piped()).stderr(Stdio::null()).spawn()?;
    let mut out = child.stdout.take().ok_or_else(|| Fail::Other("no output".into()))?;
    let (mut b, mut have) = (vec![0; 1 << 16], 0);
    loop {
        let n = out.read(&mut b[have..]).await?;
        if n == 0 {
            break;
        }
        have += n;
        let s: Vec<i16> = b[..have & !1].chunks_exact(2).map(|x| i16::from_le_bytes([x[0], x[1]])).collect();
        each(&s);
        if have & 1 == 1 {
            b[0] = b[have - 1];
        }
        have &= 1;
    }
    let done = child.wait().await?;
    if done.success() { Ok(()) } else { Err(Fail::Other(format!("ffmpeg: {done}"))) }
}

/// The peaks, from 0 to 100, that draw the shape of a track.
pub async fn waveform(p: &Path, points: usize, duration: f64) -> Result<Vec<i64>> {
    const RATE: u32 = 8000;
    let per = ((duration * RATE as f64) as usize / points).max(1);
    let (mut out, mut peak, mut n) = (Vec::with_capacity(points + 1), 0i64, 0);
    samples(p, RATE, 24 * 3600, |s| {
        for v in s {
            peak = peak.max((*v as i64).abs());
            n += 1;
            if n == per {
                out.push(peak * 100 / 32768);
                (peak, n) = (0, 0);
            }
        }
    })
    .await?;
    if n > 0 {
        out.push(peak * 100 / 32768);
    }
    Ok(out)
}

/// Rewrites some tags and keeps all the others (ReplayGain, MusicBrainz, dates…). The result is another file.
pub async fn write_tags(src: &Path, dst: &Path, tags: &[(String, String)], art: Option<&Path>) -> Result<()> {
    let kind = ending(&src.to_string_lossy());
    let in_stream = matches!(&*kind, "ogg" | "oga" | "opus");
    let art = art.filter(|_| matches!(&*kind, "mp3" | "m4a" | "flac"));
    let mut a = args!["-v error -y", input(src)];
    match art {
        Some(p) => a.extend(args![picture(p), "-map 0:a -map 1:v"]),
        None => a.extend(args!["-map 0"]),
    }
    a.extend(args!["-c copy -map_metadata 0"]);
    if art.is_some() {
        a.extend(args!["-disposition:v:0 attached_pic -metadata:s:v", "title=Album cover".to_string(), "-metadata:s:v", "comment=Cover (front)".to_string()]);
    }
    if kind == "mp3" {
        a.extend(args!["-id3v2_version 3 -write_id3v1 1"]);
    }
    for (k, v) in tags {
        a.extend(args![if in_stream { "-metadata:s:a:0" } else { "-metadata" }, format!("{k}={v}")]);
    }
    a.push(file(dst));
    run("ffmpeg", 5 * MINUTE, a).await?;
    match (probe(src).await, probe(dst).await) {
        (Ok(x), Ok(y)) if (x.duration - y.duration).abs() <= 1.0 => Ok(()),
        _ => {
            let _ = tokio::fs::remove_file(dst).await;
            Err(err("the_rewritten_file_is_damaged", &[]).into())
        }
    }
}

/// Moves the sound of a file into another kind of file, without compressing it again.
pub async fn rewrap(src: &Path, dst: &Path) -> Result<()> {
    run("ffmpeg", 5 * MINUTE, args!["-v error -y", input(src), "-vn -map 0:a:0 -c copy", file(dst)]).await?;
    Ok(())
}

/// The arguments of ffmpeg, the ending and the kind of a format of the streams.
pub fn codec(format: &str, kbps: i64) -> (Vec<String>, &'static str, &'static str) {
    let rate = format!("{}k", kbps.max(32));
    let (name, ends, ext, mime) = match format {
        "aac" | "aacplus" => ("-c:a aac -b:a", "-f adts", "aac", "audio/aac"),
        "ogg" => ("-c:a libvorbis -b:a", "-f ogg", "ogg", "audio/ogg"),
        "opus" => ("-c:a libopus -b:a", "-f ogg", "opus", "audio/ogg"),
        "flac" => return (args!["-c:a flac -f ogg"], "flac", "audio/ogg"),
        _ => ("-c:a libmp3lame -b:a", "-f mp3", "mp3", "audio/mpeg"),
    };
    (args![name, rate, ends], ext, mime)
}

pub async fn convert(src: &Path, dst: &Path, format: &str, kbps: i64) -> Result<()> {
    let hz = if format == "opus" { "48000" } else { "44100" };
    run("ffmpeg", 20 * MINUTE, args!["-v error -y", input(src), "-vn -ar", hz, "-ac 2", codec(format, kbps).0, file(dst)]).await?;
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn analysis() {
        let log = "[silencedetect @ 0x1] silence_start: 0\n[silencedetect @ 0x1] silence_end: 1.5 | silence_duration: 1.5\n[silencedetect @ 0x1] silence_start: 60.2\n[silencedetect @ 0x1] silence_end: 61 | silence_duration: 0.8\n[silencedetect @ 0x1] silence_start: 175\n  Integrated loudness:\n    I:         -9.4 LUFS\n  True peak:\n    Peak:        0.6 dBFS";
        let a = read_analysis(log, 180.0);
        assert!(a.loudness == -9.4 && a.true_peak == 0.6);
        assert!(a.cue_in > 1.4 && a.cue_in < 1.5 && a.cue_out > 175.0 && a.cue_out < 175.3);
        // Silence in the middle of a track must not shorten it.
        let b = read_analysis("silence_start: 60\nsilence_end: 62 | silence_duration: 2\n", 180.0);
        assert!(b.cue_in == 0.0 && b.cue_out == 180.0);
    }

    #[tokio::test]
    async fn a_track_with_a_cover_from_beginning_to_end() {
        let dir = tempfile::tempdir().unwrap();
        let at = |n: &str| dir.path().join(n);
        let (wav, mp3, art) = (at("a.wav"), at("a.mp3"), at("in.png"));
        demo_jingle(&wav).await.unwrap();
        convert(&wav, &mp3, "mp3", 128).await.unwrap();
        run("ffmpeg", MINUTE, args!["-v error -y -f lavfi -i color=red:s=300x200 -frames:v 1", file(&art)]).await.unwrap();
        let out = at("b.mp3");
        write_tags(&mp3, &out, &[("title".into(), "Però: a = b".into()), ("artist".into(), "The Band".into())], Some(&art)).await.unwrap();
        let i = probe(&out).await.unwrap();
        assert!(i.has_art && !i.has_video && i.tags["title"] == "Però: a = b" && (i.duration - 3.2).abs() < 0.1, "{i:?}");
        extract_art(&out, &at("cover.jpg"), &i).await.unwrap();
        clean_picture(&at("cover.jpg"), &at("small.webp"), 100, Picture::WebP).await.unwrap();
        assert!(std::fs::metadata(at("small.webp")).unwrap().len() > 50);
        let f = format_of(&out).await.unwrap();
        assert_eq!((&*f.codec, f.kbps, f.rate, f.channels, f.lossless), ("mp3", 128, 44100, 2, false));
        assert_eq!(format_of(&wav).await.unwrap(), Format { codec: "wav".into(), kbps: 1411, rate: 44100, channels: 2, bits: 16, lossless: true });
        let w = waveform(&out, 100, i.duration).await.unwrap();
        assert!((97..=102).contains(&w.len()) && w[3..40].iter().all(|v| *v > 5), "{w:?}");
        assert!(probe(&art).await.is_err(), "a picture is not a track");
        // A list of other files, dressed as a track.
        std::fs::write(at("c.mp3"), format!("ffconcat version 1.0\nfile '{}'\n", mp3.display())).unwrap();
        assert!(probe(&at("c.mp3")).await.is_err());
    }
}
