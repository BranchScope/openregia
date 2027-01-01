//! The library as a whole: folders, many tracks at once, and the table that a spreadsheet opens.

use crate::ctx::{Cell, diff, to_map};
use crate::media::{check_cues, tags_changed};
use crate::{Answer, Ctx, Fault, bad, denied};
use base::{i18n, note};
use data::{CustomField, Media, Playlist, PlaylistRef};
use radio::{base_name, can_station, credit, dir_of, either, safe_name, said, song_id, split_artists};
use serde::{Deserialize, Serialize};
use serde_json::json;
use std::collections::{BTreeSet, HashMap};
use store::clean;

/// For the playlists that are made without choosing a color.
pub const PALETTE: [&str; 8] = ["#2f6f73", "#c2553a", "#7a5195", "#b8860b", "#3b6fb6", "#8a4f6d", "#4f7a3a", "#a0522d"];

#[derive(Serialize)]
pub struct Dir {
    path: String,
    name: String,
    songs: i64,
    length: f64,
    /// Those tied to this folder.
    playlists: Vec<PlaylistRef>,
}

/// A path that somebody wrote, with names that are good everywhere.
fn clean_dir(p: &str) -> String {
    clean(p).split('/').filter(|s| !s.trim().is_empty()).map(safe_name).collect::<Vec<_>>().join("/")
}

/// What is directly inside a folder.
pub async fn dirs(c: &Ctx, dir: &str) -> Result<Vec<Dir>, Fault> {
    let from = if dir.is_empty() { 1 } else { dir.chars().count() + 2 };
    let under = if dir.is_empty() { String::new() } else { format!("{dir}/") };
    let sql = format!(
        "SELECT split_part(substr(path, {from}), '/', 1) AS name, count(*), sum(length)::float8 FROM media
         WHERE storage_id = $1 AND starts_with(path, $2) AND position('/' in substr(path, {from})) > 0 GROUP BY name"
    );
    let rows = c.app.db.rows(&sql, &[&c.st.media_storage_id, &under]).await?;
    let mut seen: HashMap<String, (i64, f64)> = rows.iter().map(|r| (r.get(0), (r.get(1), r.get(2)))).collect();
    // The empty ones too.
    if let Ok(d) = c.storage().await
        && let Ok(l) = d.list(dir).await
    {
        for i in l.iter().filter(|i| i.dir) {
            seen.entry(base_name(&i.path).into()).or_default();
        }
    }
    let mut linked: HashMap<String, Vec<PlaylistRef>> = HashMap::new();
    for r in c.app.db.rows("SELECT f.path, p.id, p.name FROM playlist_folders f JOIN playlists p ON p.id = f.playlist_id WHERE p.station_id = $1", &[&c.st.id]).await? {
        linked.entry(r.get(0)).or_default().push(PlaylistRef { id: r.get(1), name: r.get(2) });
    }
    let mut out: Vec<Dir> = seen
        .into_iter()
        .map(|(name, (songs, length))| {
            let path = format!("{under}{name}");
            Dir { playlists: linked.remove(&path).unwrap_or_default(), path, name, songs, length }
        })
        .collect();
    out.sort_by_cached_key(|d| d.name.to_lowercase());
    Ok(out)
}

/// All of them.
pub async fn folders(c: &Ctx) -> Result<BTreeSet<String>, Fault> {
    let mut seen = BTreeSet::new();
    let sql = "SELECT DISTINCT regexp_replace(path, '/[^/]*$', '') FROM media WHERE storage_id = $1 AND position('/' in path) > 0";
    for p in c.app.db.list::<String>(sql, &[&c.st.media_storage_id]).await? {
        let mut p = &*p;
        while !p.is_empty() && seen.insert(p.to_string()) {
            p = dir_of(p);
        }
    }
    if let Ok(d) = c.storage().await {
        let l = if d.is_local() { d.walk().await } else { d.list("").await };
        seen.extend(l.unwrap_or_default().into_iter().filter(|i| i.dir).map(|i| i.path));
    }
    Ok(seen)
}

pub async fn new_folder(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        path: String,
    }
    let i: In = c.json_in().await?;
    let p = clean_dir(&i.path);
    if p.is_empty() {
        return Err(bad("write_the_folder_name"));
    }
    let d = c.storage().await?;
    if radio::media::has(&d, &p).await? {
        return Err(bad("a_folder_with_this_name_already"));
    }
    d.mkdir(&p).await?;
    c.json(&json!({"path": p}))
}

