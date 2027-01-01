//! Who is listening, and to which address. The sound goes out from the process of the station: here people are counted, let in, and
//! written down.

use crate::away::Guest as Gone;
use crate::together::{Guest, SECOND, THERE};
use crate::{App, Noted, Result, agent, clean, clip, hash_token, refuse};
use base::Time;
use data::Listener;
use sha1::{Digest, Sha1};
use std::collections::{BTreeMap, HashMap, HashSet};
use std::net::IpAddr;
use std::sync::atomic::{AtomicI64, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};
use wire::{MountState, Order, Present, Visitor};

/// Whoever stops asking for pieces of the automatic quality is gone after this.
const HLS_GONE: Duration = Duration::from_secs(40);
/// Whoever changes the name of the player at every request would look like a crowd.
const HLS_PER_IP: usize = 60;
/// When many come or go together, the news is one.
const TOLD: Duration = Duration::from_millis(200);

#[derive(Clone, Copy, Debug, Default, PartialEq, serde::Serialize)]
pub struct Counts {
    pub total: i64,
    pub unique: i64,
}

/// Somebody who listens.
#[derive(Debug)]
pub struct Client {
    pub id: u64,
    /// The name of the address, or of the quality.
    pub mount: String,
    /// stream, hls
    pub kind: &'static str,
    pub ip: String,
    pub agent: String,
    /// The same person, as far as we can tell.
    pub hash: String,
    pub started: Time,
    pub bytes: AtomicI64,
    /// Chosen by the player, to ask where it is.
    pub tag: String,
    record: AtomicI64,
    seen: Mutex<Instant>,
}

#[derive(Default)]
struct Crowd {
    met: bool,
    people: BTreeMap<u64, Arc<Client>>,
    hls: HashMap<String, Arc<Client>>,
    /// Who listens from the second server.
    there: BTreeMap<u64, Arc<Client>>,
    /// Who is with the carrier, while the station comes back from an update.
    elsewhere: Vec<Arc<Client>>,
    /// They take the pieces from there too.
    waits: bool,
    away: HashSet<String>, // sent away from the automatic quality
    mounts: HashMap<String, MountState>,
    count: Option<(Counts, Arc<HashMap<String, Counts>>)>,
    what: Vec<&'static str>, // since the last time everybody was told
    hls_out: Arc<base::rate::Meter>,
}

#[derive(Default)]
pub struct Hub {
    all: Mutex<HashMap<i64, Crowd>>,
    last: AtomicU64,
}

pub fn hash_of(ip: &str, agent: &str) -> String {
    hex::encode(Sha1::digest(format!("{ip}\0{agent}")))
}

impl Client {
    pub(crate) fn new(id: u64, hash: String, mount: String, ip: String, agent: String, started: Time, bytes: i64) -> Client {
        let (record, seen) = (AtomicI64::new(0), Mutex::new(Instant::now()));
        Client { id, mount, kind: "stream", ip, agent, hash, started, bytes: AtomicI64::new(bytes), tag: String::new(), record, seen }
    }

    /// Somebody that the program before this one knew.
    #[allow(clippy::too_many_arguments)]
    pub(crate) fn known(mount: String, pieces: bool, ip: String, agent: String, tag: String, started: Time, bytes: i64, record: i64) -> Client {
        let kind = if pieces { "hls" } else { "stream" };
        Client { kind, tag, record: AtomicI64::new(record), ..Client::new(0, hash_of(&ip, &agent), mount, ip, agent, started, bytes) }
    }

    /// For one tap Safari opens the address twice, on iPhones and on Macs, and keeps both: they are one listener.
    pub(crate) fn record(&self) -> i64 {
        self.record.load(Ordering::Relaxed)
    }

    fn group(&self) -> Option<(&str, &str, &str)> {
        (!self.tag.is_empty()).then_some((&self.mount, &self.ip, &self.tag))
    }
}

impl Crowd {
    /// Each listener once.
    fn each(&self) -> Vec<&Arc<Client>> {
        let mut seen = HashSet::new();
        let here = self.people.values().filter(|c| c.tag != SECOND && c.group().is_none_or(|g| seen.insert(g)));
        here.chain(self.hls.values()).chain(self.there.values()).chain(&self.elsewhere).collect()
    }

