//! The X-ray of the files: each track is decoded once, in the background, to find those with something wrong. What else has to be known about
//! it (the volume, the fingerprint for the doubles, the waveform) is found out in the same pass.

use crate::doubles::{HUNTABLE, ONCE};
use crate::queue::{cues, is_voice};
use crate::{App, Noted, Result, refuse, said};
use data::{BroadcastConfig, Fault, Media, MediaXray};
use files::xray::{ABRUPT, BROKEN, KINDS, SILENCE};
use serde::Serialize;
use serde_json::json;
use std::collections::{BTreeMap, HashMap};
use std::path::Path;
use std::time::{Duration, Instant};
use store::Fail;

/// Of a waveform.
pub(crate) const POINTS: usize = 1600;
/// How often the processor is looked at, while it works.
const LOOK: Duration = Duration::from_secs(10);

/// How the search is going.
#[derive(Clone, Debug, Default, Serialize)]
pub struct Xrays {
    pub mode: String,
    pub done: i64,
    pub total: i64,
    /// Seconds. 0: nobody knows yet.
    pub left: f64,
    /// The processor has more urgent things to do.
    pub waiting: bool,
}

#[derive(Debug, Default)]
pub(crate) struct Ray {
    since: Option<Instant>,
    done: i64,
    waiting: bool,
}

/// A track with what was found in it.
#[derive(Clone, Debug, Default, Serialize)]
pub struct Rayed {
    #[serde(flatten)]
    pub media: Media,
    pub xray: MediaXray,
    /// What is left of it without the silence in the middle.
    pub play: Option<[f64; 2]>,
}

impl App {
    pub async fn xrays_of(&self, storage: i64) -> Result<Xrays> {
        let many = async |more: &str| self.db.value::<i64>(&format!("SELECT count(*) FROM media WHERE {HUNTABLE}{more}"), &[&storage]).await;
        let mode = self.db.value("SELECT xray FROM storage_locations WHERE id = $1", &[&storage]).await?;
        let mut x = Xrays { mode, total: many("").await?, done: many(" AND id IN (SELECT media_id FROM media_xrays)").await?, ..Default::default() };
        if let Some((since, done, waiting)) = self.rays.look(storage, |r| (r.since, r.done, r.waiting)) {
            x.waiting = waiting;
            if let Some(t) = since.filter(|_| x.done > done) {
                x.left = t.elapsed().as_secs_f64() / (x.done - done) as f64 * (x.total - x.done) as f64;
            }
        }
        Ok(x)
    }

    /// Turns the search on or off. It returns at once.
    pub async fn set_xrays(&self, storage: i64, mode: &str) -> Result<()> {
        self.db.run("UPDATE storage_locations SET xray = $2 WHERE id = $1", &[&storage, &mode]).await?;
        if !mode.is_empty() {
            let me = self.arc();
            tokio::spawn(async move { me.take_xrays(storage).await }); // not part of what the person did: there is nothing to put back
        }
        Ok(())
    }

    pub(crate) async fn resume_xrays(&self) -> Result<()> {
        for id in self.db.list::<i64>("SELECT id FROM storage_locations WHERE xray <> '' ORDER BY id", &[]).await? {
            self.take_xrays(id).await;
        }
        Ok(())
    }

    pub(crate) async fn take_xrays(&self, storage: i64) {
        let Some(turn) = self.rays.begin(storage) else { return };
        self.ray_all(storage, &turn).await.noted("the X-rays of the files");
    }

