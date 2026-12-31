//! Gives a folder to whoever comes with an SFTP program. Nothing outside of it can be reached, not even through a link.

use russh::keys::ssh_key::LineEnding;
use russh::keys::ssh_key::private::Ed25519Keypair;
use russh::keys::{PrivateKey, load_secret_key};
use russh::server::{Auth, ChannelOpenHandle, Config, Msg, Session, VerifiedPublicKey, run_stream};
use russh::{Channel, ChannelId, ChannelOpenFailure, Disconnect};
use russh_sftp::protocol::{Attrs, Data, File as Entry, FileAttributes, Handle, Name, OpenFlags, SftpHandle, Status, StatusCode};
use russh_sftp::server::StatusReply;
use rustix::fs::{self, AtFlags, Mode, OFlags, ResolveFlags};
use rustix::io::Errno;
use std::collections::HashMap;
use std::ffi::{OsStr, OsString};
use std::fs::File;
use std::io;
use std::os::fd::{AsFd, AsRawFd, BorrowedFd, OwnedFd};
use std::os::unix::fs::FileExt;
use std::path::{Component, Path, PathBuf};
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Duration;
use tokio::net::TcpStream;

pub use russh::keys::PublicKey;

/// What somebody may see.
#[derive(Clone)]
pub struct Room {
    pub folder: PathBuf,
    /// Called when something changed there.
    pub changed: Arc<dyn Fn() + Send + Sync>,
}

/// Who may come in.
pub trait Door: Send + Sync + 'static {
    fn password(&self, user: &str, password: &str) -> impl Future<Output = Option<Room>> + Send;
    fn key(&self, user: &str, key: &PublicKey) -> impl Future<Output = Option<Room>> + Send;
}

pub struct SftpServer(Arc<Config>);

impl SftpServer {
    /// Uses the key in a file, which is made the first time: those who connect recognize the server by it.
    pub fn new(key: &Path) -> Result<SftpServer, String> {
        let key = match load_secret_key(key, None) {
            Ok(k) => k,
            Err(_) if !key.exists() => {
                let k = PrivateKey::from(Ed25519Keypair::from_seed(&vault::random::<32>()));
                let text = k.to_openssh(LineEnding::LF).map_err(|e| e.to_string())?;
                let new = key.with_extension("new");
                let done = fs::open(&new, OFlags::CREATE | OFlags::WRONLY | OFlags::TRUNC, Mode::from_raw_mode(0o600)).map_err(io::Error::from);
                done.and_then(|f| io::Write::write_all(&mut File::from(f), text.as_bytes())).and_then(|_| std::fs::rename(&new, key)).map_err(|e| e.to_string())?;
                k
            }
            Err(e) => return Err(e.to_string()),
        };
        let mut c = Config::default();
        c.keys = vec![key];
        c.max_auth_attempts = 6;
        c.auth_rejection_time = Duration::from_millis(500);
        c.auth_rejection_time_initial = Some(Duration::ZERO);
        c.inactivity_timeout = Some(Duration::from_secs(3600));
        c.keepalive_interval = Some(Duration::from_secs(60));
        c.nodelay = true;
        Ok(SftpServer(Arc::new(c)))
    }

    /// Looks after one connection until it ends.
    pub async fn serve<D: Door>(&self, c: TcpStream, door: Arc<D>) {
        let known = Arc::new(AtomicBool::new(false));
        let guest = Guest { door, room: None, channels: HashMap::new(), known: known.clone() };
        let Ok(s) = run_stream(self.0.clone(), c, guest).await else { return };
        let handle = s.handle();
        let late = async {
            tokio::time::sleep(Duration::from_secs(60)).await;
            if !known.load(Ordering::Relaxed) {
                let _ = handle.disconnect(Disconnect::ByApplication, "too late".into(), "en".into()).await;
            }
            std::future::pending::<()>().await
        };
        tokio::select! {
            _ = s => {}
            _ = late => {}
        }
    }
}

