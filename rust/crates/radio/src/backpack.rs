//! A radio in a backpack: a small computer that goes to a square or to a party with a copy of everything, and is the radio for whoever is
//! nearby, also without the internet. It is a standby server that nobody sends on air but its owner. When there is a network the main
//! server can put it on air too, and it receives what happened in the meantime: tracks, listeners, messages, recordings, new music.
//!
//! It sends nothing anywhere else: the lives, the bots, the notices go on leaving from the main server. So a backpack keeps none of the
//! keys that open other places: whoever finds it in a square can do nothing with them.

use crate::leftover::{Kind, Leftover};
use crate::live::Coming;
use crate::standby::{Peer, StandbyConfig};
use crate::transfer::Passing;
use crate::{App, Engine, Error, Noted, Result, SECOND, refuse, said, token};
use bytes::Bytes;
use data::{Media, Mount, STORE_BACKUP, STORE_RECORDINGS, StorageLocation, Streamer, Time};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use std::collections::{BTreeMap, VecDeque};
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex};
use std::time::Duration;
use store::Drive;
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::UnixStream;
use tokio::sync::Notify;
use tokio::time::{Instant, sleep, timeout};
use wire::Visitor;

/// What a trip leaves, in the order in which it arrives. The shows come with their files.
const SHOWS: &str = "live_sessions";
const LEFT: [&str; 6] = [SHOWS, "song_histories", "listeners", "song_requests", "song_votes", "studio_messages"];
/// These change until the trip is over.
const AT_THE_END: [&str; 3] = ["song_requests", "song_votes", "studio_messages"];
/// What a row points at. What was born during the trip has another number on the main server.
const POINTS: [(&str, &str); 8] = [
    ("station_id", "stations"),
    ("media_id", "media"),
    ("playlist_id", "playlists"),
    ("streamer_id", "streamers"),
    ("request_id", "song_requests"),
    ("campaign_id", "campaigns"),
    ("announce_id", "announcements"),
    ("episode_id", "episodes"),
];
const ROWS: i64 = 500;
const PIECE: usize = 4 << 20;
/// The settings of the main server about its backpack.
pub(crate) const ROW: &str = "backpack";
/// What its key begins with.
const MARK: &str = "backpack-";

// ---------------------------------------------------------------- what is known, on the two sides

/// On the backpack.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Bag {
    /// How it is called when the main server puts it on air.
    pub name: String,
    /// The stations that it takes along. Empty: all of them.
    pub stations: Vec<i64>,
    /// With a network, the main server has the program of the backpack on air.
    pub on_main: bool,
    /// Turned on where the main server does not answer, it goes on air by itself.
    pub by_itself: bool,
    /// It answers to the usual address too, with the certificate of the main server.
    pub usual_address: bool,
    pub trip: Option<Trip>,
    /// The one before.
    pub last: Option<Trip>,
}

/// From when it leaves to when the main server has everything.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Trip {
    pub id: String,
    pub since: Time,
    pub until: Option<Time>,
    /// The last numbers of before.
    pub from: BTreeMap<String, i64>,
    /// How many things the main server has received.
    pub sent: BTreeMap<String, i64>,
    pub error: String,
    /// Why the main server does not have it on air.
    pub on_main_error: String,
}

/// On the main server: how far it got in receiving.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct Received {
    pub trip: String,
    pub since: Option<Time>,
    /// The last row of each table.
    pub last: BTreeMap<String, i64>,
    /// The new number of each show.
    pub shows: BTreeMap<String, i64>,
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct BagPeer {
    #[serde(flatten)]
    pub peer: Peer,
    pub got: Received,
}

/// Some rows of a table, from the backpack.
#[derive(Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct Rows {
    pub trip: String,
    pub since: Option<Time>,
    pub table: String,
    pub rows: Vec<Value>,
    /// The table has arrived up to here, files included. 0: nothing to say.
    pub last: i64,
}

/// A piece of its program.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct Heard {
    /// One until it stops: the bytes are counted from its beginning.
    pub sending: String,
    pub station: i64,
    pub name: String,
    pub kind: String,
    pub title: String,
    /// The bytes before these.
    pub from: u64,
    /// The milliseconds since the program began.
    pub at: i64,
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct HeardUpTo {
    pub have: u64,
    /// The main server does not want it on air any more.
    pub over: bool,
    pub why: String,
}

/// A file from the backpack, whole.
#[derive(Clone, Debug, Default)]
pub struct Parcel {
    pub kind: String,
    pub station: i64,
    pub show: i64,
    pub path: String,
}

// ---------------------------------------------------------------- on the main server

impl App {
    pub async fn bag_peer(&self) -> BagPeer {
        self.db.setting(ROW).await.noted("the backpack").flatten().unwrap_or_default()
    }

    /// The code that pairs a backpack. It tells the other server what it is.
    pub async fn new_bag_code(&self, address: &str) -> Result<String> {
        let k = format!("{MARK}{}", token(40));
        let peer = Peer { key_hash: crate::hash_token(&k), ..Default::default() };
        self.db.put_setting(ROW, &BagPeer { peer, ..Default::default() }).await?;
        Ok(format!("{}#{k}", address.trim_end_matches('/')))
    }

