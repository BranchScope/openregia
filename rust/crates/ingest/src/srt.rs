//! SRT, which brings a live video over a line that loses pieces. Only what is needed to receive: it is always the program that calls, one
//! program for each connection, and what gets lost is asked for again until it is too late for it.

use crate::tags::Tags;
use crate::ts::{Known, Ts};
use crate::{Door, Feed};
use aws_lc_rs::cipher::{AES_128, AES_192, AES_256, Algorithm, DecryptingKey, DecryptionContext, UnboundCipherKey};
use aws_lc_rs::iv::FixedLength;
use aws_lc_rs::pbkdf2;
use base::flv;
use bytes::{Buf, BufMut, Bytes, BytesMut};
use std::collections::{BTreeMap, HashMap};
use std::io;
use std::net::SocketAddr;
use std::num::NonZeroU32;
use std::process::Stdio;
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};
use tokio::io::{AsyncReadExt, AsyncWriteExt, BufReader};
use tokio::process::Command;
use tokio::sync::mpsc::{Receiver, Sender, channel};
use tokio::time::{interval, timeout};
use tokio_util::sync::CancellationToken;

/// How long a lost piece is waited for, at least.
const LATENCY: Duration = Duration::from_millis(200);
/// Without a word for this long, they are gone.
const QUIET: Duration = Duration::from_secs(10);
const TICK: Duration = Duration::from_millis(10);
/// The most that is waited for at once.
const WINDOW: u32 = 8192;
const MOST_CALLS: usize = 32;
const MOST_KNOCKS: usize = 256;

const HANDSHAKE: u16 = 0;
const KEEPALIVE: u16 = 1;
const ACK: u16 = 2;
const NAK: u16 = 3;
const SHUTDOWN: u16 = 5;
const ACKACK: u16 = 6;
const DROP: u16 = 7;
const EXTRA: u16 = 0x7fff;

/// Why somebody cannot come in.
const UNKNOWN: u32 = 1401;
const BAD_SECRET: u32 = 1010;
const TOO_OLD: u32 = 1008;
const BUSY: u32 = 1005;

/// Sends a packet to an address.
type Out = Arc<dyn Fn(&[u8], SocketAddr) + Send + Sync>;

/// Takes in all those who come by SRT.
pub struct Srt<D> {
    door: D,
    out: Out,
    secret: [u8; 16],
    born: Instant,
    calls: Mutex<HashMap<(SocketAddr, u32), Call>>,
}

/// Somebody who is there, or who is being let in. Those who repeat their request get the same answer.
struct Call {
    to: Option<Sender<Bytes>>,
    answer: Bytes,
    id: u32,
}

/// A number of a packet comes after another. They start again from 0 after 2³¹.
fn after(a: u32, b: u32) -> i32 {
    (a.wrapping_sub(b) << 1) as i32 >> 1
}

fn next(n: u32, by: u32) -> u32 {
    n.wrapping_add(by) & 0x7fff_ffff
}

fn control(kind: u16, sub: u16, info: u32, at: Instant, to: u32, body: &[u8]) -> Bytes {
    let mut b = BytesMut::with_capacity(16 + body.len());
    b.put_u16(0x8000 | kind);
    b.put_u16(sub);
    b.put_u32(info);
    b.put_u32(at.elapsed().as_micros() as u32);
    b.put_u32(to);
    b.put_slice(body);
    b.freeze()
}

/// How the two begin to talk.
#[derive(Clone, Debug, Default, PartialEq)]
struct Hello {
    version: u32,
    cipher: u16,
    more: u16,
    first: u32,
    size: u32,
    window: u32,
    kind: u32,
    id: u32,
    cookie: u32,
    /// Its kind and its content, for each addition.
    extra: Vec<(u16, Bytes)>,
}

const FIRST_TIME: u32 = 1;
const CONCLUSION: u32 = 0xffff_ffff;

