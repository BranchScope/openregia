//! What people are told about a station: what is on, what comes next, what has been, where to listen.

use crate::engine::{Engine, OnAir, PLAN_KEPT};
use crate::onair::Dedication;
use crate::queue::by_id;
use crate::relays::{relay_address, relay_name};
use crate::{App, Result, song_text};
use data::{Media, QueueItem, Relay, SongHistory, Station, Time};
use serde::Serialize;
use std::collections::HashMap;
use std::sync::Arc;
use std::time::Duration;

/// How long the tracks are kept. Many ask for them, every few seconds.
const KEPT: Duration = Duration::from_secs(4);

fn no(v: &bool) -> bool {
    !v
}

#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct SongView {
    pub song_id: String,
    pub title: String,
    pub artist: String,
    /// One by one, when they are more than one.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub artists: Vec<String>,
    pub album: String,
    pub text: String,
    pub art: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub started_at: Option<Time>,
    pub duration: f64,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub playlist: String,
    pub is_request: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub dedication: Option<Dedication>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub media_id: Option<i64>,
    pub votes: i64,
    /// For the play button on a past track: empty unless the station allows it.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub play: String,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct MountView {
    pub id: i64,
    pub name: String,
    pub url: String,
    pub format: String,
    pub bitrate: i64,
    pub is_default: bool,
    pub listeners: i64,
    /// mount, relay
    pub kind: &'static str,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct StationView {
    pub id: i64,
    pub name: String,
    pub short_name: String,
    pub description: String,
    pub genre: String,
    pub url: String,
    pub timezone: String,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct LiveNow {
    pub active: bool,
    pub streamer: String,
    pub since: Option<Time>,
    pub art: String,
}

/// How far back people can go.
#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct PastView {
    pub url: String,
    pub minutes: i64,
    /// Nothing is left from before.
    pub since: Time,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct NowPlaying {
    pub station: StationView,
    /// The one about to start, only in the notices to the integrations.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub show: Option<Box<crate::webhooks::ShowSoon>>,
    pub online: bool,
    pub listen_url: String,
    pub hls_url: String,
    /// That address is about three seconds behind.
    pub low_delay: bool,
    /// To watch the station, when the public page offers it: the address of a video, or whoever plays the sound draws it with the events
    /// of /stage.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub video_url: String,
    #[serde(skip_serializing_if = "no")]
    pub video_on_device: bool,
    pub public_url: String,
    pub mounts: Vec<MountView>,
    pub listeners: crate::hub::Counts,
    pub live: LiveNow,
    pub now: Option<SongView>,
    pub next: Option<SongView>,
    pub history: Vec<SongView>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub back: Option<PastView>,
    pub time: Time,
}

/// The part that comes from the database.
#[derive(Clone, Debug, Default)]
pub struct Airing {
    now: Option<SongView>,
    next: Option<SongView>,
    past: Vec<SongView>,
}

/// The tracks listeners may play whenever they like: those of the playlists that allow it.
pub const REPLAYABLE: &str = "id IN (SELECT pm.media_id FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id
	WHERE p.station_id = $1 AND p.is_enabled AND NOT p.is_jingle AND p.source = 'songs' AND p.in_on_demand)";

pub(crate) fn art_path(st: &Station, m: Option<&Cover>) -> String {
    let base = format!("/api/public/{}/art/", st.short_name);
    match m {
        Some(m) if m.art_at != 0 => format!("{base}{}?v={}", m.unique_id, m.art_at),
        _ => base + "default",
    }
}

impl App {
    /// The address of the cover of a track. Without a cover, it is the one of the station.
    pub fn art_url(&self, st: &Station, m: Option<&Cover>) -> String {
        self.url(&art_path(st, m))
    }