pub async fn batch(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        r#do: String,
        ids: Vec<i64>,
        dirs: Vec<String>,
        to: String,
        add: Vec<i64>,
        remove: Vec<i64>,
        new: String,
        when: String,
        fields: HashMap<String, String>,
    }
    let mut i: In = c.json_in().await?;
    let (a, sid, e) = (&c.app, c.st.media_storage_id, c.engine());
    let mut l = a.db.all::<Media>("WHERE storage_id = $1 AND id = ANY($2) ORDER BY path", &[&sid, &i.ids]).await?;
    let mut failed: Vec<String> = vec![];
    let mut done = 0u64;
    // The chosen tracks, and those in the chosen folders.
    let mut all: Vec<i64> = l.iter().map(|m| m.id).collect();
    if matches!(&*i.r#do, "playlists" | "analyze" | "reset") {
        for d in &i.dirs {
            let sql = "SELECT id FROM media WHERE storage_id = $1 AND starts_with(path, $2) ORDER BY path";
            all.extend(a.db.list::<i64>(sql, &[&sid, &format!("{}/", clean(d))]).await?);
        }
    }
    let fail = |what: &str, why: &radio::Error| note("file_error", &[("file", &what), ("error", &why.pack())]);
    match &*i.r#do {
        "playlists" => {
            if !can_station(c.me(), c.st.id, "playlists") {
                return Err(denied());
            }
            if !i.new.is_empty() {
                let n = a.db.count::<Playlist>("WHERE station_id = $1", &[&c.st.id]).await? as usize;
                let mut p = Playlist {
                    station_id: c.st.id,
                    name: std::mem::take(&mut i.new),
                    is_enabled: true,
                    r#type: data::kind::DEFAULT.into(),
                    source: data::kind::SONGS.into(),
                    order: data::kind::SHUFFLE.into(),
                    weight: 3,
                    avoid_duplicates: true,
                    in_requests: true,
                    in_on_demand: true,
                    color: PALETTE[n % PALETTE.len()].into(),
                    ..Default::default()
                };
                a.db.insert(&mut p).await?;
                i.add.push(p.id);
            }
            for id in i.add {
                if let Ok(p) = c.playlist(id).await
                    && p.source == data::kind::SONGS
                {
                    done += a.add_to_playlist(p.id, &all, false).await? as u64;
                }
            }
            for id in i.remove {
                if let Ok(p) = c.playlist(id).await {
                    done += a.db.run("DELETE FROM playlist_media WHERE playlist_id = $1 AND media_id = ANY($2)", &[&p.id, &all]).await?;
                }
            }
            e.mark_dirty().await;
        }
        "move" => {
            let to = clean_dir(&i.to);
            for p in l.iter().map(|m| &m.path).chain(&i.dirs) {
                let name = base_name(p);
                match a.move_path(sid, p, format!("{to}/{name}").trim_start_matches('/')).await {
                    Ok(()) => done += 1,
                    Err(e) => failed.push(fail(name, &e)),
                }
            }
        }
        "delete" => {
            // Folders, or files that cannot be read.
            for (p, what, id) in l.iter().map(|m| (&m.path, "track", m.id.to_string())).chain(i.dirs.iter().map(|d| (d, "folder", String::new()))) {
                match a.delete_path(sid, p).await {
                    Ok(()) => {
                        done += 1;
                        c.audit("delete", what, id, p, Default::default()).await;
                    }
                    Err(e) => failed.push(fail(base_name(p), &e)),
                }
            }
        }
        "queue" => {
            if !can_station(c.me(), c.st.id, "broadcast") {
                return Err(denied());
            }
            if l.len() > 50 {
                return Err(bad("you_can_queue_at_most_50"));
            }
            if i.when == "next" {
                l.reverse(); // the last one put in ends up on top: it starts from the bottom
            }
            for m in &l {
                e.queue_media(m, &i.when).await?;
                done += 1;
            }
        }
        "analyze" => {
            a.db.run("UPDATE media SET analyzed = false WHERE id = ANY($1)", &[&all]).await?;
            for id in &all {
                a.jobs.analyze(*id);
            }
            done = all.len() as u64;
        }
        "reset" => {
            // Back to the automatic values.
            let sql = "UPDATE media SET amplify = NULL, cue_in = NULL, cue_out = NULL, fade_in = NULL, fade_out = NULL, start_next = NULL WHERE id = ANY($1)";
            done = a.db.run(sql, &[&all]).await?;
            e.mark_dirty().await;
        }
        "edit" => {
            // The same album, genre, label… for many tracks at once.
            for m in &mut l {
                let old = m.clone();
                for (k, to) in [
                    ("artist", &mut m.artist),
                    ("album", &mut m.album),
                    ("genre", &mut m.genre),
                    ("year", &mut m.year),
                    ("label", &mut m.label),
                    ("composer", &mut m.composer),
                ] {
                    if let Some(v) = i.fields.get(k) {
                        *to = v.trim().into();
                    }
                }
                credit(&old, m);
                if !tags_changed(&old, m) {
                    continue;
                }
                m.song_id = song_id(&m.artist, &m.title);
                if let Err(e) = a.db.save(m).await {
                    failed.push(fail(&m.title, &e.into()));
                    continue;
                }
                if !c.write_tags(m, false).await.is_empty() {
                    failed.push(note("title_the_tags_were_not_written", &[("title", &m.title)]));
                }
                done += 1;
            }
            a.storage_changed(sid).await;
        }
        _ => return Err(bad("unknown_operation")),
    }
    c.json(&json!({"done": done, "failed": if failed.is_empty() { serde_json::Value::Null } else { json!(failed) }}))
}

