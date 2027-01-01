//! Who listened, to what, from where, and the lists that collecting societies ask for.

use crate::ctx::Cell;
use crate::{Answer, Ctx, Fault, Table, bad, missing};
use base::i18n;
use data::{Answered, QueueItem, SongRequest, Time, ToSql, Type};
use radio::{like, listen_span};
use serde_json::{Map, Value, json};
use std::collections::{BTreeMap, HashMap, HashSet};

pub fn routes(r: &mut Table) {
    const BASE: &str = "/api/stations/{station}/reports";
    macro_rules! on {
        ($method:literal, $sub:literal, $access:literal, $summary:literal, $h:expr) => {
            r.on($method, &format!("{BASE}{}", $sub), $access, $summary, $h)
        };
    }
    on!("GET", "/overview", "station:reports", "listening_in_the_period_compared", overview);
    on!("GET", "/platforms", "station:reports", "who_follows_on_the_other_platforms", platforms);
    on!("GET", "/audience", "station:reports", "where_and_how_people_listen", audience);
    on!("GET", "/songs", "station:reports", "track_chart_sort_seconds_people_plays", song_chart);
    on!("GET", "/artists", "station:reports", "artist_chart_sort_seconds_plays", artist_chart);
    on!("GET", "/songs/{song}", "station:reports", "a_track_over_time_playlist", song_report);
    on!("GET", "/playlists", "station:reports", "playlist_chart_format_csv", playlist_chart);
    on!("GET", "/advice", "station:reports", "advice_from_the_statistics", |c: Ctx| async move { c.json(&*c.engine().advice().await) });
    // Listeners.
    on!("GET", "/listeners/live", "station:reports", "who_is_listening_right_now", |c: Ctx| async move { c.json(&c.app.live_listeners(c.st.id).await) });
    on!("DELETE", "/listeners/live/{id}", "station:broadcast", "disconnect_a_listener", kick);
    on!("GET", "/listeners", "station:reports", "listening_history_format_csv", listeners);
    on!("GET", "/map", "station:reports", "points_on_the_map", map);
    // Tracks.
    on!("GET", "/timeline", "station:reports", "tracks_played_on_air_format_csv", timeline);
    on!("GET", "/votes", "station:reports", "how_much_tracks_are_liked", votes);
    on!("GET", "/requests", "station:view", "listener_requests", requests);
    on!("POST", "/requests/{id}/accept", "station:broadcast", "approve_a_request", accept);
    on!("DELETE", "/requests/{id}", "station:broadcast", "reject_a_request", reject);
    // Royalties.
    on!("GET", "/royalties", "station:reports", "list_of_tracks_for_royalties_format", royalties);
    on!("GET", "/royalties/missing", "station:reports", "tracks_with_credits_missing", credits_missing);
    on!("POST", "/royalties/missing", "station:media", "look_for_the_missing_credits", look_up_credits);
}

type Args<'a> = &'a [&'a (dyn ToSql + Sync)];
type Object = Map<String, Value>;

/// What a question to the database answers, a column for each name.
async fn table(c: &Ctx, sql: &str, args: Args<'_>) -> Result<Vec<Object>, Fault> {
    let read = |r: &data::Row| {
        let value = |(i, col): (usize, &Answered)| {
            let v = match *col.type_() {
                Type::INT4 => json!(r.get::<_, Option<i32>>(i)),
                Type::INT8 => json!(r.get::<_, Option<i64>>(i)),
                Type::FLOAT8 => json!(r.get::<_, Option<f64>>(i)),
                Type::BOOL => json!(r.get::<_, Option<bool>>(i)),
                Type::TIMESTAMPTZ => json!(r.get::<_, Option<Time>>(i)),
                _ => json!(r.get::<_, Option<String>>(i)),
            };
            (col.name().to_string(), v)
        };
        r.columns().iter().enumerate().map(value).collect()
    };
    Ok(c.app.db.rows(sql, args).await?.iter().map(read).collect())
}

fn num(o: &Object, k: &str) -> f64 {
    o.get(k).and_then(Value::as_f64).unwrap_or(0.0)
}

fn int(o: &Object, k: &str) -> i64 {
    o.get(k).and_then(Value::as_i64).unwrap_or(0)
}

fn text<'a>(o: &'a Object, k: &str) -> &'a str {
    o.get(k).and_then(Value::as_str).unwrap_or_default()
}

/// The chosen period plus the one before it, of the same length, for comparison. If the period is still in progress the comparison stops at
/// the same point: "today at 3 pm" is compared with "yesterday until 3 pm", not with the whole of yesterday.
pub struct Window {
    pub from: Time,
    pub to: Time,
    before: Time,
    before_to: Time,
    /// The full end of the period before, to draw its curve.
    before_end: Time,
    step: &'static str,
}

impl Ctx {
    pub fn window(&self, days: i64) -> Result<Window, Fault> {
        let (from, to) = self.range(days);
        if to <= from {
            return Err(bad("the_end_of_the_period_comes"));
        }
        let long = to.since(from);
        if long > 400.0 * 86400.0 {
            return Err(bad("choose_a_period_of_at_most_400"));
        }
        let n = ((long / 86400.0).round() as i64).max(1);
        let zone = self.zone();
        let back = |t: Time| t.at(&zone).checked_sub(jiff::Span::new().days(n)).map(|z| Time::from(&z)).unwrap_or(t);
        let (before, before_end, now) = (back(from), back(to), Time::now());
        let before_to = if now < to && now > from { before.plus(now.since(from)) } else { before_end };
        Ok(Window { from, to, before, before_to, before_end, step: if long > 72.0 * 3600.0 { "day" } else { "hour" } })
    }

    /// Splits the period into hours or days of the time zone of the station, which can last 23 or 25 hours: a table `d` with `a` and `b`.
    fn buckets(&self, from: Time, to: Time, step: &str) -> String {
        if step == "day" {
            let zone = self.zone();
            let (name, day) = (self.st.timezone.replace('\'', "''"), |t: Time| t.at(&zone).date());
            return format!(
                "WITH d AS (SELECT g AT TIME ZONE '{name}' AS a, (g + interval '1 day') AT TIME ZONE '{name}' AS b
                    FROM generate_series('{}'::timestamp, '{}'::timestamp - interval '1 day', interval '1 day') g)",
                day(from),
                day(to)
            );
        }
        format!(
            "WITH d AS (SELECT g AS a, g + interval '1 hour' AS b FROM generate_series('{}'::timestamptz, '{}'::timestamptz - interval '1 hour', interval '1 hour') g)",
            from.stamp(),
            to.stamp()
        )
    }

    /// Where the station is on air at this moment besides its own addresses, the busiest first.
    pub fn elsewhere(&self) -> Vec<radio::Away> {
        let mut l = self.app.elsewhere(self.st.id);
        l.sort_by_key(|x| -x.viewers.unwrap_or(-1));
        l
    }

    fn art(&self, o: &mut Object) {
        let base = format!("/api/public/{}/art/", self.st.short_name);
        let (id, at) = (text(o, "unique_id").to_string(), int(o, "art_at"));
        o.remove("unique_id");
        o.remove("art_at");
        o.insert("art".into(), if id.is_empty() || at == 0 { base + "default" } else { format!("{base}{id}?v={at}") }.into());
    }
}