impl Hello {
    fn read(mut b: Bytes) -> Option<Hello> {
        if b.len() < 48 {
            return None;
        }
        let mut h = Hello {
            version: b.get_u32(),
            cipher: b.get_u16(),
            more: b.get_u16(),
            first: b.get_u32() & 0x7fff_ffff,
            size: b.get_u32(),
            window: b.get_u32(),
            kind: b.get_u32(),
            id: b.get_u32(),
            cookie: b.get_u32(),
            extra: vec![],
        };
        b.advance(16); // their address, as they see it
        while h.kind == CONCLUSION && b.len() >= 4 {
            let (kind, n) = (b.get_u16(), b.get_u16() as usize * 4);
            if b.len() < n {
                return None;
            }
            h.extra.push((kind, b.split_to(n)));
        }
        Some(h)
    }

    fn write(&self) -> Bytes {
        let mut b = BytesMut::new();
        b.put_u32(self.version);
        b.put_u16(self.cipher);
        b.put_u16(self.more);
        for n in [self.first, self.size, self.window, self.kind, self.id, self.cookie] {
            b.put_u32(n);
        }
        b.put_slice(&[0; 16]);
        for (kind, x) in &self.extra {
            b.put_u16(*kind);
            b.put_u16(x.len() as u16 / 4);
            b.put_slice(x);
        }
        b.freeze()
    }

    fn extra(&self, kind: u16) -> Option<&Bytes> {
        self.extra.iter().find(|x| x.0 == kind).map(|x| &x.1)
    }

    /// The name they ask for: its letters come four at a time, from the last to the first.
    fn name(&self) -> String {
        let b: Vec<u8> = self.extra(5).map(|b| b.chunks(4).flat_map(|c| c.iter().rev().copied()).collect()).unwrap_or_default();
        String::from_utf8_lossy(&b).trim_end_matches('\0').to_string()
    }
}

/// Reads the name of the station and the key: "station/key", "publish:station/key" or "#!::r=station/key,m=publish".
fn address(id: &str) -> (String, String) {
    let id = percent_encoding::percent_decode_str(id).decode_utf8().map_or(id.into(), |s| s.into_owned());
    let named = id.strip_prefix("#!::").and_then(|s| s.split(',').find_map(|p| p.strip_prefix("r=")));
    let id = named.unwrap_or(&id);
    let id = id.strip_prefix("publish:").unwrap_or(id).trim_matches(['/', ' ']);
    let (station, key) = id.split_once('/').unwrap_or((id, ""));
    (station.into(), key.into())
}

impl<D: Door> Srt<D> {
    pub fn new(door: D, out: impl Fn(&[u8], SocketAddr) + Send + Sync + 'static) -> Arc<Srt<D>> {
        Arc::new(Srt { door, out: Arc::new(out), secret: rand::random(), born: Instant::now(), calls: Mutex::default() })
    }

    /// Proves that they receive what is sent to the address they write from. It holds for a minute or two.
    fn cookie(&self, from: SocketAddr, before: u64) -> u32 {
        let minute = (self.born.elapsed().as_secs() / 60).saturating_sub(before);
        let b = aws_lc_rs::digest::digest(&aws_lc_rs::digest::SHA256, &[&self.secret[..], from.to_string().as_bytes(), &minute.to_be_bytes()].concat());
        u32::from_be_bytes(*b.as_ref().first_chunk().unwrap())
    }

    /// A packet of nobody known. Those that are not SRT are dropped.
    pub fn packet(self: &Arc<Self>, b: &[u8], from: SocketAddr) {
        if b.len() < 16 {
            return;
        }
        let word = |i: usize| u32::from_be_bytes(b[i..i + 4].try_into().unwrap());
        let to = word(12);
        if word(0) != 0x8000 << 16 {
            let l = self.calls.lock().unwrap();
            let c = l.iter().find(|((a, _), c)| *a == from && c.id == to);
            if let Some(tx) = c.and_then(|c| c.1.to.as_ref()) {
                let _ = tx.try_send(Bytes::copy_from_slice(b));
            }
            return;
        }
        let Some(h) = Hello::read(Bytes::copy_from_slice(&b[16..])) else { return };
        match h.kind {
            FIRST_TIME => {
                let a = Hello { version: 5, cipher: 0, more: 0x4a17, id: rand::random::<u32>() >> 2, cookie: self.cookie(from, 0), ..h.clone() };
                (self.out)(&control(HANDSHAKE, 0, 0, self.born, h.id, &a.write()), from);
            }
            CONCLUSION if [0, 1].iter().any(|n| self.cookie(from, *n) == h.cookie) => self.conclude(h, from),
            _ => {}
        }
    }

