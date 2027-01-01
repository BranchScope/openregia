//! A local copy of the remote files. Each file is downloaded only once, even when several places want it, and downloading one does not make
//! the others wait. If the storage does not respond the last copy is used, so the radio keeps playing.

use crate::*;
use std::sync::atomic::AtomicBool;
use std::time::{Duration, Instant, SystemTime};
use tokio::sync::OnceCell;
use tokio::time::timeout;

/// How long a storage that failed is left alone.
const DOWN_FOR: Duration = Duration::from_secs(20);
const PATIENCE: Duration = Duration::from_secs(4);

type Download = Arc<OnceCell<Result<PathBuf>>>;

pub struct Cache {
    folder: PathBuf,
    limit: Arc<AtomicU64>,
    busy: Mutex<HashMap<String, Download>>,
    down: Mutex<Option<Instant>>,
    bad: AtomicBool,
    tidy: Mutex<()>, // one at a time: two would throw away twice as much
}

impl Cache {
    pub fn new(folder: PathBuf, limit: Arc<AtomicU64>) -> Cache {
        Cache { folder, limit, busy: Mutex::default(), down: Mutex::default(), bad: AtomicBool::new(false), tidy: Mutex::default() }
    }

    /// The most recent copy already downloaded.
    fn last(&self, p: &str) -> Option<PathBuf> {
        let start = format!("{}-", hash(p));
        let l = std::fs::read_dir(&self.folder).ok()?.flatten().filter(|e| e.file_name().to_string_lossy().starts_with(&start));
        l.filter_map(|e| Some((e.metadata().ok()?.modified().ok()?, e.path()))).max().map(|x| x.1)
    }

    async fn fetch(&self, far: &impl Far, p: &str) -> Result<PathBuf> {
        // With a copy at hand, the storage has a moment to say whether the file has changed: the radio cannot wait for a frozen server.
        let i = if self.last(p).is_some() { timeout(PATIENCE, far.stat(p)).await.unwrap_or(Err(Fail::Down(String::new()))) } else { far.stat(p).await }?;
        if i.dir {
            return Err(Fail::Missing);
        }
        let ext = name_of(p).rfind('.').map_or("", |n| &name_of(p)[n..]);
        let to = self.folder.join(format!("{}-{}{ext}", hash(p), &hash(&format!("{} | {}", i.size, i.mtime))[..12]));
        if std::fs::metadata(&to).is_ok_and(|m| m.len() == i.size as u64) {
            let _ = std::fs::File::options().append(true).open(&to).and_then(|f| f.set_modified(SystemTime::now()));
            return Ok(to);
        }
        std::fs::create_dir_all(&self.folder)?;
        let new = self.folder.join(format!(".dl-{}", hex::encode(vault::random::<8>())));
        let done = async {
            let mut r = far.open(p, 0, None).await?;
            let mut f = tokio::fs::File::create(&new).await?;
            let n = tokio::io::copy(&mut r, &mut f).await?;
            tokio::io::AsyncWriteExt::flush(&mut f).await?;
            if n != i.size as u64 {
                return Err(Fail::Other("the file is not whole".into()));
            }
            Ok(std::fs::rename(&new, &to)?)
        }
        .await;
        if let Err(e) = done {
            let _ = std::fs::remove_file(&new);
            return Err(e);
        }
        self.trim(&to);
        Ok(to)
    }

    /// Deletes the copies that nobody has used for the longest time, when they take too much space.
    fn trim(&self, keep: &Path) {
        let _one = self.tidy.lock().unwrap();
        let (mut all, mut total) = (vec![], 0);
        for e in std::fs::read_dir(&self.folder).into_iter().flatten().flatten() {
            let Ok(m) = e.metadata() else { continue };
            let at = m.modified().unwrap_or(SystemTime::UNIX_EPOCH);
            if e.file_name().to_string_lossy().starts_with(".dl-") {
                if at.elapsed().is_ok_and(|d| d > Duration::from_secs(6 * 3600)) {
                    let _ = std::fs::remove_file(e.path()); // interrupted by a shutdown
                }
            } else if m.is_file() {
                total += m.len();
                all.push((at, m.len(), e.path()));
            }
        }
        all.sort();
        for (_, size, p) in all {
            if total <= self.limit.load(Ordering::Relaxed) {
                return;
            }
            if p != keep && std::fs::remove_file(&p).is_ok() {
                total -= size;
            }
        }
    }

