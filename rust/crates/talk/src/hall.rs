//! Where the voices of a live show meet. Each one sends once, whatever the others are, and gets what the others send.

use crate::rtc::{Line, Server, Work};
use crate::rtp::Packet;
use crate::tape::{Take, Tape, Voice};
use crate::{law, rtc};
use serde::Deserialize;
use std::collections::HashMap;
use std::net::Ipv4Addr;
use std::path::PathBuf;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex, RwLock};
use std::time::{Duration, Instant};
use str0m::format::Codec;
use str0m::media::{KeyframeRequestKind, Mid};
use str0m::rtp::RtpWrite;
use str0m::{Event as Heard, Rtc};

pub const PHONES: usize = 3;
const PLACES: usize = 16;

/// What somebody can do in a hall.
#[derive(Clone, Copy, PartialEq, Debug)]
pub enum Role {
    /// Hears the others.
    Guest,
    /// Sees them too, and sends the sound for who is on the phone.
    Desk,
    /// A phone call.
    Phone,
}

/// Something that a seat must know.
#[derive(Clone, Debug, PartialEq)]
pub struct Event {
    /// Whether its line with the server works.
    pub line: bool,
    /// Who is in each of its places, in the order of the layout. None when only the line changed.
    pub slots: Option<Vec<String>>,
}

/// What each part of a connection is for, by its name in the offer.
#[derive(Clone, Debug, Default, Deserialize)]
#[serde(default)]
pub struct Layout {
    pub sound: String,
    pub mic: String,
    pub camera: String,
    /// For who is on the phone.
    #[serde(deserialize_with = "list")]
    pub calls: Vec<String>,
    #[serde(deserialize_with = "list")]
    pub voices: Vec<String>,
    #[serde(deserialize_with = "list")]
    pub phones: Vec<String>,
    #[serde(deserialize_with = "list")]
    pub faces: Vec<String>,
}

/// Browsers may send null for an empty list.
fn list<'a, D: serde::Deserializer<'a>>(d: D) -> Result<Vec<String>, D::Error> {
    Ok(Option::deserialize(d)?.unwrap_or_default())
}

#[derive(Clone, Copy, PartialEq, Debug)]
pub(crate) enum Kind {
    Sound,
    /// The voice alone of who sends more than that: only to record it.
    Mic,
    Camera,
    /// What who is on the phone hears.
    Call,
    /// A place for who is on the phone.
    Phone,
}

pub type Dial = Arc<dyn Fn(Packet) + Send + Sync>;
type Tell = Arc<dyn Fn(Event) + Send + Sync>;

/// What somebody sends.
pub(crate) struct Source {
    key: u64,
    pub seat: String,
    pub name: String,
    pub kind: Kind,
    /// The places where it goes: in which connection, and which one there.
    to: RwLock<Arc<Vec<(Line, usize)>>>,
    dial: RwLock<Option<Dial>>,
    /// Its own connection, and the name it has there.
    own: RwLock<Option<Line>>,
    mid: Mid,
}

impl Source {
    fn new(s: &Seated, kind: Kind, mid: &str) -> Arc<Source> {
        let (to, dial, own) = (RwLock::default(), RwLock::default(), RwLock::default());
        Arc::new(Source { key: next(), seat: s.id.clone(), name: s.name.clone(), kind, to, dial, own, mid: mid.into() })
    }

    fn pass(self: &Arc<Self>, hall: &Hall, p: Packet, codec: Codec) {
        if let Some(f) = self.dial.read().unwrap().as_ref() {
            f(p.clone());
        }
        let to = self.to.read().unwrap().clone();
        for (line, i) in to.iter() {
            let (p, i, from) = (p.clone(), *i, self.key);
            line.go(move |rtc, w: &mut Talk| w.write(rtc, i, from, p, codec));
        }
        if self.kind != Kind::Camera
            && let Some(t) = hall.tape.read().unwrap().as_ref()
        {
            t.put(self, p, codec);
        }
    }

    /// Wants a complete picture: whoever begins to watch needs one.
    fn ask(&self) {
        if self.kind == Kind::Camera
            && let Some(l) = self.own.read().unwrap().as_ref()
        {
            let mid = self.mid;
            l.go(move |rtc, _: &mut Talk| whole(rtc, mid));
        }
    }
}

