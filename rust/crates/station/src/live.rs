//! Somebody goes live: their open connection is here, and nothing else stands between them and the listeners.

use crate::Station;
use crate::beginning::{Beginning, Skip};
use crate::mount::thread;
use base64::prelude::{BASE64_STANDARD, Engine as _};
use rustix::fd::OwnedFd;
use rustix::net::sockopt::{Timeout, set_socket_timeout};
use rustix::net::{Shutdown, shutdown};
use sound::Frame;
use sound::decode::{self, Decoder};
use sound::line::{Arrival, line, pump};
use std::fs::File;
use std::io::{ErrorKind, Read, Write};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::mpsc::{SyncSender, sync_channel};
use std::sync::{Arc, Mutex};
use std::thread::JoinHandle;
use std::time::{Duration, Instant};
use wire::{News, Show};

pub struct Live {
    pub show: Show,
    bytes: AtomicU64,
    sent_away: AtomicBool,
    silent: AtomicBool,
    /// Some sound has come out of it.
    heard: AtomicBool,
    socket: OwnedFd,
}

impl Live {
    pub fn end(&self) {
        self.sent_away.store(true, Ordering::Relaxed);
        let _ = shutdown(&self.socket, Shutdown::Both);
    }
}

/// Writes a show on the disk without making it wait: a disk may stop for a few seconds, and whoever is live must not notice.
struct Record {
    to: Option<SyncSender<Vec<u8>>>,
    work: Option<JoinHandle<()>>,
}

impl Record {
    fn start(mut f: File) -> std::io::Result<Record> {
        let (to, from) = sync_channel::<Vec<u8>>(2048);
        let work = std::thread::Builder::new().name("record".into()).stack_size(128 << 10).spawn(move || {
            for b in from {
                if let Err(e) = f.write_all(&b) {
                    tracing::error!(err = %e, "the recording stopped"); // the disk is full, perhaps: what was written until then is good
                    return;
                }
            }
        })?;
        Ok(Record { to: Some(to), work: Some(work) })
    }

    fn write(&self, b: &[u8]) {
        if let Some(to) = &self.to {
            let _ = to.send(b.to_vec()); // it may have given up
        }
    }
}

impl Drop for Record {
    /// Whoever asks for the file then finds it whole.
    fn drop(&mut self) {
        self.to = None;
        if let Some(w) = self.work.take() {
            let _ = w.join();
        }
    }
}

/// What comes from the DJ. Everything that is read is also kept, as it arrived.
struct Arriving {
    first: std::io::Cursor<Vec<u8>>,
    /// What comes first was there already, before the process of before died.
    again: bool,
    skip: Skip,
    left: std::io::Cursor<Vec<u8>>,
    beginning: Beginning,
    socket: File,
    record: Option<Record>,
    live: Arc<Live>,
    tell: crate::Tell,
    told: Instant,
    /// Since when nothing can be heard, and how much has come since.
    deaf: (Instant, usize, bool),
}

/// Something arrives and there is no sound in it: after this long it is said.
const DEAF: Duration = Duration::from_secs(15);
const SOMETHING: usize = 12 << 10;

impl Read for Arriving {
    fn read(&mut self, b: &mut [u8]) -> std::io::Result<usize> {
        if self.again {
            let n = self.first.read(b)?;
            if n > 0 {
                return Ok(n);
            }
            self.again = false;
        }
        loop {
            let n = self.left.read(b)?;
            if n > 0 {
                return Ok(n);
            }
            let n = self.arrive(b)?;
            match self.skip.pass(&b[..n]) {
                Some(l) if n > 0 => self.left = std::io::Cursor::new(l),
                _ => return Ok(n),
            }
        }
    }
}

impl Arriving {
    fn arrive(&mut self, b: &mut [u8]) -> std::io::Result<usize> {
        let mut n = self.first.read(b)?;
        while n == 0 {
            match self.socket.read(b) {
                Ok(0) => return Ok(0),
                Ok(k) => n = k,
                Err(e) if e.kind() == ErrorKind::Interrupted => {}
                Err(e) => {
                    self.live.silent.store(e.kind() == ErrorKind::WouldBlock, Ordering::Relaxed);
                    return Err(e);
                }
            }
        }
        let all = self.live.bytes.fetch_add(n as u64, Ordering::Relaxed) + n as u64;
        if self.told.elapsed().as_secs() >= 1 {
            self.told = Instant::now();
            self.tell.note(News::LiveBytes { id: self.live.show.id, bytes: all });
        }
        if let Some(r) = &self.record {
            r.write(&b[..n]);
        }
        if let Some(h) = self.beginning.see(&b[..n]) {
            self.tell.note(News::LiveHead { id: self.live.show.id, head: BASE64_STANDARD.encode(h) });
        }
        let (since, much, told) = &mut self.deaf;
        if self.live.heard.swap(false, Ordering::Relaxed) {
            if *told {
                self.tell.note(News::LiveDeaf { id: self.live.show.id, deaf: false });
            }
            (*since, *much, *told) = (Instant::now(), 0, false);
        }
        *much += n;
        if !*told && since.elapsed() > DEAF && *much > SOMETHING {
            *told = true;
            tracing::warn!(show = self.live.show.id, kind = self.live.show.kind, "nothing that can be heard comes from a live show");
            self.tell.note(News::LiveDeaf { id: self.live.show.id, deaf: true });
        }
        Ok(n)
    }
}