// ---------------------------------------------------------------- the period, as a whole

async fn summary(c: &Ctx, from: Time, to: Time) -> Result<Object, Fault> {
    let sql = format!(
        "SELECT count(*) AS sessions, count(DISTINCT hash) AS \"unique\",
            coalesce(sum(extract(epoch FROM LEAST(coalesce(ended_at, now()), $3) - GREATEST(started_at, $2))), 0)::float8 AS seconds
        FROM listeners l WHERE station_id = $1 AND device <> 'bot' AND {} && tstzrange($2, $3)",
        listen_span("l")
    );
    let mut s = table(c, &sql, &[&c.st.id, &from, &to]).await?.pop().unwrap_or_default();
    // Whoever follows on another platform counts too, except among the people: nobody tells who they are.
    let sql = "SELECT GREATEST(a.peak, v.peak) AS peak, ((a.time + v.time) / GREATEST(a.samples, 1))::float8 AS avg, (v.time * 60)::float8 AS elsewhere FROM
        (SELECT coalesce(max(max), 0) AS peak, coalesce(sum(avg*samples), 0) AS time, coalesce(sum(samples), 0) AS samples FROM analytics
            WHERE station_id = $1 AND period = 'hour' AND moment >= $2 AND moment < $3) a,
        (SELECT coalesce(max(max) FILTER (WHERE kind = 'all'), 0) AS peak, coalesce(sum(avg*samples) FILTER (WHERE kind <> 'all'), 0) AS time FROM viewer_samples
            WHERE station_id = $1 AND moment >= $2 AND moment < $3) v";
    s.extend(table(c, sql, &[&c.st.id, &from, &to]).await?.pop().unwrap_or_default());
    let all = num(&s, "seconds") + num(&s, "elsewhere");
    s.insert("seconds".into(), all.into());
    Ok(s)
}

async fn series(c: &Ctx, from: Time, to: Time, step: &str) -> Result<Vec<Object>, Fault> {
    let sql = format!(
        "{} SELECT d.a AS t, ((x.time + v.time) / GREATEST(x.samples, 1))::float8 AS avg, GREATEST(x.max, v.max) AS max, l.\"unique\", (l.seconds + v.time * 60)::float8 AS seconds FROM d,
        LATERAL (SELECT coalesce(sum(avg*samples), 0) AS time, coalesce(sum(samples), 0) AS samples, coalesce(max(max), 0) AS max FROM analytics
            WHERE station_id = $1 AND period = 'hour' AND moment >= d.a AND moment < d.b) x,
        LATERAL (SELECT coalesce(sum(avg*samples) FILTER (WHERE kind <> 'all'), 0) AS time, coalesce(max(max) FILTER (WHERE kind = 'all'), 0) AS max FROM viewer_samples
            WHERE station_id = $1 AND moment >= d.a AND moment < d.b) v,
        LATERAL (SELECT count(DISTINCT hash) AS \"unique\", coalesce(sum(extract(epoch FROM LEAST(coalesce(l.ended_at, now()), d.b) - GREATEST(l.started_at, d.a))), 0) AS seconds
            FROM listeners l WHERE l.station_id = $1 AND l.device <> 'bot' AND {} && tstzrange(d.a, d.b)) l ORDER BY d.a",
        c.buckets(from, to, step),
        listen_span("l")
    );
    table(c, &sql, &[&c.st.id]).await
}

async fn overview(c: Ctx) -> Answer {
    let w = c.window(7)?;
    let sql = "SELECT extract(isodow FROM moment AT TIME ZONE $4)::int AS dow, extract(hour FROM moment AT TIME ZONE $4)::int AS hour,
            coalesce(sum(avg*samples) / NULLIF(sum(samples), 0), 0)::float8 AS avg
        FROM analytics WHERE station_id = $1 AND period = 'hour' AND moment >= $2 AND moment < $3 GROUP BY 1, 2 ORDER BY 1, 2";
    let heat = table(&c, sql, &[&c.st.id, &w.from, &w.to, &c.st.timezone]).await?;
    c.json(&json!({
        "from": w.from, "to": w.to, "step": w.step, "level": c.app.settings().analytics_level,
        "summary": summary(&c, w.from, w.to).await?, "previous": summary(&c, w.before, w.before_to).await?,
        "series": series(&c, w.from, w.to, w.step).await?, "previous_series": series(&c, w.before, w.before_end, w.step).await?,
        "heatmap": heat, "platforms": platform_stats(&c, &w, "").await?, "platform_cells": viewer_points(&c, &w, "").await?,
    }))
}

async fn audience(c: Ctx) -> Answer {
    let w = c.window(7)?;
    let during = format!("station_id = $1 AND device <> 'bot' AND {} && tstzrange($2, $3)", listen_span("l"));
    let args: Args = &[&c.st.id, &w.from, &w.to];
    // All the rankings at once: the listens are read a single time, and whoever comes back every day counts as one row.
    let sql = format!(
        "WITH l AS MATERIALIZED (SELECT hash, country, CASE WHEN city = '' THEN '' ELSE city || ', ' || country END AS city, client, os, device, mount, count(*) AS n,
                sum(extract(epoch FROM LEAST(coalesce(ended_at, now()), $3) - GREATEST(started_at, $2))) AS seconds FROM listeners l WHERE {during} GROUP BY 1, 2, 3, 4, 5, 6, 7),
            g AS (SELECT grouping(country, city, client, os, device, mount) AS part, coalesce(country, city, client, os, device, mount, '') AS name,
                sum(n)::bigint AS n, count(DISTINCT hash) AS \"unique\", sum(seconds)::float8 AS seconds FROM l GROUP BY GROUPING SETS ((country), (city), (client), (os), (device), (mount)))
        SELECT part, name, n, \"unique\", seconds FROM (SELECT *, row_number() OVER (PARTITION BY part ORDER BY seconds DESC, name) AS pos FROM g) x WHERE pos <= 30 ORDER BY part, pos"
    );
    let all = table(&c, &sql, args).await?;
    // The column counts from the left in grouping(): its bit is the one missing.
    let by = |column: i64, most: usize| -> Vec<Object> {
        let mine = all.iter().filter(|x| int(x, "part") == 63 & !(32 >> column)).take(most);
        mine.map(|x| x.iter().filter(|(k, _)| *k != "part").map(|(k, v)| (k.clone(), v.clone())).collect()).collect()
    };
    // How long a listen lasts: the upper limit of each range, in minutes.
    let sql = format!(
        "SELECT (coalesce(percentile_cont(0.5) WITHIN GROUP (ORDER BY d), 0) * 60)::float8 AS typical, count(*) FILTER (WHERE d < 1) AS a, count(*) FILTER (WHERE d >= 1 AND d < 5) AS b,
            count(*) FILTER (WHERE d >= 5 AND d < 15) AS c, count(*) FILTER (WHERE d >= 15 AND d < 30) AS d, count(*) FILTER (WHERE d >= 30 AND d < 60) AS e,
            count(*) FILTER (WHERE d >= 60 AND d < 180) AS f, count(*) FILTER (WHERE d >= 180) AS g
        FROM (SELECT (extract(epoch FROM coalesce(ended_at, now()) - started_at) / 60)::float8 AS d FROM listeners l WHERE {during}) x"
    );
    let one = table(&c, &sql, args).await?.pop().unwrap_or_default();
    let stays: Vec<Value> =
        [("a", 1), ("b", 5), ("c", 15), ("d", 30), ("e", 60), ("f", 180), ("g", 0)].iter().map(|(k, m)| json!({"upto": m, "n": int(&one, k)})).collect();
    let mut back = Value::Null;
    // With anonymous statistics, someone coming back the next day cannot be recognized.
    if c.app.settings().analytics_level == "full" {
        let sql = format!(
            "SELECT count(*) FROM (SELECT DISTINCT hash FROM listeners l WHERE {during}) x WHERE EXISTS (SELECT 1 FROM listeners o WHERE o.hash = x.hash AND o.station_id = $1 AND o.started_at < $2)"
        );
        back = c.app.db.value::<i64>(&sql, args).await?.into();
    }
    c.json(&json!({"countries": by(0, 30), "cities": by(1, 15), "clients": by(2, 15), "systems": by(3, 10), "devices": by(4, 7), "mounts": by(5, 20),
        "stays": stays, "typical_seconds": num(&one, "typical"), "returning": back}))
}