    fn conclude(self: &Arc<Self>, h: Hello, from: SocketAddr) {
        let mut l = self.calls.lock().unwrap();
        if let Some(c) = l.get(&(from, h.id)) {
            if !c.answer.is_empty() {
                (self.out)(&c.answer, from);
            }
            return;
        }
        // Anybody can knock: who is waiting to be let in takes no place.
        let inside = l.values().filter(|c| c.to.is_some()).count();
        if h.version < 5 || inside >= MOST_CALLS || l.len() >= MOST_CALLS + MOST_KNOCKS {
            return self.refuse(&h, from, if h.version < 5 { TOO_OLD } else { BUSY });
        }
        l.insert((from, h.id), Call { to: None, answer: Bytes::new(), id: 0 });
        drop(l);
        let me = self.clone();
        tokio::spawn(async move {
            let key = (from, h.id);
            // A task of its own: whatever happens there, their place is free again afterwards.
            let (they, hello) = (me.clone(), h.clone());
            if let Ok(Err(why)) = tokio::spawn(async move { they.serve(hello, from).await }).await {
                me.refuse(&h, from, why);
            }
            me.calls.lock().unwrap().remove(&key);
        });
    }

    fn refuse(&self, h: &Hello, from: SocketAddr, why: u32) {
        let a = Hello { version: 5, more: 0, cipher: 0, kind: why, extra: vec![], ..h.clone() };
        (self.out)(&control(HANDSHAKE, 0, 0, self.born, h.id, &a.write()), from);
    }

    async fn serve(self: &Arc<Self>, h: Hello, from: SocketAddr) -> Result<(), u32> {
        let (station, key) = address(&h.name());
        // Whoever wants it sealed uses the key as the password.
        let seal = match h.extra(3) {
            Some(b) => Some(Seal::open(b, &key).ok_or(BAD_SECRET)?),
            None if h.cipher != 0 && h.more & 2 != 0 => return Err(BAD_SECRET),
            None => None,
        };
        let leave = CancellationToken::new();
        let feed = self.door.open("SRT", &station, &key, from, leave.clone()).await.map_err(|_| UNKNOWN)?;
        let asked = h.extra(1).filter(|b| b.len() >= 12).map_or(0, |b| u16::from_be_bytes([b[10], b[11]]));
        let wait = LATENCY.max(Duration::from_millis(asked.min(5000) as u64));
        let mut more = BytesMut::new();
        more.put_u32(0x0001_0501); // the version of the protocol whose ways these are
        more.put_u32(0x3f); // each piece at its time, sealed or not, late ones dropped, losses told more than once, repeated ones marked
        more.put_u16(wait.as_millis() as u16);
        more.put_u16(0);
        let mut extra = vec![(2, more.freeze())];
        extra.extend(h.extra(3).map(|b| (4, b.clone())));
        let id = rand::random::<u32>() >> 2 | 1;
        let begun = Instant::now();
        let mine =
            Hello { version: 5, cipher: 0, more: if seal.is_some() { 3 } else { 1 }, size: h.size.min(1500), window: h.window.clamp(32, WINDOW), id, extra, ..h.clone() };
        let answer = control(HANDSHAKE, 0, 0, begun, h.id, &mine.write());
        let (tx, rx) = channel(4096);
        if let Some(c) = self.calls.lock().unwrap().get_mut(&(from, h.id)) {
            *c = Call { to: Some(tx), answer: answer.clone(), id };
        }
        (self.out)(&answer, from);
        let (sound, film) = channel(2048);
        let line = Line {
            out: self.out.clone(),
            from,
            to: h.id,
            begun,
            wait,
            seal,
            key,
            next: h.first,
            top: h.first,
            kept: BTreeMap::new(),
            told: h.first,
            acks: 0,
            asked: HashMap::new(),
            pings: HashMap::new(),
            rtt: (100_000.0, 50_000.0),
            nak: Instant::now(),
            spoke: Instant::now(),
            film: sound,
        };
        let read = unpack(film, feed);
        tokio::pin!(read);
        let why = tokio::select! {
            why = line.run(rx) => why,
            r = &mut read => {
                if let Err(e) = r {
                    tracing::info!(station, err = %e, "SRT");
                }
                (self.out)(&control(SHUTDOWN, 0, 0, begun, h.id, &[0; 4]), from);
                return Ok(());
            }
            _ = leave.cancelled() => "sent away",
        };
        tracing::debug!(station, why, "SRT: over");
        (self.out)(&control(SHUTDOWN, 0, 0, begun, h.id, &[0; 4]), from);
        if why != "sent away" {
            let _ = timeout(Duration::from_secs(3), read).await; // what is still on its way goes on air
        }
        Ok(())
    }
}

