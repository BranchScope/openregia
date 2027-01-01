//! The month on one page: how much the station was listened to, by whom, what kept people and what to try next. Each sponsor has a page
//! too, with their ads and nothing else. A month that is over is counted once and kept: who listened is forgotten after a while, and the
//! page must still be there when somebody opens its link.

use crate::advice::{DAYS, LEAST, advise};
use crate::tasks::listen_span;
use crate::{App, Engine, Result, Tip, either, refuse};
use base::{Time, schedule};
use data::{Campaign, Show, ToSql};
use jiff::civil::Date;
use jiff::tz::TimeZone;
use jiff::{ToSpan, ZonedDateTime};
use serde::de::DeserializeOwned;
use serde::{Deserialize, Serialize};
use std::cmp::Reverse;
use std::collections::{BTreeMap, HashMap};
use std::time::{Duration, Instant};

/// Listens: with fewer, a best day or a best hour is only chance.
const FEW: i64 = 50;
/// People: a place with fewer is not shown to a sponsor, it could tell who they are.
const ALONE: i64 = 3;
/// The month in progress, before it is counted again.
const KEPT: Duration = Duration::from_secs(15 * 60);

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct Month {
    /// 2026-12
    pub month: String,
    pub zone: String,
    pub from: Time,
    /// Now, when it is not over.
    pub to: Time,
    pub over: bool,
    /// What the statistics keep: full, anonymous, none.
    pub level: String,
    /// Too few people to say what they like.
    pub few: bool,
    pub heard: Heard,
    /// The month before, up to the same point.
    pub before: Option<Heard>,
    /// The same month of the year before.
    pub year: Option<Heard>,
    pub days: Vec<Day>,
    /// Listening at each hour of the day, on average.
    pub hours: Vec<f64>,
    pub best_day: Option<Day>,
    pub best_hour: Option<Hour>,
    pub peak: i64,
    pub peak_at: Option<Time>,
    pub shows: Vec<TopShow>,
    pub tracks: Vec<TopTrack>,
    /// Tracks.
    pub keeps: Vec<Tip>,
    pub loses: Vec<Tip>,
    /// People who went away: the less they are, the less there is to say.
    pub left: i64,
    pub needed: i64,
    pub tips: Vec<Tip>,
    pub countries: Vec<Place>,
    pub cities: Vec<Place>,
    pub devices: Vec<Place>,
    pub episodes: Vec<New>,
    /// On the other platforms.
    pub lives: Vec<New>,
}