struct Guest<D> {
    door: Arc<D>,
    room: Option<Room>,
    channels: HashMap<ChannelId, Channel<Msg>>,
    known: Arc<AtomicBool>,
}

impl<D: Door> Guest<D> {
    fn come(&mut self, r: Option<Room>) -> Result<Auth, russh::Error> {
        self.room = r;
        self.known.store(self.room.is_some(), Ordering::Relaxed);
        Ok(if self.room.is_some() { Auth::Accept } else { Auth::reject() })
    }
}

impl<D: Door> russh::server::Handler for Guest<D> {
    type Error = russh::Error;

    async fn auth_password(&mut self, user: &str, password: &str) -> Result<Auth, russh::Error> {
        let r = self.door.password(user, password).await;
        self.come(r)
    }

    async fn auth_publickey(&mut self, user: &str, key: VerifiedPublicKey<'_>) -> Result<Auth, russh::Error> {
        let r = self.door.key(user, key.public_key).await;
        self.come(r)
    }

    async fn channel_open_session(&mut self, c: Channel<Msg>, reply: ChannelOpenHandle, _: &mut Session) -> Result<(), russh::Error> {
        if self.channels.len() >= 8 {
            reply.reject(ChannelOpenFailure::ResourceShortage).await;
            return Ok(());
        }
        self.channels.insert(c.id(), c);
        reply.accept().await;
        Ok(())
    }

    async fn subsystem_request(&mut self, id: ChannelId, name: &str, s: &mut Session) -> Result<(), russh::Error> {
        match (name, self.room.clone(), self.channels.remove(&id)) {
            ("sftp", Some(room), Some(c)) => {
                let folder = room.folder.clone();
                let Ok(Ok(root)) = tokio::task::spawn_blocking(move || root(&folder)).await else { return s.channel_failure(id) };
                s.channel_success(id)?;
                russh_sftp::server::run(c.into_stream(), Files { root: Arc::new(root), changed: room.changed, open: HashMap::new(), next: 0 }).await;
                Ok(())
            }
            _ => s.channel_failure(id),
        }
    }

    /// Files, and nothing else. Whoever asks must be told, or it waits forever.
    async fn exec_request(&mut self, id: ChannelId, _: &[u8], s: &mut Session) -> Result<(), russh::Error> {
        self.channels.remove(&id);
        s.channel_failure(id)?;
        s.close(id)
    }

    async fn shell_request(&mut self, id: ChannelId, s: &mut Session) -> Result<(), russh::Error> {
        self.exec_request(id, &[], s).await
    }

    async fn channel_close(&mut self, id: ChannelId, _: &mut Session) -> Result<(), russh::Error> {
        self.channels.remove(&id);
        Ok(())
    }
}

fn root(folder: &Path) -> io::Result<OwnedFd> {
    std::fs::create_dir_all(folder)?;
    Ok(fs::open(folder, OFlags::PATH | OFlags::DIRECTORY | OFlags::CLOEXEC, Mode::empty())?)
}

/// A path of theirs, from the folder they see.
fn inside(p: &str) -> PathBuf {
    let mut out = PathBuf::new();
    for c in Path::new(p).components() {
        match c {
            Component::Normal(n) => out.push(n),
            Component::ParentDir => _ = out.pop(),
            _ => {}
        }
    }
    out
}

/// Opens something without ever leaving the folder: links that lead out of it are refused.
fn open(root: BorrowedFd<'_>, p: &Path, flags: OFlags, mode: Mode) -> io::Result<OwnedFd> {
    let (p, flags) = (if p.as_os_str().is_empty() { Path::new(".") } else { p }, flags | OFlags::CLOEXEC);
    for _ in 0..8 {
        match fs::openat2(root, p, flags, mode, ResolveFlags::BENEATH | ResolveFlags::NO_MAGICLINKS) {
            Err(Errno::AGAIN | Errno::INTR) => {} // something moved in the meantime
            Err(Errno::NOSYS | Errno::PERM) => return open_slowly(root, p, flags, mode),
            r => return Ok(r?),
        }
    }
    Err(Errno::AGAIN.into())
}