/// One connection.
struct Line {
    out: Out,
    from: SocketAddr,
    to: u32,
    begun: Instant,
    wait: Duration,
    seal: Option<Seal>,
    key: String,
    /// The first that is missing, and the one after the last that came.
    next: u32,
    top: u32,
    /// What came too early, by how far it is from the beginning of the count.
    kept: BTreeMap<u32, (Instant, Bytes)>,
    told: u32,
    acks: u32,
    /// The missing ones, and when they were asked for.
    asked: HashMap<u32, Instant>,
    pings: HashMap<u32, Instant>,
    /// How long an answer takes, and how much that changes, in millionths of a second.
    rtt: (f64, f64),
    nak: Instant,
    spoke: Instant,
    film: Sender<Bytes>,
}

impl Line {
    async fn run(mut self, mut rx: Receiver<Bytes>) -> &'static str {
        let (mut tick, mut heard) = (interval(TICK), Instant::now());
        tick.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Delay);
        let mut n = 0;
        loop {
            tokio::select! {
                b = rx.recv() => {
                    let Some(b) = b else { return "closed" };
                    heard = Instant::now();
                    if b[0] & 0x80 == 0 {
                        self.data(b);
                        n += 1;
                        if n % 64 == 0 {
                            self.say(ACK, 0, 0, &self.next.to_be_bytes()); // a short one, when a lot comes at once
                        }
                    } else if !self.told(b) {
                        self.skip(self.top); // nothing else will come
                        return "they left";
                    }
                }
                _ = tick.tick() => {
                    if heard.elapsed() > QUIET {
                        return "nothing arrives";
                    }
                    self.beat();
                }
            }
        }
    }

    fn say(&self, kind: u16, sub: u16, info: u32, body: &[u8]) {
        (self.out)(&control(kind, sub, info, self.begun, self.to, body), self.from);
    }

    fn data(&mut self, b: Bytes) {
        let word = |i: usize| u32::from_be_bytes(b[i..i + 4].try_into().unwrap());
        let (n, how) = (word(0), word(4));
        let ahead = after(n, self.next);
        if ahead < 0 || ahead >= WINDOW as i32 || self.kept.contains_key(&n) {
            return;
        }
        let mut body = b.slice(16..);
        let turn = how >> 27 & 3;
        if turn != 0 {
            let Some(clear) = self.seal.as_ref().and_then(|s| s.clear(n, turn as usize, &body)) else { return };
            body = clear.into();
        }
        self.asked.remove(&n);
        let gap = after(n, self.top);
        if gap > 0 {
            let now = Instant::now();
            for i in 0..gap as u32 {
                self.asked.insert(next(self.top, i), now);
            }
            self.lost(&[(self.top, next(n, u32::MAX))]);
        }
        if gap >= 0 {
            self.top = next(n, 1);
        }
        self.kept.insert(n, (Instant::now(), body));
        self.give();
    }

    /// Hands out what is in order.
    fn give(&mut self) {
        while let Some((_, b)) = self.kept.remove(&self.next) {
            let _ = self.film.try_send(b);
            self.next = next(self.next, 1);
        }
    }

    fn skip(&mut self, to: u32) {
        while after(to, self.next) > 0 {
            self.asked.remove(&self.next);
            if let Some((_, b)) = self.kept.remove(&self.next) {
                let _ = self.film.try_send(b);
            }
            self.next = next(self.next, 1);
        }
        if after(self.next, self.top) > 0 {
            self.top = self.next;
        }
        self.give();
    }

    /// Asks again for some, from the first to the last of each group.
    fn lost(&mut self, l: &[(u32, u32)]) {
        let mut b = BytesMut::new();
        for (from, to) in l.iter().take(150) {
            if from != to {
                b.put_u32(from | 0x8000_0000);
            }
            b.put_u32(*to);
        }
        self.say(NAK, 0, 0, &b);
        self.nak = Instant::now();
        self.spoke = Instant::now();
    }

    /// What is done a hundred times a second.
    fn beat(&mut self) {
        // It is too late for those that are missing before one that has waited enough.
        let first = self.kept.iter().min_by_key(|(n, _)| after(**n, self.next)).map(|(n, x)| (*n, x.0));
        if let Some((n, at)) = first
            && at.elapsed() > self.wait
        {
            self.skip(n);
        }
        let again = Duration::from_micros((self.rtt.0 + 4.0 * self.rtt.1).max(20_000.0) as u64);
        if !self.asked.is_empty() && self.nak.elapsed() > again.min(self.wait / 3) {
            let mut l: Vec<u32> = self.asked.iter().filter(|(_, t)| t.elapsed() >= again.min(self.wait / 3)).map(|(n, _)| *n).collect();
            l.sort_by_key(|n| after(*n, self.next));
            let mut groups: Vec<(u32, u32)> = vec![];
            for n in l {
                match groups.last_mut() {
                    Some(g) if next(g.1, 1) == n => g.1 = n,
                    _ => groups.push((n, n)),
                }
            }
            if !groups.is_empty() {
                self.lost(&groups);
            }
        }
        if self.told != self.next {
            self.told = self.next;
            self.acks += 1;
            let mut b = BytesMut::new();
            let room = WINDOW - (after(self.top, self.next).max(0) as u32).min(WINDOW - 2);
            for n in [self.next, self.rtt.0 as u32, self.rtt.1 as u32, room, 10_000, 100_000, 10_000_000] {
                b.put_u32(n);
            }
            self.say(ACK, 0, self.acks, &b);
            self.pings.retain(|_, t| t.elapsed() < QUIET);
            self.pings.insert(self.acks, Instant::now());
            self.spoke = Instant::now();
        } else if self.spoke.elapsed() > Duration::from_secs(1) {
            self.say(KEEPALIVE, 0, 0, &[0; 4]);
            self.spoke = Instant::now();
        }
    }

    /// What they tell. No: they are leaving.
    fn told(&mut self, b: Bytes) -> bool {
        let (kind, sub) = (u16::from_be_bytes([b[0], b[1]]) & 0x7fff, u16::from_be_bytes([b[2], b[3]]));
        let info = u32::from_be_bytes(b[4..8].try_into().unwrap());
        let mut body = b.slice(16..);
        match kind {
            SHUTDOWN => return false,
            ACKACK => {
                if let Some(t) = self.pings.remove(&info) {
                    let (now, (rtt, var)) = (t.elapsed().as_micros() as f64, self.rtt);
                    self.rtt = ((rtt * 7.0 + now) / 8.0, (var * 3.0 + (rtt - now).abs()) / 4.0);
                }
            }
            DROP if body.len() >= 8 => {
                let (first, last) = (body.get_u32() & 0x7fff_ffff, body.get_u32() & 0x7fff_ffff);
                let near = after(last, self.next);
                if after(first, self.next) <= 0 && (0..WINDOW as i32).contains(&near) {
                    self.skip(next(last, 1));
                } else if near < WINDOW as i32 {
                    self.asked.retain(|n, _| after(*n, first) < 0 || after(*n, last) > 0);
                }
            }
            // They change the key now and then.
            EXTRA if sub == 3 => {
                if let Some(s) = Seal::open(&body, &self.key) {
                    let old = self.seal.take();
                    self.seal = Some(s.or(old));
                    self.say(EXTRA, 4, 0, &body);
                }
            }
            _ => {}
        }
        true
    }
}

