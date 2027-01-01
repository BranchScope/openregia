//! How the next track reaches the station: it asks for one, and says what is really playing.

use crate::engine::{Deck, Engine};
use crate::queue::{cues, is_voice};
use crate::{Noted, other};
use base::i18n::t;
use data::{BroadcastConfig, Media, QueueItem, Time};
use sound::Track;
use std::sync::Arc;
use std::time::{Duration, Instant};
use wire::Order;

/// How long the station may wait for a track, and for a file that has to come from somewhere else.
const PATIENCE: Duration = Duration::from_secs(35);
const FETCH: Duration = Duration::from_secs(25);

impl Engine {
    /// Answers to a station that asks what comes next.
    pub(crate) async fn answer(self: &Arc<Self>, turn: u64) {
        let track = self.next().await;
        self.order(&Order::Track { turn, track });
    }

    /// The next track. Files on a remote storage are downloaded without keeping the station locked, and with a time limit.
    async fn next(self: &Arc<Self>) -> Option<Track> {
        let db = &self.app.db;
        let mut skip = vec![0i64];
        let mut warned = false;
        let limit = Instant::now() + PATIENCE;
        let mut tries = 0;
        while tries < 10 && Instant::now() < limit {
            tries += 1;
            let mut q: QueueItem = {
                let mut d = self.deck.lock().await;
                self.fill_past(&mut d, &skip).await;
                db.one("WHERE station_id = $1 AND NOT sent AND id <> ALL($2) ORDER BY position, id", &[&self.id, &skip]).await.noted("the next track").flatten()
            }?;
            let mut got = self.file_of(&mut q, limit).await;
            if let Err(None) = got {
                skip.push(q.id); // it will arrive: meanwhile the next one plays
                continue;
            }
            let down = matches!(&got, Err(Some(crate::Error::Store(store::Fail::Down(_)))));
            if down && (q.manual || q.request_id.is_some()) {
                skip.push(q.id); // somebody asked for it: it waits for the storage to come back
                warned = true;
                tries -= 1;
                continue;
            }
            let apart = match &mut got {
                Ok((Some(m), file)) => self.by_area(&mut q, m, file).await,
                _ => false,
            };
            let mut d = self.deck.lock().await;
            if !matches!(db.one::<QueueItem>("WHERE NOT sent AND id = $1", &[&q.id]).await, Ok(Some(_))) {
                continue; // the queue changed in the meantime
            }
            match got {
                Ok((m, file)) => {
                    if !d.unheard.is_empty() && self.answers(m.as_ref()).await {
                        // It is back: what could not play has still to.
                        for (playlist, media) in std::mem::take(&mut d.unheard) {
                            let sql = "UPDATE playlist_media SET pending = true WHERE playlist_id = $1 AND media_id = $2";
                            db.run(sql, &[&playlist, &media]).await.noted("a track that could not play");
                        }
                        self.clear_auto(&d, false).await;
                        if !q.manual {
                            continue;
                        }
                    }
                    if m.is_some() {
                        let file = file.clone();
                        tokio::task::spawn_blocking(move || crate::quick::read_ahead(file));
                    }
                    let track = Track { apart, ..self.track(&mut d, &mut q, m.as_ref(), file).await };
                    (q.sent, q.sent_at) = (true, Some(Time::now()));
                    db.run("UPDATE queue_items SET sent = true, sent_at = $2, duration = $3::float8 WHERE id = $1", &[&q.id, &q.sent_at, &q.duration])
                        .await
                        .noted("a track that was given");
                    d.sent.retain(|id, _| id + 40 >= q.id); // the latest ones are enough
                    d.sent.insert(q.id, q);
                    drop(d);
                    let me = self.clone();
                    tokio::spawn(async move { me.warm().await });
                    return Some(track);
                }
                Err(why) => {
                    let why = why.map(|e| e.to_string()).unwrap_or_default();
                    if !warned {
                        tracing::warn!(station = self.id, title = q.title, err = why, "track skipped");
                        warned = true;
                    }
                    self.log(&format!("Track skipped: {} – {} ({why})", q.artist, q.title));
                    db.delete::<QueueItem>(q.id).await.noted("a track that cannot play");
                    if let (true, Some(playlist), Some(media)) = (down, q.playlist_id, q.media_id) {
                        d.unheard.insert((playlist, media));
                    }
                    if let Some(r) = q.request_id {
                        self.request_played(r).await;
                    }
                    skip.push(q.id);
                }
            }
        }
        if warned {
            tokio::time::sleep(Duration::from_secs(4)).await; // nothing to play: it will ask again right away, better not to insist
        }
        None
    }

    /// Whether a track comes from a storage that answers.
    async fn answers(&self, m: Option<&Media>) -> bool {
        let Some(m) = m.filter(|m| m.storage_id > 0) else { return false };
        self.app.driver(m.storage_id).await.is_ok_and(|d| !d.down())
    }

    pub(crate) async fn request_played(&self, id: i64) {
        self.app.db.run("UPDATE song_requests SET played_at = now() WHERE id = $1", &[&id]).await.noted("a request that has played");
    }

