//! Guests of a live show. Each one has a line with this server, which passes on what the others send without opening it: see
//! `talk::hall`. Whoever hosts gives out a link, and the mixing happens on the host's desk. When that line does not work the sound goes
//! straight from browser to browser, and here pass only the few messages that let the two sides find each other. When the two networks do
//! not meet either, it comes here again, as binary messages.

use crate::ws::{self, Ear, Mouth, Said};
use crate::{Ctx, Fault, Table, bad, slow, studio};
use base64::prelude::{BASE64_STANDARD, Engine as _};
use bytes::Bytes;
use data::{GuestConsent, PhoneLine, Streamer, Time};
use futures_util::FutureExt;
use futures_util::future::BoxFuture;
use hmac::{Hmac, KeyInit, Mac};
use radio::consent::{GuestAnswer, Said as ToldBy};
use radio::{App, Noted, token};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use std::collections::HashMap;
use std::sync::{Arc, Mutex, Weak};
use std::time::{Duration, Instant};
use talk::hall::{Event, Hall, Layout, PHONES, Role, Seat};
use talk::phone::Call;
use tokio::sync::mpsc;
use tokio::task::AbortHandle;
use tokio::time::{interval_at, sleep};
use tokio_util::sync::CancellationToken;

const GUESTS: usize = 6;
/// The same link works again when the host comes back.
const ROOM: Duration = Duration::from_secs(12 * 3600);
/// A connection that drops may come back: until then nobody loses their place.
const AWAY: Duration = Duration::from_secs(25);
/// Letters: sound to and from the host begins with those of the guest.
const ID: usize = 16;
/// Bytes a second in one direction: twice what plain samples take.
const SOUND: usize = 120 << 10;

/// What travels between a guest and the host. The server reads only who it is for.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
struct Msg {
    #[serde(rename = "type")]
    what: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    id: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    name: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    data: Option<Value>,
    #[serde(skip_serializing)]
    user: String,
    #[serde(skip_serializing)]
    password: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    token: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    station: String,
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    on: bool,
    #[serde(skip_serializing_if = "String::is_empty")]
    key: String,
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    beside: bool,
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    phone: bool,
    /// The line with the server can be tried.
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    hall: bool,
    /// Each one is recorded on its own.
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    voices: bool,
    #[serde(skip_serializing)]
    n: usize,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    ice: Vec<Value>,
    /// What a guest answered before coming in.
    #[serde(skip_serializing)]
    consent: Option<GuestAnswer>,
    /// What opens the page with that answer.
    #[serde(skip_serializing_if = "String::is_empty")]
    code: String,
    /// The same answer, for the host.
    #[serde(skip_serializing_if = "Option::is_none")]
    said: Option<ToldBy>,
}

fn msg(what: &str) -> Msg {
    Msg { what: what.into(), ..Default::default() }
}

enum Out {
    Text(String),
    Sound(Bytes),
}

/// One of the connections.
struct Chair {
    out: mpsc::Sender<Out>,
    leave: CancellationToken,
    /// The last time they gave a sign.
    seen: Arc<Mutex<Instant>>,
}

impl Chair {
    fn new(to: Mouth) -> Arc<Chair> {
        let (out, mut rx) = mpsc::channel(256);
        let leave = CancellationToken::new();
        let seen = Arc::new(Mutex::new(Instant::now()));
        let (gone, answered) = (leave.clone(), seen.clone());
        tokio::spawn(async move {
            let patience = Duration::from_secs(20);
            let mut asked: Option<Instant> = None;
            let every = Duration::from_secs(25); // proxies close the connections where nothing passes
            let mut beat = interval_at(tokio::time::Instant::now() + every, every);
            loop {
                let fine = tokio::select! {
                    biased;
                    Some(m) = rx.recv() => put(&to, m).await,
                    _ = gone.cancelled() => break,
                    _ = beat.tick() => {
                        asked = Some(Instant::now());
                        to.ping().await
                    }
                    // A phone that went off says nothing.
                    _ = tokio::time::sleep_until((asked.unwrap_or_else(Instant::now) + patience).into()), if asked.is_some() => asked.take() < Some(*answered.lock().unwrap()),
                };
                if !fine {
                    gone.cancel();
                    return;
                }
            }
            to.close(false).await;
        });
        Arc::new(Chair { out, leave, seen })
    }

