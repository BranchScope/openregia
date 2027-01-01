//! An update replaces this program, and who listens does not notice: they stay with the carrier meanwhile, with the sound that each station has
//! made for them before leaving. The next program finds all of it there, and takes them back where a track is alone on air. See `porter` for
//! who keeps them, and `station::ahead` for the sound.

use crate::engine::Engine;
use crate::hub::Client;
use crate::{App, Noted, Result, other};
use data::{Mount, QueueItem, Station, Time};
use porter::{Doors, Listener, Stock};
use rustix::fd::OwnedFd;
use serde::{Deserialize, Serialize};
use sound::{RATE, Track};
use std::collections::{BTreeMap, HashSet};
use std::io::{BufWriter, Write};
use std::path::Path;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, AtomicI64, AtomicUsize, Ordering};
use std::time::{Duration, Instant};
use tokio::sync::watch;
use tokio::time::{sleep, timeout};
use wire::{Cut, Order, Question, Ready, Return, Returning, Visitor};

/// How much sound is made for who listens, beyond the end of a track.
const STOCK: f64 = 240.0;
/// What a station needs to open a track, and to get used to it.
const PREPARES: f64 = 4.0;
/// Seconds of a track that nobody hears, when the station takes it over in the middle: its processing gets used to the music.
const LEAD: f64 = 20.0;
/// What this program may need to leave, once it was told to.
const LEAVING: f64 = 85.0;
/// What the station leaves in its folder: the sound, and what the next program needs besides it.
const SOUND: &str = "meanwhile.pcm";
const REST: &str = "meanwhile.rest";

/// What OpenRegia writes to itself. 1.11 wrote the same, without the edges.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
struct Note {
    station: i64,
    /// The place of the first sample of the sound, and when it was on air.
    pos: i64,
    at: Time,
    /// The first one was on already.
    songs: Vec<Song>,
    /// The one that was on when the carrier began.
    begun: usize,
    /// When the sound can change hands.
    turns: Vec<Turn>,
    /// Where the sound of each address begins at each of them.
    edges: BTreeMap<String, Vec<i64>>,
    #[serde(deserialize_with = "or_nothing")]
    listeners: Vec<Guest>,
    /// In the history.
    on_id: i64,
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
struct Song {
    item: QueueItem,
    begin: i64,
}

#[derive(Clone, Copy, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
struct Turn {
    pos: i64,
    song: usize,
    /// In seconds of its file. 0: from its beginning.
    offset: f64,
}

/// A listener, as they are remembered.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub(crate) struct Guest {
    record: i64,
    tag: String,
    ip: String,
    agent: String,
    started: Time,
    from: i64,
    bytes: i64,
    /// station/mount
    mount: String,
    /// By the automatic quality.
    pieces: bool,
}

/// What Go has nothing of, it writes as null.
fn or_nothing<'a, D: serde::Deserializer<'a>, T: Default + Deserialize<'a>>(d: D) -> Result<T, D::Error> {
    Ok(Option::deserialize(d)?.unwrap_or_default())
}

#[derive(Clone, Copy, Debug, PartialEq)]
enum Stage {
    Waiting,
    /// The station plays what was left.
    Meanwhile,
    /// It goes on by itself, from this place.
    On(i64),
}

/// A station that was left to the carrier, until it has its listeners back.
pub(crate) struct Away {
    note: Note,
    stock: std::sync::Mutex<Option<Stock>>,
    /// The live videos that have their sound in it.
    lives: HashSet<String>,
    stage: watch::Sender<Stage>,
    /// Which of the turns. Below zero: now.
    turn: AtomicI64,
    over: AtomicBool,
}

impl Note {
    fn when(&self, place: i64) -> Time {
        self.at.plus((place - self.pos) as f64 / RATE as f64)
    }

    /// In seconds.
    fn left(&self, place: i64) -> f64 {
        -self.when(place).ago()
    }
}

