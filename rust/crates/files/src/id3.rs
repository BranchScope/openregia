use std::fs::File;
use std::io::{Read, Write};
use std::path::Path;

/// Reads the artists of an MP3. ffmpeg stops at the first one, while ID3 can hold as many as needed: in the field of the artist, and
/// in the ARTISTS field that some programs add.
pub fn artists(p: &Path) -> (Vec<String>, Vec<String>) {
    let mut h = [0; 10];
    let mut b = vec![];
    let Ok(mut f) = File::open(p) else { return Default::default() };
    if f.read_exact(&mut h).is_err() || &h[..3] != b"ID3" || h[3] != 3 && h[3] != 4 {
        return Default::default();
    }
    let _ = f.take(sizes(&h[6..], true).min(32 << 20) as u64).read_to_end(&mut b);
    fields(&b, h[3] == 4, h[5] & 0x40 != 0)
}

/// In ID3 2.4 a size has seven bits in every byte.
fn sizes(b: &[u8], seven: bool) -> usize {
    b[..4].iter().fold(0, |n, c| if seven { n << 7 | (*c & 0x7f) as usize } else { n << 8 | *c as usize })
}

fn fields(mut b: &[u8], new: bool, extended: bool) -> (Vec<String>, Vec<String>) {
    let (mut artist, mut artists) = (vec![], vec![]);
    if extended && b.len() > 4 {
        let skip = sizes(b, new) + if new { 0 } else { 4 };
        b = &b[skip.min(b.len())..];
    }
    while b.len() > 10 && b[0] != 0 {
        let (head, rest) = b.split_at(10);
        let Some((body, next)) = rest.split_at_checked(sizes(&head[4..], new)) else { break };
        match &head[..4] {
            b"TPE1" => artist = values(body),
            b"TXXX" => {
                let v = values(body);
                if v.len() > 1 && v[0].eq_ignore_ascii_case("artists") {
                    artists = v[1..].to_vec();
                }
            }
            _ => {}
        }
        b = next;
    }
    (artist, artists)
}

/// The values of a text, separated by a null.
fn values(b: &[u8]) -> Vec<String> {
    let Some((kind, b)) = b.split_first().filter(|(_, b)| !b.is_empty()) else { return vec![] };
    let s = match kind {
        0 => b.iter().map(|c| *c as char).collect(), // Latin-1
        1 | 2 => {
            // UTF-16: every value can start by telling the order of its bytes.
            let mut little = false;
            let mut u = vec![];
            for c in b.chunks_exact(2) {
                match u16::from_be_bytes([c[0], c[1]]) {
                    0xfeff => little = false,
                    0xfffe => little = true,
                    v => u.push(if little { v.swap_bytes() } else { v }),
                }
            }
            String::from_utf16_lossy(&u)
        }
        _ => String::from_utf8_lossy(b).into_owned(),
    };
    s.trim_end_matches('\0').split('\0').map(|v| v.replace('\u{FFFD}', "").trim().to_string()).collect()
}

/// Puts the words of a song in the place ID3 has for them, and takes away the ones that were elsewhere. It is for the files that ffmpeg has just
/// written: a simple header, version 3.
pub fn write_words(p: &Path, lang: &str, words: &str) -> std::io::Result<()> {
    let mut f = File::open(p)?;
    let mut h = [0; 10];
    f.read_exact(&mut h)?;
    if &h[..3] != b"ID3" || h[3] != 3 || h[5] != 0 {
        return Ok(());
    }
    let mut old = vec![0; sizes(&h[6..], true)];
    f.read_exact(&mut old)?;
    let (mut b, mut out) = (&old[..], vec![]);
    while b.len() > 10 && b[0] != 0 {
        let Some((frame, next)) = b.split_at_checked(10 + sizes(&b[4..], false)) else { break };
        b = next;
        let other = &frame[..4] == b"TXXX" && values(&frame[10..]).first().is_some_and(|k| crate::tags::is_words(k));
        if &frame[..4] != b"USLT" && !other {
            out.extend(frame);
        }
    }
    if !words.is_empty() {
        let mut body = vec![1];
        body.extend(lang.as_bytes());
        body.extend([0xff, 0xfe, 0, 0, 0xff, 0xfe]); // no title, then the words, in UTF-16
        body.extend(words.encode_utf16().flat_map(u16::to_le_bytes));
        out.extend(b"USLT");
        out.extend((body.len() as u32).to_be_bytes());
        out.extend([0, 0]);
        out.extend(body);
    }
    out.extend([0; 1024]); // some room, for the programs that write in place
    if out.len() >= 1 << 28 {
        return Ok(());
    }
    (0..4).for_each(|i| h[6 + i] = (out.len() >> (21 - 7 * i) & 0x7f) as u8);
    let tmp = p.with_extension("id3");
    let mut write = || {
        let mut t = File::create(&tmp)?;
        t.write_all(&h)?;
        t.write_all(&out)?;
        std::io::copy(&mut f, &mut t)?;
        std::fs::rename(&tmp, p)
    };
    write().inspect_err(|_| drop(std::fs::remove_file(&tmp)))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn many_artists() {
        let field = |id: &str, body: &[u8]| [id.as_bytes(), &(body.len() as u32).to_be_bytes(), &[0, 0], body].concat();
        let wide = |s: &str| [vec![1, 0xff, 0xfe], s.encode_utf16().flat_map(|u| u.to_le_bytes()).collect()].concat();
        let b = [field("TIT2", b"\0T"), field("TPE1", &wide("Mina\0Però")), field("TXXX", b"\x03ARTISTS\0Mina\0Celentano"), vec![0; 20]].concat();
        assert_eq!(fields(&b, false, false), (vec!["Mina".into(), "Però".into()], vec!["Mina".into(), "Celentano".into()]));
        assert_eq!(fields(&b[..30], false, false).0, Vec::<String>::new()); // cut in the middle
    }
}
