//! Everything people change can be put back. The database itself keeps the rows as they were before and after: a trigger sees what a
//! deletion takes away with it too, and the queries that nobody here would remember to write down. It works only inside a change: a
//! request of somebody who is signed in (see `data::change`). The rest of the time it costs nothing.
//!
//! The files that get deleted wait in a bin: see `bin`.

use crate::bin::Binned;
use crate::{App, Error, Noted, Result, refuse, said};
use data::change::{self, Change};
use data::{Db, Map, Media, Podcast, Station, Time, Tx, User};
use serde_json::Value;
use std::collections::{BTreeSet, HashMap, HashSet};
use std::sync::Arc;
use std::sync::atomic::Ordering::Relaxed;

/// Rows: a change beyond that cannot be put back.
const MOST: i64 = 100_000;
/// Of all the changes.
const ALL: i64 = 400_000;
pub(crate) const DAYS: i64 = 30;

/// What people set up. For each table, the columns that the program writes by itself: they are not put back. Not here: what happened
/// (who listened, what was played), what is happening (the queue), and what lets people in.
const TABLES: [(&str, &[&str]); 57] = [
    ("alarms", &[]),
    ("announcements", &[]),
    ("auditions", &["yes", "no"]),
    ("automations", &["last_run", "last_error"]),
    ("board_items", &["reminded"]),
    ("events", &["reminded_at", "went"]),
    ("bot_accounts", &["session", "open"]),
    ("bot_calls", &["asked"]),
    ("campaigns", &[]),
    ("clips", &[]),
    ("clocks", &[]),
    ("computers", &["seen_at", "codec", "card", "system", "upload"]),
    ("custom_fields", &[]),
    ("episodes", &[]),
    ("extensions", &["last_run", "last_error"]),
    ("feeds", &["key", "key_hash", "bare"]),
    ("gift_doors", &[]),
    ("given_shows", &["listeners", "on_air", "seen_at", "page", "partner", "key", "hash"]),
    ("goals", &[]),
    ("hls_streams", &[]),
    ("jingles", &[]),
    ("live_sessions", &["ended_at", "clean_path", "clean_size", "clean_way", "clean_state", "clean_error", "clean_first"]),
    ("live_videos", &[]),
    ("media", &["size", "mtime", "analyzed", "measured", "beats", "bpm", "music_key", "loudness", "true_peak", "auto_cue_in", "auto_cue_out", "has_video"]),
    ("media_details", &["how", "sure", "heard", "recording", "fields", "cover", "looked_at"]),
    ("media_xrays", &["faults", "worst", "codec", "kbps", "lossless", "looked_at"]),
    ("month_pages", &[]),
    ("month_posts", &["last", "key", "hash"]),
    ("month_sponsors", &["key", "hash"]),
    ("mounts", &[]),
    ("music_sources", &["away"]),
    ("pads", &[]),
    ("passages", &[]),
    ("phone_lines", &[]),
    ("playlist_folders", &[]),
    ("playlist_media", &["shuffle_pos", "pending"]),
    ("playlists", &["queue_reset_at"]),
    ("podcasts", &[]),
    ("quizzes", &["status", "opened_at", "closes_at", "closed_at", "winner_id", "passed"]),
    ("relays", &[]),
    ("role_permissions", &[]),
    ("roles", &[]),
    ("rotation_dates", &[]),
    ("rundowns", &[]),
    ("schedule_items", &[]),
    ("setting_rows", &[]),
    ("sftp_users", &["password_hash"]),
    ("shifts", &[]),
    ("shows", &["announced_for", "alerted_at"]),
    ("stations", &["local_ads"]),
    ("storage_locations", &["used_bytes", "mirror_at", "mirror_error", "doubles", "xray", "details", "acoust_id", "singing"]),
    ("streamers", &["password_hash", "blocked_until", "reminded_at"]),
    ("taken_shows", &["listeners", "checked_at", "aired_at", "error"]),
    ("track_lyrics", &[]),
    ("user_roles", &[]),
    ("users", &["password_hash", "totp_secret", "recovery_codes", "theme"]),
    ("webhooks", &["last_error", "last_sent"]),
];

/// Those of OpenRegia TV and of the app, which 1.x does not have.
const NEWER: [(&str, &[&str]); 3] = [("station_apps", &["version", "code", "made", "private_key", "certificate"]), ("tv_channels", &[]), ("tv_lists", &[])];