/// The answer that comes before the sound.
pub fn sound_headers(st: &Station, m: &Mount, kind: &str, titles: bool) -> Vec<(&'static str, String)> {
    let line = crate::one_line;
    let mut all = vec![
        ("Content-Type", kind.to_string()),
        ("Cache-Control", "no-cache, no-store".into()),
        ("Access-Control-Allow-Origin", "*".into()),
        ("Access-Control-Expose-Headers", "Icy-MetaInt, Icy-Name, Icy-Br".into()),
        ("X-Accel-Buffering", "no".into()),
        ("X-Content-Type-Options", "nosniff".into()),
        ("Accept-Ranges", "none".into()),
        ("icy-name", line(&st.name)),
        ("icy-genre", line(&st.genre)),
        ("icy-description", line(&st.description)),
        ("icy-url", line(&st.url)),
        ("icy-br", m.bitrate.to_string()),
    ];
    if titles {
        all.push(("icy-metaint", wire::ICY_EVERY.to_string()));
    }
    all
}

/// The same as the first lines of an answer without a length and without pieces, as every radio does. `version`: of HTTP.
pub fn sound_head(version: &str, headers: &[(&'static str, String)]) -> String {
    let all: String = headers.iter().map(|(k, v)| format!("{k}: {v}\r\n")).collect();
    format!("HTTP/{version} 200 OK\r\n{all}Connection: close\r\n\r\n")
}

fn tags(q: &QueueItem) -> Vec<(String, String)> {
    let mut all =
        vec![("openregia_qid".into(), q.id.to_string()), ("title".into(), q.title.clone()), ("artist".into(), q.artist.clone()), ("album".into(), q.album.clone())];
    if q.is_jingle {
        all.push(("openregia_jingle".into(), "1".into()));
    }
    all
}

// ------------------------------------------------------------ leaving

pub struct Asking<'a>(&'a AtomicUsize);

impl Drop for Asking<'_> {
    fn drop(&mut self) {
        self.0.fetch_sub(1, Ordering::Relaxed);
    }
}

impl App {
    /// Leaves the stations that somebody is listening to with who answers at the doors. It takes as long as it takes to make the sound.
    pub async fn hand_over(&self) {
        self.going.store(true, Ordering::Relaxed);
        if self.doors.load().is_none() {
            return;
        }
        let all = self.running().into_iter().filter(|e| self.hub.here(e.id) > 0 || e.video().is_some_and(|v| !v.lives().is_empty()));
        let all = all.map(|e| async move {
            let began = Instant::now();
            match e.hand_over().await {
                Ok(()) => tracing::info!(station = e.id, prepared_in = began.elapsed().as_secs_f64(), "the listeners of a station go on without OpenRegia"),
                Err(why) => tracing::warn!(station = e.id, err = %why, "the listeners of a station have to connect again"),
            }
        });
        futures_util::future::join_all(all).await;
        // Who had asked for something a moment before still gets it from here.
        let end = Instant::now() + Duration::from_secs(4);
        while !self.left().is_empty() && self.asking.load(Ordering::Relaxed) > 0 && Instant::now() < end {
            sleep(Duration::from_millis(50)).await;
        }
    }

    /// What an address says from now on, of a station that has left. `mark`: of a list that grows, the number they ask for.
    pub async fn meanwhile(&self, station: &str, path: &str, mark: i64) -> Option<Vec<u8>> {
        let mut all = self.stocks.lock().await;
        if !all.iter().any(|s| s.station == station) {
            let read = tokio::task::spawn_blocking(|| porter::stored(&video::carry::socket())).await.ok()?;
            *all = read.noted("what the stations have left")?.into();
        }
        let now = all.clone();
        drop(all);
        let (f, wait) = now.iter().find(|s| s.station == station)?.find(path, mark)?;
        sleep(wait).await;
        Some(f.data.clone())
    }

    /// Somebody asks for a piece or a list, until this is dropped.
    pub fn asked(&self) -> Asking<'_> {
        self.asking.fetch_add(1, Ordering::Relaxed);
        Asking(&self.asking)
    }

    /// The stations whose listeners are not here any more, and still listen.
    pub(crate) fn left(&self) -> Vec<i64> {
        self.engines().iter().filter(|e| e.left.load(Ordering::Relaxed)).map(|e| e.id).collect()
    }
}

