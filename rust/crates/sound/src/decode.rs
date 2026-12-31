//! Opens a file or a stream and turns it into samples. What Symphonia knows is decoded here; the rest goes through ffmpeg.

use crate::resample::Resampler;
use crate::{Frame, RATE, frames, tied};
use std::fs::File;
use std::io::{Read, Write};
use std::path::Path;
use std::process::{Child, Command, Stdio};
use symphonia::core::codecs::audio::well_known::{CODEC_ID_AAC, CODEC_ID_OPUS};
use symphonia::core::codecs::audio::{AudioCodecParameters, AudioDecoder, AudioDecoderOptions};
use symphonia::core::errors::Error;
use symphonia::core::formats::probe::Hint;
use symphonia::core::formats::{FormatOptions, FormatReader, SeekMode, SeekTo, TrackType};
use symphonia::core::io::{MediaSource, MediaSourceStream, ReadOnlySource};
use symphonia::core::meta::MetadataOptions;
use symphonia::core::packet::Packet;
use symphonia::core::units::{Time, TimeBase, Timestamp};

/// ffmpeg opens hundreds of kinds of files, whatever their name says, and some are only lists of other files to read: of this
/// computer too, or of another. What people upload is opened only as what it should be.
pub const SOUNDS: &str = "mp3,aac,mov,ogg,flac,wav,w64,aiff,asf,wv,mpc,mpc8,ape,matroska,caf,tak,tta,dsf,ac3,eac3,dts,amr,au,avi,flv,mpeg,mpegts,loas";

/// Sound that comes out a piece at a time, already at the rate of the engine.
pub trait Decoder: Send {
    /// Adds some samples. False: it is over.
    fn more(&mut self, out: &mut Vec<Frame>) -> Result<bool, String>;
}

/// Opens a file, or an address, from a moment on (in seconds).
pub fn open(what: &str, from: f64) -> Result<Box<dyn Decoder>, String> {
    if what.starts_with("http://") || what.starts_with("https://") {
        return Ok(Box::new(Program::address(what)?));
    }
    let file = File::open(what).map_err(|e| format!("{what}: {e}"))?;
    let mut hint = Hint::new();
    if let Some(x) = Path::new(what).extension() {
        hint.with_extension(&x.to_string_lossy().to_lowercase());
    }
    match Native::open(Box::new(file), &hint, from) {
        Ok(d) => Ok(Box::new(d)),
        Err(why) => {
            tracing::debug!(file = what, why, "decoded by ffmpeg");
            Ok(Box::new(Program::file(what, from)?))
        }
    }
}

/// The kind of sound that is already decoded: 44100 times a second, two channels, two bytes each.
pub const PCM: &str = "audio/pcm";

struct Plain<R>(R, Vec<u8>);

impl<R: Read + Send> Decoder for Plain<R> {
    fn more(&mut self, out: &mut Vec<Frame>) -> Result<bool, String> {
        let mut b = [0; 16384];
        let n = self.0.read(&mut b).map_err(|e| e.to_string())?;
        self.1.extend_from_slice(&b[..n]);
        let whole = self.1.len() / 4 * 4;
        let of = |a: u8, b: u8| i16::from_le_bytes([a, b]) as f32 / 32768.0;
        out.extend(self.1[..whole].chunks_exact(4).map(|c| [of(c[0], c[1]), of(c[2], c[3])]));
        self.1.drain(..whole);
        Ok(n > 0)
    }
}