    pub async fn forget_bag(&self) -> Result<()> {
        self.db.run("DELETE FROM setting_rows WHERE key = $1", &[&ROW]).await?;
        Ok(())
    }

    pub async fn bag_key(&self, k: &str) -> bool {
        k.starts_with(MARK) && !self.is_standby() && {
            let h = self.bag_peer().await.peer.key_hash;
            !h.is_empty() && crate::same(&h, &crate::hash_token(k))
        }
    }

    pub async fn bag_hello(&self, address: &str, version: &str, copied: Option<Time>) -> Result<()> {
        let mut p = self.bag_peer().await;
        p.peer = Peer { address: address.trim_end_matches('/').into(), version: version.into(), seen: Some(Time::now()), copied, ..p.peer };
        Ok(self.db.put_setting(ROW, &p).await?)
    }

    /// Writes down what happened there. Each row is taken once, also when the answer gets lost and it arrives again.
    pub async fn from_the_bag(&self, r: Rows) -> Result<Received> {
        let _one = self.road.writing.lock().await;
        let mut p = self.bag_peer().await;
        p.peer.seen = Some(Time::now());
        if p.got.trip != r.trip {
            p.got = Received { trip: r.trip.clone(), since: r.since, ..Default::default() };
        }
        let table = LEFT.into_iter().chain(["media"]).find(|t| *t == r.table);
        let Some(table) = table else {
            self.db.put_setting(ROW, &p).await?;
            return Ok(p.got);
        };
        let number = |v: &Value| v["id"].as_i64().unwrap_or_default();
        let had = p.got.last.get(table).copied().unwrap_or_default();
        let mut rows: Vec<Value> = r.rows.into_iter().filter(|v| number(v) > had && v.is_object()).collect();
        let tx = self.db.begin().await?;
        if table == SHOWS {
            rows.retain(|v| !p.got.shows.contains_key(&number(v).to_string()));
            for v in &mut rows {
                let new: i64 = tx.value("SELECT nextval(pg_get_serial_sequence('live_sessions', 'id'))", &[]).await?;
                p.got.shows.insert(number(v).to_string(), new);
                v["id"] = new.into();
            }
        }
        if !rows.is_empty() && table != "media" {
            let up_to = rows.iter().map(number).max().unwrap_or_default();
            tx.run(&take_in(table), &[&Value::Array(rows).to_string()]).await?;
            if table != SHOWS {
                p.got.last.insert(table.into(), up_to);
            }
        }
        if r.last > had {
            p.got.last.insert(table.into(), r.last.max(p.got.last.get(table).copied().unwrap_or_default()));
        }
        tx.put_setting(ROW, &p).await?;
        tx.commit().await?;
        Ok(p.got)
    }

    /// Puts a file in its place: a recording next to its show, new music in the library.
    pub async fn parcel(&self, x: Parcel, file: PathBuf) -> Result<()> {
        let file = Passing(file);
        let to = store::clean(&x.path);
        if to.is_empty() {
            return Err(Error::Missing);
        }
        let kind = match &*x.kind {
            "recording" => Kind::Recording,
            "video" => Kind::Video,
            "voices" => Kind::Voices,
            "media" => {
                let st = self.engine(x.station).st();
                let d = self.driver(st.media_storage_id).await?;
                let size = tokio::fs::metadata(&file.0).await?.len() as i64;
                let there = if crate::media::has(&d, &to).await? { Some(d.stat(&to).await?) } else { None };
                if there.as_ref().is_some_and(|i| i.size == size) {
                    return Ok(()); // it arrived before the answer got lost
                }
                let to = if there.is_some() { crate::media::free_name(&d, &to).await? } else { to };
                d.put(&to, &file.0).await?;
                let (me, id) = (self.arc(), st.media_storage_id);
                tokio::spawn(async move { me.sync_storage(id, false).await.noted("the music of the backpack") });
                return Ok(());
            }
            _ => return Err(Error::Missing),
        };
        self.keep(Leftover { station: x.station, session: x.show, kind, to }, &file.0).await
    }

    /// The certificate of the usual address, if this server has one.
    pub async fn hand_certificate(&self) -> Result<(String, Vec<u8>)> {
        let d = self.settings().https_domain.clone();
        match tokio::fs::read(self.cfg.certs.join(&d)).await {
            Ok(b) if !d.is_empty() => Ok((d, b)),
            _ => Err(said!("the_main_server_has_no_certificate")),
        }
    }
}

