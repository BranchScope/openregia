//! One video on its way to a platform, seen from OpenRegia.

use super::{BYE, CARD, Event, ORDER, Order, PIECE, START, Server, send, socket};
use film::program::thread;
use std::io::{self, BufRead, BufReader};
use std::net::Shutdown;
use std::os::unix::net::UnixStream;
use std::path::Path;
use std::sync::mpsc::{Receiver, channel};
use std::sync::{LazyLock, Mutex};

pub struct Line {
    /// Ends when the program is gone.
    pub events: Mutex<Receiver<Event>>,
    /// The separate program has it, so it outlives OpenRegia.
    pub apart: bool,
    to: Mutex<UnixStream>,
    conn: UnixStream, // the same, for who does not want to wait
}

impl Line {
    /// Starts a video, or picks it up again.
    pub fn open(o: &Order) -> io::Result<Line> {
        Line::open_at(&socket(), o)
    }

    pub(super) fn open_at(at: &Path, o: &Order) -> io::Result<Line> {
        // Where the separate program is not installed, the same work is done here.
        static HERE: LazyLock<Server> = LazyLock::new(Server::default);
        let (mut c, apart) = match UnixStream::connect(at) {
            Ok(c) => (c, true),
            Err(_) => {
                let (c, there) = UnixStream::pair()?;
                thread("carry", move || HERE.handle(there));
                (c, false)
            }
        };
        send(&mut c, ORDER, &serde_json::to_vec(o)?)?;
        let (tx, events) = channel();
        let r = BufReader::new(c.try_clone()?);
        thread("carry-events", move || {
            for l in r.lines().map_while(Result::ok) {
                if let Ok(e) = serde_json::from_str(&l)
                    && tx.send(e).is_err()
                {
                    return;
                }
            }
        });
        Ok(Line { events: Mutex::new(events), apart, conn: c.try_clone()?, to: Mutex::new(c) })
    }

    fn send(&self, kind: u8, b: &[u8]) -> io::Result<()> {
        send(&mut *self.to.lock().unwrap(), kind, b)
    }

    pub fn start(&self, tags: &[u8]) -> io::Result<()> {
        self.send(START, tags)
    }

    pub fn piece(&self, tag: &[u8]) -> io::Result<()> {
        self.send(PIECE, tag)
    }

    pub fn card(&self, tags: &[u8]) -> io::Result<()> {
        self.send(CARD, tags)
    }

    /// Ends the live. Without this, the platform is left with the card: OpenRegia is coming back.
    pub fn bye(&self) -> io::Result<()> {
        self.send(BYE, &[])
    }

    /// Closes the connection, also while somebody is sending.
    pub fn hang_up(&self, way: Shutdown) {
        let _ = self.conn.shutdown(way);
    }
}

impl Drop for Line {
    fn drop(&mut self) {
        self.hang_up(Shutdown::Both);
    }
}
