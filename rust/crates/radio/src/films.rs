//! The camera of the host, and the video of a whole show, kept next to its recording. When the show is already going to a platform, keeping
//! it costs nothing: the same pictures are written to a file too.

use crate::engine::Engine;
use crate::leftover::{Kind, Leftover};
use crate::lives::SHOW;
use crate::{App, Noted, Result, other, safe_name, token};
use data::{LiveSession, Streamer};
use film::{Camera, Quality};
use std::path::PathBuf;
use std::process::Stdio;
use std::sync::Arc;
use std::time::{Duration, Instant};
use tokio::process::Command;
use tokio::time::sleep;

/// Bytes: below this the music needs the disk more.
const ROOM: u64 = 3 << 30;
/// Bytes: a video shorter than this is not worth keeping.
const SMALLEST: u64 = 1 << 20;

/// The video of the show on air.
pub(crate) struct Filmed {
    session: i64,
    pub quality: Quality,
    pub file: PathBuf,
    /// Somebody is already putting it in the storage.
    closing: bool,
}

impl Engine {
    /// The camera of the host who is live.
    pub fn camera(&self) -> Option<Arc<Camera>> {
        self.screen.s.lock().unwrap().camera.clone()
    }

    /// Is ready to receive what a host films.
    pub fn new_camera(&self, again: impl Fn() + Send + Sync + 'static) -> Arc<Camera> {
        let (st, held) = (self.st(), self.live().map_or(0.0, |l| l.held));
        let mut s = self.screen.s.lock().unwrap();
        if (s.delay_held - held).abs() > 0.1 {
            (s.delay, s.delay_held) = (0.0, held); // the last camera was measured with another reserve
        }
        let usual = st.broadcast.dj_buffer.max(0.5) + film::camera::USUAL_DELAY + held;
        Camera::new(if s.delay > 0.0 { s.delay } else { usual }, again)
    }

    /// Puts the camera of the host in the video. With None it takes away the one it had, unless another took its place.
    pub async fn film(self: &Arc<Self>, c: Option<Arc<Camera>>, was: Option<&Arc<Camera>>) {
        {
            let mut s = self.screen.s.lock().unwrap();
            if let Some(d) = was.map(|w| w.delay()).filter(|d| *d > 0.0) {
                s.delay = d;
            }
            if c.is_none() {
                let same = match (&s.camera, was) {
                    (Some(a), Some(b)) => Arc::ptr_eq(a, b),
                    (a, b) => a.is_none() && b.is_none(),
                };
                if !same {
                    return;
                }
                s.filmed = Some(Instant::now());
            }
            s.camera = c.clone();
            if let Some(v) = self.video() {
                v.film(c);
            }
        }
        self.sync_video().await;
    }

    /// Takes the camera away once what it filmed has been on air: the sound takes some seconds to get there, and without this a few words
    /// would never be seen.
    pub async fn film_ends(self: &Arc<Self>, c: &Arc<Camera>) {
        c.end();
        let until = Instant::now() + Duration::from_secs(15);
        while Instant::now() < until && c.left() > 0.0 && self.running() && self.camera().is_some_and(|x| Arc::ptr_eq(&x, c)) {
            sleep(Duration::from_millis(100)).await;
        }
        self.film(None, Some(c)).await;
        c.close();
    }

    // ------------------------------------------------------------ the video of a show

    /// Starts keeping the video of a live show, when the station wants it.
    pub(crate) async fn film_show(self: &Arc<Self>, session: i64) {
        if !self.st().video.keep_shows {
            return;
        }
        if crate::machine::disk(&self.app.cfg.data).is_some_and(|(free, ..)| free < ROOM) {
            tracing::warn!(station = self.id, "video of the show not kept: the disk is almost full");
            return;
        }
        let quality = self.show_quality().await;
        // When this program starts again in the middle of a show, there is one file for each time.
        let file = self.app.path("tmp").join(format!("show-{session}-{:013}-{}.mkv", data::Time::now().millis(), token(4)));
        self.screen.s.lock().unwrap().show = Some(Filmed { session, quality, file, closing: false });
        self.sync_video().await;
    }