impl Engine {
    /// Its listeners are with who answers at the doors.
    pub fn has_left(&self) -> bool {
        self.left.load(Ordering::Relaxed)
    }

    /// Waits for that.
    pub async fn leaves(&self) {
        while !self.has_left() {
            sleep(Duration::from_millis(100)).await;
        }
    }

    async fn hand_over(self: &Arc<Self>) -> Result<()> {
        if self.settle().await {
            self.left.store(true, Ordering::Relaxed);
            return Ok(());
        }
        let p = self.process().ok_or_else(|| other("there is no sound"))?;
        self.parting.store(true, Ordering::Relaxed); // no DJ from here on
        let ready = p.ask::<Result<Ready, String>>(&Question::Ahead(STOCK)).await;
        let r = ready.ok_or_else(|| other("the station does not answer"))?.0.map_err(other)?;
        let st = self.st();
        let mut c = Cut { station: st.short_name.clone(), ..Default::default() };
        let lives = self.video().map(|v| v.lives()).unwrap_or_default();
        if !lives.is_empty() && self.sound_of_lives(&r, &lives).await.noted("the live videos will be silent for a moment").is_some() {
            (c.lives, c.rates) = (self.folder().join(REST).to_string_lossy().into_owned(), lives);
        }
        for m in self.mounts().iter().filter(|m| m.relay_url.is_empty()) {
            let kind = self.app.hub.mount(self.id, &m.name).map(|s| s.kind).filter(|k| !k.is_empty());
            let kind = kind.unwrap_or_else(|| station::codec_of(&m.format).content_type().into());
            let head = |titles| sound_head("1.1", &sound_headers(&st, m, &kind, titles));
            c.heads.push((m.name.clone(), head(false), head(true)));
        }
        let mut note = Note { station: self.id, pos: r.opens, at: Time::from_millis(r.at), ..Default::default() };
        // What is on does not change while it is written down.
        let soon = |s: &(i64, i64)| (-1.0..2.0).contains(&note.left(s.1));
        while r.songs.iter().any(soon) {
            sleep(Duration::from_millis(100)).await;
        }
        {
            let d = self.deck.lock().await;
            note.on_id = d.now.as_ref().map_or(0, |o| o.history_id);
            for (id, begin) in r.songs {
                let item = match (d.sent.get(&id), &d.now) {
                    (Some(q), _) => q.clone(),
                    (None, Some(o)) if o.item == id => QueueItem {
                        id,
                        station_id: self.id,
                        media_id: o.media_id,
                        playlist_id: o.playlist_id,
                        request_id: o.request_id,
                        song_id: o.song_id.clone(),
                        title: o.title.clone(),
                        artist: o.artist.clone(),
                        album: o.album.clone(),
                        duration: o.duration,
                        is_jingle: o.is_jingle,
                        ..Default::default()
                    },
                    _ => QueueItem { id, ..Default::default() },
                };
                note.songs.push(Song { item, begin });
            }
        }
        note.turns = r.turns.into_iter().map(|(pos, song, offset)| Turn { pos, song, offset }).collect();
        note.listeners = self.app.hub.guests_by_pieces(self.id, &st.short_name);
        c.note = serde_json::to_value(&note)?;
        let done = p.ask::<Result<(), String>>(&Question::Cut(Box::new(c))).await;
        let _ = tokio::fs::remove_file(self.folder().join(REST)).await;
        done.ok_or_else(|| other("the station does not answer"))?.0.map_err(other)?;
        self.left.store(true, Ordering::Relaxed);
        Ok(())
    }

