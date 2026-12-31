//! The pieces of the video change every second, and are gone within a minute. They stay in memory, as long as there is room: the disk of a
//! rented server may stop for a few seconds, and whoever is writing on it waits. The ones of the sound never leave the memory of the station.

use std::collections::HashMap;
use std::hash::{DefaultHasher, Hash, Hasher};
use std::os::unix::fs::DirBuilderExt;
use std::path::{Path, PathBuf};
use std::sync::Mutex;

const ROOT: &str = "/dev/shm";

#[derive(Default)]
pub(crate) struct Quick {
    /// None: everything stays on the disk.
    dir: Option<PathBuf>,
    room: u64,
    /// Bytes set aside for a folder, by its name on the disk.
    taken: Mutex<HashMap<PathBuf, u64>>,
}

impl Quick {
    /// Looks at how much room there is, and forgets what was there before.
    pub(crate) fn open(data: &Path) -> Quick {
        Quick::within(Path::new(ROOT), data, crate::machine::memory().get("MemTotal").copied().unwrap_or(0))
    }

    fn within(root: &Path, data: &Path, memory: u64) -> Quick {
        const TMPFS: i64 = 0x0102_1994;
        let Some(fs) = rustix::fs::statfs(root).ok().filter(|s| s.f_type as i64 == TMPFS) else { return Quick::default() };
        let mut h = DefaultHasher::new();
        data.hash(&mut h);
        let dir = root.join(format!("openregia-{:x}", h.finish() as u32));
        let _ = std::fs::remove_dir_all(&dir);
        if std::fs::DirBuilder::new().recursive(true).mode(0o700).create(&dir).is_err() {
            return Quick::default();
        }
        let room = fs.f_blocks as u64 * fs.f_bsize as u64 / 5 * 4;
        Quick { dir: Some(dir), room: if memory > 0 { room.min(memory / 8) } else { room }, taken: Mutex::default() }
    }

    fn spot(&self, taken: &HashMap<PathBuf, u64>, disk: &Path) -> PathBuf {
        match &self.dir {
            Some(d) if taken.contains_key(disk) => d.join(disk.to_string_lossy().trim_matches('/').replace('/', "-")),
            _ => disk.into(),
        }
    }

    /// Where a folder is now. `disk` is where it would be without memory.
    pub(crate) fn at(&self, disk: &Path) -> PathBuf {
        self.spot(&self.taken.lock().unwrap(), disk)
    }

    /// Asks for room for a folder, and tells where it goes. A folder that is already in memory stays there, if it still fits.
    pub(crate) fn take(&self, disk: &Path, need: u64) -> PathBuf {
        let mut t = self.taken.lock().unwrap();
        let was = t.get(disk).copied().unwrap_or(0);
        if need == was {
            return self.spot(&t, disk);
        }
        let left = (self.room + was).saturating_sub(t.values().sum());
        let old = self.spot(&t, disk);
        t.remove(disk);
        if self.dir.is_some() && need > 0 && need <= left {
            t.insert(disk.into(), need);
        }
        let now = self.spot(&t, disk);
        if now != old {
            let _ = std::fs::remove_dir_all(old);
        }
        now
    }

    /// Gives back the room of everything under a folder.
    pub(crate) fn free(&self, disk: &Path) {
        let mut t = self.taken.lock().unwrap();
        for d in t.keys().filter(|d| d.starts_with(disk)).cloned().collect::<Vec<_>>() {
            let _ = std::fs::remove_dir_all(self.spot(&t, &d));
            t.remove(&d);
        }
    }
}

/// Reads a track before its time: when it plays, it does not need the disk any more.
pub(crate) fn read_ahead(file: String) {
    use std::io::Read;
    let Ok(f) = std::fs::File::open(file) else { return };
    let _ = std::io::copy(&mut f.take(64 << 20), &mut std::io::sink()); // most of a DJ set of an hour: the rest is read while it plays
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn room() {
        let t = tempfile::tempdir().unwrap();
        let off = Quick::default(); // not in memory: everything stays where it was
        assert_eq!(off.take(Path::new("/data/video"), 100), Path::new("/data/video"));

        let (mem, data) = (t.path().join("mem"), t.path().join("stations"));
        let q = Quick { dir: Some(mem.clone()), room: 1000, taken: Mutex::default() };
        let (video, calls) = (data.join("1/video"), data.join("1/calls"));
        let put = |dir: &Path| {
            std::fs::create_dir_all(dir).unwrap();
            std::fs::write(dir.join("piece"), "x").unwrap();
            dir.join("piece")
        };
        let a = q.take(&video, 600);
        assert!(a.parent() == Some(&mem) && q.at(&video) == a);
        let piece = put(&a);
        assert!(q.take(&video, 600) == a && piece.exists(), "asked again, it moves");
        assert_eq!(q.take(&calls, 500), calls, "there was no room for it");
        let on_disk = put(&calls);
        assert!(q.take(&video, 400) == a && piece.exists(), "smaller, it moves");
        let b = q.take(&calls, 500);
        assert!(b.parent() == Some(&mem) && b != a && !on_disk.exists(), "now there is room: {b:?}");
        assert!(q.take(&video, 501) == video && !piece.exists(), "too big, it goes back to the disk");
        assert_eq!(q.take(&calls, 0), calls, "nothing to keep, nothing in memory");
        q.take(&video, 10);
        q.take(&data.join("12/video"), 10);
        q.free(&data.join("1"));
        assert_eq!(q.taken.lock().unwrap().len(), 1, "station 1 is gone, 12 is not");
        assert_eq!(q.at(&video), video);
    }

    #[test]
    fn in_memory() {
        let t = tempfile::tempdir().unwrap();
        let q = Quick::open(t.path());
        let Some(dir) = q.dir.clone() else { return }; // no memory folder here
        assert!(q.room > 0);
        let d = q.take(Path::new("/data/video"), 1);
        std::fs::create_dir_all(&d).unwrap();
        std::fs::write(d.join("x"), "").unwrap();
        std::fs::remove_dir_all(dir).unwrap();
    }
}
