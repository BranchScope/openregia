//! Hides the differences between local disk, S3 and SFTP.
//!
//! In a trial (see `Stores::new`) nothing that is far away can be changed: what is new stays in a folder of the trial, and reading finds
//! both.

mod cache;
mod local;
mod mirror;
mod s3;
mod server;
mod sftp;
mod trial;

pub use local::Local;
pub use server::{Door, PublicKey, Room, SftpServer};
pub use sftp::public_key;

use async_trait::async_trait;
use base::{Message, err};
use cache::Cached;
use data::StorageLocation;
use std::collections::HashMap;
use std::fmt;
use std::path::{Path, PathBuf};
use std::pin::Pin;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use tokio::io::AsyncRead;

#[derive(Clone, Debug, Default, PartialEq)]
pub struct Info {
    pub path: String,
    pub size: i64,
    /// Seconds since 1970.
    pub mtime: i64,
    pub dir: bool,
}

#[derive(Clone, Debug, PartialEq)]
pub enum Fail {
    /// There is no such file.
    Missing,
    /// The remote storage does not respond.
    Down(String),
    /// Somebody has to confirm the identity of the SFTP server: without it, someone in the middle could steal the password.
    HostKey {
        fingerprint: String,
        changed: bool,
    },
    Said(Message),
    Other(String),
}

impl Fail {
    pub fn say(&self, lang: &str) -> String {
        match self {
            Fail::Missing => "file does not exist".into(),
            Fail::Down(why) if why.is_empty() => base::i18n::t(lang, "the_remote_storage_isnt_responding", &[]),
            Fail::Down(why) => format!("{} ({why})", base::i18n::t(lang, "the_remote_storage_isnt_responding", &[])),
            Fail::HostKey { fingerprint, changed } => {
                let id = if *changed { "the_sftp_servers_fingerprint_has_changed" } else { "confirm_the_sftp_servers_fingerprint_fingerprint" };
                base::i18n::t(lang, id, &[("fingerprint", fingerprint.clone())])
            }
            Fail::Said(m) => m.say(lang),
            Fail::Other(s) => s.clone(),
        }
    }
}

impl fmt::Display for Fail {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        f.write_str(&self.say("en"))
    }
}

impl std::error::Error for Fail {}

impl From<std::io::Error> for Fail {
    fn from(e: std::io::Error) -> Self {
        if e.kind() == std::io::ErrorKind::NotFound { Fail::Missing } else { Fail::Other(e.to_string()) }
    }
}

impl From<Message> for Fail {
    fn from(m: Message) -> Self {
        Fail::Said(m)
    }
}

pub type Result<T> = std::result::Result<T, Fail>;
pub type Reader = Pin<Box<dyn AsyncRead + Send>>;

/// Always works with relative paths, separated by "/". Files and folders whose name begins with a dot do not exist.
#[async_trait]
pub trait Driver: Send + Sync {
    /// Everything there is.
    async fn walk(&self) -> Result<Vec<Info>>;
    /// The direct content of a folder.
    async fn list(&self, p: &str) -> Result<Vec<Info>>;
    async fn stat(&self, p: &str) -> Result<Info>;
    /// Whether something is there. An error means that the storage did not say: it is not the same as no.
    async fn has(&self, p: &str) -> Result<bool> {
        match self.stat(p).await {
            Ok(_) => Ok(true),
            Err(Fail::Missing) => Ok(false),
            Err(e) => Err(e),
        }
    }
    /// Reads from a byte on: all the rest, or only some.
    async fn open(&self, p: &str, from: u64, size: Option<u64>) -> Result<Reader>;
    /// Whoever reads sees either the old file or the new one, never half of it.
    async fn put(&self, p: &str, file: &Path) -> Result<()>;
    /// The same for a file that nobody needs any more: on the same disk it only changes place.
    async fn take(&self, p: &str, file: &Path) -> Result<()> {
        self.put(p, file).await?;
        let _ = tokio::fs::remove_file(file).await;
        Ok(())
    }
    /// A file, or a folder with everything in it.
    async fn delete(&self, p: &str) -> Result<()>;
    async fn rename(&self, from: &str, to: &str) -> Result<()>;
    async fn mkdir(&self, p: &str) -> Result<()>;
    /// A path on this computer. A remote file is copied here first.
    async fn local(&self, p: &str) -> Result<PathBuf>;
    /// The same, only if there is nothing to copy.
    async fn ready(&self, p: &str) -> Option<PathBuf>;
    fn is_local(&self) -> bool {
        false
    }
    /// The last time it was needed it did not respond.
    fn down(&self) -> bool {
        false
    }
    /// The second storage is standing in for the first one.
    fn on_mirror(&self) -> bool {
        false
    }
}