/// How much a station was listened to in a stretch of time.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct Heard {
    pub month: String,
    pub days: f64,
    pub seconds: f64,
    /// How many times somebody began to listen. 0 with some seconds: nobody knows any more.
    pub listens: i64,
    /// Different ones. With anonymous statistics, in a day on average.
    pub people: i64,
    /// Seconds of a listen.
    pub mean: f64,
    /// Of the month that is compared with this one, 0.1 = 10% more. By the day, because months are not all as long.
    pub change: f64,
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct Day {
    pub day: i64,
    pub seconds: f64,
    pub people: i64,
    /// Of a sponsor.
    pub plays: i64,
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct Hour {
    /// 0 Sunday.
    pub day: i64,
    pub hour: i64,
    pub avg: f64,
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct TopShow {
    /// show, dj, playlist
    pub kind: String,
    pub id: i64,
    pub name: String,
    /// Listened.
    pub seconds: f64,
    pub air: f64,
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct TopTrack {
    pub media_id: Option<i64>,
    pub title: String,
    pub artist: String,
    pub plays: i64,
    pub seconds: f64,
    pub art: String,
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct Place {
    pub name: String,
    pub people: i64,
    pub seconds: f64,
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct New {
    pub name: String,
    /// The podcast, the platform.
    pub of: String,
    pub seconds: f64,
    pub peak: i64,
}

/// What a sponsor is told: their ads, when they went on air and who heard them.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct SponsorMonth {
    pub month: String,
    pub zone: String,
    pub from: Time,
    pub to: Time,
    pub over: bool,
    pub level: String,
    pub name: String,
    pub plays: i64,
    /// Plays in the month before.
    pub before: Option<i64>,
    pub seconds: f64,
    /// Times that somebody heard an ad from the beginning to the end.
    pub contacts: i64,
    /// Different ones. 0 with some contacts: nobody knows.
    pub people: i64,
    pub days: Vec<Day>,
    /// Plays at each hour of the day.
    pub hours: Vec<i64>,
    pub spots: Vec<Spot>,
    pub countries: Vec<Place>,
    pub cities: Vec<Place>,
    pub times: Vec<Play>,
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct Spot {
    pub title: String,
    pub plays: i64,
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct Play {
    pub at: Time,
    pub title: String,
    pub people: i64,
}

/// The beginning and the end of a month.
#[derive(Clone, Copy, Debug)]
pub(crate) struct Span {
    from: Time,
    to: Time,
    pub over: bool,
}

/// How a month is written.
pub fn name_of(day: Date) -> String {
    day.strftime("%Y-%m").to_string()
}

/// The first day of a month.
pub(crate) fn first_day(month: &str) -> Option<Date> {
    Date::strptime("%Y-%m-%d", format!("{month}-01")).ok().filter(|d| name_of(*d) == month)
}

pub(crate) fn span(month: &str, now: &ZonedDateTime) -> Result<Span> {
    let (zone, today) = (now.time_zone(), Time::from(now));
    let Some(first) = first_day(month) else { refuse!("choose_another_month") };
    let from = schedule::moment(first, 0, zone);
    if from > today {
        refuse!("choose_another_month");
    }
    let to = schedule::moment(months_from(first, 1), 0, zone);
    Ok(if to > today { Span { from, to: today, over: false } } else { Span { from, to, over: true } })
}

pub(crate) fn months_from(first: Date, n: i32) -> Date {
    first.checked_add(n.months()).unwrap_or(first)
}

impl App {
    async fn kept_month<T: DeserializeOwned + Default>(&self, station: i64, campaign: i64, month: &str) -> Result<Option<T>> {
        let sql = "SELECT data FROM month_pages WHERE station_id = $1 AND campaign_id = $2 AND month = $3";
        let l = self.db.list::<serde_json::Value>(sql, &[&station, &campaign, &month]).await?;
        Ok(l.into_iter().next().map(data::loose).transpose()?)
    }

    async fn keep_month(&self, station: i64, campaign: i64, month: &str, page: &impl Serialize) -> Result<()> {
        let sql = "INSERT INTO month_pages (station_id, campaign_id, month, data, made_at) VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING";
        self.db.run(sql, &[&station, &campaign, &month, &serde_json::to_value(page)?, &Time::now()]).await?;
        Ok(())
    }

    /// Whether the single listens of a moment are still there.
    fn recalls(&self, t: Time) -> bool {
        let s = self.settings();
        s.analytics_level != "none" && (s.listener_days <= 0 || t > Time::now().days(-s.listener_days))
    }
}

impl Engine {
    fn now(&self) -> ZonedDateTime {
        Time::now().at(&self.zone())
    }

    /// A month of this station. The one in progress is counted again after a while, when somebody looks at it.
    pub async fn month(&self, month: &str) -> Result<Month> {
        let s = span(month, &self.now())?;
        let mut m = if s.over {
            self.count_month(month, s).await?
        } else {
            let mut kept = self.month.lock().await;
            match &*kept {
                Some((at, m)) if m.month == month && at.elapsed() < KEPT => m.clone(),
                _ => {
                    let m = self.count_month(month, s).await?;
                    *kept = Some((Instant::now(), m.clone()));
                    m
                }
            }
        };
        let st = self.st();
        let covers = self.app.covers(m.tracks.iter().map(|t| t.media_id)).await?;
        m.tracks.iter_mut().for_each(|t| t.art = crate::now::art_path(&st, t.media_id.and_then(|id| covers.get(&id))));
        Ok(m)
    }

    /// Those that can be opened, from the last one back.
    pub async fn months(&self) -> Result<Vec<String>> {
        let now = self.now();
        let since = self.began().await?.unwrap_or(Time::from(&now));
        let (mut first, mut out) = (now.date().first_of_month(), vec![]);
        while out.len() < 120 && schedule::moment(months_from(first, 1), 0, now.time_zone()) > since {
            out.push(name_of(first));
            first = months_from(first, -1);
        }
        Ok(out)
    }

    /// When this station started to count who listens.
    async fn began(&self) -> Result<Option<Time>> {
        Ok(self.app.db.list::<Time>("SELECT min(moment) FROM analytics WHERE station_id = $1 AND period = 'hour' HAVING count(*) > 0", &[&self.id]).await?.pop())
    }

    async fn heard(&self, from: Time, to: Time) -> Result<Heard> {
        let (db, a) = (&self.app.db, &self.app);
        let days = to.since(from) / 86400.0;
        let mut h = Heard { month: name_of(from.at(&self.zone()).date()), days, ..Default::default() };
        if a.recalls(from) {
            let sql = format!(
                "SELECT count(*), count(DISTINCT hash), coalesce(sum(extract(epoch FROM LEAST(coalesce(ended_at, now()), $3) - GREATEST(started_at, $2))), 0)::float8
                FROM listeners l WHERE station_id = $1 AND device <> 'bot' AND {} && tstzrange($2, $3)",
                listen_span("l")
            );
            if let Some(r) = db.rows(&sql, &[&self.id, &from, &to]).await?.first() {
                (h.listens, h.people, h.seconds) = (r.get(0), r.get(1), r.get(2));
            }
        }
        if h.listens == 0 {
            // Only how many people there were, minute by minute.
            let sql = "SELECT (sum(avg * samples) * 60)::float8 FROM analytics WHERE station_id = $1 AND period = 'hour' AND moment >= $2 AND moment < $3";
            (h.people, h.seconds) = (0, db.value(sql, &[&self.id, &from, &to]).await?);
        } else {
            h.mean = h.seconds / h.listens as f64;
            if a.settings().analytics_level != "full" {
                h.people = (h.people as f64 / days.max(1.0)).round() as i64; // the same person is a new one every day
            }
        }
        let sql = "SELECT (sum(avg * samples) * 60)::float8 FROM viewer_samples WHERE station_id = $1 AND kind <> 'all' AND moment >= $2 AND moment < $3";
        h.seconds += db.value::<f64>(sql, &[&self.id, &from, &to]).await?;
        Ok(h)
    }

    /// What a month is compared with. None when the station was not there yet.
    async fn compared(&self, now: &Heard, from: Time, to: Time, began: Option<Time>, over: bool) -> Result<Option<Heard>> {
        if began.is_none_or(|t| t > from.plus(86400.0)) {
            return Ok(None);
        }
        let kept = if over { self.app.kept_month::<Month>(self.id, 0, &name_of(from.at(&self.zone()).date())).await? } else { None };
        let mut h = match kept {
            Some(m) => m.heard,
            None => self.heard(from, to).await?,
        };
        if h.seconds <= 0.0 || h.days <= 0.0 || now.days <= 0.0 {
            return Ok(None);
        }
        h.change = (now.seconds / now.days) / (h.seconds / h.days) - 1.0;
        Ok(Some(h))
    }

    /// Counts a month, or takes it from what was kept. Only one is counted at a time.
    async fn count_month(&self, month: &str, s: Span) -> Result<Month> {
        let a = &self.app;
        let _one = a.counting.lock().await;
        if s.over
            && let Some(m) = a.kept_month(self.id, 0, month).await?
        {
            return Ok(m);
        }
        a.fill_listened().await?;
        let zone = self.zone();
        let mut m = Month {
            month: month.into(),
            zone: self.st().timezone.clone(),
            from: s.from,
            to: s.to,
            over: s.over,
            level: a.settings().analytics_level.clone(),
            needed: LEAST,
            heard: self.heard(s.from, s.to).await?,
            ..Default::default()
        };
        let (began, first) = (self.began().await?, s.from.at(&zone).date());
        for (to, back) in [(&mut m.before, -1), (&mut m.year, -12)] {
            let f = months_from(first, back);
            let from = schedule::moment(f, 0, &zone);
            let mut until = schedule::moment(months_from(f, 1), 0, &zone);
            if !s.over {
                until = until.min(from.plus(s.to.since(s.from)));
            }
            *to = self.compared(&m.heard, from, until, began, s.over).await?;
        }
        m.few = m.heard.listens < FEW && (m.heard.listens > 0 || m.heard.seconds < FEW as f64 * 1800.0);
        self.month_days(&mut m).await?;
        self.month_hours(&mut m).await?;
        self.month_shows(&mut m).await?;
        self.month_tracks(&mut m).await?;
        self.month_advice(&mut m).await?;
        self.month_places(&mut m).await?;
        self.month_news(&mut m).await?;
        let sql = "SELECT EXISTS (SELECT 1 FROM song_histories WHERE station_id = $1 AND started_at >= $2 AND started_at < $3)";
        let aired: bool = a.db.value(sql, &[&self.id, &s.from, &s.to]).await?;
        if s.over && (aired || m.heard.seconds > 0.0) && !a.passive() {
            a.keep_month(self.id, 0, month, &m).await?;
        }
        Ok(m)
    }

    /// The time zone, for the database.
    fn zone_name(&self) -> String {
        zone_name(&self.zone())
    }

    async fn month_days(&self, m: &mut Month) -> Result<()> {
        let listens = if m.heard.listens == 0 {
            "SELECT 0::int8 AS people, (coalesce(sum(avg * samples), 0) * 60)::float8 AS seconds FROM analytics WHERE station_id = $1 AND period = 'hour' AND moment >= d.a AND moment < d.b".into()
        } else {
            format!(
                "SELECT count(DISTINCT hash) AS people, coalesce(sum(extract(epoch FROM LEAST(coalesce(l.ended_at, now()), d.b) - GREATEST(l.started_at, d.a))), 0)::float8 AS seconds
                FROM listeners l WHERE l.station_id = $1 AND l.device <> 'bot' AND {} && tstzrange(d.a, d.b)",
                listen_span("l")
            )
        };
        let sql = format!(
            "WITH d AS (SELECT extract(day FROM g)::int8 AS day, g AT TIME ZONE $2 AS a, (g + interval '1 day') AT TIME ZONE $2 AS b
                FROM generate_series($3::text::timestamp, $4::text::timestamp, interval '1 day') g)
            SELECT d.day, x.people, x.seconds + v.seconds FROM d, LATERAL ({listens}) x,
                LATERAL (SELECT (coalesce(sum(avg * samples), 0) * 60)::float8 AS seconds FROM viewer_samples WHERE station_id = $1 AND kind <> 'all' AND moment >= d.a AND moment < d.b) v ORDER BY d.a"
        );
        let zone = self.zone();
        let day = |t: Time| t.at(&zone).date().to_string();
        let rows = self.app.db.rows(&sql, &[&self.id, &self.zone_name(), &day(m.from), &day(m.to.plus(-1.0))]).await?;
        m.days = rows.iter().map(|r| Day { day: r.get(0), people: r.get(1), seconds: r.get(2), plays: 0 }).collect();
        if !m.few {
            m.best_day = m.days.iter().filter(|d| d.seconds > 0.0).rev().max_by(|a, b| a.seconds.total_cmp(&b.seconds)).cloned();
        }
        Ok(())
    }

    async fn month_hours(&self, m: &mut Month) -> Result<()> {
        let db = &self.app.db;
        let sql =
            "SELECT extract(dow FROM moment AT TIME ZONE $4)::int8, extract(hour FROM moment AT TIME ZONE $4)::int8, sum(avg * samples)::float8, sum(samples)::float8
            FROM analytics WHERE station_id = $1 AND period = 'hour' AND moment >= $2 AND moment < $3 GROUP BY 1, 2 ORDER BY 1, 2";
        let (mut sums, mut samples) = ([0.0; 24], [0.0; 24]);
        for r in db.rows(sql, &[&self.id, &m.from, &m.to, &self.zone_name()]).await? {
            let (day, hour, sum, n): (i64, i64, f64, f64) = (r.get(0), r.get(1), r.get(2), r.get(3));
            if n <= 0.0 {
                continue;
            }
            sums[hour as usize] += sum;
            samples[hour as usize] += n;
            let avg = sum / n;
            if !m.few && avg > 0.0 && m.best_hour.as_ref().is_none_or(|b| avg > b.avg) {
                m.best_hour = Some(Hour { day, hour, avg });
            }
        }
        m.hours = sums.iter().zip(samples).map(|(s, n)| s / f64::max(n, 1.0)).collect();
        // The peak counts who follows on the other platforms too, like the one of the statistics.
        let sql = "SELECT max::int8, moment FROM (SELECT max, moment FROM analytics WHERE station_id = $1 AND period = 'hour' AND moment >= $2 AND moment < $3
            UNION ALL SELECT max, moment FROM viewer_samples WHERE station_id = $1 AND kind = 'all' AND moment >= $2 AND moment < $3) x WHERE max > 0 ORDER BY max DESC, moment LIMIT 1";
        if let Some(r) = db.rows(sql, &[&self.id, &m.from, &m.to]).await?.first() {
            (m.peak, m.peak_at) = (r.get(0), Some(r.get(1)));
        }
        Ok(())
    }

    /// Adds up what was listened to by show. What belongs to none counts for its DJ, or for its playlist.
    async fn month_shows(&self, m: &mut Month) -> Result<()> {
        let db = &self.app.db;
        let sql =
            "SELECT coalesce(h.playlist_id, 0), coalesce(h.streamer_id, 0), coalesce(max(p.name), ''), coalesce(nullif(max(s.display_name), ''), max(s.username), ''),
                coalesce(sum(h.listen_seconds), 0)::float8, coalesce(sum(extract(epoch FROM LEAST(coalesce(h.ended_at, now()), $3) - h.started_at)), 0)::float8
            FROM song_histories h LEFT JOIN playlists p ON p.id = h.playlist_id LEFT JOIN streamers s ON s.id = h.streamer_id
            WHERE h.station_id = $1 AND h.visible AND h.started_at >= $2 AND h.started_at < $3 GROUP BY 1, 2";
        let rows = db.rows(sql, &[&self.id, &m.from, &m.to]).await?;
        let shows: Vec<Show> = db.all("WHERE station_id = $1 ORDER BY id", &[&self.id]).await?;
        let mut sums: BTreeMap<(&str, i64), TopShow> = BTreeMap::new();
        for r in &rows {
            let (playlist, streamer): (i64, i64) = (r.get(0), r.get(1));
            let of = |s: &&Show| if streamer != 0 { s.streamers.contains(&streamer) } else { playlist != 0 && s.playlists.contains(&playlist) };
            let (kind, id, name): (_, _, String) = match shows.iter().find(of) {
                Some(s) => ("show", s.id, s.name.clone()),
                None if streamer != 0 => ("dj", streamer, r.get(3)),
                None => ("playlist", playlist, r.get(2)),
            };
            if name.is_empty() {
                continue; // requests, tracks put on by hand, something deleted
            }
            let s = sums.entry((kind, id)).or_insert_with(|| TopShow { kind: kind.into(), id, name, ..Default::default() });
            s.seconds += r.get::<_, f64>(4);
            s.air += r.get::<_, f64>(5);
        }
        m.shows = sums.into_values().filter(|s| s.seconds > 0.0).collect();
        m.shows.sort_by(|a, b| b.seconds.total_cmp(&a.seconds).then_with(|| a.name.cmp(&b.name)));
        m.shows.truncate(5);
        Ok(())
    }

    async fn month_tracks(&self, m: &mut Month) -> Result<()> {
        let sql = "SELECT max(media_id), max(title), max(artist), count(*), sum(listen_seconds)::float8 AS seconds FROM song_histories
            WHERE station_id = $1 AND visible AND streamer_id IS NULL AND song_id <> '' AND started_at >= $2 AND started_at < $3
            GROUP BY song_id HAVING sum(listen_seconds) > 0 ORDER BY seconds DESC, count(*) DESC, max(title) LIMIT 5";
        let rows = self.app.db.rows(sql, &[&self.id, &m.from, &m.to]).await?;
        m.tracks =
            rows.iter().map(|r| TopTrack { media_id: r.get(0), title: r.get(1), artist: r.get(2), plays: r.get(3), seconds: r.get(4), art: String::new() }).collect();
        Ok(())
    }

    /// Asks the same engine as the advice of the statistics: the tracks of this month, and what to change looking at the last two.
    async fn month_advice(&self, m: &mut Month) -> Result<()> {
        if m.level == "none" || m.heard.listens == 0 {
            return Ok(());
        }
        let (rows, zone) = (self.what_aired(m.to.days(-DAYS), m.to).await?, self.zone());
        let first = rows.partition_point(|x| x.started_at < m.from);
        let (left, tips) = advise(rows[first..].to_vec(), &zone);
        m.left = left;
        for t in tips {
            match &*t.kind {
                "song_keeps" => m.keeps.push(t),
                "song_loses" => m.loses.push(t),
                _ => {}
            }
        }
        let (left, tips) = advise(rows, &zone);
        if left < LEAST {
            return Ok(());
        }
        for t in tips.into_iter().chain(self.empty_peak(m.to).await?) {
            if !t.kind.starts_with("song_") && m.tips.len() < 3 && !m.tips.iter().any(|x| x.kind == t.kind) {
                m.tips.push(t);
            }
        }
        Ok(())
    }

    async fn month_places(&self, m: &mut Month) -> Result<()> {
        if m.heard.listens == 0 {
            return Ok(());
        }
        let sql = format!(
            "WITH l AS MATERIALIZED (SELECT hash, country, CASE WHEN city = '' THEN '' ELSE city || ', ' || country END AS city, device,
                    sum(extract(epoch FROM LEAST(coalesce(ended_at, now()), $3) - GREATEST(started_at, $2)))::float8 AS seconds
                FROM listeners l WHERE station_id = $1 AND device <> 'bot' AND {} && tstzrange($2, $3) GROUP BY 1, 2, 3, 4),
            g AS (SELECT grouping(country, city, device) AS part, coalesce(country, city, device, '') AS name, count(DISTINCT hash) AS people, sum(seconds) AS seconds
                FROM l GROUP BY GROUPING SETS ((country), (city), (device)))
            SELECT part::int8, name, people, seconds FROM (SELECT *, row_number() OVER (PARTITION BY part ORDER BY seconds DESC, name) AS pos FROM g WHERE name <> '') x WHERE pos <= 6 ORDER BY part, pos",
            listen_span("l")
        );
        for r in self.app.db.rows(&sql, &[&self.id, &m.from, &m.to]).await? {
            // One bit for each column that is missing.
            let to = match r.get::<_, i64>(0) {
                3 => &mut m.countries,
                5 => &mut m.cities,
                6 => &mut m.devices,
                _ => continue,
            };
            to.push(Place { name: r.get(1), people: r.get(2), seconds: r.get(3) });
        }
        Ok(())
    }

    /// The episodes that came out, and the lives that somebody watched elsewhere.
    async fn month_news(&self, m: &mut Month) -> Result<()> {
        let args: [&(dyn ToSql + Sync); 3] = [&self.id, &m.from, &m.to];
        let sql = "SELECT e.title, p.title, e.length::float8 FROM episodes e JOIN podcasts p ON p.id = e.podcast_id
            WHERE p.station_id = $1 AND p.is_enabled AND coalesce(e.publish_at, e.created_at) >= $2 AND coalesce(e.publish_at, e.created_at) < $3
            ORDER BY coalesce(e.publish_at, e.created_at) LIMIT 8";
        m.episodes = self.app.db.rows(sql, &args).await?.iter().map(|r| New { name: r.get(0), of: r.get(1), seconds: r.get(2), peak: 0 }).collect();
        let sql = "SELECT name, platform, (sum(avg * samples) * 60)::float8 AS seconds, max(max)::int8 FROM viewer_samples
            WHERE station_id = $1 AND kind IN ('live', 'call') AND moment >= $2 AND moment < $3 GROUP BY 1, 2 HAVING max(max) > 0 ORDER BY seconds DESC LIMIT 5";
        m.lives = self.app.db.rows(sql, &args).await?.iter().map(|r| New { name: r.get(0), of: r.get(1), seconds: r.get(2), peak: r.get(3) }).collect();
        Ok(())
    }

    /// A month of a sponsor. It tells nothing about the others, nor about how the station is doing.
    pub async fn sponsor_month(&self, c: &Campaign, month: &str) -> Result<SponsorMonth> {
        let (a, s) = (&self.app, span(month, &self.now())?);
        let _one = a.counting.lock().await;
        if s.over
            && let Some(m) = a.kept_month(self.id, c.id, month).await?
        {
            return Ok(m);
        }
        let mut m = SponsorMonth {
            month: month.into(),
            zone: self.st().timezone.clone(),
            from: s.from,
            to: s.to,
            over: s.over,
            level: a.settings().analytics_level.clone(),
            name: c.name.clone(),
            hours: vec![0; 24],
            ..Default::default()
        };
        self.count_sponsor(c, &mut m).await?;
        if s.over && m.plays > 0 && !a.passive() {
            a.keep_month(self.id, c.id, month, &m).await?;
        }
        Ok(m)
    }

    async fn count_sponsor(&self, c: &Campaign, m: &mut SponsorMonth) -> Result<()> {
        let (db, zone) = (&self.app.db, self.zone());
        let sql = "SELECT id, started_at, title, coalesce(extract(epoch FROM ended_at - started_at), duration)::float8, listeners_start::int8 FROM song_histories
            WHERE station_id = $1 AND campaign_id = $2 AND started_at >= $3 AND started_at < $4 ORDER BY started_at";
        let plays = db.rows(sql, &[&self.id, &c.id, &m.from, &m.to]).await?;
        let before = schedule::moment(months_from(m.from.at(&zone).date(), -1), 0, &zone);
        let until = if m.over { m.from } else { m.from.min(before.plus(m.to.since(m.from))) };
        let sql = "SELECT count(*) FROM song_histories WHERE station_id = $1 AND campaign_id = $2 AND started_at >= $3 AND started_at < $4";
        m.before = Some(db.value(sql, &[&self.id, &c.id, &before, &until]).await?).filter(|n: &i64| *n > 0);
        let heard = if self.app.recalls(m.from) { self.who_heard(c, m).await? } else { HashMap::new() };
        m.plays = plays.len() as i64;
        m.days = (1..=m.to.plus(-1.0).at(&zone).day() as i64).map(|day| Day { day, ..Default::default() }).collect();
        let mut spots: BTreeMap<String, i64> = BTreeMap::new();
        for p in &plays {
            let (id, started, title): (i64, Time, String) = (p.get(0), p.get(1), p.get(2));
            let at = started.at(&zone);
            // When the single listens are not there: how many people there were when it began.
            let people = if heard.is_empty() { p.get(4) } else { heard.get(&id).copied().unwrap_or_default() };
            m.seconds += p.get::<_, f64>(3);
            m.contacts += people;
            m.hours[at.hour() as usize] += 1;
            if let Some(d) = m.days.get_mut(at.day() as usize - 1) {
                d.plays += 1;
                d.people += people;
            }
            *spots.entry(title.clone()).or_default() += 1;
            m.times.push(Play { at: started, title, people });
        }
        m.spots = spots.into_iter().map(|(title, plays)| Spot { title, plays }).collect();
        m.spots.sort_by_key(|s| Reverse(s.plays));
        Ok(())
    }

    /// Counts the people who were there for a whole ad, for each time it went on air, and where they were.
    async fn who_heard(&self, c: &Campaign, m: &mut SponsorMonth) -> Result<HashMap<i64, i64>> {
        let sql = format!(
            "WITH x AS MATERIALIZED (SELECT h.id, l.hash, l.country, CASE WHEN l.city = '' THEN '' ELSE l.city || ', ' || l.country END AS city
                FROM song_histories h JOIN listeners l ON l.station_id = h.station_id AND l.device <> 'bot' AND {} && tstzrange(h.started_at, h.ended_at)
                    AND l.started_at <= h.started_at AND (l.ended_at IS NULL OR l.ended_at >= h.ended_at)
                WHERE h.station_id = $1 AND h.campaign_id = $2 AND h.started_at >= $3 AND h.started_at < $4 AND h.ended_at > h.started_at)
            SELECT grouping(id, country, city)::int8, coalesce(id, 0), coalesce(country, city, '') AS name, count(DISTINCT hash) AS people FROM x
            GROUP BY GROUPING SETS ((), (id), (country), (city)) ORDER BY 1, people DESC, name",
            listen_span("l")
        );
        let mut heard = HashMap::new();
        let full = m.level == "full"; // otherwise the same person is a new one every day
        for r in self.app.db.rows(&sql, &[&self.id, &c.id, &m.from, &m.to]).await? {
            let (part, play, name, people): (i64, i64, String, i64) = (r.get(0), r.get(1), r.get(2), r.get(3));
            let to = match part {
                7 if full => {
                    m.people = people;
                    continue;
                }
                3 => {
                    heard.insert(play, people);
                    continue;
                }
                _ if name.is_empty() || !full || people < ALONE => continue,
                5 => &mut m.countries,
                6 => &mut m.cities,
                _ => continue,
            };
            if to.len() < 6 {
                to.push(Place { name, people, seconds: 0.0 });
            }
        }
        Ok(heard)
    }

    /// The months, already over, in which the ads of a sponsor went on air.
    pub async fn sponsor_months(&self, campaign: i64) -> Result<Vec<String>> {
        let sql = "SELECT month FROM (SELECT to_char(started_at AT TIME ZONE $3, 'YYYY-MM') AS month FROM song_histories WHERE station_id = $1 AND campaign_id = $2
            UNION SELECT month FROM month_pages WHERE station_id = $1 AND campaign_id = $2) x WHERE month < $4 ORDER BY 1 DESC";
        Ok(self.app.db.list(sql, &[&self.id, &campaign, &self.zone_name(), &name_of(self.now().date())]).await?)
    }
}

fn zone_name(z: &TimeZone) -> String {
    either(z.iana_name().unwrap_or_default(), "UTC").into()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn when_a_month_begins_and_ends() {
        let now: ZonedDateTime = "2026-04-10T15:00:00[Europe/Rome]".parse().unwrap();
        let s = span("2026-03", &now).unwrap();
        assert!(s.over && s.to.since(s.from) == (31 * 24 - 1) as f64 * 3600.0, "the clocks change on the 29th: {s:?}");
        let s = span("2026-04", &now).unwrap();
        assert!(!s.over && s.to == Time::from(&now) && s.from.at(now.time_zone()).day() == 1, "{s:?}");
        for m in ["2026-05", "2026-13", "", "april", "2026-4", "2026-03-01"] {
            assert!(span(m, &now).is_err(), "{m}");
        }
    }

    /// The pages kept by 1.x are read here, and those kept here are read by 1.x if somebody goes back.
    #[test]
    fn reads_what_was_kept() {
        let page = serde_json::json!({"month": "2026-12", "from": "2026-12-01T00:00:00+01:00", "heard": {"seconds": 12.5, "people": 3}, "before": null, "best_day": {"day": 6},
            "tips": [{"kind": "empty_peak", "name": "", "day": 6, "hour": 20, "left": 0, "expected": 0, "plays": 0, "share": 0, "people": 24}], "peak_at": null});
        let m: Month = data::loose(page).unwrap();
        assert_eq!((m.heard.people, &*m.tips[0].kind, m.tips[0].hour), (3, "empty_peak", 20));
        assert_eq!(m.from, Time::parse("2026-11-30T23:00:00Z").unwrap());
        assert!(m.before.is_none() && m.peak_at.is_none() && m.best_day.is_some_and(|d| d.day == 6));
    }
}
