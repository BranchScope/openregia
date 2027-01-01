//! Playlists that fill by themselves: a few rules on what the tracks are, and on how they are doing.

use crate::{App, Noted, Result, like, refuse, song_text};
use data::{Playlist, PlaylistFolder, PlaylistMedia, ScheduleItem, SmartRules, Station, kind};
use std::collections::{HashMap, HashSet};
use std::sync::atomic::Ordering;
use std::time::Duration;

pub const MAX_RULES: usize = 20;

#[derive(Clone, Copy, PartialEq)]
enum Kind {
    Text,
    Number,
    Bool,
}

/// What each rule looks at: m is the track, h its history on the station, v its votes.
fn field(name: &str) -> Option<(&'static str, Kind)> {
    use Kind::*;
    Some(match name {
        "title" => ("m.title", Text),
        "artist" => ("m.artist", Text),
        "album" => ("m.album", Text),
        "genre" => ("m.genre", Text),
        "label" => ("m.label", Text),
        "folder" => ("m.path", Text),
        "year" => ("nullif(substring(m.year from '[0-9]{4}'), '')::numeric", Number),
        "minutes" => ("m.length / 60", Number),
        "bpm" => ("nullif(m.bpm, 0)", Number),
        // Days ago.
        "added" => ("extract(epoch FROM now() - m.uploaded_at) / 86400", Number),
        "played" => ("coalesce(extract(epoch FROM now() - h.last) / 86400, 100000)", Number),
        "plays" => (PLAYS, Number),
        "likes" => (LIKES, Number),
        "hearts" => (HEARTS, Number),
        "has_video" => ("m.has_video", Bool),
        _ => return None,
    })
}

const PLAYS: &str = "coalesce(h.month, 0)";
const LIKES: &str = "coalesce(v.n, 0)";
const HEARTS: &str = "coalesce(kept.n, 0)";

fn sort(name: &str) -> Option<String> {
    Some(match name {
        "newest" => "m.uploaded_at DESC".into(),
        "oldest" => "m.uploaded_at".into(),
        "liked" => format!("{LIKES} DESC"),
        "loved" => format!("{HEARTS} DESC"),
        "most_played" => format!("{PLAYS} DESC"),
        "least_played" => PLAYS.into(),
        _ => return None,
    })
}

/// Puts the rules in order, and refuses those that mean nothing.
pub fn check_smart(r: &mut SmartRules) -> Result<()> {
    if !r.enabled {
        return Ok(());
    }
    if r.rules.is_empty() {
        refuse!("add_at_least_one_rule");
    }
    if r.rules.len() > MAX_RULES {
        refuse!("too_many_rules");
    }
    r.limit = r.limit.clamp(0, 100_000);
    if sort(&r.sort).is_none() {
        r.sort = "newest".into();
    }
    for x in &mut r.rules {
        x.value = x.value.chars().take(200).collect::<String>().trim().into();
        let good = match field(&x.field).map(|f| f.1) {
            None => false,
            Some(Kind::Text) => matches!(&*x.op, "is" | "is_not" | "contains" | "not_contains") && !x.value.is_empty(),
            Some(Kind::Number) => {
                let v = x.value.replace(',', ".").parse::<f64>().ok().filter(|v| v.is_finite());
                x.value = v.map(|v| v.to_string()).unwrap_or_default();
                v.is_some() && matches!(&*x.op, "is" | "at_least" | "at_most")
            }
            Some(Kind::Bool) => matches!(&*x.op, "yes" | "no"),
        };
        if !good {
            refuse!("a_rule_is_incomplete");
        }
    }
    Ok(())
}

