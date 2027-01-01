//! A computer reached with SFTP.
//!
//! Storages on the same account share one connection, which carries many requests at once.

use crate::cache::Far;
use crate::*;
use futures_util::StreamExt;
use russh::client::{self, Handle};
use russh::kex;
use russh::keys::{self, Algorithm, EcdsaCurve, HashAlg, PrivateKeyWithHashAlg};
use russh_sftp::client::SftpSession;
use russh_sftp::client::error::Error;
use russh_sftp::client::fs::Metadata;
use russh_sftp::protocol::StatusCode;
use std::borrow::Cow;
use std::sync::Weak;
use std::time::{Duration, Instant};
use tokio::io::{AsyncReadExt, AsyncSeekExt, AsyncWriteExt};
use tokio::sync::Mutex as Slow;

const FAMILIES: [&[Algorithm]; 3] = [
    &[Algorithm::Ecdsa { curve: EcdsaCurve::NistP256 }, Algorithm::Ecdsa { curve: EcdsaCurve::NistP384 }, Algorithm::Ecdsa { curve: EcdsaCurve::NistP521 }],
    &[Algorithm::Rsa { hash: Some(HashAlg::Sha256) }, Algorithm::Rsa { hash: Some(HashAlg::Sha512) }, Algorithm::Rsa { hash: None }],
    &[Algorithm::Ed25519],
];

/// The ways to agree on the keys, the best first. The library leaves out the ones of the older servers, and some storages for rent have only those.
const KEX: &[kex::Name] = &[
    kex::MLKEM768X25519_SHA256,
    kex::CURVE25519,
    kex::CURVE25519_PRE_RFC_8731,
    kex::ECDH_SHA2_NISTP256,
    kex::ECDH_SHA2_NISTP384,
    kex::ECDH_SHA2_NISTP521,
    kex::DH_G16_SHA512,
    kex::DH_G14_SHA256,
    kex::DH_GEX_SHA256,
    kex::EXTENSION_SUPPORT_AS_CLIENT,
    kex::EXTENSION_OPENSSH_STRICT_KEX_AS_CLIENT,
];

/// Notes which identity the server showed, and accepts only the one that was confirmed.
struct Check {
    want: String,
    seen: Arc<Mutex<String>>,
}

impl client::Handler for Check {
    type Error = russh::Error;

    async fn check_server_key(&mut self, k: &keys::PublicKeyOrCertificate) -> std::result::Result<bool, russh::Error> {
        let keys::PublicKeyOrCertificate::PublicKey { key, .. } = k else { return Ok(false) };
        let f = key.fingerprint(HashAlg::Sha256).to_string();
        let ok = f == self.want;
        *self.seen.lock().unwrap() = f;
        Ok(ok)
    }
}

struct Open {
    ssh: Option<Handle<Check>>,
    sftp: Arc<SftpSession>,
    used: Instant,
}

impl Drop for Open {
    fn drop(&mut self) {
        if let (Some(ssh), Ok(now)) = (self.ssh.take(), tokio::runtime::Handle::try_current()) {
            now.spawn(async move { ssh.disconnect(russh::Disconnect::ByApplication, "", "").await });
        }
    }
}

pub struct Link {
    host: String,
    port: u16,
    user: String,
    password: String,
    key: String,
    host_key: String,
    open: Slow<Option<Open>>,
}

/// The connections in use, one for each account.
#[derive(Default)]
pub struct Links(Mutex<HashMap<String, Weak<Link>>>);

impl Links {
    fn get(&self, l: &StorageLocation) -> Arc<Link> {
        let mut all = self.0.lock().unwrap();
        all.retain(|_, l| l.strong_count() > 0);
        let key = key_of(l);
        if let Some(l) = all.get(&key).and_then(Weak::upgrade) {
            return l;
        }
        let link = Arc::new(Link {
            host: l.sftp_host.clone(),
            port: if l.sftp_port == 0 { 22 } else { l.sftp_port as u16 },
            user: l.sftp_user.clone(),
            password: l.sftp_password.clone(),
            key: l.sftp_key.clone(),
            host_key: l.sftp_host_key.clone(),
            open: Slow::new(None),
        });
        all.insert(key, Arc::downgrade(&link));
        link
    }
}

