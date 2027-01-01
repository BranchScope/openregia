//! The dress rehearsal: what would go on air, worked out by the same planner that does it for real, on a copy of its notes.

use crate::engine::Engine;
use crate::plan::clock::{LATE, clock_at, due, hour_of};
use crate::plan::{Hours, Pick, Planner, Shelf, Track, artist_key};
use crate::queue::track_of;
use crate::{Result, refuse};
use async_trait::async_trait;
use base::note;
use base::schedule::{active, between, current};
use data::{ClockSlot, Playlist, QueueItem, TakenShow, Time, kind};
use rand::SeedableRng;
use rand::rngs::StdRng;
use rand::seq::SliceRandom;
use serde::Serialize;
use std::collections::{HashMap, HashSet};
use std::sync::{Arc, Mutex};

/// How far ahead it can look, and how much it tells at a time, in seconds.
const FAR: f64 = 14.0 * 86400.0;
const LONG: f64 = 86400.0;

/// A moment of the clock later than this is worth a word.
const LATE_IS: f64 = 180.0;
const HOUR: f64 = 3600.0;

/// Something that would go on air.
#[derive(Clone, Debug, Default, Serialize)]
pub struct Rehearsed {
    pub at: Time,
    pub seconds: f64,
    /// track, jingle, announcement, sponsor, host, relay, live, shared, silence
    pub kind: &'static str,
    pub title: String,
    pub artist: String,
    pub playlist: String,
    pub media_id: i64,
    /// Something on the dot stops it before its end.
    pub cut: bool,
    pub log: Vec<String>,
    #[serde(skip)]
    slot: Option<ClockSlot>,
    #[serde(skip)]
    queued: bool,
}

/// Something to look at before it happens.
#[derive(Clone, Debug, Serialize)]
pub struct Remark {
    pub at: Time,
    /// silence, repeat, artist, overlap, late, lost, empty, sponsor
    pub kind: &'static str,
    /// The same one, more than once.
    pub count: i64,
    pub text: String,
}

#[derive(Debug, Serialize)]
pub struct Rehearsal {
    pub from: Time,
    pub to: Time,
    pub items: Vec<Rehearsed>,
    pub remarks: Vec<Remark>,
}

/// The playlists copied in memory: the rehearsal takes tracks from here, and the real ones stay where they are.
struct Draft(Mutex<(HashMap<i64, Vec<Row>>, StdRng)>);

struct Row {
    item: Track,
    position: i64,
    shuffle: i64,
    pending: bool,
}

fn sort(l: &mut [Row], sequential: bool) {
    l.sort_by_key(|r| (if sequential { r.position } else { r.shuffle }, r.item.row));
}

impl Draft {
    async fn read(e: &Engine, pls: &[Playlist], luck: StdRng) -> Result<Draft> {
        let ids: Vec<i64> = pls.iter().map(|p| p.id).collect();
        let sql = "SELECT pm.id, m.id, m.song_id, m.title, m.artist, m.artists, m.bpm::float8, m.music_key, m.length::float8, pm.playlist_id, pm.position::bigint,
            pm.shuffle_pos::bigint, pm.pending FROM playlist_media pm JOIN media m ON m.id = pm.media_id WHERE pm.playlist_id = ANY ($1) AND m.length > 0";
        let mut all: HashMap<i64, Vec<Row>> = HashMap::new();
        for r in e.app.db.rows(sql, &[&ids]).await? {
            let row = Row { item: track_of(&r), position: r.get(10), shuffle: r.get(11), pending: r.get(12) };
            all.entry(r.get(9)).or_default().push(row);
        }
        for p in pls {
            if let Some(l) = all.get_mut(&p.id) {
                sort(l, p.order == kind::SEQUENTIAL);
            }
        }
        Ok(Draft(Mutex::new((all, luck))))
    }

    fn has(&self, playlist: i64) -> bool {
        self.0.lock().unwrap().0.get(&playlist).is_some_and(|l| !l.is_empty())
    }

    fn take(&self, playlist: i64, row: i64) {
        if let Some(l) = self.0.lock().unwrap().0.get_mut(&playlist) {
            l.iter_mut().filter(|r| r.item.row == row).for_each(|r| r.pending = false);
        }
    }
}

struct Copy(Arc<Draft>);

