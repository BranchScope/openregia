//! What a show leaves behind: its recording, its video, the voices one by one. It goes to the storage of the recordings, which may be on
//! the internet and not answer, or take an hour. Until it has arrived the file waits here, on this disk, also through a restart.

use crate::{App, Noted, Result, token};
use data::{LiveSession, Row};
use serde::{Deserialize, Serialize};
use std::collections::{HashMap, HashSet};
use std::path::{Path, PathBuf};
use std::sync::Mutex;
use std::time::{Duration, Instant, SystemTime};

pub(crate) const FOLDER: &str = "waiting";

#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub(crate) enum Kind {
    Recording,
    Video,
    Voices,
}

#[derive(Clone, Debug, PartialEq, Eq, Hash, Serialize, Deserialize)]
pub(crate) struct Leftover {
    pub station: i64,
    pub session: i64,
    pub kind: Kind,
    pub to: String,
}

/// The ones on their way.
#[derive(Default)]
pub(crate) struct Leaving(Mutex<Going>);

#[derive(Default)]
struct Going {
    now: HashSet<Leftover>,
    /// Since when.
    failed: HashMap<Leftover, Instant>,
    /// The shows whose video is being put together.
    films: HashSet<i64>,
    /// And those whose sound is.
    sounds: HashSet<i64>,
}

impl Leaving {
    /// False: somebody is doing it already.
    pub(crate) fn filing(&self, session: i64) -> bool {
        self.0.lock().unwrap().films.insert(session)
    }

    pub(crate) fn filed(&self, session: i64) {
        self.0.lock().unwrap().films.remove(&session);
    }

    pub(crate) fn sounding(&self, session: i64, on: bool) {
        let l = &mut self.0.lock().unwrap().sounds;
        if on {
            l.insert(session)
        } else {
            l.remove(&session)
        };
    }

    /// Those that the storage has not wanted for a few minutes. One that is taking a long time to go up is fine.
    pub(crate) fn stuck(&self) -> usize {
        self.0.lock().unwrap().failed.values().filter(|t| t.elapsed() > Duration::from_secs(300)).count()
    }
}

/// Every file waits next to a few words about it.
fn both(n: &Path) -> (PathBuf, PathBuf) {
    let of = |x: &str| PathBuf::from(format!("{}.{x}", n.display()));
    (of("json"), of("file"))
}

fn forget(names: &[PathBuf]) {
    for (words, file) in names.iter().map(|n| both(n)) {
        let _ = (std::fs::remove_file(file), std::fs::remove_file(words));
    }
}

/// The files that have not arrived yet: their names without the ending, from the oldest.
fn waiting(dir: &Path) -> HashMap<Leftover, Vec<PathBuf>> {
    let mut names: Vec<PathBuf> =
        std::fs::read_dir(dir).into_iter().flatten().flatten().map(|f| f.path()).filter(|p| p.extension().is_some_and(|e| e == "json")).collect();
    names.sort();
    let mut out: HashMap<Leftover, Vec<PathBuf>> = HashMap::new();
    for p in names {
        let n = p.with_extension("");
        let Some(x) = std::fs::read(&p).ok().and_then(|b| serde_json::from_slice(&b).ok()) else { continue };
        if both(&n).1.exists() {
            out.entry(x).or_default().push(n);
        } else if p.metadata().and_then(|m| m.modified()).is_ok_and(|t| t.elapsed().unwrap_or_default() > Duration::from_secs(3600)) {
            forget(&[n]); // cut by a sudden stop
        }
    }
    out
}

impl App {
    /// Takes a file, and sends it to the storage. An error means that it could not even stay here.
    pub(crate) async fn keep(&self, x: Leftover, file: &Path) -> Result<()> {
        let since = SystemTime::now().duration_since(SystemTime::UNIX_EPOCH).unwrap_or_default().as_nanos();
        let n = self.path(FOLDER).join(format!("{since:019}-{}", token(4))); // the order of the names is the one of arrival
        let (words, there) = both(&n);
        let stay = async {
            tokio::fs::create_dir_all(self.path(FOLDER)).await?;
            tokio::fs::write(&words, serde_json::to_vec(&x)?).await?;
            tokio::fs::rename(file, &there).await
        };
        if let Err(e) = stay.await {
            // A disk without room, perhaps: the storage may have some.
            forget(&[n]);
            return self.put_away(&x, file).await.inspect_err(|_| tracing::error!(err = %e, "a recording cannot wait here"));
        }
        if let Err(e) = self.send_away(&x).await {
            tracing::warn!(station = x.station, kind = ?x.kind, err = %e, "the storage of the recordings does not answer: they wait here");
        }
        Ok(())
    }

    /// Takes one thing to the storage, and tells whether it has left. If more than one version of it is waiting, the last one is the good one.
    async fn send_away(&self, x: &Leftover) -> Result<bool> {
        if !self.leaving.0.lock().unwrap().now.insert(x.clone()) {
            return Ok(false); // the next round comes back for the new one
        }
        let done = self.try_send(x).await;
        let mut l = self.leaving.0.lock().unwrap();
        l.now.remove(x);
        if done.is_ok() {
            l.failed.remove(x);
        } else {
            l.failed.entry(x.clone()).or_insert_with(Instant::now);
        }
        done
    }

    async fn try_send(&self, x: &Leftover) -> Result<bool> {
        let Some(list) = waiting(&self.path(FOLDER)).remove(x) else { return Ok(false) };
        // If it is not there, somebody has deleted the show.
        if self.db.count::<LiveSession>("WHERE id = $1 AND station_id = $2", &[&x.session, &x.station]).await? > 0 {
            self.put_away(x, &both(&list[list.len() - 1]).1).await?;
        }
        forget(&list);
        Ok(true)
    }

