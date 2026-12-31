//! Titles inside the sound, as Shoutcast invented them: every 16,000 bytes, a block that says what is playing.

pub const EVERY: usize = wire::ICY_EVERY;

pub struct Icy {
    pub left: usize, // bytes of sound before the next block
    said: Option<String>,
}

impl Default for Icy {
    fn default() -> Self {
        Icy { left: EVERY, said: None }
    }
}

impl Icy {
    /// The block that goes in now.
    pub fn block(&mut self, title: &str) -> Vec<u8> {
        self.left = EVERY;
        if self.said.as_deref() == Some(title) {
            return vec![0];
        }
        self.said = Some(title.to_string());
        block(title)
    }
}

pub fn block(title: &str) -> Vec<u8> {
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
        let mut i = Icy::default();
        let b = i.block("A - B");
        assert_eq!((b.len(), b[0]), (1 + 32, 2));
        assert!(b.starts_with(b"\x02StreamTitle='A - B';\0"));
        assert_eq!(i.block("A - B"), [0]);
        assert_eq!(i.block("x").len(), 1 + 16);
        assert_eq!(block(&"x".repeat(5000))[0], 1);
        assert!(!String::from_utf8_lossy(&block("it's\n';")[..]).contains('\n'));
    }
}