fn whole(rtc: &mut Rtc, mid: Mid) {
    if let Some(s) = rtc.direct_api().stream_rx_by_mid(mid, None) {
        s.request_keyframe(KeyframeRequestKind::Pli);
    }
}

fn next() -> u64 {
    static N: AtomicU64 = AtomicU64::new(1);
    N.fetch_add(1, Ordering::Relaxed)
}

/// A place where somebody gets what another one sends. It is always there, and who is in it changes.
struct Slot {
    kind: Kind,
    from: Option<Arc<Source>>,
}

/// One of those who are there.
struct Seated {
    key: u64,
    id: String,
    name: String,
    role: Role,
    conn: Option<(u64, Line)>,
    up: bool,
    sound: Option<Arc<Source>>,
    mic: Option<Arc<Source>>,
    camera: Option<Arc<Source>>,
    calls: Vec<Arc<Source>>,
    /// Who each of the calls is for.
    dialed: [String; PHONES],
    slots: Vec<Slot>,
    dial: Option<Dial>,
    tell: Tell,
}

impl Seated {
    fn names(&self) -> Vec<String> {
        self.slots.iter().map(|s| s.from.as_ref().map(|o| o.seat.clone()).unwrap_or_default()).collect()
    }
}

pub struct Hall {
    s: Arc<Server>,
    seats: Mutex<Vec<Seated>>,
    tape: RwLock<Option<Arc<Tape>>>,
}

/// The place of somebody: it is theirs until they leave.
#[derive(Clone)]
pub struct Seat {
    hall: Arc<Hall>,
    key: u64,
}

impl Hall {
    pub fn new(s: Arc<Server>) -> Arc<Hall> {
        Arc::new(Hall { s, seats: Mutex::default(), tape: RwLock::default() })
    }

    /// Gives a place to somebody. `tell` is called when something changes for them.
    pub fn sit(self: &Arc<Self>, id: &str, name: &str, role: Role, tell: impl Fn(Event) + Send + Sync + 'static) -> Seat {
        let key = next();
        let (sound, mic, camera, calls, dialed) = (None, None, None, vec![], Default::default());
        let x = Seated {
            key,
            id: id.into(),
            name: name.into(),
            role,
            conn: None,
            up: false,
            sound,
            mic,
            camera,
            calls,
            dialed,
            slots: vec![],
            dial: None,
            tell: Arc::new(tell),
        };
        self.seats.lock().unwrap().push(x);
        Seat { hall: self.clone(), key }
    }

    /// A seat for somebody on the phone: what they say is given to the function that is returned, what they hear arrives to `dial`.
    pub fn call(self: &Arc<Self>, id: &str, name: &str, dial: Dial) -> (Seat, impl Fn(Packet) + Send + Sync + use<>) {
        let x = self.sit(id, name, Role::Phone, |_| {});
        let own = {
            let mut l = self.seats.lock().unwrap();
            let s = l.iter_mut().find(|s| s.key == x.key).expect("just added");
            let own = Source::new(s, Kind::Sound, "");
            (s.dial, s.up, s.sound) = (Some(dial), true, Some(own.clone()));
            own
        };
        self.arrange();
        let hall = self.clone();
        (x, move |p: Packet| own.pass(&hall, p.clone(), if p.kind == law::A { Codec::PCMA } else { Codec::PCMU }))
    }

    /// Begins to write the voices in a folder. The show began at that moment, maybe some time ago.
    pub fn record(&self, dir: PathBuf, begun: Instant) {
        *self.tape.write().unwrap() = Some(Tape::new(dir, begun));
    }

    pub fn records(&self) -> bool {
        self.tape.read().unwrap().is_some()
    }

    /// Ends the recording and says which files there are.
    pub async fn stop(&self) -> Vec<Voice> {
        let t = self.tape.write().unwrap().take();
        match t {
            Some(t) => t.stop().await,
            None => vec![],
        }
    }

