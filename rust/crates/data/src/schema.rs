//! Brings a database of any version to the present one: it adds what is missing, and touches nothing else.
//!
//! `schema.sql` is the only description of the database. A new installation runs it as it is; for the others it is compared with what is
//! there. Going back to a version before this one always works, because nothing is ever taken away.

use crate::{Db, Error};
use std::collections::{HashMap, HashSet};

const SCHEMA: &str = include_str!("schema.sql");

#[derive(Debug, Default)]
struct Table<'a> {
    name: &'a str,
    all: &'a str,
    /// Name, type, and the whole line.
    columns: Vec<(&'a str, &'a str, &'a str)>,
}

#[derive(Default)]
struct Schema<'a> {
    tables: Vec<Table<'a>>,
    /// Name and statement.
    indexes: Vec<(&'a str, &'a str)>,
    constraints: Vec<(&'a str, &'a str)>,
}

fn word<'a>(s: &'a str, after: &str) -> &'a str {
    s.split_once(after).map_or("", |s| s.1).split([' ', '(', ';']).next().unwrap_or_default().trim_matches('"')
}

fn parse(sql: &str) -> Schema<'_> {
    let mut s = Schema::default();
    for q in sql.split_inclusive(";\n").map(str::trim).filter(|q| !q.is_empty()) {
        let q = q.lines().position(|l| !l.starts_with("--")).map_or("", |n| q.splitn(n + 1, '\n').last().unwrap_or_default());
        if q.starts_with("CREATE TABLE ") {
            let mut t = Table { name: word(q, "TABLE "), all: q, columns: vec![] };
            for l in q.lines().filter(|l| l.starts_with("    ")) {
                let l = l.trim().trim_end_matches(',');
                let Some((name, rest)) = l.split_once(' ') else { continue };
                if ["PRIMARY", "CONSTRAINT", "UNIQUE"].contains(&name) {
                    continue;
                }
                let kind = [" DEFAULT ", " NOT NULL", " PRIMARY KEY"].iter().filter_map(|w| rest.find(w)).min().map_or(rest, |i| &rest[..i]);
                t.columns.push((name.trim_matches('"'), kind, l));
            }
            s.tables.push(t);
        } else if q.starts_with("CREATE ") {
            s.indexes.push((word(q, "INDEX "), q));
        } else if q.starts_with("ALTER TABLE ") {
            s.constraints.push((word(q, "CONSTRAINT "), q));
        }
    }
    s
}

/// What is missing or different, in the order in which it must be put right. The second list comes after the data.
fn changes(want: &Schema, tables: &HashMap<String, HashMap<String, String>>, names: &HashSet<String>) -> (Vec<String>, Vec<String>) {
    let (mut first, mut last) = (vec![], vec![]);
    for t in &want.tables {
        let Some(have) = tables.get(t.name) else {
            first.push(t.all.to_string());
            continue;
        };
        for (name, kind, line) in &t.columns {
            match have.get(*name) {
                None => first.push(format!("ALTER TABLE {} ADD COLUMN {line}", t.name)),
                Some(k) if k != kind && !kind.contains("serial") => {
                    first.push(format!("ALTER TABLE {} ALTER COLUMN \"{name}\" TYPE {kind} USING \"{name}\"::{kind}", t.name))
                }
                Some(_) => {}
            }
        }
    }
    for (name, q) in want.indexes.iter().chain(&want.constraints) {
        if !names.contains(*name) {
            last.push(q.to_string());
        }
    }
    (first, last)
}

/// Data that versions of the past wrote in another way.
const DATA: &[&str] = &[
    "DROP INDEX IF EXISTS idx_media_search", // up to 1.8.1: no search ever used it
    // Up to version 1.0 the delay was fixed: 5 seconds for listeners and 4 for DJs.
    "UPDATE stations SET broadcast = broadcast || jsonb_build_object('listen_buffer', 2, 'dj_buffer', CASE WHEN broadcast->>'dj_buffer' = '4' THEN 1 ELSE coalesce((broadcast->>'dj_buffer')::float, 1) END)
        WHERE broadcast->'listen_buffer' IS NULL",
    // Up to 1.4 a live on Telegram could be 1080p, or vertical: Telegram shows them all at 1280x720.
    "UPDATE live_videos SET shape = 'horizontal', quality = CASE WHEN quality IN ('1080', '1440') THEN '720' ELSE quality END WHERE platform = 'telegram'",
    // Version 1.0 stored these names already translated. Its role says whether this was one: looking through years of listeners at every start
    // took too long.
    "UPDATE listeners SET client = CASE client WHEN 'Sconosciuto' THEN '' ELSE client END, os = CASE os WHEN 'Sconosciuto' THEN '' ELSE os END WHERE 'Sconosciuto' IN (client, os)
        AND EXISTS (SELECT 1 FROM roles WHERE is_super AND name NOT LIKE 'i18n:%')",
    "UPDATE roles SET name = 'i18n:[\"Administrator\"]' WHERE is_super AND name NOT LIKE 'i18n:%'",
    // Up to 1.11 an episode of a track that was deleted stayed in the podcast, without a sound.
    "UPDATE episodes SET media_id = NULL, media_name = '', size = 0, length = 0 WHERE media_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM media WHERE media.id = episodes.media_id)",
];