    /// The file to play, and the track it belongs to. `Err(None)`: it is still on its way.
    pub(crate) async fn file_of(self: &Arc<Self>, q: &mut QueueItem, limit: Instant) -> std::result::Result<(Option<Media>, String), Option<crate::Error>> {
        let Some(id) = q.media_id else {
            if q.host || q.announce_id.is_some() || q.message_id.is_some() || q.says.is_some() {
                let (m, file) = self.said(q).await.map_err(Some)?;
                q.duration = m.length;
                return Ok((Some(m), file.to_string_lossy().into_owned()));
            }
            return if q.uri.is_empty() { Err(Some(other("item without audio"))) } else { Ok((None, q.uri.clone())) };
        };
        let m = self.app.db.get::<Media>(id).await.map_err(|e| Some(e.into()))?.ok_or(Some(crate::Error::Missing))?;
        let d = self.app.driver(m.storage_id).await.map_err(Some)?;
        let path = m.path.clone();
        // The download goes on, even when nobody waits for it any more.
        let mut get = tokio::spawn(async move { d.local(&path).await });
        let most = FETCH.min(limit.saturating_duration_since(Instant::now()));
        match tokio::time::timeout(most, &mut get).await {
            Ok(Ok(Ok(p))) => Ok((Some(m), p.to_string_lossy().into_owned())),
            Ok(Ok(Err(e))) => Err(Some(e.into())),
            Ok(Err(e)) => Err(Some(other(e))),
            Err(_) => Err(None),
        }
    }

    /// Downloads in advance the next tracks that live on a remote storage.
    async fn warm(&self) {
        let Ok(_one) = self.warming.try_lock() else { return };
        let sql = "WHERE id IN (SELECT media_id FROM (SELECT media_id FROM queue_items WHERE station_id = $1 AND NOT sent ORDER BY position, id LIMIT 10) q)";
        for m in self.app.db.all::<Media>(sql, &[&self.id]).await.noted("the next tracks").unwrap_or_default() {
            if let Ok(d) = self.app.driver(m.storage_id).await
                && !d.is_local()
            {
                let _ = d.local(&m.path).await;
            }
        }
    }

    /// A track with its title, its start and end, its fades and its volume.
    pub(crate) async fn track(&self, d: &mut Deck, q: &mut QueueItem, m: Option<&Media>, file: String) -> Track {
        let mut t = Track { id: q.id, file, title: q.title.clone(), artist: q.artist.clone(), album: q.album.clone(), jingle: q.is_jingle, ..Default::default() };
        let Some(m) = m else { return t };
        let st = self.st();
        let b = &st.broadcast;
        let cue = cues(m, b);
        let x = self.mix_for(d, q, m, cue).await.noted("how two tracks mix").unwrap_or(crate::rotation::Mixed { from: cue.0, to: cue.1, ..Default::default() });
        (t.mix, t.mix_after) = (x.long, x.after);
        if x.long > 0.0 || x.after > 0.0 {
            q.duration = x.to - x.from;
        }
        t.from = x.from.max(0.0);
        if x.to < m.length {
            t.to = x.to;
        }
        (t.fade_in, t.fade_out) = (m.fade_in, m.fade_out);
        if x.long > 0.0 {
            t.cross = Some(x.long);
        } else if let Some(s) = m.start_next.filter(|s| *s > x.from && *s < x.to) {
            t.cross = Some((x.to - s).min(30.0));
            if q.is_jingle && is_voice(&m.path) {
                t.talk = (x.to - s).min(30.0);
            }
        } else if q.is_jingle || q.duration < 15.0 {
            t.cross = Some(b.crossfade_seconds.min(0.6)); // as in `laps`
        }
        t.gain = gain(m, b);
        t
    }

    /// The station says that nothing is heard, or that the sound is back.
    pub(crate) async fn silence(self: &Arc<Self>, on: bool) {
        if std::mem::replace(&mut self.deck.lock().await.silent, on) == on {
            return;
        }
        let st = self.st();
        self.app.bus.tell(self.id, "silence", &serde_json::json!({ "on": on }), false);
        let name = st.name.clone();
        if on {
            self.log(&format!("Silence on air for more than {:.0} seconds", st.broadcast.silence_seconds));
            self.app.fire(self.id, "silence", None).await;
            self.app.tell(self.id, "broadcast", move |l| format!("🔇 {name}: {}", t(l, "silence_on_air", &[]))).await;
            if st.broadcast.silence_skip && !self.is_live() {
                let _ = self.skip().await;
            }
        } else {
            self.app.fire(self.id, "silence_end", None).await;
            self.app.tell(self.id, "broadcast", move |l| format!("✅ {name}: {}", t(l, "the_sound_is_back", &[]))).await;
        }
    }
}

/// How much louder a track has to be to reach the wanted volume, without going over the highest peak. dB.
pub fn gain(m: &Media, b: &BroadcastConfig) -> f64 {
    if let Some(a) = m.amplify {
        return a;
    }
    let Some(l) = m.loudness.filter(|_| b.loudness_enabled) else { return 0.0 };
    let mut g = b.loudness_target - l;
    if let Some(p) = m.true_peak.filter(|_| g > 0.0) {
        g = g.min((-1.0 - p).max(0.0));
    }
    g.clamp(-20.0, 12.0)
}
