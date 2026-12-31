//! The copies of the key that a code or a password opens.

use crate::{CODE, DOMAIN, Key, NONCE, PASSWORD, TAG, Wrong, derive, from_64, random, seal, unseal};
use argon2::{Algorithm, Argon2, Params, Version};
use base64::Engine;
use base64::prelude::BASE64_STANDARD;
use chacha20poly1305::{KeyInit, XChaCha20Poly1305};
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};

const ROUNDS: u32 = 3;
const MEMORY: u32 = 64 << 10; // KiB

/// A copy of the key, closed with a code or with a password.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Box {
    #[serde(with = "bytes")]
    pub salt: Vec<u8>,
    /// Of Argon2id, only for a password.
    #[serde(skip_serializing_if = "zero")]
    pub time: u32,
    #[serde(skip_serializing_if = "zero")]
    pub memory: u32,
    #[serde(with = "bytes")]
    pub data: Vec<u8>,
}

fn zero(n: &u32) -> bool {
    *n == 0
}

/// Bytes in JSON as base64.
mod bytes {
    use super::*;
    use serde::{Deserializer, Serializer};

    pub fn serialize<S: Serializer>(b: &[u8], s: S) -> Result<S::Ok, S::Error> {
        s.serialize_str(&BASE64_STANDARD.encode(b))
    }

    pub fn deserialize<'de, D: Deserializer<'de>>(d: D) -> Result<Vec<u8>, D::Error> {
        let s = Option::<String>::deserialize(d)?.unwrap_or_default();
        from_64(&s).ok_or_else(|| serde::de::Error::custom("not base64"))
    }
}

/// Without I, L, O and U, which people mistake for others.
const LETTERS: &[u8; 32] = b"0123456789ABCDEFGHJKMNPQRSTVWXYZ";
/// Characters of 5 bits. There are two more to notice a mistake.
const LONG: usize = 26;

fn check(s: &str) -> String {
    let h = Sha256::digest(format!("{DOMAIN}check {s}"));
    [h[0], h[1]].iter().map(|b| LETTERS[(b & 31) as usize] as char).collect()
}

/// Makes a recovery code: seven groups of four characters.
pub fn new_code() -> String {
    let s: String = random::<LONG>().iter().map(|b| LETTERS[(b & 31) as usize] as char).collect();
    let s = s.clone() + &check(&s);
    s.as_bytes().chunks(4).map(|g| std::str::from_utf8(g).unwrap()).collect::<Vec<_>>().join("-")
}

/// Reads a code as people write it. None: it cannot be one.
pub fn clean_code(s: &str) -> Option<String> {
    let s: String = s
        .to_uppercase()
        .chars()
        .filter_map(|c| match c {
            'O' => Some('0'),
            'I' | 'L' => Some('1'),
            c => LETTERS.contains(&(u8::try_from(c).ok()?)).then_some(c),
        })
        .collect();
    let (code, sum) = s.split_at_checked(LONG)?;
    (check(code) == sum).then(|| code.to_string())
}

impl Box {
    /// The key that opens it: from a code, or from a password.
    pub(crate) fn opener(&self, kind: &str, secret: &str) -> Option<[u8; 32]> {
        if kind == CODE {
            return Some(derive(clean_code(secret)?.as_bytes(), &self.salt, "recovery code"));
        }
        if self.time == 0 || self.time > 20 || self.memory < 8 << 10 || self.memory > 512 << 10 || self.salt.len() < 16 {
            return None; // from a file somebody else could have written
        }
        let mut out = [0; 32];
        let p = Params::new(self.memory, self.time, 1, Some(32)).ok()?;
        Argon2::new(Algorithm::Argon2id, Version::V0x13, p).hash_password_into(secret.as_bytes(), &self.salt, &mut out).ok()?;
        Some(out)
    }

    fn close(&mut self, key: &[u8; 32], about: &str, text: &str) {
        self.data = seal(&XChaCha20Poly1305::new(&(*key).into()), text.as_bytes(), format!("{DOMAIN}{about}").as_bytes());
    }

    fn open(&self, key: &[u8; 32], about: &str) -> Result<Key, Wrong> {
        if self.data.len() < NONCE + TAG {
            return Err(Wrong);
        }
        let t = unseal(&XChaCha20Poly1305::new(&(*key).into()), &self.data, format!("{DOMAIN}{about}").as_bytes())?;
        Key::parse(&String::from_utf8_lossy(&t))
    }

    /// Opens the copy of the key with that number.
    pub fn give(&self, kind: &str, id: &str, secret: &str) -> Result<Key, Wrong> {
        let k = self.open(&self.opener(kind, secret).ok_or(Wrong)?, &format!("{kind} {id}"))?;
        if k.id == id { Ok(k) } else { Err(Wrong) }
    }

    /// Opens what `Key::hand` closed.
    pub fn take(&self, secret: &str) -> Result<Key, Wrong> {
        self.open(&derive(secret.as_bytes(), &self.salt, "second server"), "second server")
    }
}

impl Key {
    /// Closes a copy of the key with a code or a password. The second value is what opens it without asking again: every backup needs
    /// it, and it is kept sealed.
    pub fn lend(&self, kind: &str, secret: &str) -> Option<(Box, String)> {
        let mut b = Box { salt: random::<16>().to_vec(), ..Box::default() };
        if kind == PASSWORD {
            (b.time, b.memory) = (ROUNDS, MEMORY);
        }
        let o = b.opener(kind, secret)?;
        b.close(&o, &format!("{kind} {}", self.id), self.text());
        Some((b, BASE64_STANDARD.encode(o)))
    }

    /// Closes this key too with a code or a password already in use, knowing only what it opens with.
    pub fn relend(&self, kind: &str, b: &Box, opener: &str) -> Option<Box> {
        let o: [u8; 32] = from_64(opener)?.try_into().ok()?;
        let mut n = Box { data: vec![], ..b.clone() };
        n.close(&o, &format!("{kind} {}", self.id), self.text());
        Some(n)
    }

    /// Closes the key for another server that shares a secret with this one: long and random, not a password.
    pub fn hand(&self, secret: &str) -> Box {
        let mut b = Box { salt: random::<16>().to_vec(), ..Box::default() };
        b.close(&derive(secret.as_bytes(), &b.salt, "second server"), "second server", self.text());
        b
    }
}
