//! What a station may take. The container has no privileges, so these are the limits that any program can give itself.

use rustix::process::{Resource, Rlimit, setrlimit};
use rustix::thread::{CpuSet, sched_getaffinity, sched_setaffinity};

/// Makes the thread that calls it less important than the engine. From 1 to 19: the higher, the more it steps aside.
pub fn background(n: i32) {
    // Linux keeps this for each thread, whatever the name says.
    let _ = rustix::process::setpriority_process(Some(rustix::thread::gettid()), n);
}

/// A file that becomes longer than the system lets it is a write that fails, as with a full disk, and not the end of the program. The
/// programs that it starts do the same.
pub fn long_files() {
    // SAFETY: nothing runs when the signal arrives: it is ignored.
    unsafe { libc::signal(libc::SIGXFSZ, libc::SIG_IGN) };
}

/// Sets the limits of the whole process: memory (MB) and open files. They can be changed later, up to these.
pub fn process(memory: u64, files: u64) {
    let both = |n| Rlimit { current: Some(n), maximum: Some(n) };
    if memory > 0 {
        let _ = setrlimit(Resource::Data, both(memory << 20));
    }
    let most = rustix::process::getrlimit(Resource::Nofile).maximum.unwrap_or(files);
    let _ = setrlimit(Resource::Nofile, Rlimit { current: Some(files.min(most)), maximum: Some(most) });
}

/// Another limit of memory (MB), never beyond the one that the process was born with. 0: that one.
pub fn memory(mb: u64) {
    let most = rustix::process::getrlimit(Resource::Data).maximum;
    let want = if mb == 0 { most } else { Some(most.map_or(mb << 20, |m| m.min(mb << 20))) };
    let _ = setrlimit(Resource::Data, Rlimit { current: want, maximum: most });
}

/// Some processors of this computer.
#[derive(Clone, PartialEq)]
pub struct Cores(CpuSet);

fn allowed() -> Option<CpuSet> {
    static ALL: std::sync::OnceLock<Option<CpuSet>> = std::sync::OnceLock::new();
    *ALL.get_or_init(|| sched_getaffinity(None).ok()) // as they were at the beginning, before anybody took some away
}

impl Cores {
    /// So many of them, beginning from another place for each `who`. None: all of them, because nobody asked for less or there are no more.
    pub fn some(n: usize, who: usize) -> Option<Cores> {
        let all = allowed()?;
        let mine: Vec<usize> = (0..CpuSet::MAX_CPU).filter(|i| all.is_set(*i)).collect();
        if n == 0 || n >= mine.len() {
            return None;
        }
        let mut s = CpuSet::new();
        (0..n).for_each(|i| s.set(mine[(who * n + i) % mine.len()]));
        Some(Cores(s))
    }

    pub fn count(&self) -> u32 {
        self.0.count()
    }
}

/// Runs something on some processors only, with every thread and every program that it starts.
pub fn within<R>(c: Option<&Cores>, f: impl FnOnce() -> R) -> R {
    let (Some(c), Ok(was)) = (c, sched_getaffinity(None)) else { return f() };
    let _ = sched_setaffinity(None, &c.0);
    let r = f();
    let _ = sched_setaffinity(None, &was);
    r
}

/// Moves the whole process to some processors. None: all of them again.
pub fn stay(c: Option<&Cores>) {
    let Some(set) = c.map(|c| c.0).or_else(allowed) else { return };
    // The threads that start later do as the one that starts them.
    for t in std::fs::read_dir("/proc/self/task").into_iter().flatten().flatten() {
        let id = t.file_name().to_str().and_then(|n| n.parse().ok()).and_then(rustix::process::Pid::from_raw);
        if id.is_some() {
            let _ = sched_setaffinity(id, &set);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_fence_around_the_processors() {
        let all = allowed().unwrap().count() as usize;
        assert!(Cores::some(0, 1).is_none() && Cores::some(all, 1).is_none() && Cores::some(all + 9, 1).is_none());
        if all < 3 {
            return;
        }
        let (a, b) = (Cores::some(1, 0).unwrap(), Cores::some(1, 1).unwrap());
        assert!(a.count() == 1 && a != b, "one each, and not the same");
        let inside = within(Some(&a), || std::thread::spawn(|| sched_getaffinity(None).unwrap()).join().unwrap());
        assert!(inside == a.0 && sched_getaffinity(None).unwrap().count() as usize == all, "what starts inside stays inside, and we are out again");
        let (tell, wait) = std::sync::mpsc::channel::<()>();
        let t = std::thread::spawn(move || {
            let _ = wait.recv();
            sched_getaffinity(None).unwrap()
        });
        stay(Some(&b));
        drop(tell);
        assert!(t.join().unwrap() == b.0, "who was already running moves too");
        stay(None);
        assert_eq!(sched_getaffinity(None).unwrap().count() as usize, all);
    }
}
