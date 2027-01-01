//! A trial works on the files of a real station without changing them: it reads far away, and writes here.

use crate::*;
use std::collections::BTreeMap;

pub struct Trial {
    pub far: Drive,
    pub near: Local,
}

impl Trial {
    async fn is_near(&self, p: &str) -> bool {
        self.near.stat(p).await.is_ok()
    }

    /// Only what was born here can be changed.
    async fn mine(&self, p: &str) -> Result<()> {
        if self.is_near(p).await { Ok(()) } else { Lock(true).check() }
    }
}

fn both(far: Result<Vec<Info>>, near: Vec<Info>) -> Result<Vec<Info>> {
    if near.is_empty() {
        return far;
    }
    let mut all: BTreeMap<String, Info> = far.unwrap_or_default().into_iter().map(|i| (i.path.clone(), i)).collect();
    all.extend(near.into_iter().map(|i| (i.path.clone(), i)));
    Ok(all.into_values().collect())
}

#[async_trait]
impl Driver for Trial {
    async fn walk(&self) -> Result<Vec<Info>> {
        both(Ok(self.far.walk().await?), self.near.walk().await?)
    }

    async fn list(&self, p: &str) -> Result<Vec<Info>> {
        both(self.far.list(p).await, self.near.list(p).await.unwrap_or_default())
    }

    async fn stat(&self, p: &str) -> Result<Info> {
        match self.near.stat(p).await {
            Err(_) => self.far.stat(p).await,
            i => i,
        }
    }

    async fn open(&self, p: &str, from: u64, size: Option<u64>) -> Result<Reader> {
        if self.is_near(p).await { self.near.open(p, from, size).await } else { self.far.open(p, from, size).await }
    }

    async fn put(&self, p: &str, file: &Path) -> Result<()> {
        self.near.put(p, file).await
    }

    async fn take(&self, p: &str, file: &Path) -> Result<()> {
        self.near.take(p, file).await
    }

    async fn delete(&self, p: &str) -> Result<()> {
        self.mine(p).await?;
        self.near.delete(p).await
    }

    async fn rename(&self, from: &str, to: &str) -> Result<()> {
        self.mine(from).await?;
        self.near.rename(from, to).await
    }

    async fn mkdir(&self, p: &str) -> Result<()> {
        self.near.mkdir(p).await
    }

    async fn local(&self, p: &str) -> Result<PathBuf> {
        match self.near.local(p).await {
            Err(_) => self.far.local(p).await,
            f => f,
        }
    }

    async fn ready(&self, p: &str) -> Option<PathBuf> {
        match self.near.ready(p).await {
            None => self.far.ready(p).await,
            f => f,
        }
    }

    fn down(&self) -> bool {
        self.far.down()
    }
}