    /// Closes the video of a show and puts it in the storage. The pictures are some seconds behind the sound.
    pub(crate) async fn keep_show(self: &Arc<Self>, show: &LiveSession) {
        {
            let mut s = self.screen.s.lock().unwrap();
            let Some(f) = s.show.as_mut().filter(|f| f.session == show.id && !f.closing) else { return };
            f.closing = true;
            self.app.leaving.filing(show.id);
        }
        sleep(Duration::from_secs(9)).await;
        self.screen.s.lock().unwrap().show.take_if(|f| f.session == show.id);
        self.sync_video().await;
        if let Some(v) = self.video() {
            let _ = tokio::task::spawn_blocking(move || v.wait(SHOW)).await;
        }
        self.put_show(show.id).await;
        self.app.leaving.filed(show.id);
    }

    /// Makes one video of the files of a show, and forgets them.
    async fn put_show(&self, session: i64) {
        let files = self.show_files(session).await;
        if files.is_empty() {
            return;
        }
        if let Err(e) = self.store_show(session, &files).await {
            tracing::error!(station = self.id, err = %e, "video of the show not saved");
        }
        for f in files {
            let _ = tokio::fs::remove_file(f).await;
        }
    }

    async fn show_files(&self, session: i64) -> Vec<PathBuf> {
        let (dir, start) = (self.app.path("tmp"), format!("show-{session}-"));
        let mut out = vec![];
        if let Ok(mut d) = tokio::fs::read_dir(dir).await {
            while let Ok(Some(f)) = d.next_entry().await {
                let name = f.file_name().to_string_lossy().into_owned();
                if name.starts_with(&start) && name.ends_with(".mkv") {
                    out.push(f.path());
                }
            }
        }
        out.sort();
        out
    }

    async fn store_show(&self, session: i64, files: &[PathBuf]) -> Result<()> {
        let mut size = 0;
        for f in files {
            size += tokio::fs::metadata(f).await?.len();
        }
        let db = &self.app.db;
        let Some(s) = db.get::<LiveSession>(session).await?.filter(|_| size >= SMALLEST) else { return Ok(()) };
        if s.ended_at.is_none() && s.started_at.ago() < 20.0 {
            return Ok(());
        }
        let Some(dj) = db.get::<Streamer>(s.streamer_id).await? else { return Ok(()) };
        let out = crate::transfer::Passing(files[0].with_extension("mp4"));
        let list = crate::transfer::Passing(files[0].with_extension("txt"));
        let mut c = Command::new("nice");
        c.args(["-n", "15", "ffmpeg", "-y", "-v", "error", "-protocol_whitelist", "file"]);
        match files {
            [one] => c.arg("-i").arg(one),
            all => {
                let names: String = all.iter().map(|f| format!("file '{}'\n", f.display())).collect();
                tokio::fs::write(&list.0, names).await?;
                c.args(["-f", "concat", "-safe", "0", "-i"]).arg(&list.0)
            }
        };
        c.args(["-c", "copy", "-movflags", "+faststart"]).arg(&out.0).stdin(Stdio::null()).kill_on_drop(true);
        let done = tokio::time::timeout(Duration::from_secs(3600), c.output()).await.map_err(|_| other("it takes too long"))??;
        if !done.status.success() {
            return Err(other(crate::clip(&String::from_utf8_lossy(&done.stderr), 300)));
        }
        let to = format!("{}/{}.mp4", safe_name(&dj.username), s.started_at.at(&self.zone()).strftime("%Y-%m-%d_%H-%M-%S"));
        self.app.keep(Leftover { station: self.id, session, kind: Kind::Video, to }, &out.0).await
    }
}

impl App {
    /// The videos of the shows that ended while this program was starting again: nobody else would look for them.
    pub(crate) async fn forgotten_shows(&self) {
        let quiet = |f: &std::fs::DirEntry| f.metadata().and_then(|m| m.modified()).is_ok_and(|t| t.elapsed().unwrap_or_default() > Duration::from_secs(120));
        let of = |f: std::fs::DirEntry| f.file_name().to_string_lossy().strip_prefix("show-").filter(|n| n.ends_with(".mkv"))?.split('-').next()?.parse().ok();
        let shows: std::collections::BTreeSet<i64> = std::fs::read_dir(self.path("tmp")).into_iter().flatten().flatten().filter(quiet).filter_map(of).collect();
        for id in shows {
            let Some(Some(s)) = self.db.get::<LiveSession>(id).await.noted("a show that is over") else { continue };
            if s.ended_at.is_some_and(|t| t.ago() > 120.0) && self.leaving.filing(id) {
                tracing::info!(station = s.station_id, show = id, "the video of a show was left behind");
                self.engine(s.station_id).put_show(id).await;
                self.leaving.filed(id);
            }
        }
    }
}
