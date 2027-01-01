//! The little of MP4 that is needed to send sound in short pieces: what to know before the first one, and each of them.

use sound::RATE;

fn bx(name: &[u8; 4], parts: &[&[u8]]) -> Vec<u8> {
    let n = 8 + parts.iter().map(|p| p.len()).sum::<usize>();
    let mut b = Vec::with_capacity(n);
    b.extend_from_slice(&(n as u32).to_be_bytes());
    b.extend_from_slice(name);
    for p in parts {
        b.extend_from_slice(p);
    }
    b
}

/// Numbers of 32 bits, one after the other.
fn words(v: &[u32]) -> Vec<u8> {
    v.iter().flat_map(|x| x.to_be_bytes()).collect()
}

fn halves(v: &[u16]) -> Vec<u8> {
    v.iter().flat_map(|x| x.to_be_bytes()).collect()
}

const ADTS: usize = 7;
const RATE32: u32 = RATE as u32;

/// Describes the sound of an AAC frame: rate and channels.
pub fn head(adts: &[u8]) -> Vec<u8> {
    let (profile, rate, channels) = ((adts[2] >> 6) + 1, adts[2] >> 2 & 15, (adts[2] & 1) << 2 | adts[3] >> 6);
    let mut es = vec![3, 25, 0, 1, 0, 4, 17, 0x40, 0x15, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 5, 2];
    es.extend_from_slice(&[profile << 3 | rate >> 1, rate << 7 | channels << 3, 6, 1, 2]);
    let matrix = words(&[0x10000, 0, 0, 0, 0x10000, 0, 0, 0, 0x4000_0000]);
    let sound = [words(&[0]), halves(&[0, 1]), vec![0; 8], halves(&[channels as u16, 16]), words(&[0, RATE32 << 16])].concat();
    let table = bx(
        b"stbl",
        &[
            &bx(b"stsd", &[&words(&[0, 1]), &bx(b"mp4a", &[&sound, &bx(b"esds", &[&words(&[0]), &es])])]),
            &bx(b"stts", &[&[0; 8]]),
            &bx(b"stsc", &[&[0; 8]]),
            &bx(b"stsz", &[&[0; 12]]),
            &bx(b"stco", &[&[0; 8]]),
        ],
    );
    let track = bx(
        b"trak",
        &[
            &bx(b"tkhd", &[&words(&[7, 0, 0, 1, 0, 0, 0, 0]), &halves(&[0, 1, 0x100, 0]), &matrix, &[0; 8]]),
            &bx(
                b"mdia",
                &[
                    &bx(b"mdhd", &[&words(&[0, 0, 0, RATE32, 0]), &halves(&[0x55c4, 0])]),
                    &bx(b"hdlr", &[&words(&[0, 0]), b"soun", &[0; 12], b"sound\0"]),
                    &bx(b"minf", &[&bx(b"smhd", &[&[0; 8]]), &bx(b"dinf", &[&bx(b"dref", &[&words(&[0, 1]), &bx(b"url ", &[&words(&[1])])])]), &table]),
                ],
            ),
        ],
    );
    let film = bx(b"mvhd", &[&words(&[0, 0, 0, RATE32, 0, 0x10000]), &halves(&[0x100, 0]), &[0; 8], &matrix, &[0; 24], &words(&[2])]);
    let all = bx(b"moov", &[&film, &track, &bx(b"mvex", &[&bx(b"trex", &[&words(&[0, 1, 1, 1024, 0, 0])])])]);
    [bx(b"ftyp", &[b"iso6", &words(&[0]), b"iso6cmfcmp41"]), all].concat()
}

/// Wraps some AAC frames. `at` is the place of the first one, in samples. A title, if there is one, goes before them.
pub fn piece(number: u32, at: i64, frames: &[impl AsRef<[u8]>], title: &str) -> Vec<u8> {
    let sizes: Vec<u32> = frames.iter().map(|f| (f.as_ref().len() - ADTS) as u32).collect();
    let moof = |offset: u32| {
        bx(
            b"moof",
            &[
                &bx(b"mfhd", &[&words(&[0, number])]),
                &bx(
                    b"traf",
                    &[
                        &bx(b"tfhd", &[&words(&[0x02_0000, 1])]),
                        &bx(b"tfdt", &[&words(&[1 << 24]), &(at as u64).to_be_bytes()]),
                        &bx(b"trun", &[&words(&[0x00_0201, frames.len() as u32, offset]), &words(&sizes)]),
                    ],
                ),
            ],
        )
    };
    let mut b = vec![];
    if !title.is_empty() {
        let tag = id3(&[id3_text("TIT2", title)]);
        b = bx(b"emsg", &[&words(&[1 << 24, RATE32]), &(at as u64).to_be_bytes(), &words(&[0, number]), b"https://aomedia.org/emsg/ID3\0\0", &tag]);
    }
    let long = moof(0).len() as u32;
    b.extend_from_slice(&moof(long + 8));
    b.extend_from_slice(&(8 + sizes.iter().sum::<u32>()).to_be_bytes());
    b.extend_from_slice(b"mdat");
    for f in frames {
        b.extend_from_slice(&f.as_ref()[ADTS..]);
    }
    b
}

