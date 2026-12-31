//! Automations: when something happens, do something. They use what is already there: the messages on Telegram, the integrations, the
//! podcasts, the playlists, the live videos.

use crate::now::NowPlaying;
use crate::webhooks::{render, webhook_type};
use crate::{App, Noted, Result, one_line, refuse, said, short};
use base::schedule;
use data::{AutoStep, Automation, LiveSession, Media, Podcast, Record, Time, Webhook};
use futures_util::future::BoxFuture;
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
        for x in self.db.all::<Automation>("WHERE is_enabled AND trigger = 'clock' ORDER BY id", &[]).await? {
            let now = Time::now().at(&self.engine(x.station_id).zone());
            let clock = now.hour() as i64 * 100 + now.minute() as i64;
            if clock != x.clock || !x.days.is_empty() && !x.days.contains(&schedule::weekday(now.date())) || x.last_run.is_some_and(|t| t.ago() < 120.0) {
                continue;
            }
            tokio::spawn(self.arc().run(x, "clock".into(), None, None, false));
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