    fn count(&mut self) -> (Counts, Arc<HashMap<String, Counts>>) {
        if self.count.is_none() {
            let (mut per, mut who, mut all) = (HashMap::<String, (i64, HashSet<&str>)>::new(), HashSet::new(), 0);
            for c in self.each() {
                all += 1;
                who.insert(&*c.hash);
                let m = per.entry(c.mount.clone()).or_default();
                m.0 += 1;
                m.1.insert(&c.hash);
            }
            let per = per.into_iter().map(|(k, (total, who))| (k, Counts { total, unique: who.len() as i64 })).collect();
            let all = Counts { total: all, unique: who.len() as i64 };
            self.count = Some((all, Arc::new(per)));
        }
        self.count.clone().unwrap()
    }
}

impl Hub {
    fn with<T>(&self, station: i64, f: impl FnOnce(&mut Crowd) -> T) -> T {
        f(self.all.lock().unwrap().entry(station).or_default())
    }

    /// The process of this station said who is there.
    pub(crate) fn met(&self, station: i64) -> bool {
        self.with(station, |c| c.met)
    }

    pub(crate) fn meet(&self, station: i64, present: Vec<Present>, mounts: Vec<MountState>) {
        let most = present.iter().map(|p| p.visitor.id).max().unwrap_or(0);
        self.last.fetch_max(most, Ordering::Relaxed);
        self.with(station, |c| {
            c.met = true;
            c.people = present
                .into_iter()
                .filter(|p| !p.visitor.pretend)
                .map(|p| {
                    let v = p.visitor;
                    let x = Client {
                        id: v.id,
                        kind: "stream",
                        hash: hash_of(&v.ip, &v.agent),
                        mount: v.mount,
                        ip: v.ip,
                        agent: v.agent,
                        tag: v.tag,
                        started: Time::from_millis(p.since),
                        bytes: AtomicI64::new(p.bytes as i64),
                        record: AtomicI64::new(p.record),
                        seen: Mutex::new(Instant::now()),
                    };
                    (v.id, Arc::new(x))
                })
                .collect();
            c.mounts = mounts.into_iter().map(|m| (m.name.clone(), m)).collect();
            c.count = None;
        });
    }

    /// The process is gone, and the listeners with it.
    pub(crate) fn lose(&self, station: i64) -> Vec<Arc<Client>> {
        self.with(station, |c| {
            (c.met, c.count) = (false, None);
            c.mounts.clear();
            std::mem::take(&mut c.people).into_values().collect()
        })
    }

    pub(crate) fn mount_is(&self, station: i64, m: MountState) {
        self.with(station, |c| c.mounts.insert(m.name.clone(), m));
    }

    /// How an address of a station is doing.
    pub fn mount(&self, station: i64, name: &str) -> Option<MountState> {
        self.with(station, |c| c.mounts.get(name).cloned())
    }

    pub fn count(&self, station: i64) -> Counts {
        self.with(station, |c| c.count().0)
    }

    /// Those who take the sound from this server, without the ones of the second.
    pub(crate) fn here(&self, station: i64) -> i64 {
        self.with(station, |c| c.count().0.total - c.there.len() as i64)
    }

    /// Who is with the carrier now. It tells who was.
    pub(crate) fn elsewhere(&self, station: i64, now: Vec<Client>) -> Vec<Arc<Client>> {
        self.with(station, |c| {
            let (mut pieces, mut l) = (vec![], vec![]);
            for mut x in now {
                x.id = self.last.fetch_add(1, Ordering::Relaxed) + 1;
                if x.kind == "hls" { pieces.push(Arc::new(x)) } else { l.push(Arc::new(x)) }
            }
            c.waits = !pieces.is_empty() || !l.is_empty();
            c.hls.extend(pieces.into_iter().map(|x| (x.hash.clone(), x)));
            c.count = None;
            std::mem::replace(&mut c.elsewhere, l)
        })
    }

    /// The station has its listeners back, or is about to.
    pub(crate) fn here_again(&self, station: i64) {
        self.with(station, |c| {
            c.waits = false;
            c.hls.values().for_each(|x| *x.seen.lock().unwrap() = Instant::now());
        });
    }

