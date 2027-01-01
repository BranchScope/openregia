//! Writes the details of a track in its file, without compressing it again.

use crate::input::{file, picture};
use crate::{Fail, MINUTE, Result, args, ending, id3, input, probe, run};
use base::err;
use base64::prelude::{BASE64_STANDARD, Engine};
use std::collections::BTreeMap;
use std::path::{Path, PathBuf};

/// What to do with the picture of a file.
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub enum Cover<'a> {
    #[default]
    Keep,
    Gone,
    New(&'a Path),
}

/// Files that go away with who made them.
struct Passing(PathBuf);

impl Drop for Passing {
    fn drop(&mut self) {
        let _ = std::fs::remove_file(&self.0);
    }
}

fn beside(p: &Path, end: &str) -> PathBuf {
    let mut s = p.as_os_str().to_owned();
    s.push(end);
    s.into()
}

/// Whether a detail holds the words of the song.
pub fn is_words(k: &str) -> bool {
    let k = k.to_lowercase();
    k.starts_with("lyrics") || k == "unsyncedlyrics" || k == "uslt"
}

/// Copies a file with other details. What is empty leaves the file, all the others stay (ReplayGain, MusicBrainz…).
pub async fn write_tags(src: &Path, dst: &Path, tags: &[(String, String)], art: Cover<'_>) -> Result<()> {
    let before = probe(src).await?;
    let mut tags: BTreeMap<String, String> = tags.iter().cloned().collect();
    // The day is worth keeping, when it is there.
    if tags.get("date").is_some_and(|y| !y.is_empty() && before.tags.get("date").is_some_and(|d| d.starts_with(y))) {
        tags.remove("date");
    }
    let kind = ending(&src.to_string_lossy());
    let words = tags.get("lyrics").cloned();
    let mut lang = "XXX".to_string();
    if words.is_some() {
        // The words of a song go by many names: one is enough.
        for k in before.tags.keys().filter(|k| is_words(k) && *k != "lyrics") {
            tags.insert(k.clone(), String::new());
            if let Some(l) = k.strip_prefix("lyrics-").filter(|l| l.len() == 3 && l.is_ascii()) {
                lang = l.into();
            }
        }
    }
    let in_stream = matches!(&*kind, "ogg" | "oga" | "opus");
    let mut a = args!["-v error -y", input(src)];
    let (mut list, mut pic) = (None, None);
    let mut attached = false;
    match art {
        // Here a cover is a detail like the others, too long for a command.
        Cover::New(_) | Cover::Keep if in_stream && (matches!(art, Cover::New(_)) || before.has_art) => {
            let from = match art {
                Cover::New(p) => p.to_path_buf(),
                _ => {
                    let p = pic.insert(Passing(beside(dst, ".cover")));
                    let what = args!["-v error -y", input(src), "-map", format!("0:{}", before.cover), "-c copy -frames:v 1 -f image2", file(&p.0)];
                    run("ffmpeg", MINUTE, what).await?;
                    p.0.clone()
                }
            };
            let l = list.insert(Passing(beside(dst, ".tags")));
            tokio::fs::write(&l.0, cover_list(&tokio::fs::read(from).await?)?).await?;
            a.extend(args!["-f ffmetadata -i", file(&l.0), "-map 0:a -map_metadata:s:a:0 0:s:a:0 -map_metadata:s:a:0 1:g"]);
        }
        Cover::New(p) if matches!(&*kind, "mp3" | "m4a" | "flac") => {
            attached = true;
            a.extend(args![picture(p), "-map 0:a -map 1:v"]);
        }
        Cover::Gone if before.has_art => a.extend(args!["-map 0:a"]),
        _ => a.extend(args!["-map 0"]),
    }
    a.extend(args!["-c copy -map_metadata 0"]);
    if attached {
        a.extend(args!["-disposition:v:0 attached_pic -metadata:s:v", "title=Album cover".to_string(), "-metadata:s:v", "comment=Cover (front)".to_string()]);
    }
    match &*kind {
        "mp3" => {
            tags.remove("lyrics"); // ffmpeg writes them where nobody looks
            a.extend(args!["-id3v2_version 3 -write_id3v1 1"]);
        }
        "aac" | "aif" | "aiff" => a.extend(args!["-write_id3v2 1"]),
        _ => {}
    }
    for (k, v) in tags {
        a.extend(args![if in_stream { "-metadata:s:a:0" } else { "-metadata" }, format!("{k}={v}")]);
    }
    a.push(file(dst));
    run("ffmpeg", 5 * MINUTE, a).await?;
    let written = Passing(dst.to_path_buf()); // gone, unless all goes well
    if kind == "mp3"
        && let Some(w) = words
    {
        let to = dst.to_path_buf();
        tokio::task::spawn_blocking(move || id3::write_words(&to, &lang, &w)).await.map_err(|e| Fail::Other(e.to_string()))??;
    }
    if !probe(dst).await.is_ok_and(|i| (before.duration - i.duration).abs() <= 1.0) {
        return Err(err("the_rewritten_file_is_damaged", &[]).into());
    }
    std::mem::forget(written);
    Ok(())
}