    fn send(&self, m: &Msg) {
        if self.out.try_send(Out::Text(serde_json::to_string(m).unwrap_or_default())).is_err() {
            self.leave.cancel(); // it does not read any more
        }
    }

    /// Hands on what a guest writes. However much they write, there is room for what the server has to say.
    fn pass(&self, m: &Msg) {
        if self.out.capacity() > self.out.max_capacity() / 2 {
            self.send(m);
        }
    }

    /// Passes a piece of audio on. Whoever falls behind loses some, instead of hearing everything late.
    fn sound(&self, b: Bytes) {
        if self.out.capacity() >= self.out.max_capacity() / 2 {
            let _ = self.out.try_send(Out::Sound(b));
        }
    }
}

async fn put(to: &Mouth, m: Out) -> bool {
    match m {
        Out::Text(s) => to.text(s).await,
        Out::Sound(b) => to.sound(b).await,
    }
}

/// A guest, or who sits beside the host. They stay the same person when their connection drops for a moment.
struct Person {
    id: String,
    name: String,
    /// Proves that it is them, when they come back.
    key: String,
    beside: bool,
    phone: bool,
    /// Of who is on the phone.
    number: String,
    /// What may be done with their voice, if the station asks.
    said: Option<ToldBy>,
    /// None while they are away.
    chair: Option<Arc<Chair>>,
    line: Option<Seat>,
    /// When their place is given away.
    late: Option<AbortHandle>,
    call: Option<Arc<Call>>,
}

impl Person {
    fn send(&self, m: &Msg) {
        if let Some(c) = &self.chair {
            c.send(m);
        }
    }

    fn told(&self) -> Msg {
        Msg { id: self.id.clone(), name: self.name.clone(), beside: self.beside, phone: self.phone, on: !self.number.is_empty(), said: self.said.clone(), ..msg("guest") }
    }
}

struct Room {
    token: String,
    station: i64,
    name: String,
    /// The DJ they are live as.
    dj: i64,
    host: Option<Arc<Chair>>,
    /// None when this server cannot do it.
    hall: Option<Arc<Hall>>,
    desk: Option<Seat>,
    guests: HashMap<String, Person>,
    /// When the host went away.
    left: Instant,
    /// Another host may sit beside this one.
    chair: bool,
    /// It does not take phone calls.
    deaf: bool,
    linked: HashMap<String, bool>,
    /// While each one is recorded: the show, and where.
    tape: Option<i64>,
    /// How the desk is now, for who sits beside.
    desc: Option<Value>,
}

impl Room {
    fn tell(&self, m: &Msg) {
        if let Some(h) = &self.host {
            h.send(m);
        }
    }

    fn pass(&self, m: &Msg) {
        if let Some(h) = &self.host {
            h.pass(m);
        }
    }

    /// Who was here a moment ago, if they can prove it.
    fn same(&mut self, m: &Msg) -> Option<&mut Person> {
        self.guests.get_mut(&m.id).filter(|g| !m.key.is_empty() && radio::same(&m.key, &g.key))
    }

    /// Frees the place of a guest.
    fn drop(&mut self, id: &str) {
        let Some(g) = self.guests.remove(id) else { return };
        self.linked.remove(id);
        if let Some(l) = g.late {
            l.abort();
        }
        if let Some(c) = g.chair {
            c.leave.cancel();
        }
        // Not here: it tells the others, who want this room too.
        tokio::spawn(async move {
            if let Some(l) = g.line {
                l.leave();
            }
            if let Some(c) = g.call {
                c.hang_up().await;
            }
        });
        self.tell(&Msg { id: id.into(), ..msg("gone") });
    }

    /// Tells the host which guests are reached through the server.
    fn link(&mut self, again: bool) {
        let (Some(desk), Some(host)) = (&self.desk, &self.host) else { return };
        let up = desk.up();
        for (id, g) in &self.guests {
            let on = up && g.line.as_ref().is_some_and(|l| l.up());
            if on != self.linked.get(id).copied().unwrap_or_default() || again && on {
                self.linked.insert(id.clone(), on);
                host.send(&Msg { id: id.clone(), on, ..msg("linked") });
            }
        }
    }

    /// Says goodbye to some of them.
    fn out(&mut self, who: impl Fn(&Person) -> bool) {
        let all: Vec<String> = self.guests.values().filter(|g| who(g)).map(|g| g.id.clone()).collect();
        for id in all {
            self.guests[&id].send(&msg("out"));
            self.drop(&id);
        }
    }
}

