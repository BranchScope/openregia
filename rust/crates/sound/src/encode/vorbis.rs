//! Vorbis, in Ogg.

use super::{Encoder, Names, Piece, ogg, piece};
use crate::RATE;
use std::io::Write;
use std::num::{NonZeroU8, NonZeroU32};
use std::sync::{Arc, Mutex};
use vorbis_rs::{VorbisBitrateManagementStrategy, VorbisEncoder, VorbisEncoderBuilder};

/// The library writes in here, and it is emptied at every piece.
#[derive(Clone, Default)]
struct Tray(Arc<Mutex<Vec<u8>>>);

impl Write for Tray {
    fn write(&mut self, b: &[u8]) -> std::io::Result<usize> {
        self.0.lock().unwrap().extend_from_slice(b);
        Ok(b.len())
    }

    fn flush(&mut self) -> std::io::Result<()> {
        Ok(())
    }
}

/// The state of the library.
struct State(VorbisEncoder<Tray>);

// SAFETY: the pointers inside lead only to memory of this encoder, that nothing else reaches, and the library keeps nothing for each thread.
unsafe impl Send for State {}

pub struct Vorbis {
    kbps: NonZeroU32,
    it: Option<State>,
    tray: Tray,
    names: Names,
}

impl Vorbis {
    pub fn new(kbps: u32) -> Result<Vorbis, String> {
        let kbps = NonZeroU32::new(kbps).ok_or("no bitrate")?;
        let mut v = Vorbis { kbps, it: None, tray: Tray::default(), names: Names::default() };
        v.it = Some(v.start()?); // a bitrate that it cannot make is known at once
        v.take();
        v.it = None;
        v.take();
        Ok(v)
    }

    fn start(&self) -> Result<State, String> {
        let bits = NonZeroU32::new(self.kbps.get() * 1000).unwrap();
        let mut b = VorbisEncoderBuilder::new_with_serial(NonZeroU32::new(RATE as u32).unwrap(), NonZeroU8::new(2).unwrap(), self.tray.clone(), ogg::serial() as i32);
        b.bitrate_management_strategy(VorbisBitrateManagementStrategy::Abr { average_bitrate: bits });
        b.minimum_page_data_size(Some((self.kbps.get() * 1000 / 8 / 10).min(4096) as u16)); // a tenth of a second
        for (k, v) in [("TITLE", &self.names.title), ("ARTIST", &self.names.artist), ("ALBUM", &self.names.album)] {
            if !v.is_empty() {
                b.comment_tag(k, v.replace('\0', "")).map_err(|e| e.to_string())?;
            }
        }
        b.build().map(State).map_err(|e| e.to_string())
    }

    fn take(&self) -> Vec<u8> {
        std::mem::take(&mut self.tray.0.lock().unwrap())
    }
}

impl Encoder for Vorbis {
    fn encode(&mut self, pcm: &[[i16; 2]], out: &mut Vec<Piece>) -> Result<(), String> {
        if self.it.is_none() {
            self.it = Some(self.start()?);
            piece(true, self.take(), out);
        }
        for p in pcm.chunks(4096) {
            let side = |i: usize| p.iter().map(|f| f[i] as f32 / 32768.0).collect::<Vec<_>>();
            self.it.as_mut().unwrap().0.encode_audio_block([side(0), side(1)]).map_err(|e| e.to_string())?;
        }
        piece(false, self.take(), out);
        Ok(())
    }

    fn title(&mut self, names: &Names, out: &mut Vec<Piece>) -> Result<(), String> {
        self.names = names.clone();
        if let Some(it) = self.it.take() {
            it.0.finish().map_err(|e| e.to_string())?;
            piece(false, self.take(), out);
        }
        Ok(())
    }
}
