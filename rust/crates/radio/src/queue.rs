//! The queue of a station, and how it fills up.

use crate::airplay::{Tuned, arrived, tuned};
use crate::engine::{Deck, Engine, OnAir};
use crate::plan::{Pick, Planner, Played, Shelf, Track, Want};
use crate::{App, Noted, Result, token};
use async_trait::async_trait;
use base::note;
use data::{BroadcastConfig, Media, Playlist, QueueItem, SongRequest, Time, kind};
use std::collections::{HashMap, HashSet};
use std::sync::Arc;

/// What `track_of` reads.
pub(crate) const TRACK: &str = "pm.id, m.id, m.song_id, m.title, m.artist, m.artists, m.bpm::float8, m.music_key, m.length::float8";

/// A track with its age and its energy, which come right after the rest.
pub(crate) fn aged_track(r: &data::Row) -> Track {
    Track { since: r.get(9), energy: r.get(10), ..track_of(r) }
}

/// A track, from a row that begins with what it needs.
pub(crate) fn track_of(r: &data::Row) -> Track {
    Track {
        row: r.get(0),
        media: r.get(1),
        song: r.get(2),
        title: r.get(3),
        artist: r.get(4),
        artists: r.get::<_, Option<serde_json::Value>>(5).and_then(|v| serde_json::from_value(v).ok()).unwrap_or_default(),
        bpm: r.get::<_, Option<f64>>(6).unwrap_or_default(),
        key: r.get::<_, Option<String>>(7).unwrap_or_default(),
        length: r.get(8),
        ..Default::default()
    }
}

/// Connects the planner to the database. Where the age and the energy of the tracks matter, it also reads those.
pub struct Shelves(pub Arc<App>, pub Option<Tuned>);

#[async_trait]
impl Shelf for Shelves {
    async fn left(&self, pl: &Playlist, limit: i64, w: &Want) -> Vec<Track> {
        let (pending, order) = match &*pl.order {
            kind::SEQUENTIAL => ("AND pm.pending", "pm.position, pm.id"),
            kind::RANDOM => ("", "random()"),
            _ => ("AND pm.pending", "pm.shuffle_pos, pm.id"),
        };
        let Some(t) = self.1 else {
            let sql = format!(
                "SELECT {TRACK} FROM playlist_media pm JOIN media m ON m.id = pm.media_id WHERE pm.playlist_id = $1 {pending} AND m.length > 0 ORDER BY {order} LIMIT $2"
            );
            let rows = self.0.db.rows(&sql, &[&pl.id, &limit]).await.noted("the tracks of a playlist").unwrap_or_default();
            return rows.iter().map(track_of).collect();
        };
        // Those that were not measured yet come after the ones that fit; the closest to an energy first, when nothing fits.
        let ((cols, joins), day) = (tuned("$3", "$4"), arrived("$4"));
        let sql = format!(
            "SELECT {TRACK}{cols} FROM playlist_media pm JOIN media m ON m.id = pm.media_id {joins} WHERE pm.playlist_id = $1 {pending} AND m.length > 0
			AND ($5::timestamptz IS NULL OR {day} <= $5) AND ($7 = 0::float8 OR coalesce(me.energy, -1) < 0 OR me.energy BETWEEN $6::float8 AND $7)
			ORDER BY CASE WHEN $7 > 0 THEN CASE WHEN me.energy >= 0 THEN 0 ELSE 1 END WHEN $8 > 0::float8 THEN CASE WHEN me.energy >= 0 THEN abs(me.energy - $8) ELSE 15 END ELSE 0 END, {order} LIMIT $2"
        );
        self.0
            .db
            .rows(&sql, &[&pl.id, &limit, &t.station, &t.from, &w.until, &w.low, &w.high, &w.near])
            .await
            .noted("the tracks of a playlist")
            .unwrap_or_default()
            .iter()
            .map(aged_track)
            .collect()
    }

    async fn back(&self, pl: &Playlist, w: &Want) -> bool {
        let Some(t) = self.1.filter(|_| pl.order != kind::RANDOM) else { return false };
        let ((_, joins), day) = (tuned("$2", "$3"), arrived("$3"));
        let sql = format!(
            "UPDATE playlist_media pm SET pending = true, shuffle_pos = floor(random()*2000000000)::int FROM media m {joins} WHERE pm.media_id = m.id AND pm.playlist_id = $1
			AND NOT pm.pending AND m.length > 0 AND me.energy >= 0 AND ($4::timestamptz IS NULL OR {day} <= $4) AND ($6 = 0::float8 OR me.energy BETWEEN $5::float8 AND $6)"
        );
        self.0.db.run(&sql, &[&pl.id, &t.station, &t.from, &w.until, &w.low, &w.high]).await.noted("a new round of some tracks").unwrap_or(0) > 0
    }