/// The rooms where hosts receive their guests, by who hosts.
pub struct Rooms {
    app: Arc<App>,
    me: Weak<Rooms>,
    all: Mutex<HashMap<String, Room>>,
}

/// Which connection of a room: the host's, or that of somebody else.
#[derive(Clone)]
enum Who {
    Host,
    Guest(String),
}

struct Phone(Weak<Rooms>);

impl radio::Studio for Phone {
    fn ring(&self, station: i64, c: Arc<Call>) -> BoxFuture<'static, bool> {
        let r = self.0.upgrade();
        async move {
            match r {
                Some(r) => r.ring(station, c).await,
                None => false,
            }
        }
        .boxed()
    }

    fn live(&self, dj: i64) {
        if let Some(r) = self.0.upgrade() {
            r.all.lock().unwrap().values().filter(|x| x.dj == dj).for_each(|x| r.present(x));
        }
    }

    fn tell(&self, station: i64) {
        if let Some(r) = self.0.upgrade() {
            tokio::spawn(async move { r.phones(station).await });
        }
    }
}

impl Rooms {
    pub fn new(app: Arc<App>) -> Arc<Rooms> {
        let r = Arc::new_cyclic(|me| Rooms { app: app.clone(), me: me.clone(), all: Mutex::default() });
        app.studio_is(Arc::new(Phone(Arc::downgrade(&r))));
        r
    }

