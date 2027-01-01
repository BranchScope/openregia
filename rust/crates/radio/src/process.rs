//! The process of a station, seen from here.

use crate::{Config, Result, other};
use serde::de::DeserializeOwned;
use std::collections::HashMap;
use std::fs::{File, OpenOptions};
use std::os::fd::OwnedFd;
use std::os::unix::net::UnixStream;
use std::os::unix::process::CommandExt;
use std::path::Path;
use std::process::{Command, Stdio};
use std::sync::atomic::{AtomicU32, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;
use tokio::sync::{mpsc, oneshot};
use wire::{Kind, Letter, News, Order, Outbox, Question};

/// How long an answer may take. Whoever waits for a piece of the automatic quality is given more.
const PATIENCE: Duration = Duration::from_secs(5);
const WAIT_PIECE: Duration = Duration::from_secs(20);
/// Minutes of sound, before an update.
const WAIT_SOUND: Duration = Duration::from_secs(75);
/// What a station writes, before the file begins again.
const LOG: u64 = 8 << 20;
pub const LOG_NAME: &str = "station.log";

pub struct Process {
    out: Outbox,
    /// Its number, for who looks at how much it takes.
    id: Option<rustix::process::Pid>,
    waiting: Mutex<Option<HashMap<u32, oneshot::Sender<Letter>>>>, // None: it is gone
    last: AtomicU32,
}

impl Process {
    /// Speaks with the process of a station, if there is one in this folder.
    pub fn find(folder: &Path) -> Result<(Arc<Process>, mpsc::UnboundedReceiver<News>)> {
        let socket = UnixStream::connect(folder.join(station::SOCKET))?;
        let id = rustix::net::sockopt::socket_peercred(&socket).ok().map(|c| c.pid);
        let (out, mut inbox) = wire::link(socket)?;
        let me = Arc::new(Process { out, id, waiting: Mutex::new(Some(HashMap::new())), last: AtomicU32::new(0) });
        let (tx, rx) = mpsc::unbounded_channel();
        let it = me.clone();
        std::thread::Builder::new().name("station".into()).stack_size(256 << 10).spawn(move || {
            while let Ok(Some(l)) = inbox.next() {
                match l.kind {
                    Kind::Answer => {
                        if let Some(to) = it.waiting.lock().unwrap().as_mut().and_then(|w| w.remove(&l.id)) {
                            let _ = to.send(l);
                        }
                    }
                    _ => match l.read::<News>() {
                        Ok(n) => {
                            if tx.send(n).is_err() {
                                break;
                            }
                        }
                        Err(e) => tracing::error!(err = %e, "a station says something that is not understood"),
                    },
                }
            }
            *it.waiting.lock().unwrap() = None;
            it.out.close();
        })?;
        Ok((me, rx))
    }

    /// Starts one. It has a group of its own: what ends this process does not end the sound.
    pub fn start(cfg: &Config, folder: &Path) -> Result<std::process::Child> {
        std::fs::create_dir_all(folder)?;
        let _ = std::fs::remove_file(folder.join(station::SOCKET));
        let log = log_file(folder)?;
        let (program, args) = cfg.station.split_first().ok_or_else(|| other("no program for the stations"))?;
        Ok(Command::new(program)
            .args(args)
            .arg(folder)
            .arg(cfg.station_memory.to_string())
            .current_dir(folder)
            .stdin(Stdio::null())
            .stdout(log.try_clone()?)
            .stderr(log)
            .process_group(0)
            .spawn()?)
    }

    pub(crate) fn number(&self) -> Option<u32> {
        self.id.map(|i| i.as_raw_nonzero().get() as u32)
    }

    /// The memory that it holds, in MB. `asked`: what it has asked for, which is what a limit looks at: always a bit more.
    pub fn memory(&self, asked: bool) -> i64 {
        let Some(id) = self.id else { return 0 };
        let all = std::fs::read_to_string(format!("/proc/{}/status", id.as_raw_nonzero())).unwrap_or_default();
        let which = if asked { "VmData:" } else { "VmRSS:" };
        let kb = all.lines().find_map(|l| l.strip_prefix(which)?.split_whitespace().next()?.parse::<i64>().ok());
        kb.unwrap_or(0) / 1024
    }

    pub fn order(&self, o: &Order) -> bool {
        self.out.note(o)
    }

    /// With an open connection, and bytes that go with it.
    pub fn give(&self, o: &Order, bytes: Vec<u8>, socket: impl Into<OwnedFd>) -> bool {
        self.out.send(Kind::Note, 0, o, bytes, vec![socket.into()])
    }

    pub async fn ask<T: DeserializeOwned>(&self, q: &Question) -> Option<(T, Vec<u8>)> {
        let id = self.last.fetch_add(1, Ordering::Relaxed);
        let (tx, rx) = oneshot::channel();
        self.waiting.lock().unwrap().as_mut()?.insert(id, tx);
        let most = match q {
            Question::File { .. } | Question::Cut(_) => WAIT_PIECE,
            Question::Ahead(_) => WAIT_SOUND,
            _ => PATIENCE,
        };
        let said = if self.out.send(Kind::Question, id, q, vec![], vec![]) { tokio::time::timeout(most, rx).await.ok().and_then(|r| r.ok()) } else { None };
        if said.is_none()
            && let Some(w) = self.waiting.lock().unwrap().as_mut()
        {
            w.remove(&id);
        }
        let l = said?;
        Some((l.read().ok()?, l.bytes))
    }

    pub fn close(&self) {
        self.out.close();
    }
}

/// Where a station writes what happens to it.
fn log_file(folder: &Path) -> std::io::Result<File> {
    OpenOptions::new().create(true).append(true).open(folder.join(LOG_NAME))
}

/// Adds a line to it.
pub fn write_log(folder: &Path, line: &str) {
    use std::io::Write;
    if let Ok(mut f) = log_file(folder) {
        let _ = writeln!(f, "{} {line}", jiff::ZonedDateTime::now().strftime("%Y/%m/%d %H:%M:%S"));
    }
}

/// When it gets long it starts again, and the one of before is kept. The process goes on writing in the same file.
pub fn trim_log(folder: &Path) {
    let p = folder.join(LOG_NAME);
    if std::fs::metadata(&p).is_ok_and(|m| m.len() > LOG) && std::fs::copy(&p, folder.join(format!("{LOG_NAME}.1"))).is_ok() {
        let _ = OpenOptions::new().write(true).open(&p).and_then(|f| f.set_len(0));
    }
}

/// Asks a station that may be playing already whether it is on air, and who is there. It leaves it alone right after.
pub async fn peek(folder: &Path) -> Option<(bool, Vec<i64>)> {
    let (p, mut news) = Process::find(folder).ok()?;
    let said = tokio::time::timeout(PATIENCE, news.recv()).await.ok().flatten();
    p.close();
    match said {
        Some(News::Hello { on, present, .. }) => Some((on, present.iter().map(|l| l.record).filter(|r| *r != 0).collect())),
        _ => None,
    }
}