    /// What the page shows of some tracks.
    pub(crate) async fn covers(&self, ids: impl IntoIterator<Item = Option<i64>>) -> Result<HashMap<i64, Cover>> {
        let ids: Vec<i64> = ids.into_iter().flatten().collect();
        if ids.is_empty() {
            return Ok(HashMap::new());
        }
        let rows = self.db.rows("SELECT id, unique_id, art_at, artists FROM media WHERE id = ANY($1)", &[&ids]).await?;
        let read = |r: &data::Row| Cover {
            id: r.get(0),
            unique_id: r.get(1),
            art_at: r.get(2),
            artists: r.get::<_, Option<serde_json::Value>>(3).and_then(|v| serde_json::from_value(v).ok()).unwrap_or_default(),
        };
        Ok(by_id(rows.iter().map(read).collect(), |c| c.id))
    }

    /// The public id of the past tracks that can be played again. None, unless the station turned the option on.
    pub(crate) async fn replayable(&self, st: &Station, l: &[SongHistory]) -> Result<HashMap<i64, String>> {
        let ids: Vec<i64> = l.iter().filter_map(|h| h.media_id).collect();
        if !st.enable_on_demand || ids.is_empty() {
            return Ok(HashMap::new());
        }
        let sql = format!("SELECT id, unique_id FROM media WHERE id = ANY($2) AND storage_id = $3 AND {REPLAYABLE}");
        Ok(self.db.rows(&sql, &[&st.id, &ids, &st.media_storage_id]).await?.iter().map(|r| (r.get(0), r.get(1))).collect())
    }
}

/// What people see of a track, besides its names.
#[derive(Clone, Debug, Default)]
pub struct Cover {
    pub id: i64,
    pub unique_id: String,
    pub art_at: i64,
    pub artists: Vec<String>,
}

impl From<&Media> for Cover {
    fn from(m: &Media) -> Cover {
        Cover { id: m.id, unique_id: m.unique_id.clone(), art_at: m.art_at, artists: m.artists.clone() }
    }
}

impl Engine {
    async fn read_songs(&self) -> Result<Airing> {
        let (app, db, st) = (&self.app, &self.app.db, self.st());
        let (mut cur, mut next): (Option<OnAir>, Option<QueueItem>) = (None, None);
        if self.running() {
            {
                let d = self.deck.lock().await;
                cur = d.now.as_ref().filter(|n| !n.is_jingle).or(d.visible.as_ref()).cloned();
            }
            next = db.one("WHERE station_id = $1 AND NOT is_jingle ORDER BY sent DESC, position, id", &[&self.id]).await?;
        }
        let mut past: Vec<SongHistory> = vec![];
        if st.history_items > 0 {
            let sql = "WHERE station_id = $1 AND visible AND away IS NOT TRUE AND id <> $2 ORDER BY started_at DESC LIMIT $3";
            past = db.all(sql, &[&self.id, &cur.as_ref().map_or(0, |c| c.history_id), &st.history_items]).await?;
        }
        let ids = [cur.as_ref().and_then(|c| c.media_id), next.as_ref().and_then(|n| n.media_id)].into_iter().chain(past.iter().map(|h| h.media_id));
        let covers = app.covers(ids).await?;
        let cover = |id: Option<i64>| id.and_then(|id| covers.get(&id));
        let mut out = Airing::default();
        if let Some(c) = cur {
            let m = cover(c.media_id);
            let mut votes = 0;
            if st.enable_votes && !c.song_id.is_empty() {
                votes = db.value("SELECT coalesce(sum(value), 0)::bigint FROM song_votes WHERE station_id = $1 AND song_id = $2", &[&self.id, &c.song_id]).await?;
            }
            out.now = Some(SongView {
                text: song_text(&c.artist, &c.title),
                art: app.art_url(&st, m),
                artists: m.map(|m| m.artists.clone()).filter(|a| a.len() > 1).unwrap_or_default(),
                song_id: c.song_id,
                title: c.title,
                artist: c.artist,
                album: c.album,
                started_at: Some(c.started_at),
                duration: c.duration,
                playlist: c.playlist,
                is_request: c.request_id.is_some(),
                dedication: c.dedication,
                media_id: c.media_id,
                votes,
                ..Default::default()
            });
        }
        out.next = next.map(|n| SongView {
            text: song_text(&n.artist, &n.title),
            art: app.art_url(&st, cover(n.media_id)),
            song_id: n.song_id,
            title: n.title,
            artist: n.artist,
            album: n.album,
            started_at: Some(n.play_at),
            duration: n.duration,
            is_request: n.request_id.is_some(),
            ..Default::default()
        });
        let play = app.replayable(&st, &past).await?;
        out.past = past.iter().map(|h| self.was(&st, h, &covers, &play)).collect();
        Ok(out)
    }