pub type Drive = Arc<dyn Driver>;

/// Where what was deleted waits. Nobody finds it by looking through a storage: only who knows the path.
pub const BIN: &str = ".openregia-bin";

/// Normalizes a path received from outside: it can never leave the root.
pub fn clean(p: &str) -> String {
    let p = p.replace('\\', "/").replace('\0', "");
    let mut out: Vec<&str> = vec![];
    for s in p.split('/') {
        match s {
            "" | "." => {}
            ".." => drop(out.pop()),
            s => out.push(s),
        }
    }
    out.join("/")
}

/// Tells whether p is inside the folder dir, compared piece by piece: "Rock" does not contain "Rock Classics/x.mp3".
pub fn under(p: &str, dir: &str) -> bool {
    dir.is_empty() || p == dir || p.strip_prefix(dir).is_some_and(|r| r.starts_with('/'))
}

fn name_of(p: &str) -> &str {
    p.rsplit('/').next().unwrap_or(p)
}

fn folder_of(p: &str) -> &str {
    p.rsplit_once('/').map_or("", |s| s.0)
}

fn taken(p: &str) -> Fail {
    err("an_item_called_name_already_exists", &[("name", &name_of(p))]).into()
}

fn not_a_path() -> Fail {
    err("invalid_path", &[]).into()
}

fn hash(s: &str) -> String {
    use sha1::{Digest, Sha1};
    hex::encode(Sha1::digest(s))
}

/// Refuses to change what belongs to the real station.
#[derive(Clone, Copy, Debug, Default)]
struct Lock(bool);

impl Lock {
    fn check(self) -> Result<()> {
        if self.0 { Err(Fail::Other("this is a trial: a remote storage is only read".into())) } else { Ok(()) }
    }
}

/// All the storages, each with its driver.
pub struct Stores {
    cache: PathBuf,
    /// Where a trial keeps what is new.
    trial: Option<PathBuf>,
    limit: Arc<AtomicU64>,
    drivers: Mutex<HashMap<i64, (String, Drive)>>,
    mirrors: Mutex<HashMap<i64, Arc<mirror::Mirrored>>>,
    links: sftp::Links,
}

impl Stores {
    /// With a folder for the trial, whatever is not on this computer can only be read.
    pub fn new(cache: PathBuf, trial: Option<PathBuf>) -> Stores {
        Stores { cache, trial, limit: Arc::new(AtomicU64::new(5 << 30)), drivers: Mutex::default(), mirrors: Mutex::default(), links: Default::default() }
    }

    /// How much space the local copies of each remote storage can take.
    pub fn set_limit(&self, bytes: u64) {
        self.limit.store(bytes.max(100 << 20), Ordering::Relaxed);
    }

    /// The driver of a storage, made again if the settings changed.
    pub fn get(&self, l: &StorageLocation) -> Result<Drive> {
        let key = [
            &l.adapter,
            &l.path,
            &l.s3_endpoint,
            &l.s3_region,
            &l.s3_bucket,
            &l.s3_access_key,
            &l.s3_secret_key,
            &l.s3_path_style.to_string(),
            &key_of(l),
            &l.sftp_host_key,
        ]
        .map(|s| s.as_str())
        .join("\x1f");
        let mut all = self.drivers.lock().unwrap();
        if let Some((k, d)) = all.get(&l.id)
            && *k == key
        {
            return Ok(d.clone());
        }
        let d = self.build(l)?;
        all.insert(l.id, (key, d.clone()));
        Ok(d)
    }

    /// For a storage that is not there any more. Its connection closes when nobody uses it.
    pub fn forget(&self, id: i64) {
        self.drivers.lock().unwrap().remove(&id);
        self.mirrors.lock().unwrap().remove(&id);
    }

    /// The same storage with its second copy: always the same object as long as neither changes.
    pub fn mirrored(&self, id: i64, first: Drive, second: Drive) -> Drive {
        let mut all = self.mirrors.lock().unwrap();
        if let Some(m) = all.get(&id)
            && m.is(&first, &second)
        {
            return m.clone();
        }
        let m = Arc::new(mirror::Mirrored::new(first, second));
        all.insert(id, m.clone());
        m
    }

