//! The energy of the day: the station draws how charged the music has to be, hour by hour, and the AutoDJ looks there first. The other
//! rules come before: a track that has just played does not come back because it is the right one for the hour.

use crate::{App, Engine, Noted, Result, refuse};
use base::note;
use data::{EnergyCurve, MediaEnergy, Time};
use jiff::civil::Date;
use jiff::tz::TimeZone;
use serde::Serialize;
use std::sync::Arc;
use std::sync::atomic::Ordering::Relaxed;
use std::time::Duration;

/// The curve, and the music it chooses from.
#[derive(Clone, Debug)]
pub struct Mood {
    pub days: Vec<Vec<i64>>,
    /// The energy of the library: the calmest track, one in a hundred, two in a hundred... the most charged.
    pub ranks: Arc<Vec<f64>>,
    pub zone: TimeZone,
}

/// How far from the curve a track may be, in the order they are tried.
pub(crate) const WIDTHS: [f64; 2] = [12.0, 25.0];

impl Mood {
    /// What the curve wants at a moment. Between an hour and the next it goes straight.
    pub fn target(&self, at: Time) -> f64 {
        let point = |t: Time| {
            let z = t.at(&self.zone);
            self.days.get(z.weekday().to_monday_zero_offset() as usize).and_then(|d| d.get(z.hour() as usize)).copied().unwrap_or(50) as f64
        };
        let here = point(at);
        here + (point(at.plus(3600.0)) - here) * at.at(&self.zone).minute() as f64 / 60.0
    }

    /// The place of an energy among those of the library, from 0 to 100.
    pub fn rank(&self, energy: f64) -> f64 {
        rank(&self.ranks, energy)
    }

    /// The energies that are near a place on the scale.
    pub fn around(&self, target: f64, width: f64) -> (f64, f64) {
        let at = |x: f64| self.ranks[(x.clamp(0.0, 100.0).round() as usize).min(self.ranks.len() - 1)];
        (at(target - width), at(target + width).max(0.01))
    }

    pub fn says(&self, energy: f64, at: Time) -> String {
        if energy < 0.0 {
            return note("energy_not_measured_yet", &[]);
        }
        let whole = |v: f64| (v + 0.5) as i64;
        note("energy_of_the_track_and_of_the_hour", &[("n", &whole(self.rank(energy))), ("wanted", &whole(self.target(at)))])
    }
}

fn rank(ranks: &[f64], energy: f64) -> f64 {
    let (low, high) = (ranks.partition_point(|r| *r < energy), ranks.partition_point(|r| *r <= energy));
    ((low + high) as f64 / 2.0 - 0.5).clamp(0.0, (ranks.len().max(1) - 1) as f64)
}

/// A curve that wants the same all week.
pub fn flat_days(v: i64) -> Vec<Vec<i64>> {
    vec![vec![v; 24]; 7]
}

/// Refuses a curve that is not one.
pub fn check_energy(c: &EnergyCurve) -> Result<()> {
    if c.days.len() != 7 || c.days.iter().any(|d| d.len() != 24 || d.iter().any(|v| !(0..=100).contains(v))) {
        refuse!("the_curve_has_to_be_seven_days");
    }
    Ok(())
}

/// How far the server is with the music of a station.
#[derive(Clone, Debug, Default, Serialize)]
pub struct Listened {
    pub done: i64,
    pub total: i64,
    /// Seconds. 0: nobody knows yet.
    pub left: f64,
}

/// A track that went on air, and how charged it is.
#[derive(Clone, Debug, Serialize)]
pub struct PlayedEnergy {
    pub at: Time,
    pub seconds: f64,
    /// Its place in the library. -1: not measured.
    pub energy: f64,
    pub title: String,
    pub artist: String,
}

/// A track to listen to, to understand what a height of the curve means.
#[derive(Clone, Debug, Serialize)]
pub struct EnergySample {
    pub media_id: i64,
    pub title: String,
    pub artist: String,
    pub energy: f64,
}

