//! What the listeners ask for, and what went on air when they were not there.

use crate::{App, Engine, Result, refuse};
use data::{Media, SongRequest, StudioMessage, Time};

/// The tracks that can be asked for: those of the playlists that allow it. $1 is the station.
pub const REQUESTABLE: &str = "id IN (SELECT pm.media_id FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id
	WHERE p.station_id = $1 AND p.is_enabled AND NOT p.is_jingle AND p.source = 'songs' AND p.in_requests)";

impl Engine {
    /// Lets a track that a listener asked for join the queue. Without it, it never does.
    pub async fn accept_request(&self, id: i64) -> Result<()> {
        let sql = "UPDATE song_requests SET accepted = true WHERE station_id = $1 AND id = $2 AND played_at IS NULL";
        self.app.db.run(sql, &[&self.id, &id]).await?;
        self.mark_dirty().await;
        self.app.bus.tell(self.id, "request", &(), false);
        self.app.fire(self.id, "request", None).await;
        Ok(())
    }

    /// Decides whether everybody can read what came with a request.
    pub async fn approve_dedication(self: &std::sync::Arc<Self>, id: i64, yes: bool) -> Result<()> {
        let sql = "UPDATE song_requests SET approved = $3 WHERE station_id = $1 AND id = $2 AND message <> ''";
        if self.app.db.run(sql, &[&self.id, &id, &yes]).await? == 0 {
            refuse!("that_dedication_is_no_longer_there");
        }
        let words = self.dedication_of(id).await;
        let on = {
            let mut d = self.deck.lock().await;
            let now = d.now.as_mut().filter(|n| n.request_id == Some(id)); // it is on air right now
            now.map(|n| n.dedication = words).is_some()
        };
        if on {
            self.announce_song().await;
        }
        self.app.bus.tell(self.id, "request", &(), false);
        Ok(())
    }

    /// Writes down that somebody asks for a track.
    pub async fn request(&self, m: &Media, who: &str, name: String, message: String) -> Result<()> {
        let mut r = SongRequest { station_id: self.id, media_id: m.id, ip_hash: who.into(), name, message, created_at: Time::now(), ..Default::default() };
        self.app.db.insert(&mut r).await?;
        self.mark_dirty().await;
        self.app.bus.tell(self.id, "request", &(), false);
        Ok(())
    }
}

impl App {
    /// How many messages with a voice nobody has listened to or thrown away yet.
    pub async fn voices_waiting(&self, station: i64) -> Result<i64> {
        Ok(self.db.count::<StudioMessage>("WHERE station_id = $1 AND length > 0", &[&station]).await?)
    }
}
