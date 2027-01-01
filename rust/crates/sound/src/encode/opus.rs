//! Opus, in Ogg.

use super::ogg::{Pages, comments};
use super::{Encoder, Names, Piece, piece};
use crate::resample::Resampler;
use crate::{Frame, RATE};
use opus::{Application, Bitrate, Channels, Signal};

const OPUS: usize = 48000;
const PACKET: usize = OPUS / 50;

/// Ten milliseconds of silence, coded in the other way that Opus has. Every track is a stream of its own, but some players, browsers among them,
/// go on with the same decoder, and its first sound would be added to what was there before: a click. After this they have forgotten it.
const HUSH: [u8; 6] = [0x00, 0x0B, 0xF1, 0x76, 0x1D, 0x48];
const HUSH_SAMPLES: usize = 480;

pub struct Opus {
    settings: Settings,
    it: opus::Encoder,
    rate: Option<Resampler>, // None when the sound has the right one already
    waiting: Vec<Frame>,     // less than a packet
    heard: Vec<Frame>,       // the last packet
    pages: Pages,
    held: usize, // packets in the page
    done: u64,   // samples encoded in this stream
    delay: usize,
    before: usize, // samples at the beginning that were heard already
    names: Names,
    begun: bool, // the first pages have gone
}

#[derive(Clone, Copy)]
struct Settings {
    kbps: u32,
    steady: bool,
    complexity: i32,
    packets: usize, // in a page
    hush: bool,
}

impl Opus {
    pub fn new(kbps: u32) -> Result<Opus, String> {
        Self::with(RATE, Settings { kbps, steady: false, complexity: 8, packets: 5, hush: true })
    }

    /// The best that Opus can do, a packet for each page: calls send it as it is. `from` is the rate of the sound that comes.
    pub fn for_calls(from: usize) -> Result<Opus, String> {
        Self::with(from, Settings { kbps: 510, steady: true, complexity: 10, packets: 1, hush: false })
    }

    fn with(from: usize, settings: Settings) -> Result<Opus, String> {
        let (it, delay) = start(settings).map_err(|e| e.to_string())?;
        Ok(Opus {
            settings,
            it,
            rate: (from != OPUS).then(|| Resampler::new(from, OPUS)),
            waiting: vec![],
            heard: vec![],
            pages: Pages::default(),
            held: 0,
            done: 0,
            delay,
            before: 0,
            names: Names::default(),
            begun: false,
        })
    }

    fn feed(&mut self, pcm: &[[i16; 2]]) {
        let sound: Vec<Frame> = pcm.iter().map(|f| f.map(|v| v as f32 / 32768.0)).collect();
        match &mut self.rate {
            Some(r) => r.push(&sound, &mut self.waiting),
            None => self.waiting.extend_from_slice(&sound),
        }
    }

    fn head(&mut self, out: &mut Vec<Piece>) {
        self.begun = true;
        let mut data = vec![];
        let hush = if self.settings.hush { HUSH_SAMPLES } else { 0 };
        opening(&mut self.pages, (hush + self.before + self.delay) as u16, &self.names, &mut data);
        if hush > 0 {
            self.done += hush as u64;
            self.pages.packet(&HUSH, self.done, &mut data);
            self.pages.close(false, &mut data);
        }
        piece(true, data, out);
    }

    fn packet(&mut self, sound: &[Frame], end: Option<u64>, data: &mut Vec<u8>) -> Result<(), String> {
        let mut to = [0u8; 1500];
        let n = self.it.encode_float(sound.as_flattened(), &mut to).map_err(|e| e.to_string())?;
        self.done += PACKET as u64;
        self.pages.packet(&to[..n], end.map_or(self.done, |e| e.min(self.done)), data);
        self.held += 1;
        if self.held == self.settings.packets {
            self.pages.close(end.is_some_and(|e| e <= self.done), data);
            self.held = 0;
        }
        Ok(())
    }

    fn sound(&mut self, data: &mut Vec<u8>) -> Result<(), String> {
        let mut waiting = std::mem::take(&mut self.waiting);
        let whole = waiting.len() / PACKET * PACKET;
        for p in waiting[..whole].chunks_exact(PACKET) {
            self.packet(p, None, data)?;
        }
        if whole > 0 {
            self.heard.clear();
            self.heard.extend_from_slice(&waiting[whole - PACKET..whole]);
        }
        waiting.drain(..whole);
        self.waiting = waiting;
        Ok(())
    }
}

fn start(s: Settings) -> opus::Result<(opus::Encoder, usize)> {
    let mut e = opus::Encoder::new(OPUS as u32, Channels::Stereo, Application::Audio)?;
    e.set_bitrate(Bitrate::Bits(s.kbps as i32 * 1000))?;
    e.set_vbr(!s.steady)?;
    e.set_vbr_constraint(true)?;
    e.set_complexity(s.complexity)?;
    e.set_signal(Signal::Music)?;
    let delay = e.get_lookahead()? as usize;
    Ok((e, delay))
}