fn other(e: impl fmt::Display) -> Fail {
    Fail::Other(e.to_string())
}

fn fail(e: Error) -> Fail {
    match e {
        Error::Status(s) if s.status_code == StatusCode::NoSuchFile => Fail::Missing,
        e => other(e),
    }
}

impl Link {
    /// Connects asking for one kind of identity, or for any.
    async fn dial(&self, family: Option<usize>, seen: &Arc<Mutex<String>>) -> Result<Open> {
        let mut c = client::Config::default();
        c.keepalive_interval = Some(Duration::from_secs(20));
        c.keepalive_max = 1;
        c.nodelay = true;
        c.preferred.kex = Cow::Borrowed(KEX);
        c.gex = client::GexParams::new(2048, 4096, 8192).map_err(other)?;
        c.preferred.key = match family {
            Some(n) => Cow::Borrowed(FAMILIES[n]),
            None => Cow::Owned(FAMILIES.concat()),
        };
        let check = Check { want: self.host_key.clone(), seen: seen.clone() };
        let mut ssh = client::connect(Arc::new(c), (self.host.as_str(), self.port), check).await.map_err(other)?;
        let mut ok = false;
        if !self.key.is_empty() {
            let key = keys::decode_secret_key(&self.key, None).map_err(|e| Fail::from(err("invalid_ssh_key_error", &[("error", &e)])))?;
            let hash = ssh.best_supported_rsa_hash().await.map_err(other)?.flatten();
            ok = ssh.authenticate_publickey(&self.user, PrivateKeyWithHashAlg::new(Arc::new(key), hash)).await.map_err(other)?.success();
        }
        if !ok && !self.password.is_empty() {
            ok = ssh.authenticate_password(&self.user, &self.password).await.map_err(other)?.success();
        }
        if !ok {
            return Err(other("ssh: unable to authenticate"));
        }
        let ch = ssh.channel_open_session().await.map_err(other)?;
        ch.request_subsystem(true, "sftp").await.map_err(other)?;
        let sftp = SftpSession::new(ch.into_stream()).await.map_err(fail)?;
        sftp.set_timeout(30);
        Ok(Open { ssh: Some(ssh), sftp: Arc::new(sftp), used: Instant::now() })
    }

    async fn connect(&self) -> Result<Open> {
        let seen = Arc::new(Mutex::new(String::new()));
        let mut first = String::new();
        // A server has an identity for each kind of key, and the one that was confirmed can be any of them.
        for family in [None, Some(0), Some(1), Some(2)] {
            seen.lock().unwrap().clear();
            let r = tokio::time::timeout(Duration::from_secs(15), self.dial(family, &seen)).await.unwrap_or_else(|_| Err(other("i/o timeout")));
            let got = seen.lock().unwrap().clone();
            if r.is_ok() || (got.is_empty() && family.is_none()) || got == self.host_key {
                return r;
            }
            if first.is_empty() {
                first = got;
            }
            if self.host_key.is_empty() {
                break;
            }
        }
        Err(Fail::HostKey { fingerprint: first, changed: !self.host_key.is_empty() })
    }

    async fn sftp(&self) -> Result<Arc<SftpSession>> {
        let mut open = self.open.lock().await;
        if let Some(o) = &mut *open {
            // Who was silent for a while may be gone.
            if o.ssh.as_ref().is_some_and(|s| !s.is_closed()) && (o.used.elapsed() < Duration::from_secs(10) || o.sftp.canonicalize(".").await.is_ok()) {
                o.used = Instant::now();
                return Ok(o.sftp.clone());
            }
            *open = None;
        }
        let o = self.connect().await?;
        let s = o.sftp.clone();
        *open = Some(o);
        Ok(s)
    }

