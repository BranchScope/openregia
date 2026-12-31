//! The programs that read and make videos. They give way to the sound of the stations.

use std::io::Read;
use std::path::PathBuf;
use std::process::{Child, Command, ExitStatus, Stdio};
use std::sync::atomic::{AtomicBool, Ordering::Relaxed};
use std::sync::{Arc, Mutex, OnceLock};

/// Where ffmpeg is, when it is not among the programs of the system.
pub static FFMPEG: OnceLock<PathBuf> = OnceLock::new();

/// ffmpeg, ready to be told what to do. The higher `by` is, the more it gives way. It ends together with the thread that starts it.
pub fn ffmpeg(by: i32) -> Command {
    let mut c = Command::new(FFMPEG.get().map_or("ffmpeg".as_ref(), |p| p.as_os_str()));
    gentle(&mut c, by);
    c
}

#[cfg(unix)]
/// Makes a program give way to the others, and end together with the thread that starts it.
pub fn gentle(c: &mut Command, by: i32) {
    use std::os::unix::process::CommandExt;
    // SAFETY: both may be called between fork and exec: they do not take memory.
    unsafe {
        c.pre_exec(move || {
            #[cfg(target_os = "linux")]
            libc::prctl(libc::PR_SET_PDEATHSIG, libc::SIGKILL);
            libc::setpriority(libc::PRIO_PROCESS, 0, by);
            Ok(())
        });
    }
}

#[cfg(not(unix))]
pub fn gentle(_: &mut Command, _: i32) {}

/// The last things that some programs said.
#[derive(Clone, Default)]
pub struct Said(Arc<Mutex<Vec<u8>>>);

impl Said {
    fn add(&self, b: &[u8]) {
        let mut s = self.0.lock().unwrap();
        s.extend_from_slice(b);
        if s.len() > 1200 {
            let n = s.len() - 1200;
            s.drain(..n);
        }
    }

    pub fn text(&self) -> String {
        String::from_utf8_lossy(&self.0.lock().unwrap()).trim().into()
    }
}

/// Ends a program from anywhere, also before it has started.
#[derive(Clone, Default)]
pub struct Stop(Arc<Stopping>);

#[derive(Default)]
struct Stopping {
    over: AtomicBool,
    child: Mutex<Option<Child>>,
}

impl Stop {
    pub fn stop(&self) {
        self.0.over.store(true, Relaxed);
        if let Some(c) = self.0.child.lock().unwrap().as_mut() {
            let _ = c.kill();
        }
    }

    pub fn stopped(&self) -> bool {
        self.0.over.load(Relaxed)
    }

    /// Starts a program. Whoever starts it has to call `wait` once its output has ended.
    pub fn start(&self, c: &mut Command, said: &Said) -> std::io::Result<Pipes> {
        let mut mine = self.0.child.lock().unwrap();
        if self.stopped() {
            return Err(std::io::ErrorKind::Interrupted.into());
        }
        let mut child = c.stderr(Stdio::piped()).spawn()?;
        let mut errors = child.stderr.take().unwrap();
        let said = said.clone();
        std::thread::Builder::new().name("said".into()).stack_size(64 << 10).spawn(move || {
            let mut b = [0; 1024];
            while let Ok(n @ 1..) = errors.read(&mut b) {
                said.add(&b[..n]);
            }
        })?;
        let pipes = Pipes { input: child.stdin.take(), output: child.stdout.take() };
        *mine = Some(child);
        Ok(pipes)
    }

    /// Stops the program, and waits until it is gone.
    pub fn end(&self) -> std::io::Result<ExitStatus> {
        self.stop();
        self.wait()
    }

    /// Waits for the end. The program can no longer be stopped: its output must have ended already.
    pub fn wait(&self) -> std::io::Result<ExitStatus> {
        let child = self.0.child.lock().unwrap().take();
        child.ok_or(std::io::ErrorKind::NotFound)?.wait()
    }
}

pub struct Pipes {
    pub input: Option<std::process::ChildStdin>,
    pub output: Option<std::process::ChildStdout>,
}

/// Makes a pipe as big as the system allows, so that a picture goes through in a couple of steps instead of twenty.
#[cfg(target_os = "linux")]
pub fn roomy(p: &impl std::os::fd::AsRawFd) {
    // SAFETY: the pipe is open.
    unsafe { libc::fcntl(p.as_raw_fd(), libc::F_SETPIPE_SZ, 1 << 20) };
}

#[cfg(not(target_os = "linux"))]
pub fn roomy<T>(_: &T) {}

/// A thread with a name. A mistake in the video must not stop anything else: it is told, and that is all.
pub fn thread(name: &str, f: impl FnOnce() + Send + 'static) -> std::thread::JoinHandle<()> {
    std::thread::Builder::new().name(name.into()).spawn(f).expect("no threads left")
}
