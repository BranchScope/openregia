//! What the planner has to know about a station.

use crate::engine::{Deck, Engine, PLAN_KEPT};
use crate::passages::{Joint, Leaving, plan_for};
use crate::plan::{Ads, Planner, Track};
use crate::{App, Result, refuse};
use data::{Campaign, Clock, Media, Playlist, PlaylistMedia, QueueItem, kind};
use std::collections::HashMap;
use std::sync::Arc;

impl App {
    /// The votes of the last six months, from -1 to 1. A couple of votes count little: one person alone does not decide what everybody hears.
    pub(crate) async fn opinions(&self, station: i64) -> Result<HashMap<String, f64>> {
        let sql = "SELECT song_id, count(*) FILTER (WHERE value > 0), count(*) FILTER (WHERE value < 0) FROM song_votes
			WHERE station_id = $1 AND created_at > now() - interval '6 months' GROUP BY song_id";
        let rows = self.db.rows(sql, &[&station]).await?;
        Ok(rows
            .iter()
            .map(|r| {
                let (up, down) = (r.get::<_, i64>(1) as f64, r.get::<_, i64>(2) as f64);
                (r.get(0), (up - down) / (up + down + 2.0))
            })
            .collect())
    }

    /// Puts a recording in a playlist played in order, right after one of its tracks (0: before them all).
    pub async fn link_after(&self, p: &Playlist, media: i64, after: i64) -> Result<()> {
        if p.order != kind::SEQUENTIAL || p.source != kind::SONGS {
            refuse!("links_go_in_playlists_played_in_order");
        }
        let tx = self.db.begin().await?;
        let mut at = 0;
        if after > 0 {
            let Some(pm) = tx.one::<PlaylistMedia>("WHERE playlist_id = $1 AND id = $2", &[&p.id, &after]).await? else { return Err(crate::Error::Missing) };
            at = pm.position;
        }
        // It plays in this round only if what follows it does.
        let next = tx.one::<PlaylistMedia>("WHERE playlist_id = $1 AND position > $2 ORDER BY position, id", &[&p.id, &at]).await?;
        tx.run("UPDATE playlist_media SET position = position + 1 WHERE playlist_id = $1 AND position > $2", &[&p.id, &at]).await?;
        let mut new = PlaylistMedia { playlist_id: p.id, media_id: media, position: at + 1, pending: next.is_none_or(|n| n.pending), ..Default::default() };
        tx.insert(&mut new).await?;
        Ok(tx.commit().await?)
    }
}

impl Engine {
    /// The clocks of the station, kept in memory: they are looked at every second.
    pub(crate) async fn clocks_now(&self) -> Arc<Vec<Clock>> {
        let read = || async { Ok(Arc::new(self.app.db.all::<Clock>("WHERE station_id = $1 AND is_enabled ORDER BY id", &[&self.id]).await?)) };
        self.clocks.get(PLAN_KEPT, read).await
    }

    /// The campaigns with the recordings they play. The next recording follows the last one.
    pub(crate) async fn campaigns(&self) -> Result<Vec<Ads>> {
        let db = &self.app.db;
        let mut out = vec![];
        for c in db.all::<Campaign>("WHERE station_id = $1 ORDER BY id", &[&self.id]).await? {
            let mut x = Ads::default();
            if c.is_enabled && !c.spots.is_empty() {
                let ms: Vec<Media> = db.all("WHERE id = ANY($1) AND storage_id = $2 AND length > 0", &[&c.spots, &self.st().media_storage_id]).await?;
                x.spots = (c.spots.iter())
                    .filter_map(|id| ms.iter().find(|m| m.id == *id))
                    .map(|m| Track { media: m.id, song: m.song_id.clone(), title: m.title.clone(), artist: m.artist.clone(), ..Default::default() })
                    .collect();
                let sql = "SELECT (SELECT count(*) FROM song_histories WHERE campaign_id = $1) + (SELECT count(*) FROM queue_items WHERE campaign_id = $1)";
                x.plays = db.value(sql, &[&c.id]).await?;
            }
            x.campaign = c;
            out.push(x);
        }
        Ok(out)
    }

    /// Adds the tempo to the latest plays, for the playlists that mix.
    pub(crate) async fn remember_tempo(&self, p: &mut Planner) -> Result<()> {
        let songs: Vec<String> = p.recent.iter().take(12).filter(|h| !h.jingle && !h.song.is_empty()).map(|h| h.song.clone()).collect();
        let sql = "SELECT song_id, bpm::float8, music_key FROM media WHERE storage_id = $1 AND song_id = ANY($2) AND bpm > 0";
        let rows = self.app.db.rows(sql, &[&self.st().media_storage_id, &songs]).await?;
        for h in p.recent.iter_mut().take(12) {
            if let Some(r) = rows.iter().find(|r| r.get::<_, &str>(0) == h.song) {
                (h.bpm, h.key) = (r.get(1), r.get(2));
            }
        }
        Ok(())
    }

    /// How a track of the queue begins and ends, with the one before and the one after that it has.
    pub(crate) async fn mix_for(&self, d: &mut Deck, q: &QueueItem, m: &Media, (from, to): (f64, f64)) -> Result<Joint> {
        let mut j = Joint { from, to, ..Default::default() };
        if d.leaving.len() > 50 {
            d.leaving.clear();
        }
        d.leaving.remove(&q.id); // what was planned the last time it was asked may not hold any more
        let rows = self.rows().await;
        let i = rows.iter().position(|r| r.id == q.id);
        // The one before is already on its way.
        let before = match i {
            Some(0) => d.now.as_ref().map(|n| n.item),
            Some(i) => Some(&rows[i - 1]).filter(|r| r.sent).map(|r| r.id),
            None => None,
        };
        if let Some(b) = before.and_then(|b| d.leaving.get(&b)) {
            (j.before, j.voice) = (b.long, b.voice);
            if let Some(p) = b.mix.filter(|p| p.next == m.id) {
                (j.from, j.after, j.beats) = (p.start, Some(p.long), p.beat);
            }
        }
        let (fades, fixed) = (self.overlap() > 0.0, self.fixed().await);
        let Some(n) = i.and_then(|i| rows.get(i + 1)) else { return Ok(j) };
        let Some(next) = n.media_id.filter(|_| fades || !fixed.is_empty()) else { return Ok(j) };
        let mix = match (q.playlist_id, n.playlist_id) {
            (Some(a), Some(b)) if fades && !q.is_jingle && !n.is_jingle => {
                let mixing = self.app.db.count::<Playlist>("WHERE id = ANY($1) AND mix", &[&vec![a, b]]).await?;
                mixing == 2 || mixing == 1 && a == b
            }
            _ => false,
        };
        if !mix && fixed.is_empty() {
            return Ok(j);
        }
        let Some(next) = self.app.db.get::<Media>(next).await? else { return Ok(j) };
        if let Some(p) = plan_for(&self.st().broadcast, &fixed, m, &next, (j.from, to), mix) {
            (j.to, j.long, j.beat) = (p.out, Some(p.long), p.beat);
            d.leaving.insert(q.id, Leaving { mix: Some(p), ..Default::default() });
        }
        Ok(j)
    }
}
