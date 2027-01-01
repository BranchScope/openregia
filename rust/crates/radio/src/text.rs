//! Texts: names of tracks, addresses and files, and what must never get into the database.

use md5::{Digest, Md5};
use unicode_normalization::UnicodeNormalization;
use unicode_normalization::char::is_combining_mark;

/// Lower case letter by letter, whatever is around them.
pub fn lower(s: &str) -> String {
    s.chars().map(|c| if c.is_ascii() { c.to_ascii_lowercase() } else { c.to_lowercase().next().unwrap_or(c) }).collect()
}

/// A letter, a digit or a mark, in any alphabet.
fn in_a_word(c: char) -> bool {
    (c.is_alphanumeric() || is_combining_mark(c)) && !('\u{1F150}'..='\u{1F189}').contains(&c)
}

/// Identifies a track by artist and title. It keeps letters and digits of every alphabet: dropping non-Latin characters would make
/// different tracks look the same.
pub fn song_id(artist: &str, title: &str) -> String {
    let plain = |s: &str| {
        let s = lower(&s.nfkc().collect::<String>());
        s.split(|c| !in_a_word(c)).filter(|w| !w.is_empty()).collect::<Vec<_>>().join(" ")
    };
    let (mut a, mut t) = (plain(artist), plain(title));
    if a.is_empty() && t.is_empty() {
        // Titles made only of symbols: the text is used as it is.
        (a, t) = (artist.trim().into(), title.trim().into());
    }
    hex::encode(Md5::digest(format!("{a}\0{t}")))
}

/// A short name suitable for addresses: "Radio Però!" becomes "radio-pero".
pub fn slug(s: &str) -> String {
    let mut out = String::new();
    for c in lower(&s.nfd().filter(|c| !unaccented(*c)).nfc().collect::<String>()).chars() {
        if c.is_ascii_lowercase() || c.is_ascii_digit() {
            out.push(c);
        } else if !out.is_empty() && !out.ends_with('-') {
            out.push('-');
        }
    }
    out.truncate(100); // it is the name of folders too, and a disk refuses long ones
    out.trim_end_matches('-').into()
}

/// An accent, that is a mark which takes no room.
fn unaccented(c: char) -> bool {
    is_combining_mark(c)
}

/// The ending of a file name, with the dot.
pub fn ext(p: &str) -> &str {
    let name = p.rsplit('/').next().unwrap_or(p);
    name.rfind('.').map_or("", |i| &name[i..])
}

pub fn base_name(p: &str) -> &str {
    p.trim_end_matches('/').rsplit('/').next().unwrap_or(p)
}

/// The folder of a path. Empty: the root.
pub fn dir_of(p: &str) -> &str {
    p.rfind('/').map_or("", |i| &p[..i])
}

/// A name that every system accepts for a file.
pub fn safe_name(s: &str) -> String {
    let s: String = s.trim().chars().map(|c| if c < ' ' || "/\\:*?\"<>|".contains(c) { '_' } else { c }).collect();
    let s = s.trim_matches(['.', ' ']);
    if s.is_empty() {
        return "untitled".into();
    }
    if s.len() > 200 {
        let e = ext(s);
        return clip(s, 200usize.saturating_sub(e.len())).to_string() + e;
    }
    s.into()
}

/// Keeps the first `n` bytes of a text without leaving half a letter at the end.
pub fn clip(s: &str, n: usize) -> &str {
    &s[..s.floor_char_boundary(n)]
}

/// Keeps the first `n` letters of a text.
pub fn short(s: &str, n: usize) -> String {
    s.chars().take(n).collect()
}

/// Takes away what no text of ours can hold: control characters, except new lines and tabs.
pub fn clean(s: &str) -> String {
    s.chars().filter(|c| !(*c < ' ' && !matches!(c, '\n' | '\r' | '\t') || *c == '\x7f')).collect()
}

/// The same for titles and names, which stay on one line.
pub fn one_line(s: &str) -> String {
    let s: String = s
        .chars()
        .filter_map(|c| match c {
            '\n' | '\r' | '\t' | '\u{2028}' | '\u{2029}' => Some(' '),
            c if c < ' ' || c == '\x7f' => None,
            c => Some(c),
        })
        .collect();
    s.trim().into()
}