/// The statement that writes some rows of the backpack. The columns that this version does not know are left out.
fn take_in(table: &str) -> String {
    let all = data::tables();
    let columns = all.iter().find(|(t, _)| *t == table).map(|(_, c)| c.iter()).into_iter().flatten();
    let names: Vec<&str> = columns.map(|c| c.name).filter(|n| *n != "id" || table == SHOWS).collect();
    let values = names.iter().map(|n| match *n {
        "away" => "true".into(),
        "accepted" | "approved" => format!("coalesce(r.\"{n}\", false)"),
        // A track added during the trip has arrived with another number.
        "media_id" if table == "song_histories" => "coalesce((SELECT m.id FROM media m WHERE m.id = r.media_id), (SELECT m.id FROM media m
            WHERE m.storage_id = s.media_storage_id AND m.song_id = r.song_id AND r.song_id <> '' ORDER BY m.id LIMIT 1))"
            .into(),
        n => format!("r.\"{n}\""),
    });
    let values: Vec<String> = values.collect();
    format!(
        "INSERT INTO {table} (\"{}\") SELECT {} FROM json_populate_recordset(NULL::{table}, $1::text::json) r JOIN stations s ON s.id = r.station_id ORDER BY r.id",
        names.join("\", \""),
        values.join(", ")
    )
}

// ---------------------------------------------------------------- its program on the main server

/// Seconds of its program that are kept aside: the network of a phone comes and goes.
const ASIDE: f64 = 8.0;
/// Without news for so long, the music of the main server comes back.
const LOST: Duration = Duration::from_secs(25);
/// Bytes that can wait here.
const MOST: usize = 4 << 20;

#[derive(Default)]
pub(crate) struct Road {
    speaking: std::sync::atomic::AtomicBool,
    writing: tokio::sync::Mutex<()>,
    shows: Mutex<Vec<Arc<Show>>>,
}

struct Show {
    station: i64,
    news: Notify,
    s: Mutex<Waiting>,
}

struct Waiting {
    /// Which sending this is, and how far its clock is from the one of the first.
    sending: String,
    shift: i64,
    last: i64,
    have: u64,
    bytes: usize,
    pieces: VecDeque<(i64, String, Bytes)>,
    seen: Instant,
    end: Option<HeardUpTo>,
}

impl App {
    /// Receives a piece of the program of the backpack, and answers how far it got.
    pub fn hear_the_bag(&self, h: Heard, b: Bytes) -> HeardUpTo {
        let mut all = self.road.shows.lock().unwrap();
        let old = all.iter().position(|x| x.station == h.station);
        if let Some(i) = old {
            let x = all[i].clone();
            let mut s = x.s.lock().unwrap();
            if s.end.is_none() {
                if s.sending != h.sending {
                    // Its station started again, or the backpack did: the show goes on.
                    (s.sending, s.have, s.shift) = (h.sending, h.from, s.last + 1000 - h.at);
                }
                s.seen = Instant::now();
                if h.from != s.have || s.bytes + b.len() > MOST {
                    return HeardUpTo { have: s.have, ..Default::default() };
                }
                s.have += b.len() as u64;
                s.bytes += b.len();
                s.last = h.at + s.shift;
                let at = s.last;
                s.pieces.push_back((at, h.title, b));
                let have = s.have;
                drop(s);
                x.news.notify_one();
                return HeardUpTo { have, ..Default::default() };
            }
            let end = s.end.take().filter(|_| s.sending == h.sending);
            drop(s);
            all.remove(i);
            if let Some(end) = end {
                return end;
            }
        }
        // It begins from wherever the backpack is: what was before has nobody waiting for it.
        let have = h.from + b.len() as u64;
        let (sending, last) = (h.sending.clone(), h.at);
        let s = Waiting { sending, shift: 0, last, have, bytes: b.len(), pieces: [(h.at, h.title.clone(), b)].into(), seen: Instant::now(), end: None };
        let x = Arc::new(Show { station: h.station, news: Notify::new(), s: Mutex::new(s) });
        all.push(x.clone());
        let me = self.arc();
        tokio::spawn(async move {
            let end = me.air_the_bag(&x, &h).await;
            let over = match &end {
                Ok(over) => HeardUpTo { over: *over, ..Default::default() },
                Err(e) => HeardUpTo { why: e.pack(), ..Default::default() },
            };
            x.s.lock().unwrap().end = Some(over);
        });
        HeardUpTo { have, ..Default::default() }
    }

    /// Puts it on air, some seconds later and at the speed it was played. True: somebody here sent it away.
    async fn air_the_bag(&self, x: &Show, h: &Heard) -> Result<bool> {
        let ready = Instant::now() + Duration::from_secs_f64(ASIDE);
        tokio::time::sleep_until(ready).await;
        let e: Arc<Engine> = self.engine(h.station);
        let (ours, theirs) = std::os::unix::net::UnixStream::pair()?;
        ours.set_nonblocking(true)?;
        let mut ours = UnixStream::from_std(ours)?;
        let name = if h.name.trim().is_empty() { self.t("the_radio_in_the_backpack", &[]) } else { h.name.trim().to_string() };
        let dj = Streamer { station_id: h.station, display_name: name, is_active: true, ..Default::default() };
        let show = Coming {
            kind: h.kind.clone(),
            client: base::note("the_radio_in_the_backpack", &[]),
            after: String::new(),
            socket: theirs.into(),
            head: vec![],
            hello: vec![],
            held: ASIDE,
            session: None,
            recorded_elsewhere: true, // there
        };
        let l = e.go_live(&dj, show).await?;
        let speak = async {
            let (mut began, mut first) = (Instant::now(), None);
            let mut title = String::new();
            loop {
                let (next, seen) = {
                    let mut s = x.s.lock().unwrap();
                    let n = s.pieces.pop_front();
                    s.bytes -= n.as_ref().map_or(0, |p| p.2.len());
                    (n, s.seen)
                };
                let Some((at, t, b)) = next else {
                    if seen.elapsed() > LOST {
                        return;
                    }
                    let _ = timeout(Duration::from_secs(1), x.news.notified()).await;
                    continue;
                };
                let due = began + Duration::from_millis((at - *first.get_or_insert(at)).max(0) as u64);
                if due.elapsed() > Duration::from_millis(1500) {
                    (began, first) = (Instant::now(), Some(at)); // after a hole it goes on from where it was, later
                }
                tokio::time::sleep_until(due).await;
                if t != title {
                    title = t;
                    e.set_live_title(&l, &title).await;
                }
                if ours.write_all(&b).await.is_err() {
                    return;
                }
            }
        };
        let gone = tokio::select! {
            _ = l.ended() => true,
            _ = speak => false,
        };
        drop(ours);
        l.ended().await;
        Ok(gone && l.closed_by_others() && !l.can_return())
    }
}