    async fn ray_all(&self, storage: i64, turn: &crate::going::Turn<'_, Ray>) -> Result<()> {
        let mode = async || self.db.value::<String>("SELECT xray FROM storage_locations WHERE id = $1", &[&storage]).await;
        let sql = format!("WHERE {HUNTABLE} AND id > $2 AND NOT EXISTS (SELECT 1 FROM media_xrays x WHERE x.media_id = media.id) ORDER BY id LIMIT 100");
        let mut last = 0i64;
        let mode = loop {
            let now = mode().await?;
            if now.is_empty() {
                return Ok(());
            }
            let ms = self.db.all::<Media>(&sql, &[&storage, &last]).await?;
            if ms.is_empty() {
                break now;
            }
            if turn.set(|r| r.since.is_none()) == Some(true) {
                let done = self.xrays_of(storage).await?.done;
                turn.set(|r| (r.since, r.done) = (Some(Instant::now()), done));
            }
            for (i, m) in ms.iter().enumerate() {
                loop {
                    let from = Instant::now();
                    while !self.calm() {
                        turn.set(|r| r.waiting = true);
                        tokio::time::sleep(Duration::from_secs(5)).await;
                        if mode().await?.is_empty() {
                            return Ok(());
                        }
                    }
                    // The wait says nothing about how long it takes.
                    turn.set(|r| {
                        r.since = r.since.map(|t| if r.waiting { t + from.elapsed() } else { t });
                        r.waiting = false;
                    });
                    if self.ray_one(m).await? {
                        break;
                    }
                }
                last = m.id;
                if i % 10 == 9 && mode().await?.is_empty() {
                    return Ok(());
                }
            }
            for s in self.storage_stations(storage).await {
                self.bus.tell(s, "media", &(), false);
            }
        };
        if mode == ONCE {
            self.db.run("UPDATE storage_locations SET xray = '' WHERE id = $1 AND xray = $2", &[&storage, &ONCE]).await?;
        }
        Ok(())
    }

    /// Stops halfway when the processor is needed for something else: then the answer is false.
    async fn ray_one(&self, m: &Media) -> Result<bool> {
        let needed = async {
            loop {
                tokio::time::sleep(LOOK).await;
                if !self.calm() {
                    return;
                }
            }
        };
        let start = Instant::now();
        tokio::select! {
            r = self.xray_now(m) => r?,
            () = needed => return Ok(false),
        };
        if !self.driver(m.storage_id).await?.is_local() {
            tokio::time::sleep(start.elapsed() / 2).await; // the connection breathes too
        }
        Ok(true)
    }

    /// Looks at one track. False: its file is gone.
    pub async fn xray_now(&self, m: &Media) -> Result<bool> {
        let _one = self.jobs.measuring.lock().await; // at a time in the whole server, together with the tempo and the doubles
        let d = self.driver(m.storage_id).await?;
        let p = match d.local(&m.path).await {
            Ok(p) => p,
            Err(_) if matches!(d.stat(&m.path).await, Err(Fail::Missing)) => return Ok(false), // the next scan of the library finds out
            Err(e) => return Err(e.into()),
        };
        self.examine(&mut m.clone(), &p, false).await?;
        Ok(true)
    }

    /// Whether somebody asked for the X-rays of these files, and this one has none yet.
    pub(crate) async fn wants_xray(&self, m: &Media) -> Result<bool> {
        let sql = "SELECT EXISTS (SELECT 1 FROM storage_locations WHERE id = $1 AND xray <> '' AND NOT EXISTS (SELECT 1 FROM media_xrays WHERE media_id = $2))";
        Ok(!is_voice(&m.path) && self.db.value::<bool>(sql, &[&m.storage_id, &m.id]).await?)
    }

