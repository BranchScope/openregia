//! What happens by itself, minute after minute.

use crate::{App, Error, Noted, Result};
use data::{LiveSession, STORE_MEDIA, Station, StorageLocation, Time};
use futures_util::FutureExt;
use futures_util::future::BoxFuture;
use std::panic::AssertUnwindSafe;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Weak};
use std::time::Duration;
use tokio::time::{MissedTickBehavior, interval};

/// Something that is never done twice at the same time: if the last one is not over, this one is skipped.
struct Task {
    /// Minutes.
    every: i64,
    at: i64,
    name: &'static str,
    busy: Arc<AtomicBool>,
    run: Box<dyn Fn(Arc<App>) -> BoxFuture<'static, Result<()>> + Send + Sync>,
}

fn task<R: Future<Output = Result<()>> + Send + 'static>(every: i64, at: i64, name: &'static str, run: impl Fn(Arc<App>) -> R + Send + Sync + 'static) -> Task {
    Task { every, at, name, busy: Default::default(), run: Box::new(move |a| run(a).boxed()) }
}

/// Something that goes on for as long as the server: an unexpected error interrupts it, and then it begins again.
pub(crate) fn always<R: Future<Output = ()> + Send + 'static>(name: &'static str, work: impl Fn() -> R + Send + 'static) {
    tokio::spawn(async move {
        while AssertUnwindSafe(work()).catch_unwind().await.is_err() {
            tracing::error!(name, "interrupted, it begins again");
            tokio::time::sleep(Duration::from_secs(1)).await;
        }
    });
}

impl Task {
    fn go(&self, a: &Arc<App>) {
        // The main server takes care of it. The phones have to be closed even there.
        if a.passive() && self.name != "phones" || self.busy.swap(true, Ordering::Relaxed) {
            return;
        }
        let (busy, name, work) = (self.busy.clone(), self.name, (self.run)(a.clone()));
        tokio::spawn(async move {
            match AssertUnwindSafe(work).catch_unwind().await {
                Ok(r) => _ = r.noted(name),
                Err(_) => tracing::error!(name, "task interrupted"),
            }
            busy.store(false, Ordering::Relaxed);
        });
    }
}

fn relays() -> Task {
    task(1, 0, "the servers it sends to", |a| async move { a.poll_relays().await })
}

