//! The bin. What somebody deletes stays in a hidden folder of the same storage for a few days, so that the change can be put back:
//! moving a file there is a matter of a moment, and the space is given back when the days are over, or when the disk is full.

use crate::undo::{DAYS, Kept, Undoing};
use crate::{App, Noted, Result, base_name, refuse};
use data::StorageLocation;
use data::Time;
use data::change::{self, Change};
use serde::{Deserialize, Serialize};
use std::collections::HashMap;
use std::path::{Path, PathBuf};
use std::sync::atomic::Ordering::Relaxed;
use store::{BIN, Drive, Fail};

/// In a storage.
const FILE: &str = "@file";
/// Covers and the like, in the folder of the program.
const LOCAL: &str = "@local";
/// It changed name.
const MOVE: &str = "@move";

/// A file that went to the bin, or that changed name.
#[derive(Clone, Debug, Default, Deserialize, Serialize)]
#[serde(default)]
pub(crate) struct Binned {
    #[serde(skip_serializing_if = "is_zero")]
    pub storage: i64,
    pub path: String,
    pub bin: String,
    pub size: i64,
    /// Another file took its place.
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    pub swap: bool,
}

fn is_zero(n: &i64) -> bool {
    *n == 0
}

/// A new place in the bin.
fn place(c: &Change, p: &str) -> String {
    format!("{}/{}/{}", c.id, c.files.fetch_add(1, Relaxed) + 1, base_name(p))
}

/// The folder of something, one level up.
fn up(p: &str) -> &str {
    p.rsplit_once('/').map_or("", |x| x.0)
}

async fn weigh(d: &Drive, dir: &str) -> i64 {
    let mut n = 0;
    for i in d.list(dir).await.unwrap_or_default() {
        n += if i.dir { Box::pin(weigh(d, &i.path)).await } else { i.size };
    }
    n
}

impl App {
    async fn note_file(&self, c: &Change, kind: &str, b: Binned) {
        let sql = "INSERT INTO openregia_undo (change, tbl, old) VALUES ($1, $2, $3::jsonb)";
        self.db.run(sql, &[&c.id, &kind, &serde_json::to_value(&b).unwrap_or_default()]).await.noted("the bin lost track of a file");
        c.wrote.store(true, Relaxed);
    }

    /// Deletes a file of a storage, or a folder. Inside a change it goes to the bin.
    pub async fn discard(&self, storage: i64, d: &Drive, p: &str) -> Result<()> {
        self.bin(storage, d, p, false).await.map(drop)
    }

    /// Also tells where it went, when it is in the bin.
    async fn bin(&self, storage: i64, d: &Drive, p: &str, swap: bool) -> Result<Option<String>> {
        let c = change::now().filter(|_| self.settings().bin_days > 0);
        let Some((c, i)) = c.zip(d.stat(p).await.ok()) else {
            d.delete(p).await?;
            return Ok(None);
        };
        let size = if i.dir { weigh(d, p).await } else { i.size };
        let b = Binned { storage, path: store::clean(p), bin: format!("{BIN}/{}", place(&c, p)), size, swap };
        if let Err(e) = d.rename(p, &b.bin).await {
            tracing::warn!(err = %e, "a file cannot go to the bin: it is deleted");
            d.delete(p).await?;
            return Ok(None);
        }
        let bin = b.bin.clone();
        self.note_file(&c, FILE, b).await;
        Ok(Some(bin))
    }

