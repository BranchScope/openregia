//! The few listeners who do not follow the crowd: they hear something first, they went back in time, or they take only a part. Each has a
//! thread, because they mostly wait.

use crate::Station;
use crate::crowd::Joining;
use crate::frame;
use crate::mount::{Mount, thread};
use crate::past::{Past, began};
use crate::people::{self, Person};
use porter::Titles;
use rustix::fd::{AsFd, OwnedFd};
use rustix::net::SendFlags;
use std::sync::Arc;
use std::sync::atomic::Ordering;
use std::time::{Duration, Instant};

/// How long a piece of a part waits before it leaves: by then it is known whether it still belongs to it.
const HOLD: i64 = 2000;

struct Guest {
    socket: OwnedFd,
    person: Arc<Person>,
    icy: Option<Titles>,
    until: Option<Instant>,
}

impl Guest {
    fn raw(&self, b: &[u8]) -> Result<(), ()> {
        let mut b = b;
        while !b.is_empty() {
            match rustix::net::send(self.socket.as_fd(), b, SendFlags::NOSIGNAL) {
                Ok(n) => b = &b[n..],
                Err(rustix::io::Errno::INTR) => {}
                Err(_) => return Err(()), // it left, or 30 seconds went by: see patience
            }
        }
        Ok(())
    }

    fn send(&mut self, b: &[u8], title: &str) -> Result<(), ()> {
        let mut b = b;
        while !b.is_empty() {
            let mut n = b.len();
            if let Some(icy) = &mut self.icy {
                if icy.left == 0 {
                    let block = icy.block(title);
                    self.raw(&block)?;
                    continue;
                }
                n = n.min(icy.left);
                icy.left -= n;
            }
            self.raw(&b[..n])?;
            self.person.bytes.fetch_add(n as u64, Ordering::Relaxed);
            b = &b[n..];
        }
        Ok(())
    }

    /// Waits, unless they leave. A listener has nothing to say: if there is something to read, it is the end.
    fn wait(&self, long: Duration) -> Result<(), ()> {
        let end = Instant::now() + long;
        loop {
            if self.person.sent_away.load(Ordering::Relaxed) || self.until.is_some_and(|u| Instant::now() >= u) {
                return Err(());
            }
            let left = end.saturating_duration_since(Instant::now());
            if left.is_zero() {
                return Ok(());
            }
            let left = left.min(Duration::from_secs(1));
            let wait = rustix::event::Timespec { tv_sec: left.as_secs() as i64, tv_nsec: left.subsec_nanos() as _ };
            let mut f = [rustix::event::PollFd::new(&self.socket, rustix::event::PollFlags::RDHUP)];
            if rustix::event::poll(&mut f, Some(&wait)).is_ok_and(|n| n > 0) {
                return Err(());
            }
        }
    }
}

fn patience(socket: &OwnedFd) {
    let _ = rustix::net::sockopt::set_socket_timeout(socket, rustix::net::sockopt::Timeout::Send, Some(Duration::from_secs(30)));
}

/// Takes care of somebody who has just been let in.
pub fn receive(st: &Arc<Station>, socket: OwnedFd, person: Arc<Person>, mount: Arc<Mount>, hello: Vec<u8>) {
    let v = &person.visitor;
    let past = st.past().filter(|p| v.from > 0 && p.want.mount == mount.name);
    let icy = match &v.back {
        Some(b) => b.titled.then(|| b.titles.clone()),
        None => (v.icy && !mount.is_ogg()).then(Titles::default),
    };
    if past.is_none() && v.part.is_empty() && (v.intro.is_empty() || mount.is_ogg()) {
        st.crowd.join(Joining { socket, person, mount, hello, icy });
        return;
    }
    let st = st.clone();
    thread("listener", 128, move || {
        crate::limits::background(2);
        patience(&socket);
        let _ = rustix::io::ioctl_fionbio(&socket, false);
        let until = (person.visitor.most > 0.0).then(|| Instant::now() + base::time::seconds(person.visitor.most));
        let mut g = Guest { socket, person: person.clone(), icy, until };
        mount.users.fetch_add(1, Ordering::Relaxed);
        let result = g.raw(&hello).and_then(|()| match past {
            Some(p) => back(&st, &mut g, &p, &mount),
            None if !person.visitor.part.is_empty() => part(&st, &mut g, &mount),
            None => intro(&mut g, &mount),
        });
        mount.users.fetch_sub(1, Ordering::Relaxed);
        if result.is_ok() && !person.visitor.intro.is_empty() {
            st.crowd.join(Joining { socket: g.socket, person, mount, hello: vec![], icy: g.icy });
        } else {
            st.people.leave(&person, false, &st.tell);
        }
    });
}

/// Something to hear before the radio.
fn intro(g: &mut Guest, mount: &Mount) -> Result<(), ()> {
    let Ok(sound) = std::fs::read(&g.person.visitor.intro) else { return Ok(()) };
    let second = mount.want().kbps.max(64) as usize * 125;
    g.person.before.store((sound.len() * 1000 / second) as i64, Ordering::Relaxed);
    let mut rest = &sound[..];
    let mut n = (second as f64 * g.person.visitor.burst.max(1.0)) as usize;
    while !rest.is_empty() {
        let now;
        (now, rest) = rest.split_at(n.min(rest.len()));
        g.send(now, "")?;
        n = second;
        if !rest.is_empty() {
            g.wait(Duration::from_secs(1))?;
        }
    }
    Ok(())
}