    async fn again(&self, pl: &Playlist, at: Time) {
        let sql = "UPDATE playlist_media SET pending = true, shuffle_pos = floor(random()*2000000000)::int WHERE playlist_id = $1";
        // Without music in there, a station that has nothing to play asks again every moment.
        if self.0.db.run(sql, &[&pl.id]).await.noted("a new round").unwrap_or(0) > 0 {
            self.0.db.run("UPDATE playlists SET queue_reset_at = $2 WHERE id = $1", &[&pl.id, &at]).await.noted("a new round");
        }
    }

    async fn pass(&self, _: &Playlist, it: &Track) {
        self.0.db.run("UPDATE playlist_media SET pending = false WHERE id = $1", &[&it.row]).await.noted("a track that was passed");
    }
}

/// The real start and end of a track: what people chose first, then what was measured.
pub fn cues(m: &Media, b: &BroadcastConfig) -> (f64, f64) {
    let (mut from, mut to) = (0.0, m.length);
    if b.auto_cue
        && let (Some(i), Some(o)) = (m.auto_cue_in, m.auto_cue_out)
        && o > i
    {
        (from, to) = (i, o);
    }
    if let Some(i) = m.cue_in.filter(|i| *i >= 0.0 && *i < m.length) {
        from = i;
    }
    if let Some(o) = m.cue_out.filter(|o| *o > from && *o <= m.length) {
        to = o;
    }
    if to <= from { (0.0, m.length) } else { (from, to) }
}

pub const VOICES: &str = "Voice clips";

/// Tells whether a file is one of those recorded from the control panel. "Voci" was the folder of version 1.0.
pub fn is_voice(p: &str) -> bool {
    p.strip_prefix(VOICES).or_else(|| p.strip_prefix("Voci")).is_some_and(|r| r.starts_with('/'))
}

impl Engine {
    pub(crate) async fn read_playlists(&self) -> Result<Vec<Playlist>> {
        let mut l = self.app.db.all("WHERE station_id = $1 AND is_enabled ORDER BY id", &[&self.id]).await?;
        self.app.with_schedule(&mut l).await?;
        Ok(l)
    }

    /// The queue: what the station already has comes first.
    pub(crate) async fn rows(&self) -> Vec<QueueItem> {
        self.app.db.all("WHERE station_id = $1 ORDER BY sent DESC, position, id", &[&self.id]).await.noted("the queue cannot be read").unwrap_or_default()
    }

    /// How far back the AutoDJ looks, in seconds: a day and a bit, for what plays a number of times in a day, or as long as the station does not
    /// want to hear the same track again.
    pub(crate) fn memory(&self) -> f64 {
        (self.st().broadcast.duplicate_window as f64 * 60.0).clamp(26.0 * 3600.0, 14.0 * 86400.0)
    }

    /// What has played up to then, and what is about to. The latest comes first.
    pub(crate) async fn recent(&self, queue: &[QueueItem]) -> Vec<Played> {
        let since = Time::now().plus(-self.memory());
        let sql = "SELECT media_id, coalesce(artist, ''), coalesce(playlist_id, 0), coalesce(song_id, ''), started_at, NOT coalesce(visible, false), coalesce(campaign_id, 0), coalesce(announce_id, 0), coalesce(host, false)
			FROM song_histories WHERE station_id = $1 AND started_at > $2 AND away IS NOT TRUE ORDER BY started_at DESC";
        let past = self.app.db.rows(sql, &[&self.id, &since]).await.noted("what has played").unwrap_or_default();
        let ids: Vec<i64> = past.iter().filter_map(|h| h.get(0)).chain(queue.iter().filter_map(|q| q.media_id)).collect();
        let many = self.app.together(&ids).await;
        let who = |id: Option<i64>, line: &str| id.and_then(|id| many.get(&id)).cloned().unwrap_or_else(|| vec![line.to_string()]);
        let next = queue.iter().rev().map(|q| Played {
            playlist: q.playlist_id.unwrap_or(0),
            song: q.song_id.clone(),
            artists: who(q.media_id, &q.artist),
            at: q.play_at,
            jingle: q.is_jingle,
            campaign: q.campaign_id.unwrap_or(0),
            announce: q.announce_id.unwrap_or(0),
            host: q.host,
            ..Default::default()
        });
        next.chain(past.iter().map(|h| Played {
            playlist: h.get(2),
            song: h.get(3),
            artists: who(h.get(0), h.get(1)),
            at: h.get(4),
            jingle: h.get(5),
            campaign: h.get(6),
            announce: h.get(7),
            host: h.get(8),
            ..Default::default()
        }))
        .collect()
    }