    async fn get(&self, far: &impl Far, p: &str) -> Result<PathBuf> {
        let p = clean(p);
        if self.down.lock().unwrap().is_some_and(|t| Instant::now() < t) {
            return self.last(&p).ok_or(Fail::Down(String::new()));
        }
        let mine = self.busy.lock().unwrap().entry(p.clone()).or_default().clone();
        let got = mine
            .get_or_init(async || match self.fetch(far, &p).await {
                Err(e) if e != Fail::Missing => {
                    *self.down.lock().unwrap() = Some(Instant::now() + DOWN_FOR);
                    self.bad.store(true, Ordering::Relaxed);
                    self.last(&p).ok_or(match e {
                        Fail::HostKey { .. } | Fail::Said(_) => e,
                        e => Fail::Down(e.to_string()),
                    })
                }
                r => {
                    self.bad.store(false, Ordering::Relaxed);
                    r
                }
            })
            .await
            .clone();
        let mut busy = self.busy.lock().unwrap();
        if busy.get(&p).is_some_and(|d| Arc::ptr_eq(d, &mine)) {
            busy.remove(&p);
        }
        got
    }
}

/// What a remote storage has to know how to do.
#[async_trait]
pub trait Far: Send + Sync {
    async fn walk(&self) -> Result<Vec<Info>>;
    async fn list(&self, p: &str) -> Result<Vec<Info>>;
    async fn stat(&self, p: &str) -> Result<Info>;
    async fn open(&self, p: &str, from: u64, size: Option<u64>) -> Result<Reader>;
    async fn put(&self, p: &str, file: &Path) -> Result<()>;
    async fn delete(&self, p: &str) -> Result<()>;
    async fn rename(&self, from: &str, to: &str) -> Result<()>;
    async fn mkdir(&self, p: &str) -> Result<()>;
}

pub struct Cached<F> {
    pub far: F,
    pub cache: Cache,
}

#[async_trait]
impl<F: Far> Driver for Cached<F> {
    async fn walk(&self) -> Result<Vec<Info>> {
        self.far.walk().await
    }

    async fn list(&self, p: &str) -> Result<Vec<Info>> {
        self.far.list(p).await
    }

    async fn stat(&self, p: &str) -> Result<Info> {
        self.far.stat(p).await
    }

    async fn open(&self, p: &str, from: u64, size: Option<u64>) -> Result<Reader> {
        self.far.open(p, from, size).await
    }

    async fn put(&self, p: &str, file: &Path) -> Result<()> {
        self.far.put(p, file).await
    }

    async fn delete(&self, p: &str) -> Result<()> {
        if clean(p).is_empty() {
            return Err(not_a_path());
        }
        self.far.delete(p).await
    }

    async fn rename(&self, from: &str, to: &str) -> Result<()> {
        if clean(from).is_empty() || clean(to).is_empty() {
            return Err(not_a_path());
        }
        self.far.rename(from, to).await
    }

    async fn mkdir(&self, p: &str) -> Result<()> {
        self.far.mkdir(p).await
    }

    async fn local(&self, p: &str) -> Result<PathBuf> {
        self.cache.get(&self.far, p).await
    }

    async fn ready(&self, p: &str) -> Option<PathBuf> {
        self.cache.last(&clean(p))
    }

