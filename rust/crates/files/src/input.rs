//! ffmpeg opens hundreds of kinds of files, whatever their name says, and some are only lists of other files to read: of this computer
//! too, or of another. What people upload is opened only as what it should be.

use std::path::Path;

pub const SOUNDS: &str = "mp3,aac,mov,ogg,flac,wav,w64,aiff,asf,wv,mpc,mpc8,ape,matroska,caf,tak,tta,dsf,ac3,eac3,dts,amr,au,avi,flv,mpeg,mpegts,loas";
const PICTURES: &str = "image2,jpeg_pipe,mjpeg,png_pipe,apng,webp_pipe,gif,gif_pipe,bmp_pipe,tiff_pipe,jpegxl_pipe,mov";
/// A small file can unfold into a picture that fills the memory.
const PIXELS: &str = "120000000";

/// Makes ffmpeg treat the argument as a file even when it contains ":" or "%".
pub(crate) fn file(p: &Path) -> String {
    format!("file:{}", p.display())
}

fn open(kinds: &str, ways: &str, what: String) -> Vec<String> {
    let mut v: Vec<String> = ["-format_whitelist", kinds, "-protocol_whitelist", ways, "-max_pixels", PIXELS, "-i"].iter().map(|s| s.to_string()).collect();
    v.push(what);
    v
}

/// Opens a file with sound or video.
pub fn input(p: &Path) -> Vec<String> {
    open(SOUNDS, "file", file(p))
}

/// Opens a video that a program on this same computer hands out.
pub fn input_from(address: &str) -> Vec<String> {
    open(SOUNDS, "http,tcp", address.into())
}

/// Opens what a browser is sending, a piece at a time.
pub fn from_pipe() -> Vec<String> {
    ["-format_whitelist", "matroska,mov,ogg,flv", "-i", "pipe:0"].iter().map(|s| s.to_string()).collect()
}

pub(crate) fn picture(p: &Path) -> Vec<String> {
    open(PICTURES, "file", file(p))
}
