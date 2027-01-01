//! Automations: when something happens, do something. They use what is already there: the messages on Telegram, the integrations, the
//! podcasts, the playlists, the live videos.

use crate::now::NowPlaying;
use crate::webhooks::{render, webhook_type};
use crate::{App, Noted, Result, one_line, refuse, said, short};
use base::schedule;
use data::{AutoStep, Automation, LiveSession, Media, Podcast, Record, Time, Webhook};
use futures_util::future::BoxFuture;
use jiff::civil::Date;
use jiff::tz::{AmbiguousOffset, TimeZone};
use std::collections::{HashMap, HashSet};
use std::sync::{Arc, Mutex};
use std::time::Duration;

/// The things that can start one.
pub const WHENS: [&str; 12] = [
    "live_connect",
    "live_disconnect",
    "recording",
    "listeners",
    "clock",
    "show_soon",
    "silence",
    "silence_end",
    "station_online",
    "station_offline",
    "request",
    "message",
];

pub const MAX_STEPS: usize = 10;
const LONGEST: Duration = Duration::from_secs(180);

#[derive(Default)]
pub(crate) struct Automations(Mutex<State>);

#[derive(Default)]
struct State {
    busy: HashSet<i64>,
    above: HashMap<i64, bool>, // those on the listeners: already past their number
    clock: Option<Time>,       // up to when those that go by the clock have been looked at
}

/// The last time the hour of an automation struck, after a moment and up to now.
fn last_clock(x: &Automation, now: Time, after: Time, zone: &TimeZone) -> Option<Time> {
    let mut day = now.at(zone).date();
    loop {
        let t = strikes(day, x.clock, zone)?;
        if t <= after {
            return None;
        }
        if t <= now && (x.days.is_empty() || x.days.contains(&schedule::weekday(day))) {
            return Some(t);
        }
        day = day.yesterday().ok()?;
    }
}

/// When the clock shows an hour (HHMM) on a day. Once a year the clocks jump over an hour: what was due in it starts as they jump. And once
/// a year an hour comes twice: only the first counts.
fn strikes(day: Date, clock: i64, zone: &TimeZone) -> Option<Time> {
    let t = zone.to_ambiguous_timestamp(day.at((clock / 100) as i8, (clock % 100) as i8, 0, 0));
    let skipped = matches!(t.offset(), AmbiguousOffset::Gap { .. });
    let t = Time::from(t.compatible().ok()?);
    Some(if skipped { zone.preceding(t.plus(1.0).stamp()).next().map_or(t, |x| x.timestamp().into()) } else { t })
}

/// While it is here, the automation is running.
struct Busy(Arc<App>, i64);

impl Drop for Busy {
    fn drop(&mut self) {
        self.0.autos.0.lock().unwrap().busy.remove(&self.1);
    }
}

fn gone() -> crate::Error {
    said!("what_it_should_act_on_is_gone")
}

impl App {
    /// Starts the automations of a station that wait for this.
    pub(crate) async fn automate(&self, station: i64, trigger: &str, np: Option<Arc<NowPlaying>>, rec: Option<&LiveSession>) {
        let trigger = match trigger {
            "listener_gained" | "listener_lost" => "listeners",
            t if WHENS.contains(&t) => t,
            _ => return,
        };
        let l = self.db.all::<Automation>("WHERE station_id = $1 AND is_enabled AND trigger = $2 ORDER BY id", &[&station, &trigger]).await;
        for x in l.noted("the automations").unwrap_or_default() {
            if trigger == "listeners" {
                let total = self.hub.count(station).total;
                let up = total >= x.listeners.max(1);
                let was = self.autos.0.lock().unwrap().above.insert(x.id, up);
                // After a restart everybody comes back together.
                if !up || was == Some(true) || was.is_none() && total > x.listeners {
                    continue;
                }
            }
            tokio::spawn(self.arc().run(x, trigger.to_string(), np.clone(), rec.cloned(), false));
        }
    }