// ---------------------------------------------------------------- on the backpack

impl StandbyConfig {
    /// Away: it is the radio, wherever it is.
    pub(crate) fn away(&self) -> bool {
        self.bag.as_ref().is_some_and(|b| b.trip.as_ref().is_some_and(|t| t.until.is_none()))
    }

    pub(crate) fn trip(&self) -> Option<&Trip> {
        self.bag.as_ref()?.trip.as_ref()
    }
}

/// Whether a code makes a backpack of the server that receives it.
pub(crate) fn is_bag(key: &str) -> bool {
    key.starts_with(MARK)
}

/// How long it waits, after it is turned on, before leaving by itself.
const ALONE: Duration = Duration::from_secs(40);

impl App {
    /// Whether this server goes around in a backpack.
    pub fn is_bag(&self) -> bool {
        self.standby_state().is_some_and(|s| s.set.bag.is_some())
    }

    fn bag(&self, change: impl FnOnce(&mut Bag)) {
        self.set_standby(|s| {
            if let Some(b) = &mut s.bag {
                change(b);
            }
        });
    }

    fn on_trip(&self, change: impl FnOnce(&mut Trip)) {
        self.bag(|b| {
            if let Some(t) = &mut b.trip {
                change(t);
            }
        });
    }

    /// The storages that it takes along, with the place where each one goes. The recordings and the videos stay at home.
    pub(crate) async fn bag_places(&self, b: &Bag) -> Result<Vec<StorageLocation>> {
        let sql = "WHERE type NOT IN ($1, $2) AND (cardinality($3::bigint[]) = 0 OR id IN (SELECT unnest(ARRAY[media_storage_id, podcasts_storage_id]) FROM stations WHERE id = ANY($3))) ORDER BY id";
        Ok(self.db.all(sql, &[&STORE_BACKUP, &STORE_RECORDINGS, &b.stations]).await?)
    }

    /// After a copy of the database: every storage is here, what goes outside is off, and the keys that open other places are thrown away.
    pub(crate) async fn settle_in(&self, b: &Bag) -> Result<()> {
        let here = self.cfg.data.to_string_lossy().trim_end_matches('/').to_string();
        let sql = "UPDATE storage_locations SET adapter = 'local', mirror_id = 0, move_to = 0, path = CASE WHEN adapter = 'local' AND starts_with(path, $1 || '/') THEN path ELSE $1 || '/backpack/' || id END";
        self.db.run(sql, &[&here]).await?;
        self.db.run("UPDATE stations SET is_enabled = false WHERE cardinality($1::bigint[]) > 0 AND id <> ALL($1)", &[&b.stations]).await?;
        for (table, column) in crate::keys::secrets() {
            if table != "users" {
                self.db.run(&format!("UPDATE {table} SET \"{column}\" = NULL"), &[]).await?;
            }
        }
        // Who listened at home, and who did what, does not go around in a square.
        self.db.script("UPDATE tv_channels SET is_enabled = false; TRUNCATE listeners, audit_logs, vitals, login_tokens").await?;
        self.update_settings(|s| {
            (s.backup_enabled, s.backup_continuous, s.update_check, s.geo_auto) = (false, false, false, false);
            (s.smtp_host, s.smtp_password, s.turn_password) = Default::default();
            (s.force_https, s.https_domain) = (false, if b.usual_address { std::mem::take(&mut s.https_domain) } else { String::new() });
            Ok(())
        })
        .await?;
        for l in self.db.all::<StorageLocation>("WHERE type <> $1", &[&STORE_BACKUP]).await? {
            tokio::fs::create_dir_all(&l.path).await?;
        }
        Ok(())
    }