    async fn put_away(&self, x: &Leftover, file: &Path) -> Result<()> {
        let size = tokio::fs::metadata(file).await?.len() as i64;
        self.driver(self.engine(x.station).st().recordings_storage_id).await?.put(&x.to, file).await?;
        let (path, bytes) = match x.kind {
            Kind::Recording => ("recording_path", "recording_size"),
            Kind::Video => ("video_path", "video_size"),
            Kind::Voices => ("voices_path", "voices_size"),
        };
        let was = |r: &Row| r.get::<_, String>(0);
        let sql = format!("UPDATE live_sessions n SET {path} = $2, {bytes} = $3 FROM live_sessions o WHERE n.id = $1 AND o.id = n.id RETURNING o.recording_path");
        let first = self.db.rows(&sql, &[&x.session, &x.to, &size]).await?.first().map(was).ok_or(crate::Error::Missing)?.is_empty();
        self.bus.tell(x.station, "live", &(), false);
        if let Some(l) = self.db.get::<LiveSession>(x.session).await? {
            let waits = self.clean_arrived(&l, x.kind, first).await.noted("a recording was not cleaned").unwrap_or_default();
            if x.kind == Kind::Recording && first && !waits {
                self.recorded(&l).await;
            }
        }
        Ok(())
    }

    /// Does what the station wants to happen with a new recording.
    pub(crate) async fn recorded(&self, l: &LiveSession) {
        self.publish_live(l).await;
        self.automate(l.station_id, "recording", None, Some(l)).await;
    }

    /// Whether the recording or the voices of a show are still on their way.
    pub(crate) fn sound_coming(&self, session: i64) -> bool {
        self.leaving.0.lock().unwrap().sounds.contains(&session) || self.waits(session, Kind::Recording) || self.waits(session, Kind::Voices)
    }

    /// Whether something of a show has not arrived yet.
    pub(crate) fn waits(&self, session: i64, kind: Kind) -> bool {
        waiting(&self.path(FOLDER)).keys().any(|x| x.session == session && x.kind == kind)
    }

    /// Whether a show that is over still misses some of its files.
    pub(crate) fn still_coming(&self, session: i64) -> bool {
        let busy = {
            let l = self.leaving.0.lock().unwrap();
            l.films.contains(&session) || l.sounds.contains(&session)
        };
        busy || [Kind::Recording, Kind::Video, Kind::Voices].into_iter().any(|k| self.waits(session, k))
    }

    /// Tries again.
    pub(crate) async fn send_waiting(&self) {
        self.forgotten_shows().await;
        let mut list: Vec<(Leftover, Vec<PathBuf>)> = waiting(&self.path(FOLDER)).into_iter().collect();
        list.sort_by(|a, b| a.1[0].cmp(&b.1[0]));
        let mut closed = HashSet::new(); // the stations whose storage still does not answer
        for (x, _) in list {
            if closed.contains(&x.station) {
                continue;
            }
            let left = self.send_away(&x).await;
            if left.is_err() {
                closed.insert(x.station);
            } else if left.noted("what waits for the storage") == Some(true) {
                tracing::info!(station = x.station, file = x.to, "what was waiting for the storage has left");
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn who_waits() {
        let dir = tempfile::tempdir().unwrap();
        assert!(waiting(&dir.path().join("nothing")).is_empty());
        let of = |session, kind, to: &str| Leftover { station: 1, session, kind, to: to.into() };
        let put = |name: &str, x: &Leftover, file: bool| {
            let (a, b) = both(&dir.path().join(name));
            std::fs::write(&a, serde_json::to_vec(x).unwrap()).unwrap();
            if file {
                std::fs::write(b, "x").unwrap();
            }
            a
        };
        let rec = of(7, Kind::Recording, "mary/a.mp3");
        // As 1.10 writes it: what waits is not lost on the way to this version.
        assert_eq!(serde_json::to_string(&rec).unwrap(), r#"{"station":1,"session":7,"kind":"recording","to":"mary/a.mp3"}"#);
        put("2-b", &rec, true);
        put("1-a", &rec, true);
        put("3-c", &of(7, Kind::Video, "mary/a.mp4"), true);
        let new = put("4-d", &of(8, Kind::Recording, "mary/b.mp3"), false); // it has just been written: its file is about to come
        let old = put("5-e", &of(9, Kind::Recording, "mary/c.mp3"), false);
        std::fs::File::options().write(true).open(&old).unwrap().set_modified(SystemTime::now() - Duration::from_secs(7200)).unwrap();
        let w = waiting(dir.path());
        assert_eq!(w.len(), 2, "{w:?}");
        assert_eq!(w[&rec], [dir.path().join("1-a"), dir.path().join("2-b")]);
        assert!(new.exists(), "too early to give up on it");
        assert!(!old.exists(), "nothing is behind it");
        forget(&w[&rec]);
        assert_eq!(waiting(dir.path()).len(), 1);
    }

    #[test]
    fn a_while() {
        let l = Leaving::default();
        assert_eq!(l.stuck(), 0);
        let Some(long) = Instant::now().checked_sub(Duration::from_secs(3600)) else { return };
        let x = |session| Leftover { station: 1, session, kind: Kind::Video, to: "a".into() };
        l.0.lock().unwrap().failed = [(x(1), Instant::now()), (x(2), long)].into();
        assert_eq!(l.stuck(), 1);
    }
}