/// The decoder may give up: who reads after it goes on from there.
#[derive(Clone)]
struct Shared(Arc<Mutex<Arriving>>);

impl Read for Shared {
    fn read(&mut self, b: &mut [u8]) -> std::io::Result<usize> {
        self.0.lock().unwrap().read(b)
    }
}

/// Says when there is some sound.
struct Heard(Box<dyn Decoder>, Arc<Live>);

impl Decoder for Heard {
    fn more(&mut self, out: &mut Vec<Frame>) -> Result<bool, String> {
        let was = out.len();
        let more = self.0.more(out);
        if out.len() > was {
            self.1.heard.store(true, Ordering::Relaxed);
        }
        more
    }
}

/// Takes the connection of somebody who was let in, with what they already sent.
pub fn receive(st: &Arc<Station>, show: Show, socket: OwnedFd, first: Vec<u8>) -> std::io::Result<Arc<Live>> {
    let _ = rustix::io::ioctl_fionbio(&socket, false);
    set_socket_timeout(&socket, Timeout::Recv, Some(base::time::seconds(show.patience.max(1.0))))?;
    let record = if show.record.is_empty() {
        None
    } else {
        let file = if show.again.is_some() { File::options().append(true).create(true).open(&show.record) } else { File::create(&show.record) };
        file.and_then(Record::start).inspect_err(|e| tracing::error!(err = %e, "the show is not recorded")).ok()
    };
    let recorded = record.is_some();
    let live = Arc::new(Live {
        bytes: AtomicU64::new(show.again.unwrap_or_default()),
        sent_away: AtomicBool::new(false),
        silent: AtomicBool::new(false),
        heard: AtomicBool::new(false),
        socket: socket.try_clone()?,
        show,
    });
    let reserve = st.config().live_reserve.max(0.5);
    let (to, l) = line(reserve, reserve + 1.5);
    let (kind, again) = (&live.show.kind, live.show.again.is_some());
    let from = Shared(Arc::new(Mutex::new(Arriving {
        again,
        skip: Skip::new(kind, again),
        left: Default::default(),
        beginning: Beginning::of(kind, again),
        first: std::io::Cursor::new(first),
        socket: File::from(socket),
        record,
        live: live.clone(),
        tell: st.tell.clone(),
        told: Instant::now(),
        deaf: (Instant::now(), 0, false),
    })));
    let (st2, me) = (st.clone(), live.clone());
    thread("live", 512, move || {
        let _ = to.send(Arrival::Began);
        let mut rest = from.clone();
        let readable = loop {
            match decode::open_stream(from.clone(), &me.show.kind) {
                Ok(d) => {
                    base::guard::keep("live", || pump(&mut Heard(d, me.clone()), &to)); // and then they have left
                    break true;
                }
                Err(why) => tracing::info!(why, "a live show cannot be decoded"),
            }
            // They are still there: perhaps what comes next can be read. Meanwhile the overview says that nobody hears them.
            let mut some = [0; 4096];
            if me.sent_away.load(Ordering::Relaxed) || !matches!(rest.read(&mut some), Ok(n) if n > 0) {
                break false;
            }
        };
        drop((from, rest));
        let _ = to.send(Arrival::Ended);
        drop(to);
        let why = match () {
            () if me.sent_away.load(Ordering::Relaxed) => "sent",
            () if me.silent.load(Ordering::Relaxed) => "silent",
            () if !readable && me.bytes.load(Ordering::Relaxed) > 0 => "unreadable",
            () => "disconnected",
        };
        me.end();
        st2.live_over(&me);
        st2.tell.note(News::LiveOver { id: me.show.id, bytes: me.bytes.load(Ordering::Relaxed), why: why.into(), recorded });
    });
    st.play(move |e| e.set_live(Some(l)));
    Ok(live)
}

pub type Current = Mutex<Option<Arc<Live>>>;

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_recording_does_not_wait() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("rec.mp3");
        let r = Record::start(File::create(&path).unwrap()).unwrap();
        (0..5000).for_each(|_| r.write(b"12345678"));
        drop(r);
        assert_eq!(path.metadata().unwrap().len(), 40000);
        let r = Record::start(File::open(&path).unwrap()).unwrap(); // cannot be written
        (0..5000).for_each(|_| r.write(b"x"));
        drop(r);
        assert_eq!(path.metadata().unwrap().len(), 40000, "what was written until then is good");
    }
}
