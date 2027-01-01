//! The cleaned copy of a recording is made by a program apart (openregia clean), behind everything else: one at a time, never while somebody
//! is live or the processor has other things to do. Then it stops where it is, and goes on later.

use crate::leftover::Kind;
use crate::trial::gb;
use crate::{App, Noted, Result, other, refuse, said, text};
use base::Time;
use clean::{Job, Report};
use data::{LiveSession, Station};
use serde::Serialize;
use std::path::{Path, PathBuf};
use std::process::Stdio;
use std::sync::{Arc, Mutex, Weak};
use std::time::Duration;
use tokio::io::{AsyncBufReadExt, AsyncReadExt, AsyncWriteExt, BufReader};
use tokio::sync::{MutexGuard, Notify};
use tokio::time::{MissedTickBehavior, interval_at, sleep, timeout};

const LOOK: Duration = Duration::from_secs(5);
/// Hours: beyond, it would take too much memory.
const LONG: f64 = 6.0;
/// Percent of the processor taken by everything else.
const BUSY: f64 = 70.0;
/// Seconds after which a recording that waits is published as it is.
const LATE: f64 = 6.0 * 3600.0;
/// How long the voices of a show may take to come after it.
const VOICES: f64 = 60.0;

const WORKING: &str = "working";
const WAITING: &str = "waiting";
const COLUMNS: [&str; 6] = ["clean_path", "clean_size", "clean_way", "clean_state", "clean_error", "clean_used"];

#[derive(Default)]
pub(crate) struct Cleaning {
    now: Mutex<Option<Now>>,
    /// Somebody has asked for one.
    wanted: Arc<Notify>,
}

/// The one being made.
struct Now {
    recording: i64,
    done: f64,
    paused: bool,
    stop: Arc<Notify>,
}

/// How the cleaned copy of a recording is going.
#[derive(Serialize)]
pub struct Cleaned {
    /// none, waiting, working, ready, error
    pub status: String,
    pub progress: f64,
    /// Something more urgent is going on.
    pub paused: bool,
    pub error: String,
}

impl App {
    pub fn cleaning_of(&self, l: &LiveSession) -> Cleaned {
        let status = match &*l.clean_state {
            "" if l.clean_path.is_empty() => "none",
            "" => "ready",
            s => s,
        };
        let now = self.cleaning.now.lock().unwrap();
        let (progress, paused) = now.as_ref().filter(|n| n.recording == l.id && status == WORKING).map_or((0.0, false), |n| (n.done, n.paused));
        Cleaned { status: status.into(), progress, paused, error: l.clean_error.clone() }
    }

    /// Asks for the cleaned copy of a recording.
    pub async fn clean_recording(&self, l: &LiveSession) -> Result<()> {
        if l.recording_path.is_empty() {
            refuse!("this_show_was_not_recorded");
        }
        let sql = "UPDATE live_sessions SET clean_state = 'waiting', clean_error = '' WHERE id = $1 AND coalesce(clean_state, '') NOT IN ('waiting', 'working')";
        if self.db.run(sql, &[&l.id]).await? == 0 {
            refuse!("wait_until_the_file_is_ready");
        }
        self.cleaning.wanted.notify_one();
        Ok(())
    }

    /// Called when a recording or its voices have reached the storage. It tells whether what the station does with a new recording has to wait
    /// for the cleaned copy.
    pub(crate) async fn clean_arrived(&self, l: &LiveSession, kind: Kind, first: bool) -> Result<bool> {
        let mode = self.engine(l.station_id).st().broadcast.clean_recordings.clone();
        let again = !l.clean_state.is_empty() || !l.clean_path.is_empty(); // there is more than when it was made
        if kind == Kind::Video || !again && (mode.is_empty() || kind != Kind::Recording) {
            return Ok(false);
        }
        let wait = kind == Kind::Recording && first && mode == "use";
        let sql = "UPDATE live_sessions SET clean_state = 'waiting', clean_error = '', clean_first = coalesce(clean_first, false) OR $2 WHERE id = $1";
        self.db.run(sql, &[&l.id, &wait]).await?;
        self.stop_cleaning(l.id);
        self.cleaning.wanted.notify_one();
        Ok(wait)
    }