    /// Writes to somebody what changes in their line, and to the host who can be heard through the server.
    fn told(&self, owner: &str, who: Who) -> impl Fn(Event) + Send + Sync + 'static {
        let (me, owner) = (self.me.clone(), owner.to_string());
        move |e: Event| {
            let Some(r) = me.upgrade() else { return };
            let mut all = r.all.lock().unwrap();
            let Some(x) = all.get_mut(&owner) else { return };
            let chair = match &who {
                Who::Host => x.host.as_ref(),
                Who::Guest(id) => x.guests.get(id).and_then(|g| g.chair.as_ref()),
            };
            if let (Some(c), Some(s)) = (chair, e.slots) {
                c.send(&Msg { data: Some(json!(s)), on: e.line, ..msg("slots") });
            }
            x.link(false);
        }
    }

    /// Writes down which guests are in the live show that is going on.
    fn present(&self, x: &Room) {
        let ids: Vec<i64> = x.guests.values().filter_map(|g| g.said.as_ref()).map(|s| s.id).collect();
        if let Some(l) = self.app.engine(x.station).live().filter(|l| !ids.is_empty() && l.streamer == x.dj) {
            let app = self.app.clone();
            tokio::spawn(async move { app.was_there(&ids, l.session).await });
        }
    }

    /// Tells the host what somebody in the room says now.
    pub fn answered(&self, s: &ToldBy) {
        for x in self.all.lock().unwrap().values_mut() {
            for g in x.guests.values_mut().filter(|g| g.said.as_ref().is_some_and(|was| was.id == s.id)) {
                g.said = Some(s.clone());
                if let Some(h) = &x.host {
                    h.send(&Msg { id: g.id.clone(), said: Some(s.clone()), ..msg("said") });
                }
            }
        }
    }

    fn with<T>(&self, owner: &str, f: impl FnOnce(&mut Room) -> T) -> Option<T> {
        self.all.lock().unwrap().get_mut(owner).map(f)
    }

    /// Gives the room of a host, the same as before if it has not been too long.
    fn enter(&self, owner: &str, d: &Streamer, host: &Arc<Chair>, renew: bool) -> Msg {
        let mut all = self.all.lock().unwrap();
        all.retain(|_, x| x.host.is_some() || x.left.elapsed() < ROOM);
        let x = all.entry(owner.into()).or_insert_with(|| Room {
            token: token(16),
            station: d.station_id,
            name: String::new(),
            dj: 0,
            host: None,
            hall: self.app.rtc.get().map(|s| Hall::new(s.clone())),
            desk: None,
            guests: HashMap::new(),
            left: Instant::now(),
            chair: false,
            deaf: false,
            linked: HashMap::new(),
            tape: None,
            desc: None,
        });
        (x.name, x.dj) = (name_of(d), d.id);
        if let Some(old) = x.host.replace(host.clone()) {
            old.send(&msg("moved")); // the studio has been opened somewhere else
            old.leave.cancel();
        }
        if let (Some(h), None) = (&x.hall, &x.desk) {
            x.desk = Some(h.sit("host", &x.name, Role::Desk, self.told(owner, Who::Host)));
        }
        if renew {
            // The old link stops working, whoever is in stays out.
            x.token = token(16);
            x.out(|g| !g.beside && !g.phone);
        }
        let voices = self.app.engine(x.station).st().broadcast.record_voices;
        let m = Msg { token: x.token.clone(), ice: self.ice("host"), hall: x.hall.is_some(), voices, ..msg("room") };
        host.send(&m);
        for g in x.guests.values() {
            // Still here from before.
            host.send(&g.told());
            g.send(&Msg { on: true, ..msg("host") });
        }
        self.present(x);
        m
    }

    /// Gives a place in a room: the one they had, if they are back.
    fn come(&self, x: &mut Room, owner: &str, m: &Msg, c: &Arc<Chair>, name: &str, beside: bool, said: Option<ToldBy>) -> Result<(String, String), Fault> {
        if let Some(g) = x.same(m) {
            if let Some(l) = g.late.take() {
                l.abort();
            }
            if let Some(was) = g.chair.replace(c.clone()) {
                was.leave.cancel();
            }
            return Ok((g.id.clone(), g.key.clone()));
        }
        let n = x.guests.values().filter(|g| g.beside == beside).count();
        if beside && n > 0 {
            return Err(bad("somebody_is_already_beside_them"));
        }
        if n >= GUESTS {
            return Err(bad("the_studio_is_full"));
        }
        let (id, key) = (token(ID * 3 / 4), token(18));
        let role = if beside { Role::Desk } else { Role::Guest };
        let line = x.hall.as_ref().map(|h| h.sit(&id, name, role, self.told(owner, Who::Guest(id.clone()))));
        let g = Person {
            id: id.clone(),
            name: name.into(),
            key: key.clone(),
            beside,
            phone: false,
            number: String::new(),
            said,
            chair: Some(c.clone()),
            line,
            late: None,
            call: None,
        };
        x.tell(&g.told());
        x.guests.insert(id.clone(), g);
        self.present(x);
        Ok((id, key))
    }

    /// Gives somebody who can host the same desk as another host. It says whose.
    fn sit_beside(&self, station: i64, owner: &str, m: &Msg, name: &str, c: &Arc<Chair>) -> Result<(String, String), Fault> {
        let mut all = self.all.lock().unwrap();
        let near = all.iter_mut().filter(|(o, y)| *o != owner && y.station == station && y.host.is_some() && y.chair);
        let Some((host, x)) = near.max_by_key(|(_, y)| y.dj) else { return Err(bad("no_host_keeps_a_chair_free")) };
        let (id, key) = self.come(x, host, m, c, name, true, None)?;
        c.send(&Msg { id: id.clone(), key, name: x.name.clone(), hall: x.hall.is_some(), ..msg("beside") });
        if x.desc.is_some() {
            c.send(&Msg { data: x.desc.clone(), ..msg("desk") });
        }
        x.tell(&msg("tell")); // how the desk is right now
        again(x.guests[&id].line.clone());
        Ok((host.clone(), id))
    }

    /// Keeps the place of somebody for a while.
    fn away(&self, owner: &str, id: &str, was: &Arc<Chair>) {
        self.with(owner, |x| {
            let Some(g) = x.guests.get_mut(id).filter(|g| g.chair.as_ref().is_some_and(|c| Arc::ptr_eq(c, was))) else { return };
            g.chair = None;
            let (me, owner, id) = (self.me.clone(), owner.to_string(), id.to_string());
            let late = tokio::spawn(async move {
                sleep(AWAY).await;
                if let Some(r) = me.upgrade() {
                    r.with(&owner, |x| {
                        if x.guests.get(&id).is_some_and(|g| g.chair.is_none()) {
                            x.drop(&id);
                        }
                    });
                }
            });
            g.late = Some(late.abort_handle());
        });
    }

    /// The host is gone. The voices go on for a while: they may be only a few seconds away.
    fn host_away(&self, owner: &str, was: &Arc<Chair>) {
        self.with(owner, |x| {
            if x.host.as_ref().is_some_and(|h| Arc::ptr_eq(h, was)) {
                (x.host, x.left) = (None, Instant::now());
                let (me, owner) = (self.me.clone(), owner.to_string());
                tokio::spawn(async move {
                    sleep(AWAY).await;
                    let Some(r) = me.upgrade() else { return };
                    let desk = r.with(&owner, |x| {
                        if x.host.is_some() || x.left.elapsed() < AWAY - Duration::from_secs(1) {
                            return None;
                        }
                        let calls: Vec<String> = x.guests.values().filter(|g| g.phone).map(|g| g.id.clone()).collect();
                        calls.iter().for_each(|id| x.drop(id));
                        x.guests.values().for_each(|g| g.send(&msg("host")));
                        x.desk.take()
                    });
                    if let Some(d) = desk.flatten() {
                        d.leave();
                    }
                });
            }
        });
    }

    /// Begins to write each voice on its own, if the station wants it and the room of this DJ is open.
    pub fn on_air(&self, dj: i64) {
        for x in self.all.lock().unwrap().values_mut().filter(|x| x.dj == dj && x.tape.is_none()) {
            let e = self.app.engine(x.station);
            let (Some(h), Some(l)) = (&x.hall, e.live().filter(|l| l.streamer == dj)) else { continue };
            if !e.st().broadcast.record_voices {
                continue;
            }
            let dir = self.app.path("tmp").join(format!("voices-{}-{}", l.session, token(9)));
            if std::fs::create_dir_all(&dir).noted("the voices of the show").is_none() {
                continue;
            }
            let ago = Duration::from_secs_f64(l.started.ago().max(0.0));
            h.record(dir, Instant::now().checked_sub(ago).unwrap_or_else(Instant::now));
            x.tape = Some(l.session);
        }
    }

    pub fn off_air(&self, dj: i64) {
        for x in self.all.lock().unwrap().values_mut().filter(|x| x.dj == dj) {
            if let (Some(session), Some(h)) = (x.tape.take(), x.hall.clone()) {
                let e = self.app.engine(x.station);
                tokio::spawn(async move {
                    h.stop().await;
                    e.keep_voices(session).await;
                });
            }
        }
    }

    /// Gives a place to who calls the number of the station, with the host who is on air or with the last one who came. Without a host the
    /// phone is busy.
    async fn ring(self: Arc<Self>, station: i64, c: Arc<Call>) -> bool {
        let live = self.app.engine(station).live().map(|l| l.streamer);
        let (owner, hall) = {
            let all = self.all.lock().unwrap();
            let free = all.iter().filter(|(_, y)| y.station == station && y.host.is_some() && !y.deaf && y.desk.as_ref().is_some_and(|d| d.up()));
            let Some((owner, x)) = free.max_by_key(|(_, y)| Some(y.dj) == live) else { return false };
            if x.guests.values().filter(|g| g.phone).count() >= PHONES {
                return false;
            }
            (owner.clone(), x.hall.clone())
        };
        let Some(hall) = hall else { return false };
        // They have no page to read: the host asks them.
        let st = self.app.engine(station).st();
        let said = if st.consent.on { self.app.unasked(&st, &c.name).await.noted("somebody on the phone") } else { None };
        let asked = said.as_ref().map(|s| s.id);
        let id = token(ID * 3 / 4);
        let to = c.clone();
        // The number stays out of the names of the recordings.
        let (line, say) = hall.call(&id, if c.name.is_empty() { "phone" } else { &c.name }, Arc::new(move |p| to.say(&p)));
        c.hear(say);
        let name = format!("{} {}", c.name, c.number).trim().to_string();
        let g = Person {
            id: id.clone(),
            name,
            key: token(18),
            beside: false,
            phone: true,
            number: c.number.clone(),
            said,
            chair: None,
            line: Some(line.clone()),
            late: None,
            call: Some(c.clone()),
        };
        let sat = self.with(&owner, |x| {
            if x.host.is_none() {
                return false;
            }
            x.tell(&g.told());
            x.guests.insert(id.clone(), g);
            self.present(x);
            x.link(false);
            true
        });
        if sat != Some(true) {
            line.leave();
            self.forget(asked).await;
            return false;
        }
        tokio::spawn(async move {
            c.done().await;
            self.with(&owner, |x| x.drop(&id));
            self.forget(asked).await;
        });
        true
    }

    /// Who only talked with the host leaves nothing to ask about.
    async fn forget(&self, asked: Option<i64>) {
        let Some(id) = asked else { return };
        let sql = "DELETE FROM guest_consents WHERE id = $1 AND answered_at IS NULL AND coalesce(sessions, '[]') IN ('[]', 'null')";
        self.app.db.run(sql, &[&id]).await.noted("somebody on the phone");
    }

    /// Tells the hosts of a station which number brings people here, and whether it works.
    pub async fn phones(&self, station: i64) {
        let line = self.app.db.one::<PhoneLine>("WHERE station_id = $1 AND is_enabled", &[&station]).await.noted("the phone line").flatten();
        let up = self.app.phone_state(station).is_some_and(|s| s.up);
        for x in self.all.lock().unwrap().values().filter(|x| x.station == station) {
            let mut m = Msg { on: !x.deaf, ..msg("phone") };
            if let (Some(p), Some(_)) = (&line, &x.hall) {
                (m.phone, m.hall) = (true, up);
                m.name = if p.number.is_empty() { p.user.clone() } else { p.number.clone() };
            }
            x.tell(&m);
        }
    }

    /// The servers that help two browsers to find each other: STUN says what address they have on the internet, TURN carries the sound where
    /// a direct connection is not possible.
    fn ice(&self, name: &str) -> Vec<Value> {
        let (s, mut out) = (self.app.settings(), vec![]);
        let stun: Vec<&str> = s.stun_all().split_whitespace().collect();
        if stun.first().is_some_and(|u| *u != "none") {
            out.push(json!({"urls": stun}));
        }
        let turn: Vec<&str> = s.turn_url.split_whitespace().collect();
        if !turn.is_empty() {
            let (mut user, mut pass) = (s.turn_user.clone(), s.turn_password.clone());
            if user.is_empty() && !pass.is_empty() {
                // A shared secret, as in coturn with use-auth-secret: the password lasts one show.
                user = format!("{}:{name}", Time::now().unix() + ROOM.as_secs() as i64);
                let mut h = Hmac::<sha1::Sha1>::new_from_slice(pass.as_bytes()).expect("any length");
                h.update(user.as_bytes());
                pass = BASE64_STANDARD.encode(h.finalize().into_bytes());
            }
            let mut v = json!({"urls": turn});
            for (k, x) in [("username", user), ("credential", pass)] {
                if !x.is_empty() {
                    v[k] = x.into();
                }
            }
            out.push(v);
        }
        out
    }
}

