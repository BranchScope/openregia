//! What a station may take. The container has no privileges, so these are the limits that any program can give itself.

use rustix::process::{Resource, Rlimit, setrlimit};

/// Makes the thread that calls it less important than the engine. From 1 to 19: the higher, the more it steps aside.
pub fn background(n: i32) {
    // Linux keeps this for each thread, whatever the name says.
    let _ = rustix::process::setpriority_process(Some(rustix::thread::gettid()), n);
}

/// Sets the limits of the whole process: memory (MB) and open files.
pub fn process(memory: u64, files: u64) {
    let both = |n| Rlimit { current: Some(n), maximum: Some(n) };
    if memory > 0 {
        let _ = setrlimit(Resource::Data, both(memory << 20));
    }
    let most = rustix::process::getrlimit(Resource::Nofile).maximum.unwrap_or(files);
    let _ = setrlimit(Resource::Nofile, Rlimit { current: Some(files.min(most)), maximum: Some(most) });
}
