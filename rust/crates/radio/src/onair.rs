//! What is on air, and what is written about it.

use crate::engine::{Deck, Engine, OnAir};
use crate::{Noted, Result, song_id};
use data::{QueueItem, SongHistory, SongRequest, Time};
use std::collections::HashMap;
use std::sync::Arc;
use std::time::Duration;

pub(crate) type Tags = Vec<(String, String)>;

impl Engine {
    /// The same as below, in two seconds, unless something is on air by then.
    fn feedback_later(self: Arc<Self>, item: Option<i64>, tags: Tags) -> std::pin::Pin<Box<dyn Future<Output = ()> + Send>> {
        Box::pin(async move {
            tokio::time::sleep(Duration::from_secs(2)).await;
            if self.deck.lock().await.now.is_none() {
                self.feedback(item, tags).await;
            }
        })
    }

    /// The station says what people are hearing now.
    pub(crate) async fn feedback(self: &Arc<Self>, item: Option<i64>, tags: Tags) {
        if self.is_live() {
            return; // the DJ is in charge
        }
        let mut m: HashMap<String, String> = tags.iter().cloned().collect();
        let mut tag = |k: &str| m.remove(k).unwrap_or_default();
        let (mut title, mut artist, album) = (tag("title"), tag("artist"), tag("album"));
        let mut d = self.deck.lock().await;
        let on = d.now.as_ref();
        let o = if let Some(id) = item {
            if on.is_some_and(|n| n.item == id) {
                return;
            }
            if id != 0 && id == d.held {
                if d.paused.is_some() {
                    drop(d);
                    return self.go_on(id).await;
                }
                // The tail of the interrupted track: it arrives right after the next one.
                d.held = 0;
                drop(d);
                let me = self.clone();
                tokio::spawn(me.feedback_later(item, tags));
                return;
            }
            (d.held, d.paused) = (0, None);
            let q = match d.sent.get(&id).cloned() {
                Some(q) => q,
                None => self.app.db.get::<QueueItem>(id).await.ok().flatten().unwrap_or(QueueItem { id, title, artist, album, ..Default::default() }),
            };
            self.played(&mut d, &q).await.noted("what is on air");
            OnAir {
                item: id,
                song_id: q.song_id,
                media_id: q.media_id,
                title: q.title,
                artist: q.artist,
                album: q.album,
                playlist_id: q.playlist_id,
                request_id: q.request_id,
                campaign_id: q.campaign_id,
                announce_id: q.announce_id,
                host: q.host,
                duration: q.duration,
                is_jingle: q.is_jingle,
                dedication: match q.request_id {
                    Some(r) => self.dedication_of(r).await,
                    None => None,
                },
                ..Default::default()
            }
        } else {
            if title.is_empty() && artist.is_empty() {
                return;
            }
            if artist.is_empty() // this is how radios say what they play, all in one line
                && let Some((a, t)) = title.split_once(" - ").map(|(a, t)| (a.trim().to_string(), t.trim().to_string()))
                && !a.is_empty()
                && !t.is_empty()
            {
                (artist, title) = (a, t);
            }
            if on.is_some_and(|n| n.item == 0 && n.title == title && n.artist == artist) {
                return;
            }
            OnAir {
                song_id: song_id(&artist, &title),
                playlist_id: Some(d.remote_on).filter(|id| *id != 0),
                playlist: self.shared_called().map(|t| format!("{} ({})", t.name, t.from)).unwrap_or_default(),
                title,
                artist,
                album,
                ..Default::default()
            }
        };
        self.start_song(&mut d, o).await.noted("what is on air");
        self.fill(&mut d).await;
        drop(d);
        self.announce_song().await;
    }

    /// An item of the queue has started.
    async fn played(&self, d: &mut Deck, q: &QueueItem) -> Result<()> {
        d.block.clone_from(&q.block);
        // What was given before this one and never played becomes available again.
        for r in self.rows().await {
            if r.sent && r.id != q.id && r.sent_at.zip(q.sent_at).is_some_and(|(r, q)| r < q) {
                if r.manual {
                    self.app.db.run("UPDATE queue_items SET sent = false WHERE id = $1", &[&r.id]).await?;
                } else {
                    self.restore(&r).await;
                }
            }
        }
        self.app.db.delete::<QueueItem>(q.id).await?;
        if let Some(r) = q.request_id {
            self.request_played(r).await;
        }
        Ok(())
    }

    /// The words that came with a request, when everybody may read them.
    pub(crate) async fn dedication_of(&self, request: i64) -> Option<Dedication> {
        if !self.st().dedications {
            return None;
        }
        let r = self.app.db.get::<SongRequest>(request).await.ok().flatten()?;
        (r.approved == Some(true) && !r.message.is_empty()).then_some(Dedication { from: r.name, text: r.message })
    }

