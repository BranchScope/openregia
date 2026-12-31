//! The weekly chart: votes, requests and plays of the last seven days, from the most loved track down. When its time comes it is
//! closed, goes on the page and, if the station wants, on air.

use crate::voice::{find_voice, named, voice_lang};
use crate::{App, Engine, Noted, Result, either, refuse, token};
use base::note;
use base::schedule::{moment, weekday};
use data::{ChartConfig, ChartRow, ChartWeek, Media, QueueItem, Spoken, Time};
use jiff::{ToSpan, ZonedDateTime};
use std::collections::HashMap;
use std::sync::Arc;
use std::time::Duration;

/// Weeks.
const KEPT: i64 = 60;

fn usual(n: i64, usual: i64) -> i64 {
    if n == 0 { usual } else { n }
}

/// Puts the settings in order. `was` is what they were.
pub fn check_chart(c: &mut ChartConfig, was: &ChartConfig) {
    (c.size, c.day) = (usual(c.size, 20).clamp(3, 40), usual(c.day, 7).clamp(1, 7));
    if !(0..=2359).contains(&c.time) || c.time % 100 > 59 {
        c.time = 1800;
    }
    for n in [&mut c.votes, &mut c.requests, &mut c.plays] {
        *n = (*n).clamp(0, 10);
    }
    if c.votes + c.requests + c.plays == 0 {
        (c.votes, c.requests, c.plays) = (3, 3, 1);
    }
    if !(0.5..=2.0).contains(&c.speed) {
        c.speed = 1.0;
    }
    if find_voice(&c.voice).is_none() {
        c.voice.clear();
    }
    c.since = was.since;
    if c.enabled && (!was.enabled || c.day != was.day || c.time != was.time || c.since.is_zero()) {
        c.since = Time::now();
    }
}

/// The last time the chart had to be closed, and the next one.
fn chart_times(c: &ChartConfig, now: &ZonedDateTime) -> (Time, Time) {
    let on = |days: i64| {
        let day = now.date().checked_add((c.day - weekday(now.date()) + days).days()).unwrap_or(now.date());
        moment(day, c.time, now.time_zone())
    };
    if on(0) > Time::from_millis(now.timestamp().as_millisecond()) { (on(-7), on(0)) } else { (on(0), on(7)) }
}

impl Engine {
    /// What the chart would be if it closed now.
    pub async fn chart_now(&self) -> Result<Vec<ChartRow>> {
        let st = self.st();
        let mut c = st.chart.clone();
        check_chart(&mut c, &st.chart);
        let week = Time::now().days(-7);
        let sql = "WITH v AS (SELECT song_id, sum(value)::bigint AS n FROM song_votes WHERE station_id = $1 AND created_at >= $2 GROUP BY 1),
			r AS (SELECT m.song_id, count(*) AS n FROM song_requests q JOIN media m ON m.id = q.media_id WHERE q.station_id = $1 AND q.created_at >= $2 GROUP BY 1),
			p AS (SELECT song_id, count(*) AS n FROM song_histories WHERE station_id = $1 AND started_at >= $2 AND visible AND song_id <> '' GROUP BY 1),
			x AS (SELECT s.song_id, coalesce(v.n, 0) AS votes, coalesce(r.n, 0) AS requests, coalesce(p.n, 0) AS plays
				FROM (SELECT song_id FROM v UNION SELECT song_id FROM r UNION SELECT song_id FROM p) s
				LEFT JOIN v ON v.song_id = s.song_id LEFT JOIN r ON r.song_id = s.song_id LEFT JOIN p ON p.song_id = s.song_id)
			SELECT m.id, x.song_id, m.title, m.artist, x.votes, x.requests, x.plays, x.votes * $3::bigint + x.requests * $4::bigint + x.plays * $5::bigint AS score
			FROM x JOIN LATERAL (SELECT id, title, artist FROM media WHERE storage_id = $6 AND song_id = x.song_id AND title <> '' AND length > 30 ORDER BY id LIMIT 1) m ON true
			WHERE x.votes * $3::bigint + x.requests * $4::bigint + x.plays * $5::bigint > 0
			ORDER BY score DESC, votes DESC, requests DESC, m.title LIMIT $7";
        let rows = self.app.db.rows(sql, &[&self.id, &week, &c.votes, &c.requests, &c.plays, &st.media_storage_id, &c.size]).await?;
        let last = self.last_chart().await?.map(|w| w.rows).unwrap_or_default();
        let was: HashMap<&str, &ChartRow> = last.iter().map(|r| (&*r.song_id, r)).collect();
        let row = |(i, r): (usize, &data::Row)| {
            let song_id: String = r.get(1);
            let (before, weeks) = was.get(&*song_id).map_or((0, 0), |w| (w.place, w.weeks));
            ChartRow {
                place: i as i64 + 1,
                was: before,
                weeks: weeks + 1,
                media_id: r.get(0),
                song_id,
                title: r.get(2),
                artist: r.get(3),
                votes: r.get(4),
                requests: r.get(5),
                plays: r.get(6),
                score: r.get(7),
                art: String::new(),
            }
        };
        Ok(rows.iter().enumerate().map(row).collect())
    }

