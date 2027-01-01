//! The process of a station: it makes its sound and gives it to whoever listens, whatever happens to the rest of OpenRegia.

mod ads;
mod ahead;
mod beginning;
mod calls;
mod calm;
mod crowd;
mod fmp4;
mod frame;
mod hls;
pub mod limits;
mod live;
mod master;
mod mount;
mod outside;
mod past;
mod people;
mod pour;
mod relay;
mod tape;
mod tone;
mod web;

pub use mount::{MOST_BURST, codec_of};

use ads::{Ad, Turn};
use ahead::{Clock, Wish};
use base::Time;
use crowd::Crowd;
use hls::Hls;
use master::{BLOCK, Master, Shown};
use mount::{Mount, PIECE, thread};
use past::Past;
use people::People;
use rustix::fd::OwnedFd;
use sound::ear::Tone;
use sound::encode::{Codec, Names};
use sound::{Engine, Event, RATE, SILENCE, to_16};
use std::collections::HashMap;
use std::io::Result;
use std::os::unix::net::{UnixListener, UnixStream};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicI64, Ordering};
use std::sync::mpsc::{Receiver, Sender, channel};
use std::sync::{Arc, Mutex, OnceLock, RwLock};
use std::time::Duration;
use wire::{Config, Found, Kind, Letter, News, Order, Outbox, Question, State};

/// Speaks to the control process, when there is one.
#[derive(Clone, Default)]
pub struct Tell(Arc<Mutex<Option<Outbox>>>);

impl Tell {
    pub fn note(&self, n: News) {
        if let Some(o) = &*self.0.lock().unwrap() {
            o.note(&n);
        }
    }
}

type Work = Box<dyn FnOnce(&mut Engine) + Send>;

pub struct Station {
    pub master: Arc<Master>,
    pub crowd: Crowd,
    pub people: Arc<People>,
    pub calls: Arc<calls::Calls>,
    pub tell: Tell,
    config: RwLock<Config>,
    mounts: RwLock<Vec<Arc<Mount>>>,
    hidden: Mutex<Vec<Arc<Mount>>>, // encoders for other servers, when no address has the same sound
    hls: RwLock<Option<Arc<Hls>>>,
    past: RwLock<Option<Arc<Past>>>,
    relays: Mutex<Vec<relay::Relay>>,
    parts: Mutex<HashMap<String, (i64, i64)>>,
    live: live::Current,
    outside: Mutex<HashMap<i64, outside::Source>>, // 0 is the show of another radio
    engine: Mutex<Option<Sender<Work>>>,           // there is one while the station is on air
    air: Mutex<()>,                                // one change at a time
    since: AtomicI64,
    now: Mutex<Option<News>>,
    want: Mutex<Option<u64>>,
    shown: Mutex<Arc<Shown>>,
    told: Mutex<HashMap<String, (bool, String, String)>>,
    ads: Mutex<Vec<Arc<Ad>>>, // that wait for their turn
    folder: OnceLock<PathBuf>,
    // For when OpenRegia is replaced: see `ahead`.
    wish: Mutex<Option<Wish>>,
    songs: Mutex<Vec<(i64, i64)>>,
    parted: Mutex<Option<(Arc<porter::Doors>, String)>>,
    hurries: AtomicI64, // 1: somebody does not want to wait. Below zero: the station plays by itself
}

impl Station {
    pub fn new() -> Result<Arc<Station>> {
        let (people, tell) = (Arc::new(People::default()), Tell::default());
        Ok(Arc::new(Station {
            master: Arc::default(),
            crowd: Crowd::start(people.clone(), tell.clone())?,
            people,
            calls: Arc::default(),
            tell,
            config: RwLock::default(),
            mounts: RwLock::default(),
            hidden: Mutex::default(),
            hls: RwLock::default(),
            past: RwLock::default(),
            relays: Mutex::default(),
            parts: Mutex::default(),
            live: Mutex::default(),
            outside: Mutex::default(),
            engine: Mutex::default(),
            air: Mutex::default(),
            since: AtomicI64::new(0),
            now: Mutex::default(),
            want: Mutex::default(),
            shown: Mutex::default(),
            told: Mutex::default(),
            ads: Mutex::default(),
            folder: OnceLock::new(),
            wish: Mutex::default(),
            songs: Mutex::default(),
            parted: Mutex::default(),
            hurries: AtomicI64::new(-1),
        }))
    }

