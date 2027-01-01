//! What people do to the queue: they add, move and remove tracks, or want one right now.

use crate::engine::Engine;
use crate::{Error, Noted, Result, refuse, said};
use base::note;
use data::{Media, QueueItem, Time};
use std::time::Duration;
use tokio::time::sleep;
use wire::Order;

impl Engine {
    /// Puts some items at the top of the queue and, if asked, skips the track on air. It is the only way for "play now", "play next" and
    /// whatever interrupts.
    pub async fn play_first(&self, items: Vec<QueueItem>, skip: bool) -> Result<()> {
        if !self.running() {
            refuse!("the_station_isnt_on_air");
        }
        let mut first_id = None;
        {
            let mut d = self.deck.lock().await;
            self.clear_auto(&d, true).await;
            let first: Option<i64> = self.app.db.value("SELECT min(position) FROM queue_items WHERE station_id = $1", &[&self.id]).await?;
            let (base, n) = (first.unwrap_or(1), items.len() as i64);
            for (i, mut q) in items.into_iter().enumerate() {
                (q.station_id, q.position, q.manual, q.play_at) = (self.id, base - n + i as i64, true, Time::now());
                self.app.db.insert(&mut q).await?;
                first_id = first_id.or(Some(q.id));
            }
            self.fill(&mut d).await;
        }
        self.order(&Order::Refresh);
        if skip {
            if !self.wait_prepared().await {
                refuse!("the_track_wasnt_prepared_in_time");
            }
            self.order(&Order::Skip);
        } else if let Some(id) = first_id.filter(|_| !self.is_live()) {
            self.wait_taken(id).await?;
        }
        self.app.bus.tell(self.id, "queue", &(), false);
        Ok(())
    }

    /// Waits for the station to take a track, so that from then on nothing comes before it. Not for long: it may be busy.
    async fn wait_taken(&self, id: i64) -> Result<()> {
        for _ in 0..30 {
            if self.app.db.count::<QueueItem>("WHERE id = $1 AND NOT sent", &[&id]).await? == 0 {
                break;
            }
            sleep(Duration::from_millis(30)).await;
        }
        Ok(())
    }

    /// Waits for the station to have the next track ready.
    pub(crate) async fn wait_prepared(&self) -> bool {
        for _ in 0..120 {
            if self.sound().await.is_some_and(|s| s.prepared) {
                return true;
            }
            sleep(Duration::from_millis(50)).await;
        }
        false
    }

    pub async fn skip(&self) -> Result<()> {
        if !self.running() {
            refuse!("the_station_isnt_on_air");
        }
        if self.is_live() {
            refuse!("a_live_show_is_on_disconnect");
        }
        self.drop_early().await;
        if !self.wait_prepared().await {
            refuse!("theres_no_next_track_ready_check");
        }
        self.order(&Order::Skip);
        Ok(())
    }

    /// Leaves out an announcement already prepared for later: skipping a track would make it tell the wrong time.
    async fn drop_early(&self) {
        let sql = "WHERE station_id = $1 AND sent AND announce_id IS NOT NULL AND play_at > now() + interval '90 seconds' ORDER BY position, id";
        if let Ok(Some(q)) = self.app.db.one::<QueueItem>(sql, &[&self.id]).await {
            self.queue_remove(q.id).await.noted("an announcement that came too early");
        }
    }

    /// Takes an item out of the queue, even if the station already has it.
    pub async fn queue_remove(&self, id: i64) -> Result<()> {
        let q = {
            let mut d = self.deck.lock().await;
            let q = self.app.db.one::<QueueItem>("WHERE station_id = $1 AND id = $2", &[&self.id, &id]).await?.ok_or(Error::Missing)?;
            // Whoever removes a track does not want it right back: it stays "played" for this round.
            self.app.db.delete::<QueueItem>(id).await?;
            if let Some(r) = q.request_id {
                self.request_played(r).await;
            }
            self.fill(&mut d).await;
            q
        };
        if q.sent {
            self.order(&Order::Refresh);
        }
        Ok(())
    }