    fn down(&self) -> bool {
        self.cache.bad.load(Ordering::Relaxed)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::atomic::AtomicUsize;

    /// A storage with one file, that can be turned off.
    #[derive(Default)]
    struct Shelf {
        off: AtomicBool,
        frozen: AtomicBool,
        reads: AtomicUsize,
        mtime: AtomicU64,
    }

    #[async_trait]
    impl Far for Shelf {
        async fn walk(&self) -> Result<Vec<Info>> {
            Ok(vec![])
        }
        async fn list(&self, _: &str) -> Result<Vec<Info>> {
            Ok(vec![])
        }
        async fn stat(&self, p: &str) -> Result<Info> {
            if self.off.load(Ordering::Relaxed) {
                return Err(Fail::Other("no route".into()));
            }
            if self.frozen.load(Ordering::Relaxed) {
                std::future::pending::<()>().await;
            }
            if p != "a.mp3" {
                return Err(Fail::Missing);
            }
            Ok(Info { path: p.into(), size: 5, mtime: self.mtime.load(Ordering::Relaxed) as i64, dir: false })
        }
        async fn open(&self, _: &str, _: u64, _: Option<u64>) -> Result<Reader> {
            self.reads.fetch_add(1, Ordering::Relaxed);
            tokio::time::sleep(Duration::from_millis(20)).await;
            Ok(Box::pin(&b"12345"[..]))
        }
        async fn put(&self, _: &str, _: &Path) -> Result<()> {
            Ok(())
        }
        async fn delete(&self, _: &str) -> Result<()> {
            Ok(())
        }
        async fn rename(&self, _: &str, _: &str) -> Result<()> {
            Ok(())
        }
        async fn mkdir(&self, _: &str) -> Result<()> {
            Ok(())
        }
    }

    #[tokio::test]
    async fn one_download_for_everybody_and_the_last_copy_when_it_is_down() {
        let d = tempfile::tempdir().unwrap();
        let c = Arc::new(Cached { far: Shelf::default(), cache: Cache::new(d.path().join("c"), Arc::new(AtomicU64::new(1 << 30))) });
        assert_eq!(c.ready("a.mp3").await, None);
        let all = futures_util::future::join_all((0..5).map(|_| c.local("a.mp3"))).await;
        assert!(all.iter().all(|r| r == &all[0]));
        assert_eq!(std::fs::read(all[0].as_ref().unwrap()).unwrap(), b"12345");
        assert_eq!(c.far.reads.load(Ordering::Relaxed), 1);
        assert_eq!(c.local("b.mp3").await, Err(Fail::Missing));
        assert!(!c.down());
        // It changed: a new copy.
        c.far.mtime.store(7, Ordering::Relaxed);
        assert_ne!(c.local("a.mp3").await, all[0]);
        assert_eq!(c.far.reads.load(Ordering::Relaxed), 2);
        c.far.off.store(true, Ordering::Relaxed);
        assert!(c.local("a.mp3").await.is_ok() && c.down());
        assert!(matches!(c.local("b.mp3").await, Err(Fail::Down(_))));
        assert!(c.ready("a.mp3").await.is_some());
    }

    /// A server that takes the connection and never answers.
    #[tokio::test]
    async fn a_frozen_storage() {
        let d = tempfile::tempdir().unwrap();
        let c = Cached { far: Shelf::default(), cache: Cache::new(d.path().join("c"), Arc::new(AtomicU64::new(1 << 30))) };
        let first = c.local("a.mp3").await;
        c.far.frozen.store(true, Ordering::Relaxed);
        let t = Instant::now();
        assert!(c.local("a.mp3").await == first && c.down());
        assert!(t.elapsed() < Duration::from_secs(5));
        c.local("a.mp3").await.unwrap();
        assert!(t.elapsed() < Duration::from_secs(5), "then nobody asks it for a while");
    }

    #[tokio::test]
    async fn the_copies_stay_under_their_limit() {
        let d = tempfile::tempdir().unwrap();
        let limit = Arc::new(AtomicU64::new(8));
        let c = Cache::new(d.path().into(), limit);
        for (n, name) in ["old", "mid", "new"].iter().enumerate() {
            let f = std::fs::File::create(d.path().join(name)).unwrap();
            std::io::Write::write_all(&mut &f, b"1234").unwrap();
            f.set_modified(SystemTime::UNIX_EPOCH + Duration::from_secs(1000 + n as u64)).unwrap();
        }
        c.trim(&d.path().join("new"));
        assert!(!d.path().join("old").exists() && d.path().join("mid").exists() && d.path().join("new").exists());
    }
}