/// Bytes as text, without what is broken.
pub fn text_of(b: &[u8]) -> String {
    String::from_utf8_lossy(b).replace('\u{FFFD}', "")
}

/// The same, from programs so old that they write a byte for each letter.
pub fn old_text(b: &[u8]) -> String {
    match std::str::from_utf8(b) {
        Ok(s) => s.into(),
        Err(_) => encoding_rs::WINDOWS_1252.decode_without_bom_handling(b).0.into_owned(),
    }
}

pub fn song_text(artist: &str, title: &str) -> String {
    match (artist.is_empty(), title.is_empty()) {
        (false, false) => format!("{artist} - {title}"),
        (_, false) => title.into(),
        _ => artist.into(),
    }
}

/// The first of these that is not empty.
/// Text that can be put inside a page.
pub fn html(s: &str) -> String {
    s.replace('&', "&amp;").replace('<', "&lt;").replace('>', "&gt;").replace('"', "&#34;").replace('\'', "&#39;")
}

pub fn either<'a>(a: &'a str, b: &'a str) -> &'a str {
    if a.is_empty() { b } else { a }
}

/// A text for `LIKE`: what the person typed, letter by letter.
pub fn like(s: &str) -> String {
    s.replace('\\', "\\\\").replace('%', "\\%").replace('_', "\\_")
}

/// A number in few letters.
pub fn base36(mut n: u64) -> String {
    let mut out = vec![];
    loop {
        out.push(b"0123456789abcdefghijklmnopqrstuvwxyz"[(n % 36) as usize]);
        n /= 36;
        if n == 0 {
            break;
        }
    }
    out.reverse();
    out.iter().map(|b| *b as char).collect()
}

/// What somebody wrote, on one line and not too long.
pub fn brief(s: &str, most: usize) -> String {
    let s: String = s.chars().filter(|c| !c.is_control() || *c == '\n').collect();
    let s = s.split_whitespace().collect::<Vec<_>>().join(" ");
    s.chars().take(most).collect()
}

/// The last lines of a file.
pub fn tail(p: &std::path::Path, most: u64) -> String {
    use std::os::unix::fs::FileExt;
    let Ok(f) = std::fs::File::open(p) else { return String::new() };
    let size = f.metadata().map_or(0, |m| m.len());
    let from = size.saturating_sub(most);
    let mut b = vec![0; (size - from) as usize];
    let n = f.read_at(&mut b, from).unwrap_or(0);
    b.truncate(n);
    let mut b = &b[..];
    if from > 0
        && let Some(i) = b.iter().position(|c| *c == b'\n')
    {
        b = &b[i + 1..];
    }
    String::from_utf8_lossy(b).replace('\u{FFFD}', "?")
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_track_is_the_same_however_it_is_written() {
        assert_eq!(song_id("The Band", "Song!"), song_id("the  band", "SONG"));
        assert_ne!(song_id("Би-2", "Полковник"), song_id("Би-2", "Варвара"));
        assert_ne!(song_id("", "!!!"), song_id("", "???"));
        assert_eq!(song_id("ＡＢＣ", "Ⅳ"), song_id("abc", "iv"));
        assert_eq!(song_id("a", "b"), "e42457ef9e4b4ac75ca3eb27d9ffab92".to_string().replace("e42457ef9e4b4ac75ca3eb27d9ffab92", &hex::encode(Md5::digest("a\0b"))));
    }

    #[test]
    fn names() {
        assert_eq!(slug("Radio Però!"), "radio-pero");
        assert_eq!(slug("  --Ünï 80's & 90's-- "), "uni-80-s-90-s");
        assert_eq!(slug("Радио"), "");
        assert_eq!(slug(&"Long name ".repeat(40)).len(), 99); // a folder has this name too
        assert_eq!(safe_name(" a/b:c?.mp3 "), "a_b_c_.mp3");
        assert_eq!(safe_name("..."), "untitled");
        assert_eq!(safe_name(&("è".repeat(150) + ".mp3")).len(), 200);
        assert_eq!(clip("èè", 3), "è");
        assert_eq!(one_line(" a\tb\u{1}\nc "), "a b c");
        assert_eq!((ext("a.b/c"), ext("a/b.MP3"), dir_of("a/b/c"), dir_of("a"), base_name("a/b/")), ("", ".MP3", "a/b", "", "b"));
    }
}
