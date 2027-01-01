//! Who is listening: everybody in one list, whoever serves them.

use crate::Tell;
use crate::mount::Mount;
use base::Time;
use porter::{Listener, Titles};
use rustix::fd::{AsFd, OwnedFd};
use rustix::net::{Shutdown, shutdown};
use std::collections::HashMap;
use std::sync::atomic::{AtomicBool, AtomicI64, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use wire::{News, Present, Visitor};

pub struct Person {
    pub visitor: Visitor,
    pub since: i64,
    pub bytes: AtomicU64,
    pub heard: AtomicI64,
    /// Milliseconds of the file they heard first.
    pub before: AtomicI64,
    pub record: AtomicI64,
    pub sent_away: AtomicBool,
    socket: OwnedFd,
}

#[derive(Default)]
pub struct People(Mutex<HashMap<u64, Arc<Person>>>);

impl People {
    /// Writes down somebody who has just arrived.
    pub fn enter(&self, visitor: Visitor, socket: &OwnedFd) -> std::io::Result<Arc<Person>> {
        let b = visitor.back.as_deref().cloned().unwrap_or_default();
        let p = Arc::new(Person {
            since: if b.since > 0 { b.since } else { Time::now().millis() },
            bytes: AtomicU64::new(b.bytes),
            heard: AtomicI64::new(b.heard),
            before: AtomicI64::new(0),
            record: AtomicI64::new(b.record),
            sent_away: AtomicBool::new(false),
            socket: socket.try_clone()?,
            visitor,
        });
        self.0.lock().unwrap().insert(p.visitor.id, p.clone());
        Ok(p)
    }

    pub fn find(&self, id: u64) -> Option<Arc<Person>> {
        self.0.lock().unwrap().get(&id).cloned()
    }

    /// Somebody else looks after them now.
    pub fn forget(&self, p: &Person) {
        self.0.lock().unwrap().remove(&p.visitor.id);
    }

    pub fn leave(&self, p: &Person, slow: bool, tell: &Tell) {
        if self.0.lock().unwrap().remove(&p.visitor.id).is_some() {
            tell.note(News::Gone { id: p.visitor.id, record: p.record.load(Ordering::Relaxed), bytes: p.bytes.load(Ordering::Relaxed), slow });
        }
    }

    pub fn send_away(&self, id: u64) {
        if let Some(p) = self.0.lock().unwrap().get(&id) {
            p.send_away();
        }
    }

    pub fn recorded(&self, id: u64, record: i64) -> bool {
        self.0.lock().unwrap().get(&id).map(|p| p.record.store(record, Ordering::Relaxed)).is_some()
    }

    /// Which moment of the broadcast the player with this tag heard first, in milliseconds. The others follow from there.
    pub fn heard(&self, tag: &str) -> i64 {
        let all = self.0.lock().unwrap();
        let p = all.values().find(|p| !tag.is_empty() && p.visitor.tag == tag && p.heard.load(Ordering::Relaxed) > 0);
        p.map_or(0, |p| p.heard.load(Ordering::Relaxed) - p.before.load(Ordering::Relaxed))
    }

    pub fn present(&self) -> Vec<Present> {
        self.0
            .lock()
            .unwrap()
            .values()
            .map(|p| Present {
                visitor: p.visitor.clone(),
                since: p.since,
                bytes: p.bytes.load(Ordering::Relaxed),
                heard: p.heard.load(Ordering::Relaxed),
                record: p.record.load(Ordering::Relaxed),
            })
            .collect()
    }
}

impl Person {
    /// Another part of OpenRegia, which does not count.
    pub fn nobody(socket: &OwnedFd) -> Person {
        let socket = socket.try_clone().expect("there is always room for one more file");
        Person {
            visitor: Visitor::default(),
            since: 0,
            bytes: AtomicU64::new(0),
            heard: AtomicI64::new(0),
            before: AtomicI64::new(0),
            record: AtomicI64::new(0),
            sent_away: AtomicBool::new(false),
            socket,
        }
    }

    /// How they are remembered while OpenRegia is replaced. `waits`: they are in the past, at this moment, and wait in silence.
    pub fn listener(&self, station: &str, mount: &Mount, titles: Option<Titles>, waits: Option<i64>) -> Listener {
        let (v, outside) = (&self.visitor, mount.want().from.is_some());
        let from = waits.unwrap_or(if outside { 0 } else { self.heard.load(Ordering::Relaxed) - self.before.load(Ordering::Relaxed) });
        let name = format!("{station}/{}", mount.name);
        let note = serde_json::json!({
            "record": self.record.load(Ordering::Relaxed), "tag": v.tag, "ip": v.ip, "agent": v.agent,
            "started": Time::from_millis(self.since), "from": from, "bytes": self.bytes.load(Ordering::Relaxed), "mount": name, "pieces": false,
        });
        Listener {
            station: station.into(),
            mount: name,
            titled: titles.is_some(),
            titles: titles.unwrap_or_default(),
            held: waits.is_some() || outside,
            note,
            ..Default::default()
        }
    }

    /// Whoever writes to them notices at once.
    pub fn send_away(&self) {
        self.sent_away.store(true, Ordering::Relaxed);
        let _ = shutdown(self.socket.as_fd(), Shutdown::Both);
    }
}

/// Whether somebody else can go on writing to them. Those who come with TLS, or over HTTP/2, pass through OpenRegia.
pub fn direct(socket: &OwnedFd) -> bool {
    use rustix::net::AddressFamily;
    rustix::net::getsockname(socket).is_ok_and(|a| matches!(a.address_family(), AddressFamily::INET | AddressFamily::INET6))
}