/// The tracks the AutoDJ picks from for a station, one by one: what the age and the energy have a say in.
pub(crate) const CHOOSABLE: &str = "SELECT pm.media_id FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id JOIN media m ON m.id = pm.media_id
    WHERE p.station_id = $1 AND p.is_enabled AND p.source = 'songs' AND NOT p.is_jingle AND m.length > 30";

/// Which tracks have to be listened to: those of the stations that look at how music sounds.
pub(crate) const NEEDS_ENERGY: &str = r#"m.analyzed AND m.length > 30 AND NOT EXISTS (SELECT 1 FROM media_energies x WHERE x.media_id = m.id)
    AND EXISTS (SELECT 1 FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id JOIN stations s ON s.id = p.station_id
        WHERE pm.media_id = m.id AND p.is_enabled AND p.source = 'songs' AND NOT p.is_jingle AND (s.energy @> '{"enabled":true}' OR s.rotation @> '{"enabled":true}'))"#;

impl App {
    pub(crate) async fn keep_energy(&self, media_id: i64, energy: f64) -> Result<()> {
        self.db.put(&mut MediaEnergy { media_id, energy }).await?;
        for e in self.engines() {
            e.ranks.forget(); // each track moves the scale, a lot while there are few
        }
        Ok(())
    }

    /// Waits while the processor is needed, or somebody is live: a little for each track, so that it ends one day even where there is never
    /// much to spare.
    pub(crate) async fn give_way(&self) {
        for _ in 0..6 {
            if self.spare() {
                return;
            }
            tokio::time::sleep(Duration::from_secs(5)).await;
        }
    }
}

impl Engine {
    /// Keeps the curve, and has the queue made again with it.
    pub async fn save_energy(&self, c: EnergyCurve) -> Result<()> {
        check_energy(&c)?;
        let (mut st, on) = ((*self.st()).clone(), c.enabled);
        st.energy = c;
        self.app.db.update(&mut st, &["energy"]).await?;
        self.reload().await?;
        self.mark_dirty().await;
        if on {
            let a = self.app.clone();
            tokio::spawn(async move { a.measure_missing().await.noted("the energy of the tracks") });
        }
        Ok(())
    }

    /// How the energies of the library are spread, a hundred steps. Empty while there is too little to tell.
    pub(crate) async fn ranks_now(&self) -> Arc<Vec<f64>> {
        let read = || async {
            let sql = "SELECT x.energy::float8 FROM media_energies x JOIN media m ON m.id = x.media_id WHERE m.storage_id = $1 AND x.energy >= 0 ORDER BY x.energy";
            let all: Vec<f64> = self.app.db.list(sql, &[&self.st().media_storage_id]).await?;
            let at = |i: usize| all[(i as f64 * (all.len() - 1) as f64 / 100.0).round() as usize];
            Ok(Arc::new(if all.len() < 5 { vec![] } else { (0..=100).map(at).collect() }))
        };
        self.ranks.get(Duration::from_secs(120), read).await
    }

    /// The curve, when it is on and there is something to choose from.
    pub(crate) async fn mood(&self) -> Option<Mood> {
        let st = self.st();
        if !st.energy.enabled {
            return None;
        }
        let ranks = self.ranks_now().await;
        (!ranks.is_empty()).then(|| Mood { days: st.energy.days.clone(), ranks, zone: self.zone() })
    }

    pub async fn listened(&self) -> Result<Listened> {
        let sql = format!("SELECT count(DISTINCT c.media_id), count(DISTINCT x.media_id) FROM ({CHOOSABLE}) c LEFT JOIN media_energies x ON x.media_id = c.media_id");
        let rows = self.app.db.rows(&sql, &[&self.id]).await?;
        let (total, done): (i64, i64) = rows.first().map(|r| (r.get(0), r.get(1))).unwrap_or_default();
        Ok(Listened { done, total, left: (total - done) as f64 * self.app.pace.load(Relaxed) as f64 / 1000.0 })
    }

