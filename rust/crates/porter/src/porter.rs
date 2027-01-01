//! The side of the carrier: it answers at the doors, and plays the stock to who was left here.

use crate::doors::{ATTACH, BACK, Back, EMPTY, KEEP, LONGEST, STREAM, WEB, door, new_socket, pass, take};
use crate::stock::{Moment, RESERVE, Reel, SECOND, Stock};
use crate::titles::Titles;
use crate::{Listener, gob};
use base::Time;
use rustix::event::{PollFd, PollFlags, Timespec, poll};
use rustix::fd::{AsFd, OwnedFd};
use rustix::net::sockopt::{Timeout, set_socket_timeout};
use rustix::net::{RecvFlags, SendFlags, SocketAddrUnix, SocketFlags, accept_with, bind, listen, recv, send};
use std::collections::HashMap;
use std::io::{self, ErrorKind, Read, Write};
use std::net::{TcpListener, TcpStream};
use std::os::unix::fs::PermissionsExt;
use std::os::unix::net::UnixStream;
use std::path::Path;
use std::sync::{Arc, Condvar, Mutex, MutexGuard};
use std::time::{Duration, Instant};

/// Where the two doors are.
pub const ADDRESSES: [(u8, &str); 2] = [(WEB, ":8080"), (STREAM, ":8000")];

/// How long a stock is kept when nobody comes back.
const STAY: Duration = Duration::from_secs(30 * 60);
/// How long somebody waits in silence.
const SILENCE: Duration = Duration::from_secs(3 * 60);
/// How much before its time each piece leaves: it makes up for the moment in which the sound changes hands.
const EARLY: Moment = SECOND * 3 / 10;
/// How long somebody can wait at the door for OpenRegia to come back.
const WAITING: Duration = Duration::from_secs(20);
/// Whoever does not take in any sound for this long is not there any more.
const STUCK: Duration = Duration::from_secs(30);

type App = Arc<OwnedFd>;

/// Answers at the doors.
#[derive(Default)]
pub struct Porter {
    state: Mutex<State>,
    news: Condvar,
}

#[derive(Default)]
struct State {
    /// OpenRegia, when it is here.
    app: Option<App>,
    rooms: HashMap<String, Room>,
    asleep: Vec<(Listener, TcpStream, Instant)>,
    /// Somebody looks after the rooms.
    busy: bool,
}

/// A station while its listeners are here.
struct Room {
    stock: Arc<Stock>,
    guests: Vec<Guest>,
    /// When they go back, and to whom.
    back: Option<(i64, App)>,
    until: Instant,
}

struct Guest {
    who: Listener,
    conn: TcpStream,
    /// The next piece.
    next: usize,
    /// How much later than the stock says, after hearing it more than once.
    turn: Moment,
    /// What they have not taken in yet.
    left: Vec<u8>,
    done: usize,
    stuck: Option<Instant>,
}

/// What becomes of a guest.
enum Now {
    /// They have all that is due. The next piece is for this moment.
    Waits(Moment),
    /// They have not taken in what they were given.
    Slow,
    Back,
    Gone,
}

impl Guest {
    /// The first things for who has just arrived.
    fn welcome(&mut self, s: &Stock, reel: &Reel) {
        let mut head = &reel.head;
        self.who.titled &= !reel.titled.is_empty();
        if self.who.titled {
            (head, self.who.titles) = (&reel.titled, Titles::default());
        }
        let from = s.now() - RESERVE;
        self.next = reel.at(from).min(reel.pieces.len() - 1);
        self.left = [head.as_bytes(), reel.opening(self.next as i64)].concat();
        for x in reel.before.iter().filter(|x| x.at >= from) {
            self.say(&x.data, &x.title);
        }
    }

    fn say(&mut self, b: &[u8], title: &str) {
        if self.who.titled {
            self.who.titles.write(b, title, &mut self.left)
        } else {
            self.left.extend_from_slice(b)
        }
        self.who.bytes += b.len() as i64;
    }