/// Says once more who is in each place. Not from here: it needs the room.
fn again(l: Option<Seat>) {
    if let Some(l) = l {
        tokio::spawn(async move { l.again() });
    }
}

fn name_of(d: &Streamer) -> String {
    if d.display_name.is_empty() { d.username.clone() } else { d.display_name.clone() }
}

pub fn routes(t: &mut Table) {
    let (s, p) = ("/api/stations/{station}", "/api/public/{station}");
    t.on("GET", &format!("{s}/phone"), "station:streamers", "phone_number_of_the_station", crate::phone::show);
    t.on("PUT", &format!("{s}/phone"), "station:streamers", "change_the_phone_number_of_the_station", crate::phone::save);
    t.on("GET", &format!("{s}/studio/room"), "station:studio", "guests_of_the_live_show_websocket", |c| async { ws::open(c, 256 << 10, |c, e, m| host(c, e, m, false)) });
    t.on("GET", &format!("{p}/studio/room"), "public", "guests_of_the_live_show_with_dj", |c| async { ws::open(c, 256 << 10, |c, e, m| host(c, e, m, true)) });
    t.on("GET", &format!("{p}/guest"), "public", "join_a_live_show_as_a_guest", |c| async {
        if !c.s.limit.allow(&format!("guest|{}", c.net()), 60, Duration::from_secs(600)) {
            return Err(slow());
        }
        ws::open(c, 256 << 10, guest)
    });
}