    pub(crate) fn comes_back(&self, station: i64, g: &Gone) {
        self.with(station, |c| {
            if let Some(i) = c.elsewhere.iter().position(|x| g.is(x)) {
                c.elsewhere.remove(i);
                c.count = None;
            }
        });
    }

    pub(crate) fn guests_by_pieces(&self, station: i64, name: &str) -> Vec<Gone> {
        self.with(station, |c| c.hls.values().map(|x| Gone::of(x, name)).collect())
    }

    /// Who listens from the second server now. It tells who came, and who left.
    pub(crate) fn there(&self, station: i64, now: Vec<Guest>) -> (Vec<Arc<Client>>, Vec<Arc<Client>>) {
        self.with(station, |c| {
            let (mut came, mut old) = (vec![], std::mem::take(&mut c.there));
            for g in now {
                let id = g.id | THERE;
                let x = match old.remove(&id).filter(|x| x.started == g.since) {
                    Some(x) => {
                        x.bytes.store(g.bytes, Ordering::Relaxed);
                        x
                    }
                    None => {
                        let x = g.client();
                        came.push(x.clone());
                        x
                    }
                };
                c.there.insert(id, x);
            }
            c.count = None;
            (came, old.into_values().collect())
        })
    }

    pub fn per_mount(&self, station: i64) -> Arc<HashMap<String, Counts>> {
        self.with(station, |c| c.count().1)
    }

    pub fn clients(&self, station: i64) -> Vec<Arc<Client>> {
        self.with(station, |c| c.each().into_iter().cloned().collect())
    }

    /// What the automatic quality takes of the connection.
    pub fn hls_out(&self, station: i64) -> base::rate::Reading {
        self.with(station, |c| c.hls_out.clone()).read()
    }
}

/// Tells whether an address is in a list of addresses and networks.
pub fn match_ip(rules: &[String], ip: &str) -> bool {
    let Ok(ip) = ip.parse::<IpAddr>().map(|i| i.to_canonical()) else { return false };
    rules.iter().map(|r| r.trim()).any(|r| match r.parse::<ipnet::IpNet>() {
        Ok(n) => n.contains(&ip),
        Err(_) => r.parse::<IpAddr>().is_ok_and(|x| x.to_canonical() == ip),
    })
}

impl App {
    pub(crate) fn crowd(&self, station: i64) -> Counts {
        self.hub.count(station)
    }

    /// Whether somebody may listen to a station.
    pub fn may_listen(&self, station: i64, ip: &str, player: &str) -> Result<()> {
        let e = self.engine(station);
        let st = e.st();
        let r = &st.access;
        if !r.allowed_ips.is_empty() && !match_ip(&r.allowed_ips, ip) || match_ip(&r.banned_ips, ip) {
            refuse!("listening_isnt_allowed_from_this_address");
        }
        if e.refuses(player) {
            refuse!("this_player_isnt_allowed");
        }
        if !r.banned_countries.is_empty() {
            let c = self.geo.look(ip).country;
            if !c.is_empty() && r.banned_countries.contains(&c) {
                refuse!("listening_isnt_available_in_your_country");
            }
        }
        if st.max_listeners > 0 && self.crowd(station).total >= st.max_listeners {
            refuse!("the_station_has_reached_its_maximum");
        }
        if !e.has_bandwidth() {
            refuse!("the_station_has_reached_its_maximum");
        }
        Ok(())
    }

    /// Lets somebody in: from now on they are in the hands of the station. The bytes are the beginning of what they receive.
    pub fn welcome(&self, station: i64, mut v: Visitor, head: Vec<u8>, socket: std::os::fd::OwnedFd) -> bool {
        let e = self.engine(station);
        v.id = self.hub.last.fetch_add(1, Ordering::Relaxed) + 1;
        v.spot = self.geo.look(&v.ip).spot();
        if v.pretend {
            return e.process().is_some_and(|p| p.give(&Order::Listen(v), head, socket)); // it is nobody
        }
        let Some((c, first)) = self.let_in(station, v, head, socket) else { return false };
        if first {
            self.arrived(station, c);
        }
        true
    }