    pub(crate) fn was(&self, st: &Station, h: &SongHistory, covers: &HashMap<i64, Cover>, play: &HashMap<i64, String>) -> SongView {
        let id = h.media_id.unwrap_or(0);
        SongView {
            song_id: h.song_id.clone(),
            title: h.title.clone(),
            artist: h.artist.clone(),
            album: h.album.clone(),
            text: song_text(&h.artist, &h.title),
            art: self.app.art_url(st, covers.get(&id)),
            started_at: Some(h.started_at),
            duration: h.duration,
            is_request: h.request_id.is_some(),
            play: play.get(&id).cloned().unwrap_or_default(),
            ..Default::default()
        }
    }

    /// What people are told. The tracks are read from the database once for all of them, everything else is already in memory.
    pub async fn now_playing(&self) -> NowPlaying {
        let (st, app) = (self.st(), &self.app);
        let on = self.running();
        let mut np = NowPlaying {
            station: StationView {
                id: st.id,
                name: st.name.clone(),
                short_name: st.short_name.clone(),
                description: st.description.clone(),
                genre: st.genre.clone(),
                url: st.url.clone(),
                timezone: st.timezone.clone(),
            },
            online: on,
            public_url: app.page_of(&st),
            time: Time::now(),
            ..Default::default()
        };
        self.addresses(&st, &mut np).await;
        if st.enable_hls {
            (np.hls_url, np.low_delay) = (app.url(&format!("/hls/{}/live.m3u8", st.short_name)), st.broadcast.low_delay);
        }
        if on {
            np.back = self.back().await;
            np.video_on_device = st.video.on_device();
            if self.page_here() {
                np.video_url = app.url(&format!("/hls/{}/video.m3u8", st.short_name));
            }
        }
        if let Some(l) = self.live() {
            np.live = LiveNow { active: true, streamer: l.name.clone(), since: Some(l.started), art: String::new() };
            if l.art_at > 0 {
                np.live.art = app.url(&format!("/api/public/{}/streamer-art/{}?v={}", st.short_name, l.streamer, l.art_at));
            }
        }
        let s = self.songs.get(KEPT, || async { Ok(Arc::new(self.read_songs().await?)) }).await;
        np.history.clone_from(&s.past);
        if on {
            (np.now, np.next) = (s.now.clone(), s.next.clone());
            if let Some(n) = np.now.as_mut().filter(|_| !np.live.art.is_empty()) {
                n.art.clone_from(&np.live.art); // while somebody is live, their picture takes the place of the cover
            }
        }
        np
    }

    /// Fills in where to listen, and how many people do.
    async fn addresses(&self, st: &Station, np: &mut NowPlaying) {
        let app = &self.app;
        np.listeners = app.hub.count(self.id);
        let per = app.hub.per_mount(self.id);
        for m in self.mounts().iter().filter(|m| m.is_visible) {
            let url = if m.custom_url.is_empty() { app.url(&format!("/listen/{}/{}", st.short_name, m.name)) } else { m.custom_url.clone() };
            if np.listen_url.is_empty() {
                np.listen_url.clone_from(&url);
            }
            np.mounts.push(MountView {
                id: m.id,
                name: crate::either(&m.display_name, &m.name).into(),
                url,
                format: m.format.clone(),
                bitrate: m.bitrate,
                is_default: m.is_default,
                listeners: per.get(&m.name).map_or(0, |c| c.total),
                kind: "mount",
            });
        }
        let read = || async { Ok(Arc::new(app.db.all::<Relay>("WHERE station_id = $1 AND is_visible ORDER BY id", &[&self.id]).await?)) };
        for r in self.relays.get(PLAN_KEPT, read).await.iter() {
            let h = app.relays.get(r.id);
            np.listeners.total += h.total;
            np.listeners.unique += h.unique;
            np.mounts.push(MountView {
                id: r.id,
                name: relay_name(r).into(),
                url: relay_address(r),
                format: r.format.clone(),
                bitrate: r.bitrate,
                is_default: false,
                listeners: h.total,
                kind: "relay",
            });
        }
    }