fn tasks() -> Vec<Task> {
    vec![
        task(1, 0, "statistics", |a| async move { a.sample_listeners().await }),
        task(1, 0, "viewers", |a| async move { Ok(a.sample_viewers().await) }),
        task(1, 0, "phones", |a| async move { Ok(a.tend_phones().await) }),
        task(1, 0, "integrations", |a| async move {
            for e in a.running() {
                a.fire(e.id, "periodic", None).await;
            }
            Ok(())
        }),
        task(1, 0, "the automations by the clock", |a| async move { a.run_clocks().await }),
        task(1, 0, "the extensions by the clock", |a| async move {
            a.extend_by_clock();
            Ok(())
        }),
        task(1, 0, "the alarms", |a| async move { a.ring().await }),
        task(1, 0, "the alerts of the shows", |a| async move { a.alert_shows().await }),
        task(1, 0, "the reminders of the events", |a| async move { a.alert_events().await }),
        task(1, 0, "the posters of the shows", |a| async move { a.announce_shows().await }),
        task(1, 0, "chart", |a| async move { Ok(a.charts().await) }),
        task(1, 0, "shifts", |a| async move { Ok(a.shifts_near().await) }),
        task(1, 0, "the backup of the day", |a| async move { a.scheduled_backup().await }),
        task(1, 0, "news", |a| async move { Ok(a.prepare_news().await) }),
        task(2, 1, "recordings that wait for the storage", |a| async move { Ok(a.send_waiting().await) }),
        task(5, 1, "the page of the month", |a| async move { a.post_months().await }),
        task(10, 0, "waiting tracks", |a| async move { a.requeue().await }),
        task(10, 0, "podcast", |a| async move { Ok(a.sync_podcasts().await) }),
        task(10, 0, "playlists with rules", |a| async move { a.sync_smarts().await }),
        task(10, 0, "the shows of other radios", |a| async move { a.follow_shared().await }),
        task(10, 8, "the trial of the backups", |a| async move { a.scheduled_trial().await }),
        task(10, 8, "the search for doubles", |a| async move { a.resume_doubles().await }),
        task(10, 9, "the X-rays of the files", |a| async move { a.resume_xrays().await }),
        task(10, 4, "missing details", |a| async move { a.resume_details().await }),
        task(10, 9, "where the singing starts", |a| async move { a.resume_singing().await }),
        task(60, 35, "second copies", |a| async move { Ok(a.mirror_all().await) }),
        task(10, 6, "shows over a shaky line", |a| async move { Ok(a.clean_lines().await) }),
        task(60, 23, "the listening test", |a| async move { a.tend_auditions().await }),
        task(10, 3, "the board of the team", |a| async move { a.remind_board().await }),
        task(10, 7, "the practices", |a| async move { a.measure_practices().await }),
        task(10, 7, "the words of the recordings", |a| async move { a.resume_words().await }),
        task(60, 5, "the old practices", |a| async move { a.tend_practices().await }),
        task(60, 6, "what the sponsors asked for", |a| async move { a.tend_asks().await }),
        task(10, 5, "the listeners' rooms", |a| async move { a.tend_rooms().await }),
        task(60, 29, "the lists of tracks nobody opens any more", |a| async move { a.tend_hearts().await }),
        task(60, 2, "updates", |a| async move { Ok(a.look_for_updates().await) }),
        task(60, 5, "cleanup", |a| async move { a.clean_up().await }),
        task(60, 5, "old quizzes", |a| async move { a.clean_quizzes().await }),
        task(60, 5, "the events that are over", |a| async move { a.tend_events().await }),
        task(60, 5, "the bin", |a| async move { a.tend_bin().await }),
        task(60, 5, "what can be put back", |a| async move { a.tend_changes().await }),
        task(60, 5, "the sounds of the ads", |a| async move { a.tend_local().await }),
        task(60, 7, "what went on the TV long ago", |a| async move { a.forget_airings().await }),
    ]
}

/// Runs as long as the program does.
pub(crate) async fn keep(me: Weak<App>) {
    let scan = task(0, 0, "scan", |a| async move { Ok(a.sync_all().await) });
    let (relays, tasks) = (relays(), tasks());
    if let Some(a) = me.upgrade() {
        relays.go(&a);
        scan.go(&a);
        if !a.passive() {
            a.resume_moves().await;
            a.resume_clips().await;
            let b = a.clone();
            tokio::spawn(async move { b.resume_doubles().await.noted("the search for doubles") });
            let b = a.clone();
            tokio::spawn(async move { b.resume_xrays().await.noted("the X-rays of the files") });
            let b = a.clone();
            tokio::spawn(async move { b.resume_singing().await.noted("where the singing starts") });
            let b = a.clone();
            tokio::spawn(async move { b.measure_practices().await.noted("the practices") });
            a.resume_words().await.noted("the words of the recordings");
            a.resume_details().await.noted("missing details");
            tokio::spawn(crate::cleaned::keep(me.clone()));
            a.resume_tv().await.noted("the videos of the TV");
        }
        let me = a.clone();
        tokio::spawn(async move { me.clean_lines().await });
    }
    let quizzes = task(0, 0, "quizzes", |a| async move {
        a.end_quizzes().await;
        a.fresh_cards().await;
        Ok(())
    });
    let chats = task(0, 0, "chat", |a| async move { Ok(a.follow_chats().await) });
    let who = me.clone();
    tokio::spawn(async move {
        let mut each = interval(Duration::from_secs(5));
        each.set_missed_tick_behavior(MissedTickBehavior::Delay);
        loop {
            each.tick().await;
            let Some(a) = who.upgrade() else { return };
            quizzes.go(&a);
            chats.go(&a);
        }
    });
    let mut minute = interval(Duration::from_secs(60));
    minute.set_missed_tick_behavior(MissedTickBehavior::Delay);
    minute.tick().await;
    for n in 1i64.. {
        minute.tick().await;
        let Some(a) = me.upgrade() else { return };
        relays.go(&a);
        for t in tasks.iter().filter(|t| n % t.every == t.at) {
            t.go(&a);
        }
        if n % a.settings().sync_minutes.max(1) == 0 {
            scan.go(&a);
        }
    }
}