fn id3_size(n: usize) -> [u8; 4] {
    [(n >> 21 & 127) as u8, (n >> 14 & 127) as u8, (n >> 7 & 127) as u8, (n & 127) as u8]
}

fn id3_tag(name: &str, b: &[u8]) -> Vec<u8> {
    [name.as_bytes(), &id3_size(b.len()), &[0, 0], b].concat()
}

fn id3_text(name: &str, text: &str) -> Vec<u8> {
    id3_tag(name, &[&[3], text.as_bytes()].concat())
}

fn id3(tags: &[Vec<u8>]) -> Vec<u8> {
    let all = tags.concat();
    [b"ID3\x04\0\0".as_slice(), &id3_size(all.len()), &all].concat()
}

/// Opens a piece of plain AAC: when it begins, in the time of an MPEG stream, and what is playing.
pub fn opening(sample: i64, title: &str) -> Vec<u8> {
    let rate = RATE as i64;
    let time = (sample / rate * 90000 + sample % rate * 90000 / rate) as u64 & ((1 << 33) - 1);
    let mut tags = vec![id3_tag("PRIV", &[b"com.apple.streaming.transportStreamTimestamp\0".as_slice(), &time.to_be_bytes()].concat())];
    if !title.is_empty() {
        tags.push(id3_text("TIT2", title));
    }
    id3(&tags)
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Goes through the boxes and checks that every one ends where it says.
    fn walk(b: &[u8], names: &mut Vec<String>) {
        let mut at = 0;
        while at < b.len() {
            let n = u32::from_be_bytes(b[at..at + 4].try_into().unwrap()) as usize;
            let name = String::from_utf8_lossy(&b[at + 4..at + 8]).into_owned();
            assert!(n >= 8 && at + n <= b.len(), "{name} is {n} long");
            if ["moov", "trak", "mdia", "minf", "stbl", "mvex", "moof", "traf", "dinf"].contains(&&*name) {
                walk(&b[at + 8..at + n], names);
            }
            names.push(name);
            at += n;
        }
    }

    #[test]
    fn boxes_are_whole() {
        let frame = [0xFFu8, 0xF1, 0x50, 0x80, 0x01, 0x7F, 0xFC, 1, 2, 3, 4];
        let mut names = vec![];
        let h = head(&frame);
        walk(&h, &mut names);
        for n in ["ftyp", "mvhd", "tkhd", "stsd", "trex"] {
            assert!(names.iter().any(|x| x == n), "{n} is missing");
        }
        let at = h.windows(4).position(|w| w == b"tkhd").unwrap();
        assert_eq!(u32::from_be_bytes(h[at - 4..at].try_into().unwrap()), 92, "what the standard says");
        let at = h.windows(4).position(|w| w == b"mvhd").unwrap();
        assert_eq!(u32::from_be_bytes(h[at - 4..at].try_into().unwrap()), 108);
        let mut names = vec![];
        let p = piece(7, 44100, &[frame.to_vec(), frame.to_vec()], "A - B");
        walk(&p, &mut names);
        assert_eq!(names.first().unwrap(), "emsg");
        assert!(p.ends_with(&[1, 2, 3, 4, 1, 2, 3, 4]));
    }

    #[test]
    fn a_piece_says_when_it_begins() {
        let o = opening(44100 * 10, "A - B");
        assert!(o.starts_with(b"ID3\x04"));
        assert_eq!(o.len() - 10, (o[8] as usize) << 7 | o[9] as usize);
        let at = o.windows(9).position(|w| w == b"Timestamp").unwrap() + 10;
        assert_eq!(u64::from_be_bytes(o[at..at + 8].try_into().unwrap()), 900_000);
    }
}