    /// The next listener's request, when it has waited long enough.
    async fn next_request(&self, at: Time) -> Option<(SongRequest, Media)> {
        let st = self.st();
        if !st.enable_requests {
            return None;
        }
        let before = at.plus(-60.0 * st.request_delay as f64);
        let sql = "WHERE station_id = $1 AND accepted AND played_at IS NULL AND created_at <= $2
			AND NOT EXISTS (SELECT 1 FROM queue_items q WHERE q.request_id = song_requests.id) ORDER BY id";
        let r: SongRequest = self.app.db.one(sql, &[&self.id, &before]).await.noted("the requests").flatten()?;
        let m = self.app.db.get::<Media>(r.media_id).await.noted("a requested track").flatten()?;
        Some((r, m))
    }

    /// Gathers all that is needed to choose the next tracks.
    pub(crate) async fn planner(&self, pls: Vec<Playlist>, queue: &[QueueItem]) -> Planner {
        let st = self.st();
        let b = &st.broadcast;
        let mixes = pls.iter().any(|p| p.mix);
        let mut p = Planner::new(pls, Box::new(Shelves(self.app.clone(), None)), self.zone());
        p.recent = self.recent(queue).await.into();
        p.apart = 60.0 * b.duplicate_window as f64;
        p.ads_gap = 60.0 * b.ads_gap as f64;
        if b.votes_weight > 0 && st.enable_votes {
            p.weight = b.votes_weight.min(100) as f64 / 100.0;
            p.votes = self.app.opinions(self.id).await.noted("the votes").unwrap_or_default();
        }
        p.ads = self.campaigns().await.noted("the campaigns").unwrap_or_default();
        p.clocks = (*self.clocks_now().await).clone();
        p.announce = self.app.db.all("WHERE station_id = $1 AND is_enabled ORDER BY id", &[&self.id]).await.noted("the announcements").unwrap_or_default();
        if mixes && !p.recent.is_empty() {
            self.remember_tempo(&mut p).await.noted("the tempo of what has played");
        }
        if st.host.enabled && self.app.bots_on() {
            p.host = Some(st.host.clone());
        }
        self.tune(&mut p).await.noted("the age and the energy of the music");
        if p.tuned.is_some() {
            p.shelf = Box::new(Shelves(self.app.clone(), p.tuned));
        }
        // A playlist "every 900 tracks" looks farther back than that.
        let since = Time::now().plus(-self.memory());
        let sql = "SELECT count(*) FROM (SELECT 1 FROM song_histories WHERE station_id = $1 AND visible AND away IS NOT TRUE AND started_at <= $2
			AND started_at > coalesce((SELECT max(started_at) FROM song_histories WHERE playlist_id = ANY($3)), '-infinity') LIMIT $4) x";
        let far: Vec<(i64, Vec<i64>, i64)> = p
            .pls
            .iter()
            .filter(|l| l.r#type == kind::PER_SONGS && p.last_played(l).0.is_none() && p.last_played(l).1 < l.per_songs)
            .map(|l| (l.id, l.parts(), l.per_songs))
            .collect();
        for (id, parts, n) in far {
            let songs = self.app.db.value::<i64>(sql, &[&self.id, &since, &parts, &n]).await.noted("the tracks since a playlist").unwrap_or(0);
            p.before.insert(id, songs);
        }
        p
    }

    /// Brings the queue to the wanted length and works out again when each track will play.
    pub(crate) async fn fill(&self, d: &mut Deck) {
        self.fill_past(d, &[]).await;
    }

    /// The same when some of the tracks waiting cannot play now: they stay, but they do not count.
    pub(crate) async fn fill_past(&self, d: &mut Deck, stuck: &[i64]) {
        if let Err(e) = self.try_fill(d, stuck).await {
            tracing::warn!(station = self.id, err = %e, "the queue is not filled");
        }
        self.songs.forget();
    }