// ---------------------------------------------------------------- charts

/// Where a track comes from: a playlist, a live show, a request. A deleted playlist leaves its plays behind, and they end up in "other".
const SOURCE: &str =
    "CASE WHEN p.id IS NOT NULL THEN p.id::text WHEN h.streamer_id IS NOT NULL THEN 'live' WHEN h.request_id IS NOT NULL THEN 'requests' ELSE 'other' END";
const AIR: &str = "extract(epoch FROM coalesce(h.ended_at, now()) - h.started_at)";

/// How many rows, and whether they are for a file.
fn how_many(c: &Ctx) -> (i64, bool) {
    if c.q("format") == "csv" { (100_000, true) } else { (c.q_int("limit", 50, 200), false) }
}

async fn song_stats(c: &Ctx, w: &Window, sort: &str, playlist: &str, most: i64) -> Result<Vec<Object>, Fault> {
    let (filter, order) = match sort {
        "plays" => ("", "plays DESC"),
        "gain" => ("WHERE cur.delta > 0", "delta DESC"),
        "loss" => ("WHERE cur.delta < 0", "delta ASC"),
        "votes" => ("WHERE v.song_id IS NOT NULL", "coalesce(v.up, 0) - coalesce(v.down, 0) DESC"),
        "seconds" | "people" => ("WHERE cur.seconds > 0", "seconds DESC"),
        _ => ("", "seconds DESC"),
    };
    let from = if playlist.is_empty() { "$7 = ''".to_string() } else { format!("{SOURCE} = $7") };
    // People are counted only for the most played tracks, then the list is sorted again.
    let fetch = if sort == "people" { most.max(200) } else { most };
    let sql = format!(
        "WITH cur AS (SELECT h.song_id, max(h.title) AS title, max(h.artist) AS artist, max(h.media_id) AS media_id, count(*) AS plays, coalesce(sum(h.listen_seconds), 0) AS seconds,
                coalesce(sum({AIR}), 0) AS air, coalesce(avg(h.delta) FILTER (WHERE h.ended_at IS NOT NULL), 0) AS delta
                FROM song_histories h LEFT JOIN playlists p ON p.id = h.playlist_id
                WHERE h.station_id = $1 AND h.visible AND h.song_id <> '' AND h.started_at >= $2 AND h.started_at < $3 AND {from} GROUP BY h.song_id),
            old AS (SELECT song_id, rank() OVER (ORDER BY sum(listen_seconds) DESC) AS prev FROM song_histories
                WHERE station_id = $1 AND visible AND song_id <> '' AND started_at >= $4 AND started_at < $5 GROUP BY song_id HAVING sum(listen_seconds) > 0),
            v AS (SELECT song_id, count(*) FILTER (WHERE value > 0) AS up, count(*) FILTER (WHERE value < 0) AS down FROM song_votes
                WHERE station_id = $1 AND created_at >= $2 AND created_at < $3 GROUP BY song_id)
        SELECT cur.song_id, cur.title, cur.artist, cur.plays, cur.seconds::float8 AS seconds, cur.air::float8 AS air, cur.delta::float8 AS delta, old.prev, coalesce(v.up, 0) AS up,
            coalesce(v.down, 0) AS down, coalesce(m.unique_id, '') AS unique_id, coalesce(m.art_at, 0) AS art_at
        FROM cur LEFT JOIN old USING (song_id) LEFT JOIN v USING (song_id) LEFT JOIN media m ON m.id = cur.media_id AND m.storage_id = $6 {filter}
        ORDER BY {order}, cur.plays DESC, cur.title LIMIT $8"
    );
    let mut out = table(c, &sql, &[&c.st.id, &w.from, &w.to, &w.before, &w.before_to, &c.st.media_storage_id, &playlist, &fetch]).await?;
    if out.is_empty() {
        return Ok(out);
    }
    let ids: Vec<&str> = out.iter().map(|o| text(o, "song_id")).collect();
    let from = from.replace("$7", "$5");
    let sql = format!(
        "SELECT h.song_id, count(DISTINCT l.hash) FROM song_histories h LEFT JOIN playlists p ON p.id = h.playlist_id
            JOIN listeners l ON l.station_id = h.station_id AND l.device <> 'bot' AND {} && tstzrange(h.started_at, coalesce(h.ended_at, now()))
        WHERE h.station_id = $1 AND h.started_at >= $2 AND h.started_at < $3 AND h.song_id = ANY ($4) AND {from} GROUP BY 1",
        listen_span("l")
    );
    let rows = c.app.db.rows(&sql, &[&c.st.id, &w.from, &w.to, &ids, &playlist]).await?;
    let people: HashMap<String, i64> = rows.iter().map(|r| (r.get(0), r.get(1))).collect();
    for o in &mut out {
        let n = people.get(text(o, "song_id")).copied().unwrap_or(0);
        o.insert("people".into(), n.into());
        c.art(o);
    }
    if sort == "people" {
        out.sort_by_key(|o| -int(o, "people"));
        out.truncate(most as usize);
    }
    number(&mut out);
    Ok(out)
}

fn number(l: &mut [Object]) {
    for (i, o) in l.iter_mut().enumerate() {
        o.insert("pos".into(), (i + 1).into());
    }
}

fn hours(o: &Object, k: &str) -> Cell {
    Cell::Decimal(num(o, k) / 3600.0)
}

/// How many were listening, on average.
fn heads(o: &Object) -> Cell {
    Cell::Decimal(num(o, "seconds") / num(o, "air").max(1.0))
}

