//! The messages between OpenRegia and who answers at the doors: one letter, then JSON, and a connection if there is one.

use crate::stock::Stock;
use crate::{Listener, STOCK_IN, STOCK_OUT, gob};
use rustix::fd::{AsFd, BorrowedFd, OwnedFd};
use rustix::io::Errno;
use rustix::net::sockopt::{Timeout, set_socket_timeout};
use rustix::net::{AddressFamily, RecvAncillaryBuffer, RecvAncillaryMessage, RecvFlags, SendAncillaryBuffer, SendAncillaryMessage, SendFlags};
use rustix::net::{Shutdown, SocketAddrUnix, SocketFlags, SocketType, connect, recvmsg, sendmsg, shutdown, socket_with};
use serde::{Deserialize, Serialize};
use std::io::{self, BufReader, BufWriter, ErrorKind, IoSlice, IoSliceMut, Read, Write};
use std::mem::MaybeUninit;
use std::os::unix::net::UnixStream;
use std::path::{Path, PathBuf};
use std::time::Duration;

/// What comes from nginx.
pub const WEB: u8 = b'w';
/// The port of the stream.
pub const STREAM: u8 = b's';

/// OpenRegia is here.
pub(crate) const ATTACH: u8 = b'A';
/// A listener, in either direction.
pub(crate) const KEEP: u8 = b'K';
/// Give me the listeners of a station, at a moment of the stock.
pub(crate) const BACK: u8 = b'R';
/// These were all.
pub(crate) const EMPTY: u8 = b'E';

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub(crate) struct Back {
    pub station: String,
    /// Which one of the marks. Below zero: now.
    pub mark: i64,
    /// Only those who wait in silence, and at once.
    pub held: bool,
}

pub(crate) const LONGEST: usize = 128 << 10;

/// Where the connections change hands.
pub(crate) fn door() -> PathBuf {
    std::env::var("CARRIER_DOORS").ok().filter(|s| !s.is_empty()).unwrap_or("/carrier/doors.sock".into()).into()
}

pub(crate) fn new_socket() -> io::Result<OwnedFd> {
    Ok(socket_with(AddressFamily::UNIX, SocketType::SEQPACKET, SocketFlags::CLOEXEC, None)?)
}

/// Sends a message, with a connection if there is one.
pub(crate) fn pass(to: impl AsFd, kind: u8, what: Option<&impl Serialize>, with: Option<BorrowedFd>) -> io::Result<()> {
    let mut b = vec![kind];
    if let Some(v) = what {
        serde_json::to_writer(&mut b, v)?;
    }
    if b.len() > LONGEST {
        return Err(ErrorKind::InvalidInput.into());
    }
    let files: Vec<BorrowedFd> = with.into_iter().collect();
    loop {
        let mut space = [MaybeUninit::uninit(); rustix::cmsg_space!(ScmRights(1))];
        let mut extra = SendAncillaryBuffer::new(&mut space);
        if !files.is_empty() {
            extra.push(SendAncillaryMessage::ScmRights(&files));
        }
        match sendmsg(&to, &[IoSlice::new(&b)], &mut extra, SendFlags::NOSIGNAL) {
            Err(Errno::INTR) => {}
            r => return Ok(r.map(drop)?),
        }
    }
}

/// Receives a message, and the connection that came with it. None: the other side is gone.
pub(crate) fn take(from: impl AsFd, b: &mut [u8]) -> io::Result<Option<(u8, &[u8], Option<OwnedFd>)>> {
    let mut space = [MaybeUninit::uninit(); rustix::cmsg_space!(ScmRights(4))];
    let mut extra = RecvAncillaryBuffer::new(&mut space);
    let n = loop {
        match recvmsg(&from, &mut [IoSliceMut::new(b)], &mut extra, RecvFlags::CMSG_CLOEXEC) {
            Err(Errno::INTR) => {}
            r => break r?.bytes,
        }
    };
    let mut with = None;
    for m in extra.drain() {
        if let RecvAncillaryMessage::ScmRights(mut files) = m {
            with = with.or(files.next());
        }
    }
    Ok((n > 0).then(|| (b[0], &b[1..n], with)))
}