    /// A day as it went on air.
    pub async fn energy_of(&self, day: Date) -> Result<Vec<PlayedEnergy>> {
        let zone = self.zone();
        let start = |d: Date| base::schedule::moment(d, 0, &zone);
        let (from, to) = (start(day), start(day.tomorrow().map_err(crate::other)?));
        let sql = "SELECT h.started_at, h.duration::float8, h.title, h.artist, coalesce(x.energy, -1)::float8 FROM song_histories h LEFT JOIN media_energies x ON x.media_id = h.media_id
            WHERE h.station_id = $1 AND h.started_at >= $2 AND h.started_at < $3 AND h.visible AND h.media_id IS NOT NULL ORDER BY h.started_at";
        let ranks = self.ranks_now().await;
        let place = |e: f64| if e < 0.0 || ranks.is_empty() { -1.0 } else { rank(&ranks, e).round() };
        let rows = self.app.db.rows(sql, &[&self.id, &from, &to]).await?;
        Ok(rows.iter().map(|r| PlayedEnergy { at: r.get(0), seconds: r.get(1), title: r.get(2), artist: r.get(3), energy: place(r.get(4)) }).collect())
    }

    /// Picks three tracks for each of some heights.
    pub async fn energy_samples(&self, heights: &[usize]) -> Result<Vec<Vec<EnergySample>>> {
        let ranks = self.ranks_now().await;
        if ranks.is_empty() {
            return Ok(vec![]);
        }
        let sql = format!(
            "SELECT m.id, m.title, m.artist, x.energy::float8 FROM media_energies x JOIN media m ON m.id = x.media_id WHERE x.energy >= 0 AND m.id IN ({CHOOSABLE})
				ORDER BY abs(x.energy - $2::float8), m.id LIMIT 3"
        );
        let mut out = vec![];
        for h in heights {
            let rows = self.app.db.rows(&sql, &[&self.id, &ranks[(*h).min(100)]]).await?;
            let one = |r: &data::Row| EnergySample { media_id: r.get(0), title: r.get(1), artist: r.get(2), energy: rank(&ranks, r.get(3)).round() };
            out.push(rows.iter().map(one).collect());
        }
        Ok(out)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn what_the_curve_wants() {
        let mut days = flat_days(50);
        (days[0][7], days[0][8], days[6][23], days[0][0]) = (20, 80, 100, 0);
        let ranks: Vec<f64> = (0..=100).map(|i| 30.0 + i as f64 / 2.0).collect();
        let m = Mood { days, ranks: Arc::new(ranks), zone: TimeZone::get("Europe/Rome").unwrap() };
        let at = |s: &str| Time::parse(s).unwrap();
        assert_eq!(m.target(at("2026-10-05T07:00:00+02:00")), 20.0);
        assert_eq!(m.target(at("2026-10-05T07:30:00+02:00")), 50.0, "halfway between an hour and the next");
        assert_eq!(m.target(at("2026-10-11T23:45:00+02:00")), 25.0, "from Sunday into Monday");
        assert_eq!((m.rank(55.0), m.rank(10.0), m.rank(99.0)), (50.0, 0.0, 100.0));
        assert_eq!(m.around(50.0, 12.0), (49.0, 61.0));
        assert_eq!(m.around(0.0, 12.0), (30.0, 36.0));
        let same = Mood { ranks: Arc::new(vec![40.0; 101]), ..m };
        assert_eq!(same.rank(40.0), 50.0, "they are all alike");
        assert!(check_energy(&EnergyCurve { enabled: true, days: flat_days(0) }).is_ok());
        assert!(check_energy(&EnergyCurve { enabled: true, days: vec![vec![101; 24]; 7] }).is_err());
    }
}