// ---------------------------------------------------------------- sealed with a password

/// The keys of what they send: one is in use while the other is being changed.
struct Seal {
    salt: [u8; 14],
    keys: [Option<DecryptingKey>; 2],
}

fn cipher(n: usize) -> Option<&'static Algorithm> {
    Some(match n {
        16 => &AES_128,
        24 => &AES_192,
        32 => &AES_256,
        _ => return None,
    })
}

impl Seal {
    /// Reads the keys they send, locked with the password.
    fn open(b: &[u8], password: &str) -> Option<Seal> {
        if b.len() < 32 + 24 || b[0] != 0x12 || b[1..3] != [0x20, 0x29] || b[8] != 2 {
            return None;
        }
        let (which, n) = (b[3] & 3, b[15] as usize * 4);
        let how = cipher(n)?;
        let salt = b.get(16..16 + b[14] as usize * 4).filter(|s| s.len() == 16)?;
        let mut kek = vec![0; n];
        pbkdf2::derive(pbkdf2::PBKDF2_HMAC_SHA1, NonZeroU32::new(2048)?, &salt[8..], password.as_bytes(), &mut kek);
        let count = which.count_ones() as usize;
        let clear = unwrap(how, &kek, b.get(32..32 + 8 + n * count)?)?;
        let mut parts = clear.chunks(n);
        let mut key = |yes: bool| {
            let k = parts.next_if(yes)?;
            DecryptingKey::ctr(UnboundCipherKey::new(how, k).ok()?).ok()
        };
        let keys = [key(which & 1 != 0), key(which & 2 != 0)];
        Some(Seal { salt: *salt.first_chunk()?, keys })
    }

