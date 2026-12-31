//! An encrypted backup is a file of the age program. Three things open it: the key of the server, the recovery code and the password. The
//! last two are written the way age foresees for its extensions, so its program just ignores them.

use crate::{Box, CODE, Key, PASSWORD, Vault, Wrong, derive, from_64, random};
use age::{DecryptError, Decryptor, EncryptError, Encryptor, Identity, Recipient};
use age_core::format::{FILE_KEY_BYTES, FileKey, Stanza};
use age_core::primitives::{aead_decrypt, aead_encrypt};
use age_core::secrecy::ExposeSecret;
use base64::Engine;
use base64::prelude::BASE64_STANDARD_NO_PAD as B64;
use std::collections::{HashMap, HashSet};
use std::io::{Error, Read, Write};
use std::sync::{Arc, Mutex};

const STANZA: &str = "openregia.com/";

/// One more way to open a backup.
pub struct Way {
    /// CODE or PASSWORD.
    pub kind: String,
    pub copy: Box,
    /// From `Key::lend`.
    pub opener: String,
}

impl Recipient for Way {
    /// Closes the key of one file. Each file has its own, so the nonce, which is always the same, never repeats.
    fn wrap_file_key(&self, key: &FileKey) -> Result<(Vec<Stanza>, HashSet<String>), EncryptError> {
        let o: [u8; 32] = from_64(&self.opener).and_then(|b| b.try_into().ok()).ok_or_else(|| EncryptError::Io(Error::other("the opener is damaged")))?;
        let salt = random::<16>();
        let s = Stanza {
            tag: format!("{STANZA}{}", self.kind),
            args: vec![B64.encode(&self.copy.salt), self.copy.time.to_string(), self.copy.memory.to_string(), B64.encode(salt)],
            body: aead_encrypt(&derive(&o, &salt, "backup"), key.expose_secret()),
        };
        Ok((vec![s], HashSet::from(["postquantum".to_string()]))) // as strong as the other recipient: no public key is involved
    }
}

/// Opens a backup with what a person types: a code or a password. Checking a password takes a while, on purpose: many files made with the
/// same one ask for it once.
struct Typed {
    text: String,
    seen: Mutex<HashMap<String, [u8; 32]>>,
}

impl Identity for Typed {
    fn unwrap_stanza(&self, s: &Stanza) -> Option<Result<FileKey, DecryptError>> {
        let kind = s.tag.strip_prefix(STANZA).filter(|k| [CODE, PASSWORD].contains(k))?;
        let [salt, time, memory, own] = &s.args[..] else { return None };
        let b = Box { salt: B64.decode(salt).ok()?, time: time.parse().ok()?, memory: memory.parse().ok()?, data: vec![] };
        let which = [kind, salt, time, memory].join(" ");
        let known = self.seen.lock().unwrap().get(&which).copied();
        let o = known.or_else(|| b.opener(kind, &self.text))?;
        self.seen.lock().unwrap().insert(which, o);
        let k = aead_decrypt(&derive(&o, &B64.decode(own).ok()?, "backup"), FILE_KEY_BYTES, &s.body).ok()?;
        Some(Ok(FileKey::init_with_mut(|f| f.copy_from_slice(k.expose_secret()))))
    }
}

impl Vault {
    /// Writes a backup that opens with the key in use and in the other ways. `finish` writes its end: without it the backup is cut, and
    /// does not open.
    pub fn encrypt<W: Write>(&self, to: W, ways: &[Way]) -> std::io::Result<age::stream::StreamWriter<W>> {
        let mine = self.current().identity.to_public();
        let all = std::iter::once(&mine as &dyn Recipient).chain(ways.iter().map(|w| w as &dyn Recipient));
        Encryptor::with_recipients(all).map_err(Error::other)?.wrap_output(to)
    }
}

/// Opens backups with one of the keys, or with a code or a password typed by a person.
pub struct Opener {
    keys: Vec<Arc<Key>>,
    typed: Option<Typed>,
}

impl Opener {
    pub fn new(keys: Vec<Arc<Key>>, typed: &str) -> Opener {
        let mut o = Opener { keys, typed: None };
        match Key::parse(typed) {
            Ok(k) => o.keys.push(Arc::new(k)),
            Err(_) if !typed.is_empty() => o.typed = Some(Typed { text: typed.to_string(), seen: Mutex::default() }),
            Err(_) => {}
        }
        o
    }

    /// Opens a backup. What it reads is whole and unchanged up to the end, or the reading stops with an error.
    pub fn open<R: Read>(&self, from: R) -> Result<age::stream::StreamReader<R>, std::io::Error> {
        let with = self.keys.iter().map(|k| &k.identity as &dyn Identity).chain(self.typed.iter().map(|t| t as &dyn Identity));
        Decryptor::new(from).and_then(|d| d.decrypt(with)).map_err(|e| match e {
            DecryptError::NoMatchingKeys => Error::other(Wrong),
            DecryptError::Io(e) => e,
            e => Error::other(e.to_string()),
        })
    }
}

/// Recognizes the start of an encrypted backup.
pub fn encrypted(start: &[u8]) -> bool {
    start.starts_with(b"age-encryption.org/v1\n")
}