    /// Leaves a copy halfway.
    fn stop_cleaning(&self, recording: i64) {
        if let Some(n) = self.cleaning.now.lock().unwrap().as_ref().filter(|n| n.recording == recording) {
            n.stop.notify_one();
        }
    }

    async fn clean_next(&self, list: Vec<LiveSession>) {
        // When the server never has time to spare, they are published as they are.
        for l in list.iter().filter(|l| l.clean_first && l.ended_at.is_some_and(|t| t.ago() > LATE)) {
            self.clean_is_over(l).await;
        }
        if !self.spare() {
            return;
        }
        for mut l in list {
            let st = self.engine(l.station_id).st();
            let coming = l.voices_path.is_empty() && st.broadcast.record_voices && l.ended_at.is_some_and(|t| t.ago() < VOICES);
            if coming || self.sound_coming(l.id) {
                continue;
            }
            let Ok(turn) = self.clips.turn.try_lock() else { return }; // whoever is writing down the words finishes first
            if let Err(e) = self.clean_one(&st, &mut l, turn).await {
                tracing::warn!(recording = l.id, err = %e, "recording not cleaned");
                let sql = "UPDATE live_sessions SET clean_state = 'error', clean_error = $2 WHERE id = $1 AND clean_state = 'working'";
                self.db.run(sql, &[&l.id, &e.pack()]).await.noted("a recording was not cleaned");
            }
            self.bus.tell(l.station_id, "live", &(), false);
            if let Ok(Some(l)) = self.db.get::<LiveSession>(l.id).await
                && l.clean_state != WAITING
            {
                self.clean_is_over(&l).await;
            }
            return;
        }
    }

    /// Lets go what was waiting, whether there is a cleaned copy or not.
    async fn clean_is_over(&self, l: &LiveSession) {
        let waited = self.db.run("UPDATE live_sessions SET clean_first = false WHERE id = $1 AND clean_first", &[&l.id]).await;
        if waited.noted("a recording that waited").unwrap_or(0) > 0 {
            self.recorded(l).await;
        }
    }

    /// Whether the server has nothing better to do.
    pub(crate) fn spare(&self) -> bool {
        !self.on_show() && self.calm()
    }

    /// Whether there is processor left for what can wait.
    pub(crate) fn calm(&self) -> bool {
        !self.passive() && self.vitals.cannot_wait() < BUSY
    }

    /// Makes one. `turn` is the one of the heavy works.
    async fn clean_one<'a>(&'a self, st: &Station, l: &mut LiveSession, turn: MutexGuard<'a, ()>) -> Result<()> {
        let begin = "UPDATE live_sessions SET clean_state = 'working', clean_error = '' WHERE id = $1 AND recording_path <> ''";
        if self.db.run(begin, &[&l.id]).await? == 0 {
            return Ok(());
        }
        self.bus.tell(l.station_id, "live", &(), false);
        let stop = Arc::new(Notify::new());
        *self.cleaning.now.lock().unwrap() = Some(Now { recording: l.id, done: 0.0, paused: false, stop: stop.clone() });
        let _over = Over(self);

        let dir = crate::clips::Folder(self.path("tmp").join(format!("clean-{}", l.id)));
        let _ = tokio::fs::remove_dir_all(&dir.0).await;
        tokio::fs::create_dir_all(&dir.0).await?;
        let src = self.near(l, &l.recording_path).await?;
        let (length, f) = (files::probe(&src.path).await?.duration, files::format_of(&src.path).await?);
        if length > LONG * 3600.0 {
            return Err(said!("recordings_over_n_hours_are_not_cleaned", "n" = LONG));
        }
        let (need, free) = ((length * 160_000.0) as u64 + (l.voices_size + 2 * l.recording_size) as u64 + 500_000_000, self.free_disk());
        if free < need {
            return Err(said!("cleaning_needs_n_gb_free", "n" = gb(need), "free" = gb(free)));
        }
        let out = dir.0.join(format!("clean.{}", f.ending()));
        let mut job = Job { mix: src.path.clone(), length, out: out.clone(), encoder: f.encoder(), dir: dir.0.clone(), voices: vec![] };
        if !l.voices_path.is_empty() {
            match self.unzip_voices(l, &dir.0).await {
                Ok(v) => job.voices = v,
                // The recording alone is better than nothing.
                Err(e) => tracing::warn!(recording = l.id, err = %e, "the voices of a show cannot be opened"),
            }
        }
        let Some(r) = self.clean_apart(&job, turn, &stop).await? else { return Ok(()) };