/// Tables that only say what goes with what, with the tables they point at: when one of the two is not there any more, the rest is put
/// back.
const LINKED: [(&str, &[(&str, &str)]); 6] = [
    ("rotation_dates", &[("media_id", "media")]),
    ("passages", &[("from_id", "media"), ("to_id", "media")]),
    ("playlist_media", &[("playlist_id", "playlists"), ("media_id", "media")]),
    ("playlist_folders", &[("playlist_id", "playlists")]),
    ("user_roles", &[("user_id", "users"), ("role_id", "roles")]),
    ("role_permissions", &[("role_id", "roles")]),
];

/// Tables whose rows need another one to be there first.
const BELONGS: [&str; 14] = [
    "media_xrays",
    "media_details",
    "playlist_media",
    "playlist_folders",
    "schedule_items",
    "user_roles",
    "role_permissions",
    "live_sessions",
    "pads",
    "jingles",
    "auditions",
    "given_shows",
    "episodes",
    "board_items",
];

/// What a track says of itself in the file too.
const TAGS: [&str; 11] = ["title", "artist", "artists", "album", "genre", "lyrics", "isrc", "year", "label", "composer", "art_at"];

const SQL: &str = "
CREATE TABLE IF NOT EXISTS openregia_undo (id bigserial PRIMARY KEY, change bigint NOT NULL, tbl text NOT NULL, old jsonb, new jsonb);
CREATE INDEX IF NOT EXISTS openregia_undo_change ON openregia_undo (change);
CREATE OR REPLACE FUNCTION openregia_remember() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE was jsonb; now jsonb;
BEGIN
	IF TG_OP <> 'INSERT' THEN was := to_jsonb(OLD); END IF;
	IF TG_OP <> 'DELETE' THEN now := to_jsonb(NEW); END IF;
	IF TG_OP <> 'UPDATE' OR was - TG_ARGV IS DISTINCT FROM now - TG_ARGV THEN -- the arguments are the columns that do not count
		INSERT INTO openregia_undo (change, tbl, old, new) VALUES (current_setting('openregia.change')::bigint, TG_TABLE_NAME, was, now);
	END IF;
	RETURN NULL;
END $f$";

fn kept_tables() -> impl Iterator<Item = (&'static str, &'static [&'static str])> {
    TABLES.into_iter().chain(NEWER)
}

fn link(table: &str) -> Option<&'static [(&'static str, &'static str)]> {
    LINKED.iter().find(|(t, _)| *t == table).map(|(_, l)| *l)
}

fn name(s: &str) -> String {
    format!("\"{}\"", s.replace('"', "\"\""))
}

fn names(l: &[String]) -> String {
    l.iter().map(|c| name(c)).collect::<Vec<_>>().join(", ")
}

/// Prepares the database.
pub(crate) async fn keep_changes(db: &Db) -> Result<()> {
    db.script(SQL).await?;
    let sql = "SELECT c.relname || ':' || encode(t.tgargs, 'escape') FROM pg_trigger t JOIN pg_class c ON c.oid = t.tgrelid WHERE t.tgname = 'openregia_remember' AND c.relnamespace = 'public'::regnamespace";
    let have: HashSet<String> = db.list::<String>(sql, &[]).await?.into_iter().collect();
    for (t, by_itself) in kept_tables() {
        let cols: Vec<&str> = ["updated_at"].iter().chain(by_itself).copied().collect();
        if have.contains(&format!("{t}:{}\\000", cols.join("\\000"))) {
            continue;
        }
        db.script(&format!(
            "DROP TRIGGER IF EXISTS openregia_remember ON {0};
             CREATE TRIGGER openregia_remember AFTER INSERT OR UPDATE OR DELETE ON {0} FOR EACH ROW WHEN (current_setting('openregia.change', true) <> '') EXECUTE FUNCTION openregia_remember('{1}')",
            name(t),
            cols.join("', '")
        ))
        .await?;
    }
    Ok(())
}

/// A row before and after. A table that begins with @ is about files.
#[derive(Clone, Debug)]
pub(crate) struct Kept {
    pub id: i64,
    pub table: String,
    pub old: Option<Map>,
    pub new: Option<Map>,
}

fn object(v: Option<Value>) -> Option<Map> {
    match v {
        Some(Value::Object(m)) => Some(m),
        _ => None,
    }
}

