//! The picture of a card changes 15 times a second, and the platforms want 30: half of them, at any speed. Encoding each one twice
//! would cost as much as encoding two of them, so the encoder receives only those that changed. In between goes a picture written
//! here, which says "the same as before" for every square of the image: a few bytes, and no work for anybody.

use base::flv::{PICTURE, Tag};
use std::collections::HashSet;
use std::sync::Mutex;

/// Knows which pictures the encoder did not receive, and puts them back in the stream that comes out of it.
pub struct Repeats {
    fps: f64,
    missing: Mutex<HashSet<i64>>, // by their number
}

/// The other end of `Repeats`, where the stream passes.
#[derive(Default)]
pub struct Passing {
    base: Option<i64>,        // the time of picture 0, in milliseconds
    next: Option<(i64, Tag)>, // a repeated picture, waiting for its turn, and its time
    stream: Option<Stream>,
}

/// What must be known of a stream to add a picture to it.
#[derive(Clone, Copy, Debug, PartialEq)]
struct Stream {
    bits: usize, // of the number that every picture has
    squares: usize,
    quality: i32,  // the one a picture starts from
    weights: bool, // pictures may get lighter or darker
    filter: bool,  // it can be turned off
}

impl Repeats {
    pub fn new(fps: i64) -> Repeats {
        Repeats { fps: fps as f64, missing: Mutex::default() }
    }

    pub fn skip(&self, n: i64) {
        self.missing.lock().unwrap().insert(n);
    }

    /// Hands over a piece of the stream, and the repeated pictures that go before it.
    pub fn pass(&self, p: &mut Passing, tag: Tag, mut out: impl FnMut(Tag)) {
        let c = tag.content();
        let picture = tag.kind() == PICTURE && c.len() > 5;
        if picture && c[1] == 0 {
            p.stream = Stream::read(&c[5..]);
            return out(tag);
        }
        let at = tag.at();
        if p.next.as_ref().is_some_and(|n| picture || at >= n.0) {
            out(p.next.take().unwrap().1);
        }
        out(tag.clone());
        if !picture || c[1] != 1 {
            return;
        }
        let base = *p.base.get_or_insert(at);
        let n = ((at - base) as f64 * self.fps / 1000.0).round() as i64 + 1;
        if !self.missing.lock().unwrap().remove(&n) {
            return;
        }
        if let Some(data) = p.stream.and_then(|s| s.repeat(&c[5..])) {
            let at = base + (n as f64 * 1000.0 / self.fps).round() as i64;
            p.next = Some((at, picture_tag(0x27, 1, at, &[&data])));
        }
    }
}

/// Writes a picture as FLV wants it.
pub fn picture_tag(kind: u8, packet: u8, at: i64, data: &[&[u8]]) -> Tag {
    let n = 5 + data.iter().map(|d| d.len()).sum::<usize>();
    let mut b = Vec::with_capacity(n + 15);
    b.push(PICTURE);
    b.extend_from_slice(&(n as u32).to_be_bytes()[1..]);
    b.extend_from_slice(&(at as u32).to_be_bytes()[1..]);
    b.extend_from_slice(&[(at >> 24) as u8, 0, 0, 0, kind, packet, 0, 0, 0]);
    data.iter().for_each(|d| b.extend_from_slice(d));
    b.extend_from_slice(&(11 + n as u32).to_be_bytes());
    Tag(b.into())
}

/// Takes what tells how to read a video out of its heading, in the form that goes before a complete picture.
pub fn inside(setup: &Tag) -> Vec<u8> {
    let read = || {
        let b = setup.content().get(5..).filter(|b| b.len() >= 8 && b[0] == 1)?;
        let mut out = vec![];
        let (mut n, mut rest) = (b[5] & 31, &b[6..]);
        for part in 0..2 {
            for _ in 0..n {
                let size = u16::from_be_bytes(rest.first_chunk().copied()?) as usize;
                out.extend_from_slice(&(size as u32).to_be_bytes());
                out.extend_from_slice(rest.get(2..2 + size)?);
                rest = &rest[2 + size..];
            }
            if part == 0 {
                (n, rest) = (*rest.first()?, &rest[1..]);
            }
        }
        Some(out)
    };
    read().unwrap_or_default()
}