    /// Gives a place to whoever speaks in front of whoever listens. Those who are in one stay there.
    fn arrange(&self) {
        let mut tell: Vec<(Tell, Event)> = vec![];
        let mut l = self.seats.lock().unwrap();
        let mut to: HashMap<u64, Vec<(Line, usize)>> = HashMap::new();
        for i in 0..l.len() {
            let mut want: Vec<(Kind, Arc<Source>)> = vec![];
            for (_, y) in l.iter().enumerate().filter(|(j, y)| *j != i && y.up) {
                let kind = if y.role == Role::Phone { Kind::Phone } else { Kind::Sound };
                want.extend(y.sound.iter().map(|o| (kind, o.clone())));
                want.extend(y.camera.iter().filter(|_| y.id != "host").map(|o| (Kind::Camera, o.clone())));
            }
            let x = &mut l[i];
            let mut changed = false;
            for s in &mut x.slots {
                let Some(from) = &s.from else { continue };
                match want.iter().position(|(k, o)| *k == s.kind && o.key == from.key) {
                    Some(n) => drop(want.remove(n)),
                    None => (s.from, changed) = (None, true),
                }
            }
            for (n, s) in x.slots.iter_mut().enumerate() {
                if s.from.is_none()
                    && let Some(n) = want.iter().position(|(k, _)| *k == s.kind)
                {
                    let from = want.remove(n).1;
                    if s.kind == Kind::Camera {
                        let from = from.clone();
                        tokio::spawn(async move {
                            for d in [0, 700, 1300] {
                                tokio::time::sleep(Duration::from_millis(d)).await; // the first one may get lost
                                from.ask();
                            }
                        });
                    }
                    (s.from, changed) = (Some(from), true);
                }
                if let (Some(from), Some((_, line))) = (&s.from, &x.conn) {
                    to.entry(from.key).or_default().push((line.clone(), n));
                }
            }
            if changed || !x.up {
                tell.push((x.tell.clone(), Event { line: x.up, slots: Some(x.names()) }));
            }
        }
        for o in l.iter().flat_map(|x| x.sound.iter().chain(&x.camera)) {
            *o.to.write().unwrap() = Arc::new(to.remove(&o.key).unwrap_or_default());
        }
        drop(l);
        tell.into_iter().for_each(|(f, e)| f(e));
    }

    /// The line of a seat works, or not any more.
    fn turned(&self, seat: u64, conn: u64, up: bool) {
        let tell = {
            let mut l = self.seats.lock().unwrap();
            let Some(x) = l.iter_mut().find(|x| x.key == seat && x.conn.as_ref().is_some_and(|c| c.0 == conn) && x.up != up) else { return };
            x.up = up;
            x.tell.clone()
        };
        self.arrange();
        tell(Event { line: up, slots: None });
    }
}

/// Sends each of the sounds that a desk makes for the phones to the right one.
fn aim(l: &[Seated]) {
    for x in l {
        for (o, id) in x.calls.iter().zip(&x.dialed) {
            let to = l.iter().find(|y| !id.is_empty() && y.id == *id && y.role == Role::Phone);
            *o.dial.write().unwrap() = to.and_then(|y| y.dial.clone());
        }
    }
}

impl Seat {
    /// Frees the place.
    pub fn leave(&self) {
        let gone = {
            let mut l = self.hall.seats.lock().unwrap();
            let gone = l.iter().position(|x| x.key == self.key).map(|i| l.remove(i));
            aim(&l);
            gone
        };
        if let Some(x) = gone {
            if let Some((_, line)) = x.conn {
                line.end();
            }
            self.hall.arrange();
        }
    }