    /// Gives them what is left. Whether it was all.
    fn flush(&mut self) -> io::Result<bool> {
        while self.done < self.left.len() {
            match send(&self.conn, &self.left[self.done..], SendFlags::NOSIGNAL | SendFlags::DONTWAIT) {
                Ok(n) => {
                    self.done += n;
                    self.stuck = None;
                }
                Err(rustix::io::Errno::INTR) => {}
                Err(rustix::io::Errno::AGAIN) => {
                    return if self.stuck.get_or_insert_with(Instant::now).elapsed() > STUCK { Err(ErrorKind::TimedOut.into()) } else { Ok(false) };
                }
                Err(e) => return Err(e.into()),
            }
        }
        self.left.clear();
        self.done = 0;
        Ok(true)
    }

    /// Gives them all that is due.
    fn step(&mut self, s: &Stock, back: Option<i64>) -> Now {
        let Some(reel) = s.reels.get(&self.who.mount) else { return Now::Gone };
        loop {
            match self.flush() {
                Ok(true) => {}
                Ok(false) => return Now::Slow,
                Err(_) => return Now::Gone,
            }
            if let Some(mark) = back
                && usize::try_from(mark).ok().and_then(|m| reel.marks.get(m)).is_none_or(|first| self.next as i64 >= *first)
            {
                return Now::Back;
            }
            if self.next >= reel.pieces.len() {
                // Nobody came back yet: better the same music again than silence.
                let again = s.marks.first().copied().unwrap_or(0);
                if s.length() - again < 10 * SECOND {
                    return Now::Gone;
                }
                self.turn += s.length() - again;
                self.next = reel.at(again);
                if self.next >= reel.pieces.len() {
                    return Now::Gone;
                }
            }
            let x = &reel.pieces[self.next];
            let due = x.at + self.turn - EARLY;
            if due > s.now() {
                return Now::Waits(due);
            }
            self.say(&x.data, &x.title);
            self.next += 1;
        }
    }
}

/// Gives a listener to OpenRegia.
fn hand(who: &Listener, conn: &TcpStream, to: &App) {
    let _ = pass(to.as_fd(), KEEP, Some(who), Some(conn.as_fd()));
}

fn over(station: &str, to: &App) {
    let _ = pass(to.as_fd(), EMPTY, Some(&Back { station: station.into(), ..Default::default() }), None);
}

fn thread(name: &str, work: impl FnOnce() + Send + 'static) {
    if let Err(e) = std::thread::Builder::new().name(name.into()).stack_size(128 << 10).spawn(work) {
        tracing::error!(err = %e, "no room for one more thread");
    }
}