    async fn try_fill(&self, d: &mut Deck, stuck: &[i64]) -> Result<()> {
        let (st, app) = (self.st(), &self.app);
        let mut rows = self.rows().await;
        let mut at = self.next_start(d);
        let mut unsent = 0;
        for r in &mut rows {
            if r.play_at.since(at).abs() > 1.0 {
                // People read it to the second.
                r.play_at = at;
                app.db.run("UPDATE queue_items SET play_at = $2 WHERE id = $1", &[&r.id, &at]).await?;
            }
            at = at.plus(r.duration - self.laps(r.is_jingle, r.duration));
            unsent += (!r.sent && !stuck.contains(&r.id)) as i64;
        }
        // Where somebody has fixed some joints, the end of a track depends on the one that follows.
        let want = st.broadcast.queue_length.max(if self.fixed().await.is_empty() { 1 } else { 2 });
        if unsent >= want {
            return Ok(());
        }
        let mut pl = self.planner(self.read_playlists().await?, &rows).await;
        let mut position = rows.last().map_or(0, |r| r.position);
        for _ in 0..40 {
            if unsent >= want {
                break;
            }
            let request = self.next_request(at).await;
            let picks = match &request {
                Some((_, m)) if !pl.clock_first(m.length, at) => vec![],
                _ => {
                    pl.starved.clear();
                    pl.next(at).await
                }
            };
            let mut add: Vec<(QueueItem, Option<Pick>)> = vec![];
            if picks.is_empty() {
                let Some((r, m)) = request else { break };
                let q = QueueItem { request_id: Some(r.id), manual: true, log: vec![note("a_listeners_request", &[])], ..self.item_for(&m, None) };
                let it = Track { song: m.song_id, artist: m.artist, artists: m.artists, ..Default::default() };
                add.push((q, Some(Pick { item: it, ..Default::default() })));
            }
            let block = if picks.len() > 1 { token(6) } else { String::new() };
            for k in picks {
                let Some(mut q) = self.item_of(&k, &mut pl).await? else { continue };
                q.log.clone_from(&k.log);
                q.block.clone_from(&block);
                add.push((q, Some(k)));
            }
            for (mut q, k) in add {
                position += 1;
                (q.station_id, q.position, q.play_at) = (self.id, position, at.max(Time::now()));
                app.db.insert(&mut q).await?;
                at = at.plus(q.duration - self.laps(q.is_jingle, q.duration));
                unsent += 1;
                if let Some(k) = k {
                    pl.remember(k.playlist, k.jingle, &k.item, q.play_at);
                    if let Some(l) = pl.recent.front_mut() {
                        (l.campaign, l.announce, l.host) = (q.campaign_id.unwrap_or(0), q.announce_id.unwrap_or(0), q.host);
                    }
                }
            }
        }
        Ok(())
    }

    /// What the planner chose, as an item of the queue.
    async fn item_of(&self, k: &Pick, pl: &mut Planner) -> Result<Option<QueueItem>> {
        let app = &self.app;
        if let Some(a) = &k.announce {
            return Ok(Some(announce_item(a)));
        }
        if k.host {
            return Ok(Some(QueueItem { host: true, title: app.t("automatic_host", &[]), duration: 7.0, is_jingle: true, ..Default::default() }));
        }
        let from = pl.playlist(k.playlist).cloned();
        if let Some(p) = from.as_ref().filter(|p| p.source == kind::REMOTE) {
            return Ok(match app.pick_remote(p).await {
                Ok(uri) => Some(QueueItem { playlist_id: Some(p.id), uri, title: p.name.clone(), ..Default::default() }),
                Err(e) => {
                    tracing::warn!(playlist = p.name, err = %e, "remote list can't be read");
                    pl.pls.retain(|x| x.id != p.id);
                    None
                }
            });
        }
        let Some(m) = app.db.get::<Media>(k.item.media).await? else { return Ok(None) };
        let mut q = self.item_for(&m, from.as_ref());
        q.is_jingle |= k.jingle;
        if let Some(c) = &k.campaign {
            (q.playlist_id, q.campaign_id) = (None, Some(c.id));
            if q.artist.is_empty() {
                q.artist.clone_from(&c.name);
            }
        } else if k.again {
            app.db.run("UPDATE playlist_media SET shuffle_pos = floor(random()*2000000000)::int WHERE id = $1", &[&k.item.row]).await?;
        } else if from.is_some_and(|p| p.order != kind::RANDOM) {
            app.db.run("UPDATE playlist_media SET pending = false WHERE id = $1", &[&k.item.row]).await?;
        }
        Ok(Some(q))
    }