impl Kept {
    pub fn read(r: &data::Row) -> Result<Kept> {
        let (old, new) = (r.try_get::<_, Option<Value>>(2).map_err(data::Error::from)?, r.try_get::<_, Option<Value>>(3).map_err(data::Error::from)?);
        Ok(Kept { id: r.get(0), table: r.get(1), old: object(old), new: object(new) })
    }

    pub fn file(&self) -> Option<Binned> {
        serde_json::from_value(Value::Object(self.old.clone()?)).ok()
    }
}

/// How it went: what was changed again afterwards. With force it is put back all the same.
#[derive(Debug, Default, serde::Serialize)]
pub struct PutBack {
    pub changed: Vec<String>,
}

enum Stop {
    Conflicts,
    Failed(Error),
}

impl<E: Into<Error>> From<E> for Stop {
    fn from(e: E) -> Stop {
        Stop::Failed(e.into())
    }
}

type Step<T = ()> = std::result::Result<T, Stop>;

impl App {
    /// Whether a change left something that can be put back.
    pub async fn kept(&self, c: &Change) -> bool {
        c.wrote.load(Relaxed)
            && self.db.value("SELECT EXISTS (SELECT 1 FROM openregia_undo WHERE change = $1)", &[&c.id]).await.noted("what can be put back").unwrap_or_default()
    }

    /// Called once the request is over: a change that is too big is forgotten, and one that nobody wrote down gets a line in the activity
    /// log.
    pub async fn closed(&self, c: &Arc<Change>, user: Option<&User>, what: &str, station: i64) {
        c.end();
        if !c.wrote.load(Relaxed) {
            return;
        }
        let sql = "SELECT count(*) FROM (SELECT 1 FROM openregia_undo WHERE change = $1 LIMIT $2) x";
        let n: i64 = self.db.value(sql, &[&c.id, &(MOST + 1)]).await.noted("what can be put back").unwrap_or_default();
        if n > MOST && c.files.load(Relaxed) == 0 {
            self.db.run("DELETE FROM openregia_undo WHERE change = $1", &[&c.id]).await.noted("a change that is too big");
        }
        if n > 0 && !c.said.load(Relaxed) {
            change::within(c.clone(), self.audit(user, "action", "", "", what, station, Map::new())).await;
        }
    }

    /// Puts back a change. The writes are a change too: it can be put back in its turn.
    pub async fn undo(self: &Arc<Self>, change: i64, force: bool) -> Result<PutBack> {
        let rows = self.db.rows("SELECT id, tbl, old, new FROM openregia_undo WHERE change = $1 ORDER BY id DESC", &[&change]).await?;
        let rows = rows.iter().map(Kept::read).collect::<Result<Vec<_>>>()?;
        if change <= 0 || rows.is_empty() {
            refuse!("this_change_can_no_longer_be");
        }
        let mut u = Undoing { keys: crate::moments::keys_of_tables(&self.db).await?, ..Undoing::new(self, change) };
        let done = self.put_all_back(&mut u, &rows, force).await;
        if !matches!(&done, Ok(p) if p.changed.is_empty()) {
            u.files_again(self).await;
            return done;
        }
        self.db.run("DELETE FROM openregia_undo WHERE change = $1 AND tbl LIKE '@%'", &[&change]).await?;
        for (storage, path) in std::mem::take(&mut u.drop_files) {
            self.drop_file(storage, &path).await.noted("something that was added stays");
        }
        for id in std::mem::take(&mut u.drop_stations) {
            Box::pin(self.delete_station(id, false)).await.noted("a station that was added stays");
        }
        u.refresh().await;
        done
    }

    async fn put_all_back(&self, u: &mut Undoing<'_>, rows: &[Kept], force: bool) -> Result<PutBack> {
        self.files_back(u, rows).await?;
        let mut early = false;
        loop {
            (u.conflicts, u.drop_files, u.drop_stations) = Default::default();
            let tx = self.db.begin().await?;
            match u.rows_back(&tx, rows, force, early).await {
                Ok(()) => {
                    tx.commit().await?;
                    return Ok(PutBack::default());
                }
                Err(Stop::Conflicts) => return Ok(PutBack { changed: std::mem::take(&mut u.conflicts) }),
                // What was added has the name of what is gone.
                Err(Stop::Failed(Error::Taken)) if !early => early = true,
                Err(Stop::Failed(e)) => return Err(e),
            }
        }
    }