impl Porter {
    fn state(&self) -> MutexGuard<'_, State> {
        self.state.lock().unwrap()
    }

    /// Opens the doors. Without them OpenRegia has its own, and the lives stay on air.
    pub fn open(self: &Arc<Self>) {
        match self.wait_at(&door()) {
            Ok(()) => {}
            Err(e) => return tracing::error!(err = %e, "the doors stay closed"),
        }
        for (door, address) in ADDRESSES {
            let l = TcpListener::bind(format!("[::]{address}")).or_else(|_| TcpListener::bind(format!("0.0.0.0{address}")));
            match l {
                Ok(l) => {
                    let me = self.clone();
                    thread("door", move || me.answer_at(door, &l));
                }
                Err(e) => tracing::error!(address, err = %e, "a door stays closed"),
            }
        }
    }

    /// Waits for OpenRegia on a socket, for ever.
    pub(crate) fn wait_at(self: &Arc<Self>, at: &Path) -> io::Result<()> {
        let _ = std::fs::remove_file(at); // of the one that was here before
        let s = new_socket()?;
        bind(&s, &SocketAddrUnix::new(at)?)?;
        std::fs::set_permissions(at, std::fs::Permissions::from_mode(0o666))?;
        listen(&s, 16)?;
        let me = self.clone();
        thread("porter", move || {
            loop {
                match accept_with(&s, SocketFlags::CLOEXEC) {
                    Ok(c) => {
                        let me = me.clone();
                        thread("openregia", move || me.listen_to(c.into()));
                    }
                    Err(e) => {
                        tracing::warn!(err = %e, "the porter cannot hear OpenRegia");
                        std::thread::sleep(Duration::from_millis(100));
                    }
                }
            }
        });
        let me = self.clone();
        thread("tidy", move || me.tidy());
        Ok(())
    }

    fn listen_to(self: &Arc<Self>, c: App) {
        let _ = set_socket_timeout(&*c, Timeout::Send, Some(Duration::from_secs(5)));
        let mut b = vec![0; LONGEST];
        while let Ok(Some((kind, text, with))) = take(&*c, &mut b) {
            match (kind, with) {
                (ATTACH, _) => self.state().app = Some(c.clone()),
                (KEEP, Some(conn)) => {
                    if let Ok(l) = serde_json::from_slice::<Listener>(text) {
                        self.keep(l, conn.into());
                    }
                }
                (BACK, _) => {
                    if let Ok(o) = serde_json::from_slice::<Back>(text) {
                        self.give_back(&c, &o);
                    }
                }
                _ => {}
            }
        }
        let mut s = self.state();
        s.app.take_if(|a| Arc::ptr_eq(a, &c));
        for r in s.rooms.values_mut() {
            r.back.take_if(|b| Arc::ptr_eq(&b.1, &c)); // it went away before taking them
        }
    }

    /// Stores what a station plays meanwhile, in place of what was there.
    pub fn put(&self, s: Stock) {
        let name = s.station.clone();
        let r = Room { stock: Arc::new(s), guests: vec![], back: None, until: Instant::now() + STAY };
        self.state().rooms.insert(name, r);
    }

    /// Takes one from OpenRegia.
    pub fn take_in(&self, c: &UnixStream, r: &mut impl Read) {
        let most = Some(Duration::from_secs(15));
        let _ = c.set_read_timeout(most);
        let _ = c.set_write_timeout(most);
        match gob::read_one(r) {
            Ok(s) if !s.station.is_empty() => {
                self.put(s);
                let mut c = c;
                let _ = c.write_all(&[1]);
            }
            Ok(_) => {}
            Err(e) => tracing::warn!(err = %e, "a stock that cannot be read"),
        }
    }

    /// Gives all of them.
    pub fn give_out(&self, c: &UnixStream) {
        let _ = c.set_write_timeout(Some(Duration::from_secs(15)));
        let all: Vec<Arc<Stock>> = self.state().rooms.values().map(|r| r.stock.clone()).collect();
        let mut w = io::BufWriter::with_capacity(1 << 16, c);
        let _ = gob::write_all(&mut w, all.iter().map(|s| &**s)).and_then(|()| w.flush());
    }

    /// What a live video says while OpenRegia is away. Empty: nothing.
    pub fn voice(&self, id: &str, rate: i64, at: Time) -> Vec<Vec<u8>> {
        let all: Vec<Arc<Stock>> = self.state().rooms.values().map(|r| r.stock.clone()).collect();
        let from = |s: &Stock| (at.since(s.began) * SECOND as f64) as Moment;
        all.iter().map(|s| s.voice(id, rate, from(s))).find(|v| !v.is_empty()).map_or(vec![], <[_]>::to_vec)
    }

    fn give_back(&self, c: &App, o: &Back) {
        let mut s = self.state();
        if o.held {
            s.asleep.retain(|(who, conn, _)| {
                let theirs = who.station == o.station;
                if theirs {
                    hand(who, conn, c);
                }
                !theirs
            });
            return;
        }
        let Some(r) = s.rooms.get_mut(&o.station) else { return over(&o.station, c) };
        r.back = Some((o.mark, c.clone()));
        if r.guests.is_empty() {
            s.rooms.remove(&o.station);
            over(&o.station, c);
        }
        self.news.notify_all();
    }

    /// Looks after a listener until OpenRegia takes them back, or they leave.
    fn keep(self: &Arc<Self>, mut who: Listener, conn: TcpStream) {
        let mut s = self.state();
        if let Some(r) = s.rooms.get_mut(&who.station).filter(|_| !who.held)
            && let Some(reel) = r.stock.reels.get(&who.mount).filter(|r| !r.pieces.is_empty())
        {
            let mut g = Guest { who, conn, next: 0, turn: 0, left: vec![], done: 0, stuck: None };
            if g.who.new {
                g.welcome(&r.stock.clone(), reel);
            }
            r.guests.push(g);
            self.news.notify_all();
            if !std::mem::replace(&mut s.busy, true) {
                let me = self.clone();
                thread("guests", move || me.play());
            }
            return;
        }
        who.held = true;
        s.asleep.push((who, conn, Instant::now()));
    }

    /// Sends the sound when it is due, to all of them, until nobody is left.
    fn play(&self) {
        let mut s = self.state();
        loop {
            let mut wait = Duration::from_secs(5);
            let mut finished = vec![];
            for (name, r) in &mut s.rooms {
                let (stock, back) = (r.stock.clone(), r.back.clone());
                r.guests.retain_mut(|g| match g.step(&stock, back.as_ref().map(|b| b.0)) {
                    Now::Waits(at) => {
                        wait = wait.min(Duration::from_nanos((at - stock.now()).max(0) as u64));
                        true
                    }
                    Now::Slow => {
                        wait = wait.min(Duration::from_millis(40));
                        true
                    }
                    Now::Back => {
                        if let Some((_, to)) = &back {
                            hand(&g.who, &g.conn, to);
                        }
                        false
                    }
                    Now::Gone => false,
                });
                if let (true, Some((_, to))) = (r.guests.is_empty(), &back) {
                    over(name, to);
                    finished.push(name.clone());
                }
            }
            finished.iter().for_each(|n| drop(s.rooms.remove(n)));
            if s.rooms.values().all(|r| r.guests.is_empty()) {
                s.busy = false;
                return;
            }
            s = self.news.wait_timeout(s, wait.max(Duration::from_millis(1))).unwrap().0;
        }
    }

    fn tidy(&self) {
        loop {
            std::thread::sleep(Duration::from_secs(5));
            let mut s = self.state();
            s.asleep.retain(|a| a.2.elapsed() < SILENCE);
            s.rooms.retain(|_, r| r.until > Instant::now());
        }
    }

    /// Looks after a door, for ever.
    fn answer_at(self: &Arc<Self>, door: u8, at: &TcpListener) {
        loop {
            let c = match at.accept() {
                Ok((c, _)) => c,
                Err(e) => {
                    if e.kind() != ErrorKind::ConnectionAborted {
                        std::thread::sleep(Duration::from_millis(50)); // too many open files: some will close
                    }
                    continue;
                }
            };
            let app = {
                let s = self.state();
                s.app.clone().filter(|_| s.rooms.is_empty())
            };
            if app.is_some_and(|a| pass(&*a, door, None::<&()>, Some(c.as_fd())).is_ok()) {
                continue; // as always: a word, and they are in
            }
            let me = self.clone();
            thread("visitor", move || me.meet(door, c));
        }
    }

    /// Reads what somebody wants without taking it from the connection, and sees who can answer.
    fn meet(self: &Arc<Self>, door: u8, c: TcpStream) {
        let asked = Asked::peek(&c);
        let listens = asked.as_ref().is_some_and(|a| door == STREAM || a.path.starts_with("/listen/"));
        let end = Instant::now() + if listens { WAITING } else { Duration::from_secs(2) }; // then nginx shows a page that says so
        loop {
            let (app, stock) = {
                let s = self.state();
                let about = |a: &Asked| s.rooms.values().map(|r| &r.stock).find(|s| s.about(&a.path)).cloned();
                (s.app.clone(), asked.as_ref().and_then(about))
            };
            if let (Some(s), Some(a)) = (stock, &asked) {
                return self.answer(&s, c, a);
            }
            if app.is_some_and(|a| pass(&*a, door, None::<&()>, Some(c.as_fd())).is_ok()) || Instant::now() > end {
                return;
            }
            std::thread::sleep(Duration::from_millis(100));
        }
    }

    /// Serves somebody from the stock.
    fn answer(self: &Arc<Self>, s: &Stock, mut c: TcpStream, a: &Asked) {
        if c.read_exact(&mut vec![0; a.head.len()]).is_err() {
            return; // now it is ours
        }
        if a.path.starts_with("/listen/") || s.direct(&a.path) {
            let name = a.path.strip_prefix("/listen").unwrap_or(&a.path).trim_start_matches('/');
            let name = if name.contains('/') && s.reels.contains_key(name) { name } else { &s.main };
            let who =
                Listener { station: s.station.clone(), mount: name.into(), titled: a.titles, new: true, since: Time::now(), asked: a.head.clone(), ..Default::default() };
            return self.keep(who, c);
        }
        let _ = c.set_write_timeout(Some(STUCK));
        let Some((f, wait)) = s.find(&a.path, a.mark) else {
            let _ = c.write_all(b"HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\nConnection: close\r\n\r\n");
            return;
        };
        std::thread::sleep(wait);
        let head = format!(
            "HTTP/1.1 200 OK\r\nContent-Type: {}\r\nContent-Length: {}\r\nAccess-Control-Allow-Origin: *\r\nCache-Control: no-cache\r\nX-Content-Type-Options: nosniff\r\nConnection: close\r\n\r\n",
            f.kind,
            f.data.len()
        );
        let _ = c.write_all(&[head.as_bytes(), &f.data].concat());
    }
}

