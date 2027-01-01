//! What an address sent in the last minutes. It stays on the disk, so that whoever listens can go back.

use crate::mount::{Chunk, GRACE, Mount, REST, thread};
use std::collections::VecDeque;
use std::fs::File;
use std::io::Write;
use std::os::unix::fs::FileExt;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Condvar, Mutex};
use std::time::{Duration, Instant};

/// A second or so of sound, inside one of the files.
#[derive(Clone)]
pub struct Part {
    /// In milliseconds.
    pub from: i64,
    pub till: i64,
    pub title: String,
    file: Arc<PathBuf>,
    at: u64,
    size: usize,
}

pub struct Past {
    pub want: wire::Past,
    list: Mutex<List>,
    more: Condvar,
    stop: AtomicBool,
}

#[derive(Default)]
struct List {
    parts: VecDeque<Part>,
    first: u64, // the number of the first of them, counting from the beginning
}

#[derive(serde::Serialize, serde::Deserialize)]
struct Kept {
    from: i64,
    till: i64,
    title: String,
    file: PathBuf,
    at: u64,
    size: usize,
}

const INDEX: &str = "parts.json";

impl List {
    fn load(want: &wire::Past) -> Option<List> {
        let path = Path::new(&want.folder).join(INDEX);
        let all: Vec<Kept> = serde_json::from_slice(&std::fs::read(&path).ok()?).ok()?;
        let _ = std::fs::remove_file(path);
        let oldest = base::Time::now().millis() - (want.seconds * 1000.0) as i64;
        let mut file = Arc::new(PathBuf::new());
        let mut parts = VecDeque::new();
        for k in all.into_iter().filter(|k| k.till > oldest) {
            if *file != k.file {
                file = Arc::new(k.file);
            }
            parts.push_back(Part { from: k.from, till: k.till, title: k.title, file: file.clone(), at: k.at, size: k.size });
        }
        (!parts.is_empty()).then_some(List { parts, first: 0 })
    }
}

const PART: i64 = 1000;
const FILE: Duration = Duration::from_secs(60);

impl Past {
    /// Starts to keep the last minutes. While it does, the address never sleeps.
    pub fn start(want: wire::Past, mount: Arc<Mount>) -> Result<Arc<Past>, String> {
        // What was kept before an update is still good. Anything else is of who knows when.
        let list = List::load(&want).unwrap_or_else(|| {
            let _ = std::fs::remove_dir_all(&want.folder);
            List::default()
        });
        std::fs::create_dir_all(&want.folder).map_err(|e| e.to_string())?;
        let p = Arc::new(Past { want, list: Mutex::new(list), more: Condvar::new(), stop: AtomicBool::new(false) });
        let me = p.clone();
        thread("past", 256, move || {
            crate::limits::background(5);
            mount.users.fetch_add(1, Ordering::Relaxed);
            let mut told: Option<Instant> = None;
            while !me.stop.load(Ordering::Relaxed) {
                if let Err(e) = me.record(&mount) {
                    // The disk may be full: what is there gets old all the same, and makes room.
                    me.expire(base::Time::now().millis());
                    if told.is_none_or(|t| t.elapsed() > Duration::from_secs(600)) {
                        told = Some(Instant::now());
                        tracing::warn!(mount = mount.name, err = %e, "the last minutes of a station cannot be kept");
                    }
                    std::thread::sleep(Duration::from_secs(1));
                }
            }
            mount.users.fetch_sub(1, Ordering::Relaxed);
            let _ = std::fs::remove_dir_all(&me.want.folder);
        });
        Ok(p)
    }

    pub fn close(&self) {
        self.stop.store(true, Ordering::Relaxed);
        self.more.notify_all();
    }

    pub fn closed(&self) -> bool {
        self.stop.load(Ordering::Relaxed)
    }

    /// The oldest moment one can go back to, in milliseconds.
    pub fn since(&self) -> Option<i64> {
        self.list.lock().unwrap().parts.front().map(|p| p.from)
    }