    /// Makes a station look again at what it knows by heart.
    async fn station_put_back(self: &Arc<Self>, id: i64, touched: &HashSet<String>) {
        let e = self.engine(id);
        e.reload().await.noted("a station that was put back");
        e.mark_dirty().await;
        e.forget_taken();
        e.songs_changed();
        e.sync_video().await;
        e.goal_changed().await;
        if touched.contains("campaigns") {
            self.sync_local(id).await.noted("the ads that change with the place");
        }
        if touched.iter().any(|t| t.starts_with("tv_")) {
            e.sync_tv(false).await;
        }
        if touched.contains("stations") && e.st().is_enabled && !e.running() {
            e.start().await.noted("a station that was put back does not start");
        }
        self.bus.tell(id, "media", &(), false);
    }

    /// Forgets the old changes.
    pub(crate) async fn tend_changes(&self) -> Result<()> {
        let sql = "DELETE FROM openregia_undo WHERE change < $1 AND tbl NOT LIKE '@%' AND change NOT IN (SELECT change FROM openregia_undo WHERE tbl LIKE '@%')";
        self.db.run(sql, &[&Time::now().days(-DAYS).micros()]).await?;
        let sql = "DELETE FROM openregia_undo WHERE tbl NOT LIKE '@%' AND id <= (SELECT id FROM openregia_undo ORDER BY id DESC OFFSET $1 LIMIT 1)";
        self.db.run(sql, &[&ALL]).await?;
        Ok(())
    }
}

pub(crate) struct Undoing<'a> {
    app: &'a Arc<App>,
    change: i64,
    keys: HashMap<String, Vec<String>>,
    cols: HashMap<String, Vec<String>>,
    conflicts: Vec<String>,
    touched: HashSet<String>,
    stations: HashSet<i64>,
    pub storages: HashSet<i64>,
    /// Tracks whose details are in the file too.
    retag: BTreeSet<i64>,
    /// Files that went back to their place.
    pub moved: Vec<(bool, Binned)>,
    /// Files that have their old sound back.
    pub reread: Vec<(i64, String)>,
    /// What was added brought these, and they go away once the database is all right.
    drop_files: Vec<(i64, String)>,
    drop_stations: Vec<i64>,
}

fn int(m: &Map, k: &str) -> i64 {
    m.get(k).and_then(Value::as_i64).unwrap_or_default()
}

fn text<'m>(m: &'m Map, k: &str) -> &'m str {
    m.get(k).and_then(Value::as_str).unwrap_or_default()
}

/// What a change did to each row in the end, whatever it went through: what it deleted, edited and added.
fn sort(rows: &[Kept], keys: &HashMap<String, Vec<String>>) -> (Vec<Kept>, Vec<Kept>, Vec<Kept>) {
    let mut net: HashMap<String, Kept> = HashMap::new();
    let mut order: Vec<String> = vec![];
    // From the first.
    for r in rows.iter().rev().filter(|r| !r.table.starts_with('@')) {
        let Some(m) = r.old.as_ref().or(r.new.as_ref()) else { continue };
        let mut k = r.table.clone();
        for c in keys.get(&r.table).into_iter().flatten() {
            k.push_str(&format!("|{}", m.get(c).unwrap_or(&Value::Null)));
        }
        match net.get_mut(&k) {
            Some(x) => x.new = r.new.clone(),
            None => {
                net.insert(k.clone(), r.clone());
                order.push(k);
            }
        }
    }
    let (mut gone, mut edited, mut added) = (vec![], vec![], vec![]);
    for k in order {
        let Some(r) = net.remove(&k) else { continue };
        match (&r.old, &r.new) {
            (None, None) => {}
            (None, _) => added.push(r),
            (_, None) => gone.push(r),
            _ => edited.push(r),
        }
    }
    let rank = |r: &Kept| BELONGS.iter().position(|t| *t == r.table).map_or(0, |i| i + 1);
    gone.sort_by(|x, y| rank(x).cmp(&rank(y)).then_with(|| x.table.cmp(&y.table)));
    added.reverse();
    (gone, edited, added)
}