    /// Whether what it is about to take fits here.
    pub(crate) async fn fits_in_bag(&self, from: &Drive, to: &Drive) -> Result<()> {
        let size = |l: Vec<store::Info>| l.iter().filter(|i| !i.dir).map(|i| i.size).sum::<i64>();
        let needs = size(from.walk().await?) - size(to.walk().await.unwrap_or_default());
        let free = crate::machine::disk(&self.cfg.data).map_or(i64::MAX, |d| d.0 as i64);
        if needs + (1 << 30) > free {
            return Err(said!("the_backpack_has_no_room", "needs" = gb(needs), "free" = gb(free)));
        }
        Ok(())
    }

    /// Leaves: from now on the radio is here.
    pub async fn bag_leaves(&self) -> Result<()> {
        let Some(st) = self.standby_state() else { return Err(Error::Missing) };
        if st.set.bag.is_none() || st.set.trip().is_some() {
            return Ok(());
        }
        if st.set.copied.is_none() {
            refuse!("the_backpack_is_still_empty");
        }
        let _still = self.stop_copy().await;
        let mut from = BTreeMap::new();
        for t in LEFT.into_iter().chain(POINTS.into_iter().map(|p| p.1)) {
            from.insert(t.to_string(), self.db.value::<i64>(&format!("SELECT coalesce(max(id), 0) FROM {t}"), &[]).await?);
        }
        self.bag(|b| b.trip = Some(Trip { id: token(16).replace('_', "-"), since: Time::now(), from, ..Default::default() }));
        tracing::info!("the backpack leaves");
        self.set_active(true);
        self.close_open(&[], &[], &[]).await.noted("what was open");
        self.engines_again().await
    }

    /// The trip is over: the stations stop, and the main server receives what is missing.
    pub async fn bag_is_back(&self) -> Result<()> {
        if !self.standby_state().is_some_and(|s| s.set.away()) {
            return Ok(());
        }
        futures_util::future::join_all(self.engines().iter().map(|e| e.stop())).await;
        self.close_open(&[], &[], &[]).await?;
        self.on_trip(|t| t.until = Some(Time::now()));
        Ok(())
    }

    /// Nobody needs to know of this trip.
    pub async fn forget_trip(&self) -> Result<()> {
        if self.standby_state().is_some_and(|s| s.set.trip().is_some()) {
            self.bag_is_back().await?;
            self.trip_is_over(None).await;
        }
        Ok(())
    }

    async fn trip_is_over(&self, kept: Option<Trip>) {
        self.stop_engines().await;
        // The recordings are on the main server by now, and here they would only take room.
        for l in self.db.all::<StorageLocation>("WHERE type = $1", &[&STORE_RECORDINGS]).await.unwrap_or_default() {
            if Path::new(&l.path).starts_with(&self.cfg.data) {
                let _ = tokio::fs::remove_dir_all(&l.path).await;
            }
        }
        self.bag(|b| (b.trip, b.last) = (None, kept.or(b.last.take())));
        self.set_active(false);
    }

