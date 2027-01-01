//! Sends the sound to the listeners. One thread for all of them: each is a place in the last seconds of an address, not a queue.
//!
//! Whoever keeps up is written to as soon as a piece is ready. Whoever does not is left alone until their connection has room again, and
//! loses their place only when the pieces they still need are gone.

use crate::Tell;
use crate::frame;
use crate::mount::{Chunk, GRACE, Mount};
use crate::people::{self, People, Person};
use porter::{Doors, Titles};
use rustix::event::{EventfdFlags, Timespec, epoll, eventfd};
use rustix::fd::{AsFd, OwnedFd};
use rustix::io::Errno;
use rustix::net::{SendFlags, send};
use std::collections::{HashMap, VecDeque};
use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::mpsc::{Receiver, Sender, channel};
use std::time::{Duration, Instant};

const BELL: u64 = u64::MAX;
/// Pieces joined to find where the first frame begins.
const FIRST: usize = 4;
/// How long a connection may refuse everything.
const STUCK: Duration = Duration::from_secs(30);
/// How long who is a little behind has to take in the last piece, before OpenRegia goes away.
const PARTING: Duration = Duration::from_secs(2);

pub struct Joining {
    pub socket: OwnedFd,
    pub person: Arc<Person>,
    pub mount: Arc<Mount>,
    /// What they receive before the sound.
    pub hello: Vec<u8>,
    pub icy: Option<Titles>,
}

/// Everybody goes to who looks after them while OpenRegia is replaced.
pub struct Parting {
    pub doors: Arc<Doors>,
    /// The short name of the station.
    pub station: String,
    /// Told when nobody is left.
    pub done: Sender<()>,
}

enum Message {
    Join(Box<Joining>),
    Part(Parting),
}

#[derive(Clone)]
pub struct Crowd {
    to: Sender<Message>,
    bell: Arc<OwnedFd>,
    pub dropped: Arc<AtomicU64>,
    /// Bytes per second for everybody together. 0: as many as they want.
    pub limit: Arc<AtomicU64>,
}

impl Crowd {
    pub fn start(people: Arc<People>, tell: Tell) -> std::io::Result<Crowd> {
        let bell = Arc::new(eventfd(0, EventfdFlags::CLOEXEC | EventfdFlags::NONBLOCK)?);
        let poll = epoll::create(epoll::CreateFlags::CLOEXEC)?;
        epoll::add(&poll, &*bell, epoll::EventData::new_u64(BELL), epoll::EventFlags::IN)?;
        let (to, from) = channel();
        let c = Crowd { to, bell, dropped: Arc::default(), limit: Arc::default() };
        let mut hall = Hall {
            poll,
            from,
            parting: None,
            bell: c.bell.clone(),
            seats: vec![],
            free: vec![],
            rooms: HashMap::new(),
            people,
            tell,
            dropped: c.dropped.clone(),
            limit: c.limit.clone(),
            room: 0.0,
            filled: Instant::now(),
        };
        std::thread::Builder::new().name("listeners".into()).stack_size(256 << 10).spawn(move || hall.run())?;
        Ok(c)
    }

    /// Something new to send, or somebody new.
    pub fn ring(&self) {
        let _ = rustix::io::write(&*self.bell, &1u64.to_ne_bytes());
    }

    pub fn part(&self, p: Parting) {
        let _ = self.to.send(Message::Part(p));
        self.ring();
    }

    pub fn join(&self, j: Joining) {
        let _ = self.to.send(Message::Join(Box::new(j)));
        self.ring();
    }
}

struct Seat {
    who: Joining,
    next: u64, // the number of the piece they need
    after: i64,
    piece: Option<Arc<Chunk>>, // in the middle of it
    at: usize,
    extra: Vec<u8>, // to send before anything else
    extra_at: usize,
    begun: bool,
    full: Option<Instant>, // since when their connection has had no room
    fed: Instant,
    until: Option<Instant>,
    /// The area they are in, for the last ad that was not the same everywhere.
    area: (i64, Option<usize>),
}

/// What everybody at an address can take without asking for it again.
#[derive(Default)]
struct Room {
    seats: Vec<usize>,
    pieces: VecDeque<Arc<Chunk>>,
    first: u64,
}