async fn song_chart(c: Ctx) -> Answer {
    let w = c.window(7)?;
    c.app.fill_listened().await?;
    let (most, file) = how_many(&c);
    let rows = song_stats(&c, &w, &c.q("sort"), &c.q("playlist"), most).await?;
    if file {
        let head = ["position", "title", "artist", "hours_listened", "people", "plays", "average_listeners", "average_change", "likes", "dislikes"];
        let line = |r: &Object| -> Vec<Cell> {
            vec![
                int(r, "pos").into(),
                text(r, "title").into(),
                text(r, "artist").into(),
                hours(r, "seconds"),
                int(r, "people").into(),
                int(r, "plays").into(),
                heads(r),
                Cell::Decimal(num(r, "delta")),
                int(r, "up").into(),
                int(r, "down").into(),
            ]
        };
        return c.csv(&format!("track-chart-{}.csv", c.st.short_name), &head, rows.iter().map(line).collect());
    }
    let sql = format!(
        "SELECT count(DISTINCT song_id) AS songs, count(*) AS plays, coalesce(sum(listen_seconds), 0)::float8 AS seconds, coalesce(sum({AIR}), 0)::float8 AS air
        FROM song_histories h WHERE station_id = $1 AND visible AND song_id <> '' AND started_at >= $2 AND started_at < $3"
    );
    let total = table(&c, &sql, &[&c.st.id, &w.from, &w.to]).await?.pop();
    c.json(&json!({"total": total, "rows": rows}))
}

/// Adds up the tracks of each artist, the ones played together with others too.
async fn artist_chart(c: Ctx) -> Answer {
    let w = c.window(7)?;
    c.app.fill_listened().await?;
    let (most, file) = how_many(&c);
    let order = if c.q("sort") == "plays" { "plays DESC, seconds DESC" } else { "seconds DESC, plays DESC" };
    let sql = format!(
        "WITH plays AS (SELECT h.song_id, h.started_at, coalesce(h.listen_seconds, 0) AS seconds, {AIR} AS air, trim(a.name) AS name, m.unique_id, m.art_at
                FROM song_histories h LEFT JOIN media m ON m.id = h.media_id
                CROSS JOIN LATERAL jsonb_array_elements_text(CASE WHEN jsonb_typeof(m.artists) = 'array' AND m.artists <> '[]' THEN m.artists ELSE jsonb_build_array(h.artist) END) a(name)
                WHERE h.station_id = $1 AND h.visible AND h.streamer_id IS NULL AND h.started_at >= $2 AND h.started_at < $3 AND trim(a.name) <> '')
        SELECT mode() WITHIN GROUP (ORDER BY name) AS name, count(DISTINCT song_id) AS songs, count(*) AS plays, sum(seconds)::float8 AS seconds, sum(air)::float8 AS air,
            (array_agg(unique_id ORDER BY started_at DESC) FILTER (WHERE art_at > 0))[1] AS unique_id, (array_agg(art_at ORDER BY started_at DESC) FILTER (WHERE art_at > 0))[1] AS art_at
        FROM plays GROUP BY lower(name) ORDER BY {order}, 1 LIMIT $4"
    );
    let mut rows = table(&c, &sql, &[&c.st.id, &w.from, &w.to, &most]).await?;
    rows.iter_mut().for_each(|o| c.art(o));
    number(&mut rows);
    if file {
        let head = ["position", "artist", "hours_listened", "tracks", "plays", "average_listeners"];
        let line = |r: &Object| -> Vec<Cell> {
            vec![int(r, "pos").into(), text(r, "name").into(), hours(r, "seconds"), int(r, "songs").into(), int(r, "plays").into(), heads(r)]
        };
        return c.csv(&format!("artist-chart-{}.csv", c.st.short_name), &head, rows.iter().map(line).collect());
    }
    c.json(&json!({"rows": rows}))
}

async fn song_report(c: Ctx) -> Answer {
    let w = c.window(7)?;
    c.app.fill_listened().await?;
    let (song, playlist) = (c.piece("song").to_string(), c.q("playlist"));
    // Only the plays that come from that playlist.
    let from = if playlist.is_empty() { "$3 = ''".to_string() } else { format!("{SOURCE} = $3") };
    let sql = format!(
        "{} SELECT d.a AS t, coalesce(sum(h.listen_seconds), 0)::float8 AS seconds, count(h.id) AS plays FROM d
            LEFT JOIN (song_histories h LEFT JOIN playlists p ON p.id = h.playlist_id) ON h.station_id = $1 AND h.song_id = $2 AND h.started_at >= d.a AND h.started_at < d.b AND {from}
        GROUP BY d.a ORDER BY d.a",
        c.buckets(w.from, w.to, w.step)
    );
    let points = table(&c, &sql, &[&c.st.id, &song, &playlist]).await?;
    let sql = format!(
        "SELECT h.started_at, coalesce(p.name, CASE WHEN h.streamer_id IS NOT NULL THEN $6 WHEN h.request_id IS NOT NULL THEN $7 ELSE '' END) AS source, h.listeners_start, h.delta,
            coalesce(h.listen_seconds, 0)::float8 AS seconds
        FROM song_histories h LEFT JOIN playlists p ON p.id = h.playlist_id
        WHERE h.station_id = $1 AND h.song_id = $2 AND h.started_at >= $4 AND h.started_at < $5 AND {from} ORDER BY h.started_at DESC LIMIT 50"
    );
    let plays = table(&c, &sql, &[&c.st.id, &song, &playlist, &w.from, &w.to, &i18n::note("live_shows", &[]), &i18n::note("requests", &[])]).await?;
    c.json(&json!({"step": w.step, "series": points, "plays": plays}))
}