        let size = tokio::fs::metadata(&out).await?.len() as i64;
        let d = self.driver(st.recordings_storage_id).await?;
        let to = format!("{}-clean-{}.{}", Path::new(&l.recording_path).with_extension("").display(), text::base36(Time::now().unix() as u64), f.ending());
        d.put(&to, &out).await?;
        // It may have been deleted in the meantime, or there is more to clean.
        let sql = "UPDATE live_sessions n SET clean_path = $3, clean_size = $4, clean_way = $5, clean_state = '', clean_used = coalesce(n.clean_used, false) OR coalesce(n.clean_first, false)
            FROM live_sessions o WHERE n.id = $1 AND o.id = n.id AND n.clean_state = 'working' AND n.recording_path = $2 RETURNING coalesce(o.clean_path, '')";
        let old = match self.db.rows(sql, &[&l.id, &l.recording_path, &to, &size, &r.way]).await {
            Ok(rows) if !rows.is_empty() => rows[0].get::<_, String>(0),
            not => {
                let _ = d.delete(&to).await;
                return Ok(not.map(|_| ())?);
            }
        };
        if !old.is_empty() {
            let _ = d.delete(&old).await;
        }
        if let Some(l) = self.db.get::<LiveSession>(l.id).await? {
            self.edit_again(&l);
        }
        tracing::info!(recording = l.id, way = r.way, voices = r.used, talk = r.talk as i64, "recording cleaned");
        Ok(())
    }

    /// Makes the edited copy again, from the sound that is used now.
    fn edit_again(&self, l: &LiveSession) {
        if !l.edited_path.is_empty() && !l.cuts.is_empty() {
            self.edit(l, l.cuts.clone()).noted("a recording was not edited again");
        }
    }

    /// Runs the program, and stops it for as long as there is something more urgent. None: somebody does not want it anymore.
    async fn clean_apart<'a>(&'a self, job: &Job, turn: MutexGuard<'a, ()>, stop: &Notify) -> Result<Option<Report>> {
        let mut c = tokio::process::Command::new("nice");
        c.args(["-n", "19"]).arg(std::env::current_exe()?).arg("clean").process_group(0);
        let mut c = c.stdin(Stdio::piped()).stdout(Stdio::piped()).stderr(Stdio::piped()).spawn()?;
        let all = Group(c.id().and_then(|id| rustix::process::Pid::from_raw(id as i32)).ok_or_else(|| other("it is already over"))?);
        let (Some(mut to), Some(out), Some(mut err)) = (c.stdin.take(), c.stdout.take(), c.stderr.take()) else { return Err(other("no pipes")) };
        let wrong = tokio::spawn(async move {
            let mut b = vec![];
            let _ = (&mut err).take(2000).read_to_end(&mut b).await;
            let _ = tokio::io::copy(&mut err, &mut tokio::io::sink()).await;
            String::from_utf8_lossy(&b).trim().to_string()
        });
        let _ = to.write_all(&serde_json::to_vec(job)?).await; // if it is gone, it says why
        drop(to);

        let show = |done: Option<f64>, paused: bool| {
            if let Some(n) = self.cleaning.now.lock().unwrap().as_mut() {
                (n.done, n.paused) = (done.unwrap_or(n.done), paused);
            }
        };
        let (mut turn, mut worked, most) = (Some(turn), 0.0, 600.0 + job.length * 4.0);
        let (mut lines, mut report) = (BufReader::new(out).lines(), None);
        let mut look = interval_at(tokio::time::Instant::now() + LOOK, LOOK);
        look.set_missed_tick_behavior(MissedTickBehavior::Delay);
        loop {
            tokio::select! {
                l = lines.next_line() => {
                    let Ok(Some(l)) = l else { break };
                    match l.parse() {
                        Ok(p) => show(Some(p), turn.is_none()),
                        Err(_) => report = serde_json::from_str(&l).ok(),
                    }
                }
                _ = look.tick() => {
                    match (turn.is_some(), self.spare()) {
                        (true, false) => {
                            if all.send(rustix::process::Signal::STOP) {
                                turn = None;
                            }
                        }
                        (false, true) => {
                            turn = self.clips.turn.try_lock().ok();
                            if turn.is_some() {
                                all.send(rustix::process::Signal::CONT);
                            }
                        }
                        (true, true) => worked += LOOK.as_secs_f64(),
                        (false, false) => {}
                    }
                    if worked > most {
                        return Err(said!("it_took_too_long"));
                    }
                    show(None, turn.is_none());
                }
                _ = stop.notified() => return Ok(None),
            }
        }
        let done = c.wait().await?;
        match report {
            Some(r) if done.success() => Ok(Some(r)),
            _ => Err(other(format!("{done}: {}", crate::short(&wrong.await.unwrap_or_default(), 300)))),
        }
    }

    /// Takes out of the archive of a show the voices one by one.
    async fn unzip_voices(&self, l: &LiveSession, dir: &Path) -> Result<Vec<PathBuf>> {
        let (from, dir, most) = (self.near(l, &l.voices_path).await?, dir.to_path_buf(), l.voices_size as u64 * 2);
        let work = move || {
            let mut z = zip::ZipArchive::new(std::fs::File::open(&from.path)?).map_err(other)?;
            let mut out = vec![];
            for i in 0..z.len() {
                let mut f = z.by_index(i).map_err(other)?;
                let name = f.name().map_err(other)?.to_string();
                if !files::is_audio(&name) || f.size() > most {
                    continue;
                }
                let (to, size) = (dir.join(format!("voice-{i}.{}", files::ending(&name))), f.size());
                std::io::copy(&mut std::io::Read::take(&mut f, size), &mut std::fs::File::create(&to)?)?;
                out.push(to);
            }
            Ok(out)
        };
        tokio::task::spawn_blocking(work).await.map_err(other)?
    }

    /// Chooses between the recording and its cleaned copy: for the podcasts, the short videos, the downloads.
    pub async fn use_clean(&self, l: &mut LiveSession, on: bool) -> Result<()> {
        if on && l.clean_path.is_empty() {
            refuse!("there_is_no_cleaned_copy");
        }
        if l.clean_used == on {
            return Ok(());
        }
        if self.edit_of(l.id).busy() {
            refuse!("wait_until_the_file_is_ready");
        }
        l.clean_used = on;
        self.db.update(l, &["clean_used"]).await?;
        self.edit_again(l);
        Ok(())
    }

    /// Deletes the cleaned copy of a recording, or stops making it.
    pub async fn forget_clean(&self, st: &Station, l: &mut LiveSession) -> Result<()> {
        if l.clean_path.is_empty() && l.clean_state.is_empty() {
            return Ok(());
        }
        let (old, used) = (std::mem::take(&mut l.clean_path), l.clean_used);
        (l.clean_size, l.clean_way, l.clean_state, l.clean_error, l.clean_used) = Default::default();
        self.db.update(l, &COLUMNS).await?;
        self.stop_cleaning(l.id);
        if !old.is_empty() {
            self.driver(st.recordings_storage_id).await?.delete(&old).await?;
            if used {
                self.edit_again(l);
            }
        }
        Ok(())
    }
}

