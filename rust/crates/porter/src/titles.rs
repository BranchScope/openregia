//! Titles inside the sound, as Shoutcast invented them: every 16,000 bytes, a block that says what is playing.

use serde::{Deserialize, Serialize};

/// Bytes of sound between two titles.
pub const TITLE_EVERY: usize = 16_000;

/// How far a listener is, between two titles.
#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Titles {
    /// Bytes to the next one.
    pub left: usize,
    /// The last one.
    pub said: String,
    /// One went out.
    pub any: bool,
}

impl Default for Titles {
    fn default() -> Titles {
        Titles { left: TITLE_EVERY, said: String::new(), any: false }
    }
}

impl Titles {
    /// Puts the titles in a piece of sound.
    pub fn write(&mut self, mut b: &[u8], title: &str, out: &mut Vec<u8>) {
        while !b.is_empty() {
            let (now, later) = b.split_at(self.left.min(b.len()));
            out.extend_from_slice(now);
            b = later;
            self.left -= now.len();
            if self.left == 0 {
                out.extend(self.block(title));
            }
        }
    }

    /// The block that goes in now.
    pub fn block(&mut self, title: &str) -> Vec<u8> {
        self.left = TITLE_EVERY;
        if self.any && self.said == title {
            return vec![0];
        }
        (self.any, self.said) = (true, title.to_string());
        title_block(title)
    }
}

/// A title as the players expect it.
pub fn title_block(title: &str) -> Vec<u8> {
    let clean: String = title.chars().map(|c| if c < ' ' { ' ' } else { c }).collect();
    let mut s = format!("StreamTitle='{}';", clean.replace("';", "’;"));
    if s.len() > 255 * 16 {
        s = "StreamTitle='';".into();
    }
    let n = s.len().div_ceil(16);
    let mut b = vec![n as u8];
    b.extend_from_slice(s.as_bytes());
    b.resize(1 + n * 16, 0);
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_title_is_said_once() {
        let mut i = Titles::default();
        let b = i.block("A - B");
        assert_eq!((b.len(), b[0]), (1 + 32, 2));
        assert!(b.starts_with(b"\x02StreamTitle='A - B';\0"));
        assert_eq!(i.block("A - B"), [0]);
        assert_eq!(i.block("x").len(), 1 + 16);
        assert_eq!(title_block(&"x".repeat(5000))[0], 1);
        assert!(!String::from_utf8_lossy(&title_block("it's\n';")[..]).contains('\n'));
    }

    #[test]
    fn the_titles_are_where_a_player_looks_for_them() {
        let (mut t, mut out) = (Titles { left: 10, ..Default::default() }, vec![]);
        t.write(&[1; 7], "a", &mut out);
        t.write(&[1; 16_010], "a", &mut out);
        assert_eq!(out.len(), 16_017 + 17 + 1);
        assert_eq!((out[10], out[10 + 17 + 16_000], t.left), (1, 0, 16_000 - 7));
    }
}