    /// Opens the line of a seat, in place of the one it had.
    pub fn connect(&self, offer: &str, l: &Layout, at: &[Ipv4Addr]) -> Result<String, String> {
        if l.voices.len() > PLACES || l.phones.len() > PHONES || l.calls.len() > PHONES || l.faces.len() > PLACES {
            return Err("too many places".into());
        }
        let h = &self.hall;
        let places: Vec<(Kind, &String)> =
            [(Kind::Sound, &l.voices), (Kind::Phone, &l.phones), (Kind::Camera, &l.faces)].into_iter().flat_map(|(k, l)| l.iter().map(move |n| (k, n))).collect();
        let mut seats = h.seats.lock().unwrap();
        let Some(x) = seats.iter_mut().find(|x| x.key == self.key) else { return Err("nobody is there".into()) };
        let own = |kind, name: &str| (!name.is_empty()).then(|| Source::new(x, kind, name));
        let (sound, mic, camera) = (own(Kind::Sound, &l.sound), own(Kind::Mic, &l.mic), own(Kind::Camera, &l.camera));
        let calls: Vec<Arc<Source>> = l.calls.iter().filter_map(|n| own(Kind::Call, n)).collect();
        let mine: HashMap<Mid, Arc<Source>> = calls.iter().chain(&sound).chain(&mic).chain(&camera).map(|o| (o.mid, o.clone())).collect();
        let conn = next();
        let outs = places.iter().map(|(k, n)| Out::new(*k, n)).collect();
        let all: Vec<Arc<Source>> = mine.values().cloned().collect();
        let work = Talk { hall: h.clone(), seat: self.key, conn, mine, outs };
        let (answer, line) = h.s.open(rtc::room(), offer, at, work)?;
        for o in &all {
            *o.own.write().unwrap() = Some(line.clone());
        }
        let old = x.conn.replace((conn, line));
        x.up = false;
        (x.sound, x.mic, x.camera, x.calls) = (sound, mic, camera, calls);
        x.slots = places.iter().map(|(kind, _)| Slot { kind: *kind, from: None }).collect();
        let role = x.role;
        aim(&seats);
        drop(seats);
        if let Some((_, old)) = old {
            old.end();
        }
        h.arrange();
        // The quality of a studio: calls between browsers settle for little. A desk sends the music too.
        let rate = if role == Role::Desk { "256000" } else { "128000" };
        Ok(answer.replace("useinbandfec=1", &format!("useinbandfec=1;maxaveragebitrate={rate}")))
    }

    /// Decides who hears each of the sounds that a desk makes for the phones.
    pub fn dial(&self, i: usize, id: &str) {
        let mut l = self.hall.seats.lock().unwrap();
        if let Some(x) = l.iter_mut().find(|x| x.key == self.key)
            && i < PHONES
        {
            x.dialed[i] = id.into();
            aim(&l);
        }
    }

    /// Says once more who is in each place: whoever listens to it has just come back.
    pub fn again(&self) {
        let l = self.hall.seats.lock().unwrap();
        let Some(x) = l.iter().find(|x| x.key == self.key) else { return };
        let (tell, e) = (x.tell.clone(), Event { line: x.up, slots: Some(x.names()) });
        drop(l);
        tell(e);
    }

    /// Whether the line of a seat works.
    pub fn up(&self) -> bool {
        self.hall.seats.lock().unwrap().iter().any(|x| x.key == self.key && x.up)
    }
}

/// One end of a place, in the connection of who listens. For them, all those that ever arrive there are one long stream.
struct Out {
    mid: Mid,
    kind: Kind,
    from: u64,
    /// The last number written: it never goes back to zero.
    seq: i64,
    ts: u32,
    at: Instant,
    d_seq: u16,
    d_ts: u32,
    begun: bool,
}

impl Out {
    fn new(kind: Kind, name: &str) -> Out {
        Out { mid: name.into(), kind, from: 0, seq: 0, ts: 0, at: Instant::now(), d_seq: 0, d_ts: 0, begun: false }
    }

    /// The number, the moment and the mark that a packet has here.
    fn place(&mut self, from: u64, p: &Packet, rate: u32) -> Option<(u64, u32, bool)> {
        let mut mark = p.mark;
        if self.from != from {
            self.from = from;
            if self.begun {
                self.d_seq = (self.seq as u16).wrapping_add(1).wrapping_sub(p.seq);
                let gap = (self.at.elapsed().as_secs_f64() * rate as f64).max(1.0) as u32;
                self.d_ts = self.ts.wrapping_add(gap).wrapping_sub(p.ts);
            }
            mark |= self.kind != Kind::Camera;
        }
        let (n, ts) = (p.seq.wrapping_add(self.d_seq), p.ts.wrapping_add(self.d_ts));
        let seq = if self.begun { self.seq + n.wrapping_sub(self.seq as u16) as i16 as i64 } else { n as i64 };
        if !self.begun || seq > self.seq {
            (self.seq, self.ts, self.at, self.begun) = (seq, ts, Instant::now(), true);
        }
        Some((u64::try_from(seq).ok()?, ts, mark))
    }