/// The broadcast from a moment on, at the speed it had. Where the station was silent it goes straight on.
fn back(st: &Station, g: &mut Guest, past: &Past, mount: &Mount) -> Result<(), ()> {
    let mut n = past.find(g.person.visitor.from);
    let mut due = Instant::now() - base::time::seconds(if g.person.visitor.back.is_some() { 0.3 } else { g.person.visitor.burst.max(2.0) });
    let mut first = true;
    loop {
        // If it is gone, it was paused for too long: the player knows where it was, and asks again.
        let p = past.get(n).ok_or(())?;
        if let Some((doors, station)) = &*st.parted.lock().unwrap() {
            // OpenRegia is being replaced: they go on from here afterwards.
            if people::direct(&g.socket) && doors.keep(&g.person.listener(station, mount, g.icy.take(), Some(p.from)), &g.socket).is_ok() {
                st.people.forget(&g.person);
            }
            return Err(());
        }
        let b = p.read().map_err(|_| ())?;
        let mut b = &b[..];
        if first {
            g.person.heard.store(p.from, Ordering::Relaxed);
            b = &b[frame::first(b)..];
            first = false;
        }
        g.send(b, &p.title)?;
        due += Duration::from_millis((p.till - p.from).max(0) as u64);
        g.wait(due.saturating_duration_since(Instant::now()))?;
        n += 1;
    }
}

/// Only what goes on air between two moments. The second one is not known until it comes, so everything leaves a little later.
fn part(st: &Station, g: &mut Guest, mount: &Arc<Mount>) -> Result<(), ()> {
    let key = g.person.visitor.part.clone();
    let start = mount.wake(g.person.visitor.burst);
    if let Some(h) = &start.head {
        g.raw(&h.data)?;
    }
    let mut next = start.next;
    let mut begun = false;
    let mut quiet = Instant::now();
    loop {
        let (first, new) = mount.wait(next, Duration::from_secs(1));
        next = first + new.len() as u64;
        if new.is_empty() {
            g.wait(Duration::ZERO)?;
            if quiet.elapsed() > crate::mount::GRACE {
                return Err(());
            }
            continue;
        }
        quiet = Instant::now();
        for c in new {
            let (from, _) = st.part(&key);
            if c.till > 0 && c.till <= start.after || c.at <= from {
                continue;
            }
            let left = c.at + HOLD - base::Time::now().millis();
            if left > 0 {
                g.wait(Duration::from_millis(left as u64))?;
            }
            let (from, to) = st.part(&key);
            if from == 0 || to > 0 && c.at > to {
                return Err(());
            }
            let mut data = &c.data[..];
            if !begun {
                begun = true;
                g.person.heard.store(began(&c), Ordering::Relaxed);
                if !mount.is_ogg() {
                    data = &data[frame::first(data)..];
                }
            }
            g.send(data, &c.shown.text)?;
        }
    }
}

/// Gives the sound to another part of OpenRegia, which does not count as a listener.
pub fn tap(st: &Arc<Station>, socket: OwnedFd, what: wire::Tap, past: f64) {
    let st = st.clone();
    thread("tap", 512, move || {
        patience(&socket);
        let _ = rustix::io::ioctl_fionbio(&socket, false);
        let nobody = Arc::new(Person::nobody(&socket));
        let mut g = Guest { socket, person: nobody, icy: None, until: None };
        let _ = match what {
            wire::Tap::Samples => samples(&st, &mut g, past),
            wire::Tap::Calls => st.calls.serve(&st, |b| g.raw(b)),
            wire::Tap::Mount(name) => match st.mount(&name) {
                Some(m) => {
                    m.users.fetch_add(1, Ordering::Relaxed);
                    let r = pieces(&mut g, &m, past);
                    m.users.fetch_sub(1, Ordering::Relaxed);
                    r
                }
                None => Err(()),
            },
        };
    });
}

fn samples(st: &Station, g: &mut Guest, past: f64) -> Result<(), ()> {
    let mut next = st.master.place() - sound::frames(past) as i64;
    let mut quiet = Instant::now();
    loop {
        let blocks = st.master.read(next, next + 1, Duration::from_secs(1));
        if blocks.is_empty() {
            g.wait(Duration::ZERO)?;
            if quiet.elapsed() > Duration::from_secs(30) {
                return Err(()); // the station stopped
            }
            continue;
        }
        quiet = Instant::now();
        for b in blocks {
            g.raw(sound::bytes_of(&b.pcm))?;
            next = b.till();
        }
    }
}

fn pieces(g: &mut Guest, m: &Arc<Mount>, past: f64) -> Result<(), ()> {
    let start = m.wake(past);
    if let Some(h) = &start.head {
        g.raw(&h.data)?;
    }
    let (mut next, mut quiet) = (start.next, Instant::now());
    loop {
        let (first, new) = m.wait(next, Duration::from_secs(1));
        next = first + new.len() as u64;
        if new.is_empty() {
            g.wait(Duration::ZERO)?;
            if quiet.elapsed() > Duration::from_secs(30) {
                return Err(());
            }
            continue;
        }
        quiet = Instant::now();
        for c in new.iter().filter(|c| c.till == 0 || c.till > start.after || c.head) {
            g.raw(&c.data)?;
        }
    }
}