    /// Decodes a track once, for everything that is still missing. Without an error, its X-ray is written.
    pub(crate) async fn examine(&self, m: &mut Media, p: &Path, analysis: bool) -> Result<files::Examined> {
        let sql = "SELECT EXISTS (SELECT 1 FROM storage_locations WHERE id = $1 AND doubles <> '' AND NOT EXISTS (SELECT 1 FROM media_sounds WHERE media_id = $2))";
        let hunted = (analysis || m.analyzed) && !is_voice(&m.path) && self.db.value::<bool>(sql, &[&m.storage_id, &m.id]).await?;
        let shape = self.waveform_path(&m.unique_id);
        let drawn = tokio::fs::try_exists(&shape).await.unwrap_or(false);
        let w = files::Wish { analysis, print: hunted.then(|| self.tmp(".print")), points: if drawn { 0 } else { POINTS } };
        let looked = files::examine(p, m.length, &w).await;
        let good = looked.is_ok();
        let x = looked.unwrap_or_else(|e| {
            tracing::info!(file = m.path, why = %e, "x-ray");
            files::Examined { faults: vec![files::xray::Fault::of(BROKEN)], ..Default::default() }
        });
        let place = |f: &files::xray::Fault| KINDS.iter().position(|k| *k == f.kind).map_or(0, |i| i as i64 + 1);
        let sql = "INSERT INTO media_xrays (media_id, faults, worst, as_is, codec, kbps, lossless, looked_at) VALUES ($1, $2::jsonb, $3, false, $4, $5, $6, now())
            ON CONFLICT (media_id) DO UPDATE SET faults = excluded.faults, worst = excluded.worst, codec = excluded.codec, kbps = excluded.kbps, lossless = excluded.lossless, looked_at = excluded.looked_at";
        let faults: Vec<Fault> = x.faults.iter().map(|f| Fault { kind: f.kind.into(), at: f.at, to: f.to, value: f.value, more: f.more.clone() }).collect();
        let worst = x.faults.iter().map(place).filter(|n| *n > 0).min().unwrap_or(0);
        self.db.run(sql, &[&m.id, &serde_json::to_value(&faults)?, &worst, &x.format.codec, &x.format.kbps, &x.format.lossless]).await?;
        if !x.wave.is_empty() {
            let _ = tokio::fs::write(&shape, serde_json::to_vec(&x.wave)?).await;
        }
        if hunted && good {
            if let Some(a) = &x.analysis {
                (m.auto_cue_in, m.auto_cue_out) = (Some(a.cue_in), Some(a.cue_out));
            }
            self.keep_sound(m, &x.print, Some(&x.format), x.top).await?;
        }
        Ok(x)
    }

    /// Lists the tracks with something wrong, the worst first.
    pub async fn rayed(&self, storage: i64, kind: &str, as_is: bool, offset: i64, limit: i64) -> Result<(Vec<Rayed>, i64)> {
        let has = json!([{"kind": kind}]);
        let from = "FROM media_xrays x JOIN media m ON m.id = x.media_id WHERE m.storage_id = $1 AND x.worst > 0 AND x.as_is = $2 AND ($3 = '' OR x.faults @> $4::jsonb)";
        let total = self.db.value(&format!("SELECT count(*) {from}"), &[&storage, &as_is, &kind, &has]).await?;
        let sql = format!("SELECT m.id {from} ORDER BY x.worst, lower(m.artist), lower(m.title), m.id OFFSET $5 LIMIT $6");
        let ids: Vec<i64> = self.db.list(&sql, &[&storage, &as_is, &kind, &has, &offset, &limit]).await?;
        let mut ms: HashMap<i64, Media> = self.db.all::<Media>("WHERE id = ANY($1)", &[&ids]).await?.into_iter().map(|m| (m.id, m)).collect();
        let xs = self.db.all::<MediaXray>("WHERE media_id = ANY($1)", &[&ids]).await?;
        let mut xs: HashMap<i64, MediaXray> = xs.into_iter().map(|x| (x.media_id, x)).collect();
        let list = ids.iter().filter_map(|id| {
            let (media, xray) = (Media { lyrics: String::new(), ..ms.remove(id)? }, xs.remove(id)?);
            Some(Rayed { play: longest(&media, &xray.faults), media, xray })
        });
        Ok((list.collect(), total))
    }

    /// How many tracks have each fault. The ones left as they are go under "as_is".
    pub async fn ray_counts(&self, storage: i64) -> Result<BTreeMap<String, i64>> {
        let sql = "SELECT f->>'kind', count(DISTINCT x.media_id) FROM media_xrays x JOIN media m ON m.id = x.media_id, jsonb_array_elements(x.faults) f
            WHERE m.storage_id = $1 AND x.worst > 0 AND NOT x.as_is GROUP BY 1 UNION ALL
            SELECT CASE WHEN x.as_is THEN 'as_is' ELSE 'all' END, count(*) FROM media_xrays x JOIN media m ON m.id = x.media_id WHERE m.storage_id = $1 AND x.worst > 0 GROUP BY x.as_is";
        Ok(self.db.rows(sql, &[&storage]).await?.iter().map(|r| (r.get(0), r.get(1))).collect())
    }