/// The same where the system is too old: one folder at a time, and no links at all.
fn open_slowly(root: BorrowedFd<'_>, p: &Path, flags: OFlags, mode: Mode) -> io::Result<OwnedFd> {
    let mut at = root.try_clone_to_owned()?;
    if let Some(up) = p.parent() {
        for c in up.components() {
            at = fs::openat(&at, c.as_os_str(), OFlags::PATH | OFlags::DIRECTORY | OFlags::NOFOLLOW | OFlags::CLOEXEC, Mode::empty())?;
        }
    }
    Ok(fs::openat(&at, p.file_name().unwrap_or(OsStr::new(".")), flags | OFlags::NOFOLLOW, mode)?)
}

/// The folder where something is, and its name there.
fn above(root: BorrowedFd<'_>, p: &Path) -> io::Result<(OwnedFd, OsString)> {
    let Some(name) = p.file_name() else { return Err(io::ErrorKind::PermissionDenied.into()) };
    Ok((open(root, p.parent().unwrap_or(Path::new("")), OFlags::PATH | OFlags::DIRECTORY, Mode::empty())?, name.into()))
}

enum Opened {
    File(Arc<File>, bool),
    Folder(Vec<Entry>),
}

struct Files {
    root: Arc<OwnedFd>,
    changed: Arc<dyn Fn() + Send + Sync>,
    open: HashMap<Vec<u8>, Opened>,
    next: u64,
}

fn why(e: io::Error) -> StatusReply {
    let mut r = StatusReply::new(match e.kind() {
        io::ErrorKind::NotFound => StatusCode::NoSuchFile,
        io::ErrorKind::PermissionDenied => StatusCode::PermissionDenied,
        _ => StatusCode::Failure,
    });
    r.error_message = Some(e.to_string());
    r
}

fn fine(id: u32) -> Status {
    Status { id, status_code: StatusCode::Ok, error_message: "Ok".into(), language_tag: "en".into() }
}

fn list(root: BorrowedFd<'_>, p: &Path) -> io::Result<Vec<Entry>> {
    let d = open(root, p, OFlags::RDONLY | OFlags::DIRECTORY, Mode::empty())?;
    let all = std::fs::read_dir(format!("/proc/self/fd/{}", d.as_raw_fd()))?.flatten();
    Ok(all.filter_map(|e| Some(Entry::new(e.file_name().into_string().ok()?, FileAttributes::from(&e.metadata().ok()?)))).collect())
}

fn stat(root: BorrowedFd<'_>, p: &Path) -> io::Result<FileAttributes> {
    Ok(FileAttributes::from(&File::from(open(root, p, OFlags::PATH, Mode::empty())?).metadata()?))
}