    fn record(&self, mount: &Arc<Mount>) -> std::io::Result<()> {
        let mut next = mount.wake(0.0).next;
        let mut file: Option<(File, Arc<PathBuf>, Instant, u64)> = None;
        let mut data: Vec<u8> = vec![];
        let (mut from, mut till, mut title) = (0, 0, String::new());
        let mut woken = Instant::now();
        let last = self.list.lock().unwrap().parts.back().map_or(0, |p| p.till);
        while !self.stop.load(Ordering::Relaxed) {
            if woken.elapsed() > REST / 2 {
                mount.wake(0.0);
                woken = Instant::now();
            }
            let (first, new) = mount.wait(next, Duration::from_secs(1));
            next = first + new.len() as u64;
            for c in new {
                let starts = c.at - (c.long * 1000.0) as i64;
                if c.at <= last {
                    continue; // people had it from the OpenRegia before this one
                }
                if !data.is_empty() && (starts - from >= PART || c.shown.text != title) {
                    if file.as_ref().is_none_or(|f| f.2.elapsed() > FILE) {
                        let path = Path::new(&self.want.folder).join(format!("{from}.part"));
                        file = Some((File::create(&path)?, Arc::new(path), Instant::now(), 0));
                    }
                    let (f, path, _, at) = file.as_mut().unwrap();
                    if let Err(e) = f.write_all(&data) {
                        if *at == 0 {
                            let _ = std::fs::remove_file(&**path); // nothing of it can be heard
                        }
                        return Err(e);
                    }
                    self.add(Part { from, till, title: title.clone(), file: path.clone(), at: *at, size: data.len() });
                    *at += data.len() as u64;
                    data.clear();
                }
                if data.is_empty() {
                    (from, title) = (starts, c.shown.text.clone());
                }
                till = c.at;
                data.extend_from_slice(&c.data);
            }
        }
        Ok(())
    }

    /// Writes down what there is, for who comes after an update.
    pub fn save(&self) {
        let l = self.list.lock().unwrap();
        let all: Vec<Kept> =
            l.parts.iter().map(|p| Kept { from: p.from, till: p.till, title: p.title.clone(), file: p.file.to_path_buf(), at: p.at, size: p.size }).collect();
        let path = Path::new(&self.want.folder).join(INDEX);
        if let Err(e) = serde_json::to_vec(&all).map_err(std::io::Error::from).and_then(|b| std::fs::write(path, b)) {
            tracing::warn!(err = %e, "who went back in time will hear the present");
        }
    }

    /// Adds what people heard while OpenRegia was being replaced, up to now. `began`: when that was, in milliseconds.
    pub fn fill(&self, reel: &porter::Reel, began: i64) {
        let last = self.list.lock().unwrap().parts.back().map_or(0, |p| p.till);
        let now = base::Time::now().millis();
        let path = Path::new(&self.want.folder).join("meanwhile.part");
        let Ok(mut f) = File::create(&path) else { return };
        let (path, mut at, mut from) = (Arc::new(path), 0, began);
        for p in &reel.pieces {
            let till = began + p.at / 1_000_000;
            if till > now {
                break;
            }
            if from >= last - 200 && f.write_all(&p.data).is_ok() {
                self.add(Part { from, till, title: p.title.clone(), file: path.clone(), at, size: p.data.len() });
                at += p.data.len() as u64;
            }
            from = till;
        }
    }

    fn add(&self, p: Part) {
        let till = p.till;
        self.list.lock().unwrap().parts.push_back(p);
        self.more.notify_all();
        self.expire(till);
    }

    /// Throws away what is too old at a certain moment, in milliseconds.
    fn expire(&self, now: i64) {
        let limit = now - (self.want.seconds * 1000.0) as i64 - FILE.as_millis() as i64 / 2; // a little more than promised: who is at the very beginning stays there
        let mut l = self.list.lock().unwrap();
        let mut old: Vec<Arc<PathBuf>> = vec![];
        while l.parts.front().is_some_and(|p| p.from < limit) {
            old.extend(l.parts.pop_front().map(|p| p.file));
            l.first += 1;
        }
        let kept = l.parts.front().map(|p| p.file.clone());
        drop(l);
        old.dedup();
        for f in old.iter().filter(|f| Some(*f) != kept.as_ref()) {
            let _ = std::fs::remove_file(&**f);
        }
    }

    /// The number of the part with a moment of the broadcast, or of the first after it.
    pub fn find(&self, at: i64) -> u64 {
        let l = self.list.lock().unwrap();
        l.first + l.parts.partition_point(|p| p.till < at) as u64
    }

    /// A part, waiting for it if it has not come yet. None: it is too old, or it does not come.
    pub fn get(&self, n: u64) -> Option<Part> {
        let l = self.list.lock().unwrap();
        let (l, _) = self.more.wait_timeout_while(l, GRACE, |l| n >= l.first + l.parts.len() as u64 && !self.closed()).unwrap();
        l.parts.get(n.checked_sub(l.first)? as usize).cloned()
    }
}

impl Part {
    pub fn read(&self) -> std::io::Result<Vec<u8>> {
        let mut b = vec![0; self.size];
        File::open(&*self.file)?.read_exact_at(&mut b, self.at)?;
        Ok(b)
    }
}

/// When its first sample was on air, in milliseconds.
pub fn began(c: &Chunk) -> i64 {
    c.at - (c.long * 1000.0) as i64
}
