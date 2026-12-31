//! Moving everything to another storage while the station plays, and keeping a second copy of one.

use crate::{App, Error, Noted, Result, said};
use data::{StorageLocation, Time};
use futures_util::{StreamExt, TryStreamExt};
use serde::Serialize;
use std::collections::HashMap;
use std::future::Future;
use std::sync::{Arc, Mutex};
use std::time::Duration;
use store::{Drive, Info};
use tokio::task::{AbortHandle, JoinHandle};

/// How far a move or a second copy has got.
#[derive(Clone, Debug, Default, Serialize)]
pub struct Transfer {
    pub files: i64,
    pub total: i64,
    pub bytes: i64,
    pub size: i64,
    pub error: String,
}

/// By storage. Without a way to stop it, it is over, and stays only to show its error.
#[derive(Default)]
pub(crate) struct Transfers(Mutex<HashMap<i64, (Transfer, Option<AbortHandle>)>>);

pub(crate) type Files = HashMap<String, Info>;

fn index(l: Vec<Info>) -> Files {
    l.into_iter().map(|i| (i.path.clone(), i)).collect()
}

fn size_of(files: &Files) -> i64 {
    files.values().filter(|i| !i.dir).map(|i| i.size).sum()
}

/// Whether a file must be copied: it is missing, different or older than the original.
fn stale(from: &Info, to: Option<&Info>) -> bool {
    to.is_none_or(|to| to.size != from.size || from.mtime > to.mtime)
}

/// The files of the copy that were deleted from the original. If they are many it tells none: a disk that was not mounted, or a deletion
/// by mistake, must not empty the copy.
pub(crate) fn gone(from: &Files, to: &Files) -> Vec<String> {
    let copies: Vec<&Info> = to.values().filter(|i| !i.dir).collect();
    let mut out: Vec<String> = copies.iter().filter(|i| !from.contains_key(&i.path)).map(|i| i.path.clone()).collect();
    if out.len() > 20 && out.len() * 10 > copies.len() || from.is_empty() {
        return vec![];
    }
    out.sort();
    out
}

/// A file that goes away with this.
pub(crate) struct Passing(pub std::path::PathBuf);

impl Drop for Passing {
    fn drop(&mut self) {
        let _ = std::fs::remove_file(&self.0);
    }
}

/// A storage that nobody looks through until this goes away.
struct Quiet(Arc<App>, i64);

impl Drop for Quiet {
    fn drop(&mut self) {
        self.0.syncing.lock().unwrap().remove(&self.1);
    }
}

impl App {
    pub fn transfer(&self, id: i64) -> Option<Transfer> {
        self.moving.0.lock().unwrap().get(&id).map(|t| t.0.clone())
    }

    /// Starts some work on a storage, unless there is another one under way.
    fn begin(&self, id: i64, work: impl Future<Output = ()> + Send + 'static) -> Option<JoinHandle<()>> {
        let mut all = self.moving.0.lock().unwrap();
        if all.get(&id).is_some_and(|t| t.1.is_some()) {
            return None;
        }
        let task = tokio::spawn(work);
        all.insert(id, (Transfer::default(), Some(task.abort_handle())));
        Some(task)
    }

    fn end(&self, id: i64, error: Option<String>) {
        let mut all = self.moving.0.lock().unwrap();
        match error {
            None => drop(all.remove(&id)),
            Some(e) => {
                if let Some(t) = all.get_mut(&id) {
                    (t.0.error, t.1) = (e, None);
                }
            }
        }
    }

    fn progress(&self, id: i64, change: impl FnOnce(&mut Transfer)) {
        if let Some(t) = self.moving.0.lock().unwrap().get_mut(&id) {
            change(&mut t.0);
        }
    }

    /// Copies what is missing or changed from one storage to the other. Tells how many files it copied, and what there is in the two.
    pub(crate) async fn copy_all(&self, id: i64, src: &Drive, dst: &Drive) -> Result<(usize, Files, Files)> {
        let from = index(src.walk().await.map_err(|e| said!("the_storage_cant_be_read_nothing", "error" = Error::from(e).pack()))?);
        let to = index(dst.walk().await.map_err(|e| said!("the_other_storage_cant_be_read", "error" = Error::from(e).pack()))?);
        let mut todo: Vec<&Info> = vec![];
        for i in from.values() {
            if !i.dir {
                if stale(i, to.get(&i.path)) {
                    todo.push(i);
                }
            } else if !to.contains_key(&i.path) {
                dst.mkdir(&i.path).await?;
            }
        }
        todo.sort_by(|a, b| a.path.cmp(&b.path));
        let size: i64 = todo.iter().map(|i| i.size).sum();
        self.progress(id, |p| (p.total, p.size) = (p.files + todo.len() as i64, p.bytes + size));
        let each = |i: &Info| {
            let i = i.clone();
            async move {
                let mut tries = 0;
                while let Err(e) = self.copy_file(src, dst, &i).await {
                    tries += 1;
                    if tries == 3 {
                        return Err(said!("name_cant_be_copied_error", "name" = i.path, "error" = e.pack()));
                    }
                    tokio::time::sleep(Duration::from_secs(3 * tries)).await; // the connection may be lost for a moment
                }
                self.progress(id, |p| (p.files, p.bytes) = (p.files + 1, p.bytes + i.size));
                Ok(())
            }
        };
        let jobs: Vec<_> = todo.iter().map(|i| each(i)).collect();
        futures_util::stream::iter(jobs).buffer_unordered(4).try_collect::<()>().await?;
        Ok((todo.len(), from, to))
    }

