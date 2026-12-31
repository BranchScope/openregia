//! FLAC, in Ogg: exactly the samples of the station.

use super::ogg::{Pages, comments};
use super::{Encoder, Names, Piece, piece};
use crate::RATE;
use flacenc::bitsink::MemSink;
use flacenc::component::{BitRepr, StreamInfo};
use flacenc::config;
use flacenc::error::{Verified, Verify};
use flacenc::source::{Fill, FrameBuf};

const BLOCK: usize = 4096;

pub struct Flac {
    settings: Verified<config::Encoder>,
    info: StreamInfo,
    block: FrameBuf,
    waiting: Vec<i32>,
    pages: Pages,
    number: usize,
    names: Names,
}

impl Flac {
    pub fn new() -> Result<Flac, String> {
        let mut settings = config::Encoder::default();
        settings.block_size = BLOCK;
        settings.multithread = false;
        Ok(Flac {
            settings: settings.into_verified().map_err(|e| format!("{:?}", e.1))?,
            info: StreamInfo::new(RATE, 2, 16).map_err(|e| e.to_string())?,
            block: FrameBuf::with_size(2, BLOCK).map_err(|e| e.to_string())?,
            waiting: vec![],
            pages: Pages::default(),
            number: 0,
            names: Names::default(),
        })
    }

    fn head(&mut self, out: &mut Vec<Piece>) {
        let mut first = b"\x7FFLAC\x01\x00\x00\x01fLaC\x00\x00\x00\x22".to_vec();
        for size in [BLOCK, BLOCK] {
            first.extend_from_slice(&(size as u16).to_be_bytes());
        }
        first.extend_from_slice(&[0; 6]); // the size of the frames: not known
        first.extend_from_slice(&((RATE as u64) << 44 | 1 << 41 | 15 << 36).to_be_bytes()); // two sides, 16 bits, no end
        first.extend_from_slice(&[0; 16]);
        let c = comments(&self.names);
        let mut second = (0x8400_0000 | c.len() as u32).to_be_bytes().to_vec();
        second.extend_from_slice(&c);
        let mut data = vec![];
        for p in [first, second] {
            self.pages.packet(&p, 0, &mut data);
            self.pages.close(false, &mut data);
        }
        piece(true, data, out);
    }
}

impl Encoder for Flac {
    fn encode(&mut self, pcm: &[[i16; 2]], out: &mut Vec<Piece>) -> Result<(), String> {
        if self.pages.is_new() {
            self.head(out);
        }
        self.waiting.extend(pcm.as_flattened().iter().map(|v| *v as i32));
        let mut data = vec![];
        let whole = self.waiting.len() / (2 * BLOCK) * (2 * BLOCK);
        for b in self.waiting[..whole].chunks_exact(2 * BLOCK) {
            self.block.fill_interleaved(b).map_err(|e| e.to_string())?;
            let frame = flacenc::encode_fixed_size_frame(&self.settings, &self.block, self.number, &self.info).map_err(|e| e.to_string())?;
            let mut bits = MemSink::<u8>::new();
            frame.write(&mut bits).map_err(|e| e.to_string())?;
            self.number += 1;
            self.pages.packet(bits.as_slice(), (self.number * BLOCK) as u64, &mut data);
            self.pages.close(false, &mut data);
        }
        self.waiting.drain(..whole);
        piece(false, data, out);
        Ok(())
    }

    fn title(&mut self, names: &Names, out: &mut Vec<Piece>) -> Result<(), String> {
        self.names = names.clone();
        if self.pages.is_new() {
            return Ok(());
        }
        // The samples that wait for the rest of their block go on in the new stream: nothing is lost.
        let mut data = vec![];
        self.pages.end((self.number * BLOCK) as u64, &mut data);
        piece(false, data, out);
        self.pages = Pages::default();
        self.number = 0;
        self.head(out);
        Ok(())
    }
}