    /// Puts another sound in the file of a track, which stays the same one wherever it is. The old file goes to the bin.
    pub(crate) async fn overwrite(&self, storage: i64, p: &str, tmp: &Path) -> Result<()> {
        let d = self.driver(storage).await?;
        let size = tokio::fs::metadata(tmp).await?.len() as i64;
        // A scan that looked between the two would take the track away.
        let motion = self.motion.of(storage);
        let mut moves = motion.lock().await;
        *moves += 1;
        let next = format!("{}/.openregia-{}{}", up(p), crate::token(6), crate::ext(p));
        let next = next.trim_start_matches('/');
        if let Err(e) = d.put(next, tmp).await {
            let _ = d.delete(next).await;
            return Err(e.into());
        }
        let (mut grown, mut bin) = (size, None);
        if let Ok(was) = d.stat(p).await {
            bin = match self.bin(storage, &d, p, true).await {
                Ok(b) => b,
                Err(e) => {
                    let _ = d.delete(next).await;
                    return Err(e);
                }
            };
            grown -= was.size;
        }
        if let Err(e) = d.rename(next, p).await {
            let _ = d.delete(next).await;
            if let Some(b) = bin {
                let _ = d.rename(&b, p).await;
            }
            return Err(e.into());
        }
        self.db.run("UPDATE storage_locations SET used_bytes = GREATEST(used_bytes + $2, 0) WHERE id = $1", &[&storage, &grown]).await?;
        Ok(())
    }

    /// Discards a file that no row knows any more.
    pub(crate) async fn drop_file(&self, storage: i64, p: &str) -> Result<()> {
        self.discard(storage, &self.driver(storage).await?, p).await
    }

    /// Does the same with what belongs to the program: covers, introductions, whole folders.
    pub async fn discard_local(&self, p: &Path) {
        let Ok(i) = tokio::fs::metadata(p).await else { return };
        if let Some(c) = change::now().filter(|_| self.settings().bin_days > 0) {
            let bin = self.path("bin").join(place(&c, &p.to_string_lossy()));
            let moved = async {
                tokio::fs::create_dir_all(bin.parent().unwrap_or(Path::new("/"))).await?;
                tokio::fs::rename(p, &bin).await
            };
            if moved.await.is_ok() {
                let b = Binned { path: p.to_string_lossy().into(), bin: bin.to_string_lossy().into(), size: i.len() as i64, ..Default::default() };
                return self.note_file(&c, LOCAL, b).await;
            }
        }
        let _ = if i.is_dir() { tokio::fs::remove_dir_all(p).await } else { tokio::fs::remove_file(p).await };
    }

    /// Remembers that something changed name.
    pub(crate) async fn moved_file(&self, storage: i64, from: &str, to: &str) {
        if let Some(c) = change::now() {
            self.note_file(&c, MOVE, Binned { storage, path: from.into(), bin: to.into(), ..Default::default() }).await;
        }
    }

    /// Takes the files of a change back to their places. Those that were added since go to the bin in their turn.
    pub(crate) async fn files_back(&self, u: &mut Undoing<'_>, rows: &[Kept]) -> Result<()> {
        for r in rows.iter().filter(|r| r.table.starts_with('@')) {
            let Some(b) = r.file() else { continue };
            if r.table == LOCAL {
                let (bin, path) = (PathBuf::from(&b.bin), PathBuf::from(&b.path));
                if !bin.exists() {
                    continue; // a cover: the rest counts more
                }
                self.discard_local(&path).await; // the one that took its place
                let _ = tokio::fs::create_dir_all(path.parent().unwrap_or(Path::new("/"))).await;
                tokio::fs::rename(&bin, &path).await?;
                u.moved.push((true, b));
                continue;
            }
            let d = self.driver(b.storage).await?;
            if d.stat(&b.bin).await.is_err() {
                refuse!("name_is_no_longer_in_the_bin", "name" = base_name(&b.path));
            }
            if crate::media::has(&d, &b.path).await? {
                if !b.swap {
                    refuse!("name_has_taken_its_place", "name" = base_name(&b.path));
                }
                if let Some(bin) = self.bin(b.storage, &d, &b.path, true).await? {
                    u.moved.push((false, Binned { bin: b.path.clone(), path: bin, ..b.clone() }));
                }
            }
            d.rename(&b.bin, &b.path).await?;
            u.storages.insert(b.storage);
            if b.swap {
                u.reread.push((b.storage, b.path.clone())); // it is not as long, or as loud, as the one that was there
            }
            if r.table == MOVE {
                self.moved_file(b.storage, &b.bin, &b.path).await;
            }
            u.moved.push((false, b));
        }
        Ok(())
    }