    /// Copies a file and checks its size where it arrives.
    async fn copy_file(&self, src: &Drive, dst: &Drive, i: &Info) -> Result<()> {
        let sent = if src.is_local() {
            dst.put(&i.path, &src.local(&i.path).await?).await
        } else {
            let tmp = Passing(self.tmp("copy"));
            let mut out = tokio::fs::File::create(&tmp.0).await?;
            tokio::io::copy(&mut src.open(&i.path, 0, None).await?, &mut out).await?;
            tokio::io::AsyncWriteExt::flush(&mut out).await?;
            dst.put(&i.path, &tmp.0).await
        };
        sent?;
        if dst.stat(&i.path).await?.size != i.size {
            return Err(std::io::Error::from(std::io::ErrorKind::UnexpectedEof).into());
        }
        Ok(())
    }

    /// Without its second copy.
    async fn alone(&self, id: i64) -> Result<Drive> {
        let l = self.db.get::<StorageLocation>(id).await?.ok_or_else(|| said!("storage_not_found"))?;
        Ok(self.store.get(&l)?)
    }

    // ------------------------------------------------------------ moving

    /// Copies everything to another storage while the station keeps playing, then goes on from there. The originals stay where they are.
    pub async fn move_storage(&self, id: i64, to: i64) -> Result<()> {
        let me = self.arc();
        let work = async move {
            let done = me.move_all(id, to).await;
            me.db.run("UPDATE storage_locations SET move_to = 0 WHERE id = $1", &[&id]).await.noted("a move that is over");
            if let Err(e) = &done {
                tracing::warn!(storage = id, to, err = %e, "move failed");
            }
            me.end(id, done.err().map(|e| e.pack()));
        };
        if self.transfer(id).is_none() {
            self.db.run("UPDATE storage_locations SET move_to = $2 WHERE id = $1", &[&id, &to]).await?;
        }
        self.begin(id, work).map(drop).ok_or_else(|| said!("a_copy_is_already_under_way"))
    }

    /// Stops what is under way on a storage. What was already copied stays, and is not copied again.
    pub async fn cancel_move(&self, id: i64) -> Result<()> {
        let t = self.moving.0.lock().unwrap().remove(&id);
        if let Some((_, Some(stop))) = t {
            stop.abort();
        }
        self.db.run("UPDATE storage_locations SET move_to = 0 WHERE id = $1", &[&id]).await?;
        Ok(())
    }

    pub(crate) async fn resume_moves(&self) {
        for l in self.db.all::<StorageLocation>("WHERE move_to > 0", &[]).await.noted("the moves under way").unwrap_or_default() {
            self.move_storage(l.id, l.move_to).await.noted("a move goes on");
        }
    }

    async fn quiet(&self, id: i64) -> Quiet {
        while !self.syncing.lock().unwrap().insert(id) {
            tokio::time::sleep(Duration::from_secs(1)).await;
        }
        Quiet(self.arc(), id)
    }

    async fn move_all(&self, id: i64, to: i64) -> Result<()> {
        let (src, dst) = (self.alone(id).await?, self.alone(to).await?);
        for _ in 0..5 {
            if self.copy_all(id, &src, &dst).await?.0 == 0 {
                break; // meanwhile people keep uploading
            }
        }
        let _one = self.quiet(id).await;
        let _two = self.quiet(to).await;
        self.copy_all(id, &src, &dst).await?;
        self.switch_storage(id, to, &dst).await?;
        // A file uploaded in the instant of the switch is still in the old place.
        let last = self.copy_all(id, &src, &dst).await;
        self.storage_changed(to).await;
        for s in self.storage_stations(to).await {
            self.engine(s).reload().await?;
        }
        last.map(drop)
    }