/// While somebody was listening, as the database writes it.
pub fn listen_span(table: &str) -> String {
    let t = table;
    format!("tstzrange({t}.started_at, CASE WHEN {t}.ended_at > {t}.started_at THEN {t}.ended_at WHEN {t}.ended_at IS NOT NULL THEN {t}.started_at END)")
}

impl App {
    /// Does once, one after the other, all that happens by itself: which of them fail, and why.
    pub async fn do_everything(self: &Arc<Self>) -> Vec<String> {
        let mut out = vec![];
        for t in tasks().into_iter().chain([relays()]) {
            if let Err(e) = (t.run)(self.clone()).await {
                out.push(format!("{}: {e}", t.name));
            }
        }
        out
    }

    /// Looks at every storage with music in it.
    pub async fn sync_all(&self) {
        let l = self.db.all::<StorageLocation>("WHERE type = $1 AND id IN (SELECT media_storage_id FROM stations) ORDER BY id", &[&STORE_MEDIA]).await;
        for l in l.noted("storages").unwrap_or_default() {
            match self.sync_storage(l.id, false).await {
                Ok(r) if r.added + r.updated + r.moved + r.removed > 0 => {
                    tracing::info!(storage = l.id, r.added, r.updated, r.moved, r.removed, r.failed, "scan finished")
                }
                Ok(r) if r.kept > 0 => tracing::warn!(storage = l.id, missing = r.kept, "almost all the tracks are missing: is the disk connected?"),
                Err(e) if !matches!(&e, Error::Said(m) if m.id == "a_scan_is_already_running") => tracing::warn!(storage = l.id, err = %e, "scan failed"),
                _ => {}
            }
        }
    }

    /// Writes down every minute how many people are listening, for the charts.
    async fn sample_listeners(&self) -> Result<()> {
        let now = Time::now();
        let hour = Time::from_unix(now.unix().div_euclid(3600) * 3600);
        let mut all = vec![];
        for e in self.engines().iter().filter(|e| e.st().is_enabled) {
            all.push((e.id, self.hub.count(e.id).total));
        }
        all.push((0, all.iter().map(|x| x.1).sum()));
        for (station, n) in all {
            let sql = "INSERT INTO analytics (station_id, period, moment, min, max, avg, samples, unique_listeners) VALUES ($1, 'hour', $2, $3::bigint, $3::bigint, $3::bigint::float8, 1, 0)
                ON CONFLICT (station_id, period, moment) DO UPDATE SET min = LEAST(analytics.min, excluded.min), max = GREATEST(analytics.max, excluded.max),
                avg = (analytics.avg * analytics.samples + excluded.avg) / (analytics.samples + 1), samples = analytics.samples + 1";
            self.db.run(sql, &[&station, &hour, &n]).await?;
        }
        let minute = now.unix().div_euclid(60) % 60;
        if minute % 10 == 0 {
            self.uniques(hour).await?;
        }
        if minute == 0 {
            self.uniques(hour.plus(-3600.0)).await?;
        }
        Ok(())
    }