/// Opens sound that is arriving from the network. `kind` is its content type.
pub fn open_stream(from: impl Read + Send + Sync + 'static, kind: &str) -> Result<Box<dyn Decoder>, String> {
    let kind = kind.split(';').next().unwrap_or_default().trim().to_lowercase();
    if kind == PCM {
        return Ok(Box::new(Plain(from, vec![])));
    }
    let mut from = from;
    // The first bytes say what it is: players and programs are not always right about it.
    let mut head = [0u8; 4];
    from.read_exact(&mut head).map_err(|e| e.to_string())?;
    let adts = head[0] == 0xFF && head[1] & 0xF6 == 0xF0;
    let half = adts && (head[2] >> 2 & 15) >= 6; // 24000 Hz or less: there is another half, that only ffmpeg knows how to rebuild
    let from = std::io::Cursor::new(head).chain(from);
    let mut hint = Hint::new();
    if adts {
        hint.with_extension("aac");
    } else if !kind.is_empty() {
        hint.mime_type(&kind);
    }
    if half || kind.contains("webm") || kind.contains("matroska") || kind.contains("mp4") || kind.contains("mp2t") {
        return Ok(Box::new(Program::pipe(from)?));
    }
    Native::open(Box::new(ReadOnlySource::new(from)), &hint, 0.0).map(|d| Box::new(d) as Box<dyn Decoder>)
}

// ---------------------------------------------------------------- in this process

struct Native {
    format: Box<dyn FormatReader>,
    decoder: Sound,
    track: u32,
    base: Option<TimeBase>,
    begins: Option<Timestamp>, // after a seek: the sound before this is thrown away
    rate: usize,
    convert: Option<Resampler>,
    samples: Vec<f32>,
    frames: Vec<Frame>,
    errors: usize,
}

enum Sound {
    Known(Box<dyn AudioDecoder>),
    Opus { decoder: opus::Decoder, skip: usize },
}

impl Native {
    /// The first sound that there is, and what reads it.
    fn sound(format: &dyn FormatReader) -> Result<(Sound, u32, Option<TimeBase>), String> {
        let track = format.default_track(TrackType::Audio).ok_or("no sound in it")?;
        let params = track.codec_params.as_ref().and_then(|p| p.audio()).ok_or("unknown sound")?.clone();
        if doubled(&params) {
            return Err("AAC with the upper half described apart".into());
        }
        let decoder = if params.codec == CODEC_ID_OPUS {
            let skip = params.extra_data.as_deref().filter(|d| d.len() >= 12).map_or(0, |d| u16::from_le_bytes([d[10], d[11]]) as usize);
            Sound::Opus { decoder: opus::Decoder::new(48000, opus::Channels::Stereo).map_err(|e| e.to_string())?, skip }
        } else {
            Sound::Known(symphonia::default::get_codecs().make_audio_decoder(&params, &AudioDecoderOptions::default()).map_err(|e| e.to_string())?)
        };
        Ok((decoder, track.id, track.time_base))
    }

    fn open(source: Box<dyn MediaSource>, hint: &Hint, from: f64) -> Result<Native, String> {
        let stream = MediaSourceStream::new(source, Default::default());
        let format = symphonia::default::get_probe().probe(hint, stream, FormatOptions::default(), MetadataOptions::default()).map_err(|e| e.to_string())?;
        let (decoder, track, base) = Native::sound(&*format)?;
        let mut d = Native { format, decoder, track, base, begins: None, rate: 0, convert: None, samples: Vec::new(), frames: Vec::new(), errors: 0 };
        if from > 0.0 {
            d.seek(from)?;
        }
        Ok(d)
    }

    fn seek(&mut self, from: f64) -> Result<(), String> {
        let time = Time::try_new(from as i64, (from.fract() * 1e9) as u32).ok_or("not a moment")?;
        let base = self.base.ok_or("nobody knows how long it is")?;
        let to = self.format.seek(SeekMode::Accurate, SeekTo::Time { time, track_id: Some(self.track) }).map_err(|e| e.to_string())?;
        if let Sound::Known(d) = &mut self.decoder {
            d.reset();
        }
        if let Sound::Opus { skip, .. } = &mut self.decoder {
            *skip = 0;
        }
        // To the sample, whatever the format could do by itself.
        self.begins = Some(Timestamp::new((from * base.denom.get() as f64 / base.numer.get() as f64).round() as i64).max(to.actual_ts));
        Ok(())
    }