impl Files {
    async fn go<T: Send + 'static>(&self, f: impl FnOnce(BorrowedFd<'_>) -> io::Result<T> + Send + 'static) -> Result<T, StatusReply> {
        let root = self.root.clone();
        tokio::task::spawn_blocking(move || f(root.as_fd())).await.map_err(|_| StatusReply::new(StatusCode::Failure))?.map_err(why)
    }

    /// Something that changes what is there.
    async fn change(&self, id: u32, f: impl FnOnce(BorrowedFd<'_>) -> io::Result<()> + Send + 'static) -> Result<Status, StatusReply> {
        let r = self.go(f).await;
        (self.changed)();
        r.map(|_| fine(id))
    }

    fn keep(&mut self, id: u32, o: Opened) -> Result<Handle, StatusReply> {
        if self.open.len() >= 256 {
            return Err(StatusReply::new(StatusCode::Failure));
        }
        self.next += 1;
        let handle = self.next.to_string().into_bytes();
        self.open.insert(handle.clone(), o);
        Ok(Handle { id, handle: handle.into() })
    }

    fn file(&self, h: &SftpHandle) -> Result<Arc<File>, StatusReply> {
        match self.open.get(h.as_bytes()) {
            Some(Opened::File(f, _)) => Ok(f.clone()),
            _ => Err(StatusReply::new(StatusCode::Failure)),
        }
    }

    async fn attrs(&self, id: u32, path: String) -> Result<Attrs, StatusReply> {
        let p = inside(&path);
        Ok(Attrs { id, attrs: self.go(move |r| stat(r, &p)).await? })
    }

    async fn remove_one(&self, id: u32, path: String, how: AtFlags) -> Result<Status, StatusReply> {
        let p = inside(&path);
        self.change(id, move |r| {
            let (up, name) = above(r, &p)?;
            Ok(fs::unlinkat(up, name, how)?)
        })
        .await
    }

    async fn dated(&self, id: u32, path: PathBuf, a: FileAttributes) -> Result<Status, StatusReply> {
        let Some(m) = a.mtime else { return Ok(fine(id)) };
        self.change(id, move |r| {
            let (up, name) = above(r, &path)?;
            let at = |t: u32| fs::Timespec { tv_sec: t as i64, tv_nsec: 0 };
            let times = fs::Timestamps { last_access: at(a.atime.unwrap_or(m)), last_modification: at(m) };
            Ok(fs::utimensat(up, name, &times, AtFlags::SYMLINK_NOFOLLOW)?)
        })
        .await
    }
}

impl russh_sftp::server::Handler for Files {
    type Error = StatusReply;

    fn unimplemented(&self) -> StatusReply {
        StatusReply::new(StatusCode::OpUnsupported)
    }

    async fn open(&mut self, id: u32, name: String, how: OpenFlags, _: FileAttributes) -> Result<Handle, StatusReply> {
        let (p, writes) = (inside(&name), how.contains(OpenFlags::WRITE));
        let mut flags = match (writes, how.contains(OpenFlags::READ)) {
            (true, true) => OFlags::RDWR,
            (true, false) => OFlags::WRONLY,
            _ => OFlags::RDONLY,
        };
        for (theirs, ours) in [(OpenFlags::CREATE, OFlags::CREATE), (OpenFlags::TRUNCATE, OFlags::TRUNC), (OpenFlags::EXCLUDE, OFlags::EXCL)] {
            if writes && how.contains(theirs) {
                flags |= ours;
            }
        }
        // Only a creation may say with which permissions.
        let mode = if flags.contains(OFlags::CREATE) { Mode::from_raw_mode(0o644) } else { Mode::empty() };
        let f = self.go(move |r| open(r, &p, flags, mode).map(File::from)).await?;
        self.keep(id, Opened::File(Arc::new(f), writes))
    }

    async fn close(&mut self, id: u32, h: SftpHandle) -> Result<Status, StatusReply> {
        match self.open.remove(h.as_bytes()) {
            Some(Opened::File(_, true)) => (self.changed)(),
            Some(_) => {}
            None => return Err(StatusReply::new(StatusCode::Failure)),
        }
        Ok(fine(id))
    }

    async fn read(&mut self, id: u32, h: SftpHandle, from: u64, len: u32) -> Result<Data, StatusReply> {
        let f = self.file(&h)?;
        let data = self
            .go(move |_| {
                let mut b = vec![0; len.min(256 << 10) as usize];
                let mut n = 0;
                while n < b.len() {
                    match f.read_at(&mut b[n..], from + n as u64) {
                        Ok(0) => break,
                        Ok(more) => n += more,
                        Err(e) if e.kind() == io::ErrorKind::Interrupted => {}
                        Err(e) => return Err(e),
                    }
                }
                b.truncate(n);
                Ok(b)
            })
            .await?;
        if data.is_empty() { Err(StatusReply::new(StatusCode::Eof)) } else { Ok(Data { id, data }) }
    }