    async fn uniques(&self, hour: Time) -> Result<()> {
        let sql = format!(
            "UPDATE analytics x SET unique_listeners = coalesce((SELECT count(DISTINCT l.hash) FROM listeners l
                WHERE (x.station_id = 0 OR l.station_id = x.station_id) AND {} && tstzrange(x.moment, x.moment + interval '1 hour')), 0)
                WHERE x.period = 'hour' AND x.moment = $1",
            listen_span("l")
        );
        self.db.run(&sql, &[&hour]).await?;
        Ok(())
    }

    pub(crate) async fn clean_up(&self) -> Result<()> {
        let (db, s, now) = (&self.db, self.settings(), Time::now());
        db.run("DELETE FROM track_lyrics t WHERE NOT EXISTS (SELECT 1 FROM media m WHERE m.id = t.media_id)", &[]).await?;
        db.run("DELETE FROM sessions WHERE expires_at < now()", &[]).await?;
        db.run("DELETE FROM login_tokens WHERE expires_at < now()", &[]).await?;
        // The stations are named because the indexes begin with them: otherwise these two read years of rows, every hour.
        if s.history_days > 0 {
            db.run("DELETE FROM song_histories WHERE station_id IN (SELECT id FROM stations) AND started_at < $1", &[&now.days(-s.history_days)]).await?;
            db.run("DELETE FROM past_credits p WHERE NOT EXISTS (SELECT 1 FROM song_histories h WHERE h.media_id = p.media_id)", &[]).await?;
        }
        if s.listener_days > 0 {
            db.run("DELETE FROM listeners WHERE station_id IN (SELECT id FROM stations) AND started_at < $1 AND ended_at IS NOT NULL", &[&now.days(-s.listener_days)])
                .await?;
        }
        db.run("DELETE FROM viewer_samples WHERE moment < now() - interval '2 years'", &[]).await?;
        self.clean_messages(now.days(-30)).await.noted("old messages");
        db.run("DELETE FROM shifts WHERE until < now() - interval '2 months'", &[]).await?;
        db.run("DELETE FROM audit_logs WHERE created_at < now() - interval '12 months'", &[]).await?;
        for e in self.engines() {
            let st = e.st();
            let days = st.broadcast.recordings_keep_days;
            if days > 0 {
                let old = "WHERE station_id = $1 AND (recording_path <> '' OR video_path <> '' OR voices_path <> '') AND started_at < $2";
                for mut l in db.all::<LiveSession>(old, &[&st.id, &now.days(-days)]).await? {
                    self.delete_recording(&st, &mut l).await.noted("an old recording");
                }
            }
        }
        // Uploads abandoned halfway.
        let mut l = tokio::fs::read_dir(self.path("uploads")).await?;
        while let Ok(Some(x)) = l.next_entry().await {
            let old = x.metadata().await.and_then(|m| m.modified()).is_ok_and(|t| Time::from(t).ago() > 86400.0);
            if old {
                let _ = tokio::fs::remove_dir_all(x.path()).await;
            }
        }
        if s.geo_auto {
            let old = tokio::fs::metadata(&self.geo.path).await.and_then(|m| m.modified()).map_or(true, |t| Time::from(t).ago() > 32.0 * 86400.0);
            if old && let Err(e) = self.download_geo().await {
                tracing::warn!(err = %e, "geolocation update");
            }
        }
        Ok(())
    }

    /// Deletes what was kept of a show: sound, video, voices.
    pub async fn delete_recording(&self, st: &Station, s: &mut LiveSession) -> Result<()> {
        self.delete_show_video(st, s).await?;
        if !s.voices_path.is_empty() {
            self.discard_recording(st, &s.voices_path).await?;
            (s.voices_path, s.voices_size) = Default::default();
            self.db.update(s, &["voices_path", "voices_size"]).await?;
        }
        if s.recording_path.is_empty() {
            return Ok(());
        }
        self.forget_edit(st, s).await?;
        self.forget_clean(st, s).await?;
        self.discard_recording(st, &s.recording_path).await?;
        self.leave_words(s.id).await?; // the short videos made from it stay
        (s.recording_path, s.recording_size) = Default::default();
        self.db.update(s, &["recording_path", "recording_size"]).await?;
        Ok(())
    }

    pub(crate) async fn discard_recording(&self, st: &Station, p: &str) -> Result<()> {
        self.discard(st.recordings_storage_id, &self.driver(st.recordings_storage_id).await?, p).await
    }

    /// Deletes only the video of a show.
    pub async fn delete_show_video(&self, st: &Station, s: &mut LiveSession) -> Result<()> {
        if s.video_path.is_empty() {
            return Ok(());
        }
        self.discard_recording(st, &s.video_path).await?;
        (s.video_path, s.video_size) = Default::default();
        self.db.update(s, &["video_path", "video_size"]).await?;
        Ok(())
    }
}