/// The head of a request, still to be read by who will answer.
struct Asked {
    head: Vec<u8>,
    path: String,
    /// They want the titles too.
    titles: bool,
    /// Of a list that grows, the number they ask for.
    mark: i64,
}

impl Asked {
    /// None: it is not the request of a player or of a page.
    fn peek(c: &TcpStream) -> Option<Asked> {
        let mut b = vec![0; 16 << 10];
        let end = Instant::now() + Duration::from_secs(5);
        loop {
            let left = end.saturating_duration_since(Instant::now());
            let left = Timespec { tv_sec: left.as_secs() as i64, tv_nsec: left.subsec_nanos() as _ };
            match poll(&mut [PollFd::new(c, PollFlags::IN)], Some(&left)) {
                Ok(0) => return None,
                Ok(_) | Err(rustix::io::Errno::INTR) => {}
                Err(_) => return None,
            }
            let n = recv(c, &mut b[..], RecvFlags::PEEK).ok()?.0;
            if let Some(i) = b[..n].windows(4).position(|w| w == b"\r\n\r\n") {
                return Asked::read(&b[..i + 4]);
            }
            if n == 0 || n == b.len() || n >= 4 && !b.starts_with(b"GET ") || Instant::now() > end {
                return None;
            }
            std::thread::sleep(Duration::from_millis(10)); // the rest is on its way
        }
    }