    /// The same for a person, without telling anybody. It says whether they are somebody new: the same player may connect twice.
    pub(crate) fn let_in(&self, station: i64, mut v: Visitor, head: Vec<u8>, socket: std::os::fd::OwnedFd) -> Option<(Arc<Client>, bool)> {
        let e = self.engine(station);
        if v.id == 0 {
            v.id = self.hub.last.fetch_add(1, Ordering::Relaxed) + 1;
            v.spot = self.geo.look(&v.ip).spot();
        }
        let b = v.back.as_deref().cloned().unwrap_or_default();
        let c = Arc::new(Client {
            id: v.id,
            mount: v.mount.clone(),
            kind: "stream",
            hash: hash_of(&v.ip, &v.agent),
            ip: v.ip.clone(),
            agent: v.agent.clone(),
            started: if b.since > 0 { Time::from_millis(b.since) } else { Time::now() },
            bytes: AtomicI64::new(b.bytes as i64),
            tag: v.tag.clone(),
            record: AtomicI64::new(b.record),
            seen: Mutex::new(Instant::now()),
        });
        let first = self.hub.with(station, |x| {
            let first = c.tag != SECOND && c.group().is_none_or(|g| !x.people.values().any(|o| o.group() == Some(g)));
            x.people.insert(c.id, c.clone());
            x.count = None;
            first
        });
        if !e.process().is_some_and(|p| p.give(&Order::Listen(v), head, socket)) {
            self.hub.with(station, |x| {
                x.people.remove(&c.id);
                x.count = None;
            });
            return None;
        }
        Some((c, first))
    }

    /// Writes down a new listener, and tells whoever wants to know.
    pub(crate) fn arrived(&self, station: i64, c: Arc<Client>) {
        self.crowd_changed(station, "listener_gained");
        let s = self.settings();
        if s.analytics_level == "none" || self.passive() {
            return;
        }
        let me = self.arc();
        tokio::spawn(async move {
            let mut l = me.describe(station, &c);
            if s.analytics_level == "anonymous" {
                // Another number every day, and no address.
                let day = jiff::ZonedDateTime::now().strftime("%Y-%m-%d").to_string();
                (l.ip, l.city, l.lat, l.lon) = (String::new(), String::new(), 0.0, 0.0);
                l.hash = hash_token(&format!("{}{}{day}", c.hash, s.secret))[..40].into();
            }
            if me.db.insert(&mut l).await.noted("a listener is not written down").is_some() {
                c.record.store(l.id, Ordering::Relaxed);
                if c.kind == "stream" {
                    me.engine(station).order(&Order::Recorded { id: c.id, record: l.id });
                }
            }
        });
    }

    /// Somebody left. With a row and no person: they left before they were written down.
    pub(crate) fn gone(&self, station: i64, id: u64, record: i64, bytes: u64) {
        let (c, last) = self.hub.with(station, |x| {
            let c = x.people.remove(&id);
            x.count = None;
            let last = c.as_ref().is_some_and(|c| c.tag != SECOND && c.group().is_none_or(|g| !x.people.values().any(|o| o.group() == Some(g))));
            (c, last)
        });
        if let Some(c) = &c {
            c.bytes.store(bytes as i64, Ordering::Relaxed);
            if last {
                self.crowd_changed(station, "listener_lost");
            }
        }
        let record = if record != 0 { record } else { c.as_ref().map_or(0, |c| c.record.load(Ordering::Relaxed)) };
        if record != 0 {
            let bytes = c.map_or(bytes as i64, |c| c.bytes.load(Ordering::Relaxed));
            self.close_listener(record, bytes);
        }
    }

    pub(crate) fn close_listener(&self, record: i64, bytes: i64) {
        let me = self.arc();
        tokio::spawn(async move {
            me.db.run("UPDATE listeners SET ended_at = now(), bytes = $2 WHERE id = $1", &[&record, &bytes]).await.noted("the end of a listener");
        });
    }