async fn playlist_chart(c: Ctx) -> Answer {
    let w = c.window(7)?;
    c.app.fill_listened().await?;
    let sql = format!(
        "SELECT {SOURCE} AS key, coalesce(max(p.name), '') AS name, count(*) FILTER (WHERE h.started_at >= $2) AS plays, count(DISTINCT h.song_id) FILTER (WHERE h.started_at >= $2) AS songs,
            coalesce(sum({AIR}) FILTER (WHERE h.started_at >= $2), 0)::float8 AS air,
            coalesce(sum(h.listen_seconds) FILTER (WHERE h.started_at >= $2), 0)::float8 AS seconds, coalesce(sum(h.listen_seconds) FILTER (WHERE h.started_at < $2), 0)::float8 AS prev_seconds,
            coalesce(avg(h.delta) FILTER (WHERE h.started_at >= $2 AND h.ended_at IS NOT NULL), 0)::float8 AS delta
        FROM song_histories h LEFT JOIN playlists p ON p.id = h.playlist_id
        WHERE h.station_id = $1 AND ((h.started_at >= $2 AND h.started_at < $3) OR (h.started_at >= $4 AND h.started_at < $5)) GROUP BY 1 ORDER BY seconds DESC, air DESC"
    );
    let mut rows = table(&c, &sql, &[&c.st.id, &w.from, &w.to, &w.before, &w.before_to]).await?;
    let people = people_by_source(&c, &w).await?;
    rows.retain(|o| int(o, "plays") > 0);
    for o in &mut rows {
        let name = match text(o, "key") {
            "live" => "live_shows",
            "requests" => "requests",
            "other" => "outside_any_playlist",
            _ => "",
        };
        if !name.is_empty() {
            o.insert("name".into(), i18n::note(name, &[]).into());
        }
        let n = people.get(text(o, "key")).copied().unwrap_or(0);
        o.insert("people".into(), n.into());
    }
    if c.q("format") == "csv" {
        let head = ["playlist", "hours_listened", "hours_on_air", "average_listeners", "people", "plays", "different_tracks", "average_change"];
        let line = |r: &Object| -> Vec<Cell> {
            let n = |k| Cell::Number(int(r, k));
            vec![text(r, "name").into(), hours(r, "seconds"), hours(r, "air"), heads(r), n("people"), n("plays"), n("songs"), Cell::Decimal(num(r, "delta"))]
        };
        return c.csv(&format!("playlist-chart-{}.csv", c.st.short_name), &head, rows.iter().map(line).collect());
    }
    let days = c.buckets(w.from, w.to, w.step);
    let sql = format!(
        "{days} SELECT d.a AS t, {SOURCE} AS key, coalesce(sum(h.listen_seconds), 0)::float8 AS seconds FROM d JOIN song_histories h ON h.station_id = $1 AND h.started_at >= d.a AND h.started_at < d.b
            LEFT JOIN playlists p ON p.id = h.playlist_id GROUP BY 1, 2 HAVING sum(h.listen_seconds) > 0 ORDER BY 1"
    );
    let cells = table(&c, &sql, &[&c.st.id]).await?;
    let times: Vec<Time> = c.app.db.list(&format!("{days} SELECT a FROM d ORDER BY a"), &[]).await?;
    // Active, but nothing aired from them in the period.
    let sql = "SELECT name FROM playlists p WHERE station_id = $1 AND is_enabled AND NOT EXISTS (SELECT 1 FROM song_histories h
        WHERE h.playlist_id = p.id AND h.station_id = p.station_id AND h.started_at >= $2 AND h.started_at < $3) ORDER BY name";
    let silent: Vec<String> = c.app.db.list(sql, &[&c.st.id, &w.from, &w.to]).await?;
    c.json(&json!({"step": w.step, "times": times, "rows": rows, "cells": cells, "silent": silent}))
}

/// How many different people heard each source. The database would have to join every listen with all the tracks heard in it, tens of millions
/// of rows for a year of a busy station: here a listen only goes through the tracks it met.
async fn people_by_source(c: &Ctx, w: &Window) -> Result<BTreeMap<String, usize>, Fault> {
    let ms = |x: &str| format!("(extract(epoch FROM {x}) * 1000)::bigint");
    let sql = format!(
        "SELECT {SOURCE}, {}, {} FROM song_histories h LEFT JOIN playlists p ON p.id = h.playlist_id
        WHERE h.station_id = $1 AND h.started_at >= $2 AND h.started_at < $3 ORDER BY h.started_at",
        ms("h.started_at"),
        ms("coalesce(h.ended_at, now())")
    );
    let mut air: Vec<(String, i64, i64, i64)> = vec![]; // with the latest end up to there
    for r in c.app.db.rows(&sql, &[&c.st.id, &w.from, &w.to]).await? {
        let end: i64 = r.get(2);
        air.push((r.get(0), r.get(1), end, air.last().map_or(end, |a| a.3.max(end))));
    }
    if air.is_empty() {
        return Ok(BTreeMap::new());
    }
    let mut heard: BTreeMap<&str, HashSet<i64>> = air.iter().map(|a| (&*a.0, HashSet::new())).collect();
    let sql = format!(
        "SELECT hashtextextended(hash, 0), {}, {} FROM listeners l WHERE station_id = $1 AND device <> 'bot' AND {} && tstzrange($2, $3)",
        ms("started_at"),
        ms("coalesce(ended_at, now())"),
        listen_span("l")
    );
    for r in c.app.db.rows(&sql, &[&c.st.id, &w.from, &w.to.plus(86400.0)]).await? {
        let (who, from, to): (i64, i64, i64) = (r.get(0), r.get(1), r.get(2));
        let first = air.partition_point(|a| a.3 <= from);
        for a in air[first..].iter().take_while(|a| a.1 < to).filter(|a| a.2 > from) {
            heard.get_mut(&*a.0).expect("they are all there").insert(who);
        }
    }
    Ok(heard.into_iter().map(|(k, h)| (k.to_string(), h.len())).collect())
}

// ---------------------------------------------------------------- the other platforms

/// Where viewers can be counted, as people call it.
fn platform_name(p: &str) -> Option<&'static str> {
    [("discord", "Discord"), ("youtube", "YouTube"), ("twitch", "Twitch"), ("telegram", "Telegram"), ("kick", "Kick"), ("tv", "TV")]
        .iter()
        .find(|x| x.0 == p)
        .map(|x| x.1)
}

/// Adds up each platform in the period. `only` picks one of them.
async fn platform_stats(c: &Ctx, w: &Window, only: &str) -> Result<Vec<Object>, Fault> {
    let sql = "SELECT platform, coalesce(sum(avg*samples*60) FILTER (WHERE moment >= $2), 0)::float8 AS seconds, coalesce(sum(avg*samples*60) FILTER (WHERE moment < $2), 0)::float8 AS prev_seconds,
            coalesce(sum(samples*60) FILTER (WHERE moment >= $2), 0)::float8 AS air, coalesce(max(max) FILTER (WHERE moment >= $2), 0) AS peak
        FROM viewer_samples WHERE station_id = $1 AND kind <> 'all' AND ($6 = '' OR platform = $6) AND ((moment >= $2 AND moment < $3) OR (moment >= $4 AND moment < $5))
        GROUP BY platform ORDER BY seconds DESC, platform";
    let mut out = table(c, sql, &[&c.st.id, &w.from, &w.to, &w.before, &w.before_to, &only]).await?;
    for o in &mut out {
        let p = text(o, "platform");
        let name = platform_name(p).unwrap_or(p).to_string();
        let avg = num(o, "seconds") / num(o, "air").max(60.0);
        o.insert("name".into(), name.into());
        o.insert("avg".into(), avg.into());
    }
    Ok(out)
}

async fn viewer_points(c: &Ctx, w: &Window, only: &str) -> Result<Vec<Object>, Fault> {
    let sql = format!(
        "{} SELECT d.a AS t, v.platform, sum(v.avg*v.samples*60)::float8 AS seconds, (sum(v.avg*v.samples)/sum(v.samples))::float8 AS avg, max(v.max) AS max
        FROM d JOIN viewer_samples v ON v.station_id = $1 AND v.kind <> 'all' AND ($2 = '' OR v.platform = $2) AND v.moment >= d.a AND v.moment < d.b GROUP BY 1, 2 ORDER BY 1, 2",
        c.buckets(w.from, w.to, w.step)
    );
    table(c, &sql, &[&c.st.id, &only]).await
}

