//! The playlists copied in memory: the dress rehearsal takes tracks from here, and the real ones stay where they are.

use crate::airplay::{Tuned, tuned};
use crate::plan::{Shelf, Track, Want};
use crate::queue::{TRACK, aged_track};
use crate::{Engine, Result};
use async_trait::async_trait;
use data::{Playlist, Time, kind};
use rand::Rng;
use rand::rngs::StdRng;
use rand::seq::SliceRandom;
use std::collections::HashMap;
use std::sync::{Arc, Mutex};

pub(crate) struct Draft(Mutex<(HashMap<i64, Vec<Row>>, StdRng)>);

#[derive(Clone, Debug, Default)]
pub(crate) struct Row {
    pub item: Track,
    pub position: i64,
    pub shuffle: i64,
    pub pending: bool,
}

fn sort(l: &mut [Row], sequential: bool) {
    l.sort_by_key(|r| (if sequential { r.position } else { r.shuffle }, r.item.row));
}

impl Draft {
    pub async fn read(e: &Engine, pls: &[Playlist], luck: StdRng, t: Option<Tuned>) -> Result<Arc<Draft>> {
        let ids: Vec<i64> = pls.iter().map(|p| p.id).collect();
        let (cols, joins) = if t.is_some() { tuned("$2", "$3") } else { (", to_timestamp(0), 0::float8".into(), String::new()) };
        let sql = format!(
            "SELECT {TRACK}{cols}, pm.playlist_id, pm.position::bigint, pm.shuffle_pos::bigint, pm.pending FROM playlist_media pm JOIN media m ON m.id = pm.media_id {joins}
			WHERE pm.playlist_id = ANY ($1) AND m.length > 0"
        );
        let rows = match t {
            Some(t) => e.app.db.rows(&sql, &[&ids, &t.station, &t.from]).await?,
            None => e.app.db.rows(&sql, &[&ids]).await?,
        };
        let mut all: HashMap<i64, Vec<Row>> = HashMap::new();
        for r in rows {
            let row = Row { item: aged_track(&r), position: r.get(12), shuffle: r.get(13), pending: r.get(14) };
            all.entry(r.get(11)).or_default().push(row);
        }
        Ok(Draft::of(all, pls, luck))
    }

    pub fn of(mut all: HashMap<i64, Vec<Row>>, pls: &[Playlist], luck: StdRng) -> Arc<Draft> {
        for p in pls {
            if let Some(l) = all.get_mut(&p.id) {
                sort(l, p.order == kind::SEQUENTIAL);
            }
        }
        Arc::new(Draft(Mutex::new((all, luck))))
    }

    pub fn has(&self, playlist: i64) -> bool {
        self.0.lock().unwrap().0.get(&playlist).is_some_and(|l| !l.is_empty())
    }

    pub fn take(&self, playlist: i64, row: i64) {
        if let Some(l) = self.0.lock().unwrap().0.get_mut(&playlist) {
            l.iter_mut().filter(|r| r.item.row == row).for_each(|r| r.pending = false);
        }
    }

    /// Puts back those that had already played, all of them or only some.
    fn renew(&self, pl: &Playlist, which: impl Fn(&Row) -> bool) -> bool {
        let mut g = self.0.lock().unwrap();
        let (all, luck) = &mut *g;
        let Some(l) = all.get_mut(&pl.id) else { return false };
        let mut any = false;
        for r in l.iter_mut().filter(|r| which(r)) {
            (r.pending, r.shuffle, any) = (true, luck.random_range(0..i64::MAX), true);
        }
        sort(l, pl.order == kind::SEQUENTIAL);
        any
    }
}