/// What somebody says, one message after the other. Of what arrives beyond so many bytes a second nothing is done.
struct Hears {
    from: Ear,
    most: usize,
    second: Instant,
    heard: usize,
}

impl Hears {
    fn new(from: Ear, most: usize) -> Hears {
        Hears { from, most, second: Instant::now(), heard: 0 }
    }

    async fn next(&mut self, c: &Chair) -> Option<Result<Msg, Bytes>> {
        loop {
            let m = tokio::select! {
                m = self.from.sign() => m?,
                _ = c.leave.cancelled() => return None,
            };
            *c.seen.lock().unwrap() = Instant::now();
            let Some(m) = m else { continue };
            if self.second.elapsed().as_secs() >= 1 {
                (self.second, self.heard) = (Instant::now(), 0);
            }
            self.heard += m.long();
            if self.heard > self.most {
                continue;
            }
            match m {
                Said::Text(b) => {
                    if let Ok(m) = serde_json::from_slice(&b) {
                        return Some(Ok(m));
                    }
                }
                Said::Sound(b) => return Some(Err(b)),
            }
        }
    }
}

/// Opens the line of somebody with this server.
async fn open_line(c: &Ctx, line: Option<Seat>, to: &Chair, m: Msg) {
    #[derive(Deserialize)]
    struct In {
        sdp: String,
        #[serde(default)]
        layout: Layout,
    }
    let (Some(line), Some(Ok(q))) = (line, m.data.map(serde_json::from_value::<In>)) else { return };
    let at = c.app.here(crate::host(&c.head)).await;
    match line.connect(&q.sdp, &q.layout, &at) {
        Ok(sdp) => to.send(&Msg { data: Some(json!({"sdp": sdp})), ..msg("line") }),
        Err(e) => tracing::info!(station = c.st.id, err = %e, "line of a guest not opened"),
    }
}