/// Puts back together the lives and the calls of a platform: a pause of a quarter of an hour ends one.
async fn shows(c: &Ctx, w: &Window, platform: &str, most: i64) -> Result<Vec<Object>, Fault> {
    let sql = "WITH x AS (SELECT *, CASE WHEN moment - lag(moment) OVER v <= interval '15 minutes' THEN 0 ELSE 1 END AS starts FROM viewer_samples
            WHERE station_id = $1 AND kind <> 'all' AND platform = $2 AND moment >= $3 AND moment < $4 WINDOW v AS (PARTITION BY kind, ref_id ORDER BY moment)),
        y AS (SELECT *, sum(starts) OVER (PARTITION BY kind, ref_id ORDER BY moment) AS n FROM x)
        SELECT kind, (array_agg(name ORDER BY moment DESC))[1] AS name, min(moment) AS start, LEAST(max(moment) + interval '5 minutes', now()) AS \"end\",
            sum(avg*samples*60)::float8 AS seconds, sum(samples*60)::float8 AS air, max(max) AS peak, (sum(avg*samples)/sum(samples))::float8 AS avg
        FROM y GROUP BY kind, ref_id, n ORDER BY start DESC LIMIT $5";
    table(c, sql, &[&c.st.id, &platform, &w.from, &w.to, &most]).await
}

/// The people who follow the station on other platforms: the lives sent to Telegram, Twitch, YouTube and Kick, and the calls of Telegram and
/// Discord. Each one is counted once a minute, so an answer is worth a minute of everybody in it.
async fn platforms(c: Ctx) -> Answer {
    let w = c.window(7)?;
    let one = c.q("platform");
    if !one.is_empty() && platform_name(&one).is_none() {
        return Err(bad("unknown_platform"));
    }
    if c.q("format") == "csv" {
        let mut rows = vec![];
        for p in platform_stats(&c, &w, &one).await? {
            for x in shows(&c, &w, text(&p, "platform"), 100_000).await? {
                let at = |k| Cell::Text(Time::parse(text(&x, k)).map(|t| when(&c, t)).unwrap_or_default());
                rows.push(vec![
                    text(&p, "name").into(),
                    text(&x, "name").into(),
                    at("start"),
                    at("end"),
                    hours(&x, "seconds"),
                    Cell::Decimal(num(&x, "avg")),
                    int(&x, "peak").into(),
                ]);
            }
        }
        return c.csv(&format!("platforms-{}.csv", c.st.short_name), &["platform", "name", "start", "end", "hours_listened", "average", "peak"], rows);
    }
    let times: Vec<Time> = c.app.db.list(&format!("{} SELECT a FROM d ORDER BY a", c.buckets(w.from, w.to, w.step)), &[]).await?;
    let mut out = json!({"step": w.step, "times": times, "rows": platform_stats(&c, &w, &one).await?, "cells": viewer_points(&c, &w, &one).await?, "now": c.elsewhere()});
    if !one.is_empty() {
        out["shows"] = json!(shows(&c, &w, &one, 100).await?);
    }
    c.json(&out)
}

// ---------------------------------------------------------------- listeners

fn when(c: &Ctx, t: Time) -> String {
    t.at(&c.zone()).strftime("%Y-%m-%d %H:%M:%S").to_string()
}

async fn kick(c: Ctx) -> Answer {
    if !c.app.kick_listener(c.st.id, c.piece("id").parse().unwrap_or(0)) {
        return Err(bad("this_listener_has_already_left"));
    }
    c.ok()
}

async fn listeners(c: Ctx) -> Answer {
    let (from, to) = c.range(1);
    let (country, least) = (c.q("country"), c.q_int("min", 0, 1 << 30));
    let rest = "WHERE station_id = $1 AND started_at < $3 AND coalesce(ended_at, now()) > $2 AND ($4 = '' OR country = $4)
        AND ($5::bigint = 0 OR extract(epoch FROM coalesce(ended_at, now()) - started_at) >= $5::bigint)";
    let args: Args = &[&c.st.id, &from, &to, &country, &least];
    let seconds = |l: &data::Listener| l.ended_at.unwrap_or_else(Time::now).since(l.started_at);
    let db = &c.app.db;
    if c.q("format") == "csv" {
        let head = ["start", "end", "seconds", "ip", "stream", "program", "system", "device", "country", "region", "city", "user_agent"];
        let l = db.all::<data::Listener>(&format!("{rest} ORDER BY started_at"), args).await?;
        let line = |l: data::Listener| -> Vec<Cell> {
            let (s, end) = (seconds(&l) as i64, l.ended_at.map(|t| when(&c, t)).unwrap_or_default());
            let mut out: Vec<Cell> = vec![when(&c, l.started_at).into(), end.into(), s.into()];
            out.extend([l.ip, l.mount, l.client, l.os, l.device, l.country, l.region, l.city, l.user_agent].map(Cell::from));
            out
        };
        return c.csv(&format!("listeners-{}.csv", c.st.short_name), &head, l.into_iter().map(line).collect());
    }
    let total = db.count::<data::Listener>(rest, args).await?;
    let page = format!("{rest} ORDER BY started_at DESC LIMIT {} OFFSET {}", c.q_int("limit", 100, 500), c.q_int("offset", 0, 1 << 30));
    let mut l = db.all::<data::Listener>(&page, args).await?;
    l.iter_mut().for_each(|l| l.seconds = seconds(l));
    c.json(&json!({"total": total, "rows": l}))
}

async fn map(c: Ctx) -> Answer {
    let (from, to) = c.range(7);
    let sql = format!(
        "SELECT lat, lon, max(city) AS city, max(country) AS country, count(*) AS n FROM
            (SELECT round(lat::numeric, 1)::float8 AS lat, round(lon::numeric, 1)::float8 AS lon, hash, max(city) AS city, max(country) AS country FROM listeners l
                WHERE station_id = $1 AND {} && tstzrange($2, $3) AND (lat <> 0 OR lon <> 0) GROUP BY 1, 2, 3) x
        GROUP BY 1, 2 ORDER BY n DESC, lat, lon LIMIT 1000",
        listen_span("l")
    );
    c.json(&table(&c, &sql, &[&c.st.id, &from, &to]).await?)
}

// ---------------------------------------------------------------- tracks

async fn timeline(c: Ctx) -> Answer {
    let (from, to) = c.range(1);
    let words = format!("%{}%", like(c.q("q").trim()));
    let hidden = c.q("jingles") == "1";
    let rest = "FROM song_histories h LEFT JOIN playlists p ON p.id = h.playlist_id LEFT JOIN streamers d ON d.id = h.streamer_id
        WHERE h.station_id = $1 AND h.started_at >= $2 AND h.started_at < $3 AND ($4 = '%%' OR (h.title || ' ' || h.artist || ' ' || h.album) ILIKE $4) AND ($5 OR h.visible)";
    let what = "SELECT h.id, h.station_id, h.started_at, h.ended_at, h.song_id, h.media_id, h.playlist_id, h.streamer_id, h.request_id, h.campaign_id, h.announce_id, h.host, h.relayed, h.title, h.artist,
        h.album, h.duration::float8 AS duration, h.listeners_start, h.listeners_end, h.unique_listeners, h.delta, h.visible, h.listen_seconds::float8 AS listen_seconds,
        coalesce(p.name, h.relayed, '') AS playlist, coalesce(nullif(d.display_name, ''), d.username, '') AS streamer";
    let args: Args = &[&c.st.id, &from, &to, &words, &hidden];
    if c.q("format") == "csv" {
        let head = ["date", "time", "title", "artist", "album", "length", "listeners", "change", "playlist", "dj", "request"];
        let rows = table(&c, &format!("{what} {rest} ORDER BY h.started_at"), args).await?;
        let line = |r: &Object| -> Vec<Cell> {
            let (day, time) = day_and_time(&c, r, "started_at");
            let t = |k| Cell::from(text(r, k));
            let asked = if r["request_id"].is_null() { String::new() } else { c.t("yes", &[]) };
            let (at, change) = (Cell::Number(int(r, "listeners_start")), Cell::Number(int(r, "delta")));
            vec![day, time, t("title"), t("artist"), t("album"), clock(num(r, "duration")).into(), at, change, t("playlist"), t("streamer"), asked.into()]
        };
        return c.csv(&format!("played-{}.csv", c.st.short_name), &head, rows.iter().map(line).collect());
    }
    let total: i64 = c.app.db.value(&format!("SELECT count(*) {rest}"), args).await?;
    let page = format!("{what} {rest} ORDER BY h.started_at DESC LIMIT {} OFFSET {}", c.q_int("limit", 100, 500), c.q_int("offset", 0, 1 << 30));
    c.json(&json!({"total": total, "rows": table(&c, &page, args).await?}))
}