impl Encoder for Opus {
    fn before(&mut self, pcm: &[[i16; 2]]) {
        self.feed(pcm);
        self.before = if self.rate.is_some() { pcm.len() * OPUS / RATE } else { pcm.len() };
    }

    fn encode(&mut self, pcm: &[[i16; 2]], out: &mut Vec<Piece>) -> Result<(), String> {
        if !self.begun {
            self.head(out);
        }
        self.feed(pcm);
        let mut data = vec![];
        self.sound(&mut data)?;
        piece(false, data, out);
        Ok(())
    }

    fn title(&mut self, names: &Names, out: &mut Vec<Piece>) -> Result<(), String> {
        self.names = names.clone();
        if !self.begun {
            return Ok(()); // it has not begun yet
        }
        let mut data = vec![];
        let mut last = std::mem::take(&mut self.waiting);
        let end = self.done + (last.len() + self.delay) as u64;
        let packets = std::mem::replace(&mut self.settings.packets, usize::MAX); // all in one page, the last
        // What follows is thrown away, but a sound that stops at once spoils the moments before: it goes on like in a mirror.
        let n = last.len();
        let mut heard = [std::mem::take(&mut self.heard), std::mem::take(&mut last)].concat();
        // What follows is thrown away, but a sound that stops at once spoils the moments before.
        last.extend_from_slice(&heard[heard.len() - n..]);
        last.extend(go_on(&heard, 2 * PACKET - n));
        heard.drain(..heard.len().saturating_sub(PACKET));
        for p in last.chunks_exact(PACKET) {
            if self.done < end {
                self.packet(p, Some(end), &mut data)?;
            }
        }
        self.pages.close(true, &mut data);
        piece(false, data, out);
        let mut new = Self::with(RATE, Settings { packets, ..self.settings })?;
        new.names = std::mem::take(&mut self.names);
        // It begins in the middle of a sound: a packet of what was just heard takes its first steps in its place.
        (new.before, new.waiting) = (heard.len(), heard);
        std::mem::swap(&mut new.rate, &mut self.rate);
        new.head(out);
        *self = new;
        Ok(())
    }
}

/// How a sound would go on, from what it has been up to now: every sample follows from the ones before it, as Burg's method finds them.
fn go_on(sound: &[Frame], n: usize) -> Vec<Frame> {
    const ORDER: usize = 32;
    let mut out = vec![[0.0; 2]; n];
    for side in 0..2 {
        let mut x: Vec<f64> = sound.iter().map(|f| f[side] as f64).collect();
        if x.len() <= 2 * ORDER {
            break;
        }
        let (mut ahead, mut behind, mut a) = (x.clone(), x.clone(), vec![1.0]);
        for m in 1..=ORDER {
            let pairs = || (m..x.len()).map(|i| (i, i - 1));
            let (up, down) = pairs().fold((0.0, 1e-9), |(u, d), (i, j)| (u - 2.0 * ahead[i] * behind[j], d + ahead[i] * ahead[i] + behind[j] * behind[j]));
            let k = up / down;
            a.push(0.0);
            let old = a.clone();
            for (i, v) in a.iter_mut().enumerate() {
                *v += k * old[m - i];
            }
            for i in (m..x.len()).rev() {
                let (f, b) = (ahead[i], behind[i - 1]);
                (ahead[i], behind[i]) = (f + k * b, b + k * f);
            }
        }
        for o in &mut out {
            let next = -a[1..].iter().zip(x.iter().rev()).map(|(a, x)| a * x).sum::<f64>();
            x.push(next.clamp(-1.0, 1.0));
            o[side] = next.clamp(-1.0, 1.0) as f32;
        }
    }
    out
}

/// How a stream begins. `delay` is how many samples at the beginning are not to be heard.
pub fn opening(p: &mut Pages, delay: u16, names: &Names, out: &mut Vec<u8>) {
    let mut head = b"OpusHead\x01\x02".to_vec();
    head.extend_from_slice(&delay.to_le_bytes());
    head.extend_from_slice(&48000u32.to_le_bytes());
    head.extend_from_slice(&[0; 3]);
    p.packet(&head, 0, out);
    p.close(false, out);
    p.packet(&[b"OpusTags".as_slice(), &comments(names)].concat(), 0, out);
    p.close(false, out);
}

/// How long the sound of a packet is, in samples at 48 kHz.
pub fn samples(packet: &[u8]) -> u64 {
    let Some(h) = packet.first() else { return 0 };
    let one = match h >> 3 {
        k @ 0..12 => [480, 960, 1920, 2880][k as usize % 4],
        k @ 12..16 => [480, 960][k as usize % 2],
        k => 120 << (k % 4),
    };
    let n = match h & 3 {
        0 => 1,
        1 | 2 => 2,
        _ => packet.get(1).map_or(0, |n| (n & 0x3f) as u64),
    };
    one * n
}