    /// Looks after the trips, in place of waiting for the main server to stop.
    pub(crate) async fn run_bag(self: Arc<Self>) {
        let (began, never) = (Instant::now(), Instant::now() - Duration::from_secs(3600));
        let (mut met, mut next, mut greet, mut sent) = (false, Instant::now(), never, never);
        let mut each = tokio::time::interval(Duration::from_secs(3));
        each.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Delay);
        loop {
            each.tick().await;
            let answers = self.main_answers().await;
            met |= answers;
            let Some(st) = self.standby_state() else { return };
            let Some(bag) = &st.set.bag else { return };
            let Some(trip) = &bag.trip else {
                if !answers {
                    if bag.by_itself && !met && st.set.copied.is_some() && began.elapsed() > ALONE {
                        self.bag_leaves().await.noted("the backpack could not leave by itself");
                    }
                    continue;
                }
                if greet.elapsed() > Duration::from_secs(300) {
                    greet = Instant::now();
                    let _ = self.hello(&st.set).await;
                }
                if Instant::now() > next {
                    next = Instant::now() + Duration::from_secs(if st.set.error.is_empty() { st.set.every as u64 * 60 } else { 60 });
                    let _ = self.copy_main();
                }
                continue;
            };
            let over = trip.until.is_some();
            if !answers || !over && sent.elapsed() < Duration::from_secs(30) {
                continue;
            }
            sent = Instant::now();
            match self.send_trip(&st.set, trip).await {
                Ok(true) if over => {
                    tracing::info!("the main server has everything of the trip");
                    let done = self.standby_state().and_then(|s| s.set.trip().cloned());
                    self.trip_is_over(done).await;
                    next = Instant::now();
                }
                r => {
                    let why = r.as_ref().err().map(Error::pack).unwrap_or_default();
                    if why != trip.error {
                        tracing::info!(why, "what the trip left cannot go to the main server yet");
                        self.on_trip(|t| t.error = why);
                    }
                }
            }
        }
    }

    /// Gives the main server what it does not have yet. True: there is nothing else.
    async fn send_trip(&self, s: &StandbyConfig, t: &Trip) -> Result<bool> {
        let over = t.until.is_some();
        let talk = |table: &str, rows: Vec<Value>, last: i64| {
            let r = Rows { trip: t.id.clone(), since: Some(t.since), table: table.into(), rows, last };
            async move { Ok::<Received, Error>(self.ask_main(s, "trip", json!(r)).await?.json().await?) }
        };
        let mut got = talk("", vec![], 0).await?;
        let last = |g: &Received, table: &str| g.last.get(table).copied().unwrap_or(0).max(t.from.get(table).copied().unwrap_or(0));
        let mut all = true;
        let arrived = |what: &str, n: i64| self.on_trip(|t| *t.sent.entry(what.into()).or_default() += n);

        let new: Vec<Media> = self.db.all("WHERE id > $1 ORDER BY id", &[&last(&got, "media")]).await?;
        for m in new {
            let sql = "SELECT id FROM stations WHERE media_storage_id = $1 AND id <= $2 ORDER BY is_enabled DESC, id LIMIT 1";
            let of: i64 = self.db.value(sql, &[&m.storage_id, &t.from.get("stations").copied().unwrap_or(0)]).await?;
            if of != 0
                && let Ok(file) = self.driver(m.storage_id).await?.local(&m.path).await
            {
                self.send_parcel(s, t, &Parcel { kind: "media".into(), station: of, show: 0, path: m.path.clone() }, m.id, &file).await?;
                arrived("media", 1);
            }
            got = talk("media", vec![], m.id).await?;
        }

        self.fill_listened().await?;
        for table in LEFT {
            if !over && AT_THE_END.contains(&table) {
                all = false;
                continue;
            }
            loop {
                let rows = self.rows_of(table, last(&got, table), t, if table == SHOWS { 1 } else { ROWS }).await?;
                let Some(id) = rows.last().and_then(|v| v["id"].as_i64()) else { break };
                let n = rows.len() as i64;
                if table == SHOWS {
                    let row = rows[0].clone();
                    got = talk(table, rows, 0).await?;
                    if let Some(new) = got.shows.get(&id.to_string()) {
                        self.send_show(s, t, &row, *new).await?;
                    }
                    got = talk(table, vec![], id).await?;
                } else {
                    got = talk(table, rows, 0).await?;
                }
                arrived(table, n);
            }
            let sql = format!("SELECT count(*) FROM {table} WHERE id > $1 AND station_id <= $2");
            all &= self.db.value::<i64>(&sql, &[&last(&got, table), &t.from.get("stations").copied().unwrap_or(0)]).await? == 0;
        }
        self.on_trip(|t| t.error = String::new());
        Ok(all)
    }

    /// The next rows that are ready to go: none after the first that can still change.
    async fn rows_of(&self, table: &str, after: i64, t: &Trip, most: i64) -> Result<Vec<Value>> {
        let open = match table {
            "song_histories" => "ended_at IS NULL OR listen_seconds IS NULL",
            "listeners" => "ended_at IS NULL",
            SHOWS => "ended_at IS NULL OR ended_at > now() - interval '10 seconds'",
            _ => "false",
        };
        let sql = format!(
            "SELECT coalesce(json_agg(x ORDER BY x.id), '[]')::text FROM (SELECT * FROM {table} WHERE id > $1 AND station_id <= $2
            AND id < coalesce((SELECT min(id) FROM {table} WHERE id > $1 AND station_id <= $2 AND ({open})), 9223372036854775807) ORDER BY id LIMIT $3) x"
        );
        let all: String = self.db.value(&sql, &[&after, &t.from.get("stations").copied().unwrap_or(0), &most]).await?;
        let mut rows: Vec<Value> = serde_json::from_str(&all)?;
        for v in &mut rows {
            forget_new(v, t);
        }
        if table == SHOWS && rows.first().and_then(|v| v["id"].as_i64()).is_some_and(|id| self.still_coming(id)) {
            rows.clear();
        }
        Ok(rows)
    }

    /// The files of a show.
    async fn send_show(&self, s: &StandbyConfig, t: &Trip, row: &Value, new: i64) -> Result<()> {
        let (id, of) = (row["id"].as_i64().unwrap_or_default(), row["station_id"].as_i64().unwrap_or_default());
        let d = self.driver(self.engine(of).st().recordings_storage_id).await?;
        let l = self.db.get::<data::LiveSession>(id).await?.ok_or(Error::Missing)?;
        for (kind, path) in [("recording", &l.recording_path), ("video", &l.video_path), ("voices", &l.voices_path)] {
            if !path.is_empty()
                && let Ok(file) = d.local(path).await
            {
                self.send_parcel(s, t, &Parcel { kind: kind.into(), station: of, show: new, path: path.clone() }, id, &file).await?;
            }
        }
        Ok(())
    }

    /// Sends a file in pieces: after a drop it goes on from where it was.
    async fn send_parcel(&self, s: &StandbyConfig, t: &Trip, p: &Parcel, id: i64, file: &Path) -> Result<()> {
        let mut f = tokio::fs::File::open(file).await?;
        let total = f.metadata().await?.len();
        if total == 0 {
            return Ok(());
        }
        let (mut at, mut stuck) = (0u64, 0);
        while at < total {
            let mut b = vec![0; PIECE.min((total - at) as usize)];
            tokio::io::AsyncSeekExt::seek(&mut f, std::io::SeekFrom::Start(at)).await?;
            f.read_exact(&mut b).await?;
            let n = b.len() as u64;
            let q = {
                let mut q = url::form_urlencoded::Serializer::new(String::new());
                q.append_pair("id", &format!("{}-{}-{id}", t.id, p.kind)).append_pair("offset", &at.to_string()).append_pair("total", &total.to_string());
                q.append_pair("kind", &p.kind).append_pair("station", &p.station.to_string()).append_pair("show", &p.show.to_string()).append_pair("path", &p.path);
                q.finish()
            };
            let ask = self.http.patient.post(format!("{}/api/standby/parcel?{}", s.main, q)).header("X-Standby-Key", &s.key).body(b);
            let r = timeout(Duration::from_secs(600), ask.send()).await.map_err(|_| said!("the_server_doesnt_answer"))??;
            let have = r.headers().get("x-upload-offset").and_then(|v| v.to_str().ok()?.parse::<u64>().ok());
            match (r.status().as_u16(), have) {
                (200, Some(h)) if h > at => (at, stuck) = (h, 0),
                (200, None) => at += n, // the last one
                (409, Some(h)) if stuck < 3 => (at, stuck) = (h.min(total - 1), stuck + 1),
                (code, _) => {
                    let why = r.json::<Value>().await.ok().and_then(|v| Some(v["error"].as_str()?.to_string())).unwrap_or(code.to_string());
                    return Err(said!("the_main_server_refused_error", "error" = why));
                }
            }
        }
        Ok(())
    }

    /// Takes the certificate of the usual address from the main server.
    pub(crate) async fn take_certificate(&self, s: &StandbyConfig) -> Result<()> {
        let r = self.http.patient.get(format!("{}/api/standby/certificate", s.main)).header("X-Standby-Key", &s.key).send().await?;
        if r.status() != 200 {
            return Err(said!("the_main_server_has_no_certificate"));
        }
        let domain = r.headers().get("x-domain").and_then(|v| v.to_str().ok()).unwrap_or_default().to_string();
        if domain.is_empty() || domain.contains(['/', '\\']) || domain.starts_with('.') {
            return Err(said!("the_main_server_has_no_certificate"));
        }
        let b = r.bytes().await?;
        let (to, new) = (self.cfg.certs.join(&domain), self.tmp(".pem"));
        tokio::fs::create_dir_all(&self.cfg.certs).await?;
        tokio::task::spawn_blocking(move || {
            use std::io::Write;
            crate::backup::secret_file(&new)?.write_all(&b)?;
            std::fs::rename(&new, &to).or_else(|_| std::fs::copy(&new, &to).and_then(|_| std::fs::remove_file(&new)))
        })
        .await
        .map_err(crate::other)??;
        Ok(())
    }

    // ------------------------------------------------------------ its program, towards the main server

    /// For each station: when the main server is there and wants it, it receives the program.
    pub(crate) async fn speak_to_main(self: Arc<Self>) {
        if self.road.speaking.swap(true, std::sync::atomic::Ordering::Relaxed) {
            return; // paired again with another code
        }
        let mut going: BTreeMap<i64, tokio::task::JoinHandle<()>> = BTreeMap::new();
        loop {
            sleep(Duration::from_secs(3)).await;
            let want = self.standby_state().filter(|s| s.set.away() && s.answers && s.set.bag.as_ref().is_some_and(|b| b.on_main));
            going.retain(|_, t| !t.is_finished());
            let Some(st) = want else {
                // It ends by itself when the network goes, but not when somebody changes their mind.
                if !self.standby_state().is_some_and(|s| s.set.away() && s.set.bag.as_ref().is_some_and(|b| b.on_main)) {
                    going.values().for_each(|t| t.abort());
                }
                continue;
            };
            for e in self.engines().into_iter().filter(|e| e.running()) {
                let (me, s) = (self.clone(), st.set.clone());
                let first = s.trip().and_then(|t| t.from.get("stations").copied()).unwrap_or_default();
                if e.id <= first {
                    going.entry(e.id).or_insert_with(|| {
                        tokio::spawn(async move {
                            let why = me.lend_program(&e, &s).await.err().map(|e| e.pack()).unwrap_or_default();
                            me.on_trip(|t| t.on_main_error = why.clone());
                            if !why.is_empty() {
                                sleep(Duration::from_secs(15)).await;
                            }
                        })
                    });
                }
            }
        }
    }

    async fn lend_program(&self, e: &Arc<Engine>, s: &StandbyConfig) -> Result<()> {
        let best = |m: &&Mount| match &*m.format {
            "mp3" => 0,
            "aac" | "aacplus" => 1,
            _ => 2,
        };
        let mounts = e.mounts();
        let m = mounts.iter().filter(|m| m.relay_url.is_empty()).min_by_key(best).ok_or_else(|| said!("the_station_needs_an_address_to_be"))?;
        let (ours, theirs) = std::os::unix::net::UnixStream::pair()?;
        ours.set_nonblocking(true)?;
        let mut from = UnixStream::from_std(ours)?;
        let v = Visitor { mount: m.name.clone(), ip: "127.0.0.1".into(), agent: "OpenRegia".into(), tag: SECOND.into(), ..Default::default() };
        if !self.welcome(e.id, v, vec![], theirs.into()) {
            refuse!("the_station_is_off");
        }
        let kind = self.hub.mount(e.id, &m.name).map(|x| x.kind).filter(|k| !k.is_empty()).unwrap_or_else(|| "audio/mpeg".into());
        let (sending, name) = (token(12), s.bag.as_ref().map(|b| b.name.clone()).unwrap_or_default());
        let began = Instant::now();
        let (mut aside, mut first, mut end) = (VecDeque::<(u64, i64, String, Bytes)>::new(), 0u64, 0u64);
        let (mut have, mut lost) = (0u64, None::<Instant>);
        loop {
            // One second of sound, more or less.
            let (mut b, until) = (Vec::with_capacity(48 << 10), Instant::now() + Duration::from_secs(1));
            let at = began.elapsed().as_millis() as i64;
            while let Ok(r) = tokio::time::timeout_at(until, from.read_buf(&mut b)).await {
                if r? == 0 {
                    return Ok(()); // the station stopped
                }
            }
            if !b.is_empty() {
                let title = e.now_playing().await.now.map(|n| n.text).unwrap_or_default();
                let n = b.len() as u64;
                aside.push_back((end, at, title, b.into()));
                end += n;
            }
            // Two minutes wait for the network to come back. What is older is for the recording.
            while aside.len() > 120 {
                aside.pop_front();
            }
            first = aside.front().map_or(first, |p| p.0);
            while let Some((from, at, title, b)) = aside.iter().find(|p| p.0 >= have.max(first)).cloned() {
                let h = Heard { sending: sending.clone(), station: e.id, name: name.clone(), kind: kind.clone(), title, from, at };
                let mut body = serde_json::to_vec(&h)?;
                body.push(b'\n');
                body.extend_from_slice(&b);
                let ask = self.http.patient.post(format!("{}/api/standby/program", s.main)).header("X-Standby-Key", &s.key).body(body).send();
                let r = match timeout(Duration::from_secs(8), ask).await {
                    Ok(Ok(r)) if r.status() == 200 => r.json::<HeardUpTo>().await.ok(),
                    _ => None,
                };
                let Some(r) = r else {
                    if lost.get_or_insert_with(Instant::now).elapsed() > Duration::from_secs(90) {
                        return Err(said!("the_server_doesnt_answer"));
                    }
                    break;
                };
                lost = None;
                if r.over {
                    self.bag(|b| b.on_main = false);
                    return Err(said!("the_main_server_sent_it_away"));
                }
                if !r.why.is_empty() {
                    return Err(Error::Other(r.why));
                }
                have = r.have;
                if have <= from {
                    break; // it has no room for more, for now
                }
                while aside.front().is_some_and(|p| p.0 < have) {
                    aside.pop_front();
                }
            }
        }
    }
}