/// A cover the way Ogg keeps it, for ffmpeg: a picture of FLAC, in letters.
fn cover_list(b: &[u8]) -> Result<String> {
    let (kind, w, h) = size_of(b).ok_or_else(|| Fail::Other("unknown picture".into()))?;
    let mut o = vec![];
    let num = |o: &mut Vec<u8>, n: usize| o.extend((n as u32).to_be_bytes());
    num(&mut o, 3); // the front
    num(&mut o, kind.len());
    o.extend(kind.as_bytes());
    [0, w, h, 24, 0, b.len()].into_iter().for_each(|n| num(&mut o, n));
    o.extend(b);
    Ok(format!(";FFMETADATA1\nMETADATA_BLOCK_PICTURE={}\n", BASE64_STANDARD.encode(o).replace('=', "\\=")))
}

/// Kind, width and height of a picture, read from its first bytes.
fn size_of(b: &[u8]) -> Option<(&'static str, usize, usize)> {
    let two = |at: usize| Some(u16::from_be_bytes(b.get(at..at + 2)?.try_into().ok()?) as usize);
    if b.starts_with(b"\x89PNG") {
        let four = |at: usize| Some(u32::from_be_bytes(b.get(at..at + 4)?.try_into().ok()?) as usize);
        return Some(("image/png", four(16)?, four(20)?));
    }
    if !b.starts_with(&[0xff, 0xd8]) {
        return None;
    }
    let mut at = 2;
    loop {
        let (mark, long) = (*b.get(at + 1)?, two(at + 2)?);
        if *b.get(at)? != 0xff {
            return None;
        }
        // The frame says how large it is; three marks in there are about other things.
        if (0xc0..=0xcf).contains(&mark) && ![0xc4, 0xc8, 0xcc].contains(&mark) {
            return Some(("image/jpeg", two(at + 7)?, two(at + 5)?));
        }
        at += 2 + long;
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::tests::made;

    #[test]
    fn what_a_picture_says() {
        let mut png = b"\x89PNG\r\n\x1a\n\0\0\0\rIHDR".to_vec();
        png.extend([0, 0, 2, 0, 0, 0, 1, 0]);
        assert_eq!(size_of(&png), Some(("image/png", 512, 256)));
        assert_eq!(size_of(&[0xff, 0xd8, 0xff, 0xe0, 0, 4, 1, 1, 0xff, 0xc0, 0, 11, 8, 1, 44, 1, 144, 3]), Some(("image/jpeg", 400, 300)));
        assert_eq!(size_of(b"GIF89a"), None);
        assert!(is_words("LYRICS-ita") && is_words("USLT") && !is_words("title"));
    }

    #[tokio::test]
    async fn words_and_covers_in_every_kind_of_file() {
        let d = tempfile::tempdir().unwrap();
        let pic = d.path().join("cover.jpg");
        run("ffmpeg", MINUTE, args!["-v error -f lavfi -i color=red:s=64x64:d=1 -frames:v 1", file(&pic)]).await.unwrap();
        for (kind, codec) in [("mp3", "libmp3lame"), ("ogg", "libvorbis"), ("opus", "libopus"), ("flac", "flac"), ("m4a", "aac")] {
            let (a, b, c) = (d.path().join(format!("a.{kind}")), d.path().join(format!("b.{kind}")), d.path().join(format!("c.{kind}")));
            made(&a, args!["-metadata date=1994-05-06 -metadata", "title=Old".to_string(), "-c:a", codec]).await;
            let tags =
                [("title", "New title"), ("artist", "Somebody"), ("date", "1994"), ("lyrics", "First line\nSecond: però")].map(|(k, v)| (k.to_string(), v.to_string()));
            write_tags(&a, &b, &tags, Cover::New(&pic)).await.unwrap();
            let i = probe(&b).await.unwrap();
            let words = i.tags.iter().find(|(k, _)| is_words(k)).map(|(_, v)| v.replace('\r', ""));
            assert!(i.has_art && i.tags["title"] == "New title" && words.as_deref() == Some("First line\nSecond: però"), "{kind}: {i:?}");
            assert!(i.tags["date"].starts_with("1994-05-06"), "{kind}: the day is gone: {i:?}");
            write_tags(&b, &c, &[("title".into(), "Again".into())], Cover::Keep).await.unwrap();
            let i = probe(&c).await.unwrap();
            assert!(i.has_art && i.tags["title"] == "Again" && i.tags.keys().any(|k| is_words(k)), "{kind}: {i:?}");
            write_tags(&c, &b, &[("lyrics".into(), String::new())], Cover::Gone).await.unwrap();
            let i = probe(&b).await.unwrap();
            assert!(!i.has_art && !i.tags.keys().any(|k| is_words(k)) && i.tags["artist"] == "Somebody", "{kind}: {i:?}");
        }
    }
}