impl<'a> Undoing<'a> {
    fn new(app: &'a Arc<App>, change: i64) -> Undoing<'a> {
        Undoing {
            app,
            change,
            keys: Default::default(),
            cols: Default::default(),
            conflicts: vec![],
            touched: Default::default(),
            stations: Default::default(),
            storages: Default::default(),
            reread: vec![],
            retag: Default::default(),
            moved: vec![],
            drop_files: vec![],
            drop_stations: vec![],
        }
    }

    async fn rows_back(&mut self, tx: &Tx, rows: &[Kept], force: bool, early: bool) -> Step {
        let (gone, edited, added) = sort(rows, &self.keys);
        // What was edited may have pointed at something that is gone, and now points at something that was added: it moves in between. Who
        // only ties two things together goes away first and comes back last, because there is one place for each.
        for r in added.iter().filter(|r| link(&r.table).is_some() || early) {
            self.remove(tx, r).await?;
        }
        self.insert_all(tx, &gone, false).await?;
        for r in &edited {
            self.update(tx, r).await?;
        }
        for r in added.iter().filter(|r| link(&r.table).is_none() && !early) {
            self.remove(tx, r).await?;
        }
        self.insert_all(tx, &gone, true).await?;
        if !self.conflicts.is_empty() && !force {
            return Err(Stop::Conflicts);
        }
        tx.run("UPDATE audit_logs SET undone_at = now() WHERE change = $1", &[&self.change]).await?;
        Ok(())
    }

    /// The columns of a table, as it is today.
    async fn columns(&mut self, tx: &Tx, t: &str) -> Step<Vec<String>> {
        if let Some(c) = self.cols.get(t) {
            return Ok(c.clone());
        }
        let sql = "SELECT column_name::text FROM information_schema.columns WHERE table_schema = 'public' AND table_name = $1 AND is_generated = 'NEVER'";
        let c: Vec<String> = tx.list(sql, &[&t]).await?;
        self.cols.insert(t.into(), c.clone());
        Ok(c)
    }

    fn see(&mut self, t: &str, m: &Map) {
        self.touched.insert(t.into());
        if int(m, "station_id") > 0 {
            self.stations.insert(int(m, "station_id"));
        }
        match t {
            "stations" => drop(self.stations.insert(int(m, "id"))),
            "media" => drop(self.storages.insert(int(m, "storage_id"))),
            _ => {}
        }
    }

    fn conflict(&mut self, t: &str, m: &Map) {
        if link(t).is_none() {
            let n = row_name(m);
            if !self.conflicts.contains(&n) {
                self.conflicts.push(n);
            }
        }
    }

    /// Finds a row by its key.
    fn place(&self, t: &str) -> Step<String> {
        match self.keys.get(t).filter(|k| !k.is_empty()) {
            Some(l) => Ok(l.iter().map(|k| format!("t.{0} = r.{0}", name(k))).collect::<Vec<_>>().join(" AND ")),
            None => Err(Error::Other(format!("the table {t} has no key")).into()),
        }
    }

    /// Puts back the rows that are gone: either those that tie two others together, or all the rest.
    async fn insert_all(&mut self, tx: &Tx, gone: &[Kept], ties: bool) -> Step {
        for same in gone.chunk_by(|x, y| x.table == y.table) {
            if link(&same[0].table).is_some() == ties {
                for part in same.chunks(1000) {
                    self.insert(tx, part).await?;
                }
            }
        }
        Ok(())
    }

    async fn insert(&mut self, tx: &Tx, rows: &[Kept]) -> Step {
        let t = &rows[0].table;
        let all: Vec<&Map> = rows.iter().filter_map(|r| r.old.as_ref()).collect();
        for m in &all {
            self.see(t, m);
        }
        let mut cols = self.columns(tx, t).await?;
        cols.retain(|c| all.iter().any(|m| m.contains_key(c)));
        if cols.is_empty() {
            return Ok(()); // the table is not there any more
        }
        let c = names(&cols);
        let mut q = format!("INSERT INTO {0} ({c}) SELECT {c} FROM jsonb_populate_recordset(NULL::{0}, $1::jsonb) r", name(t));
        let tied = link(t);
        if let Some(l) = tied {
            let both: Vec<String> = l.iter().map(|(col, other)| format!("EXISTS (SELECT 1 FROM {} o WHERE o.id = r.{})", name(other), name(col))).collect();
            q.push_str(&format!(" WHERE {}", both.join(" AND ")));
        }
        let back = tx.run(&format!("{q} ON CONFLICT DO NOTHING"), &[&serde_json::to_value(&all)?]).await?;
        if back < all.len() as u64 && tied.is_none() {
            let sql = format!("SELECT EXISTS (SELECT 1 FROM {0} t, jsonb_populate_record(NULL::{0}, $1::jsonb) r WHERE {1})", name(t), self.place(t)?);
            for m in all {
                // Another one has its name, or its place.
                if !tx.value::<bool>(&sql, &[&Value::Object(m.clone())]).await? {
                    return Err(said!("name_has_taken_its_place", "name" = row_name(m)).into());
                }
            }
        }
        Ok(())
    }

    async fn remove(&mut self, tx: &Tx, r: &Kept) -> Step {
        let Some(m) = &r.new else { return Ok(()) };
        let t = &*r.table;
        self.see(t, m);
        let (place, row) = (self.place(t)?, Value::Object(m.clone()));
        let same: Vec<String> = self.keys[t].iter().map(|k| format!("coalesce(t.new, t.old) -> '{0}' = to_jsonb(r) -> '{0}'", k.replace('\'', "''"))).collect();
        let sql = format!(
            "SELECT EXISTS (SELECT 1 FROM openregia_undo t, jsonb_populate_record(NULL::{}, $1::jsonb) r WHERE t.tbl = $2 AND t.change > $3 AND {}
             AND NOT EXISTS (SELECT 1 FROM audit_logs a WHERE a.change = t.change AND a.undone_at IS NOT NULL))",
            name(t),
            same.join(" AND ")
        );
        if tx.value::<bool>(&sql, &[&row, &t, &self.change]).await? {
            self.conflict(t, m);
        }
        // What was added may have brought a file with it, or a whole station.
        match t {
            "stations" => {
                self.drop_stations.push(int(m, "id"));
                self.stations.remove(&int(m, "id"));
                return Ok(());
            }
            "media" => self.drop_files.push((int(m, "storage_id"), text(m, "path").into())),
            "episodes" if !text(m, "media_path").is_empty() => {
                if let Some(p) = tx.get::<Podcast>(int(m, "podcast_id")).await? {
                    self.drop_files.push((p.storage_id, text(m, "media_path").into()));
                }
            }
            _ => {}
        }
        tx.run(&format!("DELETE FROM {0} t USING jsonb_populate_record(NULL::{0}, $1::jsonb) r WHERE {place}", name(t)), &[&row]).await?;
        Ok(())
    }