// ---------------------------------------------------------------- the table

const TEXTS: [&str; 9] = ["title", "artist", "album", "genre", "year", "isrc", "label", "composer", "lyrics"];
const NUMBERS: [&str; 6] = ["amplify", "cue_in", "cue_out", "fade_in", "fade_out", "start_next"];

fn texts(m: &mut Media) -> [&mut String; 9] {
    [&mut m.title, &mut m.artist, &mut m.album, &mut m.genre, &mut m.year, &mut m.isrc, &mut m.label, &mut m.composer, &mut m.lyrics]
}

fn numbers(m: &mut Media) -> [&mut Option<f64>; 6] {
    [&mut m.amplify, &mut m.cue_in, &mut m.cue_out, &mut m.fade_in, &mut m.fade_out, &mut m.start_next]
}

pub async fn export(c: Ctx) -> Answer {
    let fields = c.app.db.all::<CustomField>("ORDER BY id", &[]).await?;
    let more: Vec<String> = fields.iter().map(|f| format!("field:{}", f.short_name)).collect();
    let mut head = vec!["id", "path"];
    head.extend(TEXTS);
    head.push("artists");
    head.extend(NUMBERS);
    head.extend(more.iter().map(|s| &**s));
    head.extend(["length", "playlists"]);
    let mut l = c.app.db.all::<Media>("WHERE storage_id = $1 ORDER BY path, id", &[&c.st.media_storage_id]).await?;
    c.with_playlists(&mut l).await?;
    let mut rows = vec![];
    for m in &mut l {
        let mut row: Vec<Cell> = vec![m.unique_id.clone().into(), m.path.clone().into()];
        row.extend(texts(m).map(|t| Cell::from(t.clone())));
        row.push(m.artists.join("; ").into());
        row.extend(numbers(m).map(|n| Cell::from(n.map(|n| n.to_string()).unwrap_or_default())));
        row.extend(fields.iter().map(|f| Cell::from(m.custom.get(&f.short_name).cloned().unwrap_or_default())));
        row.push(format!("{:.2}", m.length).into());
        row.push(m.playlists.iter().map(|p| &*p.name).collect::<Vec<_>>().join("|").into());
        rows.push(row);
    }
    c.csv(&format!("music-{}.csv", c.st.short_name), &head, rows)
}

/// The rows of a CSV. It forgives a quotation mark in the middle of a cell.
fn read_csv(text: &str, by: char) -> Vec<Vec<String>> {
    let (mut out, mut row, mut cell) = (vec![], vec![], String::new());
    let mut l = text.chars().peekable();
    let (mut quoted, mut fresh) = (false, true);
    while let Some(ch) = l.next() {
        if quoted {
            match ch {
                '"' if l.peek() == Some(&'"') => {
                    l.next();
                    cell.push('"');
                }
                '"' if l.peek().is_none_or(|n| *n == by || *n == '\n' || *n == '\r') => quoted = false,
                c => cell.push(c),
            }
            continue;
        }
        match ch {
            '"' if fresh => (quoted, fresh) = (true, false),
            c if c == by => {
                row.push(std::mem::take(&mut cell));
                fresh = true;
            }
            '\r' if l.peek() == Some(&'\n') => {}
            '\n' => {
                row.push(std::mem::take(&mut cell));
                if row.len() > 1 || !row[0].is_empty() {
                    out.push(std::mem::take(&mut row));
                }
                row.clear();
                fresh = true;
            }
            c => {
                cell.push(c);
                fresh = false;
            }
        }
    }
    if !cell.is_empty() || !row.is_empty() {
        row.push(cell);
        out.push(row);
    }
    out
}

/// The columns by name, also as our own table writes them: in the language of whoever made the file. In some languages artist and artists are
/// the same word: the first column is the artist.
fn columns(head: &[String], lang: &str) -> HashMap<String, usize> {
    let of = |lang: &str| {
        let (mut column, mut known) = (HashMap::new(), 0);
        let names: Vec<(&str, String)> = TEXTS.iter().chain(&["artists"]).chain(&NUMBERS).map(|k| (*k, i18n::t(lang, k, &[]).to_lowercase())).collect();
        for (i, h) in head.iter().enumerate() {
            let mut h = h.trim().to_lowercase();
            if let Some((k, _)) = names.iter().find(|(k, said)| !column.contains_key(*k) && (h == *k || h == *said)) {
                h = k.to_string();
                known += 1;
            }
            column.insert(h, i);
        }
        (known, column)
    };
    let mut best = of(lang);
    for l in i18n::codes() {
        let other = of(&l);
        if other.0 > best.0 {
            best = other;
        }
    }
    best.1
}