    /// How far people can go back right now.
    pub async fn back(&self) -> Option<PastView> {
        let st = self.st();
        if st.back_minutes == 0 {
            return None;
        }
        let ask = || async { Ok(self.ask::<wire::State>(&wire::Question::Status).await.map_or(0, |s| s.0.past)) };
        let since = self.kept_since.get(Duration::from_secs(2), ask).await;
        let m = self.mounts().iter().find(|m| crate::engine::rewindable(&m.format)).cloned()?;
        (since > 0).then(|| PastView { url: self.app.url(&format!("/listen/{}/{}", st.short_name, m.name)), minutes: st.back_minutes, since: Time::from_millis(since) })
    }

    /// The tracks one can hear by going back, the last one first.
    pub async fn past_songs(&self) -> Arc<Vec<SongView>> {
        let read = || async {
            let st = self.st();
            if st.back_minutes == 0 {
                return Ok(Arc::default());
            }
            let since = Time::now().plus(-60.0 * st.back_minutes as f64 - 3600.0);
            let sql = "WHERE station_id = $1 AND visible AND away IS NOT TRUE AND started_at > $2 ORDER BY started_at DESC LIMIT 80";
            let l: Vec<SongHistory> = self.app.db.all(sql, &[&self.id, &since]).await?;
            let covers = self.app.covers(l.iter().map(|h| h.media_id)).await?;
            Ok(Arc::new(l.iter().map(|h| SongView { is_request: false, ..self.was(&st, h, &covers, &HashMap::new()) }).collect()))
        };
        self.past_songs.get(KEPT, read).await
    }

    /// The tracks that went on air between two moments, the first one first. With a text, those where it is found, the last one first.
    pub async fn aired(&self, from: Time, to: Time, text: &str) -> Result<Vec<SongView>> {
        let st = self.st();
        let mut sql = String::from("WHERE station_id = $1 AND visible AND away IS NOT TRUE AND started_at >= $2 AND started_at < $3");
        let words: Vec<String> = text.split_whitespace().map(|w| format!("%{}%", crate::like(w))).collect();
        let mut args: Vec<&(dyn data::ToSql + Sync)> = vec![&self.id, &from, &to];
        for w in &words {
            args.push(w);
            sql += &format!(" AND title || ' ' || artist || ' ' || album ILIKE ${}", args.len());
        }
        sql += if words.is_empty() { " ORDER BY started_at LIMIT 2000" } else { " ORDER BY started_at DESC LIMIT 60" };
        let l: Vec<SongHistory> = self.app.db.all(&sql, &args).await?;
        let (covers, play) = (self.app.covers(l.iter().map(|h| h.media_id)).await?, self.app.replayable(&st, &l).await?);
        Ok(l.iter().map(|h| SongView { is_request: false, ..self.was(&st, h, &covers, &play) }).collect())
    }

    /// When the oldest track that is remembered went on air, not before a moment.
    pub async fn first_aired(&self, from: Time) -> Time {
        let sql = "SELECT started_at FROM song_histories WHERE station_id = $1 AND visible AND away IS NOT TRUE AND started_at >= $2 ORDER BY started_at LIMIT 1";
        self.app.db.list::<Time>(sql, &[&self.id, &from]).await.ok().and_then(|l| l.first().copied()).unwrap_or(Time::now())
    }
}