    /// Starts, once a minute, those that go by the clock.
    pub(crate) async fn run_clocks(&self) -> Result<()> {
        let now = Time::now();
        let l = self.db.all::<Automation>("WHERE is_enabled AND trigger = 'clock' ORDER BY id", &[]).await?;
        // All the time since the last look: during an update, or when the database is slow, a minute can pass without anybody looking.
        let after = now.plus(-180.0).max(self.autos.0.lock().unwrap().clock.replace(now).unwrap_or_default());
        for x in l {
            if last_clock(&x, now, after, &self.engine(x.station_id).zone()).is_some_and(|at| x.last_run.is_none_or(|t| t < at)) {
                tokio::spawn(self.arc().run(x, "clock".into(), None, None, false));
            }
        }
        Ok(())
    }

    /// Runs one now, to try it.
    pub async fn run_automation(&self, x: Automation) -> Result<()> {
        let mut rec = None;
        if x.when == "recording" {
            rec = self.db.one::<LiveSession>("WHERE station_id = $1 AND recording_path <> '' ORDER BY id DESC", &[&x.station_id]).await?;
            if rec.is_none() {
                refuse!("there_is_no_recording_to_try_it_with");
            }
        }
        let when = x.when.clone();
        self.arc().run(x, when, None, rec, true).await
    }

    fn run(self: Arc<Self>, x: Automation, trigger: String, np: Option<Arc<NowPlaying>>, rec: Option<LiveSession>, trying: bool) -> BoxFuture<'static, Result<()>> {
        Box::pin(async move {
            let pause = (x.pause as f64 * 60.0).max(5.0);
            if !trying && x.last_run.is_some_and(|t| t.ago() < pause) || !self.autos.0.lock().unwrap().busy.insert(x.id) {
                refuse!("it_is_already_running");
            }
            let _busy = Busy(self.clone(), x.id);
            self.db.run("UPDATE automations SET last_run = now() WHERE id = $1", &[&x.id]).await?;
            let np = match np {
                Some(np) => np,
                None => Arc::new(self.engine(x.station_id).now_playing().await),
            };
            let (mut first, mut last) = (String::new(), Ok(()));
            for s in &x.then {
                // The others go on: they may be the ones that matter.
                if let Err(err) = self.step(&x, s, &trigger, &np, rec.as_ref()).await {
                    tracing::warn!(station = x.station_id, name = x.name, step = s.r#do, %err, "automation failed");
                    if first.is_empty() {
                        first = err.pack();
                    }
                    last = Err(err);
                }
            }
            self.db.run("UPDATE automations SET last_error = $2 WHERE id = $1", &[&x.id, &first]).await?;
            self.bus.tell(x.station_id, "automations", &(), false);
            last
        })
    }

