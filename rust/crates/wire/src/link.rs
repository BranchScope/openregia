//! A connection between two processes. Every letter is a line of JSON, some bytes and some open files, each of which may be missing.

use rustix::fd::{AsFd, BorrowedFd, OwnedFd};
use rustix::io::Errno;
use rustix::net::{RecvAncillaryBuffer, RecvAncillaryMessage, RecvFlags, SendAncillaryBuffer, SendAncillaryMessage, SendFlags, recvmsg, sendmsg};
use serde::Serialize;
use serde::de::DeserializeOwned;
use std::collections::VecDeque;
use std::io::{Error, ErrorKind, IoSlice, IoSliceMut, Result};
use std::mem::MaybeUninit;
use std::os::unix::net::UnixStream;
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::mpsc::{Receiver, Sender, channel};

const HEAD: usize = 14;
const LARGEST: usize = 256 << 20;
/// Bytes that may wait for the other side. Whoever does not read for this long is not there any more.
const WAITING: usize = 64 << 20;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Kind {
    /// Nobody waits for an answer.
    Note,
    Question,
    Answer,
}

#[derive(Debug)]
pub struct Letter {
    pub kind: Kind,
    /// Ties an answer to its question.
    pub id: u32,
    pub text: Vec<u8>,
    pub bytes: Vec<u8>,
    pub files: Vec<OwnedFd>,
}

impl Letter {
    pub fn read<T: DeserializeOwned>(&self) -> Result<T> {
        Ok(serde_json::from_slice(&self.text)?)
    }
}

/// Where letters are left. It never waits: a thread takes them to the other side.
#[derive(Clone)]
pub struct Outbox {
    to: Sender<Letter>,
    waiting: Arc<AtomicUsize>,
    socket: Arc<UnixStream>,
}

impl Outbox {
    /// False: the other side is gone.
    pub fn send<T: Serialize>(&self, kind: Kind, id: u32, what: &T, bytes: Vec<u8>, files: Vec<OwnedFd>) -> bool {
        let text = serde_json::to_vec(what).expect("our messages are always good JSON");
        let size = text.len() + bytes.len();
        if self.waiting.fetch_add(size, Ordering::Relaxed) > WAITING {
            self.close();
            return false;
        }
        self.to.send(Letter { kind, id, text, bytes, files }).is_ok()
    }

    pub fn note<T: Serialize>(&self, what: &T) -> bool {
        self.send(Kind::Note, 0, what, vec![], vec![])
    }

    pub fn answer<T: Serialize>(&self, to: u32, what: &T, bytes: Vec<u8>) -> bool {
        self.send(Kind::Answer, to, what, bytes, vec![])
    }

    pub fn close(&self) {
        let _ = self.socket.shutdown(std::net::Shutdown::Both);
    }
}

pub struct Inbox {
    socket: Arc<UnixStream>,
    data: Vec<u8>,
    files: VecDeque<OwnedFd>,
}

/// Splits a connection into the side that writes and the side that reads.
pub fn link(socket: UnixStream) -> Result<(Outbox, Inbox)> {
    socket.set_nonblocking(false)?;
    let socket = Arc::new(socket);
    let (to, from) = channel();
    let waiting = Arc::new(AtomicUsize::new(0));
    let (s, w) = (socket.clone(), waiting.clone());
    std::thread::Builder::new().name("letters".into()).stack_size(128 << 10).spawn(move || {
        let _ = carry(&s, &from, &w);
        let _ = s.shutdown(std::net::Shutdown::Both);
    })?;
    Ok((Outbox { to, waiting, socket: socket.clone() }, Inbox { socket, data: vec![], files: VecDeque::new() }))
}

fn carry(s: &UnixStream, from: &Receiver<Letter>, waiting: &AtomicUsize) -> Result<()> {
    for l in from {
        let mut head = [0u8; HEAD];
        head[..4].copy_from_slice(&(l.text.len() as u32).to_le_bytes());
        head[4..8].copy_from_slice(&(l.bytes.len() as u32).to_le_bytes());
        head[8..12].copy_from_slice(&l.id.to_le_bytes());
        head[12] = l.kind as u8;
        head[13] = l.files.len() as u8;
        let files: Vec<BorrowedFd> = l.files.iter().map(|f| f.as_fd()).collect();
        let parts = [&head[..], &l.text, &l.bytes];
        let all: usize = parts.iter().map(|p| p.len()).sum();
        let mut done = 0;
        while done < all {
            let mut skip = done;
            let slices: Vec<IoSlice> = parts
                .iter()
                .filter_map(|p| {
                    let n = skip.min(p.len());
                    skip -= n;
                    (n < p.len()).then(|| IoSlice::new(&p[n..]))
                })
                .collect();
            let mut space = [MaybeUninit::uninit(); rustix::cmsg_space!(ScmRights(4))];
            let mut with = SendAncillaryBuffer::new(&mut space);
            if done == 0 && !files.is_empty() && !with.push(SendAncillaryMessage::ScmRights(&files)) {
                return Err(ErrorKind::InvalidInput.into());
            }
            match sendmsg(s, &slices, &mut with, SendFlags::NOSIGNAL) {
                Ok(n) => done += n,
                Err(Errno::INTR) => {}
                Err(e) => return Err(e.into()),
            }
        }
        waiting.fetch_sub(l.text.len() + l.bytes.len(), Ordering::Relaxed);
    }
    Ok(())
}