type There = (HashMap<String, HashMap<String, String>>, HashSet<String>);

/// The tables with their columns, and the names of everything else.
async fn there(tx: &crate::Tx) -> Result<There, Error> {
    let mut tables: HashMap<String, HashMap<String, String>> = HashMap::new();
    for r in tx
        .rows(
            "SELECT c.relname::text, a.attname::text, format_type(a.atttypid, a.atttypmod) FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid
                 WHERE c.relkind = 'r' AND c.relnamespace = current_schema()::regnamespace AND a.attnum > 0 AND NOT a.attisdropped",
            &[],
        )
        .await?
    {
        tables.entry(r.get(0)).or_default().insert(r.get(1), r.get(2));
    }
    let names: HashSet<String> = tx
        .list(
            "SELECT relname::text FROM pg_class WHERE relkind = 'i' AND relnamespace = current_schema()::regnamespace
                 UNION SELECT conname::text FROM pg_constraint WHERE connamespace = current_schema()::regnamespace",
            &[],
        )
        .await?
        .into_iter()
        .collect();
    Ok((tables, names))
}

/// How many things an upgrade would add or change.
pub async fn missing(db: &Db) -> Result<usize, Error> {
    let (tables, names) = there(&db.begin().await?).await?;
    let (first, last) = changes(&parse(SCHEMA), &tables, &names);
    Ok(first.len() + last.len())
}

/// Brings the database up to date. It answers how many things were missing.
pub async fn upgrade(db: &Db) -> Result<usize, Error> {
    let tx = db.begin().await?;
    tx.script("SELECT pg_advisory_xact_lock(7236421)").await?; // two servers at once must not do the same work
    let (tables, names) = there(&tx).await?;
    // Up to 1.1.0 the demo station let listeners play single tracks: that is now something to turn on.
    let replays = tables.get("podcasts").is_some_and(|t| !t.contains_key("allow_download"));
    let fresh = !tables.contains_key("stations");
    // Up to 1.12 an episode did not remember the recording it was made from.
    let made = !fresh && tables.get("episodes").is_some_and(|t| !t.contains_key("recording_id"));
    let (first, last) = changes(&parse(SCHEMA), &tables, &names);
    for q in &first {
        tx.script(q).await?;
    }
    if replays {
        tx.script("UPDATE stations SET enable_on_demand = false, enable_on_demand_download = false WHERE short_name = 'demo'").await?;
    }
    if made {
        // With its words and its chapters goes the sound that is in there now: the edited copy, if it is as long as that.
        tx.script(
            "UPDATE episodes e SET recording_id = l.id, cuts = CASE WHEN abs(e.length - l.edited_length) < 1 THEN l.cuts END FROM live_sessions l
                WHERE l.episode_id = e.id AND e.media_path <> ''
                AND (abs(e.length - l.edited_length) < 1 OR abs(e.length - extract(epoch FROM l.ended_at - l.started_at)) < 60)",
        )
        .await?;
    }
    if !fresh {
        for q in DATA {
            tx.script(q).await?;
        }
    }
    for q in &last {
        tx.script(q).await?;
    }
    tx.commit().await?;
    Ok(first.len() + last.len())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn every_column_of_the_structs_is_described() {
        let s = parse(SCHEMA);
        for (table, columns) in crate::tables() {
            let t = s.tables.iter().find(|t| t.name == table).unwrap_or_else(|| panic!("{table} is not there"));
            for c in columns {
                let (_, kind, _) = t.columns.iter().find(|x| x.0 == c.name).unwrap_or_else(|| panic!("{table}.{} is not there", c.name));
                assert_eq!(kind.replace("bigserial", "bigint"), c.sql, "{table}.{}", c.name);
            }
            assert_eq!(t.columns.len(), columns.len(), "{table} has more columns than its struct");
        }
    }

    #[test]
    fn only_what_is_missing_is_added() {
        let sql = "-- comment\nCREATE TABLE a (\n    id bigserial PRIMARY KEY,\n    name text NOT NULL DEFAULT 'x',\n    n numeric\n);\nCREATE TABLE b (\n    id text PRIMARY KEY\n);\nCREATE UNIQUE INDEX idx_a ON a (name);\nALTER TABLE b ADD CONSTRAINT fk_b FOREIGN KEY (id) REFERENCES a (name) ON DELETE CASCADE;\n";
        let s = parse(sql);
        assert_eq!(s.tables[0].columns[1], ("name", "text", "name text NOT NULL DEFAULT 'x'"));
        let have = HashMap::from([("a".to_string(), HashMap::from([("id".to_string(), "bigint".to_string()), ("n".to_string(), "bigint".to_string())]))]);
        let (first, last) = changes(&s, &have, &HashSet::from(["idx_a".to_string()]));
        assert_eq!(first.len(), 3);
        assert_eq!(first[0], "ALTER TABLE a ADD COLUMN name text NOT NULL DEFAULT 'x'");
        assert!(first[1].contains("TYPE numeric") && first[2].starts_with("CREATE TABLE b"));
        assert!(last.len() == 1 && last[0].contains("fk_b"));
    }
}