    /// The last one that was closed.
    pub async fn last_chart(&self) -> Result<Option<ChartWeek>> {
        Ok(self.app.db.one("WHERE station_id = $1 ORDER BY made_at DESC", &[&self.id]).await?)
    }

    /// Adds the covers to the rows.
    pub async fn chart_art(&self, rows: &mut [ChartRow]) -> Result<()> {
        let covers = self.app.covers(rows.iter().map(|r| Some(r.media_id))).await?;
        let st = self.st();
        rows.iter_mut().for_each(|r| r.art = self.app.art_url(&st, covers.get(&r.media_id)));
        Ok(())
    }

    /// When the chart closes.
    pub fn next_chart(&self) -> Time {
        chart_times(&self.st().chart, &Time::now().at(&self.zone())).1
    }

    /// Writes the chart down as it is now. None: nobody voted, asked for anything or listened to anything.
    pub async fn close_chart(&self) -> Result<Option<ChartWeek>> {
        let rows = self.chart_now().await?;
        if rows.is_empty() {
            return Ok(None);
        }
        let mut w = ChartWeek { station_id: self.id, made_at: Time::now(), rows, ..Default::default() };
        self.app.db.insert(&mut w).await?;
        let sql = "DELETE FROM chart_weeks WHERE station_id = $1 AND id NOT IN (SELECT id FROM chart_weeks WHERE station_id = $1 ORDER BY made_at DESC LIMIT $2)";
        self.app.db.run(sql, &[&self.id, &KEPT]).await?;
        Ok(Some(w))
    }

    /// What the voice says before each track, in its own language. One more at the beginning, for the opening.
    pub fn chart_words(&self, c: &ChartConfig, rows: &[ChartRow]) -> Vec<String> {
        let lang = voice_lang(&c.voice);
        let say = |id: &str, args: &[(&str, String)]| base::i18n::t(&lang, id, args);
        let mut out = vec![say("chart_voice_opening", &[("station", self.st().name.clone()), ("n", rows.len().to_string())])];
        out.extend(rows.iter().map(|r| {
            let id = match (r.place, r.was) {
                (1, _) => "chart_voice_first",
                (_, 0) => "chart_voice_new",
                (p, w) if w > p => "chart_voice_up",
                (p, w) if w < p => "chart_voice_down",
                _ => "chart_voice_same",
            };
            let (title, artist) = (named(&c.voice, &r.title, r.place == 1), named(&c.voice, either(&r.artist, &r.title), false));
            say(id, &[("n", r.place.to_string()), ("was", r.was.to_string()), ("title", title), ("artist", artist)])
        }));
        out
    }