    pub fn config(&self) -> Config {
        self.config.read().unwrap().clone()
    }

    pub fn mount(&self, name: &str) -> Option<Arc<Mount>> {
        self.mounts.read().unwrap().iter().find(|m| m.name == name).cloned()
    }

    pub fn past(&self) -> Option<Arc<Past>> {
        self.past.read().unwrap().clone()
    }

    pub fn part(&self, key: &str) -> (i64, i64) {
        self.parts.lock().unwrap().get(key).copied().unwrap_or_default()
    }

    /// Changes what has changed, and nothing else.
    pub fn configure(self: &Arc<Self>, new: Config) {
        let old = std::mem::replace(&mut *self.config.write().unwrap(), new.clone());
        let hls = new.hls.clone().filter(|h| !h.qualities.is_empty());
        let mut keep = MOST_BURST + 1.0;
        {
            let mut mine = self.hls.write().unwrap();
            match (&*mine, hls) {
                (Some(h), Some(w)) if h.takes(&w) => {}
                (_, w) => {
                    if let Some(h) = mine.take() {
                        h.stop();
                    }
                    *mine = w.map(|w| Hls::new(w, self.master.clone(), self.tell.clone()));
                }
            }
            if let Some(h) = &*mine {
                keep = keep.max(h.reserve());
            }
        }
        self.master.keep(keep);
        self.crowd.limit.store(new.bandwidth * 125, Ordering::Relaxed);
        if (old.cores, old.memory) != (new.cores, new.memory) {
            limits::stay(limits::Cores::some(new.cores, new.station as usize).as_ref());
            limits::memory(new.memory);
        }
        let mut gone = vec![];
        {
            let mut mounts = self.mounts.write().unwrap();
            mounts.retain(|m| {
                let stays = new.mounts.iter().any(|w| w.name == m.name);
                if !stays {
                    gone.push(m.clone());
                }
                stays
            });
            for w in &new.mounts {
                match mounts.iter().find(|m| m.name == w.name) {
                    Some(m) => m.set(w.clone(), new.reserve),
                    None => mounts.push(self.new_mount(w.clone(), new.reserve)),
                }
            }
        }
        for m in gone {
            m.close();
            for p in self.people.present().iter().filter(|p| p.visitor.mount == m.name) {
                self.people.send_away(p.visitor.id);
            }
        }
        {
            let mut past = self.past.write().unwrap();
            if past.as_ref().map(|p| &p.want) != new.past.as_ref() {
                if let Some(p) = past.take() {
                    p.close(); // whoever was there comes back live
                }
                if let Some((w, m)) = new.past.clone().and_then(|w| Some((w.clone(), self.mount(&w.mount)?))) {
                    *past = Past::start(w, m).inspect_err(|why| tracing::error!(why, "the last minutes cannot be kept")).ok();
                }
            }
        }
        {
            let mut relays = self.relays.lock().unwrap();
            relays.retain(|r| new.relays.contains(&r.want) && (&old.name, &old.genre) == (&new.name, &new.genre));
            for w in &new.relays {
                if !relays.iter().any(|r| r.want == *w) {
                    relays.push(relay::start(self, w.clone(), new.name.clone(), new.genre.clone()));
                }
            }
        }
        if old.sound != new.sound {
            self.play(move |e| e.apply(new.sound));
        }
        if self.master.on()
            && let Some(h) = self.hls.read().unwrap().as_ref().filter(|h| !h.want.sleeps)
        {
            h.wake();
        }
        self.tell_mounts();
    }

    fn new_mount(self: &Arc<Self>, w: wire::Mount, reserve: f64) -> Arc<Mount> {
        let crowd = self.crowd.clone();
        Mount::new(w, reserve, self.master.clone(), self.tell.clone(), Box::new(move || crowd.ring()))
    }