/// The first ones that are wanted. Where the energy decides, those that were not measured come after the ones that fit, or the closest come
/// first: with a big library, putting everything in order at each track would take too long.
fn first<'a>(rows: impl Iterator<Item = &'a Row>, limit: usize, w: &Want) -> Vec<Track> {
    let rows = rows.filter(|r| w.fits(&r.item));
    let own = |r: &Row| r.item.clone();
    if w.high > 0.0 {
        let (mut known, mut others) = (vec![], vec![]);
        for r in rows {
            let to = if r.item.energy < 0.0 { &mut others } else { &mut known };
            if to.len() < limit {
                to.push(r);
            } else if r.item.energy >= 0.0 {
                break;
            }
        }
        return known.into_iter().chain(others).take(limit).map(own).collect();
    }
    if w.near > 0.0 {
        let mut l: Vec<(f64, usize, &Row)> = rows.enumerate().map(|(i, r)| (w.distance(&r.item), i, r)).collect();
        let by = |a: &(f64, usize, &Row), b: &(f64, usize, &Row)| a.0.total_cmp(&b.0).then(a.1.cmp(&b.1));
        if l.len() > limit {
            l.select_nth_unstable_by(limit, by);
            l.truncate(limit);
        }
        l.sort_unstable_by(by);
        return l.into_iter().map(|x| own(x.2)).collect();
    }
    rows.take(limit).map(own).collect()
}

pub(crate) struct Copy(pub Arc<Draft>);

#[async_trait]
impl Shelf for Copy {
    async fn left(&self, pl: &Playlist, limit: i64, w: &Want) -> Vec<Track> {
        let mut g = self.0.0.lock().unwrap();
        let (all, luck) = &mut *g;
        let Some(l) = all.get(&pl.id) else { return vec![] };
        if pl.order == kind::RANDOM {
            let mut at: Vec<usize> = (0..l.len()).collect();
            at.shuffle(luck);
            return first(at.into_iter().map(|i| &l[i]), limit as usize, w);
        }
        first(l.iter().filter(|r| r.pending), limit as usize, w)
    }

    async fn again(&self, pl: &Playlist, _: Time) {
        self.0.renew(pl, |_| true);
    }

    async fn pass(&self, pl: &Playlist, it: &Track) {
        self.0.take(pl.id, it.row);
    }

    async fn back(&self, pl: &Playlist, w: &Want) -> bool {
        self.0.renew(pl, |r| !r.pending && r.item.energy >= 0.0 && w.fits(&r.item)) && pl.order != kind::RANDOM
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use rand::SeedableRng;

    /// The plain way: it puts all the tracks in order, and takes the first ones.
    fn slowly(rows: &[Row], limit: usize, w: &Want) -> Vec<Track> {
        let mut out: Vec<Track> = rows.iter().filter(|r| r.pending && w.fits(&r.item)).map(|r| r.item.clone()).collect();
        if w.high > 0.0 {
            out.sort_by_key(|t| t.energy < 0.0);
        } else if w.near > 0.0 {
            out.sort_by(|a, b| w.distance(a).total_cmp(&w.distance(b)));
        }
        out.truncate(limit);
        out
    }

    #[test]
    fn the_first_ones_are_the_same_as_the_slow_way() {
        let day = |n: i64| Some(Time::from_unix(n));
        for seed in 0..40 {
            let mut luck = StdRng::seed_from_u64(seed);
            for n in [0, 1, 7, 300] {
                let mut rows: Vec<Row> = (1..=n)
                    .map(|i| {
                        let e = luck.random_range(-10..1000) as f64 / 10.0;
                        let item =
                            Track { row: i, media: i, energy: if e < 3.0 { -1.0 } else { e }, since: Time::from_unix(luck.random_range(0..1000)), ..Default::default() };
                        Row { item, position: i, shuffle: luck.random_range(0..i64::MAX), pending: luck.random_range(0..4) > 0 }
                    })
                    .collect();
                sort(&mut rows, false);
                for (until, low, high, near) in [
                    (None, 0.0, 0.0, 0.0),
                    (day(500), 0.0, 0.0, 0.0),
                    (None, 20.0, 60.0, 0.0),
                    (None, 0.0, 0.0, 55.5),
                    (day(700), 0.0, 0.0, 3.0),
                    (None, 90.0, 100.0, 95.0),
                ] {
                    let w = Want { until, low, high, near };
                    for limit in [1, 5, 200] {
                        assert_eq!(first(rows.iter().filter(|r| r.pending), limit, &w), slowly(&rows, limit, &w), "seed {seed}, {n} tracks, {w:?}, limit {limit}");
                    }
                }
            }
        }
    }
}