    /// Whether two values are the same. A secret is sealed again every time it is saved: what counts is what is inside.
    fn same(&self, place: &str, x: Option<&Value>, y: Option<&Value>) -> bool {
        if x == y {
            return true;
        }
        let (Some(Value::String(a)), Some(Value::String(b))) = (x, y) else { return false };
        let open = |s: &str| self.app.db.vault.open_text(place, s).ok();
        vault::locked(a) && vault::locked(b) && open(a).is_some_and(|a| !vault::locked(&a) && Some(a) == open(b))
    }

    /// A value as it was before the change, when it is still what the change made of it. Of a group of settings only those that changed go
    /// back: the others may have been touched afterwards, and have nothing to do with it.
    fn go_back(&self, place: &str, was: &Value, set: &Value, now: &Value) -> (Value, bool) {
        let (Value::Object(a), Value::Object(b), Value::Object(c)) = (was, set, now) else {
            return (was.clone(), !self.same(place, Some(set), Some(now)));
        };
        let (mut c, mut clash) = (c.clone(), false);
        for k in a.keys().chain(b.keys().filter(|k| !a.contains_key(*k))) {
            let inside = if place == "setting_rows.value" { format!("settings.{k}") } else { place.to_string() };
            if self.same(&inside, a.get(k), b.get(k)) {
                continue;
            }
            clash |= !self.same(&inside, b.get(k), c.get(k));
            match a.get(k) {
                Some(v) => c.insert(k.clone(), v.clone()),
                None => c.remove(k),
            };
        }
        (Value::Object(c), clash)
    }