    /// After a failure that is not an answer of the server, the next request connects again.
    async fn check<T>(&self, s: &Arc<SftpSession>, r: std::result::Result<T, Error>) -> Result<T> {
        if let Err(e) = &r
            && !matches!(e, Error::Status(_) | Error::Limited(_))
        {
            let mut open = self.open.lock().await;
            if open.as_ref().is_some_and(|o| Arc::ptr_eq(&o.sftp, s)) {
                *open = None;
            }
        }
        r.map_err(fail)
    }
}

pub struct Sftp {
    root: String,
    link: Arc<Link>,
    lock: Lock,
}

fn info(path: String, m: &Metadata) -> Info {
    Info { path, size: m.size.unwrap_or(0) as i64, mtime: m.mtime.unwrap_or(0) as i64, dir: m.is_dir() }
}

impl Sftp {
    pub fn new(l: &StorageLocation, lock: Lock, links: &Links) -> Sftp {
        // It connects on first use: a server that is off must not block whoever lists the storages.
        Sftp { root: if l.path.is_empty() { ".".into() } else { l.path.trim_end_matches('/').into() }, link: links.get(l), lock }
    }

    fn at(&self, p: &str) -> String {
        match clean(p) {
            p if p.is_empty() && self.root.is_empty() => "/".into(),
            p if p.is_empty() => self.root.clone(),
            p => format!("{}/{p}", self.root),
        }
    }

    async fn folder(&self, s: &Arc<SftpSession>, p: &str) -> Result<Vec<Info>> {
        let l = self.link.check(s, s.read_dir(self.at(p)).await).await?;
        let names = l.map(|e| (e.file_name(), e.metadata()));
        Ok(names.filter(|(n, _)| !n.starts_with('.')).map(|(n, m)| info(if p.is_empty() { n } else { format!("{p}/{n}") }, &m)).collect())
    }

    /// Makes a folder with those that contain it.
    async fn folders(&self, s: &Arc<SftpSession>, path: &str) -> Result<()> {
        let mut missing = vec![];
        let mut p = path;
        while !p.is_empty() && p != "." && s.metadata(p).await.is_err() {
            missing.push(p);
            p = folder_of(p);
        }
        for p in missing.into_iter().rev() {
            if let Err(e) = s.create_dir(p).await
                && s.metadata(p).await.is_err()
            {
                return self.link.check(s, Err(e)).await;
            }
        }
        Ok(())
    }

    async fn delete_all(&self, s: &Arc<SftpSession>, top: String) -> std::result::Result<(), Error> {
        let (mut todo, mut folders) = (vec![top], vec![]);
        while let Some(d) = todo.pop() {
            for e in s.read_dir(&d).await? {
                let path = format!("{d}/{}", e.file_name());
                if e.metadata().is_dir() {
                    todo.push(path);
                } else {
                    s.remove_file(path).await?;
                }
            }
            folders.push(d);
        }
        for d in folders.into_iter().rev() {
            s.remove_dir(d).await?;
        }
        Ok(())
    }
}

#[async_trait]
impl Far for Sftp {
    async fn walk(&self) -> Result<Vec<Info>> {
        let s = self.link.sftp().await?;
        let mut out = self.folder(&s, "").await?;
        let mut todo: Vec<String> = out.iter().filter(|i| i.dir).map(|i| i.path.clone()).collect();
        while !todo.is_empty() {
            let found: Vec<_> = futures_util::stream::iter(todo.drain(..).map(|p| {
                let s = &s;
                async move { self.folder(s, &p).await }
            }))
            .buffer_unordered(8)
            .collect()
            .await;
            for l in found {
                match l {
                    Ok(l) => {
                        todo.extend(l.iter().filter(|i| i.dir).map(|i| i.path.clone()));
                        out.extend(l);
                    }
                    // A folder that cannot be read is left out, but half of the files must never pass for all of them.
                    Err(e) if self.link.open.lock().await.is_none() => return Err(e),
                    Err(_) => {}
                }
            }
        }
        Ok(out)
    }

