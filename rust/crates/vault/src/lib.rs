//! Keeps the secrets of the radio: stream keys, tokens, passwords of other services, whole backups.
//!
//! Everything opens with one key, a file that stays outside of the database and of the backups. It is a key of the age program
//! (age-encryption.org), so an encrypted backup opens without OpenRegia too. The key that seals the single secrets in the database is
//! derived from it.
//!
//! Losing the file is not the end: a recovery code and a password, both chosen in the control panel, open a copy of the key that travels
//! with the database and with every backup. See docs/encryption.md.

mod backup;
mod spare;

pub use backup::{Opener, Way, encrypted};
pub use spare::{Box, clean_code, new_code};

use age::pq::Identity;
use age_core::secrecy::ExposeSecret;
use base::Time;
use base64::Engine;
use base64::prelude::{BASE64_URL_SAFE_NO_PAD as URL, *};
use chacha20poly1305::aead::{Aead, Payload};
use chacha20poly1305::{KeyInit, XChaCha20Poly1305};
use std::collections::BTreeMap;
use std::fs;
use std::io::{ErrorKind, Write};
use std::os::unix::fs::{DirBuilderExt, OpenOptionsExt};
use std::path::{Path, PathBuf};
use std::sync::{Arc, RwLock};

const DOMAIN: &str = "openregia.com/v1/"; // what a derived key is for: the same key never does two jobs
const PREFIX: &str = "enc1:";
const FILE: &str = "openregia.key";
const NONCE: usize = 24;
const TAG: usize = 16;

/// The two ways back when the file of the key is gone. Each one opens a copy of the key, kept with the database.
pub const CODE: &str = "code"; // made by OpenRegia, 130 random bits: nobody can guess it, so it needs no slow function
pub const PASSWORD: &str = "password"; // chosen by a person: Argon2id makes every attempt slow and heavy

/// The key, the code or the password is wrong.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Wrong;

impl std::fmt::Display for Wrong {
    fn fmt(&self, f: &mut std::fmt::Formatter) -> std::fmt::Result {
        f.write_str("the key, the code or the password is wrong")
    }
}

impl std::error::Error for Wrong {}

fn derive(secret: &[u8], salt: &[u8], what: &str) -> [u8; 32] {
    age_core::primitives::hkdf(salt, format!("{DOMAIN}{what}").as_bytes(), secret)
}

pub fn random<const N: usize>() -> [u8; N] {
    let mut b = [0; N];
    getrandom::fill(&mut b).expect("the system always has random numbers");
    b
}

/// The nonce, and what is sealed with it.
fn seal(key: &XChaCha20Poly1305, text: &[u8], about: &[u8]) -> Vec<u8> {
    let nonce = random::<NONCE>();
    let mut out = nonce.to_vec();
    out.extend(key.encrypt(&nonce.into(), Payload { msg: text, aad: about }).expect("a secret is short"));
    out
}

fn unseal(key: &XChaCha20Poly1305, sealed: &[u8], about: &[u8]) -> Result<Vec<u8>, Wrong> {
    let (nonce, rest) = sealed.split_first_chunk::<NONCE>().ok_or(Wrong)?;
    key.decrypt(&(*nonce).into(), Payload { msg: rest, aad: about }).map_err(|_| Wrong)
}

/// Opens everything that was sealed with it.
pub struct Key {
    /// Says which key sealed a text, and nothing about the key.
    pub id: String,
    identity: Identity,
    text: String,
    aead: XChaCha20Poly1305,
}

impl Key {
    /// A key that nobody has ever seen.
    pub fn new() -> Key {
        Key::of(Identity::generate())
    }

    fn of(identity: Identity) -> Key {
        let text = identity.to_string().expose_secret().to_string();
        Key { id: hex::encode(&derive(text.as_bytes(), &[], "id")[..6]), aead: XChaCha20Poly1305::new(&derive(text.as_bytes(), &[], "database").into()), identity, text }
    }