    /// Of a station that has just come back from an update, and has to leave again. True: its listeners are still with the carrier, which has
    /// enough for the next program too.
    async fn settle(&self) -> bool {
        let Some(a) = self.away.load_full().filter(|a| !matches!(*a.stage.borrow(), Stage::On(_))) else { return false };
        let last = a.note.turns.len() as i64 - 1;
        // A video that began in the meantime would have no sound.
        let all = self.video().is_none_or(|v| v.lives().iter().all(|(id, _)| a.lives.contains(id)));
        if all && a.turn.load(Ordering::Relaxed) >= 0 && a.note.turns.last().is_some_and(|t| a.note.left(t.pos) > LEAVING) {
            if let Some(d) = &*self.app.doors.load() {
                let _ = d.give_back(&self.st().short_name, last); // not before that one
            }
            return true;
        }
        let on = |seconds| timeout(Duration::from_secs(seconds), async { a.stage.subscribe().wait_for(|s| matches!(s, Stage::On(_))).await.is_ok() });
        if on(40).await.is_err() {
            self.hurry();
            let _ = on(5).await;
        }
        sleep(Duration::from_secs(1)).await; // they are coming in
        false
    }

    /// What the live videos say while nobody draws them: the platforms see a card, and hear the music.
    async fn sound_of_lives(&self, r: &Ready, lives: &[(String, i64)]) -> Result<()> {
        let (sound, rest) = (self.folder().join(SOUND), self.folder().join(REST));
        let (from, to) = ((r.start - r.opens) * 4, (r.end - r.opens) * 4);
        let mut s = Stock::default();
        for (id, rate) in lives {
            let same = lives.iter().find(|l| l.1 == *rate).and_then(|l| s.lives.get(&l.0)).cloned();
            let pieces = match same {
                Some(p) => p,
                None => {
                    let input = format!("subfile,,start,{from},end,{to},,:{}", sound.display());
                    let rate = rate.to_string();
                    let args =
                        ["-v", "error", "-f", "s16le", "-ar", "44100", "-ac", "2", "-i", &input, "-c:a", "aac", "-b:a", "128k", "-ar", &rate, "-f", "adts", "pipe:1"];
                    let (out, _) = files::run("ffmpeg", Duration::from_secs(30), args).await?;
                    // As the platforms want it. The first one is there only for the decoder to warm up.
                    video::carry::raw_sound(&out).skip(1).map(|b| [&[0xAF, 1], b].concat()).collect()
                }
            };
            s.lives.insert(id.clone(), pieces);
        }
        tokio::task::spawn_blocking(move || write_stock(&rest, &s)).await.map_err(other)??;
        Ok(())
    }
}

fn write_stock(path: &Path, s: &Stock) -> std::io::Result<()> {
    let mut w = BufWriter::new(std::fs::File::create(path)?);
    porter::gob::write(&mut w, s)?;
    w.flush()
}

// ------------------------------------------------------------ coming back

impl App {
    /// Looks at what the program before this one left. It gives back the stations, and the rows of the listeners that are still there.
    pub(crate) async fn take_stock(&self, playing: &[i64]) -> (Vec<i64>, Vec<i64>) {
        let all = tokio::task::spawn_blocking(|| porter::stored(&video::carry::socket())).await.ok().and_then(|r| r.ok()).unwrap_or_default();
        let (mut stations, mut rows) = (vec![], vec![]);
        for s in all {
            let note: Option<Note> = serde_json::from_slice(&s.note).noted("what was left before the update cannot be read");
            let e = self.engines().into_iter().find(|e| {
                let st = e.st();
                // Somebody can give a new station the name of one that was deleted.
                st.short_name == s.station && st.is_enabled && note.as_ref().is_some_and(|n| n.station == e.id)
            });
            let name = s.station.clone();
            match (e, note) {
                (Some(e), Some(note)) if !playing.contains(&e.id) && !self.cfg.no_stations && !self.passive() => {
                    stations.push(e.id);
                    rows.extend(note.listeners.iter().map(|g| g.record));
                    self.hub.elsewhere(e.id, note.listeners.iter().map(Guest::client).collect());
                    let lives = s.lives.keys().cloned().collect();
                    let (stock, stage) = (Some(s).into(), watch::Sender::new(Stage::Waiting));
                    e.away.store(Some(Arc::new(Away { note, stock, lives, stage, turn: AtomicI64::new(i64::MAX), over: AtomicBool::new(false) })));
                }
                _ => self.strays.lock().unwrap().push(name),
            }
        }
        (stations, rows)
    }

