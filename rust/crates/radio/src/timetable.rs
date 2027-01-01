//! What the schedule wants, second by second.

use crate::engine::{Deck, Engine, PLAN_KEPT};
use crate::plan::{clock_at, sharp};
use crate::queue::announce_item;
use base::{note, schedule};
use data::{Announcement, ClockSlot, Media, Playlist, QueueItem, Time, kind};
use std::sync::Arc;
use std::time::Duration;
use wire::Order;

/// Changes often come together: the queue is made again once.
const SETTLE: Duration = Duration::from_millis(700);
/// Seconds. A playlist that interrupts is not late when the station comes back a little after.
const CUT_WITHIN: f64 = 30.0;

/// What the schedule says about this second.
#[derive(Default)]
struct Moment {
    /// The time slots that are on, to notice when one starts or ends.
    slots: String,
    /// Its time has just come, and it does not wait for the end of the track.
    cut: Option<Playlist>,
    /// A stream from outside, which takes the place of the music.
    relay: Option<Playlist>,
    /// A moment of the clock that comes on the dot.
    slot: Option<ClockSlot>,
}

impl Engine {
    /// Playlists or times have changed: the queue will be made again.
    pub async fn mark_dirty(&self) {
        self.plan.forget();
        self.clocks.forget();
        self.joints.forget();
        self.deck.lock().await.dirty_at = Some(std::time::Instant::now());
    }

    async fn moment(&self, d: &mut Deck, now: Time) -> Moment {
        let mut m = Moment::default();
        let zone = self.zone();
        let local = now.at(&zone);
        let mut on = vec![];
        let mut hours = false; // the relay has hours of its own: it wins over one that is always on
        let plan = self.plan.get(PLAN_KEPT, || async { Ok(Arc::new(self.read_playlists().await?)) }).await;
        for pl in plan.iter() {
            let slot = schedule::current(&pl.schedule, &local).map(|c| c.1);
            if let Some(s) = &slot {
                on.push(format!("{}@{}", pl.id, s.start.unix()));
            }
            let always = pl.schedule.is_empty();
            if pl.source == kind::REMOTE && pl.remote_type != "playlist" {
                let better = |r: &Playlist| !always && !hours || always != hours && pl.weight > r.weight;
                if (slot.is_some() || always) && m.relay.as_ref().is_none_or(better) {
                    (m.relay, hours) = (Some(pl.clone()), !always);
                }
                continue;
            }
            if !pl.interrupt {
                continue;
            }
            let start = match (&*pl.r#type, &slot) {
                (kind::PER_HOUR, s) if s.is_some() || always => {
                    let hhmm = local.hour() as i64 * 100 + pl.per_hour_minute.clamp(0, 59);
                    Some(schedule::moment(local.date(), hhmm, &zone))
                }
                (kind::DEFAULT, Some(s)) => Some(s.start),
                _ => None,
            };
            if let Some(start) = start
                && now >= start
                && now.since(start) < CUT_WITHIN
                && d.fired.get(&pl.id) != Some(&start)
            {
                d.fired.insert(pl.id, start);
                m.cut = Some(pl.clone());
            }
        }
        let clocks = self.clocks_now().await;
        if let Some((c, start)) = clock_at(&clocks, &local) {
            on.push(format!("clock {}@{}", c.id, start.unix()));
            if m.cut.is_none()
                && m.relay.is_none()
                && let Some((s, due)) = sharp(&clocks, now, &zone)
                && d.struck != due
            {
                d.struck = due;
                m.slot = Some(s);
            }
        }
        on.sort();
        m.slots = on.join(",") + " "; // never empty: empty means that nobody has looked yet
        m
    }