    /// Stations, tracks and podcasts are in the new storage from now on. Tracks keep playlists, history and cue points, and are not looked
    /// into again.
    async fn switch_storage(&self, id: i64, to: i64, dst: &Drive) -> Result<()> {
        let files = index(dst.walk().await?);
        let tx = self.db.begin().await?;
        for t in ["media", "unprocessable_media"] {
            tx.run(&format!("DELETE FROM {t} WHERE storage_id = $1"), &[&to]).await?;
            let (mut ids, mut times) = (vec![], vec![]);
            for r in tx.rows(&format!("SELECT id, path FROM {t} WHERE storage_id = $1"), &[&id]).await? {
                if let Some(f) = files.get(r.get::<_, &str>(1)) {
                    ids.push(r.get::<_, i64>(0));
                    times.push(f.mtime);
                }
            }
            tx.run(&format!("UPDATE {t} x SET mtime = v.m FROM unnest($1::bigint[], $2::bigint[]) v(id, m) WHERE x.id = v.id"), &[&ids, &times]).await?;
            tx.run(&format!("UPDATE {t} SET storage_id = $1 WHERE storage_id = $2"), &[&to, &id]).await?;
        }
        for (table, col) in [("podcasts", "storage_id"), ("stations", "media_storage_id"), ("stations", "recordings_storage_id"), ("stations", "podcasts_storage_id")] {
            tx.run(&format!("UPDATE {table} SET {col} = $1 WHERE {col} = $2"), &[&to, &id]).await?;
        }
        tx.run("UPDATE storage_locations SET used_bytes = $2 WHERE id = $1", &[&to, &size_of(&files)]).await?;
        Ok(tx.commit().await?)
    }

    // ------------------------------------------------------------ the second copy

    /// Brings every second copy up to date.
    pub(crate) async fn mirror_all(&self) {
        let sql = "SELECT id FROM storage_locations WHERE mirror_id > 0 AND move_to = 0 ORDER BY id";
        for id in self.db.list::<i64>(sql, &[]).await.noted("the second copies").unwrap_or_default() {
            self.mirror(id).await;
        }
    }

    /// Brings the second copy of a storage up to date.
    pub async fn mirror(&self, id: i64) {
        let Some(l) = self.db.get::<StorageLocation>(id).await.noted("a second copy").flatten().filter(|l| l.mirror_id != 0) else { return };
        let me = self.arc();
        let work = async move {
            let done = me.copy_changes(&l).await;
            me.end(id, None); // the error stays in the database
            let (at, error) = match done {
                Ok(()) => (Some(Time::now()), String::new()),
                Err(e) => {
                    tracing::warn!(storage = id, err = %e, "second copy failed");
                    (l.mirror_at, e.pack())
                }
            };
            let sql = "UPDATE storage_locations SET mirror_at = $3, mirror_error = $4 WHERE id = $1 AND mirror_id = $2";
            me.db.run(sql, &[&id, &l.mirror_id, &at, &error]).await.noted("a second copy is over");
        };
        if let Some(task) = self.begin(id, work) {
            let _ = task.await;
        }
    }

    async fn copy_changes(&self, l: &StorageLocation) -> Result<()> {
        let (src, dst) = (self.alone(l.id).await?, self.alone(l.mirror_id).await?);
        let (_, from, to) = self.copy_all(l.id, &src, &dst).await?;
        self.db.run("UPDATE storage_locations SET used_bytes = $2 WHERE id = $1", &[&l.mirror_id, &size_of(&from)]).await?;
        for f in gone(&from, &to) {
            dst.delete(&f).await?;
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn files(l: &[(&str, i64, i64)]) -> Files {
        index(l.iter().map(|(p, size, mtime)| Info { path: (*p).into(), size: *size, mtime: *mtime, dir: false }).collect())
    }

    #[test]
    fn what_has_to_be_copied() {
        let f = |size, mtime| Info { size, mtime, ..Default::default() };
        assert!(stale(&f(1, 5), None) && stale(&f(1, 5), Some(&f(2, 9))) && stale(&f(1, 5), Some(&f(1, 4))));
        assert!(!stale(&f(1, 5), Some(&f(1, 5))) && !stale(&f(1, 5), Some(&f(1, 9))));
    }

    #[test]
    fn a_disk_that_was_not_mounted() {
        let from = files(&[("a", 1, 1), ("b", 1, 1)]);
        let to = files(&[("a", 1, 1), ("b", 1, 1), ("d", 1, 1), ("c", 1, 1)]);
        assert_eq!(gone(&from, &to), ["c", "d"]);
        assert!(gone(&Files::new(), &to).is_empty());
        let many: Vec<String> = (0..40).map(|i| format!("{i}")).collect();
        let many = files(&many.iter().map(|n| (&**n, 1, 1)).collect::<Vec<_>>());
        assert!(gone(&from, &many).is_empty());
    }
}