/// The side of the desk.
async fn host(c: Ctx, mut from: Ear, to: Mouth, with_password: bool) {
    let Some(hi) = from.first::<Msg>().await.filter(|h| h.what == "hello") else { return };
    let who = if with_password { c.dj(&hi.user, &hi.password, true).await } else { c.studio_dj().await };
    let d = match who {
        Ok(d) => d,
        Err(f) => return studio::refuse(&c, &to, &f.why).await,
    };
    let owner = if with_password { format!("dj-{}-{}", c.st.id, d.id) } else { format!("user-{}-{}", c.st.id, c.me().id) };
    let r = c.s.rooms.clone();
    let me = Chair::new(to.clone());
    let mut from = Hears::new(from, SOUND * GUESTS);
    if hi.beside {
        match r.sit_beside(c.st.id, &owner, &hi, &name_of(&d), &me) {
            Ok((owner, id)) => {
                beside(&c, &mut from, &me, &owner, &id).await;
                r.away(&owner, &id, &me);
            }
            Err(f) => {
                studio::refuse(&c, &to, &f.why).await;
            }
        }
        me.leave.cancel();
        return;
    }
    r.enter(&owner, &d, &me, hi.on);
    again(r.with(&owner, |x| x.desk.clone()).flatten());
    r.on_air(d.id);
    r.phones(c.st.id).await;
    r.with(&owner, |x| x.link(true));
    while let Some(m) = from.next(&me).await {
        match m {
            Ok(m) => from_host(&c, &r, &owner, &me, m).await,
            Err(b) if b.len() > ID => {
                let id = String::from_utf8_lossy(&b[..ID]).into_owned();
                r.with(&owner, |x| {
                    if let Some(g) = x.guests.get(&id).and_then(|g| g.chair.as_ref()) {
                        g.sound(b.slice(ID..));
                    }
                });
            }
            Err(_) => {}
        }
    }
    r.host_away(&owner, &me);
    me.leave.cancel();
}

async fn from_host(c: &Ctx, r: &Arc<Rooms>, owner: &str, me: &Chair, m: Msg) {
    match &*m.what {
        "line" => open_line(c, r.with(owner, |x| x.desk.clone()).flatten(), me, m).await,
        // How the desk is now: who sits beside sees the same.
        "desk" => drop(r.with(owner, |x| {
            x.guests.values().filter(|g| g.beside).for_each(|g| g.send(&Msg { data: m.data.clone(), ..msg("desk") }));
            x.desc = m.data;
        })),
        "chair" => drop(r.with(owner, |x| {
            x.chair = m.on;
            if !m.on {
                x.out(|g| g.beside);
            }
        })),
        "calls" => {
            r.with(owner, |x| x.deaf = !m.on);
            r.phones(c.st.id).await;
        }
        "dial" => {
            if let Some(d) = r.with(owner, |x| x.desk.clone()).flatten() {
                d.dial(m.n, &m.id);
            }
        }
        what => {
            if what == "block"
                && let Some(n) = r.with(owner, |x| x.guests.get(&m.id).map(|g| g.number.clone())).flatten().filter(|n| !n.is_empty())
            {
                c.app.block_number(c.st.id, &n).await.noted("a number was not blocked");
            }
            r.with(owner, |x| {
                let Some(g) = x.guests.get(&m.id) else { return };
                match what {
                    "signal" => g.send(&Msg { data: m.data, ..msg("signal") }),
                    "air" => g.send(&Msg { on: m.on, ..msg("air") }),
                    "block" | "out" => {
                        g.send(&msg("out"));
                        x.drop(&m.id);
                    }
                    _ => {}
                }
            });
        }
    }
}

