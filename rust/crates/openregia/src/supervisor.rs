//! The first process: it opens the ports, starts the one that does everything, and starts it again if it ends. The stations have processes of
//! their own, which go on playing in the meantime.

use crate::{Result, doors};
use radio::Config;
use rustix::process::{Pid, Signal, WaitOptions, kill_process, set_child_subreaper, wait};
use signal_hook::consts::{SIGINT, SIGTERM, SIGUSR1};
use signal_hook::iterator::Signals;
use std::process::Command;
use std::sync::atomic::{AtomicBool, AtomicI32, Ordering};
use std::sync::{Arc, OnceLock};
use std::time::{Duration, Instant};

/// How the process that does everything says that it wants to begin again at once.
pub const AGAIN: i32 = 75;

pub fn run() -> Result {
    let cfg = Config::from_env();
    std::fs::create_dir_all(&cfg.data)?;
    let (_open, doors) = doors::open_all(&cfg)?;
    // The stations outlive whoever started them: here somebody waits for them.
    let _ = set_child_subreaper(Some(rustix::process::getpid()));
    let me = std::env::current_exe()?;
    let (child, ending) = (Arc::new(AtomicI32::new(0)), Arc::new(AtomicBool::new(false)));
    static WOKEN: OnceLock<std::thread::Thread> = OnceLock::new();
    let _ = WOKEN.set(std::thread::current());
    let mut signals = Signals::new([SIGINT, SIGTERM, SIGUSR1])?;
    {
        let (child, ending) = (child.clone(), ending.clone());
        std::thread::Builder::new().stack_size(64 << 10).spawn(move || {
            for s in signals.forever() {
                let to = if s == SIGUSR1 {
                    Signal::USR1 // only that one begins again
                } else {
                    ending.store(true, Ordering::SeqCst);
                    Signal::TERM
                };
                if let Some(p) = Pid::from_raw(child.load(Ordering::SeqCst)) {
                    let _ = kill_process(p, to);
                }
                if let Some(t) = WOKEN.get() {
                    t.unpark();
                }
            }
        })?;
    }
    let mut pause = Duration::ZERO;
    loop {
        let since = Instant::now();
        // The number of the process is written down below: std would wait for it, but here one waits for all of them.
        let id = Command::new(&me).arg("control").env(doors.0, &doors.1).spawn()?.id() as i32;
        child.store(id, Ordering::SeqCst);
        if ending.load(Ordering::SeqCst)
            && let Some(p) = Pid::from_raw(id)
        {
            let _ = kill_process(p, Signal::TERM); // the order came while it was starting
        }
        let status = loop {
            match wait(WaitOptions::empty()) {
                Ok(Some((p, s))) if p.as_raw_nonzero().get() == id => break s,
                Ok(_) | Err(rustix::io::Errno::INTR) => {}
                Err(e) => return Err(e.into()),
            }
        };
        child.store(0, Ordering::SeqCst);
        if ending.load(Ordering::SeqCst) {
            return Ok(());
        }
        if status.exit_status() == Some(AGAIN) {
            pause = Duration::ZERO;
            continue;
        }
        eprintln!("The control process has ended ({status:?}): it starts again. The stations go on.");
        // If it lasted, one second is enough. If it cannot even start, less and less often.
        pause = if since.elapsed() > Duration::from_secs(60) { Duration::from_secs(1) } else { (pause * 2).clamp(Duration::from_secs(1), Duration::from_secs(10)) };
        let until = Instant::now() + pause;
        while Instant::now() < until && !ending.load(Ordering::SeqCst) {
            std::thread::park_timeout(until - Instant::now());
        }
        if ending.load(Ordering::SeqCst) {
            // Nobody is there to tell the stations: they are ended one by one.
            crate::serve::end_stations(&cfg);
            return Ok(());
        }
    }
}