    fn take(&mut self, packet: &Packet) -> Result<(), Error> {
        self.frames.clear();
        let rate;
        match &mut self.decoder {
            Sound::Known(d) => {
                let sound = d.decode(packet)?;
                rate = sound.spec().rate() as usize;
                let sides = sound.spec().channels().count();
                sound.copy_to_vec_interleaved(&mut self.samples);
                stereo(&self.samples, sides, &mut self.frames);
            }
            Sound::Opus { decoder, skip } => {
                rate = 48000;
                self.samples.resize(5760 * 2, 0.0);
                let n = decoder.decode_float(&packet.data, &mut self.samples, false).map_err(|_| Error::DecodeError("opus"))?;
                stereo(&self.samples[..n * 2], 2, &mut self.frames);
                let gone = (*skip).min(n);
                *skip -= gone;
                self.frames.drain(..gone);
                let end = packet.trim_end.get() as usize;
                self.frames.truncate(self.frames.len().saturating_sub(end));
            }
        }
        if rate != self.rate {
            self.rate = rate;
            self.convert = (rate != RATE).then(|| Resampler::new(rate, RATE));
        }
        if let (Some(begins), Some(base)) = (self.begins, self.base) {
            let early = begins.get() - packet.pts.get();
            let early = (early as f64 * base.numer.get() as f64 / base.denom.get() as f64 * rate as f64).round() as i64;
            if early >= self.frames.len() as i64 {
                self.frames.clear();
            } else {
                self.frames.drain(..early.max(0) as usize);
                self.begins = None;
            }
        }
        Ok(())
    }
}

/// HE-AAC written without saying so has half the samples per second that it will have once rebuilt.
fn doubled(p: &AudioCodecParameters) -> bool {
    if p.codec != CODEC_ID_AAC {
        return false;
    }
    let kind = p.extra_data.as_deref().and_then(|d| d.first()).map_or(2, |b| b >> 3);
    kind == 5 || kind == 29 || p.sample_rate.is_some_and(|r| r <= 24000)
}

impl Decoder for Native {
    fn more(&mut self, out: &mut Vec<Frame>) -> Result<bool, String> {
        loop {
            let packet = match self.format.next_packet() {
                Ok(Some(p)) => p,
                Ok(None) => break,
                Err(Error::ResetRequired) => {
                    // Another title, in Ogg: a new stream begins right after the one before.
                    (self.decoder, self.track, self.base) = Native::sound(&*self.format)?;
                    self.begins = None;
                    continue;
                }
                Err(Error::IoError(e)) if e.kind() == std::io::ErrorKind::UnexpectedEof => break,
                Err(e) => {
                    self.errors += 1;
                    if self.errors > 50 {
                        return Err(e.to_string());
                    }
                    continue;
                }
            };
            if packet.track_id != self.track {
                continue;
            }
            match self.take(&packet) {
                Ok(()) => self.errors = 0,
                Err(Error::DecodeError(_)) | Err(Error::IoError(_)) => {
                    self.errors += 1; // a damaged piece: the others may be good
                    if self.errors > 500 {
                        return Err("damaged".into());
                    }
                    continue;
                }
                Err(e) => return Err(e.to_string()),
            }
            if self.frames.is_empty() {
                continue;
            }
            match &mut self.convert {
                Some(c) => c.push(&self.frames, out),
                None => out.extend_from_slice(&self.frames),
            }
            return Ok(true);
        }
        if let Some(mut c) = self.convert.take() {
            c.finish(out);
            self.rate = 0;
        }
        Ok(false)
    }
}