    /// Puts back the track that a live show interrupted, from where it was. With 0, only if nothing else is on.
    pub(crate) async fn go_on(self: &Arc<Self>, item: i64) {
        {
            let mut d = self.deck.lock().await;
            if d.paused.is_none() || item == 0 && (d.now.is_some() || self.is_live()) {
                return;
            }
            self.end_song(&mut d).await.noted("the end of a track");
            let Some(mut o) = d.paused.take() else { return };
            o.started_at = o.started_at.plus(d.paused_at.ago());
            // As if it had started later: otherwise the time of the show would count for the track too, and be listened to twice.
            let sql = "UPDATE song_histories SET started_at = $2, ended_at = NULL, listen_seconds = NULL WHERE id = $1";
            self.app.db.run(sql, &[&o.history_id, &o.started_at]).await.noted("a track that goes on");
            d.held = 0;
            if !o.is_jingle {
                d.visible = Some(o.clone());
            }
            d.now = Some(o);
            self.fill(&mut d).await;
        }
        self.announce_song().await;
    }

    pub(crate) async fn announce_song(self: &Arc<Self>) {
        let np = self.publish().await;
        self.app.bus.tell(self.id, "queue", &(), false);
        let (jingle, live) = self.deck.lock().await.now.as_ref().map_or((false, false), |n| (n.is_jingle, n.is_live));
        if jingle {
            return;
        }
        self.app.fire(self.id, "song_changed", Some(np.clone())).await;
        if live {
            self.app.fire(self.id, "song_changed_live", Some(np)).await;
        }
    }

    /// Closes the track of before and opens the new one.
    pub(crate) async fn start_song(&self, d: &mut Deck, mut o: OnAir) -> Result<()> {
        self.end_song(d).await?;
        o.started_at = Time::now();
        let c = self.app.crowd(self.id);
        let mut from = std::mem::take(&mut o.playlist); // of another radio
        if let Some(id) = o.playlist_id {
            match self.app.db.list::<String>("SELECT name FROM playlists WHERE id = $1", &[&id]).await?.pop() {
                Some(name) => {
                    o.playlist = name;
                    from = String::new();
                }
                None => o.playlist_id = None,
            }
        }
        if !from.is_empty() {
            o.playlist.clone_from(&from);
        }
        let mut h = SongHistory {
            station_id: self.id,
            started_at: o.started_at,
            song_id: o.song_id.clone(),
            media_id: o.media_id,
            playlist_id: o.playlist_id,
            streamer_id: o.streamer_id.filter(|i| *i > 0),
            request_id: o.request_id,
            campaign_id: o.campaign_id,
            announce_id: o.announce_id,
            host: o.host,
            title: o.title.clone(),
            artist: o.artist.clone(),
            album: o.album.clone(),
            duration: o.duration,
            relayed: from,
            listeners_start: c.total,
            unique: c.unique,
            visible: !o.is_jingle,
            ..Default::default()
        };
        let written = self.app.db.insert(&mut h).await;
        o.history_id = h.id;
        if !o.is_jingle {
            d.visible = Some(o.clone());
        }
        d.now = Some(o);
        Ok(written?)
    }

    pub(crate) async fn end_song(&self, d: &mut Deck) -> Result<()> {
        let Some(o) = d.now.take() else { return Ok(()) };
        let Some(h) = self.app.db.get::<SongHistory>(o.history_id).await? else { return Ok(()) };
        let now = Time::now();
        let long = now.since(h.started_at);
        if long < 2.0 && long < h.duration / 2.0 && !o.is_live {
            self.app.db.delete::<SongHistory>(h.id).await?; // skipped before it even started
            return Ok(());
        }
        let n = self.app.crowd(self.id).total;
        self.app.db.run("UPDATE song_histories SET ended_at = $2, listeners_end = $3, delta = $4 WHERE id = $1", &[&h.id, &now, &n, &(n - h.listeners_start)]).await?;
        Ok(())
    }

    pub(crate) async fn close_song(&self) {
        let mut d = self.deck.lock().await;
        self.end_song(&mut d).await.noted("the end of a track");
        d.visible = None;
    }

    /// What is really playing, jingles too: for the control panel only.
    pub async fn on_air_now(&self) -> Option<OnAir> {
        self.deck.lock().await.now.clone()
    }
}

/// The words of whoever asked for a track.
#[derive(Clone, Debug, Default, PartialEq, serde::Serialize)]
pub struct Dedication {
    pub from: String,
    pub text: String,
}