fn day_and_time(c: &Ctx, r: &Object, k: &str) -> (Cell, Cell) {
    let t = Time::parse(text(r, k)).unwrap_or_default().at(&c.zone());
    (t.strftime("%Y-%m-%d").to_string().into(), t.strftime("%H:%M:%S").to_string().into())
}

fn clock(seconds: f64) -> String {
    let n = (seconds + 0.5) as i64;
    format!("{:02}:{:02}:{:02}", n / 3600, n / 60 % 60, n % 60)
}

async fn votes(c: Ctx) -> Answer {
    let (from, to) = c.range(30);
    let sql =
        "SELECT song_id, max(title) AS title, max(artist) AS artist, count(*) FILTER (WHERE value > 0) AS up, count(*) FILTER (WHERE value < 0) AS down FROM song_votes
        WHERE station_id = $1 AND created_at >= $2 AND created_at < $3 GROUP BY song_id ORDER BY sum(value) DESC, count(*) DESC LIMIT 200";
    c.json(&table(&c, sql, &[&c.st.id, &from, &to]).await?)
}

async fn requests(c: Ctx) -> Answer {
    let which = if c.q("status") == "played" { "played_at IS NOT NULL ORDER BY played_at DESC" } else { "played_at IS NULL ORDER BY id" };
    let mut l: Vec<SongRequest> = c.app.db.all(&format!("WHERE station_id = $1 AND {which} LIMIT 200"), &[&c.st.id]).await?;
    let ids: Vec<i64> = l.iter().map(|r| r.media_id).collect();
    let media: HashMap<i64, data::Media> = c.app.db.all::<data::Media>("WHERE id = ANY ($1) ORDER BY id", &[&ids]).await?.into_iter().map(|m| (m.id, m)).collect();
    l.iter_mut().for_each(|r| r.media = media.get(&r.media_id).cloned());
    c.json(&l)
}

async fn accept(c: Ctx) -> Answer {
    let id = c.id("id");
    let r: SongRequest = c.app.db.one("WHERE station_id = $1 AND id = $2 AND played_at IS NULL", &[&c.st.id, &id]).await?.ok_or_else(missing)?;
    c.engine().accept_request(id).await?;
    let title = c.app.db.get::<data::Media>(r.media_id).await?.map(|m| radio::song_text(&m.artist, &m.title)).unwrap_or_default();
    c.audit("update", "request", id, &title, Default::default()).await;
    c.ok()
}

async fn reject(c: Ctx) -> Answer {
    let id = c.id("id");
    if c.app.db.run("DELETE FROM song_requests WHERE station_id = $1 AND id = $2 AND played_at IS NULL", &[&c.st.id, &id]).await? == 0 {
        return Err(missing());
    }
    // If it was already queued, it leaves the queue too.
    if let Some(q) = c.app.db.one::<QueueItem>("WHERE station_id = $1 AND request_id = $2", &[&c.st.id, &id]).await? {
        let _ = c.engine().queue_remove(q.id).await;
    }
    c.app.bus.tell(c.st.id, "request", &(), false);
    c.ok()
}

// ---------------------------------------------------------------- royalties

/// The tracks played in the period, the most played first, with what societies ask for.
async fn credits(c: &Ctx) -> Result<Vec<Object>, Fault> {
    let (from, to) = c.range(30);
    let sql = "SELECT m.id, m.title, m.artist, m.composer, m.label, m.isrc, count(*) AS plays FROM song_histories h JOIN media m ON m.id = h.media_id
        WHERE h.station_id = $1 AND h.visible AND h.started_at >= $2 AND h.started_at < $3 GROUP BY m.id ORDER BY plays DESC, m.id";
    table(c, sql, &[&c.st.id, &from, &to]).await
}

fn lacks(r: &Object) -> bool {
    ["composer", "isrc", "label"].iter().any(|k| text(r, k).is_empty())
}

async fn credits_missing(c: Ctx) -> Answer {
    let rows = credits(&c).await?;
    let composer = rows.iter().filter(|r| text(r, "composer").is_empty()).count();
    let recording = rows.iter().filter(|r| text(r, "isrc").is_empty() || text(r, "label").is_empty()).count();
    let short: Vec<&Object> = rows.iter().filter(|r| lacks(r)).collect();
    c.json(&json!({"tracks": rows.len(), "without_composer": composer, "without_recording": recording, "rows": short[..short.len().min(200)], "total": short.len(),
        "lookup": c.app.credits_lookup(c.st.id)}))
}

async fn look_up_credits(c: Ctx) -> Answer {
    let ids: Vec<i64> = credits(&c).await?.iter().filter(|r| lacks(r)).map(|r| int(r, "id")).take(3000).collect();
    c.app.look_up_credits(c.st.id, ids);
    c.json(&c.app.credits_lookup(c.st.id))
}

/// Counts the listeners of each play: the ones who came before it ended, without the ones who had left before it began. Looking for them play
/// by play took minutes on a month of a large radio.
async fn count_audience(c: &Ctx, rows: &mut [Object]) -> Result<(), Fault> {
    let (Some(from), Some(to)) = (rows.first().map(|r| int(r, "began")), rows.iter().map(|r| int(r, "over")).max()) else { return Ok(()) };
    let sql = format!(
        "SELECT (extract(epoch FROM started_at) * 1000000)::bigint, (extract(epoch FROM ended_at) * 1000000)::bigint FROM listeners l
        WHERE station_id = $1 AND device <> 'bot' AND (ended_at IS NULL OR ended_at > started_at) AND {} && tstzrange(to_timestamp($2::bigint / 1000000.0), to_timestamp($3::bigint / 1000000.0))",
        listen_span("l")
    );
    let (mut came, mut left) = (vec![], vec![]);
    for r in c.app.db.rows(&sql, &[&c.st.id, &from, &to]).await? {
        came.push(r.get::<_, i64>(0));
        left.extend(r.get::<_, Option<i64>>(1)); // nothing: still here
    }
    came.sort_unstable();
    left.sort_unstable();
    for r in rows {
        let n = heard_between(&came, &left, int(r, "began"), int(r, "over"));
        r.insert("audience".into(), n.into());
    }
    Ok(())
}