/// The question that finds the tracks that follow the rules, and its texts. $1 is the station, $2 the storage.
fn question(r: &SmartRules) -> (String, Vec<String>) {
    let mut texts = vec![];
    let mut rules = vec![];
    for x in &r.rules {
        let Some((sql, kind)) = field(&x.field) else { continue };
        let mut text = |s: String| {
            texts.push(s);
            format!("${}", texts.len() + 2)
        };
        let v = x.value.parse::<f64>().unwrap_or(0.0);
        let folder = || format!("{}/%", like(x.value.trim_matches('/')));
        let op = if x.op == "is_not" { "is" } else { &*x.op };
        let rule = match op {
            "is" if kind == Kind::Number => format!("(round(({sql})::numeric) = round({v}::numeric))"),
            "is" if x.field == "folder" => format!("({sql} ILIKE {})", text(folder())),
            "is" if x.field == "genre" || x.field == "artist" => {
                let p = text(like(&x.value)); // one of several
                format!(r"({sql} ILIKE {p} OR EXISTS (SELECT 1 FROM regexp_split_to_table({sql}, '\s*[,;/&]\s*|\s+feat\.{{0,1}}\s+') AS one WHERE one ILIKE {p}))")
            }
            "is" => format!("({sql} ILIKE {})", text(like(&x.value))),
            "contains" => format!("({sql} ILIKE {})", text(format!("%{}%", like(&x.value)))),
            "not_contains" => format!("({sql} NOT ILIKE {})", text(format!("%{}%", like(&x.value)))),
            "at_least" => format!("(({sql}) >= {v})"),
            "at_most" => format!("(({sql}) <= {v})"),
            "no" => format!("(NOT {sql})"),
            _ => format!("({sql})"),
        };
        // One is the opposite of the other, also for what is jazz among other things.
        rules.push(if x.op == "is_not" { format!("({rule} IS NOT TRUE)") } else { rule });
    }
    let by = if r.limit > 0 { sort(&r.sort).unwrap_or("m.uploaded_at DESC".into()) } else { String::new() };
    let look = rules.concat() + &by;
    let mut sql = String::from("SELECT m.id FROM media m");
    // Added up once for all the tracks: asking for each of them takes seconds with a large library.
    if look.contains("h.") {
        sql += " LEFT JOIN (SELECT media_id, max(started_at) AS last, count(*) FILTER (WHERE started_at > now() - interval '30 days') AS month FROM song_histories
			WHERE station_id = $1 GROUP BY media_id) h ON h.media_id = m.id";
    }
    if look.contains("v.") {
        sql += " LEFT JOIN (SELECT song_id, sum(value) AS n FROM song_votes WHERE station_id = $1 GROUP BY song_id) v ON v.song_id = m.song_id";
    }
    if look.contains("kept.") {
        sql += " LEFT JOIN (SELECT song_id, count(*) AS n FROM hearts WHERE station_id = $1 GROUP BY song_id) kept ON kept.song_id = m.song_id";
    }
    sql += " WHERE $1::bigint = $1 AND m.storage_id = $2 AND m.length > 0 AND m.path NOT LIKE 'Voice clips/%' AND m.path NOT LIKE 'Voci/%'
		AND NOT EXISTS (SELECT 1 FROM playlist_media j JOIN playlists jp ON jp.id = j.playlist_id WHERE j.media_id = m.id AND jp.station_id = $1 AND jp.is_jingle)
		AND NOT EXISTS (SELECT 1 FROM jingles g WHERE g.media_id = m.id) AND NOT EXISTS (SELECT 1 FROM auditions x WHERE x.media_id = m.id AND x.station_id = $1)";
    if !rules.is_empty() {
        sql += &format!(" AND ({})", rules.join(if r.any { " OR " } else { " AND " }));
    }
    if r.limit > 0 {
        sql += &format!(" ORDER BY {by}, m.id LIMIT {}", r.limit);
    }
    (sql, texts)
}

impl App {
    pub(crate) async fn follow_rules(&self, station: i64, storage: i64, r: &SmartRules) -> Result<Vec<i64>> {
        let (sql, texts) = question(r);
        let mut args: Vec<&(dyn data::ToSql + Sync)> = vec![&station, &storage];
        args.extend(texts.iter().map(|t| t as &(dyn data::ToSql + Sync)));
        Ok(self.db.list(&sql, &args).await?)
    }

    /// Reads the hours and the folders of some playlists.
    pub async fn with_schedule(&self, l: &mut [Playlist]) -> Result<()> {
        let ids: Vec<i64> = l.iter().map(|p| p.id).collect();
        for s in self.db.all::<ScheduleItem>("WHERE playlist_id = ANY($1) ORDER BY id", &[&ids]).await? {
            l.iter_mut().filter(|p| Some(p.id) == s.playlist_id).for_each(|p| p.schedule.push(s.clone()));
        }
        for f in self.db.all::<PlaylistFolder>("WHERE playlist_id = ANY($1) ORDER BY id", &[&ids]).await? {
            l.iter_mut().filter(|p| p.id == f.playlist_id).for_each(|p| p.folders.push(f.clone()));
        }
        Ok(())
    }

    /// Tells how many tracks follow some rules, with a few of them.
    pub async fn smart_count(&self, st: &Station, r: &SmartRules) -> Result<(usize, Vec<String>)> {
        let ids = self.follow_rules(st.id, st.media_storage_id, r).await?;
        let some = self.db.rows("SELECT artist, title FROM media WHERE id = ANY($1)", &[&&ids[..ids.len().min(5)]]).await?;
        Ok((ids.len(), some.iter().map(|r| song_text(r.get(0), r.get(1))).collect()))
    }