    /// An address with this sound, or an encoder that nobody sees.
    pub fn encoded(self: &Arc<Self>, codec: Codec, kbps: u32) -> Arc<Mount> {
        let same = |m: &&Arc<Mount>| {
            let w = m.want();
            w.from.is_none() && w.codec == codec && w.kbps == kbps && w.tone == Tone::Station
        };
        if let Some(m) = self.mounts.read().unwrap().iter().find(same) {
            return m.clone();
        }
        let mut hidden = self.hidden.lock().unwrap();
        if let Some(m) = hidden.iter().find(same) {
            return m.clone();
        }
        let m = self.new_mount(wire::Mount { name: format!(".{codec:?}-{kbps}"), codec, kbps, sleeps: true, from: None, own: String::new(), tone: Tone::Station }, 0.0);
        hidden.push(m.clone());
        m
    }

    /// Lets go of the encoders that no other server needs.
    pub fn unused(&self) {
        self.hidden.lock().unwrap().retain(|m| {
            let used = m.users.load(Ordering::Relaxed) > 0;
            if !used {
                m.close();
            }
            used
        });
    }

    /// Does something to the engine, between a block and the next. Nothing happens if the station is off.
    pub fn play(&self, work: impl FnOnce(&mut Engine) + Send + 'static) {
        if let Some(e) = &*self.engine.lock().unwrap() {
            let _ = e.send(Box::new(work));
        }
    }