impl Inbox {
    /// Waits for the next letter. None: the other side has closed.
    pub fn next(&mut self) -> Result<Option<Letter>> {
        while self.data.len() < HEAD {
            if !self.more()? {
                return Ok(None);
            }
        }
        let size = |at: usize| u32::from_le_bytes(self.data[at..at + 4].try_into().unwrap()) as usize;
        let (text, bytes, id) = (size(0), size(4), size(8) as u32);
        let kind = match self.data[12] {
            0 => Kind::Note,
            1 => Kind::Question,
            2 => Kind::Answer,
            _ => return Err(Error::new(ErrorKind::InvalidData, "not a letter")),
        };
        let files = self.data[13] as usize;
        let all = HEAD + text + bytes;
        if all > LARGEST {
            return Err(Error::new(ErrorKind::InvalidData, "a letter too large"));
        }
        self.data.reserve(all.saturating_sub(self.data.len()));
        while self.data.len() < all {
            if !self.more()? {
                return Ok(None);
            }
        }
        if self.files.len() < files {
            return Err(Error::new(ErrorKind::InvalidData, "a file got lost"));
        }
        let rest = self.data.split_off(all);
        let mut whole = std::mem::replace(&mut self.data, rest);
        let bytes = whole.split_off(HEAD + text);
        whole.drain(..HEAD);
        Ok(Some(Letter { kind, id, text: whole, bytes, files: self.files.drain(..files).collect() }))
    }

    fn more(&mut self) -> Result<bool> {
        let mut b = [0u8; 65536];
        let mut space = [MaybeUninit::uninit(); rustix::cmsg_space!(ScmRights(16))];
        let mut with = RecvAncillaryBuffer::new(&mut space);
        loop {
            match recvmsg(&*self.socket, &mut [IoSliceMut::new(&mut b)], &mut with, RecvFlags::CMSG_CLOEXEC) {
                Ok(r) => {
                    for m in with.drain() {
                        if let RecvAncillaryMessage::ScmRights(files) = m {
                            self.files.extend(files);
                        }
                    }
                    self.data.extend_from_slice(&b[..r.bytes]);
                    return Ok(r.bytes > 0);
                }
                Err(Errno::INTR) => {}
                Err(Errno::CONNRESET) => return Ok(false),
                Err(e) => return Err(e.into()),
            }
        }
    }
}

/// Two ends of a connection that never leaves this computer: one can be given to another process.
pub fn socket_pair() -> Result<(UnixStream, UnixStream)> {
    UnixStream::pair()
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::{Read, Write};

    #[test]
    fn letters_arrive_whole_with_their_files() {
        let (a, b) = socket_pair().unwrap();
        let (out, _keep) = link(a).unwrap();
        let (_other, mut inbox) = link(b).unwrap();
        let mut ends = vec![];
        for i in 0..200u32 {
            let (x, y) = socket_pair().unwrap();
            ends.push(x);
            assert!(out.send(Kind::Question, i, &format!("n. {i}"), vec![i as u8; i as usize * 1000], if i % 3 == 0 { vec![y.into()] } else { vec![] }));
        }
        for i in 0..200u32 {
            let l = inbox.next().unwrap().unwrap();
            assert_eq!((l.kind, l.id, l.read::<String>().unwrap(), l.bytes.len()), (Kind::Question, i, format!("n. {i}"), i as usize * 1000));
            assert_eq!(l.files.len(), if i % 3 == 0 { 1 } else { 0 });
            for f in l.files {
                ends[i as usize].write_all(b"hello").unwrap();
                let mut got = [0; 5];
                UnixStream::from(f).read_exact(&mut got).unwrap();
                assert_eq!(&got, b"hello");
            }
        }
        drop(out);
        drop(_keep);
        assert!(inbox.next().unwrap().is_none());
    }
}