/// Who sits beside another host.
async fn beside(c: &Ctx, from: &mut Hears, me: &Chair, owner: &str, id: &str) {
    let r = &c.s.rooms;
    while let Some(m) = from.next(me).await {
        let Ok(m) = m else { continue };
        match &*m.what {
            "line" => open_line(c, r.with(owner, |x| x.guests.get(id)?.line.clone()).flatten(), me, m).await,
            "do" | "signal" => drop(r.with(owner, |x| x.pass(&Msg { id: id.into(), data: m.data, ..msg(&m.what) }))),
            _ => {}
        }
    }
}

async fn guest(c: Ctx, mut from: Ear, to: Mouth) {
    let Some(hi) = from.first::<Msg>().await.filter(|h| h.what == "hello") else { return };
    let r = c.s.rooms.clone();
    let me = Chair::new(to.clone());
    let name: String = hi.name.trim().chars().take(40).collect();
    // Does something in the room of the invitation.
    fn there<T>(c: &Ctx, hi: &Msg, f: impl FnOnce(&str, &mut Room) -> T) -> Result<T, Fault> {
        let mut all = c.s.rooms.all.lock().unwrap();
        let x = all.iter_mut().find(|(_, x)| x.station == c.st.id && x.token == hi.token);
        x.map(|(owner, x)| f(owner, x)).ok_or_else(|| bad("this_invitation_is_no_longer_valid"))
    }
    let come = async {
        if name.is_empty() {
            return Err(bad("write_your_name"));
        }
        let back = there(&c, &hi, |_, x| x.same(&hi).is_some())?;
        let agreed = if c.st.consent.on && !back { Some(c.app.agree(&c.st, &name, hi.consent.as_ref()).await?) } else { None };
        let (said, code) = agreed.as_ref().map(|a| (a.said.clone(), a.code.clone())).unzip();
        let came = there(&c, &hi, |owner, x| {
            let (id, key) = r.come(x, owner, &hi, &me, &name, false, said)?;
            me.send(&Msg {
                id: id.clone(),
                key,
                code: code.unwrap_or_default(),
                station: c.st.name.clone(),
                on: x.host.is_some(),
                ice: r.ice("guest"),
                hall: x.hall.is_some(),
                ..msg("in")
            });
            again(x.guests[&id].line.clone());
            Ok((owner.to_string(), id))
        });
        let came = came.and_then(|x| x);
        if let (Err(_), Some(a)) = (&came, agreed.filter(|a| a.fresh)) {
            // There was no place for them.
            c.app.db.delete::<GuestConsent>(a.said.id).await.noted("the answer of a guest");
        }
        came
    };
    let (owner, id) = match come.await {
        Ok(x) => x,
        Err(f) => {
            studio::refuse(&c, &to, &f.why).await;
            return me.leave.cancel();
        }
    };
    let mut from = Hears::new(from, SOUND);
    while let Some(m) = from.next(&me).await {
        match m {
            Ok(m) if m.what == "line" => open_line(&c, r.with(&owner, |x| x.guests.get(&id)?.line.clone()).flatten(), &me, m).await,
            Ok(m) if m.what == "signal" => drop(r.with(&owner, |x| x.pass(&Msg { id: id.clone(), data: m.data, ..msg("signal") }))),
            Err(b) if b.len() <= SOUND / 10 => {
                let b = Bytes::from([id.as_bytes(), &b].concat());
                r.with(&owner, |x| {
                    if let Some(h) = &x.host {
                        h.sound(b);
                    }
                });
            }
            _ => {}
        }
    }
    r.away(&owner, &id, &me);
    me.leave.cancel();
}
