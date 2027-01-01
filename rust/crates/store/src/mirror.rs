//! Reads from a second storage when the first one fails. Everything else, writing included, always happens on the first one: the copy is
//! kept up to date by a task of its own.

use crate::*;
use std::sync::atomic::AtomicBool;

pub struct Mirrored {
    first: Drive,
    second: Drive,
    in_use: AtomicBool,
    failed: AtomicBool,
}

impl Mirrored {
    pub fn new(first: Drive, second: Drive) -> Mirrored {
        Mirrored { first, second, in_use: AtomicBool::new(false), failed: AtomicBool::new(false) }
    }

    pub fn is(&self, first: &Drive, second: &Drive) -> bool {
        Arc::ptr_eq(&self.first, first) && Arc::ptr_eq(&self.second, second)
    }

    fn set(&self, in_use: bool, failed: bool) {
        self.in_use.store(in_use, Ordering::Relaxed);
        self.failed.store(failed, Ordering::Relaxed);
    }
}

#[async_trait]
impl Driver for Mirrored {
    async fn walk(&self) -> Result<Vec<Info>> {
        self.first.walk().await
    }

    async fn list(&self, p: &str) -> Result<Vec<Info>> {
        self.first.list(p).await
    }

    async fn stat(&self, p: &str) -> Result<Info> {
        let mut why = Fail::Down(String::new());
        if !self.first.down() {
            match self.first.stat(p).await {
                Err(e) if e != Fail::Missing => why = e,
                i => return i,
            }
        }
        self.second.stat(p).await.map_err(|_| why) // not what the copy says: it may not have the file yet
    }

    async fn open(&self, p: &str, from: u64, size: Option<u64>) -> Result<Reader> {
        if !self.first.down()
            && let Ok(r) = self.first.open(p, from, size).await
        {
            return Ok(r);
        }
        self.second.open(p, from, size).await
    }

    async fn put(&self, p: &str, file: &Path) -> Result<()> {
        self.first.put(p, file).await
    }

    async fn delete(&self, p: &str) -> Result<()> {
        self.first.delete(p).await
    }

    async fn rename(&self, from: &str, to: &str) -> Result<()> {
        self.first.rename(from, to).await
    }

    async fn mkdir(&self, p: &str) -> Result<()> {
        self.first.mkdir(p).await
    }

    async fn local(&self, p: &str) -> Result<PathBuf> {
        match self.first.local(p).await {
            Ok(f) => {
                self.set(false, self.first.down()); // it is still down when an old copy was served
                Ok(f)
            }
            Err(e) => match self.second.local(p).await {
                Ok(f) => {
                    self.set(true, e != Fail::Missing);
                    Ok(f)
                }
                Err(_) => {
                    self.set(false, true);
                    Err(e)
                }
            },
        }
    }

    async fn ready(&self, p: &str) -> Option<PathBuf> {
        self.first.ready(p).await
    }

    fn is_local(&self) -> bool {
        self.first.is_local()
    }

    fn down(&self) -> bool {
        self.first.down()
    }

    fn on_mirror(&self) -> bool {
        self.in_use.load(Ordering::Relaxed) && self.failed.load(Ordering::Relaxed) || self.first.down() && !self.second.down()
    }
}