/// How much of the range goes to "this square is different", for each step of confidence from the 42nd on.
const UNLIKELY: [[u32; 4]; 21] = [
    [16, 20, 23, 27],
    [15, 19, 22, 25],
    [14, 18, 21, 24],
    [14, 17, 20, 23],
    [13, 16, 19, 22],
    [12, 15, 18, 21],
    [12, 14, 17, 20],
    [11, 14, 16, 19],
    [11, 13, 15, 18],
    [10, 12, 15, 17],
    [10, 12, 14, 16],
    [9, 11, 13, 15],
    [9, 11, 12, 14],
    [8, 10, 12, 14],
    [8, 9, 11, 13],
    [7, 9, 11, 12],
    [7, 9, 10, 12],
    [7, 8, 10, 11],
    [6, 8, 9, 11],
    [6, 7, 9, 10],
    [6, 7, 8, 9],
];

impl Stream {
    /// Reads the description of a stream. Anything that the encoder does not do today makes it give up.
    fn read(b: &[u8]) -> Option<Stream> {
        if b.len() < 8 || b[0] != 1 || b[4] & 3 != 3 || b[5] & 31 != 1 {
            return None;
        }
        let n = u16::from_be_bytes([b[6], b[7]]) as usize;
        let mut sps = Bits::new(b.get(9..8 + n)?);
        let b = b.get(8 + n..).filter(|b| b.len() > 4 && b[0] == 1)?;
        let n = u16::from_be_bytes([b[1], b[2]]) as usize;
        let mut pps = Bits::new(b.get(4..3 + n)?);
        let profile = sps.u(8)?;
        sps.u(16)?;
        sps.ue()?;
        if profile == 100 {
            let colors = sps.ue()?;
            sps.ue()?;
            sps.ue()?;
            sps.u(1)?;
            if colors != 1 || sps.u(1)? != 0 {
                return None;
            }
        } else if profile != 77 {
            return None;
        }
        let bits = sps.ue()? as usize + 4;
        if sps.ue()? != 2 || bits > 16 {
            return None; // they are not shown as they come
        }
        sps.ue()?;
        sps.u(1)?;
        let squares = (sps.ue()? as usize + 1) * (sps.ue()? as usize + 1);
        let whole = sps.u(1)? == 1;
        // The last of the three is the arithmetic coding.
        if pps.ue()? != 0 || pps.ue()? != 0 || pps.u(1)? != 1 {
            return None;
        }
        pps.u(1)?;
        let groups = pps.ue()?;
        pps.ue()?;
        pps.ue()?;
        let weights = pps.u(1)? == 1;
        pps.u(2)?;
        let quality = 26 + pps.se()?;
        pps.se()?;
        pps.se()?;
        let filter = pps.u(1)? == 1;
        pps.u(1)?;
        (whole && groups == 0 && pps.u(1)? == 0).then_some(Stream { bits, squares, quality, weights, filter })
    }

    /// Writes the picture after this one, the same as this one.
    fn repeat(&self, mut b: &[u8]) -> Option<Vec<u8>> {
        while b.len() > 4 {
            let n = u32::from_be_bytes(*b.first_chunk()?) as usize;
            let unit = b.get(4..4 + n)?;
            b = &b[4 + n..];
            if !matches!(unit.first()? & 31, 1 | 5) {
                continue;
            }
            let mut r = Bits::new(&unit[1..unit.len().min(24)]);
            r.ue()?;
            r.ue()?;
            r.ue()?;
            let number = r.u(self.bits)?;
            let mut w = Pen::default();
            w.ue(0); // from the first square
            w.ue(5); // it looks back
            w.ue(0);
            w.u((number + 1) & ((1 << self.bits) - 1), self.bits);
            w.u(1, 1); // to one picture only
            w.ue(0);
            w.u(0, 1);
            if self.weights {
                // As bright as it is.
                w.ue(0);
                w.ue(0);
                w.u(0, 2);
            }
            w.ue(0);
            w.ue((2 * (51 - self.quality) - 1).max(0) as u32); // the worst quality is where "the same as before" is the most likely
            if self.filter {
                w.ue(1); // no filter
            }
            while w.n & 7 != 0 {
                w.u(1, 1);
            }
            w.same(self.squares);
            let p = w.end(0x01); // nobody looks back at it
            return Some([&(p.len() as u32).to_be_bytes()[..], &p].concat());
        }
        None
    }
}