    /// Every second.
    pub(crate) async fn tick(self: &Arc<Self>) {
        let (from, to, first, refresh, changed, live);
        {
            let mut d = self.deck.lock().await;
            let now = Time::now();
            let mut new = false;
            if d.dirty_at.is_some_and(|t| t.elapsed() > SETTLE) {
                (d.dirty_at, new) = (None, true);
                self.plan.forget();
                self.clocks.forget(); // somebody may have looked while the change was being written
                self.joints.forget();
            }
            let m = self.moment(&mut d, now).await;
            changed = new || !d.sched_key.is_empty() && m.slots != d.sched_key;
            d.sched_key = m.slots;
            to = m.relay.map_or(0, |r| r.id);
            from = std::mem::replace(&mut d.remote_on, to);
            (first, refresh) = match (m.cut, m.slot) {
                (Some(pl), _) => self.interruption(&mut d, &pl, now).await,
                (None, Some(s)) => self.strike(&mut d, &s, now).await,
                _ if changed => (vec![], self.recalc(&mut d, false).await),
                _ => (vec![], false),
            };
            live = self.is_live();
        }
        if from != to {
            self.switch_remote(from, to).await;
        }
        let cuts = !first.is_empty();
        if cuts {
            if let Err(e) = self.play_first(first, !live && to == 0 && self.shared_on().is_none()).await {
                tracing::warn!(station = self.id, err = %e, "interruption failed");
            }
        } else if refresh {
            self.order(&Order::Refresh);
        }
        if changed || cuts {
            self.publish().await;
            self.app.bus.tell(self.id, "queue", &(), false);
        }
    }

    /// What a playlist plays when it cuts in.
    async fn interruption(&self, d: &mut Deck, pl: &Playlist, now: Time) -> (Vec<QueueItem>, bool) {
        // The queue prepared in advance may already hold the tracks of this time slot: they are given back first.
        let refresh = self.clear_auto(d, true).await;
        let rows = self.rows().await;
        let mut p = self.planner(self.read_playlists().await.unwrap_or_default(), &rows).await;
        let mut first = vec![];
        for k in p.from_playlist(pl.id, now).await {
            let Ok(Some(m)) = self.app.db.get::<Media>(k.item.media).await else { continue };
            let from = p.playlist(k.playlist).cloned();
            let mut q = self.item_for(&m, from.as_ref());
            (q.manual, q.log) = (true, vec![note("playlist_name_why", &[("name", &pl.name), ("why", &note("interrupts_the_current_track", &[]))])]);
            let _ = self.app.db.run("UPDATE playlist_media SET pending = false WHERE id = $1", &[&k.item.row]).await;
            first.push(q);
        }
        if first.is_empty() {
            self.fill(d).await;
        }
        (first, refresh)
    }

    /// Prepares what the clock wants on the dot.
    async fn strike(&self, d: &mut Deck, s: &ClockSlot, now: Time) -> (Vec<QueueItem>, bool) {
        if s.r#do == "playlist"
            && let Some(pl) = self.read_playlists().await.unwrap_or_default().into_iter().find(|p| p.id == s.playlist_id)
        {
            return self.interruption(d, &pl, now).await;
        }
        let refresh = self.clear_auto(d, true).await;
        if s.r#do == "announcement"
            && let Ok(Some(a)) = self.app.db.one::<Announcement>("WHERE station_id = $1 AND is_enabled AND id = $2", &[&self.id, &s.announce_id]).await
        {
            let log = vec![note("clock_of_the_radio_at_minute", &[("minute", &s.at)])];
            return (vec![QueueItem { manual: true, log, ..announce_item(&a) }], refresh);
        }
        self.fill(d).await;
        (vec![], refresh)
    }

    /// Makes the automatic choices again. The track that the station already has is taken back only if there is time to prepare another one.
    pub(crate) async fn recalc(&self, d: &mut Deck, force: bool) -> bool {
        let left = self.next_start(d).since(Time::now());
        let recalled = self.clear_auto(d, force || left > 10.0).await;
        self.fill(d).await;
        recalled
    }

    async fn switch_remote(&self, from: i64, to: i64) {
        if to != 0 {
            self.order(&Order::RemoteOnAir { id: to, on: true });
        }
        if from == 0 {
            return;
        }
        // The music was stopped halfway through an old track: it starts again from one chosen now.
        self.recalc(&mut *self.deck.lock().await, true).await;
        self.order(&Order::Refresh);
        self.wait_prepared().await;
        self.order(&Order::Skip);
        tokio::time::sleep(Duration::from_millis(300)).await;
        self.order(&Order::RemoteOnAir { id: from, on: false });
    }
}