    /// Tells everybody how many people listen, a moment later.
    pub(crate) fn crowd_changed(&self, station: i64, what: &'static str) {
        let soon = self.hub.with(station, |c| {
            let soon = !c.what.is_empty(); // somebody is about to tell it
            if !c.what.contains(&what) {
                c.what.push(what);
            }
            soon
        });
        if soon {
            return;
        }
        let me = self.arc();
        tokio::spawn(async move {
            tokio::time::sleep(TOLD).await;
            let what = me.hub.with(station, |c| std::mem::take(&mut c.what));
            me.bus.tell(station, "listeners", &me.crowd(station), true);
            for t in what.into_iter().filter(|_| !me.passive()) {
                me.fire(station, t, None).await;
            }
        });
    }

    fn describe(&self, station: i64, c: &Client) -> Listener {
        let (g, a) = (self.geo.look(&c.ip), agent(&c.agent));
        Listener {
            station_id: station,
            mount: c.mount.clone(),
            kind: c.kind.into(),
            ip: c.ip.clone(),
            hash: c.hash.clone(),
            user_agent: clip(&clean(&c.agent), 400).into(),
            client: a.client,
            os: a.os,
            device: a.device.into(),
            country: g.country,
            region: g.region,
            city: g.city,
            lat: g.lat,
            lon: g.lon,
            started_at: c.started,
            ..Default::default()
        }
    }

    /// Asks how much each has received: the process of the station knows it.
    pub(crate) async fn weigh(&self, station: i64) {
        if let Some((l, _)) = self.engine(station).ask::<Vec<Present>>(&wire::Question::Present).await {
            self.hub.with(station, |c| {
                for p in l {
                    if let Some(x) = c.people.get(&p.visitor.id) {
                        x.bytes.store(p.bytes as i64, Ordering::Relaxed);
                    }
                }
            });
        }
    }

    /// Who is connected right now.
    pub async fn live_listeners(&self, station: i64) -> Vec<Listener> {
        self.weigh(station).await;
        let anonymous = self.settings().analytics_level != "full";
        let mut out: Vec<Listener> = (self.hub.clients(station).iter())
            .map(|c| {
                let mut l = self.describe(station, c);
                (l.id, l.bytes, l.seconds) = (c.id as i64, c.bytes.load(Ordering::Relaxed), c.started.ago());
                if anonymous {
                    l.ip.clear();
                }
                l
            })
            .collect();
        out.sort_by_key(|l| l.started_at);
        out
    }

    /// Sends a listener away, with all the connections they have.
    pub fn kick_listener(&self, station: i64, id: u64) -> bool {
        let ids: Vec<u64> = self.hub.with(station, |x| {
            let away = &mut x.away;
            if x.hls.iter().any(|(k, c)| c.id == id && away.insert(k.clone())) {
                return vec![0];
            }
            if x.there.contains_key(&id) {
                self.send_from_there(station, id);
                return vec![0];
            }
            let Some(c) = x.people.get(&id) else { return vec![] };
            let all = c.group().map(|g| x.people.values().filter(|o| o.group() == Some(g)).map(|o| o.id).collect());
            all.unwrap_or_else(|| vec![id])
        });
        ids == [0] || !ids.is_empty() && self.engine(station).order(&Order::Send(ids))
    }

    /// Somebody took a piece of the automatic quality.
    pub fn touch_hls(&self, station: i64, name: &str, ip: &str, player: &str, bytes: i64) -> Result<()> {
        let k = hash_of(ip, player);
        let outside = ip.parse::<IpAddr>().is_ok_and(|a| !crate::outside::local(a));
        let (known, away) = self.hub.with(station, |x| {
            let c = x.hls.get(&k).or_else(|| {
                let mut same = x.hls.values().filter(|c| c.ip == ip);
                let one = same.next();
                one.filter(|_| outside && same.count() + 1 >= HLS_PER_IP)
            });
            (c.cloned(), x.away.contains(&k))
        });
        if away {
            return Err(crate::other("access revoked"));
        }
        let c = match known {
            Some(c) => c,
            None => {
                self.may_listen(station, ip, player)?;
                let c = Arc::new(Client {
                    id: self.hub.last.fetch_add(1, Ordering::Relaxed) + 1,
                    mount: name.into(),
                    kind: "hls",
                    ip: ip.into(),
                    agent: player.into(),
                    hash: k.clone(),
                    started: Time::now(),
                    bytes: AtomicI64::new(0),
                    tag: String::new(),
                    record: AtomicI64::new(0),
                    seen: Mutex::new(Instant::now()),
                });
                let new = self.hub.with(station, |x| {
                    let there = x.hls.entry(k).or_insert_with(|| c.clone()).clone();
                    x.count = None;
                    there
                });
                if Arc::ptr_eq(&new, &c) {
                    self.arrived(station, c.clone());
                }
                new
            }
        };
        *c.seen.lock().unwrap() = Instant::now();
        c.bytes.fetch_add(bytes, Ordering::Relaxed);
        self.hub.with(station, |x| x.hls_out.clone()).add(bytes as usize);
        Ok(())
    }