/// How many were there at some time between two moments, from the moments people came and left, in order.
fn heard_between(came: &[i64], left: &[i64], from: i64, to: i64) -> i64 {
    if to <= from {
        return 0;
    }
    came.partition_point(|t| *t < to) as i64 - left.partition_point(|t| *t <= from) as i64
}

/// The data that collecting societies such as SIAE, SCF or SoundExchange need. The audience of a track is the number of listeners connected at
/// any time while it played.
async fn royalties(c: Ctx) -> Answer {
    let (from, to) = c.range(30);
    if to.since(from) > 100.0 * 86400.0 {
        return Err(bad("choose_a_period_of_at_most"));
    }
    let sql = "SELECT h.started_at, h.title, h.artist, h.album, coalesce(m.label, g.label, '') AS label, coalesce(m.composer, g.composer, '') AS composer, coalesce(m.isrc, g.isrc, '') AS isrc, coalesce(p.name, '') AS playlist,
            (CASE WHEN h.ended_at IS NOT NULL THEN extract(epoch FROM h.ended_at - h.started_at) ELSE h.duration END)::float8 AS seconds,
            (extract(epoch FROM h.started_at) * 1000000)::bigint AS began, (extract(epoch FROM coalesce(h.ended_at, now())) * 1000000)::bigint AS over
        FROM song_histories h LEFT JOIN media m ON m.id = h.media_id LEFT JOIN past_credits g ON g.media_id = h.media_id LEFT JOIN playlists p ON p.id = h.playlist_id
        WHERE h.station_id = $1 AND h.visible AND h.started_at >= $2 AND h.started_at < $3 AND (h.title <> '' OR h.artist <> '') ORDER BY h.started_at";
    let mut rows = table(&c, sql, &[&c.st.id, &from, &to]).await?;
    count_audience(&c, &mut rows).await?;
    let day = |t: Time| t.at(&c.zone()).strftime("%Y%m%d").to_string();
    let name = format!("{}-{}-{}", c.st.short_name, day(from), day(to.plus(-1.0)));
    fn cell(r: &Object, k: &str) -> Cell {
        match k {
            "seconds" => clock(num(r, k)).into(),
            "plays" | "audience" => int(r, k).into(),
            _ => text(r, k).into(),
        }
    }
    let format = c.q("format");
    if format == "plays" {
        let head = ["date", "time", "title", "performer", "composer", "album", "label_record_company", "isrc", "length", "program_on_the_radio", "listeners"];
        let line = |r: &Object| {
            let (day, time) = day_and_time(&c, r, "started_at");
            let rest = ["title", "artist", "composer", "album", "label", "isrc", "seconds", "playlist", "audience"];
            [day, time].into_iter().chain(rest.iter().map(|k| cell(r, k))).collect()
        };
        return c.csv(&format!("plays-{name}.csv"), &head, rows.iter().map(line).collect());
    }
    // A row for each track.
    let (mut sum, mut at): (Vec<Object>, HashMap<String, usize>) = Default::default();
    for mut r in rows {
        let k = radio::song_id(text(&r, "artist"), text(&r, "title"));
        let Some(&i) = at.get(&k) else {
            r.insert("plays".into(), 1.into());
            at.insert(k, sum.len());
            sum.push(r);
            continue;
        };
        let s = &mut sum[i];
        let (plays, seconds, audience) = (int(s, "plays") + 1, num(s, "seconds") + num(&r, "seconds"), int(s, "audience") + int(&r, "audience"));
        s.extend([("plays".to_string(), plays.into()), ("seconds".to_string(), seconds.into()), ("audience".to_string(), audience.into())]);
        for k in ["isrc", "label", "composer", "album"] {
            if text(s, k).is_empty() {
                s.insert(k.into(), r[k].clone());
            }
        }
    }
    let (file, head, cols): (&str, &[&str], &[&str]) = match &*format {
        // Text separated by "^", one line per track.
        "soundexchange" => {
            let clean = |s: &str| s.replace(['^', '\r', '\n'], " ");
            let mut out = String::from(
                "NAME_OF_SERVICE^TRANSMISSION_CATEGORY^FEATURED_ARTIST^SOUND_RECORDING_TITLE^ISRC^ALBUM_TITLE^MARKETING_LABEL^ACTUAL_TOTAL_PERFORMANCES\r\n",
            );
            for r in &sum {
                let t = |k| clean(text(r, k));
                let line = [clean(&c.st.name), "A".into(), t("artist"), t("title"), text(r, "isrc").into(), t("album"), t("label"), int(r, "audience").to_string()];
                out += &(line.join("^") + "\r\n");
            }
            c.set(http::header::CONTENT_DISPOSITION, &crate::send::save_as(&format!("soundexchange-{name}.txt")));
            return c.text("text/plain; charset=utf-8", out);
        }
        // Who wrote the music: SIAE, SACEM, GEMA, SGAE, PRS…
        "authors" => ("authors", &["title", "composer", "performer", "plays", "total_length"], &["title", "composer", "artist", "plays", "seconds"]),
        // Who recorded it: SCF, PPL, GVL, SCPP, AGEDI…
        "producers" => (
            "recordings",
            &["title", "performer", "album", "label_record_company", "isrc", "plays", "total_length"],
            &["title", "artist", "album", "label", "isrc", "plays", "seconds"],
        ),
        _ => (
            "tracks",
            &["title", "performer", "composer", "album", "label_record_company", "isrc", "plays", "total_length", "total_listens"],
            &["title", "artist", "composer", "album", "label", "isrc", "plays", "seconds", "audience"],
        ),
    };
    c.csv(&format!("{file}-{name}.csv"), head, sum.iter().map(|r| cols.iter().map(|k| cell(r, k)).collect()).collect())
}

#[cfg(test)]
mod tests {
    use super::*;

    /// The audience of a track, compared with looking at every listener: a whole month is asked at once.
    #[test]
    fn who_was_there() {
        let mut seed = 7u64;
        let mut upto = |n: i64| {
            seed = seed.wrapping_mul(6364136223846793005).wrapping_add(1442695040888963407);
            (seed >> 33) as i64 % n
        };
        for _ in 0..300 {
            let all: Vec<(i64, Option<i64>)> =
                (0..upto(30)).map(|_| upto(50)).collect::<Vec<_>>().into_iter().map(|a| (a, (upto(6) > 0).then(|| a + 1 + upto(20)))).collect();
            let (mut came, mut left): (Vec<_>, Vec<_>) = (all.iter().map(|s| s.0).collect(), all.iter().filter_map(|s| s.1).collect());
            came.sort();
            left.sort();
            let from = upto(60);
            let to = from + upto(10);
            let want = all.iter().filter(|(a, b)| from < to && *a < to && b.is_none_or(|b| b > from)).count();
            assert_eq!(heard_between(&came, &left, from, to), want as i64, "{all:?} from {from} to {to}");
        }
    }
}