struct Hall {
    poll: OwnedFd,
    from: Receiver<Message>,
    parting: Option<(Parting, Instant)>,
    bell: Arc<OwnedFd>,
    seats: Vec<Option<Seat>>,
    free: Vec<usize>,
    rooms: HashMap<String, Room>,
    people: Arc<People>,
    tell: Tell,
    dropped: Arc<AtomicU64>,
    limit: Arc<AtomicU64>,
    room: f64, // bytes that may leave now, when there is a limit
    filled: Instant,
}

enum Outcome {
    /// They have everything, or have to wait for the next piece like everybody else.
    Fine,
    Full,
    Gone,
    Behind,
}

impl Hall {
    fn run(&mut self) {
        let mut buffer = [epoll::Event { flags: epoll::EventFlags::empty(), data: epoll::EventData::new_u64(0) }; 256];
        let mut looked = Instant::now();
        loop {
            // With nobody here it sleeps until somebody rings.
            let wait = if self.parting.is_some() { Timespec { tv_sec: 0, tv_nsec: 50_000_000 } } else { Timespec { tv_sec: 1, tv_nsec: 0 } };
            let wait = (self.parting.is_some() || self.seats.len() > self.free.len()).then_some(wait);
            let events = match epoll::wait(&self.poll, &mut buffer[..], wait.as_ref()) {
                Ok(n) => n,
                Err(Errno::INTR) => continue,
                Err(e) => {
                    tracing::error!(err = %e, "the listeners cannot be served any more");
                    std::process::exit(1); // the station starts again
                }
            };
            let mut rung = false;
            for e in &buffer[..events] {
                let id = e.data.u64();
                if id == BELL {
                    let _ = rustix::io::read(&*self.bell, &mut [0u8; 8]);
                    rung = true;
                    continue;
                }
                let i = id as usize;
                if self.seats.get(i).is_none_or(|s| s.is_none()) {
                    continue;
                }
                let flags = e.flags;
                if flags.intersects(epoll::EventFlags::RDHUP | epoll::EventFlags::HUP | epoll::EventFlags::ERR) {
                    self.leave(i, false);
                } else if flags.contains(epoll::EventFlags::OUT) {
                    self.serve(i);
                }
            }
            if rung {
                self.welcome();
                self.share();
            }
            self.part();
            if looked.elapsed() >= Duration::from_secs(1) {
                looked = Instant::now();
                self.look();
            }
        }
    }

    fn welcome(&mut self) {
        while let Ok(m) = self.from.try_recv() {
            let mut who = match m {
                Message::Join(j) => *j,
                Message::Part(p) => {
                    self.parting = Some((p, Instant::now()));
                    continue;
                }
            };
            let mut start = who.mount.wake(who.person.visitor.burst);
            let back = who.person.visitor.back.as_ref().filter(|b| b.after > 0);
            if let Some(b) = back {
                start = who.mount.start_after(b.after);
            }
            who.mount.users.fetch_add(1, Ordering::Relaxed);
            if start.next > 0
                && let Some(h) = &start.head
            {
                who.hello.extend_from_slice(&h.data);
            }
            let until = (who.person.visitor.most > 0.0).then(|| Instant::now() + base::time::seconds(who.person.visitor.most));
            let extra = std::mem::take(&mut who.hello);
            let name = who.mount.name.clone();
            let room = self.rooms.entry(name).or_default();
            if room.seats.is_empty() {
                (room.first, room.pieces) = (0, VecDeque::new());
            }
            if room.pieces.is_empty() || start.next < room.first {
                let (first, pieces) = who.mount.since(start.next);
                (room.first, room.pieces) = (first, pieces.into());
            }
            let seat = Seat {
                next: start.next,
                after: start.after,
                piece: None,
                at: 0,
                extra,
                extra_at: 0,
                begun: back.is_some(), // they are where a frame begins
                full: None,
                fed: Instant::now(),
                until,
                area: (0, None),
                who,
            };
            let i = self.free.pop().unwrap_or_else(|| {
                self.seats.push(None);
                self.seats.len() - 1
            });
            room.seats.push(i);
            let flags = epoll::EventFlags::RDHUP;
            let watched = epoll::add(&self.poll, &seat.who.socket, epoll::EventData::new_u64(i as u64), flags);
            self.seats[i] = Some(seat);
            if watched.is_err() {
                self.leave(i, false);
            } else {
                self.serve(i);
            }
        }
    }