    /// Asks the engine something, and waits for the answer.
    fn ask<T: Send + 'static>(&self, what: impl FnOnce(&mut Engine) -> T + Send + 'static) -> Option<T> {
        let (tx, rx) = channel();
        self.play(move |e| drop(tx.send(what(e))));
        rx.recv_timeout(Duration::from_secs(2)).ok()
    }

    /// On air, or off. Whoever is listening stays, and waits for the sound to come back.
    pub fn air(self: &Arc<Self>, on: bool) {
        self.air_from(on, None);
    }

    fn air_from(self: &Arc<Self>, on: bool, back: Option<(i64, wire::Return)>) {
        let _one = self.air.lock().unwrap();
        if on == self.engine.lock().unwrap().is_some() {
            return;
        }
        if on {
            let (tx, rx) = channel();
            let engine = Engine::new(self.config.read().unwrap().sound.clone(), false);
            *self.engine.lock().unwrap() = Some(tx);
            self.since.store(Time::now().millis(), Ordering::Relaxed);
            *self.shown.lock().unwrap() = Arc::default();
            match &back {
                Some((from, _)) => self.master.set_on_at(true, *from),
                None => self.master.set_on(true),
            }
            let me = self.clone();
            thread("engine", 1024, move || me.run(engine, &rx, back.map(|b| b.1)));
            if let Some(h) = self.hls.read().unwrap().as_ref().filter(|h| !h.want.sleeps) {
                h.wake();
            }
        } else {
            self.end_live();
            self.outside.lock().unwrap().clear();
            *self.engine.lock().unwrap() = None; // the engine ends when nobody can speak to it any more
            self.master.set_on(false);
            self.since.store(0, Ordering::Relaxed);
            *self.now.lock().unwrap() = None;
            *self.want.lock().unwrap() = None;
            if let Some(h) = &*self.hls.read().unwrap() {
                h.stop();
            }
        }
        for m in self.mounts.read().unwrap().iter().chain(self.hidden.lock().unwrap().iter()) {
            m.air(on);
        }
        self.tell_mounts();
    }

    /// Makes the sound, at the pace of the clock.
    fn run(self: Arc<Self>, mut engine: Engine, work: &Receiver<Work>, back: Option<wire::Return>) {
        let mut clock = Clock::new();
        if let Some(r) = back {
            let Some(e) = self.stand_in(r, engine, work, &mut clock) else { return };
            engine = e;
        }
        let mut sound = [SILENCE; BLOCK];
        let mut events = vec![];
        let mut turn = Turn::default();
        loop {
            loop {
                match work.try_recv() {
                    Ok(w) => w(&mut engine),
                    Err(std::sync::mpsc::TryRecvError::Empty) => break,
                    Err(_) => return,
                }
            }
            let wish = self.wish.lock().unwrap().take();
            if let Some(Wish::Ahead(seconds, tx)) = wish {
                return self.leave(engine, work, clock, seconds, &tx);
            }
            let at = engine.at();
            engine.render(&mut sound, &mut events);
            let mut pcm = Vec::with_capacity(BLOCK);
            to_16(&sound, &mut pcm);
            for e in events.drain(..) {
                if let Event::OnAir { at: place, id, .. } = e {
                    turn.next(id.and_then(|id| self.ad(id)), self.master.place() + place.saturating_sub(at) as i64);
                }
                self.event(e, at);
            }
            if turn.on() {
                let here = self.master.place();
                if !engine.on_tracks() {
                    turn.next(None, here); // something else took its place
                } else if let Some((id, on)) = turn.hear(&pcm, here) {
                    self.tell.note(News::Ad { id, on });
                }
            }
            let shown = self.shown.lock().unwrap().clone();
            self.master.push(pcm, engine.untouched().map(<[_]>::to_vec), &shown, turn.ad());
            clock.gave(BLOCK);
            clock.wait();
        }
    }

    /// The ad of a track that goes on air, if it is not the same everywhere.
    fn ad(&self, id: i64) -> Option<Arc<Ad>> {
        let mut l = self.ads.lock().unwrap();
        let i = l.iter().position(|a| a.id == id)?;
        Some(l.swap_remove(i))
    }

    fn event(&self, e: Event, block: u64) {
        match e {
            Event::Want(turn) => {
                *self.want.lock().unwrap() = Some(turn);
                self.tell.note(News::Want(turn));
            }
            Event::Failed { id, why } => self.tell.note(News::Failed { id, why }),
            Event::Silence(on) => self.tell.note(News::Silence(on)),
            Event::OnAir { at, id, tags } => {
                if let Some(n) = ahead::names(&tags) {
                    self.show(n);
                }
                let n = News::OnAir { at: Time::now().millis() + (at.saturating_sub(block) * 1000 / RATE as u64) as i64, id, tags };
                *self.now.lock().unwrap() = Some(n.clone());
                self.tell.note(n);
            }
        }
    }

    fn show(&self, names: Names) {
        *self.shown.lock().unwrap() = Arc::new(Shown::new(names));
        self.tell_mounts();
    }

    /// Says what has changed among the addresses.
    fn tell_mounts(&self) {
        let title = self.shown.lock().unwrap().text.clone();
        let mut told = self.told.lock().unwrap();
        for m in self.mounts.read().unwrap().iter() {
            let s = m.state(&title);
            let new = (s.online, s.kind.clone(), s.title.clone());
            if told.get(&m.name) != Some(&new) {
                told.insert(m.name.clone(), new);
                self.tell.note(News::Mount(s));
            }
        }
    }

    fn end_live(&self) {
        if let Some(l) = self.live.lock().unwrap().take() {
            l.end();
        }
    }

    fn live_over(&self, l: &Arc<live::Live>) {
        self.live.lock().unwrap().take_if(|x| Arc::ptr_eq(x, l));
    }

    fn order(self: &Arc<Self>, o: Order, letter: Letter) {
        let mut files = letter.files.into_iter();
        match o {
            Order::Config(c) => self.configure(*c),
            Order::Air(on) => self.air(on),
            Order::Return(r) => self.come_back(*r),
            Order::Hurry => self.hurry(),
            Order::Track { turn, track } => {
                self.want.lock().unwrap().take_if(|w| *w == turn);
                self.play(move |e| e.load(turn, track));
            }
            Order::Ad(ad) => match Ad::read(ad) {
                Ok(ad) => {
                    let mut l = self.ads.lock().unwrap();
                    l.retain(|a| a.id > ad.id - 20 && a.id != ad.id); // what was given and never went on air
                    l.push(Arc::new(ad));
                }
                Err(e) => tracing::error!(err = %e, "the versions of an ad cannot be read: everybody hears the same"),
            },
            Order::Skip => {
                self.hurry();
                self.play(|e| e.skip());
            }
            Order::Refresh => self.play(|e| e.refresh()),
            Order::Resume(on) => self.play(move |e| e.set_resume(on)),
            Order::Leave => self.play(|e| e.leave()),
            Order::Listen(v) => {
                let Some(socket) = files.next() else { return };
                self.listen(v, socket, letter.bytes);
            }
            Order::Send(ids) => ids.into_iter().for_each(|id| self.people.send_away(id)),
            Order::Recorded { id, record } => {
                if !self.people.recorded(id, record) {
                    self.tell.note(News::Gone { id, record, bytes: 0, slow: false }); // they left before they were written down
                }
            }
            Order::Part { key, from, to } => {
                let mut parts = self.parts.lock().unwrap();
                if from == 0 {
                    parts.remove(&key)
                } else {
                    parts.insert(key, (from, to))
                };
            }
            Order::Live(show) => {
                let Some(socket) = files.next() else { return };
                self.hurry();
                self.end_live();
                let id = show.id;
                match live::receive(self, show, socket, letter.bytes) {
                    Ok(l) => *self.live.lock().unwrap() = Some(l),
                    Err(e) => self.tell.note(News::LiveOver { id, bytes: 0, why: e.to_string(), recorded: false }),
                }
            }
            Order::LiveOver => self.end_live(),
            Order::LiveTitle(n) => self.show(n),
            Order::Shared(url) => {
                let mut o = self.outside.lock().unwrap();
                o.remove(&0);
                let line = url.map(|u| {
                    let (s, l) = outside::source(&u, SHARED_RESERVE, SHARED_RESERVE * 2.0);
                    o.insert(0, s);
                    l
                });
                self.play(move |e| e.set_shared(line));
            }
            Order::SharedOnAir(on) => self.play(move |e| e.open_shared(on)),
            Order::RemoteOnAir { id, on } => {
                let mut o = self.outside.lock().unwrap();
                o.remove(&id);
                let line = self.config.read().unwrap().remotes.iter().find(|r| on && r.id == id).map(|r| {
                    let reserve = r.reserve.max(5.0);
                    let (s, l) = outside::source(&r.url, reserve, reserve * 2.0);
                    o.insert(id, s);
                    l
                });
                self.play(move |e| e.set_remote(id, line));
            }
            Order::Tap { what, past } => {
                if let Some(socket) = files.next() {
                    calm::tap(self, socket, what, past);
                }
            }
            Order::Bye => {
                self.air(false);
                std::process::exit(0);
            }
        }
    }

    fn listen(self: &Arc<Self>, v: wire::Visitor, socket: OwnedFd, hello: Vec<u8>) {
        let gone = News::Gone { id: v.id, record: 0, bytes: 0, slow: false };
        let Some(m) = self.mount(&v.mount) else { return self.tell.note(gone) };
        match self.people.enter(v, &socket) {
            Ok(p) => calm::receive(self, socket, p, m, hello),
            Err(e) => {
                tracing::error!(err = %e, "a listener cannot come in");
                self.tell.note(gone);
            }
        }
    }

    fn answer(self: &Arc<Self>, q: Question, id: u32, to: &Outbox) {
        match q {
            Question::Status => {
                let (holes, silent) = self.master.trouble();
                let (qualities, hls_asleep) = self.hls.read().unwrap().as_ref().map_or((vec![], true), |h| h.measures());
                let s = State {
                    mixer: self.ask(|e| e.status()),
                    past: self.past().and_then(|p| p.since()).unwrap_or(0),
                    holes,
                    silent,
                    dropped: self.crowd.dropped.load(Ordering::Relaxed) as i64,
                    qualities,
                    hls_asleep,
                };
                to.answer(id, &s, vec![]);
            }
            Question::Ahead(seconds) => {
                let (me, to) = (self.clone(), to.clone());
                thread("ahead", 256, move || _ = to.answer(id, &me.get_ready(seconds), vec![]));
            }
            Question::Cut(c) => {
                let (me, to) = (self.clone(), to.clone());
                thread("cut", 512, move || _ = to.answer(id, &me.cut(*c), vec![]));
            }
            Question::Present => drop(to.answer(id, &self.people.present(), vec![])),
            Question::Heard(tag) => drop(to.answer(id, &self.people.heard(&tag), vec![])),
            Question::Mounts => {
                let title = self.shown.lock().unwrap().text.clone();
                let l: Vec<_> = self.mounts.read().unwrap().iter().map(|m| m.state(&title)).collect();
                to.answer(id, &l, vec![]);
            }
            Question::File { name, piece, part, spot } => {
                let Some(h) = self.hls.read().unwrap().clone() else {
                    to.answer(id, &Found::default(), vec![]);
                    return;
                };
                let to = to.clone();
                // It may have to wait for what is not there yet.
                thread("file", 128, move || {
                    let f = h.file(&name, piece, part, &spot);
                    let (there, (b, own)) = (f.is_some(), f.unwrap_or_default());
                    to.answer(id, &Found { there, own }, b.to_vec());
                });
            }
        }
    }

    /// Speaks with a control process until it goes away. Only one at a time: the last that comes.
    fn serve(self: &Arc<Self>, socket: UnixStream) -> Result<()> {
        let (out, mut inbox) = wire::link(socket)?;
        {
            let mut tell = self.tell.0.lock().unwrap();
            if let Some(old) = tell.replace(out.clone()) {
                old.close();
            }
            let title = self.shown.lock().unwrap().text.clone();
            // Said while nobody else can speak: nothing gets lost between this and what comes next.
            out.note(&News::Hello {
                version: env!("CARGO_PKG_VERSION").into(),
                process: std::process::id(),
                on: self.master.on(),
                since: self.since.load(Ordering::Relaxed),
                present: self.people.present(),
                mounts: self.mounts.read().unwrap().iter().map(|m| m.state(&title)).collect(),
                show: self.live.lock().unwrap().as_ref().map(|l| l.show.clone()),
                now: self.now.lock().unwrap().clone().map(Box::new),
                want: *self.want.lock().unwrap(),
            });
        }
        while let Some(l) = inbox.next()? {
            match l.kind {
                Kind::Question => match l.read::<Question>() {
                    Ok(q) => self.answer(q, l.id, &out),
                    Err(e) => tracing::error!(err = %e, "a question that is not understood"),
                },
                _ => match l.read::<Order>() {
                    Ok(o) => self.order(o, l),
                    Err(e) => tracing::error!(err = %e, "an order that is not understood"),
                },
            }
        }
        Ok(())
    }
}

/// Seconds of another radio's show that are kept in reserve: see `core::shared`.
pub const SHARED_RESERVE: f64 = 8.0;
/// The socket of a station, in its folder.
pub const SOCKET: &str = "station.sock";

/// The whole life of a station process.
pub fn run(folder: &Path, memory: u64) -> Result<()> {
    limits::process(memory, 65536);
    let path = folder.join(SOCKET);
    let _ = std::fs::remove_file(&path);
    let door = UnixListener::bind(&path)?;
    let st = Station::new()?;
    let _ = st.folder.set(folder.to_path_buf());
    // Somebody else's streams come and go on their own: once in a while it looks at how they are.
    let watch = st.clone();
    thread("watch", 128, move || {
        loop {
            std::thread::sleep(Duration::from_secs(2));
            if watch.mounts.read().unwrap().iter().any(|m| m.want().from.is_some()) {
                watch.tell_mounts();
            }
        }
    });
    for s in door.incoming() {
        let (s, st) = (s?, st.clone());
        thread("control", 512, move || {
            if let Err(e) = st.serve(s) {
                tracing::warn!(err = %e, "the control process went away");
            }
        });
    }
    Ok(())
}

/// How long the pieces of an address are, in seconds.
pub const STEP: f64 = PIECE;
