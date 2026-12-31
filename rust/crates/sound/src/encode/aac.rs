//! AAC and HE-AAC. The encoder of Fraunhofer has a license of its own, so it stays a program apart: samples go in, frames come out.

use super::{Encoder, Piece, piece};
use crate::{RATE, bytes_of, tied};
use std::io::{BufReader, Read, Write};
use std::process::{Child, ChildStdin, Command, Stdio};
use std::sync::mpsc::{Receiver, channel};

pub const PROGRAM: &str = "/opt/aac/aac";

pub struct Aac {
    program: Child,
    samples: Option<ChildStdin>,
    frames: Receiver<Vec<u8>>,
}

impl Aac {
    pub fn new(kbps: u32, plus: bool) -> Result<Aac, String> {
        let mut c = program(RATE, kbps, RATE);
        if plus {
            c.arg("plus");
        }
        let mut program = tied(&mut c).stderr(Stdio::null()).spawn().map_err(|e| format!("{PROGRAM}: {e}"))?;
        let (samples, sound) = (program.stdin.take(), program.stdout.take().unwrap());
        let (tx, frames) = channel();
        std::thread::Builder::new()
            .name("aac".into())
            .stack_size(128 << 10)
            .spawn(move || {
                let mut r = BufReader::with_capacity(8 << 10, sound);
                while let Ok(f) = frame(&mut r) {
                    if tx.send(f).is_err() {
                        break;
                    }
                }
            })
            .map_err(|e| e.to_string())?;
        Ok(Aac { program, samples, frames })
    }

    /// Hands over the last frames. Only a simulation needs them: a station never ends.
    pub fn finish(&mut self, out: &mut Vec<Piece>) {
        self.samples = None;
        piece(false, self.frames.iter().flatten().collect(), out);
    }
}

/// The encoder, ready to start: samples come in at a rate, and frames go out at another.
pub fn program(from: usize, kbps: u32, to: usize) -> Command {
    let mut c = Command::new(PROGRAM);
    c.args([from.to_string(), kbps.to_string(), to.to_string()]).stdin(Stdio::piped()).stdout(Stdio::piped());
    c
}

/// Samples between a sound and its place in the frames.
pub const DELAY: i64 = 2048;

/// Reads an ADTS frame: its header says how long it is.
pub fn frame(r: &mut impl Read) -> std::io::Result<Vec<u8>> {
    let mut f = vec![0u8; 7];
    r.read_exact(&mut f)?;
    let long = (f[3] as usize & 3) << 11 | (f[4] as usize) << 3 | f[5] as usize >> 5;
    if f[0] != 0xFF || f[1] & 0xF6 != 0xF0 || long < 7 {
        return Err(std::io::ErrorKind::InvalidData.into());
    }
    f.resize(long, 0);
    r.read_exact(&mut f[7..])?;
    Ok(f)
}

impl Encoder for Aac {
    fn encode(&mut self, pcm: &[[i16; 2]], out: &mut Vec<Piece>) -> Result<(), String> {
        let samples = self.samples.as_mut().ok_or("it is over")?;
        samples.write_all(bytes_of(pcm)).map_err(|e| format!("{PROGRAM}: {e}"))?;
        piece(false, self.frames.try_iter().flatten().collect(), out);
        Ok(())
    }
}

impl Drop for Aac {
    fn drop(&mut self) {
        self.samples = None;
        let _ = self.program.kill();
        let _ = self.program.wait();
    }
}