    /// Reads a key from its text, with or without the comments of its file.
    pub fn parse(text: &str) -> Result<Key, Wrong> {
        let l = text.lines().map(str::trim).find(|l| !l.is_empty() && !l.starts_with('#')).ok_or(Wrong)?;
        l.parse().map(Key::of).map_err(|_| Wrong)
    }

    /// The key itself: whoever reads it opens everything.
    pub fn text(&self) -> &str {
        &self.text
    }

    /// The key as it is kept, with an explanation for who finds it.
    pub fn file(&self) -> String {
        format!(
            "# The key of this OpenRegia, made on {}. Its number is {}.\n\
             # It opens the stream keys, the tokens and the encrypted backups: keep a copy where nobody else can read it.\n\
             # A backup opens with the age program too: age -d -i openregia.key BACKUP.tar.gz.age > backup.tar.gz\n{}\n",
            Time::now().utc().date(),
            self.id,
            self.text
        )
    }
}

impl Default for Key {
    fn default() -> Self {
        Key::new()
    }
}

/// The key in use and the ones used before.
pub struct Vault {
    folder: PathBuf,
    keys: RwLock<Keys>,
}

struct Keys {
    all: BTreeMap<String, Arc<Key>>,
    now: Arc<Key>,
}

impl Vault {
    /// Reads the keys kept in a folder. The first time it makes one, and says so.
    pub fn open(folder: &Path) -> std::io::Result<(Vault, bool)> {
        fs::DirBuilder::new().recursive(true).mode(0o700).create(folder)?;
        let mut all = BTreeMap::new();
        for e in fs::read_dir(folder)?.flatten() {
            let name = e.file_name();
            let name = name.to_string_lossy();
            if name.starts_with("old-")
                && name.ends_with(".key")
                && let Some(k) = fs::read_to_string(e.path()).ok().and_then(|s| Key::parse(&s).ok())
            {
                all.insert(k.id.clone(), Arc::new(k));
            }
        }
        let path = folder.join(FILE);
        let found = match fs::read(&path) {
            Ok(b) => match Key::parse(&String::from_utf8_lossy(&b)) {
                Ok(k) => Some(Arc::new(k)),
                Err(_) => {
                    // A damaged key is kept: perhaps somebody can still repair it. The radio goes on with a new one.
                    fs::rename(&path, folder.join(format!("damaged-{}.key", Time::now().utc().strftime("%Y%m%d-%H%M%S"))))?;
                    None
                }
            },
            Err(e) if e.kind() == ErrorKind::NotFound => None,
            Err(e) => return Err(e), // it is there but cannot be read: a new one must not take its place
        };
        let made = found.is_none();
        let now = match found {
            Some(k) => k,
            None => {
                let k = Arc::new(Key::new());
                write(&path, &k.file())?;
                k
            }
        };
        all.insert(now.id.clone(), now.clone());
        Ok((Vault { folder: folder.to_path_buf(), keys: RwLock::new(Keys { all, now }) }, made))
    }

    /// Makes a key the one that seals from now on. The one before goes on opening what it sealed.
    pub fn use_key(&self, k: Key) -> std::io::Result<()> {
        let mut keys = self.keys.write().unwrap();
        if keys.now.id != k.id {
            write(&self.folder.join(format!("old-{}.key", keys.now.id)), &keys.now.file())?;
        }
        write(&self.folder.join(FILE), &k.file())?;
        keys.now = Arc::new(k);
        let now = keys.now.clone();
        keys.all.insert(now.id.clone(), now);
        Ok(())
    }

    /// Keeps a key only to open what it sealed.
    pub fn add(&self, k: Key) -> std::io::Result<()> {
        let mut keys = self.keys.write().unwrap();
        if keys.all.contains_key(&k.id) {
            return Ok(());
        }
        write(&self.folder.join(format!("old-{}.key", k.id)), &k.file())?;
        keys.all.insert(k.id.clone(), Arc::new(k));
        Ok(())
    }

