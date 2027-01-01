//! A show writes its recording, its video and its voices in "tmp", with its number in their names. When the program ends in the middle of it,
//! for an update or a power cut, or when the disk or the storage have no room for them, they are still there: the next round takes them where
//! they belong.

use crate::leftover::Kind;
use crate::{App, Noted};
use data::LiveSession;
use std::collections::{BTreeMap, HashSet};
use std::path::{Path, PathBuf};
use std::time::Duration;

/// Who writes them may not have finished.
const QUIET: Duration = Duration::from_secs(120);

pub(crate) const fn prefix(k: Kind) -> &'static str {
    match k {
        Kind::Recording => "rec",
        Kind::Video => "show",
        Kind::Voices => "voices",
    }
}

fn of_a_show(name: &str) -> Option<(i64, Kind)> {
    let (what, rest) = name.split_once('-')?;
    let kind = [Kind::Recording, Kind::Video, Kind::Voices].into_iter().find(|k| prefix(*k) == what)?;
    Some((rest.split_once('-')?.0.parse().ok()?, kind))
}

/// What the shows left in a folder, in the order in which it was written.
fn left(dir: &Path) -> BTreeMap<(i64, Kind), Vec<PathBuf>> {
    let mut out: BTreeMap<_, Vec<PathBuf>> = BTreeMap::new();
    for f in std::fs::read_dir(dir).into_iter().flatten().flatten() {
        if let Some(x) = of_a_show(&f.file_name().to_string_lossy()) {
            out.entry(x).or_default().push(f.path());
        }
    }
    out.values_mut().for_each(|l| l.sort());
    out
}

/// How long ago something was written in it.
pub(crate) fn age(p: &Path) -> Duration {
    let inside = std::fs::read_dir(p).into_iter().flatten().flatten().map(|f| f.path());
    let of = |p: &Path| p.metadata().and_then(|m| m.modified()).ok().map(|t| t.elapsed().unwrap_or_default());
    inside.chain([p.into()]).filter_map(|p| of(&p)).min().unwrap_or_default()
}

pub(crate) fn remove(p: &Path) {
    let _ = if p.is_dir() { std::fs::remove_dir_all(p) } else { std::fs::remove_file(p) };
}

/// Throws away what is temporary, except what the shows left.
pub(crate) fn empty(dir: &Path) {
    for f in std::fs::read_dir(dir).into_iter().flatten().flatten().filter(|f| of_a_show(&f.file_name().to_string_lossy()).is_none()) {
        remove(&f.path());
    }
}

impl App {
    /// All that is left of a show, of one kind.
    pub(crate) fn left_of(&self, session: i64, kind: Kind) -> Vec<PathBuf> {
        left(&self.path("tmp")).remove(&(session, kind)).unwrap_or_default()
    }

    /// Takes to the storage what nobody else is going to. A show that its DJ can still go on with waits for the end.
    pub(crate) async fn rescue(&self) {
        let all = left(&self.path("tmp"));
        if all.is_empty() {
            return;
        }
        let open = self.open_shows();
        for ((id, kind), files) in all {
            if open.contains(&id) || files.iter().any(|f| age(f) < QUIET) {
                continue;
            }
            let Some(s) = self.db.get::<LiveSession>(id).await.noted("what a show left behind") else { continue };
            let Some(s) = s else {
                files.iter().for_each(|f| remove(f)); // somebody has deleted it
                continue;
            };
            if s.ended_at.is_none_or(|t| t.ago() < QUIET.as_secs_f64()) || !self.leaving.filing(id, kind) {
                continue;
            }
            tracing::info!(station = s.station_id, show = id, ?kind, "a show had left something behind");
            let e = self.engine(s.station_id);
            match kind {
                Kind::Recording => {
                    for f in files {
                        let _ = e.save_recording(id, s.streamer_id, f).await; // it has said why
                    }
                }
                Kind::Video => e.put_show(id).await,
                Kind::Voices => e.put_voices(id).await,
            }
            self.leaving.filed(id, kind);
        }
    }

    /// The ones over a shaky line that have given a sign of life in the last minutes.
    fn open_shows(&self) -> HashSet<i64> {
        let busy: HashSet<String> = self.lines.lock().unwrap().keys().cloned().collect();
        crate::line::open(&self.path("lines"), |id| busy.contains(id))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn what_a_show_leaves() {
        let d = tempfile::tempdir().unwrap();
        let put = |name: &str| {
            let p = d.path().join(name);
            std::fs::create_dir_all(p.parent().unwrap()).unwrap();
            std::fs::write(p, "x").unwrap();
        };
        ["rec-7-123.mp3", "show-7-123.mkv", "voices-8-x/01 Ada.ogg", "show-7.mp4", "line-abc.mp3", "other", "made-7-1.mp3", "a/b"].into_iter().for_each(put);
        empty(d.path());
        let l = left(d.path());
        assert_eq!(l.keys().copied().collect::<Vec<_>>(), [(7, Kind::Recording), (7, Kind::Video), (8, Kind::Voices)]);
        assert_eq!(std::fs::read_dir(d.path()).unwrap().count(), 3, "the rest has to go");
        assert!(age(&l[&(8, Kind::Voices)][0]) < Duration::from_secs(60));
    }
}