    async fn step(&self, x: &Automation, s: &AutoStep, trigger: &str, np: &Arc<NowPlaying>, rec: Option<&LiveSession>) -> Result<()> {
        let e = self.engine(x.station_id);
        match &*s.r#do {
            "wait" => tokio::time::sleep(Duration::from_secs(s.wait.clamp(0, 3600) as u64)).await,
            "telegram" => {
                if !self.has_telegram() {
                    refuse!("the_remote_control_is_off");
                }
                let (text, trigger, np) = (s.text.clone(), trigger.to_string(), np.clone());
                self.tell(x.station_id, "view", move |lang| format!("⚡ {}", render(lang, &text, &trigger, &np))).await;
            }
            "integration" => {
                let mut h: Webhook = self.of(x.station_id, s.id).await?;
                let t = webhook_type(&h.r#type).ok_or_else(gone)?;
                if let Some(m) = h.config.get_mut("message").filter(|_| !s.text.is_empty()) {
                    *m = s.text.clone();
                }
                self.send_hook(&h, t, trigger, np).await?;
            }
            "podcast" => {
                let Some(rec) = rec else { refuse!("there_is_no_recording") };
                let p: Podcast = self.db.one("WHERE station_id = $1 AND id = $2 AND source = 'manual'", &[&x.station_id, &s.id]).await?.ok_or_else(gone)?;
                // Its show may have done it already.
                if let Some(mut l) = self.db.get::<LiveSession>(rec.id).await?.filter(|l| l.episode_id.is_none()) {
                    let name = self.host_of(&l).await?.unwrap_or_else(|| p.title.clone());
                    self.recording_episode(&e.st(), &p, &mut l, &name, "").await?;
                }
            }
            "track" => {
                let m: Media = self.db.one("WHERE storage_id = $1 AND id = $2", &[&e.st().media_storage_id, &s.id]).await?.ok_or_else(gone)?;
                e.queue_media(&m, if s.next { "next" } else { "now" }).await?;
            }
            "announcement" => e.play_announcement(&self.of(x.station_id, s.id).await?, !s.next, LONGEST).await?,
            "live_on" | "live_off" => {
                let sql = "UPDATE live_videos SET is_enabled = $3 WHERE station_id = $1 AND platform <> 'calls' AND ($2::bigint = 0 OR id = $2)";
                if self.db.run(sql, &[&x.station_id, &s.id, &(s.r#do == "live_on")]).await? == 0 {
                    return Err(gone());
                }
                e.refresh_video();
                self.bus.tell(x.station_id, "lives", &(), false);
            }
            "playlist_on" | "playlist_off" => {
                let sql = "UPDATE playlists SET is_enabled = $3 WHERE station_id = $1 AND id = $2";
                if self.db.run(sql, &[&x.station_id, &s.id, &(s.r#do == "playlist_on")]).await? == 0 {
                    return Err(gone());
                }
                e.reload().await?;
                e.mark_dirty().await;
            }
            _ => refuse!("this_step_is_incomplete"),
        }
        Ok(())
    }

    /// One of the things of a station.
    async fn of<T: Record>(&self, station: i64, id: i64) -> Result<T> {
        self.db.one("WHERE station_id = $1 AND id = $2", &[&station, &id]).await?.ok_or_else(gone)
    }

    /// Refuses what could never work.
    pub async fn check_automation(&self, x: &mut Automation) -> Result<()> {
        x.name = short(&one_line(&x.name), 100).trim().to_string();
        if x.name.is_empty() {
            refuse!("give_the_automation_a_name");
        }
        if !WHENS.contains(&&*x.when) {
            refuse!("choose_when_it_starts");
        }
        if x.then.is_empty() || x.then.len() > MAX_STEPS {
            refuse!("add_at_least_one_step");
        }
        if !(0..=2359).contains(&x.clock) || x.clock % 100 > 59 {
            refuse!("this_time_is_not_valid");
        }
        (x.listeners, x.pause) = (x.listeners.max(1), x.pause.clamp(0, 60 * 24 * 30));
        let st = self.engine(x.station_id).st();
        for (i, s) in x.then.iter_mut().enumerate() {
            s.text = short(&s.text, 1500).trim().to_string();
            s.wait = s.wait.clamp(0, 3600);
            let (table, rest, of) = match &*s.r#do {
                "wait" if s.wait > 0 => continue,
                "telegram" if !s.text.is_empty() => continue,
                "live_on" | "live_off" if s.id == 0 => continue,
                "podcast" if x.when != "recording" => refuse!("a_podcast_needs_a_recording"),
                "integration" => ("webhooks", "station_id = $1", st.id),
                "podcast" => ("podcasts", "station_id = $1 AND source = 'manual'", st.id),
                "track" => ("media", "storage_id = $1", st.media_storage_id),
                "announcement" => ("announcements", "station_id = $1", st.id),
                "live_on" | "live_off" => ("live_videos", "station_id = $1", st.id),
                "playlist_on" | "playlist_off" => ("playlists", "station_id = $1", st.id),
                _ => ("", "", 0),
            };
            let sql = format!("SELECT EXISTS (SELECT 1 FROM {table} WHERE {rest} AND id = $2)");
            if table.is_empty() || !self.db.value::<bool>(&sql, &[&of, &s.id]).await? {
                return Err(crate::Error::Said(base::err("step_n_is_incomplete", &[("n", &(i + 1))])));
            }
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use jiff::civil::DateTime;

    fn at(s: &str, zone: &str) -> Time {
        Time::from(&s.parse::<DateTime>().unwrap().in_tz(zone).unwrap())
    }

    /// A minute can pass without anybody looking: an update, a slow database. What had to start in it starts late, and only once.
    #[test]
    fn a_minute_that_nobody_saw() {
        let utc = |s: &str| at(s, "UTC");
        let last = |clock, days: &[i64], now, after| last_clock(&Automation { clock, days: days.to_vec(), ..Default::default() }, utc(now), utc(after), &TimeZone::UTC);
        for (now, after, days, want) in [
            ("2027-01-01T18:30:40", "2027-01-01T18:29:40", &[][..], true),
            ("2027-01-01T18:32:10", "2027-01-01T18:29:40", &[], true),  // two minutes skipped
            ("2027-01-01T18:31:40", "2027-01-01T18:30:40", &[], false), // it has already started
            ("2027-01-01T18:29:59", "2027-01-01T18:28:59", &[], false),
            ("2027-01-01T18:30:40", "2027-01-01T18:29:40", &[5], true), // a Friday
            ("2027-01-01T18:30:40", "2027-01-01T18:29:40", &[6, 7], false),
        ] {
            assert_eq!(last(1830, days, now, after), want.then(|| utc("2027-01-01T18:30:00")), "{now} after {after} {days:?}");
        }
        // Over midnight it was still yesterday.
        assert_eq!(last(2359, &[5], "2027-01-02T00:00:30", "2027-01-01T23:58:30"), Some(utc("2027-01-01T23:59:00")));
    }

    /// On the two nights in which the clocks change, what is due every day at that hour happens all the same, and once.
    #[test]
    fn the_nights_when_the_clocks_change() {
        for (zone, from, clock, want) in [
            ("Europe/Rome", "2027-03-27T23:00", 230, "2027-03-28T03:00:00+02:00"), // half past two does not exist
            ("Europe/Rome", "2027-03-27T23:00", 200, "2027-03-28T03:00:00+02:00"),
            ("Europe/Rome", "2027-03-27T23:00", 300, "2027-03-28T03:00:00+02:00"),
            ("Europe/Rome", "2027-10-30T23:00", 230, "2027-10-31T02:30:00+02:00"), // it comes twice
            ("Europe/Rome", "2027-10-30T23:00", 300, "2027-10-31T03:00:00+01:00"),
            ("America/New_York", "2027-03-13T22:00", 215, "2027-03-14T03:00:00-04:00"),
            ("America/New_York", "2027-11-06T22:00", 115, "2027-11-07T01:15:00-04:00"),
            ("Australia/Lord_Howe", "2027-04-03T22:00", 145, "2027-04-04T01:45:00+11:00"), // half an hour
            ("Asia/Tokyo", "2027-03-27T23:00", 230, "2027-03-28T02:30:00+09:00"),
        ] {
            let (x, z) = (Automation { clock, days: vec![7], ..Default::default() }, TimeZone::get(zone).unwrap());
            let from = at(from, zone);
            let minutes = (0..600).map(|m| from.plus(m as f64 * 60.0));
            let got: Vec<Time> = minutes.filter_map(|now| last_clock(&x, now.plus(20.0), now.plus(-40.0), &z)).collect();
            assert_eq!(got, [Time::parse(want).unwrap()], "{zone} {clock}");
        }
    }
}
