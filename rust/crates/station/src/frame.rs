//! The frames of MP3 and AAC: how long they are, and where one begins.

use sound::RATE;

const AAC_RATES: [usize; 13] = [96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350];

#[derive(Debug, PartialEq)]
pub enum Frame {
    /// Bytes, and samples of the master that it lasts.
    Whole(usize, i64),
    /// There is not enough of it yet.
    Short,
    /// This is not a frame.
    No,
}

/// Measures a frame made by our encoders.
pub fn frame(b: &[u8]) -> Frame {
    if b.len() < 7 {
        return Frame::Short;
    }
    let size = size(b);
    let Some(size) = size else { return Frame::No };
    let samples = if b[1] & 0xF6 == 0xF0 { 1024 * RATE / AAC_RATES[(b[2] >> 2 & 15) as usize] } else { 1152 };
    if b.len() < size { Frame::Short } else { Frame::Whole(size, samples as i64) }
}

/// The bytes of a frame of any rate, from its first seven. None: this is not a frame.
fn size(b: &[u8]) -> Option<usize> {
    if b[0] != 0xFF {
        return None;
    }
    if b[1] & 0xF6 == 0xF0 {
        let n = (b[3] as usize & 3) << 11 | (b[4] as usize) << 3 | b[5] as usize >> 5;
        return (n >= 7 && b[2] >> 2 & 15 < 13).then_some(n);
    }
    let (version, rate) = (b[1] >> 3 & 3, (b[2] >> 2 & 3) as usize);
    if b[1] & 0xE6 != 0xE2 || version == 1 || rate == 3 {
        return None;
    }
    let hz = [44100, 48000, 32000][rate];
    let i = (b[2] >> 4) as usize;
    let (kbps, k, hz) = if version == 3 {
        ([0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0][i], 144_000, hz)
    } else {
        ([0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0][i], 72_000, if version == 2 { hz / 2 } else { hz / 4 })
    };
    (kbps > 0).then(|| k * kbps / hz + (b[2] >> 1 & 1) as usize)
}

/// Finds where the first frame begins. The bytes that open a frame turn up by chance in the middle of one too: a browser that starts
/// from there does not understand what it is reading, and waits for much more before it plays. So each frame must lead to the next.
pub fn first(b: &[u8]) -> usize {
    const ROW: usize = 4;
    let (mut best, mut most) = (0, 0);
    for i in 0..b.len().saturating_sub(1).min(16 << 10) {
        if b[i] != 0xFF || b[i + 1] & 0xE0 != 0xE0 {
            continue;
        }
        let (mut n, mut at) = (0, i);
        while n < ROW && at + 7 <= b.len() {
            match size(&b[at..]) {
                Some(s) => (n, at) = (n + 1, at + s),
                None => {
                    n = 0;
                    break;
                }
            }
        }
        if n == ROW {
            return i;
        }
        if n > most {
            (best, most) = (i, n); // there is not enough to be sure
        }
    }
    best
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn nothing_that_arrives_breaks_it() {
        let mp3 = [&[0xff, 0xfb, 0x90, 0x64][..], &[0; 413]].concat().repeat(5);
        let aac = [&[0xff, 0xf1, 0x50, 0x80, 0x02, 0x1f, 0xfc][..], &[0; 9]].concat().repeat(5);
        noise::spoil(&[&mp3, &aac], 20_000, |b| {
            assert!(first(b) <= b.len());
            let mut at = 0;
            while let Frame::Whole(n, _) = frame(&b[at..]) {
                at += n;
            }
        });
    }

    #[test]
    fn measures_frames() {
        let mut mp3 = vec![0xFF, 0xFB, 0x90, 0x64]; // 128 kbps, 44100 Hz
        mp3.resize(417, 0);
        assert_eq!(frame(&mp3), Frame::Whole(417, 1152));
        mp3[2] |= 2;
        assert_eq!(frame(&mp3), Frame::Short, "one more byte of padding");
        let aac = [0xFF, 0xF1, 0x50, 0x80, 0x2E, 0x7F, 0xFC];
        assert_eq!(size(&aac), Some(371));
        assert_eq!(frame(b"RIFF1234"), Frame::No);
    }

    #[test]
    fn a_false_beginning_is_not_enough() {
        let mut one = vec![0xFFu8, 0xFB, 0x90, 0x64];
        one.resize(417, 0x55);
        let mut b = vec![1, 2, 0xFF, 0xFB, 0x90, 9, 9, 9, 9, 9, 9];
        let real = b.len();
        for _ in 0..5 {
            b.extend_from_slice(&one);
        }
        assert_eq!(first(&b), real);
    }
}