    fn wants(&self, c: Codec) -> bool {
        match self.kind {
            Kind::Sound => c == Codec::Opus,
            Kind::Phone => matches!(c, Codec::PCMU | Codec::PCMA),
            _ => matches!(c, Codec::Vp8 | Codec::H264),
        }
    }
}

/// The connection of somebody.
struct Talk {
    hall: Arc<Hall>,
    seat: u64,
    conn: u64,
    mine: HashMap<Mid, Arc<Source>>,
    outs: Vec<Out>,
}

impl Talk {
    fn write(&mut self, rtc: &mut Rtc, i: usize, from: u64, p: Packet, codec: Codec) {
        let Some(o) = self.outs.get_mut(i).filter(|o| o.wants(codec)) else { return };
        let Some(media) = rtc.media(o.mid) else { return };
        let Some(form) = rtc.codec_config().params().iter().find(|c| c.spec().codec == codec && media.remote_pts().contains(&c.pt())) else { return };
        let (pt, rate) = (form.pt(), form.spec().clock_rate.get());
        let Some((seq, ts, mark)) = o.place(from, &p, rate) else { return };
        let mut api = rtc.direct_api();
        if let Some(s) = api.stream_tx_by_mid(o.mid, None) {
            s.write_rtp(RtpWrite::new(pt, seq.into(), ts, Instant::now(), p.body).marker(mark).nackable(o.kind == Kind::Camera));
        }
    }
}

impl Work for Talk {
    fn event(&mut self, rtc: &mut Rtc, e: Heard) {
        match e {
            Heard::Connected => {
                self.hall.turned(self.seat, self.conn, true);
                self.mine.values().filter(|o| o.kind == Kind::Camera).for_each(|o| whole(rtc, o.mid));
            }
            Heard::RtpPacket(p) if !p.payload.is_empty() => {
                let Some(form) = rtc.codec_config().params().iter().find(|c| c.pt() == p.header.payload_type) else { return };
                let codec = form.spec().codec;
                let Some(mid) = rtc.direct_api().stream_rx(&p.header.ssrc).map(|s| s.mid()) else { return };
                if let Some(o) = self.mine.get(&mid) {
                    let kind = if codec == Codec::PCMA { law::A } else { law::MU };
                    let x = Packet { kind, mark: p.header.marker, seq: p.header.sequence_number, ts: p.header.timestamp, ssrc: *p.header.ssrc, body: p.payload.clone() };
                    o.pass(&self.hall, x, codec);
                }
            }
            Heard::KeyframeRequest(r) => {
                let l = self.hall.seats.lock().unwrap();
                let x = l.iter().find(|x| x.conn.as_ref().is_some_and(|c| c.0 == self.conn));
                let from = self.outs.iter().position(|o| o.mid == r.mid).and_then(|i| x?.slots.get(i)?.from.clone());
                drop(l);
                if let Some(o) = from {
                    o.ask();
                }
            }
            _ => {}
        }
    }

    fn over(&mut self) {
        self.hall.turned(self.seat, self.conn, false);
    }
}

impl Take for Arc<Source> {
    fn who(&self) -> Option<(&str, &str)> {
        // The sound of a desk is not recorded: it is the show itself. Its microphone is.
        let show = self.kind == Kind::Call || self.kind == Kind::Sound && self.seat == "host";
        (!show).then_some((&self.seat, &self.name))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn one_long_stream() {
        let mut o = Out::new(Kind::Sound, "1");
        let p = |seq, ts| Packet { seq, ts, ..Default::default() };
        assert_eq!(o.place(7, &p(65534, 100), 48000), Some((65534, 100, true)));
        assert_eq!(o.place(7, &p(0, 2020), 48000), Some((65536, 2020, false)), "the numbers go on after the end of the wheel");
        assert_eq!(o.place(7, &p(65535, 1060), 48000), Some((65535, 1060, false)), "who arrives late keeps its number");
        o.at = Instant::now() - Duration::from_secs(1);
        let (seq, ts, mark) = o.place(8, &p(4000, 9), 48000).unwrap();
        assert!(seq == 65537 && mark && (50020..51000).contains(&ts), "{seq} {ts}");
        assert_eq!(o.place(8, &p(4001, 969), 48000).map(|x| x.0), Some(65538));
        assert_eq!(Out::new(Kind::Sound, "1").place(7, &p(2, 0), 48000).unwrap().0, 2);
    }
}
