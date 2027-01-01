//! The disk of this computer.

use crate::*;
use std::time::UNIX_EPOCH;
use tokio::fs;
use tokio::io::{AsyncReadExt, AsyncSeekExt};

pub struct Local {
    root: PathBuf,
}

impl Local {
    pub fn new(root: impl Into<PathBuf>) -> Local {
        Local { root: root.into() }
    }

    fn at(&self, p: &str) -> PathBuf {
        self.root.join(clean(p))
    }
}

fn info(path: String, m: &std::fs::Metadata) -> Info {
    let mtime = m.modified().ok().and_then(|t| t.duration_since(UNIX_EPOCH).ok()).map_or(0, |d| d.as_secs() as i64);
    Info { path, size: m.len() as i64, mtime, dir: m.is_dir() }
}

fn join(a: &str, b: &str) -> String {
    if a.is_empty() { b.to_string() } else { format!("{a}/{b}") }
}

/// Goes through a folder. A file that vanishes halfway must not stop everything.
fn walk(root: &Path, inside: &str, out: &mut Vec<Info>, deep: bool) -> std::io::Result<()> {
    for e in std::fs::read_dir(root)?.flatten() {
        let name = e.file_name();
        let Some(name) = name.to_str().filter(|n| !n.starts_with('.')) else { continue };
        let Ok(m) = e.metadata() else { continue };
        let path = join(inside, name);
        if m.is_dir() {
            out.push(info(path.clone(), &m));
            if deep {
                let _ = walk(&e.path(), &path, out, true);
            }
        } else if m.is_file() || !deep {
            out.push(info(path, &m));
        }
    }
    Ok(())
}

#[async_trait]
impl Driver for Local {
    async fn walk(&self) -> Result<Vec<Info>> {
        let root = self.root.clone();
        let mut out = vec![];
        tokio::task::spawn_blocking(move || walk(&root, "", &mut out, true).map(|_| out)).await.map_err(|e| Fail::Other(e.to_string()))?.map_err(Fail::from)
    }

    async fn list(&self, p: &str) -> Result<Vec<Info>> {
        let (root, p) = (self.at(p), clean(p));
        let mut out = vec![];
        let mut l = tokio::task::spawn_blocking(move || walk(&root, &p, &mut out, false).map(|_| out)).await.map_err(|e| Fail::Other(e.to_string()))??;
        l.sort_by(|a, b| a.path.cmp(&b.path));
        Ok(l)
    }

    async fn stat(&self, p: &str) -> Result<Info> {
        Ok(info(clean(p), &fs::metadata(self.at(p)).await?))
    }

    async fn open(&self, p: &str, from: u64, size: Option<u64>) -> Result<Reader> {
        let mut f = fs::File::open(self.at(p)).await?;
        if from > 0 {
            f.seek(std::io::SeekFrom::Start(from)).await?;
        }
        Ok(match size {
            Some(n) => Box::pin(f.take(n)),
            None => Box::pin(f),
        })
    }

    async fn put(&self, p: &str, file: &Path) -> Result<()> {
        let to = self.at(p);
        let folder = to.parent().ok_or_else(not_a_path)?;
        fs::create_dir_all(folder).await?;
        // A hidden file in the same folder, renamed when it is whole.
        let new = folder.join(format!(".openregia-{}", hex::encode(vault::random::<8>())));
        let done = async {
            fs::copy(file, &new).await?;
            #[cfg(unix)]
            fs::set_permissions(&new, std::os::unix::fs::PermissionsExt::from_mode(0o644)).await?;
            fs::rename(&new, &to).await
        }
        .await;
        if done.is_err() {
            let _ = fs::remove_file(&new).await;
        }
        Ok(done?)
    }

    async fn take(&self, p: &str, file: &Path) -> Result<()> {
        let to = self.at(p);
        fs::create_dir_all(to.parent().ok_or_else(not_a_path)?).await?;
        #[cfg(unix)]
        fs::set_permissions(file, std::os::unix::fs::PermissionsExt::from_mode(0o644)).await?;
        if fs::rename(file, &to).await.is_ok() {
            return Ok(());
        }
        self.put(p, file).await?; // on another disk
        let _ = fs::remove_file(file).await;
        Ok(())
    }

    async fn delete(&self, p: &str) -> Result<()> {
        if clean(p).is_empty() {
            return Err(not_a_path());
        }
        let at = self.at(p);
        let done = match fs::symlink_metadata(&at).await {
            Ok(m) if m.is_dir() => fs::remove_dir_all(&at).await,
            Ok(_) => fs::remove_file(&at).await,
            Err(e) => Err(e),
        };
        match done.map_err(Fail::from) {
            Err(Fail::Missing) => Ok(()),
            r => r,
        }
    }

    async fn rename(&self, from: &str, to: &str) -> Result<()> {
        if clean(from).is_empty() || clean(to).is_empty() {
            return Err(not_a_path());
        }
        let at = self.at(to);
        if fs::try_exists(&at).await? {
            return Err(taken(to));
        }
        fs::create_dir_all(at.parent().ok_or_else(not_a_path)?).await?;
        Ok(fs::rename(self.at(from), at).await?)
    }

    async fn mkdir(&self, p: &str) -> Result<()> {
        Ok(fs::create_dir_all(self.at(p)).await?)
    }

    async fn local(&self, p: &str) -> Result<PathBuf> {
        let at = self.at(p);
        fs::metadata(&at).await?;
        Ok(at)
    }

    async fn ready(&self, p: &str) -> Option<PathBuf> {
        self.local(p).await.ok()
    }

    fn is_local(&self) -> bool {
        true
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test]
    async fn files_come_and_go() {
        let d = tempfile::tempdir().unwrap();
        let l = Local::new(d.path().join("root"));
        l.mkdir("").await.unwrap();
        let file = d.path().join("f");
        std::fs::write(&file, "0123456789").unwrap();
        l.put("Rock/One/a.mp3", &file).await.unwrap();
        l.put("Rock/b.mp3", &file).await.unwrap();
        std::fs::write(d.path().join("root/Rock/.hidden"), "x").unwrap();
        let mut all: Vec<_> = l.walk().await.unwrap().into_iter().map(|i| (i.path, i.dir)).collect();
        all.sort();
        assert_eq!(all, [("Rock".into(), true), ("Rock/One".into(), true), ("Rock/One/a.mp3".into(), false), ("Rock/b.mp3".into(), false)]);
        assert_eq!(l.list("Rock").await.unwrap().len(), 2);
        let mut s = String::new();
        l.open("Rock/b.mp3", 3, Some(4)).await.unwrap().read_to_string(&mut s).await.unwrap();
        assert_eq!(s, "3456");
        assert_eq!(l.rename("Rock/b.mp3", "Rock/One/a.mp3").await, Err(taken("a.mp3")));
        l.rename("Rock/One", "Jazz/Two").await.unwrap();
        assert_eq!(l.stat("Jazz/Two/a.mp3").await.unwrap().size, 10);
        l.delete("Jazz").await.unwrap();
        l.delete("Jazz").await.unwrap();
        assert_eq!(l.stat("Jazz/Two/a.mp3").await, Err(Fail::Missing));
        assert!(l.delete("").await.is_err());
    }
}