    /// Puts a chart in the queue, from the last place to the first, each with its introduction.
    pub async fn air_chart(&self, w: &mut ChartWeek) -> Result<()> {
        let st = self.st();
        let c = &st.chart;
        // A track may have been deleted.
        let ids: Vec<i64> = w.rows.iter().map(|r| r.media_id).collect();
        let there: Vec<Media> = self.app.db.all("WHERE storage_id = $1 AND id = ANY($2)", &[&st.media_storage_id, &ids]).await?;
        let there = crate::queue::by_id(there, |m| m.id);
        let rows: Vec<ChartRow> = w.rows.iter().filter(|r| there.contains_key(&r.media_id)).cloned().collect();
        if rows.is_empty() {
            refuse!("nobody_has_voted_this_week");
        }
        let mut says: Vec<String> = vec![];
        if !c.voice.is_empty() && self.app.bots_on() {
            // The voice gets everything ready before the show begins. Without it, the tracks go on air by themselves.
            says = self.chart_words(c, &rows);
            for text in &says {
                if let Err(err) = self.speak(&c.voice, text, c.speed, Duration::from_secs(120)).await {
                    tracing::warn!(station = self.id, %err, "the voice of the chart");
                    says.clear();
                    break;
                }
            }
        }
        let block = format!("chart-{}", token(6));
        let name = self.app.t("weekly_chart", &[]);
        let say = |i: usize, title: String| {
            says.get(i).map(|text| QueueItem {
                says: Some(Spoken { voice: c.voice.clone(), speed: c.speed, text: text.clone() }),
                title,
                duration: 6.0,
                is_jingle: true,
                block: block.clone(),
                log: vec![note("from_the_weekly_chart", &[])],
                ..Default::default()
            })
        };
        let mut items: Vec<QueueItem> = say(0, name.clone()).into_iter().collect();
        for (i, r) in rows.iter().enumerate().rev() {
            items.extend(say(i + 1, format!("{name}, {}", r.place)));
            let log = vec![note("from_the_weekly_chart_at_number_n", &[("n", &r.place)])];
            items.push(QueueItem { block: block.clone(), log, ..self.item_for(&there[&r.media_id], None) });
        }
        self.play_first(items, false).await?;
        w.aired_at = Some(Time::now());
        self.app.db.update(w, &["aired_at"]).await?;
        Ok(())
    }

    /// The same, for whoever cannot wait for the voice.
    pub fn air_chart_later(self: &Arc<Self>, mut w: ChartWeek) {
        let me = self.clone();
        tokio::spawn(async move { me.air_chart(&mut w).await.noted("the weekly chart is not on air") });
    }
}

impl App {
    /// Closes them when their time comes, and puts them on air.
    pub(crate) async fn charts(&self) {
        for e in self.engines() {
            e.look_at_chart().await.noted("the weekly chart");
        }
    }
}

impl Engine {
    async fn look_at_chart(self: &Arc<Self>) -> Result<()> {
        let st = self.st();
        if !st.is_enabled || !st.chart.enabled {
            return Ok(());
        }
        let due = chart_times(&st.chart, &Time::now().at(&self.zone())).0;
        if due < st.chart.since || due.ago() > 86400.0 {
            return Ok(());
        }
        let w = match self.last_chart().await? {
            Some(w) if w.made_at >= due => Some(w),
            _ => self.close_chart().await?,
        };
        // While somebody is live it waits for them, up to two hours.
        if let Some(w) = w.filter(|w| w.aired_at.is_none() && st.chart.air && due.ago() < 7200.0 && self.running() && !self.is_live()) {
            self.air_chart_later(w);
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn when_it_closes() {
        let c = ChartConfig { day: 7, time: 1800, ..Default::default() };
        let at = |d, h| jiff::civil::date(2026, 12, d).at(h, 0, 0, 0).in_tz("Europe/Rome").unwrap();
        let day = |t: Time| t.at(&jiff::tz::TimeZone::get("Europe/Rome").unwrap()).strftime("%d %H:%M").to_string();
        // The 27th is a Sunday.
        for (now, last, next) in [(at(30, 12), "27 18:00", "03 18:00"), (at(27, 17), "20 18:00", "27 18:00"), (at(27, 18), "27 18:00", "03 18:00")] {
            let (l, n) = chart_times(&c, &now);
            assert_eq!((&*day(l), &*day(n)), (last, next), "{now}");
        }
    }
}