    /// The doors are open: who was waiting can come back.
    pub fn attached(&self, d: Option<Arc<Doors>>) {
        self.doors.store(d.clone());
        let Some(d) = d else { return };
        for s in self.strays.lock().unwrap().iter() {
            let _ = (d.give_held(s), d.give_back(s, -1));
        }
        for e in self.engines() {
            if let Some(a) = &*e.away.load()
                && *a.stage.borrow() != Stage::Waiting
            {
                let name = &e.st().short_name;
                let _ = (d.give_held(name), d.give_back(name, a.turn.load(Ordering::Relaxed)));
            }
        }
    }

    /// Looks after somebody who was with the carrier. `new`: who they are, if they arrived there.
    pub async fn welcome_back(&self, l: Listener, new: Option<(String, String, String)>, socket: OwnedFd) {
        let Some(e) = self.engines().into_iter().find(|e| e.st().short_name == l.station) else { return };
        let g = match new.clone() {
            Some((ip, agent, tag)) => Guest { ip, agent, tag, started: l.since, mount: l.mount.clone(), ..Default::default() },
            None => serde_json::from_value(l.note).noted("a listener came back with a note that cannot be read").unwrap_or_default(),
        };
        let away = e.away.load_full();
        let mut after = 0;
        if let Some(a) = &away {
            // Without the sound of that moment there is nothing to go back to.
            let _ = a.stage.subscribe().wait_for(|s| *s != Stage::Waiting).await;
            if !l.held {
                let k = a.turn.load(Ordering::Relaxed);
                let edge = usize::try_from(k).ok().and_then(|k| a.note.edges.get(&l.mount).and_then(|m| m.get(k)).copied().or(a.note.turns.get(k).map(|t| t.pos)));
                after = match edge {
                    Some(at) => at,
                    None => match a.stage.subscribe().wait_for(|s| matches!(s, Stage::On(_))).await.map(|s| *s) {
                        Ok(Stage::On(at)) => at,
                        _ => 0,
                    },
                };
            }
        }
        self.hub.comes_back(e.id, &g);
        let name = l.mount.split_once('/').map_or("", |m| m.1);
        let m = e.mount(name).filter(|_| e.running() && (new.is_none() || self.may_listen(e.id, &g.ip, &g.agent).is_ok()));
        let Some(m) = m else {
            if g.record != 0 {
                self.close_listener(g.record, g.bytes + l.bytes);
            }
            return;
        };
        let back = Returning {
            after,
            titled: l.titled,
            titles: l.titles,
            since: g.started.millis(),
            heard: if l.held { 0 } else { g.from },
            bytes: (g.bytes + l.bytes).max(0) as u64,
            record: g.record,
        };
        let v = Visitor {
            mount: m.name.clone(),
            ip: g.ip,
            agent: g.agent,
            tag: g.tag,
            icy: l.titled,
            from: if l.held { g.from } else { 0 },
            most: if m.max_listener_hours > 0 { (m.max_listener_hours as f64 * 3600.0 - g.started.ago()).max(1.0) } else { 0.0 },
            back: Some(Box::new(back)),
            ..Default::default()
        };
        if let Some((c, first)) = self.let_in(e.id, v, vec![], socket)
            && new.is_some()
            && first
        {
            self.arrived(e.id, c);
        }
    }

    /// Nobody of a station is with the carrier any more.
    pub fn all_back(&self, station: &str) {
        for e in self.engines().into_iter().filter(|e| e.st().short_name == station) {
            tokio::spawn(async move {
                let Some(a) = e.away.load_full() else { return };
                let _ = a.stage.subscribe().wait_for(|s| matches!(s, Stage::On(_))).await;
                sleep(Duration::from_secs(1)).await;
                e.all_here(&a).await;
            });
        }
    }
}

impl Guest {
    pub(crate) fn of(c: &Client, station: &str) -> Guest {
        Guest {
            record: c.record(),
            tag: c.tag.clone(),
            ip: c.ip.clone(),
            agent: c.agent.clone(),
            started: c.started,
            from: 0,
            bytes: c.bytes.load(Ordering::Relaxed),
            mount: format!("{station}/{}", c.mount),
            pieces: c.kind == "hls",
        }
    }