    /// Remembers that some tracks are fine like that, or that they are not after all.
    pub async fn leave_as_is(&self, storage: i64, ids: &[i64], as_is: bool) -> Result<u64> {
        let sql = "UPDATE media_xrays SET as_is = $3 WHERE media_id = ANY($2) AND media_id IN (SELECT id FROM media WHERE storage_id = $1)";
        Ok(self.db.run(sql, &[&storage, &ids, &as_is]).await?)
    }

    /// Does what can be done without touching the file: the points where a track begins and ends, or a fade.
    pub async fn mend(&self, m: &mut Media, kind: &str) -> Result<()> {
        let changed = || said!("these_tracks_changed_reload");
        let mut x = self.db.one::<MediaXray>("WHERE media_id = $1", &[&m.id]).await?.filter(|x| x.faults.iter().any(|f| f.kind == kind)).ok_or_else(changed)?;
        match kind {
            SILENCE => {
                let [from, to] = longest(m, &x.faults).ok_or_else(changed)?;
                (m.cue_in, m.cue_out) = (Some(from).filter(|v| *v > 0.0), Some(to));
                m.start_next = m.start_next.filter(|v| (from..=to).contains(v));
                self.db.update(m, &["cue_in", "cue_out", "start_next"]).await?;
            }
            ABRUPT => {
                m.fade_out = m.fade_out.filter(|v| *v > 0.0).or(Some(SOFTLY));
                self.db.update(m, &["fade_out"]).await?;
            }
            _ => refuse!("this_cannot_be_put_right"),
        }
        if x.faults.len() == 1 {
            x.as_is = true; // nothing else is wrong with it
            self.db.update(&mut x, &["as_is"]).await?;
        }
        Ok(())
    }
}

/// Seconds of silence that stay at the ends of the music.
const BREATH: f64 = 0.4;
/// Seconds of fade for a track that ends all of a sudden.
const SOFTLY: f64 = 4.0;

/// The longest piece of music between the silences. None: there are no silences.
pub fn longest(m: &Media, faults: &[Fault]) -> Option<[f64; 2]> {
    let (from, to) = cues(m, &BroadcastConfig { auto_cue: true, ..Default::default() });
    let (mut best, mut at, mut split) = ([0.0, 0.0], from, false);
    for (a, b) in faults.iter().filter(|f| f.kind == SILENCE).map(|f| (f.at, f.to)).chain([(to, to)]) {
        if a > to || b <= at && a < to {
            continue;
        }
        split |= b > a;
        if a - at > best[1] - best[0] {
            best = [at, a];
        }
        at = b;
    }
    if !split || best[1] <= best[0] {
        return None;
    }
    if best[0] > from {
        best[0] = (best[0] - BREATH).max(from);
    }
    if best[1] < to {
        best[1] = (best[1] + BREATH).min(to);
    }
    // Otherwise it was already done.
    (best != [from, to]).then(|| best.map(|v| (v * 100.0).round() / 100.0))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_longest_piece() {
        let hole = |at, to| Fault { kind: SILENCE.into(), at, to, ..Default::default() };
        let m = |length| Media { length, ..Default::default() };
        for (name, m, faults, want) in [
            ("no silence", m(200.0), vec![Fault { kind: files::xray::FAKE.into(), ..Default::default() }], None),
            ("a hidden track", m(600.0), vec![hole(240.0, 500.0)], Some([0.0, 240.4])),
            ("a word before the music", m(300.0), vec![hole(5.0, 20.0)], Some([19.6, 300.0])),
            ("two silences", Media { auto_cue_in: Some(1.0), auto_cue_out: Some(590.0), ..m(600.0) }, vec![hole(20.0, 40.0), hole(300.0, 400.0)], Some([39.6, 300.4])),
            ("already put right", Media { cue_out: Some(240.4), ..m(600.0) }, vec![hole(240.0, 500.0)], None),
        ] {
            assert_eq!(longest(&m, &faults), want, "{name}");
        }
    }
}