    /// With the key of before in the place of the one that they did not send.
    fn or(mut self, old: Option<Seal>) -> Seal {
        if let Some(old) = old.filter(|o| o.salt == self.salt) {
            for (new, old) in self.keys.iter_mut().zip(old.keys) {
                *new = new.take().or(old);
            }
        }
        self
    }

    fn clear(&self, n: u32, turn: usize, b: &[u8]) -> Option<Vec<u8>> {
        let key = self.keys.get(turn - 1)?.as_ref()?;
        let mut iv = [0; 16];
        iv[..14].copy_from_slice(&self.salt);
        iv[10..14].iter_mut().zip(n.to_be_bytes()).for_each(|(a, b)| *a ^= b);
        let mut b = b.to_vec();
        key.decrypt(&mut b, DecryptionContext::Iv128(FixedLength::from(iv))).ok()?;
        Some(b)
    }
}

trait NextIf<T> {
    fn next_if(&mut self, yes: bool) -> Option<T>;
}

impl<T, I: Iterator<Item = T>> NextIf<T> for I {
    fn next_if(&mut self, yes: bool) -> Option<T> {
        if yes { self.next() } else { None }
    }
}

/// Opens a key that was locked with another (RFC 3394). None: the password is not that one.
fn unwrap(how: &'static Algorithm, kek: &[u8], b: &[u8]) -> Option<Vec<u8>> {
    let key = DecryptingKey::ecb(UnboundCipherKey::new(how, kek).ok()?).ok()?;
    let (a, r) = b.split_first_chunk::<8>()?;
    let (mut a, mut r) = (u64::from_be_bytes(*a), r.to_vec());
    let n = r.len() / 8;
    for t in (1..=6 * n).rev() {
        let i = (t - 1) % n * 8;
        let mut x = [&(a ^ t as u64).to_be_bytes()[..], &r[i..i + 8]].concat();
        key.decrypt(&mut x, DecryptionContext::None).ok()?;
        a = u64::from_be_bytes(*x.first_chunk()?);
        r[i..i + 8].copy_from_slice(&x[8..]);
    }
    (a == 0xa6a6_a6a6_a6a6_a6a6).then_some(r)
}

// ---------------------------------------------------------------- what is inside