    pub fn build(&self, l: &StorageLocation) -> Result<Drive> {
        if [&l.s3_secret_key, &l.sftp_password, &l.sftp_key].into_iter().any(|s| vault::locked(s)) {
            return Err(err("a_key_is_locked", &[]).into());
        }
        let lock = Lock(self.trial.is_some());
        let cache = cache::Cache::new(self.cache.join(l.id.to_string()), self.limit.clone());
        let far: Drive = match l.adapter.as_str() {
            "" | "local" => {
                if l.path.is_empty() {
                    return Err(err("the_storage_path_is_missing", &[]).into());
                }
                std::fs::create_dir_all(&l.path)?;
                return Ok(Arc::new(Local::new(&l.path)));
            }
            "s3" => Arc::new(Cached { far: s3::S3::new(l, lock)?, cache }),
            "sftp" => Arc::new(Cached { far: sftp::Sftp::new(l, lock, &self.links), cache }),
            other => return Err(err("unknown_storage_type_type", &[("type", &other)]).into()),
        };
        let Some(folder) = &self.trial else { return Ok(far) };
        let near = folder.join(l.id.to_string());
        std::fs::create_dir_all(&near)?;
        Ok(Arc::new(trial::Trial { far, near: Local::new(near) }))
    }
}

/// Who connects, and where.
fn key_of(l: &StorageLocation) -> String {
    [l.sftp_host.as_str(), &l.sftp_port.to_string(), &l.sftp_user, &l.sftp_password, &l.sftp_key, &l.sftp_host_key].join("\x1f")
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_path_never_leaves_the_root() {
        for (p, want) in [("/a//b/./c", "a/b/c"), ("../../etc/passwd", "etc/passwd"), ("a\\..\\b", "b"), ("a\0b", "ab"), ("..", ""), ("", "")] {
            assert_eq!(clean(p), want, "{p}");
        }
        assert!(under("Rock/x.mp3", "Rock") && under("x", "") && !under("Rock Classics/x.mp3", "Rock"));
    }

    fn far(adapter: &str) -> StorageLocation {
        // Nobody answers at this address: whatever tries to connect fails in another way.
        StorageLocation {
            id: 1,
            adapter: adapter.into(),
            sftp_host: "127.0.0.1".into(),
            sftp_port: 1,
            s3_endpoint: "http://127.0.0.1:1".into(),
            s3_bucket: "b".into(),
            s3_path_style: true,
            path: "x".into(),
            ..Default::default()
        }
    }

    #[tokio::test]
    async fn a_trial_never_writes_far_away() {
        let d = tempfile::tempdir().unwrap();
        let file = d.path().join("f");
        std::fs::write(&file, "new").unwrap();
        for adapter in ["sftp", "s3"] {
            let l = far(adapter);
            // The driver itself refuses, before any connection.
            let lock = Lock(true);
            let bare: Drive = if adapter == "s3" {
                Arc::new(Cached { far: s3::S3::new(&l, lock).unwrap(), cache: cache::Cache::new(d.path().join("c"), Arc::default()) })
            } else {
                Arc::new(Cached { far: sftp::Sftp::new(&l, lock, &Default::default()), cache: cache::Cache::new(d.path().join("c"), Arc::default()) })
            };
            for r in [bare.put("a/b", &file).await, bare.delete("a").await, bare.rename("a", "b").await, bare.mkdir("a").await] {
                assert!(r.unwrap_err().to_string().contains("only read"), "{adapter}");
            }
            // What the server uses keeps what is new here.
            let s = Stores::new(d.path().join("cache"), Some(d.path().join(format!("trial-{adapter}"))));
            let t = s.get(&l).unwrap();
            t.put("a/b.txt", &file).await.unwrap();
            assert_eq!(std::fs::read(t.local("a/b.txt").await.unwrap()).unwrap(), b"new");
            t.rename("a/b.txt", "a/c.txt").await.unwrap();
            assert_eq!(t.stat("a/c.txt").await.unwrap().size, 3);
            t.delete("a/c.txt").await.unwrap();
            assert!(t.stat("a/c.txt").await.is_err());
        }
    }
}
