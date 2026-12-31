//! Opus, in Ogg.

use super::ogg::{Pages, comments};
use super::{Encoder, Names, Piece, piece};
use crate::resample::Resampler;
use crate::{Frame, RATE, SILENCE};
use opus::{Application, Bitrate, Channels, Signal};

const OPUS: usize = 48000;
const PACKET: usize = OPUS / 50;

pub struct Opus {
    settings: Settings,
    it: opus::Encoder,
    rate: Option<Resampler>, // None when the sound has the right one already
    waiting: Vec<Frame>,     // less than a packet
    pages: Pages,
    held: usize, // packets in the page
    done: u64,   // samples encoded in this stream
    delay: usize,
    names: Names,
    begun: bool, // the first pages have gone
}

#[derive(Clone, Copy)]
struct Settings {
    kbps: u32,
    steady: bool,
    complexity: i32,
    packets: usize, // in a page
}

impl Opus {
    pub fn new(kbps: u32) -> Result<Opus, String> {
        Self::with(RATE, Settings { kbps, steady: false, complexity: 8, packets: 5 })
    }

    /// The best that Opus can do, a packet for each page: calls send it as it is. `from` is the rate of the sound that comes.
    pub fn for_calls(from: usize) -> Result<Opus, String> {
        Self::with(from, Settings { kbps: 510, steady: true, complexity: 10, packets: 1 })
    }

    fn with(from: usize, settings: Settings) -> Result<Opus, String> {
        let (it, delay) = start(settings).map_err(|e| e.to_string())?;
        Ok(Opus {
            settings,
            it,
            rate: (from != OPUS).then(|| Resampler::new(from, OPUS)),
            waiting: vec![],
            pages: Pages::default(),
            held: 0,
            done: 0,
            delay,
            names: Names::default(),
            begun: false,
        })
    }

    fn head(&mut self, out: &mut Vec<Piece>) {
        self.begun = true;
        let mut data = vec![];
        opening(&mut self.pages, self.delay as u16, &self.names, &mut data);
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
    fn encode(&mut self, pcm: &[[i16; 2]], out: &mut Vec<Piece>) -> Result<(), String> {
        if !self.begun {
            self.head(out);
        }
        let sound: Vec<Frame> = pcm.iter().map(|f| f.map(|v| v as f32 / 32768.0)).collect();
        match &mut self.rate {
            Some(r) => r.push(&sound, &mut self.waiting),
            None => self.waiting.extend_from_slice(&sound),
        }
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
        let (n, turn) = (last.len(), last.last().copied().unwrap_or(SILENCE));
        for i in 0..2 * PACKET - n {
            let back = n.checked_sub(i + 2).map_or(SILENCE, |i| last[i]);
            let fade = 1.0 - (i as f32 / self.delay as f32).min(1.0);
            last.push([0, 1].map(|s| (2.0 * turn[s] - back[s]) * fade));
        }
        for p in last.chunks_exact(PACKET) {
            if self.done < end {
                self.packet(p, Some(end), &mut data)?;
            }
        }
        self.pages.close(true, &mut data);
        piece(false, data, out);
        let mut new = Self::with(RATE, Settings { packets, ..self.settings })?;
        new.names = std::mem::take(&mut self.names);
        std::mem::swap(&mut new.rate, &mut self.rate);
        new.head(out);
        *self = new;
        Ok(())
    }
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