    /// Takes the keys that another folder holds, if any, and empties it. It is for a vault just made, which has sealed nothing.
    pub fn bring(&self, folder: &Path) -> std::io::Result<bool> {
        if !folder.join(FILE).exists() {
            return Ok(false);
        }
        let (from, _) = Vault::open(folder)?;
        let again = |k: &Key| Key::parse(&k.text).map_err(std::io::Error::other);
        for k in from.keys() {
            self.add(again(&k)?)?;
        }
        let made = self.current().id.clone();
        self.use_key(again(&from.current())?)?;
        self.keys.write().unwrap().all.remove(&made);
        fs::remove_file(self.folder.join(format!("old-{made}.key")))?;
        fs::remove_dir_all(folder)?;
        Ok(true)
    }

    /// The key that seals.
    pub fn current(&self) -> Arc<Key> {
        self.keys.read().unwrap().now.clone()
    }

    pub fn keys(&self) -> Vec<Arc<Key>> {
        self.keys.read().unwrap().all.values().cloned().collect()
    }

    pub fn has(&self, id: &str) -> bool {
        self.keys.read().unwrap().all.contains_key(id)
    }

    /// Encrypts a text for one place, such as "live_videos.key". Copied elsewhere, it does not open.
    pub fn seal(&self, place: &str, text: &str) -> String {
        if text.is_empty() {
            return String::new();
        }
        if key_of(text).is_some_and(|id| !self.has(id)) {
            return text.to_string(); // still locked: it goes back as it was
        }
        let k = self.current();
        format!("{PREFIX}{}:{}", k.id, URL.encode(seal(&k.aead, text.as_bytes(), about(&k.id, place).as_bytes())))
    }

    /// Gives back the text. What was never sealed comes back as it is; what needs a key that is not here stays locked, and comes back
    /// sealed: see `locked`.
    pub fn open_text(&self, place: &str, s: &str) -> Result<String, Wrong> {
        let Some(id) = key_of(s) else { return Ok(s.to_string()) };
        let Some(k) = self.keys.read().unwrap().all.get(id).cloned() else { return Ok(s.to_string()) };
        let b = URL.decode(&s[PREFIX.len() + id.len() + 1..]).map_err(|_| Wrong)?;
        String::from_utf8(unseal(&k.aead, &b, about(id, place).as_bytes())?).map_err(|_| Wrong)
    }

    /// The same, for what comes from the database. A secret that somebody changed by hand must not stop the radio: it stays closed.
    pub fn read(&self, place: &str, s: &str) -> String {
        self.open_text(place, s).unwrap_or_else(|err| {
            tracing::error!(%err, r#where = place, "a secret does not open");
            s.to_string()
        })
    }
}

fn about(id: &str, place: &str) -> String {
    format!("{PREFIX}{id}|{place}")
}

/// Puts a file in its place only when it is whole and on the disk.
fn write(path: &Path, text: &str) -> std::io::Result<()> {
    let new = path.with_file_name(format!(".key-{}", hex::encode(random::<8>())));
    let done = (|| {
        let mut f = fs::OpenOptions::new().write(true).create_new(true).mode(0o600).open(&new)?;
        f.write_all(text.as_bytes())?;
        f.sync_all()?;
        fs::rename(&new, path)
    })();
    if done.is_err() {
        let _ = fs::remove_file(&new);
    }
    done
}

/// Which key sealed a text. None: it is not sealed.
pub fn key_of(s: &str) -> Option<&str> {
    let (id, rest) = s.strip_prefix(PREFIX)?.split_once(':')?;
    let good = id.len() == 12
        && id.bytes().all(|c| matches!(c, b'0'..=b'9' | b'a'..=b'f'))
        && rest.len() > (NONCE + TAG) * 4 / 3
        && rest.bytes().all(|c| c.is_ascii_alphanumeric() || c == b'_' || c == b'-');
    good.then_some(id)
}

/// Tells whether a secret read from the database is still sealed, because its key is not here.
pub fn locked(s: &str) -> bool {
    key_of(s).is_some()
}

fn from_64(s: &str) -> Option<Vec<u8>> {
    BASE64_STANDARD.decode(s).ok()
}