    fn read(head: &[u8]) -> Option<Asked> {
        let text = std::str::from_utf8(head).ok()?;
        let mut lines = text.split("\r\n");
        let mut first = lines.next()?.split(' ');
        let (method, target, version) = (first.next()?, first.next()?, first.next()?);
        if method != "GET" || !version.starts_with("HTTP/1.") || !target.starts_with('/') {
            return None;
        }
        let (path, query) = target.split_once('?').unwrap_or((target, ""));
        let header = |name: &str| lines.clone().filter_map(|l| l.split_once(':')).find(|(k, _)| k.eq_ignore_ascii_case(name)).map(|(_, v)| v.trim());
        let number = |name: &str| query.split('&').filter_map(|p| p.split_once('=')).find(|p| p.0 == name)?.1.parse::<i64>().ok();
        let mark = number("_HLS_msn").map_or(0, |n| n * 1000 + number("_HLS_part").unwrap_or(999));
        Some(Asked { head: head.to_vec(), path: plain(path), titles: header("Icy-MetaData") == Some("1"), mark })
    }
}

/// A path without what stands for something else.
fn plain(path: &str) -> String {
    let b = path.as_bytes();
    let (mut out, mut i) = (Vec::with_capacity(b.len()), 0);
    while i < b.len() {
        let hex = |n: usize| b.get(i + n).and_then(|c| (*c as char).to_digit(16));
        match (b[i], hex(1), hex(2)) {
            (b'%', Some(h), Some(l)) => {
                out.push((h * 16 + l) as u8);
                i += 3;
            }
            (c, ..) => {
                out.push(c);
                i += 1;
            }
        }
    }
    String::from_utf8_lossy(&out).into_owned()
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::stock::{File, Piece};
    use crate::{Arrival, Doors};
    use std::collections::BTreeMap;
    use std::sync::mpsc::{Receiver, channel};

    /// A reel where every piece says its number.
    fn stock(pieces: i64, marks: &[i64]) -> Stock {
        let piece = |n: i64| Piece { at: n * SECOND / 10, data: format!("<{n}>").into_bytes(), title: format!("t{n}") };
        let reel = Reel {
            head: "HEAD".into(),
            titled: "TITLED".into(),
            before: (-100..0).map(piece).collect(),
            pieces: (0..pieces).map(piece).collect(),
            opens: BTreeMap::from([(0, b"OPEN".to_vec())]),
            marks: marks.to_vec(),
        };
        let file = |from: i64, until: i64, mark: i64| File {
            path: "/hls/demo/live.m3u8".into(),
            kind: "x".into(),
            from: from * SECOND / 10,
            until: until * SECOND / 10,
            mark,
            data: format!("list {mark}").into(),
        };
        Stock {
            station: "demo".into(),
            main: "demo/a".into(),
            began: Time::now(),
            reels: BTreeMap::from([("demo/a".into(), reel)]),
            files: vec![file(0, 5, 1000), file(5, 0, 2000)],
            marks: marks.iter().map(|m| m * SECOND / 10).collect(),
            ..Default::default()
        }
    }

    struct Scene {
        porter: Arc<Porter>,
        doors: Arc<Doors>,
        from: Receiver<Arrival>,
    }

    fn scene(name: &str) -> Scene {
        let at = std::env::temp_dir().join(format!("porter-{}-{name}", std::process::id()));
        let porter = Arc::new(Porter::default());
        porter.wait_at(&at).unwrap();
        let doors = Arc::new(Doors::knock_at(&at).unwrap());
        let (to, from) = channel();
        let d = doors.clone();
        std::thread::spawn(move || d.run(|a| drop(to.send(a))));
        Scene { porter, doors, from }
    }

    fn pair() -> (TcpStream, TcpStream) {
        let l = TcpListener::bind("127.0.0.1:0").unwrap();
        let a = TcpStream::connect(l.local_addr().unwrap()).unwrap();
        a.set_read_timeout(Some(Duration::from_secs(5))).unwrap();
        (a, l.accept().unwrap().0)
    }

    fn until(c: &mut TcpStream, what: &str) -> String {
        let mut all = vec![];
        while !String::from_utf8_lossy(&all).contains(what) {
            let mut b = [0; 1000];
            let n = c.read(&mut b).unwrap();
            assert!(n > 0, "closed after {}", String::from_utf8_lossy(&all));
            all.extend_from_slice(&b[..n]);
        }
        String::from_utf8(all).unwrap()
    }

    #[test]
    fn a_listener_goes_and_comes_back_without_losing_a_piece() {
        let s = scene("back");
        s.porter.put(stock(40, &[8, 30]));
        let (mut player, conn) = pair();
        let note = serde_json::json!({ "record": 7 });
        s.doors.keep(&Listener { station: "demo".into(), mount: "demo/a".into(), bytes: 100, note: note.clone(), ..Default::default() }, &conn).unwrap();
        drop(conn);
        s.doors.give_back("demo", 0).unwrap();
        let Arrival::Back(l, c) = s.from.recv_timeout(Duration::from_secs(5)).unwrap() else { panic!() };
        let heard: String = (0..8).map(|n| format!("<{n}>")).collect();
        assert_eq!((l.note, l.bytes, l.new), (note, 100 + heard.len() as i64, false));
        TcpStream::from(c).write_all(b"rest").unwrap();
        assert_eq!(until(&mut player, "rest"), heard + "rest");
        assert!(matches!(s.from.recv_timeout(Duration::from_secs(5)), Ok(Arrival::All(name)) if name == "demo"));
        assert!(s.porter.state().rooms.is_empty());
        // Nobody is there any more: it says so at once.
        s.doors.give_back("demo", 0).unwrap();
        assert!(matches!(s.from.recv_timeout(Duration::from_secs(5)), Ok(Arrival::All(_))));
    }

    #[test]
    fn who_arrives_meanwhile_is_served_from_the_stock() {
        let s = scene("meanwhile");
        s.doors.attach().unwrap();
        s.porter.put(stock(400, &[300]));
        let door = TcpListener::bind("127.0.0.1:0").unwrap();
        let at = door.local_addr().unwrap();
        let me = s.porter.clone();
        std::thread::spawn(move || me.answer_at(STREAM, &door));
        let ask = |head: &str| {
            let mut c = TcpStream::connect(at).unwrap();
            c.set_read_timeout(Some(Duration::from_secs(5))).unwrap();
            c.write_all(head.as_bytes()).unwrap();
            c
        };
        let mut player = ask("GET /listen/demo/a?x=1 HTTP/1.1\r\nHost: x\r\n\r\n");
        let got = until(&mut player, "<3>");
        assert!(got.starts_with("HEAD<-") && got.contains("<-1><0><1>"), "{got}");
        let mut titled = ask("GET /demo%2Fa HTTP/1.0\r\nicy-metadata: 1\r\n\r\n");
        assert!(until(&mut titled, "<1>").starts_with("TITLED"));
        let mut list = ask("GET /hls/demo/live.m3u8?_HLS_msn=2&_HLS_part=0 HTTP/1.1\r\n\r\n");
        let began = Instant::now();
        assert!(until(&mut list, "list").ends_with("list 2000"));
        assert!(began.elapsed() < Duration::from_secs(2));
        assert!(until(&mut ask("GET /hls/demo/no HTTP/1.1\r\n\r\n"), "close").starts_with("HTTP/1.1 404"));
        // What is not about that station goes to OpenRegia, which hears the request from the beginning.
        let _page = ask("GET /other HTTP/1.1\r\n\r\n");
        let Ok(Arrival::In(STREAM, c)) = s.from.recv_timeout(Duration::from_secs(5)) else { panic!() };
        assert!(until(&mut TcpStream::from(c), "other").starts_with("GET /other"));
        // They go back with what they had asked.
        s.doors.give_back("demo", -1).unwrap();
        let Ok(Arrival::Back(l, _)) = s.from.recv_timeout(Duration::from_secs(5)) else { panic!() };
        assert!(l.new && l.asked.starts_with(b"GET /"));
    }

    #[test]
    fn with_nobody_back_it_begins_again_and_silence_has_an_end() {
        let s = scene("again");
        let mut long = stock(130, &[5]);
        long.began = long.began.plus(-12.0);
        s.porter.put(long);
        let (mut player, conn) = pair();
        let l = Listener { station: "demo".into(), mount: "demo/a".into(), ..Default::default() };
        s.doors.keep(&l, &conn).unwrap();
        assert!(until(&mut player, "<7>").contains("<7>"));
        let got = until(&mut player, "<129><5>");
        assert!(got.contains("<129><5>"), "{got}");
        let (_quiet, conn) = pair();
        s.doors.keep(&Listener { mount: "demo/none".into(), ..l }, &conn).unwrap();
        s.doors.give_held("demo").unwrap();
        assert!(matches!(s.from.recv_timeout(Duration::from_secs(5)), Ok(Arrival::Back(l, _)) if l.held));
    }
}