/// What comes from the doors.
pub enum Arrival {
    /// Somebody at a door, whose first word is still to be heard.
    In(u8, OwnedFd),
    Back(Box<Listener>, OwnedFd),
    /// Nobody of that station is left there.
    All(String),
}

/// How OpenRegia talks with who answers at the doors.
pub struct Doors(OwnedFd);

impl Doors {
    /// It fails where the separate program is not installed, or is an older one.
    pub fn knock() -> io::Result<Doors> {
        Doors::knock_at(&door())
    }

    pub(crate) fn knock_at(at: &Path) -> io::Result<Doors> {
        let s = new_socket()?;
        connect(&s, &SocketAddrUnix::new(at)?)?;
        set_socket_timeout(&s, Timeout::Send, Some(Duration::from_secs(5)))?;
        Ok(Doors(s))
    }

    /// Asks for who comes in from now on.
    pub fn attach(&self) -> io::Result<()> {
        pass(&self.0, ATTACH, None::<&()>, None)
    }

    /// Entrusts a listener. Their connection can be closed on this side afterwards.
    pub fn keep(&self, l: &Listener, conn: impl AsFd) -> io::Result<()> {
        pass(&self.0, KEEP, Some(l), Some(conn.as_fd()))
    }

    /// Asks for the listeners of a station at one of the marks of its stock, or now if it is below zero. They arrive one by one.
    pub fn give_back(&self, station: &str, mark: i64) -> io::Result<()> {
        pass(&self.0, BACK, Some(&Back { station: station.into(), mark, held: false }), None)
    }

    /// Asks for those who wait in silence.
    pub fn give_held(&self, station: &str) -> io::Result<()> {
        pass(&self.0, BACK, Some(&Back { station: station.into(), mark: 0, held: true }), None)
    }

    pub fn close(&self) {
        let _ = shutdown(&self.0, Shutdown::Both);
    }

    /// Receives until the other side goes away.
    pub fn run(&self, mut each: impl FnMut(Arrival)) -> io::Result<()> {
        let mut b = vec![0; LONGEST];
        while let Some((kind, text, with)) = take(&self.0, &mut b)? {
            match (kind, with) {
                (WEB | STREAM, Some(c)) => each(Arrival::In(kind, c)),
                (KEEP, Some(c)) => match serde_json::from_slice(text) {
                    Ok(l) => each(Arrival::Back(l, c)),
                    Err(e) => tracing::warn!(err = %e, "a listener came back with a note that cannot be read"),
                },
                (EMPTY, _) => {
                    if let Ok(o) = serde_json::from_slice::<Back>(text) {
                        each(Arrival::All(o.station));
                    }
                }
                _ => {}
            }
        }
        Ok(())
    }
}

fn open(carrier: &Path, kind: u8) -> io::Result<UnixStream> {
    let mut c = UnixStream::connect(carrier)?;
    let most = Some(Duration::from_secs(15));
    c.set_read_timeout(most)?;
    c.set_write_timeout(most)?;
    c.write_all(&[kind, 0, 0, 0, 0])?;
    Ok(c)
}

/// Leaves a stock with the carrier, before the listeners.
pub fn store(carrier: &Path, s: &Stock) -> io::Result<()> {
    let mut c = open(carrier, STOCK_IN)?;
    let mut w = BufWriter::with_capacity(1 << 16, &c);
    gob::write(&mut w, s)?;
    w.flush()?;
    drop(w);
    c.read_exact(&mut [0]) // it has it
}

/// The stocks that the carrier has: what people are hearing now.
pub fn stored(carrier: &Path) -> io::Result<Vec<Stock>> {
    gob::read_all(&mut BufReader::with_capacity(1 << 16, open(carrier, STOCK_OUT)?))
}
