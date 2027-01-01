//! The chapters inside an MP3: a table and a frame for each (ID3v2 Chapter Frame Addendum).

/// Where a chapter of a file begins, in seconds.
#[derive(Clone, Debug, PartialEq)]
pub struct Mark {
    pub at: f64,
    pub title: String,
}

fn frames(l: &[Mark], length: f64, version: u8) -> Vec<u8> {
    let frame = |to: &mut Vec<u8>, id: &[u8; 4], body: &[u8]| {
        let n = body.len() as u32;
        to.extend(id);
        to.extend(if version == 4 { syncsafe(n) } else { n.to_be_bytes() });
        to.extend([0, 0]);
        to.extend(body);
    };
    let mut toc = b"toc\0".to_vec();
    toc.extend([3, l.len() as u8]); // 3: the only table, and in order
    let mut marks = vec![];
    for (i, m) in l.iter().enumerate() {
        let id = format!("ch{i}\0");
        toc.extend(id.as_bytes());
        let mut b = id.into_bytes();
        b.extend(((m.at * 1000.0) as u32).to_be_bytes());
        b.extend(((l.get(i + 1).map_or(length, |x| x.at).max(m.at) * 1000.0) as u32).to_be_bytes());
        b.extend([255; 8]); // the bytes where it begins and ends: not said, the time counts
        let mut t = vec![1, 255, 254]; // UTF-16, that both versions have
        t.extend(m.title.encode_utf16().flat_map(u16::to_le_bytes));
        frame(&mut b, b"TIT2", &t);
        frame(&mut marks, b"CHAP", &b);
    }
    let mut out = vec![];
    frame(&mut out, b"CTOC", &toc);
    out.extend(marks);
    out
}

fn syncsafe(n: u32) -> [u8; 4] {
    [21, 14, 7, 0].map(|s| (n >> s) as u8 & 127)
}

/// How much an MP3 grows with its chapters.
pub fn chapters_size(l: &[Mark], length: f64) -> usize {
    frames(l, length, 3).len()
}

/// What an MP3 begins with when the chapters are in it, and how many of its own bytes that takes the place of: they come before the tags it
/// has, and the file on the disk is not touched. `first` are its first ten bytes. Nothing for a file with tags of a kind that nobody has
/// written for years: it stays without.
pub fn chapters_front(first: &[u8], l: &[Mark], length: f64) -> Option<(Vec<u8>, u64)> {
    let (mut version, mut skip, mut old) = (3, 0, 0);
    if let [b'I', b'D', b'3', v, _, flags, size @ ..] = first
        && size.len() >= 4
    {
        if *flags != 0 || !matches!(v, 3 | 4) {
            return None;
        }
        (version, skip) = (*v, 10);
        old = size[..4].iter().fold(0, |n, b| n << 7 | u32::from(b & 127));
    }
    let f = frames(l, length, version);
    let mut out = vec![b'I', b'D', b'3', version, 0, 0];
    out.extend(syncsafe(old + f.len() as u32));
    out.extend(f);
    Some((out, skip))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test]
    async fn an_mp3_with_chapters() {
        let silence: Vec<u8> = [&[0xff, 0xfb, 0x90, 0xc4][..], &[0; 413]].concat().repeat(400); // ten seconds
        let tag = |version: u8, size: u32| [&[b'I', b'D', b'3', version, 0, 0][..], &syncsafe(size)].concat();
        let title = b"TIT2\0\0\0\x05\0\0\0Show";
        let old = |version: u8| [&tag(version, 300)[..], title, &vec![0; 300 - title.len()]].concat(); // with the empty space that programs leave
        let mark = |at: f64, title: &str| Mark { at, title: title.into() };
        let marks = [mark(0.0, "Città e mare"), mark(3.5, "音楽 🎵"), mark(7.0, "End")];
        let tmp = tempfile::tempdir().unwrap();
        for (what, front, more) in [("no tags", vec![], 10), ("version 3", old(3), 0), ("version 4", old(4), 0)] {
            let file = [&front[..], &silence].concat();
            let (head, skip) = chapters_front(&file[..10], &marks, 10.4).unwrap();
            let whole = [&head[..], &file[skip as usize..]].concat();
            assert_eq!(whole.len(), file.len() + chapters_size(&marks, 10.4) + more, "{what}");
            let p = tmp.path().join("a.mp3");
            std::fs::write(&p, &whole).unwrap();
            // ffprobe knows nothing of how they were written.
            let (out, _) =
                crate::run("ffprobe", std::time::Duration::from_secs(20), ["-v", "error", "-show_chapters", "-show_format", "-of", "json", p.to_str().unwrap()])
                    .await
                    .unwrap();
            let v: serde_json::Value = serde_json::from_slice(&out).unwrap();
            let got: Vec<Mark> =
                v["chapters"].as_array().unwrap().iter().map(|c| mark(c["start"].as_f64().unwrap() / 1000.0, c["tags"]["title"].as_str().unwrap())).collect();
            assert_eq!(got, marks, "{what}");
            assert!(front.is_empty() || v["format"]["tags"]["title"] == "Show", "{what}");
        }
        assert!(chapters_front(&tag(2, 20), &marks, 10.0).is_none()); // version 2 has no chapters
    }
}