struct Over<'a>(&'a App);

impl Drop for Over<'_> {
    fn drop(&mut self) {
        *self.0.cleaning.now.lock().unwrap() = None;
    }
}

/// The program with its decoders. It ends with whoever holds it.
struct Group(rustix::process::Pid);

impl Group {
    fn send(&self, s: rustix::process::Signal) -> bool {
        rustix::process::kill_process_group(self.0, s).is_ok()
    }
}

impl Drop for Group {
    fn drop(&mut self) {
        self.send(rustix::process::Signal::KILL);
    }
}

/// Makes the copies that somebody asked for, as long as the program is there.
pub(crate) async fn keep(me: Weak<App>) {
    let Some(wanted) = me.upgrade().map(|a| a.cleaning.wanted.clone()) else { return };
    while let Some(a) = me.upgrade() {
        let list = a.db.all::<LiveSession>("WHERE clean_state IN ('waiting', 'working') ORDER BY id", &[]).await;
        if list.as_ref().is_ok_and(Vec::is_empty) {
            drop(a);
            let _ = timeout(Duration::from_secs(3600), wanted.notified()).await;
            continue;
        }
        if let Some(l) = list.noted("the recordings to clean") {
            let _ = tokio::spawn(async move { a.clean_next(l).await }).await; // a fault stays there
        }
        sleep(LOOK).await;
    }
}
