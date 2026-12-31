//! MP3, with LAME.

use super::{Encoder, Piece, piece};
use crate::RATE;
use mp3lame_sys as lame;

pub struct Mp3 {
    it: *mut lame::lame_global_flags,
}

// SAFETY: LAME keeps everything in what lame_init gives, and one thread at a time uses it.
unsafe impl Send for Mp3 {}

impl Mp3 {
    pub fn new(kbps: u32) -> Result<Mp3, String> {
        // SAFETY: these functions only write inside what lame_init gives.
        unsafe {
            let it = lame::lame_init();
            if it.is_null() {
                return Err("LAME does not start".into());
            }
            let m = Mp3 { it }; // from here on, it is closed whatever happens
            lame::lame_set_num_channels(it, 2);
            lame::lame_set_in_samplerate(it, RATE as i32);
            lame::lame_set_out_samplerate(it, RATE as i32);
            lame::lame_set_mode(it, lame::MPEG_mode::JOINT_STEREO);
            lame::lame_set_VBR(it, lame::vbr_mode::vbr_off);
            lame::lame_set_brate(it, kbps as i32);
            lame::lame_set_quality(it, if kbps >= 256 { 5 } else { 2 }); // with this much room, the longer search changes nothing one can hear
            lame::lame_set_bWriteVbrTag(it, 0);
            lame::lame_set_write_id3tag_automatic(it, 0);
            if lame::lame_init_params(it) < 0 {
                return Err(format!("LAME does not make {kbps} kbps"));
            }
            Ok(m)
        }
    }
}

impl Encoder for Mp3 {
    fn encode(&mut self, pcm: &[[i16; 2]], out: &mut Vec<Piece>) -> Result<(), String> {
        let mut data = vec![0u8; pcm.len() * 5 / 4 + 7200]; // what its manual asks for
        // SAFETY: LAME only reads the samples, whatever the type of the pointer says, and stops at the size of `data`.
        let n = unsafe { lame::lame_encode_buffer_interleaved(self.it, pcm.as_ptr().cast_mut().cast(), pcm.len() as i32, data.as_mut_ptr(), data.len() as i32) };
        if n < 0 {
            return Err(format!("LAME answered {n}"));
        }
        data.truncate(n as usize);
        data.shrink_to_fit();
        piece(false, data, out);
        Ok(())
    }
}

impl Drop for Mp3 {
    fn drop(&mut self) {
        // SAFETY: made by lame_init, and closed only here.
        unsafe { lame::lame_close(self.it) };
    }
}