    /// Chooses the whole queue again. The tracks it had go to the end of the round: taken from where they were, they would be the very same ones.
    pub async fn queue_clear(&self) {
        let mut d = self.deck.lock().await;
        for q in self.rows().await {
            self.restore(&q).await;
            let sql = "UPDATE playlist_media pm SET shuffle_pos = 2000000000 + floor(random() * 100000000)::int FROM playlists p
				WHERE p.id = pm.playlist_id AND p.play_order = $3 AND pm.playlist_id = $1 AND pm.media_id = $2";
            self.app.db.run(sql, &[&q.playlist_id, &q.media_id, &data::kind::SHUFFLE]).await.noted("a track goes to the end of the round");
        }
        self.fill(&mut d).await;
        self.order(&Order::Refresh);
    }

    pub async fn queue_move(&self, ids: &[i64]) -> Result<()> {
        let mut d = self.deck.lock().await;
        for (i, id) in ids.iter().enumerate() {
            let sql = "UPDATE queue_items SET position = $3, manual = true WHERE id = $1 AND station_id = $2 AND NOT sent";
            self.app.db.run(sql, &[id, &self.id, &(i as i64 + 1)]).await?;
        }
        self.fill(&mut d).await;
        Ok(())
    }

    pub async fn queue(&self) -> Result<Vec<QueueItem>> {
        let mut q = {
            let mut d = self.deck.lock().await;
            if self.running() {
                self.fill(&mut d).await;
            }
            self.rows().await
        };
        for r in self.app.db.rows("SELECT id, name FROM playlists WHERE station_id = $1", &[&self.id]).await? {
            let id: i64 = r.get(0);
            for x in q.iter_mut().filter(|x| x.playlist_id == Some(id)) {
                x.source = r.get(1);
            }
        }
        Ok(q)
    }

    /// Puts a recorded link right after a track of the queue. The tracks around it do not change any more: the words are about them.
    pub async fn queue_after(&self, m: &Media, id: i64) -> Result<()> {
        let mut d = self.deck.lock().await;
        let rows = self.rows().await;
        let at = rows.iter().position(|r| r.id == id).ok_or_else(|| said!("that_track_is_no_longer_in_the_queue"))?;
        let mut q = QueueItem {
            station_id: self.id,
            position: rows[at].position + 1,
            manual: true,
            is_jingle: true,
            play_at: Time::now(),
            log: vec![note("a_link_recorded_for_this_point", &[])],
            ..self.item_for(m, None)
        };
        let mut recall = false;
        for (i, r) in rows.iter().enumerate() {
            let position = if i > at { r.position + 1 + (i - at) as i64 } else { r.position };
            recall |= r.sent && i > at; // already loaded: it goes back, or it would play before the link
            let sql = "UPDATE queue_items SET position = $2, manual = manual OR $3 WHERE id = $1";
            self.app.db.run(sql, &[&r.id, &position, &(i <= at + 1)]).await?;
        }
        let done = self.app.db.insert(&mut q).await;
        if recall {
            self.app.db.run("UPDATE queue_items SET sent = false WHERE station_id = $1 AND sent", &[&self.id]).await?;
        }
        self.fill(&mut d).await;
        drop(d);
        if recall {
            self.order(&Order::Refresh);
        }
        self.app.bus.tell(self.id, "queue", &(), false);
        Ok(done?)
    }

    /// Adds a track: "now", "next", or after the other choices.
    pub async fn queue_media(&self, m: &Media, how: &str) -> Result<()> {
        let mut q = self.item_for(m, None);
        match how {
            "now" => {
                q.log = vec![note("chosen_by_hand_right_away", &[])];
                return self.play_first(vec![q], !self.is_live()).await;
            }
            "next" => {
                q.log = vec![note("chosen_by_hand_next_track", &[])];
                return self.play_first(vec![q], false).await;
            }
            _ => {}
        }
        let mut d = self.deck.lock().await;
        // After the other manual choices, before the automatic ones.
        let at = self.rows().await.iter().filter(|r| r.manual || r.sent).map(|r| r.position).max().unwrap_or(0).max(0);
        self.app.db.run("UPDATE queue_items SET position = position + 1 WHERE station_id = $1 AND position > $2", &[&self.id, &at]).await?;
        (q.station_id, q.position, q.manual, q.play_at) = (self.id, at + 1, true, Time::now());
        q.log = vec![note("added_to_the_queue_by_hand", &[])];
        self.app.db.insert(&mut q).await?;
        self.fill(&mut d).await;
        Ok(())
    }
}