    async fn list(&self, p: &str) -> Result<Vec<Info>> {
        let s = self.link.sftp().await?;
        let mut l = self.folder(&s, &clean(p)).await?;
        l.sort_by(|a, b| a.path.cmp(&b.path));
        Ok(l)
    }

    async fn stat(&self, p: &str) -> Result<Info> {
        let s = self.link.sftp().await?;
        Ok(info(clean(p), &self.link.check(&s, s.metadata(self.at(p)).await).await?))
    }

    async fn open(&self, p: &str, from: u64, size: Option<u64>) -> Result<Reader> {
        let s = self.link.sftp().await?;
        let mut f = self.link.check(&s, s.open(self.at(p)).await).await?;
        if from > 0 {
            f.seek(std::io::SeekFrom::Start(from)).await?;
        }
        Ok(match size {
            Some(n) => Box::pin(f.take(n)),
            None => Box::pin(f),
        })
    }

    async fn put(&self, p: &str, file: &Path) -> Result<()> {
        self.lock.check()?;
        let mut from = tokio::fs::File::open(file).await?;
        let s = self.link.sftp().await?;
        let to = self.at(p);
        let folder = folder_of(&to);
        self.folders(&s, folder).await?;
        let new = format!("{folder}/.openregia-{}", hex::encode(vault::random::<8>()));
        let done = async {
            let mut f = self.link.check(&s, s.create(&new).await).await?;
            tokio::io::copy_buf(&mut tokio::io::BufReader::with_capacity(256 << 10, &mut from), &mut f).await?;
            f.shutdown().await?;
            if !matches!(s.posix_rename(&new, &to).await, Ok(true)) {
                // Not every server can put a file in the place of another: the old one steps aside.
                let was = format!("{new}-was");
                let aside = s.rename(&to, &was).await.is_ok();
                let put = s.rename(&new, &to).await;
                if aside && put.is_ok() {
                    let _ = s.remove_file(&was).await;
                } else if aside {
                    let _ = s.rename(&was, &to).await;
                }
                self.link.check(&s, put).await?;
            }
            Ok(())
        }
        .await;
        if done.is_err() {
            let _ = s.remove_file(&new).await;
        }
        done
    }

    async fn delete(&self, p: &str) -> Result<()> {
        self.lock.check()?;
        let s = self.link.sftp().await?;
        let at = self.at(p);
        let done = match s.metadata(&at).await {
            Ok(m) if m.is_dir() => self.delete_all(&s, at).await,
            Ok(_) => s.remove_file(at).await,
            Err(e) => Err(e),
        };
        match self.link.check(&s, done).await {
            Err(Fail::Missing) => Ok(()),
            r => r,
        }
    }

    async fn rename(&self, from: &str, to: &str) -> Result<()> {
        self.lock.check()?;
        let s = self.link.sftp().await?;
        let at = self.at(to);
        if self.link.check(&s, s.metadata(&at).await.map(|_| true)).await.or_else(|e| if e == Fail::Missing { Ok(false) } else { Err(e) })? {
            return Err(taken(to));
        }
        self.folders(&s, folder_of(&at)).await?;
        self.link.check(&s, s.rename(self.at(from), at).await).await
    }

    async fn mkdir(&self, p: &str) -> Result<()> {
        self.lock.check()?;
        let s = self.link.sftp().await?;
        self.folders(&s, &self.at(p)).await
    }
}

/// Reads a line such as "ssh-ed25519 AAAA… name".
pub fn public_key(line: &str) -> Option<keys::PublicKey> {
    keys::PublicKey::from_openssh(line).ok()
}