    async fn write(&mut self, id: u32, h: SftpHandle, from: u64, data: Vec<u8>) -> Result<Status, StatusReply> {
        let f = self.file(&h)?;
        self.go(move |_| f.write_all_at(&data, from)).await.map(|_| fine(id))
    }

    async fn lstat(&mut self, id: u32, path: String) -> Result<Attrs, StatusReply> {
        self.attrs(id, path).await
    }

    async fn stat(&mut self, id: u32, path: String) -> Result<Attrs, StatusReply> {
        self.attrs(id, path).await
    }

    async fn fstat(&mut self, id: u32, h: SftpHandle) -> Result<Attrs, StatusReply> {
        let f = self.file(&h)?;
        Ok(Attrs { id, attrs: self.go(move |_| Ok(FileAttributes::from(&f.metadata()?))).await? })
    }

    async fn setstat(&mut self, id: u32, path: String, a: FileAttributes) -> Result<Status, StatusReply> {
        self.dated(id, inside(&path), a).await
    }

    async fn fsetstat(&mut self, id: u32, h: SftpHandle, a: FileAttributes) -> Result<Status, StatusReply> {
        let f = self.file(&h)?;
        let Some(m) = a.mtime else { return Ok(fine(id)) };
        self.go(move |_| f.set_modified(std::time::UNIX_EPOCH + Duration::from_secs(m as u64))).await.map(|_| fine(id))
    }

    async fn opendir(&mut self, id: u32, path: String) -> Result<Handle, StatusReply> {
        let p = inside(&path);
        let mut l = self.go(move |r| list(r, &p)).await?;
        l.reverse();
        self.keep(id, Opened::Folder(l))
    }

    async fn readdir(&mut self, id: u32, h: SftpHandle) -> Result<Name, StatusReply> {
        match self.open.get_mut(h.as_bytes()) {
            Some(Opened::Folder(l)) if !l.is_empty() => {
                let rest = l.len().saturating_sub(100);
                Ok(Name { id, files: l.split_off(rest).into_iter().rev().collect() })
            }
            Some(Opened::Folder(_)) => Err(StatusReply::new(StatusCode::Eof)),
            _ => Err(StatusReply::new(StatusCode::Failure)),
        }
    }

    async fn remove(&mut self, id: u32, path: String) -> Result<Status, StatusReply> {
        self.remove_one(id, path, AtFlags::empty()).await
    }

    async fn rmdir(&mut self, id: u32, path: String) -> Result<Status, StatusReply> {
        self.remove_one(id, path, AtFlags::REMOVEDIR).await
    }

    async fn mkdir(&mut self, id: u32, path: String, _: FileAttributes) -> Result<Status, StatusReply> {
        let p = inside(&path);
        self.change(id, move |r| {
            let (up, name) = above(r, &p)?;
            Ok(fs::mkdirat(up, name, Mode::from_raw_mode(0o755))?)
        })
        .await
    }

    async fn realpath(&mut self, id: u32, path: String) -> Result<Name, StatusReply> {
        let at = format!("/{}", inside(&path).display());
        Ok(Name { id, files: vec![Entry::dummy(at)] })
    }