/// Changes only the columns that are in the file. Empty cells clear the value only with ?empty=1, so that a table with something missing does
/// not wipe the details.
pub async fn import(c: Ctx) -> Answer {
    let b = c.bytes(64 << 20).await?;
    let text = String::from_utf8_lossy(&b);
    let text = text.trim_start_matches('\u{feff}');
    let first = text.lines().next().unwrap_or_default();
    let many = |by: char| first.matches(by).count();
    let by = if many(';') > many(',') {
        ';'
    } else if many('\t') > many(',') {
        '\t'
    } else {
        ','
    };
    let mut rows = read_csv(text, by).into_iter();
    let head = rows.next().ok_or_else(|| bad("the_csv_file_is_empty"))?;
    let column = columns(&head, &c.lang);
    if !column.contains_key("id") && !column.contains_key("path") {
        return Err(bad("the_csv_needs_an_id"));
    }
    let empty = c.q("empty") == "1";
    let (db, sid) = (&c.app.db, c.st.media_storage_id);
    let (mut updated, mut same, mut missing) = (0i64, 0i64, vec![]);
    let all = async || {
        for row in rows {
            let get = |k: &str| -> Option<String> {
                let mut v = row.get(*column.get(k)?)?.trim();
                // Added by our own table, not to look like a formula.
                if let Some(rest) = v.strip_prefix('\'').filter(|r| r.starts_with(['=', '+', '-', '@'])) {
                    v = rest;
                }
                (!v.is_empty() || empty).then(|| v.to_string())
            };
            let (id, path) = (get("id").unwrap_or_default(), get("path").unwrap_or_default());
            let mut m = None;
            if !id.is_empty() {
                m = db.one::<Media>("WHERE storage_id = $1 AND unique_id = $2", &[&sid, &id]).await?;
            }
            if m.is_none() && !path.is_empty() {
                m = db.one::<Media>("WHERE storage_id = $1 AND path = $2", &[&sid, &clean(&path)]).await?;
            }
            let Some(mut m) = m else {
                if missing.len() < 100 {
                    missing.push(either(&path, &id).to_string());
                }
                continue;
            };
            let (old, before) = (m.clone(), to_map(&m));
            for (k, to) in TEXTS.iter().zip(texts(&mut m)) {
                if let Some(v) = get(k) {
                    *to = v;
                }
            }
            if let Some(v) = get("artists") {
                m.artists = split_artists(&v);
            }
            credit(&old, &mut m);
            for (k, to) in NUMBERS.iter().zip(numbers(&mut m)) {
                match get(k) {
                    Some(v) if v.is_empty() => *to = None,
                    Some(v) => {
                        if let Ok(n) = v.replace(',', ".").parse() {
                            *to = Some(n);
                        }
                    }
                    None => {}
                }
            }
            for h in column.keys() {
                // The second one: in the tables made by version 1.0.
                if let Some(f) = h.strip_prefix("field:").or_else(|| h.strip_prefix("campo:"))
                    && let Some(v) = get(h)
                {
                    m.custom.insert(f.into(), v);
                }
            }
            if diff(&before, &to_map(&m)).is_empty() {
                same += 1;
                continue;
            }
            check_cues(&mut m).map_err(|e| said!("file_error", "file" = m.path, "error" = e.pack()))?;
            m.song_id = song_id(&m.artist, &m.title);
            db.save(&mut m).await?;
            if tags_changed(&old, &m) {
                c.write_tags(&mut m, false).await;
            }
            updated += 1;
        }
        Ok::<_, Fault>(())
    };
    let end = all().await;
    // Also when it stops at a wrong row: the ones before are in.
    if updated > 0 {
        c.app.storage_changed(sid).await;
        let what = note("csv_import_n_tracks", &[("n", &updated)]);
        c.audit("update", "track", "", &what, Default::default()).await;
    }
    end?;
    c.json(&json!({"updated": updated, "unchanged": same, "missing": missing}))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_table_from_a_spreadsheet() {
        let l = read_csv("a;b;c\r\n1;\"two; \"\"2\"\"\";\n\n\"x\ny\";5\" disc;\"end\"", ';');
        assert_eq!(l, [vec!["a", "b", "c"], vec!["1", "two; \"2\"", ""], vec!["x\ny", "5\" disc", "end"]]);
        assert!(read_csv("", ',').is_empty());
    }

    #[test]
    fn names_of_folders() {
        assert_eq!(clean_dir("../a/./b:c//d "), "a/b_c/d");
    }
}
