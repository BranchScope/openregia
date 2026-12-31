//! Somebody goes live: their open connection is here, and nothing else stands between them and the listeners.

use crate::Station;
use crate::mount::thread;
use rustix::fd::OwnedFd;
use rustix::net::sockopt::{Timeout, set_socket_timeout};
use rustix::net::{Shutdown, shutdown};
use sound::decode;
use sound::line::{Arrival, line, pump};
use std::fs::File;
use std::io::{ErrorKind, Read, Write};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Instant;
use wire::{News, Show};

pub struct Live {
    pub show: Show,
    bytes: AtomicU64,
    sent_away: AtomicBool,
    silent: AtomicBool,
    socket: OwnedFd,
}

impl Live {
    pub fn end(&self) {
        self.sent_away.store(true, Ordering::Relaxed);
        let _ = shutdown(&self.socket, Shutdown::Both);
    }
}

/// What comes from the DJ. Everything that is read is also kept, as it arrived.
struct Arriving {
    first: std::io::Cursor<Vec<u8>>,
    socket: File,
    record: Option<File>,
    live: Arc<Live>,
    tell: crate::Tell,
    told: Instant,
}

impl Read for Arriving {
    fn read(&mut self, b: &mut [u8]) -> std::io::Result<usize> {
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
        if let Some(Err(e)) = self.record.as_mut().map(|r| r.write_all(&b[..n])) {
            tracing::error!(err = %e, "the recording stopped");
            self.record = None;
            let _ = std::fs::remove_file(&self.live.show.record);
        }
        Ok(n)
    }
}

/// Takes the connection of somebody who was let in, with what they already sent.
pub fn receive(st: &Arc<Station>, show: Show, socket: OwnedFd, first: Vec<u8>) -> std::io::Result<Arc<Live>> {
    let _ = rustix::io::ioctl_fionbio(&socket, false);
    set_socket_timeout(&socket, Timeout::Recv, Some(base::time::seconds(show.patience.max(1.0))))?;
    let record = if show.record.is_empty() { None } else { File::create(&show.record).inspect_err(|e| tracing::error!(err = %e, "the show is not recorded")).ok() };
    let recorded = record.is_some();
    let live = Arc::new(Live { show, bytes: AtomicU64::new(0), sent_away: AtomicBool::new(false), silent: AtomicBool::new(false), socket: socket.try_clone()? });
    let reserve = st.config().live_reserve.max(0.5);
    let (to, l) = line(reserve, reserve + 1.5);
    let from = Arriving { first: std::io::Cursor::new(first), socket: File::from(socket), record, live: live.clone(), tell: st.tell.clone(), told: Instant::now() };
    let (st2, me) = (st.clone(), live.clone());
    thread("live", 512, move || {
        let _ = to.send(Arrival::Began);
        let readable = match decode::open_stream(from, &me.show.kind) {
            Ok(mut d) => {
                pump(&mut *d, &to);
                true
            }
            Err(why) => {
                tracing::info!(why, "a live show cannot be decoded");
                false
            }
        };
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