    async fn rename(&mut self, id: u32, from: String, to: String) -> Result<Status, StatusReply> {
        let (a, b) = (inside(&from), inside(&to));
        self.change(id, move |r| {
            let ((a, from), (b, to)) = (above(r, &a)?, above(r, &b)?);
            Ok(fs::renameat(a, from, b, to)?)
        })
        .await
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::{Drive, Lock, cache, cache::Cached, sftp::Sftp};
    use data::StorageLocation;
    use std::sync::atomic::AtomicUsize;
    use tokio::net::TcpListener;

    struct Here(PathBuf, Arc<AtomicUsize>);

    impl Door for Here {
        async fn password(&self, user: &str, password: &str) -> Option<Room> {
            let n = self.1.clone();
            let changed: Arc<dyn Fn() + Send + Sync> = Arc::new(move || _ = n.fetch_add(1, Ordering::Relaxed));
            (user == "anna" && password == "right").then(|| Room { folder: self.0.clone(), changed })
        }

        async fn key(&self, _: &str, _: &PublicKey) -> Option<Room> {
            None
        }
    }

    #[test]
    fn nobody_gets_out() {
        let d = tempfile::tempdir().unwrap();
        let home = d.path().join("home");
        let r = root(&home).unwrap();
        std::fs::write(d.path().join("secret"), "x").unwrap();
        std::fs::write(home.join("song"), "y").unwrap();
        std::os::unix::fs::symlink("../secret", home.join("out")).unwrap();
        std::os::unix::fs::symlink(d.path(), home.join("away")).unwrap();
        assert_eq!(inside("/a/../../../b//./c"), Path::new("b/c"));
        for f in [open, open_slowly] {
            let read = |p: &str| f(r.as_fd(), Path::new(p), OFlags::RDONLY, Mode::empty());
            assert!(read("song").is_ok() && read("out").is_err() && read("away/secret").is_err() && read("nothing").is_err());
        }
        assert_eq!(inside("../../secret"), Path::new("secret"));
    }

    #[tokio::test]
    async fn a_program_comes() {
        let d = tempfile::tempdir().unwrap();
        let (home, n) = (d.path().join("home"), Arc::new(AtomicUsize::new(0)));
        let s = SftpServer::new(&d.path().join("key")).unwrap();
        let again = SftpServer::new(&d.path().join("key")).unwrap();
        assert_eq!(s.0.keys[0].public_key(), again.0.keys[0].public_key(), "the server is always the same");
        let print = s.0.keys[0].public_key().fingerprint(russh::keys::HashAlg::Sha256).to_string();
        let l = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let port = l.local_addr().unwrap().port();
        let door = Arc::new(Here(home.clone(), n.clone()));
        tokio::spawn(async move {
            while let Ok((c, _)) = l.accept().await {
                let (s, door) = (SftpServer(s.0.clone()), door.clone());
                tokio::spawn(async move { s.serve(c, door).await });
            }
        });
        let at = |password: &str| StorageLocation {
            adapter: "sftp".into(),
            sftp_host: "127.0.0.1".into(),
            sftp_port: port as i64,
            sftp_user: "anna".into(),
            sftp_password: password.into(),
            sftp_host_key: print.clone(),
            ..Default::default()
        };
        let connect = |password: &str| -> Drive {
            let cache = cache::Cache::new(d.path().join("cache"), Arc::default());
            Arc::new(Cached { far: Sftp::new(&at(password), Lock(false), &Default::default()), cache })
        };
        assert!(!matches!(connect("wrong").list("").await, Ok(_) | Err(crate::Fail::HostKey { .. })));
        let c = connect("right");
        let file = d.path().join("big");
        std::fs::write(&file, vec![7u8; 700_000]).unwrap();
        c.put("Music/New/Song à.mp3", &file).await.unwrap();
        assert_eq!(std::fs::read(home.join("Music/New/Song à.mp3")).unwrap().len(), 700_000);
        let l = c.list("Music/New").await.unwrap();
        assert_eq!((l.len(), l[0].size, l[0].dir), (1, 700_000, false));
        let mut r = c.open("Music/New/Song à.mp3", 600_000, None).await.unwrap();
        let mut b = vec![];
        tokio::io::AsyncReadExt::read_to_end(&mut r, &mut b).await.unwrap();
        assert_eq!(b.len(), 100_000);
        c.rename("Music/New/Song à.mp3", "Music/Old.mp3").await.unwrap();
        c.delete("Music/New").await.unwrap();
        assert!(c.stat("Music/New").await.is_err() && c.stat("Music/Old.mp3").await.unwrap().size == 700_000);
        assert!(n.load(Ordering::Relaxed) > 3);
    }
}