    fn client(&self) -> Client {
        let mount = self.mount.split_once('/').map_or("", |m| m.1).to_string();
        Client::known(mount, self.pieces, self.ip.clone(), self.agent.clone(), self.tag.clone(), self.started, self.bytes, self.record)
    }

    pub(crate) fn is(&self, c: &Client) -> bool {
        self.record == c.record() && self.started == c.started && self.ip == c.ip && self.agent == c.agent && self.mount.ends_with(&c.mount)
    }
}

impl Engine {
    /// A station that was left to the carrier, and did not come back yet.
    pub(crate) fn was_left(&self) -> Option<Arc<Away>> {
        self.away.load_full().filter(|a| *a.stage.borrow() == Stage::Waiting)
    }

    /// Starts the station from where the program before this one left it.
    pub(crate) async fn resume(self: &Arc<Self>, a: &Arc<Away>) -> Result<Return> {
        let n = &a.note;
        let st = self.st();
        self.come_back(None).await?;
        let song = |id: usize| n.songs.get(id).map(|s| &s.item);
        let told = {
            let mut d = self.deck.lock().await;
            // The program before this one may have left without taking them back, and have written down some of the tracks.
            let since = d.now.as_ref().map_or(n.at, |o| o.started_at);
            let told = n.songs.iter().enumerate().take_while(|(i, s)| *i <= n.begun || since.since(n.when(s.begin)) > -2.0).count();
            if let (Some(o), Some(q)) = (&mut d.now, told.checked_sub(1).and_then(song)) {
                o.item = q.id;
            }
            for s in &n.songs {
                d.sent.insert(s.item.id, s.item.clone());
            }
            told
        };
        // Where a track is alone, and there is the time to open it.
        let mut r = Return {
            file: self.folder().join(SOUND).to_string_lossy().into_owned(),
            opens: n.pos,
            at: n.at.millis(),
            station: st.short_name.clone(),
            ..Default::default()
        };
        let mut turn = -1;
        for (k, t) in n.turns.iter().enumerate() {
            if n.left(t.pos) < PREPARES {
                continue;
            }
            if let Some((track, lead)) = self.track_from(n, t).await
                && n.left(t.pos) > PREPARES / 2.0
            {
                (r.turn, r.track, r.lead, turn) = (t.pos, Some(track), lead, k as i64);
                break;
            }
        }
        for m in self.mounts().iter() {
            let edge = n.edges.get(&format!("{}/{}", st.short_name, m.name)).and_then(|l| l.get(turn as usize)).copied();
            r.edges.push((m.name.clone(), edge.unwrap_or(r.turn)));
        }
        r.edges.retain(|m| m.1 > 0);
        r.songs = (n.songs.iter().enumerate()).map(|(i, s)| wire::Song { begin: s.begin, id: s.item.id, told: i < told, tags: tags(&s.item) }).collect();
        // These have been played by the one before, and the rest up to there are not for anybody else.
        let gone: Vec<i64> = n.songs.iter().take(told).map(|s| s.item.id).collect();
        self.app.db.run("DELETE FROM queue_items WHERE station_id = $1 AND id = ANY($2)", &[&self.id, &gone]).await?;
        let last = usize::try_from(turn).ok().and_then(|k| n.turns.get(k)).map_or(0, |t| t.song + 1);
        let mut d = self.deck.lock().await;
        for (i, s) in n.songs.iter().enumerate().take(last).skip(told) {
            let at = Time::now().plus(i as f64 / 1000.0);
            if let Some(q) = d.sent.get_mut(&s.item.id) {
                (q.sent, q.sent_at) = (true, Some(at));
            }
            self.app.db.run("UPDATE queue_items SET sent = true, sent_at = $2 WHERE id = $1", &[&s.item.id, &at]).await?;
        }
        drop(d);
        // The pieces that people have had already, and what was on air meanwhile, for who goes back in time.
        let stock = a.stock.lock().unwrap().take();
        if let Some(mut s) = stock {
            let past = self.config().await?.past.map(|p| format!("{}/{}", st.short_name, p.mount));
            s.reels.retain(|name, _| Some(name) == past.as_ref());
            s.lives.clear();
            r.began = s.began.millis();
            let path = self.folder().join(REST);
            r.rest = path.to_string_lossy().into_owned();
            tokio::task::spawn_blocking(move || write_stock(&path, &s)).await.map_err(other)??;
        }
        a.turn.store(turn, Ordering::Relaxed);
        Ok(r)
    }

