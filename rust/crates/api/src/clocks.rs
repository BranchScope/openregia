//! The clock of the radio, and the dress rehearsal of what it will play.

use crate::crud::{Resource, register};
use crate::{Answer, Ctx, Fault, Table, bad};
use data::{Announcement, Clock, ClockSlot, Playlist, Time};
use radio::plan::{ANNOUNCEMENT, PLAYLIST, ROTATION};

pub fn routes(r: &mut Table) {
    register::<Clock>(r);
    r.on("GET", "/api/stations/{station}/rehearsal", "station:view", "what_would_go_on_air_and_what_to_look_at", |c| async move { rehearse(c).await });
}

impl Resource for Clock {
    const PATH: &'static str = "clocks";
    const PERM: &'static str = "playlists";
    const CLASS: &'static str = "clock";

    fn name(&self) -> String {
        self.name.clone()
    }

    async fn defaults(_: &Ctx, m: &mut Self) -> Result<(), Fault> {
        (m.is_enabled, m.created_at, m.color) = (true, Time::now(), "#2f6f73".into());
        Ok(())
    }

    async fn check(c: &Ctx, _: Option<&Self>, m: &mut Self) -> Result<(), Fault> {
        m.name = m.name.trim().into();
        if m.name.is_empty() || m.name.chars().count() > 80 {
            return Err(bad("give_the_clock_a_name"));
        }
        if m.slots.len() > 60 {
            return Err(bad("too_many_items"));
        }
        for x in &mut m.slots {
            if !(0..=59).contains(&x.at) {
                return Err(bad("choose_a_minute_from_0_to_59"));
            }
            x.count = x.count.clamp(0, 20);
            let mine = "WHERE station_id = $1 AND id = $2";
            match &*x.r#do {
                PLAYLIST => {
                    x.announce_id = 0;
                    if c.app.db.count::<Playlist>(mine, &[&c.st.id, &x.playlist_id]).await? == 0 {
                        return Err(bad("choose_the_playlist"));
                    }
                }
                ANNOUNCEMENT => {
                    (x.playlist_id, x.count) = (0, 1);
                    if c.app.db.count::<Announcement>(mine, &[&c.st.id, &x.announce_id]).await? == 0 {
                        return Err(bad("choose_the_announcement"));
                    }
                }
                _ => *x = ClockSlot { at: x.at, r#do: ROTATION.into(), ..Default::default() },
            }
        }
        m.slots.sort_by_key(|s| s.at);
        m.hours.retain(|h| (0..168).contains(h));
        m.hours.sort();
        m.hours.dedup();
        Ok(())
    }

    /// An hour has one clock: the last one that asks for it takes it from the others.
    async fn after(c: &Ctx, _: Option<&Self>, m: Option<&Self>) {
        if let Some(m) = m.filter(|m| m.is_enabled) {
            let others = c.app.db.all::<Clock>("WHERE station_id = $1 AND id <> $2 AND is_enabled", &[&c.st.id, &m.id]).await.unwrap_or_default();
            for mut o in others {
                let n = o.hours.len();
                o.hours.retain(|h| !m.hours.contains(h));
                if o.hours.len() < n {
                    let _ = c.app.db.update(&mut o, &["hours"]).await;
                }
            }
        }
        c.engine().mark_dirty().await;
    }
}

async fn rehearse(c: Ctx) -> Answer {
    let from = Time::parse(&c.q("from")).unwrap_or_else(Time::now);
    let hours = c.q_int("hours", 3, 24).max(1);
    c.json(&c.engine().rehearse(from, from.plus(hours as f64 * 3600.0)).await?)
}