#[async_trait]
impl Shelf for Copy {
    async fn left(&self, pl: &Playlist, limit: i64) -> Vec<Track> {
        let mut g = self.0.0.lock().unwrap();
        let (all, luck) = &mut *g;
        let Some(l) = all.get(&pl.id) else { return vec![] };
        if pl.order == kind::RANDOM {
            let mut at: Vec<usize> = (0..l.len()).collect();
            at.shuffle(luck);
            return at.into_iter().take(limit as usize).map(|i| l[i].item.clone()).collect();
        }
        l.iter().filter(|r| r.pending).take(limit as usize).map(|r| r.item.clone()).collect()
    }

    async fn again(&self, pl: &Playlist, _: Time) {
        let mut g = self.0.0.lock().unwrap();
        let (all, luck) = &mut *g;
        if let Some(l) = all.get_mut(&pl.id) {
            for r in l.iter_mut() {
                (r.pending, r.shuffle) = (true, rand::Rng::random_range(luck, 0..i64::MAX));
            }
            sort(l, pl.order == kind::SEQUENTIAL);
        }
    }

    async fn pass(&self, pl: &Playlist, it: &Track) {
        self.0.take(pl.id, it.row);
    }
}

/// A stretch of air that belongs to somebody else: a DJ, or another radio.
struct Block {
    from: Time,
    to: Time,
    kind: &'static str,
    name: String,
}

/// What does not wait for the end of a track.
#[derive(Clone)]
enum Cut {
    Nothing,
    Playlist(i64),
    Slot(ClockSlot),
}

fn kind_of(q: &QueueItem) -> &'static str {
    match () {
        () if q.announce_id.is_some() => "announcement",
        () if q.campaign_id.is_some() => "sponsor",
        () if q.host || q.says.is_some() => "host",
        () if q.is_jingle => "jingle",
        () => "track",
    }
}

fn stream(p: &Playlist) -> bool {
    p.source == kind::REMOTE && p.remote_type != "playlist"
}

struct Work<'a> {
    e: &'a Engine,
    p: Planner,
    d: Arc<Draft>,
    blocks: Vec<Block>,
    out: Rehearsal,
}

impl Engine {
    async fn blocks(&self, from: Time, to: Time) -> Result<Vec<Block>> {
        let turns = self.app.turns(self.id, 0, from, to).await?;
        let mut out: Vec<Block> = turns.into_iter().map(|t| Block { from: t.start, to: t.end, kind: "live", name: t.name }).collect();
        for t in self.app.db.all::<TakenShow>("WHERE station_id = $1 AND is_enabled ORDER BY id", &[&self.id]).await? {
            out.extend(t.times.iter().filter(|x| x.end > from && x.start < to).map(|x| Block { from: x.start, to: x.end, kind: "shared", name: t.name.clone() }));
        }
        out.sort_by_key(|b| b.from);
        Ok(out)
    }

    /// Works out what would go on air between two moments. It starts from what is on air now, so that what has been heard until then
    /// counts too.
    pub async fn rehearse(&self, from: Time, to: Time) -> Result<Rehearsal> {
        let now = Time::now();
        let long = to.since(from);
        if long > LONG || long <= 0.0 || to < now || from.since(now) > FAR {
            refuse!("choose_a_time_in_the_next_two_weeks");
        }
        let (pls, rows) = (self.read_playlists().await?, self.rows().await);
        let seed = (now.unix() / 3600) as u64; // asked twice, it gives the same answer
        let d = Arc::new(Draft::read(self, &pls, StdRng::seed_from_u64(seed ^ 1)).await?);
        let mut p = self.planner(pls, &rows).await;
        (p.luck, p.shelf) = (StdRng::seed_from_u64(seed), Box::new(Copy(d.clone())));
        let blocks = self.blocks(now, to).await?;
        let mut r = Work { e: self, p, d, blocks, out: Rehearsal { from, to, items: vec![], remarks: vec![] } };
        let mut at = self.next_start(&*self.deck.lock().await);
        for q in rows {
            // Already in the queue: these are certain.
            let playlist = q.playlist_id.and_then(|id| r.p.playlist(id)).map(|p| p.name.clone()).unwrap_or_default();
            let kind = kind_of(&q);
            at = r.add(Rehearsed {
                at,
                seconds: q.duration,
                kind,
                title: q.title,
                artist: q.artist,
                playlist,
                media_id: q.media_id.unwrap_or(0),
                log: q.log,
                queued: true,
                ..Default::default()
            });
        }
        let keep = self.memory();
        let mut n = 0;
        while at < to {
            at = r.step(at).await;
            // As much as the AutoDJ remembers: more would only slow it down.
            while r.p.recent.back().is_some_and(|h| at.since(h.at) > keep) {
                r.p.recent.pop_back();
            }
            n += 1;
            if n % 50 == 0 {
                tokio::task::yield_now().await; // it may be long, and others are waiting
            }
        }
        r.times();
        r.tracks();
        r.clock();
        r.sponsors();
        r.out.remarks.sort_by_key(|x| x.at);
        Ok(r.out)
    }
}