fn gb(n: i64) -> String {
    format!("{:.1}", n.max(0) as f64 / (1u64 << 30) as f64)
}

/// A row that points at something born during the trip points at nothing there.
fn forget_new(v: &mut Value, t: &Trip) {
    for (column, table) in POINTS {
        let new = v[column].as_i64().is_some_and(|id| id > t.from.get(table).copied().unwrap_or(i64::MAX));
        if new {
            v[column] = Value::Null;
        }
    }
    if let Some(o) = v.as_object_mut() {
        // Its files come on their own, and the rest is work done on them there.
        o.retain(|k, _| {
            const OF: [&str; 10] =
                ["recording_path", "recording_size", "edited_path", "edited_size", "edited_length", "cuts", "video_path", "video_size", "voices_path", "voices_size"];
            !OF.contains(&k.as_str()) && !k.starts_with("clean_")
        });
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn what_was_born_on_the_road_has_no_number_at_home() {
        let t = Trip { from: [("media".into(), 10), ("playlists".into(), 3)].into(), ..Default::default() };
        let mut v = json!({"id": 50, "media_id": 11, "playlist_id": 3, "title": "x", "recording_path": "a.mp3"});
        forget_new(&mut v, &t);
        assert_eq!(v, json!({"id": 50, "media_id": null, "playlist_id": 3, "title": "x"}));
    }

    #[test]
    fn the_rows_are_written_with_the_columns_of_now() {
        let s = take_in("song_histories");
        assert!(s.contains("\"away\"") && !s.contains("(\"id\"") && !s.contains(", \"id\""), "{s}");
        assert!(take_in(SHOWS).contains("\"id\""));
        for t in LEFT {
            assert!(take_in(t).contains("\"station_id\""), "{t}");
        }
    }

    #[test]
    fn a_code_says_what_it_makes() {
        assert!(is_bag("backpack-abcdefghijklmnopqrstuvwxyz") && !is_bag("abcdefghijklmnopqrstuvwxyzabcd"));
        let c: StandbyConfig = serde_json::from_str(r#"{"main":"http://x","key":"k"}"#).unwrap();
        assert!(c.bag.is_none() && !c.away());
    }
}