    pub(crate) fn item_for(&self, m: &Media, pl: Option<&Playlist>) -> QueueItem {
        let (from, to) = cues(m, &self.st().broadcast);
        QueueItem {
            media_id: Some(m.id),
            song_id: m.song_id.clone(),
            title: m.title.clone(),
            artist: m.artist.clone(),
            album: m.album.clone(),
            duration: to - from,
            playlist_id: pl.map(|p| p.id),
            is_jingle: pl.is_some_and(|p| p.is_jingle || is_voice(&m.path) && to - from < 120.0), // a few words are not a track, a long talk is
            ..Default::default()
        }
    }

    /// Puts a track taken out of the queue back among those still to be played.
    pub(crate) async fn restore(&self, q: &QueueItem) {
        if let (Some(p), Some(m)) = (q.playlist_id, q.media_id) {
            self.app.db.run("UPDATE playlist_media SET pending = true WHERE playlist_id = $1 AND media_id = $2", &[&p, &m]).await.noted("a track goes back");
        }
        self.app.db.delete::<QueueItem>(q.id).await.noted("a track goes back");
    }

    /// A station that starts again does not begin with the track it was playing. The queue may be of when there was nothing else.
    pub(crate) async fn not_again(&self) {
        let sql = "SELECT coalesce(song_id, '') FROM song_histories WHERE station_id = $1 AND away IS NOT TRUE ORDER BY started_at DESC LIMIT 1";
        let last = self.app.db.value::<String>(sql, &[&self.id]).await.unwrap_or_default();
        for q in self.rows().await {
            if last.is_empty() || q.song_id != last || q.manual || !q.block.is_empty() {
                break;
            }
            self.restore(&q).await;
        }
    }

    /// Takes the automatic choices out of the queue. What people chose, and the lineups that have already begun, stay. True: the station
    /// had one of them ready.
    pub(crate) async fn clear_auto(&self, d: &Deck, sent_too: bool) -> bool {
        let mut recalled = false;
        for q in self.rows().await {
            if q.sent && !sent_too {
                continue;
            }
            let keep = q.manual || !q.block.is_empty() && q.block == d.block;
            recalled |= q.sent;
            if !keep {
                self.restore(&q).await;
            } else if q.sent {
                self.app.db.run("UPDATE queue_items SET sent = false WHERE id = $1", &[&q.id]).await.noted("a track goes back");
            }
        }
        recalled
    }

    /// Seconds that two tracks play together.
    pub(crate) fn overlap(&self) -> f64 {
        overlap(&self.st().broadcast)
    }

    /// How long the end of a track is heard together with the next one: a jingle and what is short must not be eaten by the crossfade.
    pub(crate) fn laps(&self, jingle: bool, seconds: f64) -> f64 {
        if jingle || seconds < 15.0 { self.overlap().min(0.6) } else { self.overlap() }
    }

    /// When what comes after the track on air should begin.
    pub(crate) fn next_start(&self, d: &Deck) -> Time {
        let (now, end) = (Time::now(), d.current_end());
        match &d.now {
            Some(c) if end > now => end.plus(-self.laps(c.is_jingle, c.duration)).max(now),
            _ => end,
        }
    }
}

impl Deck {
    /// When the track on air should end.
    pub fn current_end(&self) -> Time {
        let now = Time::now();
        self.now.as_ref().filter(|c| c.duration > 0.0).map(|c: &OnAir| c.started_at.plus(c.duration)).filter(|e| *e > now).unwrap_or(now)
    }
}

pub(crate) fn overlap(b: &data::BroadcastConfig) -> f64 {
    if b.crossfade_type == "none" { 0.0 } else { b.crossfade_seconds }
}

pub fn announce_item(a: &data::Announcement) -> QueueItem {
    QueueItem { announce_id: Some(a.id), title: a.name.clone(), duration: 8.0, is_jingle: true, ..Default::default() }
}

/// Only the ids that are there.
pub fn ids<T>(l: &[T], id: impl Fn(&T) -> Option<i64>) -> Vec<i64> {
    l.iter().filter_map(id).collect::<HashSet<_>>().into_iter().collect()
}

/// By id.
pub fn by_id<T>(l: Vec<T>, id: impl Fn(&T) -> i64) -> HashMap<i64, T> {
    l.into_iter().map(|x| (id(&x), x)).collect()
}