    /// How much the bin of every storage weighs. Storage 0 is the folder of the program.
    pub async fn bin_size(&self) -> Result<HashMap<i64, i64>> {
        let sql = "SELECT coalesce((old->>'storage')::bigint, 0), sum((old->>'size')::bigint)::bigint FROM openregia_undo WHERE tbl IN ('@file', '@local') GROUP BY 1";
        Ok(self.db.rows(sql, &[]).await?.iter().map(|r| (r.get(0), r.get(1))).collect())
    }

    /// Deletes for good what went to the bin before a moment: of one storage, or of all of them with 0.
    pub async fn empty_bin(&self, storage: i64, before: Time) -> Result<usize> {
        let sql = "SELECT id, tbl, old, new FROM openregia_undo WHERE tbl IN ('@file', '@local') AND change < $1 AND ($2::bigint = 0 OR (old->>'storage')::bigint = $2) ORDER BY id";
        let mut n = 0;
        for r in self.db.rows(sql, &[&before.micros(), &storage]).await? {
            let r = Kept::read(&r)?;
            let Some(b) = r.file() else { continue };
            if r.table == LOCAL {
                let _ = tokio::fs::remove_dir_all(up(&b.bin)).await;
                let _ = tokio::fs::remove_dir(up(up(&b.bin))).await; // only when it is empty
            } else {
                let gone = match self.driver(b.storage).await {
                    Ok(d) => matches!(d.delete(up(&b.bin)).await, Ok(()) | Err(Fail::Missing)),
                    Err(_) => false,
                };
                if !gone && self.db.get::<StorageLocation>(b.storage).await?.is_some() {
                    continue; // it does not answer: another day
                }
            }
            // Without its files a change cannot be put back.
            let sql = "DELETE FROM openregia_undo WHERE change = (SELECT change FROM openregia_undo WHERE id = $1) AND (tbl NOT LIKE '@%' OR id = $1)";
            self.db.run(sql, &[&r.id]).await?;
            n += 1;
        }
        Ok(n)
    }

    /// Empties it of what is old, and of everything when the disk is about to be full.
    pub(crate) async fn tend_bin(&self) -> Result<()> {
        let (days, now) = (self.settings().bin_days, Time::now());
        self.empty_bin(0, now.days(-days)).await?;
        if now.at(&jiff::tz::TimeZone::system()).hour() == 4 {
            // What nobody remembers any more, after going back to a backup.
            for id in self.db.list::<i64>("SELECT id FROM storage_locations WHERE type <> 'backup' ORDER BY id", &[]).await? {
                let Ok(d) = self.driver(id).await else { continue };
                for i in d.list(BIN).await.unwrap_or_default() {
                    if base_name(&i.path).parse::<i64>().is_ok_and(|n| n < now.days(-days.max(DAYS)).micros()) {
                        d.delete(&i.path).await.noted("something old in the bin");
                    }
                }
            }
        }
        let Some((free, total, _)) = crate::machine::disk(&self.cfg.data) else { return Ok(()) };
        if free < (total / 20).min(5 << 30) {
            let n = self.empty_bin(0, now).await?;
            if n > 0 {
                tracing::warn!(files = n, "the disk is almost full: the bin was emptied");
            }
        }
        Ok(())
    }
}

impl Undoing<'_> {
    /// Something went wrong: the files return to where they were found.
    pub(crate) async fn files_again(&mut self, app: &App) {
        for (local, b) in std::mem::take(&mut self.moved).into_iter().rev() {
            if local {
                let _ = tokio::fs::create_dir_all(up(&b.bin)).await;
                let _ = tokio::fs::rename(&b.path, &b.bin).await;
            } else if let Ok(d) = app.driver(b.storage).await {
                d.rename(&b.path, &b.bin).await.noted("a file stays out of the bin");
            }
        }
    }
}