/// Reads numbers of any length.
struct Bits {
    b: Vec<u8>,
    at: usize,
}

impl Bits {
    /// Takes away the bytes that keep the content from looking like the beginning of something else.
    fn new(b: &[u8]) -> Bits {
        let mut out = Vec::with_capacity(b.len());
        let mut zeros = 0;
        for v in b {
            if zeros >= 2 && *v == 3 {
                zeros = 0;
                continue;
            }
            out.push(*v);
            zeros = if *v == 0 { zeros + 1 } else { 0 };
        }
        Bits { b: out, at: 0 }
    }

    fn u(&mut self, n: usize) -> Option<u32> {
        let mut v = 0;
        for _ in 0..n {
            v = v << 1 | (self.b.get(self.at >> 3)? >> (7 - (self.at & 7)) & 1) as u32;
            self.at += 1;
        }
        Some(v)
    }

    fn ue(&mut self) -> Option<u32> {
        let mut n = 0;
        while self.u(1)? == 0 {
            n += 1;
        }
        if n > 31 { None } else { Some((1u32 << n) - 1 + self.u(n)?) }
    }

    /// A number that may be negative.
    fn se(&mut self) -> Option<i32> {
        let v = self.ue()? as i32;
        Some(if v & 1 == 0 { -v / 2 } else { (v + 1) / 2 })
    }
}

/// Writes them.
#[derive(Default)]
struct Pen {
    b: Vec<u8>,
    n: usize,
}

impl Pen {
    fn u(&mut self, v: u32, n: usize) {
        for i in (0..n).rev() {
            if self.n & 7 == 0 {
                self.b.push(0);
            }
            let bit = if i < 32 { v >> i & 1 } else { 0 };
            self.b[self.n >> 3] |= (bit as u8) << (7 - (self.n & 7));
            self.n += 1;
        }
    }

    fn ue(&mut self, v: u32) {
        let n = (v + 1).ilog2() as usize;
        self.u(0, n);
        self.u(v + 1, n + 1);
    }

    /// Writes "as before" for so many squares, in arithmetic coding. It is always the likely answer, so the lower end of the range
    /// stays at zero until the end, and so do the bits that come out.
    fn same(&mut self, squares: usize) {
        let (mut size, mut zeros) = (510, -1i64); // the first bit is not written
        let mut narrow = |by: u32| {
            size -= by;
            if size < 256 {
                size *= 2;
                zeros += 1;
            }
            size
        };
        let mut now = 510u32;
        for i in 0..squares {
            now = narrow(UNLIKELY[i.min(UNLIKELY.len() - 1)][(now >> 6 & 3) as usize]);
            if i < squares - 1 {
                now = narrow(2); // it goes on
            }
        }
        self.u(0, zeros.max(0) as usize);
        self.u((now - 2) | 1, 10); // it ends here: the last bit is the one that closes every unit
    }