impl Work<'_> {
    /// Writes down something on air, and tells when the next thing starts.
    fn add(&mut self, x: Rehearsed) -> Time {
        let mut end = x.at.plus(x.seconds);
        let over = self.e.overlap();
        if x.kind == "track" && !x.cut && x.seconds > 2.0 * over {
            end = end.plus(-over);
        }
        if end > self.out.from && x.at < self.out.to {
            match self.out.items.last_mut() {
                Some(l) if x.kind == "silence" && l.kind == "silence" => l.seconds += x.seconds,
                _ => self.out.items.push(x),
            }
        }
        end
    }

    fn warn(&mut self, kind: &'static str, at: Time, text: String) {
        match self.out.remarks.iter_mut().find(|r| r.text == text) {
            Some(r) => r.count += 1,
            None => self.out.remarks.push(Remark { at, kind, count: 1, text }),
        }
    }

    /// Puts on air what comes next.
    async fn step(&mut self, mut at: Time) -> Time {
        if let Some(b) = self.blocks.iter().find(|b| at >= b.from && at < b.to) {
            let (seconds, kind, title) = (b.to.since(at), b.kind, b.name.clone());
            return self.add(Rehearsed { at, seconds, kind, title, ..Default::default() });
        }
        if let Some((name, until)) = self.relay(at) {
            return self.add(Rehearsed { at, seconds: until.since(at), kind: "relay", title: name.clone(), playlist: name, ..Default::default() });
        }
        let mut cut = self.next_cut(at);
        let mut picks = vec![];
        self.p.starved.clear();
        if let Some((_, what)) = cut.clone().filter(|c| c.0 == at) {
            picks = match what {
                Cut::Nothing => vec![],
                Cut::Playlist(id) => self.p.from_playlist(id, at).await,
                Cut::Slot(s) => self.p.picks_of_slot(&s, at).await,
            };
            cut = self.next_cut(at.plus(1.0));
        }
        if picks.is_empty() {
            picks = self.p.next(at).await;
        }
        if picks.is_empty() {
            return self.add(Rehearsed { at, seconds: 60.0, kind: "silence", ..Default::default() });
        }
        for k in picks {
            let mut x = self.describe(&k, at);
            if k.campaign.is_none() && !k.again && self.p.playlist(k.playlist).is_some_and(|p| p.order != kind::RANDOM) {
                self.d.take(k.playlist, k.item.row);
            }
            self.p.remember(k.playlist, k.jingle, &k.item, at);
            if let Some(l) = self.p.recent.front_mut() {
                l.campaign = k.campaign.as_ref().map_or(0, |c| c.id);
                l.announce = k.announce.as_ref().map_or(0, |a| a.id);
                l.host = k.host;
            }
            if let Some((c, _)) = &cut
                && *c < at.plus(x.seconds)
            {
                (x.seconds, x.cut) = (c.since(at), true);
                self.add(x);
                return *c;
            }
            at = self.add(x);
        }
        at
    }

    fn describe(&self, k: &Pick, at: Time) -> Rehearsed {
        let pl = self.p.playlist(k.playlist);
        let mut x = Rehearsed {
            at,
            kind: "track",
            title: k.item.title.clone(),
            artist: k.item.artist.clone(),
            playlist: pl.map(|p| p.name.clone()).unwrap_or_default(),
            media_id: k.item.media,
            seconds: k.item.length,
            log: k.log.clone(),
            slot: k.slot.clone(),
            ..Default::default()
        };
        if let Some(a) = &k.announce {
            (x.kind, x.title, x.seconds) = ("announcement", a.name.clone(), 8.0);
        } else if k.host {
            (x.kind, x.title, x.seconds) = ("host", self.e.app.t("automatic_host", &[]), 7.0);
        } else if let Some(c) = &k.campaign {
            (x.kind, x.playlist) = ("sponsor", c.name.clone());
        } else if let Some(p) = pl.filter(|p| p.source == kind::REMOTE) {
            (x.title, x.seconds) = (p.name.clone(), 210.0); // a list from outside: nobody knows what is in there
        } else if k.jingle {
            x.kind = "jingle";
        }
        if x.seconds <= 0.0 {
            x.seconds = 20.0;
        }
        x
    }

    /// The stream from outside that takes the place of the music, and until when.
    fn relay(&self, at: Time) -> Option<(String, Time)> {
        let local = at.at(&self.p.zone);
        self.p.pls.iter().filter(|p| stream(p)).find_map(|p| {
            if p.schedule.is_empty() {
                return Some((p.name.clone(), self.out.to));
            }
            current(&p.schedule, &local).filter(|(_, o)| !o.point).map(|(_, o)| (p.name.clone(), o.end))
        })
    }

    /// The first thing from a moment on that does not wait: a DJ, a relay, a playlist that interrupts, the clock.
    fn next_cut(&self, at: Time) -> Option<(Time, Cut)> {
        let zone = &self.p.zone;
        let (local, limit) = (at.at(zone), at.plus(3.0 * HOUR));
        let hour = hour_of(&local);
        let mut first: Option<(Time, Cut)> = None;
        let mut take = |t: Time, what: Cut| {
            if t >= at && t < limit && first.as_ref().is_none_or(|f| t < f.0) {
                first = Some((t, what));
            }
        };
        for b in &self.blocks {
            take(b.from, Cut::Nothing);
        }
        for pl in &self.p.pls {
            let what = match stream(pl) {
                true => Cut::Nothing,
                false if pl.interrupt => Cut::Playlist(pl.id),
                false => continue,
            };
            if pl.r#type == kind::PER_HOUR && pl.interrupt {
                for h in 0..4 {
                    let t = hour.plus(h as f64 * HOUR + pl.per_hour_minute as f64 * 60.0);
                    if pl.schedule.is_empty() || active(&pl.schedule, &t.at(zone)) {
                        take(t, what.clone());
                    }
                }
                continue;
            }
            for (_, o) in between(&pl.schedule, &local, &limit.at(zone)) {
                take(o.start, what.clone());
            }
        }
        for h in 0..4 {
            if let Some((c, start)) = clock_at(&self.p.clocks, &hour.plus(h as f64 * HOUR).at(zone)) {
                for s in c.slots.into_iter().filter(|s| s.sharp) {
                    take(due(start, &s), Cut::Slot(s));
                }
            }
        }
        first
    }

    // ------------------------------------------------------------ what to look at

    fn times(&mut self) {
        let (from, to) = (self.out.from, self.out.to);
        let mut said = vec![];
        for (i, a) in self.blocks.iter().enumerate() {
            for b in &self.blocks[i + 1..] {
                if b.from < a.to && a.from < b.to && b.to > from && b.from < to {
                    said.push(("overlap", b.from, note("a_and_b_at_the_same_time", &[("a", &a.name), ("b", &b.name)])));
                }
            }
        }
        let (x, y) = (from.at(&self.p.zone), to.at(&self.p.zone));
        let plain = |p: &Playlist| p.r#type == kind::DEFAULT && !p.is_jingle;
        for (i, a) in self.p.pls.iter().enumerate() {
            let slots = between(&a.schedule, &x, &y);
            if let Some((_, o)) = slots.first()
                && a.source == kind::SONGS
                && !self.d.has(a.id)
            {
                said.push(("empty", o.start, note("the_playlist_name_has_no_tracks", &[("name", &a.name)])));
            }
            if slots.is_empty() || !plain(a) {
                continue;
            }
            for b in self.p.pls[i + 1..].iter().filter(|p| plain(p)) {
                let others = between(&b.schedule, &x, &y);
                for (_, m) in &slots {
                    for (_, n) in others.iter().filter(|(_, n)| !m.point && !n.point && m.start < n.end && n.start < m.end) {
                        said.push(("overlap", m.start.max(n.start), note("a_and_b_take_turns_at_the_same_time", &[("a", &a.name), ("b", &b.name)])));
                    }
                }
            }
        }
        for (kind, at, text) in said {
            self.warn(kind, at, text);
        }
    }

    fn tracks(&mut self) {
        let near = self.p.apart.max(HOUR);
        let (mut song, mut artist) = (HashMap::<String, Time>::new(), HashMap::<String, Time>::new());
        for h in self.p.recent.iter().rev().filter(|h| !h.jingle && h.at < self.out.from) {
            // What was on air before the part that is told.
            song.insert(h.song.clone(), h.at);
            for a in &h.artists {
                artist.insert(artist_key(a), h.at);
            }
        }
        let mut said = vec![];
        for x in &self.out.items {
            if x.kind == "silence" {
                said.push(("silence", x.at, note("nothing_to_play_for_n_minutes", &[("n", &((x.seconds / 60.0) as i64).max(1))])));
            } else if x.kind == "track" && x.media_id != 0 {
                if song.insert(crate::song_id(&x.artist, &x.title), x.at).is_some_and(|t| x.at.since(t) < near) {
                    said.push(("repeat", x.at, note("name_comes_back_too_soon", &[("name", &x.title)])));
                }
                for a in x.artist.split(", ") {
                    let k = artist_key(a);
                    if !k.is_empty() && artist.insert(k, x.at).is_some_and(|t| x.at.since(t) < near.min(HOUR)) {
                        said.push(("artist", x.at, note("name_twice_within_an_hour", &[("name", &a)])));
                    }
                }
            }
        }
        for (kind, at, text) in said {
            self.warn(kind, at, text);
        }
    }

    /// Compares when each moment of the clock should come with when it does.
    fn clock(&mut self) {
        let (from, to, zone) = (self.out.from, self.out.to, self.p.zone.clone());
        let mut hour = hour_of(&from.at(&zone));
        while hour < to {
            if let Some((c, start)) = clock_at(&self.p.clocks, &hour.at(&zone)) {
                self.moments(&c.slots, start);
            }
            hour = hour.plus(HOUR);
        }
    }

    fn moments(&mut self, slots: &[ClockSlot], start: Time) {
        let inside = |t: Time| t >= self.out.from && t < self.out.to;
        let (mut used, mut said) = (HashSet::new(), vec![]);
        for s in slots {
            let d = due(start, s);
            if s.count == 0 || !inside(d) || !inside(d.plus(LATE)) || self.busy(d) {
                continue;
            }
            let of = if s.r#do == crate::plan::ANNOUNCEMENT {
                self.p.announce.iter().find(|a| a.id == s.announce_id).map(|a| &a.name)
            } else {
                self.p.playlist(s.playlist_id).map(|p| &p.name)
            };
            let name = of.cloned().unwrap_or_default();
            let here = |x: &Rehearsed| x.slot.as_ref() == Some(s) || x.queued && (x.title == name || x.playlist == name);
            let found = self.out.items.iter().enumerate().find(|(j, x)| !used.contains(j) && x.at >= d && x.at.since(d) <= LATE && here(x));
            let Some((j, x)) = found else {
                said.push(("lost", d, note("name_at_minute_never_plays", &[("name", &name), ("minute", &s.at)])));
                continue;
            };
            used.insert(j);
            let late = x.at.since(d);
            if late > LATE_IS {
                said.push(("late", x.at, note("name_plays_n_minutes_late", &[("name", &name), ("n", &((late / 60.0) as i64)), ("minute", &s.at)])));
            }
        }
        for (kind, at, text) in said {
            self.warn(kind, at, text);
        }
    }

    /// Whether a moment belongs to somebody else.
    fn busy(&self, t: Time) -> bool {
        self.relay(t).is_some() || self.blocks.iter().any(|b| t >= b.from && t < b.to)
    }

    fn sponsors(&mut self) {
        let mut said = vec![];
        let middle = self.out.from.plus(self.out.to.since(self.out.from) / 2.0);
        for c in self.p.ads.iter().map(|a| &a.campaign).filter(|c| c.is_enabled) {
            let hours = Hours { from: c.start_time, to: c.end_time, days: &c.days, first: &c.start_date, last: &c.end_date };
            // Only a whole day tells how many times it plays.
            let Some(o) = hours.holding(middle, &middle.at(&self.p.zone)).filter(|o| o.start >= self.out.from && o.end <= self.out.to) else { continue };
            let n = self.out.items.iter().filter(|x| x.kind == "sponsor" && x.playlist == c.name).count() as i64;
            let want = c.per_day.max(1);
            if n < want {
                said.push(("sponsor", o.start, note("sponsor_name_n_plays_of_total", &[("name", &c.name), ("n", &n), ("total", &want)])));
            }
        }
        for (kind, at, text) in said {
            self.warn(kind, at, text);
        }
    }
}