    /// Those who stopped asking for the automatic quality are gone.
    pub(crate) fn sweep_hls(&self) {
        let mut out = vec![];
        for (id, x) in self.hub.all.lock().unwrap().iter_mut().filter(|(_, x)| !x.waits) {
            let before = x.hls.len();
            x.hls.retain(|k, c| {
                let stays = c.seen.lock().unwrap().elapsed() < HLS_GONE;
                if !stays {
                    x.away.remove(k);
                    out.push((*id, c.clone()));
                }
                stays
            });
            if x.hls.len() != before {
                x.count = None;
            }
        }
        for (id, c) in out {
            self.crowd_changed(id, "listener_lost");
            let record = c.record.load(Ordering::Relaxed);
            if record != 0 {
                self.close_listener(record, c.bytes.load(Ordering::Relaxed));
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn lists_of_addresses() {
        let l = ["10.0.0.0/8".to_string(), " 2001:db8::1 ".into(), "192.0.2.7".into(), "nonsense".into()];
        for (ip, is) in
            [("10.2.3.4", true), ("::ffff:10.2.3.4", true), ("2001:db8::1", true), ("2001:db8::2", false), ("192.0.2.7", true), ("192.0.2.8", false), ("", false)]
        {
            assert_eq!(match_ip(&l, ip), is, "{ip}");
        }
    }

    #[test]
    fn those_of_the_second_server_are_counted_too() {
        let h = Hub::default();
        let g = |id, ip: &str| Guest { id, mount: "radio.mp3".into(), ip: ip.into(), since: Time::from_millis(5), ..Default::default() };
        let (came, left) = h.there(1, vec![g(1, "192.0.2.1"), g(2, "192.0.2.2")]);
        assert_eq!((came.len(), left.len(), h.count(1).total, h.here(1)), (2, 0, 2, 0));
        let (came, left) = h.there(1, vec![g(2, "192.0.2.2"), g(3, "192.0.2.3")]);
        assert_eq!((came.len(), left.len(), h.count(1).total), (1, 1, 2));
        assert_eq!((came[0].id, left[0].id), (THERE | 3, THERE | 1));
        assert_eq!(h.per_mount(1)["radio.mp3"].unique, 2);
        assert_eq!((h.there(1, vec![]).1.len(), h.count(1).total), (2, 0));
    }

    #[test]
    fn two_connections_of_the_same_player_are_one_listener() {
        let mut x = Crowd::default();
        let one = |id, mount: &str, ip: &str, tag: &str| Client {
            id,
            mount: mount.into(),
            kind: "stream",
            ip: ip.into(),
            agent: "a".into(),
            hash: hash_of(ip, "a"),
            started: Time::now(),
            bytes: AtomicI64::new(0),
            tag: tag.into(),
            record: AtomicI64::new(0),
            seen: Mutex::new(Instant::now()),
        };
        for c in [one(1, "a.mp3", "1.1.1.1", "x"), one(2, "a.mp3", "1.1.1.1", "x"), one(3, "a.mp3", "1.1.1.1", ""), one(4, "b.mp3", "1.1.1.2", "x")] {
            x.people.insert(c.id, Arc::new(c));
        }
        let (all, per) = x.count();
        assert_eq!((all, per["a.mp3"], per["b.mp3"]), (Counts { total: 3, unique: 2 }, Counts { total: 2, unique: 1 }, Counts { total: 1, unique: 1 }));
    }
}