    /// Hands the new pieces to everybody who has room for them.
    fn share(&mut self) {
        let mut rooms = std::mem::take(&mut self.rooms);
        rooms.retain(|_, r| !r.seats.is_empty());
        let mut ready = vec![];
        for r in rooms.values_mut() {
            let mount = &self.seats[r.seats[0]].as_ref().unwrap().who.mount;
            let next = r.first + r.pieces.len() as u64;
            let (from, new) = mount.since(next);
            if new.is_empty() {
                continue;
            }
            if from != next {
                r.pieces.clear();
                r.first = from;
            }
            r.pieces.extend(new);
            // As many as whoever is furthest behind still needs, and never more than the address keeps.
            let oldest = mount.oldest();
            let needed = r.seats.iter().map(|i| self.seats[*i].as_ref().unwrap().next).min().unwrap_or(0).max(oldest);
            while r.first < needed && !r.pieces.is_empty() {
                r.pieces.pop_front();
                r.first += 1;
            }
            ready.extend_from_slice(&r.seats);
        }
        self.rooms = rooms;
        for i in ready {
            if self.seats[i].as_ref().is_some_and(|s| s.full.is_none()) {
                self.serve(i);
            }
        }
    }

    /// Writes to somebody until they have everything, or have no room left.
    fn serve(&mut self, i: usize) {
        let limit = self.limit.load(Ordering::Relaxed) as f64;
        if limit > 0.0 {
            let now = Instant::now();
            self.room = (self.room + (now - self.filled).as_secs_f64() * limit).min(limit);
            self.filled = now;
        }
        let Some(s) = self.seats[i].as_mut() else { return };
        let Some(room) = self.rooms.get(&s.who.mount.name) else { return };
        let was_full = s.full.is_some();
        let sent = s.who.person.bytes.load(Ordering::Relaxed);
        let outcome = if limit > 0.0 && self.room <= 0.0 { Outcome::Fine } else { s.write(room) };
        let sent = s.who.person.bytes.load(Ordering::Relaxed) - sent;
        self.room -= sent as f64;
        if !s.who.person.visitor.pretend {
            s.who.mount.sent.add(sent as usize);
        }
        match outcome {
            Outcome::Fine => s.full = None,
            Outcome::Full => {
                if sent > 0 || s.full.is_none() {
                    s.full = Some(Instant::now());
                }
            }
            Outcome::Gone => return self.leave(i, false),
            Outcome::Behind => return self.leave(i, true),
        }
        if was_full != s.full.is_some() {
            let mut flags = epoll::EventFlags::RDHUP;
            if s.full.is_some() {
                flags |= epoll::EventFlags::OUT;
            }
            let _ = epoll::modify(&self.poll, &s.who.socket, epoll::EventData::new_u64(i as u64), flags);
        }
    }

    /// Once a second: who has been stuck for too long, who has stayed as long as they could, who waits for a sound that does not come back.
    fn look(&mut self) {
        let now = Instant::now();
        for i in 0..self.seats.len() {
            let Some(s) = &self.seats[i] else { continue };
            let stuck = s.full.is_some_and(|f| now - f > STUCK);
            if stuck || s.until.is_some_and(|u| now > u) || now - s.fed > GRACE {
                self.leave(i, stuck);
            }
        }
    }

    fn stand_up(&mut self, i: usize) -> Option<Seat> {
        let s = self.seats[i].take()?;
        self.free.push(i);
        let _ = epoll::delete(&self.poll, &s.who.socket);
        if let Some(r) = self.rooms.get_mut(&s.who.mount.name) {
            r.seats.retain(|x| *x != i);
        }
        s.who.mount.users.fetch_sub(1, Ordering::Relaxed);
        Some(s)
    }