    /// Fills a playlist with the tracks that follow its rules, and takes out those that don't any more. What was added by hand stays. It
    /// tells whether something changed.
    pub async fn sync_smart(&self, p: &Playlist) -> Result<bool> {
        if !p.smart.enabled || p.source != kind::SONGS {
            return Ok(self.db.run("DELETE FROM playlist_media WHERE playlist_id = $1 AND from_rules", &[&p.id]).await? > 0);
        }
        let Some(st) = self.db.get::<Station>(p.station_id).await? else { return Ok(false) };
        let ids = self.follow_rules(st.id, st.media_storage_id, &p.smart).await?;
        let want: HashSet<i64> = ids.iter().copied().collect();
        let have: HashMap<i64, PlaylistMedia> = self.db.all::<PlaylistMedia>("WHERE playlist_id = $1", &[&p.id]).await?.into_iter().map(|x| (x.media_id, x)).collect();
        let gone: Vec<i64> = have.values().filter(|x| x.from_rules && !want.contains(&x.media_id)).map(|x| x.id).collect();
        let come: Vec<i64> = ids.into_iter().filter(|id| !have.contains_key(id)).collect();
        if !gone.is_empty() {
            self.db.run("DELETE FROM playlist_media WHERE id = ANY($1)", &[&gone]).await?;
        }
        if !come.is_empty() {
            self.add_to_playlist(p.id, &come, false).await?;
            self.db.run("UPDATE playlist_media SET from_rules = true WHERE playlist_id = $1 AND media_id = ANY($2)", &[&p.id, &come]).await?;
        }
        Ok(gone.len() + come.len() > 0)
    }

    /// Does it once the music has stopped changing: a hundred uploads are one round.
    pub(crate) fn smart_later(&self) {
        let n = self.smart_soon.fetch_add(1, Ordering::Relaxed) + 1;
        let me = self.arc();
        tokio::spawn(async move {
            tokio::time::sleep(Duration::from_secs(10)).await;
            if me.smart_soon.load(Ordering::Relaxed) == n && !me.passive() {
                me.sync_smarts().await.noted("the playlists that fill by themselves");
            }
        });
    }

    /// Does it for all of them, and measures what their rules or their mixes need.
    pub(crate) async fn sync_smarts(&self) -> Result<()> {
        let _one = self.smarts.lock().await;
        for p in self.db.all::<Playlist>("WHERE smart->>'enabled' = 'true' AND is_enabled ORDER BY id", &[]).await? {
            match self.sync_smart(&p).await {
                Ok(true) => {
                    self.engine(p.station_id).mark_dirty().await;
                    self.bus.tell(p.station_id, "playlists", &(), false);
                    tracing::info!(station = p.station_id, playlist = p.name, "playlist filled by its rules");
                }
                Ok(false) => {}
                Err(e) => tracing::warn!(playlist = p.name, err = %e, "rules of a playlist not applied"),
            }
        }
        self.measure_missing().await
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use data::SmartRule;

    fn rule(field: &str, op: &str, value: &str) -> SmartRule {
        SmartRule { field: field.into(), op: op.into(), value: value.into() }
    }

    #[test]
    fn rules_that_mean_something() {
        let mut r = SmartRules {
            enabled: true,
            rules: vec![rule("year", "at_least", "1980,0"), rule("genre", "is", " Rock "), rule("has_video", "yes", "")],
            sort: "x".into(),
            limit: -4,
            ..Default::default()
        };
        check_smart(&mut r).unwrap();
        assert_eq!((&*r.rules[0].value, &*r.rules[1].value, &*r.sort, r.limit), ("1980", "Rock", "newest", 0));
        for bad in [
            rule("x", "is", "1"),
            rule("title", "at_least", "a"),
            rule("title", "is", " "),
            rule("bpm", "is", "fast"),
            rule("bpm", "contains", "1"),
            rule("bpm", "is", "NaN"),
            rule("has_video", "is", "1"),
        ] {
            assert!(check_smart(&mut SmartRules { enabled: true, rules: vec![bad.clone()], ..Default::default() }).is_err(), "{bad:?}");
        }
        assert!(check_smart(&mut SmartRules { enabled: true, ..Default::default() }).is_err() && check_smart(&mut SmartRules::default()).is_ok());
    }
}