    fn end(&self, head: u8) -> Vec<u8> {
        let mut out = vec![head];
        let mut zeros = 0;
        for v in &self.b {
            if zeros >= 2 && *v <= 3 {
                out.push(3);
                zeros = 0;
            }
            out.push(*v);
            zeros = if *v == 0 { zeros + 1 } else { 0 };
        }
        out
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use base::flv;
    use std::io::Write;
    use std::process::{Command, Stdio};

    fn run(args: &[&str], input: &[u8]) -> Vec<u8> {
        let mut c = Command::new(args[0]).args(&args[1..]).stdin(Stdio::piped()).stdout(Stdio::piped()).stderr(Stdio::piped()).spawn().unwrap();
        let mut to = c.stdin.take().unwrap();
        let input = input.to_vec();
        let t = std::thread::spawn(move || to.write_all(&input));
        let o = c.wait_with_output().unwrap();
        let _ = t.join().unwrap();
        let said = String::from_utf8_lossy(&o.stderr);
        assert!(o.status.success() && said.trim().is_empty(), "{args:?}: {said}");
        o.stdout
    }

    /// The added pictures must be real ones for whoever reads the stream: ffmpeg is asked to complain about anything.
    #[test]
    fn repeats() {
        const TOTAL: usize = 180;
        for (w, h) in [(640, 360), (720, 1280), (1920, 1080)] {
            // Six seconds: half of the pictures are missing, except in the third second, when all of them are there.
            let source = format!("testsrc2=s={w}x{h}:r=30");
            let total = TOTAL.to_string();
            let pics = run(&["ffmpeg", "-v", "error", "-f", "lavfi", "-i", &source, "-frames:v", &total, "-f", "rawvideo", "-pix_fmt", "yuv420p", "pipe:1"], &[]);
            let weight = w * h * 3 / 2;
            assert_eq!(pics.len(), TOTAL * weight);
            let mut input = b"DKIF\x00\x00\x20\x00I420".to_vec();
            input.extend_from_slice(&[(w as u16).to_le_bytes(), (h as u16).to_le_bytes()].concat());
            input.extend_from_slice(&[30u32.to_le_bytes(), 1u32.to_le_bytes(), [0; 4], [0; 4]].concat());
            let r = Repeats::new(30);
            let mut added = vec![];
            for n in 0..TOTAL {
                let missing = n % 2 == 1 && n / 30 != 2;
                added.push(missing);
                if missing {
                    r.skip(n as i64);
                    continue;
                }
                input.extend_from_slice(&(weight as u32).to_le_bytes());
                input.extend_from_slice(&(n as u64).to_le_bytes());
                input.extend_from_slice(&pics[n * weight..][..weight]);
            }
            let how = "-fps_mode passthrough -enc_time_base 1:30 -force_key_frames expr:gte(t,n_forced*2) -c:v libx264 -preset superfast -x264-params rc-lookahead=10:mbtree=1 -g 60 -bf 0 -sc_threshold 0 -b:v 3000k -c:a aac -flvflags no_duration_filesize -f flv pipe:1";
            let from = "ffmpeg -v error -f ivf -i pipe:0 -f lavfi -t 6 -i sine=r=48000";
            let film = run(&from.split(' ').chain(how.split(' ')).collect::<Vec<_>>(), &input);
            let mut out = film[..flv::OPENING.len()].to_vec();
            let mut p = Passing::default();
            for t in flv::split(film[flv::OPENING.len()..].to_vec().into()) {
                r.pass(&mut p, t, |t| out.extend_from_slice(&t.0));
            }
            println!("{w}x{h}: {} bytes, {} with the added pictures", film.len(), out.len());
            let file = std::env::temp_dir().join(format!("repeats-{w}-{}.flv", std::process::id()));
            std::fs::write(&file, &out).unwrap();
            let to = file.to_str().unwrap();
            run(&["ffmpeg", "-v", "warning", "-err_detect", "explode", "-xerror", "-i", to, "-map", "0:v", "-fps_mode", "passthrough", "-f", "null", "-"], &[]);
            let times = run(&["ffprobe", "-v", "error", "-select_streams", "v", "-show_entries", "packet=pts_time", "-of", "csv=p=0", to], &[]);
            let times: Vec<f64> = String::from_utf8(times).unwrap().split_whitespace().map(|t| t.trim_end_matches(',').parse().unwrap()).collect();
            assert!(times.len() >= TOTAL - 1, "{} pictures", times.len());
            assert!(times.windows(2).all(|t| (0.030..0.037).contains(&(t[1] - t[0]))), "{times:?}");
            // Each added picture is the one before it, dot by dot.
            let seen = run(&["ffmpeg", "-v", "error", "-i", to, "-fps_mode", "passthrough", "-f", "rawvideo", "-pix_fmt", "yuv420p", "pipe:1"], &[]);
            let seen: Vec<_> = seen.chunks_exact(weight).collect();
            for n in 1..seen.len() {
                assert_eq!(seen[n] == seen[n - 1], added[n], "{w}x{h}: picture {n}");
            }
            let _ = std::fs::remove_file(file);
        }
    }
}