/// Two sides out of any number of channels, in the usual order: front, center, bass, back.
fn stereo(samples: &[f32], sides: usize, out: &mut Vec<Frame>) {
    const M: f32 = std::f32::consts::FRAC_1_SQRT_2;
    match sides {
        0 => {}
        // From both sides it is twice as loud as from one: this way it is as loud as its measure says.
        1 => out.extend(samples.iter().map(|&v| [v * M, v * M])),
        2 => out.extend(samples.chunks_exact(2).map(|s| [s[0], s[1]])),
        _ => {
            let total = 1.0 / (1.0 + M + if sides > 4 { M } else { 0.0 }); // never louder than the limit
            out.extend(samples.chunks_exact(sides).map(|s| {
                let (mut l, mut r) = (s[0] + s[2] * M, s[1] + s[2] * M);
                if sides >= 5 {
                    l += s[sides - 2] * M;
                    r += s[sides - 1] * M;
                } else if sides == 4 {
                    l += s[3] * M * 0.5;
                    r += s[3] * M * 0.5;
                }
                [l * total, r * total]
            }));
        }
    }
}

// ---------------------------------------------------------------- through ffmpeg

pub struct Program {
    child: Child,
    out: std::process::ChildStdout,
    left: Vec<u8>,
    heard: bool,
}

impl Program {
    fn start(args: &[&str], input: Stdio) -> Result<Program, String> {
        let mut child = tied(&mut Command::new("ffmpeg"))
            .args(["-v", "error", "-nostdin"])
            .args(args)
            .args(["-vn", "-map", "0:a:0", "-f", "f32le", "-ac", "2", "-ar", "44100", "pipe:1"])
            .stdin(input)
            .stdout(Stdio::piped())
            .stderr(Stdio::null())
            .spawn()
            .map_err(|e| format!("ffmpeg: {e}"))?;
        let out = child.stdout.take().unwrap();
        Ok(Program { child, out, left: Vec::new(), heard: false })
    }

    fn file(path: &str, from: f64) -> Result<Program, String> {
        let (at, name) = (format!("{from:.3}"), format!("file:{path}"));
        Self::start(&["-format_whitelist", SOUNDS, "-protocol_whitelist", "file", "-ss", &at, "-i", &name], Stdio::null())
    }

    fn address(url: &str) -> Result<Program, String> {
        Self::start(&["-protocol_whitelist", "http,https,tcp,tls,crypto,hls", "-rw_timeout", "10000000", "-user_agent", "OpenRegia", "-i", url], Stdio::null())
    }

    /// The sound goes in from a thread of its own, and comes out of here.
    fn pipe(mut from: impl Read + Send + 'static) -> Result<Program, String> {
        let mut p = Self::start(&["-fflags", "+nobuffer", "-analyzeduration", "500000", "-i", "pipe:0"], Stdio::piped())?;
        let mut to = p.child.stdin.take().unwrap();
        std::thread::Builder::new()
            .name("to-ffmpeg".into())
            .spawn(move || {
                let mut b = [0; 16384];
                while let Ok(n) = from.read(&mut b) {
                    if n == 0 || to.write_all(&b[..n]).is_err() {
                        break;
                    }
                }
            })
            .map_err(|e| e.to_string())?;
        Ok(p)
    }
}

impl Decoder for Program {
    fn more(&mut self, out: &mut Vec<Frame>) -> Result<bool, String> {
        let mut b = [0; 32768];
        let n = self.out.read(&mut b).map_err(|e| e.to_string())?;
        if n == 0 {
            return if self.heard { Ok(false) } else { Err("ffmpeg finds no sound".into()) };
        }
        self.heard = true;
        self.left.extend_from_slice(&b[..n]);
        let whole = self.left.len() / 8 * 8;
        out.extend(self.left[..whole].chunks_exact(8).map(|c| [f32::from_le_bytes([c[0], c[1], c[2], c[3]]), f32::from_le_bytes([c[4], c[5], c[6], c[7]])]));
        self.left.drain(..whole);
        Ok(true)
    }
}

impl Drop for Program {
    fn drop(&mut self) {
        let _ = self.child.kill();
        let _ = self.child.wait();
    }
}

/// Everything at once, for the tests and for short sounds.
pub fn all(what: &str, from: f64, seconds: f64) -> Result<Vec<Frame>, String> {
    let (mut d, mut out) = (open(what, from)?, Vec::new());
    while out.len() < frames(seconds) && d.more(&mut out)? {}
    out.truncate(frames(seconds));
    Ok(out)
}