    /// Hands over whoever has all of the sound. After a while the others have to connect again.
    fn part(&mut self) {
        let Some((p, since)) = self.parting.take() else { return };
        let late = since.elapsed() > PARTING;
        for i in 0..self.seats.len() {
            self.serve(i); // up to the last piece
            let Some(s) = self.seats[i].as_mut() else { continue };
            let end = self.rooms.get(&s.who.mount.name).map_or(0, |r| r.first + r.pieces.len() as u64);
            if s.full.is_none() && s.piece.is_none() && s.extra_at == s.extra.len() && s.next >= end && !s.who.person.visitor.pretend {
                let l = s.who.person.listener(&p.station, &s.who.mount, s.who.icy.take(), None);
                if people::direct(&s.who.socket) && p.doors.keep(&l, &s.who.socket).is_ok() {
                    let Some(s) = self.stand_up(i) else { continue };
                    self.people.forget(&s.who.person);
                    continue;
                }
            } else if !late {
                continue;
            }
            self.leave(i, late);
        }
        if self.seats.len() > self.free.len() {
            self.parting = Some((p, since));
        } else {
            let _ = p.done.send(());
        }
    }

    fn leave(&mut self, i: usize, slow: bool) {
        let Some(s) = self.stand_up(i) else { return };
        if slow && !s.who.person.visitor.pretend {
            self.dropped.fetch_add(1, Ordering::Relaxed);
        }
        self.people.leave(&s.who.person, slow, &self.tell);
    }
}

impl Seat {
    fn write(&mut self, room: &Room) -> Outcome {
        loop {
            if self.extra_at < self.extra.len() {
                match put(&self.who.socket, &self.extra[self.extra_at..]) {
                    Ok(n) => self.extra_at += n,
                    Err(o) => return o,
                }
                continue;
            }
            let Some(p) = &self.piece else {
                match self.take(room) {
                    Some(true) => continue,
                    Some(false) => return Outcome::Fine,
                    None => return Outcome::Behind,
                }
            };
            let data = p.of(self.area.1);
            let mut n = data.len() - self.at;
            if let Some(icy) = &mut self.who.icy {
                if icy.left == 0 {
                    self.extra = icy.block(&p.shown.text);
                    self.extra_at = 0;
                    continue;
                }
                n = n.min(icy.left);
            }
            if n > 0 {
                match put(&self.who.socket, &data[self.at..self.at + n]) {
                    Ok(n) => {
                        self.at += n;
                        if let Some(icy) = &mut self.who.icy {
                            icy.left -= n;
                        }
                        self.who.person.bytes.fetch_add(n as u64, Ordering::Relaxed);
                    }
                    Err(o) => return o,
                }
            }
            if self.at == data.len() {
                self.piece = None;
            }
        }
    }

    /// Goes to the next piece. No: there is none yet. None: it is lost.
    fn take(&mut self, room: &Room) -> Option<bool> {
        if self.next < room.first {
            if self.begun {
                return None;
            }
            self.next = room.first;
        }
        let i = (self.next - room.first) as usize;
        let Some(p) = room.pieces.get(i) else { return Some(false) };
        self.next += 1;
        if p.till > 0 && p.till <= self.after && !p.head {
            return Some(true); // older than what they asked for
        }
        self.fed = Instant::now();
        self.at = 0;
        if let Some(ad) = p.other.as_ref().map(|o| &o.ad).filter(|a| a.id != self.area.0) {
            self.area = (ad.id, ad.area(&self.who.person.visitor.spot));
        }
        self.piece = Some(p.clone());
        if !self.begun && !p.head {
            self.begun = true;
            self.who.person.heard.store(p.at - (p.long * 1000.0) as i64, Ordering::Relaxed);
            if !self.who.mount.is_ogg() {
                // They start where a frame does. It takes more than a piece to be sure of it.
                let near: Vec<u8> = room.pieces.range(i..).take(FIRST).flat_map(|c| c.of(self.area.1).iter().copied()).collect();
                self.at = frame::first(&near).min(p.of(self.area.1).len());
            }
        }
        Some(true)
    }
}

fn put(to: &OwnedFd, b: &[u8]) -> Result<usize, Outcome> {
    loop {
        match send(to.as_fd(), b, SendFlags::NOSIGNAL | SendFlags::DONTWAIT) {
            Ok(n) => return Ok(n),
            Err(Errno::INTR) => {}
            Err(Errno::AGAIN) => return Err(Outcome::Full),
            Err(_) => return Err(Outcome::Gone),
        }
    }
}