/// Turns what comes (MPEG-TS) into the pieces of a feed, without encoding it again.
async fn unpack(mut film: Receiver<Bytes>, mut to: impl Feed) -> io::Result<()> {
    let (mut ts, mut x, mut first) = (Ts::default(), Tags::default(), vec![]);
    while let Some(b) = film.recv().await {
        for t in ts.put(&b) {
            x.put(t, &mut to).await;
        }
        match ts.known() {
            Some(Known::Mine) => first.clear(),
            Some(Known::Other) => {
                first.extend_from_slice(&b);
                return ask(first, film, to).await;
            }
            None if first.len() > 4 << 20 => return Err(io::Error::other("this is not MPEG-TS")),
            None => first.extend_from_slice(&b),
        }
    }
    for t in ts.end() {
        x.put(t, &mut to).await;
    }
    Ok(())
}

/// Lets ffmpeg read what is not H.264 with AAC.
async fn ask(first: Vec<u8>, mut film: Receiver<Bytes>, mut to: impl Feed) -> io::Result<()> {
    let mut c = Command::new("ffmpeg");
    c.args(["-v", "error", "-fflags", "+nobuffer+genpts", "-probesize", "1M", "-analyzeduration", "3000000", "-f", "mpegts", "-format_whitelist", "mpegts"]);
    c.args(["-i", "pipe:0", "-map", "0:v:0?", "-map", "0:a:0?", "-c", "copy", "-flvflags", "no_duration_filesize", "-flush_packets", "1", "-f", "flv", "pipe:1"]);
    let mut c = c.stdin(Stdio::piped()).stdout(Stdio::piped()).stderr(Stdio::piped()).kill_on_drop(true).spawn()?;
    let (mut input, output, mut said) = (c.stdin.take().unwrap(), c.stdout.take().unwrap(), c.stderr.take().unwrap());
    let write = async move {
        let _ = input.write_all(&first).await;
        while let Some(b) = film.recv().await {
            if input.write_all(&b).await.is_err() {
                break;
            }
        }
        drop(input);
        std::future::pending::<()>().await;
    };
    let read = async move {
        let mut r = BufReader::with_capacity(256 << 10, output);
        let mut head = [0; flv::OPENING.len()];
        if r.read_exact(&mut head).await.is_err() {
            let mut why = String::new();
            let _ = said.read_to_string(&mut why).await;
            return Err(io::Error::other(why.chars().take(300).collect::<String>()));
        }
        let mut x = Tags::default();
        loop {
            let mut h = [0; 11];
            if r.read_exact(&mut h).await.is_err() {
                return Ok(());
            }
            let mut t = vec![0; flv::length(&h)];
            t[..11].copy_from_slice(&h);
            if r.read_exact(&mut t[11..]).await.is_err() {
                return Ok(());
            }
            x.put(flv::Tag(t.into()), &mut to).await;
        }
    };
    tokio::select! {
        r = read => r,
        _ = write => Ok(()),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::rtmp::tests::{Porch, film, whole};
    use std::sync::atomic::{AtomicU32, Ordering};

    #[test]
    fn nothing_that_arrives_breaks_it() {
        let name = Bytes::from_static(b"emed#!::olnoitatr=cod/at-e-hyekfo-eht--d"); // in words, backward
        let hello = Hello {
            version: 5,
            cipher: 2,
            more: 5,
            first: 9,
            size: 1500,
            window: 8192,
            kind: CONCLUSION,
            id: 7,
            cookie: 1,
            extra: vec![(1, Bytes::from_static(&[0; 12])), (5, name)],
        };
        noise::spoil(&[&hello.write()], 50_000, |b| {
            if let Some(h) = Hello::read(Bytes::copy_from_slice(b)) {
                address(&h.name());
                h.write();
            }
        });
        noise::spoil(
            &[&[0x12, 0x20, 0x29, 0, 0, 0, 0, 0, 2, 0, 2, 0, 0, 0, 4, 4, 9, 9, 9, 9, 8, 8, 8, 8, 7, 7, 7, 7, 6, 6, 6, 6, 1, 2, 3, 4, 5, 6, 7, 8, 1, 2, 3, 4, 5, 6, 7, 8]],
            3000,
            |b| drop(Seal::open(b, "the-key-of-the-dj")),
        );
    }

    #[test]
    fn names() {
        let of = |s: &str| address(s);
        for s in ["demo/the-key", "publish:demo/the-key", "#!::m=publish,r=demo/the-key", "demo%2Fthe-key"] {
            assert_eq!(of(s), ("demo".into(), "the-key".into()), "{s}");
        }
        assert_eq!(of("demo"), ("demo".into(), String::new()));
    }

    #[test]
    fn numbers_that_begin_again() {
        assert_eq!((after(3, 0x7fff_fffe), after(0x7fff_fffe, 3), next(0x7fff_ffff, 1), next(0, u32::MAX)), (5, -5, 0, 0x7fff_ffff));
    }

    /// RFC 3394, 4.1.
    #[test]
    fn a_locked_key() {
        let kek: Vec<u8> = (0..16).collect();
        let b = [0x1F, 0xA6, 0x8B, 0x0A, 0x81, 0x12, 0xB4, 0x47, 0xAE, 0xF3, 0x4B, 0xD8, 0xFB, 0x5A, 0x7B, 0x82, 0x9D, 0x3E, 0x86, 0x23, 0x71, 0xD2, 0xCF, 0xE5];
        let key = [0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xAA, 0xBB, 0xCC, 0xDD, 0xEE, 0xFF];
        assert_eq!(unwrap(&AES_128, &kek, &b).unwrap(), key);
        assert_eq!(unwrap(&AES_128, &key, &b), None);
    }

    /// Opens a door where one packet in `lose` never arrives, in both directions.
    async fn door(lose: u32) -> (u16, Porch) {
        let udp = Arc::new(tokio::net::UdpSocket::bind("127.0.0.1:0").await.unwrap());
        let (port, porch, to) = (udp.local_addr().unwrap().port(), Porch::default(), udp.clone());
        let n = Arc::new(AtomicU32::new(0));
        let lost = move || lose > 0 && n.fetch_add(1, Ordering::Relaxed) % lose == lose - 1;
        let gone = lost.clone();
        let s = Srt::new(porch.clone(), move |b, a| {
            if !gone() {
                let _ = to.try_send_to(b, a);
            }
        });
        tokio::spawn(async move {
            let mut b = [0; 2048];
            while let Ok((n, from)) = udp.recv_from(&mut b).await {
                if !lost() {
                    s.packet(&b[..n], from);
                }
            }
        });
        (port, porch)
    }

    async fn comes_in(lose: u32, more: &str) {
        let (port, porch) = door(lose).await;
        // A program that closes at once does not wait for the pieces that were lost, and on a busy computer it sends the last seconds all
        // together: what may be missing is the end, never the middle.
        let (to, seconds) = (format!("srt://127.0.0.1:{port}?streamid=demo/the-key-of-the-dj{more}"), if lose > 0 { 5 } else { 4 });
        let (ok, said) = film(&to, "mpegts", seconds).await;
        assert!(ok, "{said}");
        tokio::time::sleep(Duration::from_millis(500)).await;
        whole(&porch.0.lock().unwrap(), 2);
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn a_program_comes_in() {
        comes_in(0, "").await;
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn over_a_line_that_loses_pieces() {
        comes_in(20, "&latency=600000").await;
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn sealed() {
        for n in [16, 24, 32] {
            comes_in(0, &format!("&passphrase=the-key-of-the-dj&pbkeylen={n}")).await;
        }
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn who_cannot_come_in() {
        let (port, porch) = door(0).await;
        for more in ["demo/another", "demo/the-key-of-the-dj&passphrase=not-this-one"] {
            let t = Instant::now();
            let (ok, _) = film(&format!("srt://127.0.0.1:{port}?streamid={more}"), "mpegts", 2).await;
            assert!(!ok && t.elapsed() < Duration::from_secs(4), "{more}");
        }
        assert!(porch.0.lock().unwrap().pieces.is_empty());
    }
}