    /// The track of a turn, from there on, and how many of its seconds nobody hears.
    async fn track_from(self: &Arc<Self>, n: &Note, t: &Turn) -> Option<(Track, f64)> {
        let mut q = n.songs.get(t.song)?.item.clone();
        let (m, file) = self.file_of(&mut q, Instant::now() + Duration::from_secs(25)).await.ok()?;
        m.as_ref()?;
        let mut x = self.track(&mut *self.deck.lock().await, &mut q, m.as_ref(), file).await;
        let mut lead = 0.0;
        if t.offset > 0.0 {
            lead = (t.offset - x.from).clamp(0.0, LEAD);
            (x.from, x.fade_in) = (t.offset - lead, None);
        }
        Some((x, lead))
    }

    /// The station is playing what was left: its listeners can come when it is their turn.
    pub(crate) fn resumed(self: &Arc<Self>, a: &Arc<Away>) {
        a.stage.send_replace(Stage::Meanwhile);
        if let Some(d) = &*self.app.doors.load() {
            let name = &self.st().short_name;
            let _ = (d.give_held(name), d.give_back(name, a.turn.load(Ordering::Relaxed)));
        }
        let (me, a) = (self.clone(), a.clone());
        tokio::spawn(async move {
            // The carrier says when everybody is back: this is in case it cannot.
            let most = a.note.turns.iter().map(|t| a.note.left(t.pos)).fold(0.0, f64::max) + 60.0;
            let _ = timeout(Duration::from_secs_f64(most), a.stage.subscribe().wait_for(|s| matches!(s, Stage::On(_)))).await;
            sleep(Duration::from_secs(60)).await;
            me.all_here(&a).await;
        });
    }

    /// Somebody wants to hear something else now.
    pub(crate) fn hurry(&self) {
        let Some(a) = self.away.load_full().filter(|a| *a.stage.borrow() == Stage::Meanwhile) else { return };
        if a.turn.swap(-1, Ordering::Relaxed) != -1
            && let Some(d) = &*self.app.doors.load()
        {
            let _ = d.give_back(&self.st().short_name, -1);
        }
    }

    /// The station goes on by itself.
    pub(crate) async fn goes_on(&self, at: i64, hurried: bool) {
        let Some(a) = self.away.load_full() else { return };
        if hurried {
            self.hurry();
            // What was about to play has not.
            let next: Vec<i64> = a.note.songs.iter().filter(|s| s.begin > at).map(|s| s.item.id).collect();
            self.app.db.run("UPDATE queue_items SET sent = false WHERE station_id = $1 AND id = ANY($2)", &[&self.id, &next]).await.noted("the queue");
            self.order(&Order::Refresh);
        }
        a.stage.send_replace(Stage::On(at));
        self.app.hub.here_again(self.id);
        tracing::info!(station = self.id, hurried, "the station goes on by itself");
    }

    /// Forgets everything. Who did not come back has left.
    async fn all_here(&self, a: &Arc<Away>) {
        if a.over.swap(true, Ordering::Relaxed) {
            return;
        }
        self.away.store(None);
        for f in [SOUND, REST] {
            let _ = tokio::fs::remove_file(self.folder().join(f)).await;
        }
        let lost = self.app.hub.elsewhere(self.id, vec![]);
        if !lost.is_empty() {
            self.app.crowd_changed(self.id, "listener_lost");
        }
        for c in lost.iter().filter(|c| c.record() != 0) {
            self.app.close_listener(c.record(), c.bytes.load(Ordering::Relaxed));
        }
    }
}

/// What is still on air according to the history: of these stations the last track of each goes on.
pub(crate) const STILL_ON: &str = "SELECT max(id) FROM song_histories WHERE station_id = ANY($3) AND ended_at IS NULL GROUP BY station_id";