    async fn update(&mut self, tx: &Tx, r: &Kept) -> Step {
        let (Some(was), Some(set)) = (&r.old, &r.new) else { return Ok(()) };
        let t = &*r.table;
        self.see(t, set);
        let place = self.place(t)?;
        let by_itself = kept_tables().find(|(n, _)| *n == t).map_or(&[][..], |(_, l)| l);
        let mut cols = self.columns(tx, t).await?;
        cols.retain(|c| {
            let (at, old) = (format!("{t}.{c}"), was.get(c));
            old.is_some() && c != "updated_at" && !by_itself.contains(&&**c) && !self.same(&at, old, set.get(c))
        });
        if cols.is_empty() {
            return Ok(());
        }
        let from = format!("jsonb_populate_record(NULL::{}, $1::jsonb) r WHERE {place}", name(t));
        let l: Vec<Value> = tx.list(&format!("SELECT to_jsonb(t) FROM {} t, {from} FOR UPDATE OF t", name(t)), &[&Value::Object(set.clone())]).await?;
        let Some(Value::Object(mut now)) = l.into_iter().next() else {
            self.conflict(t, set); // it was deleted afterwards
            return Ok(());
        };
        for c in &cols {
            let (v, clash) = self.go_back(&format!("{t}.{c}"), &was[c], set.get(c).unwrap_or(&Value::Null), now.get(c).unwrap_or(&Value::Null));
            if clash {
                self.conflict(t, &now);
            }
            now.insert(c.clone(), v);
        }
        if t == "media" && cols.iter().any(|c| TAGS.contains(&&**c)) {
            self.retag.insert(int(set, "id"));
        }
        let sets: Vec<String> = cols.iter().map(|c| format!("{0} = r.{0}", name(c))).collect();
        tx.run(&format!("UPDATE {} t SET {} FROM {from}", name(t), sets.join(", ")), &[&Value::Object(now)]).await?;
        Ok(())
    }

    /// Tells whoever keeps something by heart.
    async fn refresh(&self) {
        let a = self.app;
        if self.touched.contains("setting_rows") {
            a.load_settings().await.noted("the settings that were put back cannot be read");
        }
        for (storage, path) in &self.reread {
            a.import(*storage, path).await.noted("a file that was put back");
        }
        for id in &self.storages {
            a.storage_changed(*id).await;
        }
        for id in &self.retag {
            if let Ok(Some(mut m)) = a.db.get::<Media>(*id).await {
                a.save_tags(&mut m, true).await.noted("the details in a file");
            }
        }
        for s in a.db.all::<Station>("ORDER BY id", &[]).await.noted("the stations").unwrap_or_default() {
            if self.stations.is_empty() || self.stations.contains(&s.id) {
                a.station_put_back(s.id, &self.touched).await;
            }
        }
        if self.touched.contains("events") {
            a.events_changed();
        }
        if self.touched.contains("phone_lines") {
            a.tend_phones().await;
        }
    }
}

/// How people call a row.
fn row_name(m: &Map) -> String {
    ["name", "title", "label", "display_name", "username", "email", "question", "comment", "path", "number"]
        .iter()
        .map(|k| text(m, k))
        .find(|s| !s.is_empty())
        .unwrap_or_default()
        .into()
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    fn row(table: &str, old: Value, new: Value) -> Kept {
        Kept { id: 0, table: table.into(), old: object(Some(old)), new: object(Some(new)) }
    }

    #[test]
    fn what_a_change_did_in_the_end() {
        let keys = HashMap::from([("media".to_string(), vec!["id".to_string()]), ("playlist_media".into(), vec!["id".into()])]);
        // The newest first, as they are read.
        let rows = [
            row("media", json!({"id": 3, "title": "c"}), Value::Null),
            row("media", json!({"id": 1, "title": "b"}), json!({"id": 1, "title": "c"})),
            row("media", Value::Null, json!({"id": 3, "title": "c"})),
            row("playlist_media", json!({"id": 9}), Value::Null),
            row("media", json!({"id": 2}), Value::Null),
            row("media", json!({"id": 1, "title": "a"}), json!({"id": 1, "title": "b"})),
            row("@file", json!({"path": "x"}), Value::Null),
            row("media", Value::Null, json!({"id": 4})),
        ];
        let (gone, edited, added) = sort(&rows, &keys);
        assert_eq!(gone.iter().map(|r| &*r.table).collect::<Vec<_>>(), ["media", "playlist_media"]);
        assert_eq!(edited.len(), 1);
        assert_eq!((text(edited[0].old.as_ref().unwrap(), "title"), text(edited[0].new.as_ref().unwrap(), "title")), ("a", "c"));
        assert_eq!(added.iter().map(|r| int(r.new.as_ref().unwrap(), "id")).collect::<Vec<_>>(), [4]);
    }
}
