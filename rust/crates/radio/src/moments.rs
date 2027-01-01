//! The continuous backup. Once a day a whole copy of the data leaves for the storage, and after it, every few seconds, only the rows that
//! have changed: the copy and the changes up to a moment give back everything as it was then.
//!
//! The database itself takes note of what changes: a trigger writes the table and the key of the row, nothing else. Here the notes become a
//! file with those rows as they are now, all read in the same instant. The file is on the disk before the notes are deleted, and stays there
//! until the storage has it: if the storage does not answer, nothing is lost and nobody waits.
//!
//! In the storage: continuous/<server>/<moment of the copy>/base.tar.gz, and next to it <number>_<moment>.tar.gz.

use crate::backup::{Asker, CONTINUOUS, add_bytes, add_file, archive, close, restore, secret_file};
use crate::{App, Config, Error, Noted, Result, either, hash_token, other, refuse, said, token};
use data::{Db, STORE_BACKUP, StorageLocation, Time, User};
use flate2::read::GzDecoder;
use futures_util::StreamExt;
use jiff::tz::TimeZone;
use md5::{Digest, Md5};
use regex::Regex;
use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::collections::HashMap;
use std::io::{BufRead, BufReader, Read, Write};
use std::path::{Path, PathBuf};
use std::sync::{Arc, LazyLock, Mutex};
use std::time::{Duration, SystemTime};
use store::Drive;
use tokio::io::AsyncReadExt;
use vault::{Opener, Vault};

const EVERY: u64 = 20; // seconds
const BATCH: usize = 2000;
const STAMP: &str = "%Y%m%dT%H%M%SZ";
/// The tables whose changes do not leave: how the computer is doing, who is signed in, what can be worked out again. The daily copy has them.
const NOT_COPIED: [&str; 6] = ["vitals", "viewer_samples", "sessions", "login_tokens", "media_sounds", "media_singings"];

/// The continuous backup of this server.
#[derive(Default)]
pub struct Moments {
    doing: tokio::sync::Mutex<Doing>, // one thing at a time: writing, sending, going back
    state: Mutex<Option<MomentsState>>,
    work: Mutex<Option<MomentsWork>>,
}

#[derive(Default)]
struct Doing {
    on: bool,    // the database is taking notes
    begun: bool, // the notes were looked at, since the program started
    line: Option<Line>,
}

/// How it is going.
#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct MomentsState {
    /// Up to when everything is in the storage.
    pub sent: Option<Time>,
    /// Files that have not left yet.
    pub waiting: i64,
    pub error: String,
    /// Since when something is wrong.
    #[serde(skip)]
    failing: Option<Time>,
}

impl MomentsState {
    /// Somebody has to look at a storage that does not answer for so long.
    pub(crate) fn stuck(&self) -> bool {
        self.failing.is_some_and(|t| t.ago() > 3.0 * 3600.0)
    }
}

/// How far the return to a moment has gone.
#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct MomentsWork {
    /// reading, writing, done, failed
    pub step: &'static str,
    pub done: i64,
    pub total: i64,
    /// The moment it went back to.
    pub got: Option<Time>,
    pub file: String,
    pub error: String,
    /// The code is needed, or it was not the right one.
    pub wrong: bool,
}

/// Where we are, kept on the disk: a database that comes from somewhere else is recognized by its number.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
struct Line {
    server: String,
    storage: i64,
    /// The copy the changes follow.
    chain: String,
    /// The one before it: it goes on too, until the new one is in the storage.
    before: String,
    /// The copy is in the storage.
    safe: bool,
    /// Of the last file.
    number: i64,
    /// Changed since the copy.
    rows: i64,
    /// The shape of the tables.
    schema: String,
    /// The pictures up to here have left.
    files: Time,
    /// The last change in the storage.
    sent: Time,
}

/// What a storage has of a server.
#[derive(Clone, Debug, PartialEq, Serialize)]
pub struct Timeline {
    pub server: String,
    pub mine: bool,
    pub encrypted: bool,
    pub spans: Vec<Span>,
}

#[derive(Clone, Debug, PartialEq, Serialize)]
pub struct Span {
    pub from: Time,
    pub to: Time,
}

/// What somebody wants back.
#[derive(Clone, Debug, Default, Deserialize)]
#[serde(default)]
pub struct Back {
    pub storage: i64,
    pub server: String,
    pub at: Time,
    /// For the ones made by another server.
    pub code: String,
    /// Only a backup file, without touching anything.
    pub file: bool,
}

fn stamp(t: Time) -> String {
    t.at(&TimeZone::UTC).strftime(STAMP).to_string()
}

fn from_stamp(s: &str) -> Option<Time> {
    let t = jiff::civil::DateTime::strptime(STAMP, s).ok()?.in_tz("UTC").ok()?;
    Some(Time::from(&t)).filter(|t| stamp(*t) == s)
}

fn is_base(name: &str) -> bool {
    name.starts_with("base.") && !name.ends_with(".tmp")
}

/// The number and the moment of a file of changes.
fn piece_name(name: &str) -> Option<(i64, Time)> {
    static SHAPE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"^(\d{10})_(\d{8}T\d{6}Z)\.tar\.gz(\.age)?$").unwrap());
    let m = SHAPE.captures(name)?;
    Some((m[1].parse().ok()?, from_stamp(&m[2])?))
}

fn names(folder: &Path) -> Vec<String> {
    std::fs::read_dir(folder).into_iter().flatten().flatten().map(|f| f.file_name().to_string_lossy().into_owned()).collect()
}

fn base_name(p: &str) -> &str {
    p.rsplit('/').next().unwrap_or(p)
}

/// Copies a file so that it is there whole, or not at all.
fn spool(from: &Path, to: &Path) -> std::io::Result<()> {
    if let Some(p) = to.parent() {
        std::fs::create_dir_all(p)?;
    }
    let tmp = PathBuf::from(format!("{}.tmp", to.display()));
    let done = (|| {
        let mut out = secret_file(&tmp)?;
        std::io::copy(&mut std::fs::File::open(from)?, &mut out)?;
        out.sync_all()?;
        std::fs::rename(&tmp, to)
    })();
    if done.is_err() {
        let _ = std::fs::remove_file(&tmp);
    }
    done
}

pub(crate) fn quoted(s: &str) -> String {
    format!("\"{}\"", s.replace('"', "\"\""))
}

struct Keyed {
    name: String,
    keys: Vec<String>,
}

const TABLES: &str = "SELECT c.relname::text, (SELECT json_agg(a.attname ORDER BY a.attnum) FROM pg_index i JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY (i.indkey) WHERE i.indrelid = c.oid AND i.indisprimary)::text
    FROM pg_class c WHERE c.relkind = 'r' AND c.relnamespace = 'public'::regnamespace AND c.relname NOT LIKE 'openregia\\_%' ORDER BY 1";

/// The tables of the program, with the columns of their keys.
fn keyed(rows: &[data::Row]) -> Result<Vec<Keyed>> {
    let mut out = vec![];
    for r in rows {
        let (name, keys): (String, Option<String>) = (r.get(0), r.get(1));
        if let Some(keys) = keys.filter(|_| !NOT_COPIED.contains(&&*name)) {
            out.push(Keyed { keys: serde_json::from_str(&keys)?, name });
        }
    }
    Ok(out)
}

/// The columns of the key of each table.
pub(crate) async fn keys_of_tables(db: &data::Db) -> Result<std::collections::HashMap<String, Vec<String>>> {
    let mut out = std::collections::HashMap::new();
    for r in db.rows(TABLES, &[]).await? {
        if let Some(keys) = r.get::<_, Option<String>>(1) {
            out.insert(r.get(0), serde_json::from_str(&keys)?);
        }
    }
    Ok(out)
}

const NOTES: &str = "
CREATE TABLE IF NOT EXISTS openregia_changes (id bigserial PRIMARY KEY, tbl text NOT NULL, key jsonb);
CREATE TABLE IF NOT EXISTS openregia_sent (n bigint NOT NULL);
CREATE OR REPLACE FUNCTION openregia_changed() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE old_key jsonb; new_key jsonb;
BEGIN
    IF TG_OP = 'TRUNCATE' THEN
        INSERT INTO openregia_changes (tbl) VALUES (TG_TABLE_NAME);
        RETURN NULL;
    END IF;
    IF TG_OP <> 'INSERT' THEN SELECT jsonb_object_agg(k, to_jsonb(OLD) -> k) INTO old_key FROM unnest(TG_ARGV) k; END IF;
    IF TG_OP <> 'DELETE' THEN SELECT jsonb_object_agg(k, to_jsonb(NEW) -> k) INTO new_key FROM unnest(TG_ARGV) k; END IF;
    IF old_key IS NOT NULL THEN INSERT INTO openregia_changes (tbl, key) VALUES (TG_TABLE_NAME, old_key); END IF;
    IF new_key IS NOT NULL AND new_key IS DISTINCT FROM old_key THEN INSERT INTO openregia_changes (tbl, key) VALUES (TG_TABLE_NAME, new_key); END IF;
    RETURN NULL;
END $f$;";

const FORGET: &str = "DROP FUNCTION IF EXISTS public.openregia_changed() CASCADE; DROP TABLE IF EXISTS public.openregia_changes, public.openregia_sent;";

impl App {
    fn moments_path(&self, p: &str) -> PathBuf {
        self.path(CONTINUOUS).join(p)
    }

    /// None: it is off.
    pub fn moments_state(&self) -> Option<MomentsState> {
        self.moments.state.lock().unwrap().clone()
    }

    /// How the last return to a moment is going.
    pub fn moments_work(&self) -> Option<MomentsWork> {
        self.moments.work.lock().unwrap().clone()
    }

    fn going(&self, w: MomentsWork) {
        *self.moments.work.lock().unwrap() = Some(w);
    }

    fn save_line(&self, l: &Line) -> Result<()> {
        std::fs::create_dir_all(self.path(CONTINUOUS))?;
        let tmp = self.moments_path("line.json.tmp");
        secret_file(&tmp)?.write_all(&serde_json::to_vec(l)?)?;
        Ok(std::fs::rename(tmp, self.moments_path("line.json"))?)
    }

    pub(crate) async fn run_moments(self: Arc<Self>) {
        loop {
            self.follow_changes().await;
            tokio::time::sleep(Duration::from_secs(EVERY)).await;
        }
    }

    /// Sends what has changed since the last time.
    async fn follow_changes(&self) {
        let mut m = self.moments.doing.lock().await;
        if !self.settings().backup_continuous || self.passive() {
            if (m.on || !m.begun)
                && let Err(err) = self.stop_notes().await
            {
                return tracing::warn!(%err, "the database goes on taking notes for the continuous backup");
            }
            *m = Doing { begun: true, ..Default::default() };
            *self.moments.state.lock().unwrap() = None;
            return;
        }
        let mut done = self.write_changes(&mut m, false).await;
        if done.is_ok() {
            done = self.send_changes(m.line.as_mut()).await;
        }
        let mut st = MomentsState::default();
        if let Err(err) = done {
            st.error = err.pack();
            let old = self.moments_state();
            st.failing = old.as_ref().and_then(|o| o.failing).or_else(|| Some(Time::now()));
            if old.is_none_or(|o| o.error != st.error) {
                tracing::warn!(%err, "the continuous backup is waiting");
            }
        }
        if let Some(l) = &m.line {
            st.sent = (!l.sent.is_zero()).then_some(l.sent);
            st.waiting = [&l.before, &l.chain].into_iter().filter(|c| !c.is_empty()).map(|c| names(&self.moments_path(c)).len() as i64).sum();
            if st.waiting == 0 && st.error.is_empty() && l.safe {
                st.sent = Some(Time::now()); // nothing has changed since
            }
        }
        *self.moments.state.lock().unwrap() = Some(st);
    }

    async fn start_notes(&self) -> Result<()> {
        let tx = self.db.begin().await?;
        let mut sql = NOTES.to_string();
        for t in keyed(&tx.rows(TABLES, &[]).await?)? {
            let keys: Vec<String> = t.keys.iter().map(|k| format!("'{}'", k.replace('\'', "''"))).collect();
            let (n, keys) = (quoted(&t.name), keys.join(", "));
            sql += &format!(
                "DROP TRIGGER IF EXISTS openregia_changed ON {n}; DROP TRIGGER IF EXISTS openregia_emptied ON {n};
                CREATE TRIGGER openregia_changed AFTER INSERT OR UPDATE OR DELETE ON {n} FOR EACH ROW EXECUTE FUNCTION openregia_changed({keys});
                CREATE TRIGGER openregia_emptied AFTER TRUNCATE ON {n} FOR EACH STATEMENT EXECUTE FUNCTION openregia_changed();"
            );
        }
        tx.script(&(sql + "INSERT INTO openregia_sent SELECT 0 WHERE NOT EXISTS (SELECT 1 FROM openregia_sent);")).await?;
        Ok(tx.commit().await?)
    }

    async fn stop_notes(&self) -> Result<()> {
        if self.db.value::<i64>("SELECT count(*) FROM pg_proc WHERE proname = 'openregia_changed'", &[]).await? > 0 {
            self.db.script(FORGET).await?;
        }
        remove_folder(&self.path(CONTINUOUS))
    }

    /// Tells one version of the tables from another: changes made on one cannot be written on the other.
    async fn shape(&self) -> Result<String> {
        let sql = "SELECT coalesce(string_agg(table_name || '.' || column_name || ' ' || udt_name, ',' ORDER BY table_name, column_name), '') FROM information_schema.columns WHERE table_schema = 'public' AND table_name NOT LIKE 'openregia\\_%'";
        Ok(hex::encode(Md5::digest(self.db.value::<String>(sql, &[]).await?)))
    }

    /// Writes a file with what has changed, and the daily copy when it is time.
    async fn write_changes(&self, m: &mut Doing, all: bool) -> Result<()> {
        if !m.on {
            self.start_notes().await?;
            (m.on, m.begun) = (true, true);
        }
        let storage = match self.settings().backup_continuous_storage {
            0 => self.db.one::<StorageLocation>("WHERE type = $1 ORDER BY id", &[&STORE_BACKUP]).await?.ok_or_else(|| said!("no_storage_for_backups"))?.id,
            n => n,
        };
        if m.line.is_none() {
            m.line = Some(self.resume_line(storage).await?);
        }
        let l = m.line.as_mut().unwrap();
        if !l.chain.is_empty() && l.storage == storage {
            let emptied = self.write_piece(l).await?;
            if !emptied && (all || !self.copy_due(l)) {
                return Ok(());
            }
        }
        self.write_copy(l, storage).await
    }

    /// Goes on from where the program stopped, if the database is still the same.
    async fn resume_line(&self, storage: i64) -> Result<Line> {
        let schema = self.shape().await?;
        if self.settings().backup_continuous_id.is_empty() {
            let id = hash_token(&token(12))[..12].to_lowercase();
            self.update_settings(|s| {
                s.backup_continuous_id = id;
                Ok(())
            })
            .await?;
        }
        let new = Line { server: self.settings().backup_continuous_id.clone(), storage, schema, ..Default::default() };
        let Some(mut l) = std::fs::read(self.moments_path("line.json")).ok().and_then(|b| serde_json::from_slice::<Line>(&b).ok()) else { return Ok(new) };
        let n: i64 = self.db.value("SELECT n FROM openregia_sent", &[]).await?;
        if l.schema != new.schema || l.server != new.server || n != l.number && n != l.number + 1 {
            tracing::info!("the continuous backup starts again from a new copy");
            remove_folder(&self.path(CONTINUOUS))?;
            return Ok(new);
        }
        // A file whose notes are still there is about to be made again.
        for c in [&l.before, &l.chain].into_iter().filter(|c| !c.is_empty()) {
            for f in names(&self.moments_path(c)) {
                if f.ends_with(".tmp") || piece_name(&f).is_some_and(|(k, _)| k > n) {
                    let _ = std::fs::remove_file(self.moments_path(c).join(f));
                }
            }
        }
        l.number = n;
        Ok(l)
    }

    /// Whether it is time for a new daily copy: at the hour of the backups, if something has changed.
    fn copy_due(&self, l: &Line) -> bool {
        let Some(begun) = from_stamp(&l.chain) else { return true };
        let (now, zone) = (Time::now(), TimeZone::system());
        let due = base::schedule::moment(now.at(&zone).date(), self.settings().backup_time, &zone);
        l.rows > 0 && now >= due && begun < due
    }

    /// Starts a new line from a whole copy of the data.
    async fn write_copy(&self, l: &mut Line, storage: i64) -> Result<()> {
        let Ok(_one) = self.backing_up.try_lock() else { return Ok(()) }; // the backup of the day is being made: at the next round
        let began = Time::now();
        let encrypt = self.settings().backup_encrypt;
        let (_, tmp) = self.archive(false, encrypt).await?;
        let chain = stamp(Time::now()); // the changes made in the meantime are still among the notes
        let folder = self.moments_path(&chain);
        let there = std::fs::create_dir_all(&folder).and_then(|_| std::fs::rename(&tmp, folder.join(format!("base{}", ending(encrypt)))));
        if let Err(e) = there {
            let _ = std::fs::remove_file(&tmp);
            return Err(e.into());
        }
        if l.storage != storage {
            (l.storage, l.before, l.safe) = (storage, String::new(), false); // the other storage keeps what it has
        } else if l.safe {
            l.before = std::mem::take(&mut l.chain);
        } else if !l.chain.is_empty() {
            remove_folder(&self.moments_path(&l.chain))?;
        }
        (l.chain, l.safe, l.rows, l.files) = (chain, false, 0, began);
        self.save_line(l)
    }

    /// Writes the rows that have changed since the last time. True: a whole table is gone, and it takes a new copy.
    async fn write_piece(&self, l: &mut Line) -> Result<bool> {
        if !self.db.value::<bool>("SELECT EXISTS (SELECT 1 FROM openregia_changes)", &[]).await? {
            return Ok(false);
        }
        let walked = Time::now();
        let tx = self.db.begin().await?;
        tx.script("SET TRANSACTION ISOLATION LEVEL REPEATABLE READ").await?;
        let (mut keys, mut rows, mut emptied) = (HashMap::<String, Vec<String>>::new(), 0, false);
        let sql = "WITH gone AS (DELETE FROM openregia_changes RETURNING tbl, key) SELECT DISTINCT tbl, key::text FROM gone ORDER BY tbl";
        for r in tx.rows(sql, &[]).await? {
            match r.get::<_, Option<String>>(1) {
                Some(k) => {
                    keys.entry(r.get(0)).or_default().push(k);
                    rows += 1;
                }
                None => emptied = true,
            }
        }
        if rows == 0 {
            tx.commit().await?;
            return Ok(emptied);
        }
        let at: Time = tx.value("SELECT now()", &[]).await?;
        let number: i64 = tx.value("UPDATE openregia_sent SET n = n + 1 RETURNING n", &[]).await?;
        let mut text = String::new();
        for t in keyed(&tx.rows(TABLES, &[]).await?)? {
            let on: Vec<String> = t.keys.iter().map(|k| format!("x.{0} = p.{0}", quoted(k))).collect();
            let n = quoted(&t.name);
            let sql = format!(
                "SELECT k.key, to_jsonb(x)::text FROM jsonb_array_elements_text($1::text::jsonb) k(key) CROSS JOIN LATERAL jsonb_populate_record(NULL::public.{n}, k.key::jsonb) p LEFT JOIN public.{n} x ON {}",
                on.join(" AND ")
            );
            let name = serde_json::to_string(&t.name)?;
            for some in keys.remove(&t.name).unwrap_or_default().chunks(BATCH) {
                for r in tx.rows(&sql, &[&serde_json::to_string(some)?]).await? {
                    // With nothing in "r", it is gone.
                    let (k, r): (String, Option<String>) = (r.get(0), r.get(1));
                    text += &format!("{{\"t\":{name},\"k\":{k}{}}}\n", r.map(|r| format!(",\"r\":{r}")).unwrap_or_default());
                }
            }
        }
        let encrypt = self.settings().backup_encrypt;
        let ways = if encrypt { Some(self.ways().await) } else { None };
        let name = format!("{number:010}_{}{}", stamp(at), ending(encrypt));
        let to: Vec<PathBuf> = [&l.before, &l.chain].into_iter().filter(|c| !c.is_empty()).map(|c| self.moments_path(c).join(&name)).collect();
        let (tmp, vault, data, since) = (self.tmp(".tar.gz"), self.db.vault.clone(), self.cfg.data.clone(), l.files);
        let write = move || {
            let done = (|| {
                let mut a = archive(&tmp, &vault, ways.as_deref())?;
                add_bytes(&mut a, text.as_bytes(), "changes.jsonl")?;
                let since = SystemTime::UNIX_EPOCH + Duration::from_millis(since.millis().max(0) as u64);
                for d in ["art", "branding", "keys"] {
                    new_files(&data.join(d), since, &mut |p| {
                        let rel = p.strip_prefix(&data).unwrap_or(p).to_string_lossy().into_owned();
                        match add_file(&mut a, p, &rel) {
                            Err(e) if e.kind() == std::io::ErrorKind::NotFound => Ok(()), // it was replaced right now: its change is on its way
                            r => r,
                        }
                    })?;
                }
                close(a)?;
                to.iter().try_for_each(|to| spool(&tmp, to)) // on the disk before the notes go
            })();
            let _ = std::fs::remove_file(&tmp);
            done
        };
        tokio::task::spawn_blocking(write).await.map_err(other)??;
        l.number = number;
        tx.commit().await?;
        l.rows += rows;
        l.files = walked.plus(-2.0);
        self.save_line(l)?;
        Ok(emptied)
    }

    /// Takes to the storage the files that are waiting, the oldest first.
    async fn send_changes(&self, l: Option<&mut Line>) -> Result<()> {
        let Some(l) = l else { return Ok(()) };
        let d = self.driver(l.storage).await?;
        for chain in [l.before.clone(), l.chain.clone()].into_iter().filter(|c| !c.is_empty()) {
            let mut files = names(&self.moments_path(&chain));
            files.retain(|f| !f.ends_with(".tmp"));
            files.sort_by_key(|f| (!is_base(f), f.clone())); // the copy first: without it the rest is worth nothing
            for f in files {
                let p = self.moments_path(&chain).join(&f);
                if let Err(e) = d.put(&format!("{CONTINUOUS}/{}/{chain}/{f}", l.server), &p).await {
                    refuse!("the_storage_cant_be_reached_error", "error" = Error::from(e).pack());
                }
                let _ = std::fs::remove_file(p);
                if let Some((_, at)) = piece_name(&f) {
                    l.sent = at;
                }
            }
        }
        if l.safe {
            return Ok(());
        }
        if !l.before.is_empty() {
            remove_folder(&self.moments_path(&l.before))?;
        }
        (l.safe, l.before) = (true, String::new());
        if l.sent.is_zero() {
            l.sent = from_stamp(&l.chain).unwrap_or_default();
        }
        self.save_line(l)?;
        self.forget_old(&d, &l.server).await.noted("an old piece of the continuous backup is still there");
        Ok(())
    }

    /// Deletes the lines that nobody can ask for anymore.
    async fn forget_old(&self, d: &Drive, server: &str) -> Result<()> {
        let old = Time::now().days(-self.settings().backup_continuous_days.max(1));
        let l = chains(d, server).await?;
        // What came later goes back far enough.
        for w in l.windows(2).filter(|w| w[1].1 < old) {
            d.delete(&format!("{CONTINUOUS}/{server}/{}", w[0].0)).await?;
        }
        Ok(())
    }

    /// What moments a storage can give back.
    pub async fn timelines(&self, storage: i64) -> Result<Vec<Timeline>> {
        let d = self.driver(storage).await?;
        let servers = match d.list(CONTINUOUS).await {
            Err(store::Fail::Missing) => return Ok(vec![]),
            l => l?,
        };
        let (mine, mut out) = (self.settings().backup_continuous_id.clone(), vec![]);
        for s in servers.iter().filter(|s| s.dir) {
            let server = base_name(&s.path);
            let mut t = Timeline { server: server.into(), mine: server == mine, encrypted: false, spans: vec![] };
            for (name, at) in chains(&d, server).await? {
                let (base, list) = pieces(&d, server, &name).await?;
                let Some(base) = base else { continue };
                let to = list.last().map_or(at, |p| p.1);
                t.encrypted = base.ends_with(".age");
                match t.spans.last_mut() {
                    Some(s) if at <= s.to.plus(2.0 * EVERY as f64) => s.to = to,
                    _ => t.spans.push(Span { from: at, to }),
                }
            }
            if !t.spans.is_empty() {
                out.push(t);
            }
        }
        // Nothing has changed since: it is as good as now.
        if let Some(sent) = self.moments_state().and_then(|s| s.sent) {
            for s in out.iter_mut().filter(|t| t.mine).filter_map(|t| t.spans.last_mut()) {
                s.to = s.to.max(sent);
            }
        }
        out.sort_by_key(|t| !t.mine);
        Ok(out)
    }

    fn reading(&self, done: i64, total: i64) {
        self.going(MomentsWork { step: "reading", done, total, ..Default::default() });
    }

    /// When the last whole copy was made, if it is in the storage.
    pub(crate) async fn last_copy(&self) -> Option<Time> {
        self.moments.doing.lock().await.line.as_ref().filter(|l| l.safe).and_then(|l| from_stamp(&l.chain))
    }

    /// The copy that is being followed and the last piece after it, when nothing is waiting to leave.
    pub(crate) async fn line_so_far(&self) -> Option<(String, i64)> {
        let m = self.moments.doing.lock().await;
        let l = m.line.as_ref().filter(|l| l.safe && l.rows > 0)?;
        self.moments_state().is_some_and(|s| s.waiting == 0).then(|| (l.chain.clone(), l.number))
    }

    /// Checks that no piece of the continuous backup is missing, up to the last one that was sent.
    pub(crate) async fn whole_line(&self, storage: i64, server: &str, chain: &str, number: i64) -> Result<()> {
        let far = |e: Error| said!("the_storage_cant_be_reached_error", "error" = e.pack());
        let d = self.driver(storage).await?;
        for (name, _) in chains(&d, server).await.map_err(far)?.into_iter().rev() {
            let (base, list) = pieces(&d, server, &name).await.map_err(far)?;
            if base.is_none() && name != chain {
                continue; // it is being sent right now
            }
            let row = list.windows(2).all(|w| w[1].0 == w[0].0 + 1);
            let end = name != chain || list.last().is_some_and(|p| p.0 >= number);
            if base.is_none() || !row || !end {
                refuse!("a_piece_of_the_continuous_backup_is_missing");
            }
            return Ok(());
        }
        refuse!("there_is_nothing_that_old")
    }

    /// Puts together an ordinary backup with everything as it was at a moment, and says which one it is.
    pub(crate) async fn moment_file(&self, w: &Back, to: &Path, encrypt: bool, work: &(dyn Fn(i64, i64) + Sync)) -> Result<Time> {
        if w.server.len() != 12 || !w.server.bytes().all(|b| b.is_ascii_lowercase() || b.is_ascii_digit()) {
            refuse!("there_is_nothing_that_old");
        }
        let d = self.driver(w.storage).await?;
        let mut found = None;
        for (name, at) in chains(&d, &w.server).await?.into_iter().rev().filter(|c| c.1 <= w.at) {
            if let (Some(base), list) = pieces(&d, &w.server, &name).await? {
                found = Some((base, list, at));
                break;
            }
        }
        let Some((base, mut list, at)) = found else { refuse!("there_is_nothing_that_old") };
        list.retain(|p| p.1 <= w.at);
        let got = list.last().map_or(at, |p| p.1);
        let total = list.len() as i64 + 1;
        work(0, total);
        let ways = if encrypt { Some(self.ways().await) } else { None };
        let (vault, keys, out) = (self.db.vault.clone(), Opener::new(self.db.vault.keys(), &w.code), to.to_path_buf());
        // One thread puts them together, in order, while others arrive.
        let (tx, rx) = tokio::sync::mpsc::channel::<Part>(16);
        let join = tokio::task::spawn_blocking(move || put_together(rx, &keys, &vault, ways.as_deref(), &out));
        let tmp = to.with_extension("base");
        let sent = async {
            let mut out = tokio::fs::File::from_std(secret_file(&tmp)?);
            tokio::io::copy(&mut d.open(&base, 0, None).await?, &mut out).await?;
            tokio::io::AsyncWriteExt::flush(&mut out).await?;
            drop(out);
            let _ = tx.send(Part::File(tmp.clone())).await;
            let read = |p: String| {
                let d = d.clone();
                async move {
                    let mut b = vec![];
                    d.open(&p, 0, None).await?.read_to_end(&mut b).await?;
                    Ok::<_, Error>(b)
                }
            };
            let mut all = futures_util::stream::iter(list.into_iter().map(|p| read(p.2))).buffered(16); // a day has more than a thousand
            let mut done = 1;
            while let Some(b) = all.next().await {
                if tx.send(Part::Bytes(b?)).await.is_err() {
                    break; // it did not go well: the thread says why
                }
                done += 1;
                work(done, total);
            }
            let _ = tx.send(Part::End).await;
            Ok::<_, Error>(())
        }
        .await;
        drop(tx);
        let made = join.await.map_err(other)?;
        let _ = std::fs::remove_file(&tmp);
        sent?;
        made?;
        Ok(got)
    }

    /// Brings everything back to a moment, or only writes a backup of it. It works on its own: see `moments_work`.
    pub fn go_back(&self, w: Back, who: Option<User>) -> Result<()> {
        if !claim(&self.moments.work) {
            refuse!("a_backup_is_already_running");
        }
        let me = self.arc();
        tokio::spawn(async move {
            match me.back(&w, who).await {
                Ok((got, file)) => {
                    let live = file.is_empty();
                    me.going(MomentsWork { step: "done", got: Some(got), file, ..Default::default() });
                    if live {
                        tracing::info!(moment = %got, "everything is back as it was: starting again");
                        tokio::time::sleep(Duration::from_millis(1500)).await; // whoever is waiting hears about it
                        me.start_again();
                    }
                }
                Err(err) => {
                    tracing::error!(%err, "going back to a moment failed");
                    let wrong = is_wrong(&err);
                    let error = if wrong { said!("this_backup_opens_with_another_key").pack() } else { err.pack() };
                    me.going(MomentsWork { step: "failed", error, wrong, ..Default::default() });
                }
            }
        });
        Ok(())
    }

    async fn back(&self, w: &Back, who: Option<User>) -> Result<(Time, String)> {
        let mut m = self.moments.doing.lock().await;
        let s = self.settings();
        if s.backup_continuous && !self.passive() {
            // Up to this instant, to be able to come back here too.
            self.write_changes(&mut m, true).await?;
            self.send_changes(m.line.as_mut()).await?;
        }
        let tmp = self.tmp(".tar.gz");
        let encrypt = w.file && s.backup_encrypt;
        let r = self.back_from(w, who, &tmp, encrypt, &mut m).await;
        let _ = std::fs::remove_file(&tmp);
        r
    }

    async fn back_from(&self, w: &Back, who: Option<User>, tmp: &Path, encrypt: bool, m: &mut Doing) -> Result<(Time, String)> {
        let got = self.moment_file(w, tmp, encrypt, &|done, total| self.reading(done, total)).await?;
        let local = got.at(&TimeZone::system());
        if w.file {
            let name = format!("openregia-data-{}{}", local.strftime("%Y-%m-%d_%H-%M-%S"), ending(encrypt));
            self.driver(w.storage).await?.put(&name, tmp).await?;
            return Ok((got, name));
        }
        let (cfg, p) = (self.cfg.clone(), tmp.to_path_buf());
        tokio::task::spawn_blocking(move || crate::backup::check(&cfg, &p, &mut Asker::default())).await.map_err(other)??;
        self.going(MomentsWork { step: "writing", ..Default::default() });
        self.stop_engines().await;
        // How to reach the storages is of today.
        let stores: String = self.db.value("SELECT coalesce(json_agg(s), '[]')::text FROM storage_locations s WHERE type = $1", &[&STORE_BACKUP]).await?;
        let was = self.settings();
        if let Err(e) = self.restore_live(tmp).await {
            self.engines_again().await.noted("the stations after the backup did not come back");
            return Err(e);
        }
        *m = Doing { begun: m.begun, ..Default::default() };
        // The program starts again after this, and does what a new version would: here goes only what must not go back in time.
        self.put_back("storage_locations", &stores).await.noted("a storage of today did not come along");
        let same = self.update_settings(|n| {
            (n.backup_continuous, n.backup_continuous_storage) = (was.backup_continuous, was.backup_continuous_storage);
            n.backup_continuous_days = was.backup_continuous_days;
            n.backup_continuous_id = either(&was.backup_continuous_id, &n.backup_continuous_id).into();
            Ok(())
        });
        same.await.noted("the settings of the continuous backup are the ones of then");
        if !w.code.is_empty() && self.sealed().await {
            self.unlock(&w.code).await.noted("the secrets are still locked");
        }
        // The note taken before went back too.
        self.audit(who.as_ref(), "go_back", "backup", "", &local.strftime("%Y-%m-%d %H:%M:%S").to_string(), 0, Default::default()).await;
        Ok((got, String::new()))
    }

    /// Puts back some rows that were there, unless they are.
    async fn put_back(&self, table: &str, rows: &str) -> Result<()> {
        let sql = format!("INSERT INTO {table} SELECT * FROM jsonb_populate_recordset(NULL::{table}, $1::text::jsonb) ON CONFLICT DO NOTHING");
        self.db.run(&sql, &[&rows]).await?;
        Ok(())
    }

    /// Restores a backup while the server is on. Everything has to begin again right after.
    pub(crate) async fn restore_live(&self, file: &Path) -> Result<()> {
        // Whoever is looking at this server stays signed in.
        let sql = "SELECT coalesce(jsonb_agg(to_jsonb(s) || jsonb_build_object('email', u.email)), '[]')::text FROM sessions s JOIN users u ON u.id = s.user_id";
        let sessions: String = self.db.value(sql, &[]).await?;
        let (cfg, file) = (self.cfg.clone(), file.to_path_buf());
        tokio::task::spawn_blocking(move || restore(&cfg, &file, &mut Asker::default())).await.map_err(other)??;
        self.db.forget_connections(); // those already open remember the old tables
        // The same number can be another person over there.
        let sql = "SELECT coalesce(jsonb_agg(s || jsonb_build_object('user_id', u.id)), '[]')::text FROM jsonb_array_elements($1::text::jsonb) s JOIN users u ON u.email = s->>'email'";
        if let Some(sessions) = self.db.value::<String>(sql, &[&sessions]).await.noted("who was signed in") {
            self.put_back("sessions", &sessions).await.noted("who was signed in");
        }
        self.load_settings().await?;
        if self.carrying() {
            self.carry().await?;
        } else {
            self.stop_engines().await;
        }
        self.close_open(&[], &[], &[]).await
    }

    pub(crate) async fn stop_engines(&self) {
        for e in self.engines() {
            self.drop_engine(e.id).await;
        }
    }

    pub(crate) async fn engines_again(&self) -> Result<()> {
        for id in self.db.list::<i64>("SELECT id FROM stations WHERE is_enabled ORDER BY id", &[]).await? {
            let e = self.engine(id);
            e.reload().await?;
            e.want();
        }
        Ok(())
    }
}

pub(crate) fn is_wrong(e: &Error) -> bool {
    matches!(e, Error::Other(m) if *m == vault::Wrong.to_string())
}

fn ending(encrypt: bool) -> &'static str {
    if encrypt { ".tar.gz.age" } else { ".tar.gz" }
}

fn remove_folder(p: &Path) -> Result<()> {
    match std::fs::remove_dir_all(p) {
        Err(e) if e.kind() != std::io::ErrorKind::NotFound => Err(e.into()),
        _ => Ok(()),
    }
}

/// The files changed since a moment.
fn new_files(folder: &Path, since: SystemTime, each: &mut impl FnMut(&Path) -> std::io::Result<()>) -> std::io::Result<()> {
    for f in std::fs::read_dir(folder).into_iter().flatten().flatten() {
        let Ok(m) = f.path().symlink_metadata() else { continue };
        if f.file_name().to_string_lossy().starts_with('.') {
            continue;
        }
        if m.is_dir() {
            new_files(&f.path(), since, each)?;
        } else if m.is_file() && m.modified().is_ok_and(|t| t >= since) {
            each(&f.path())?;
        }
    }
    Ok(())
}

/// The copies of a server, in order.
async fn chains(d: &Drive, server: &str) -> Result<Vec<(String, Time)>> {
    let l = d.list(&format!("{CONTINUOUS}/{server}")).await?;
    let mut out: Vec<_> = l.iter().filter(|i| i.dir).filter_map(|i| Some((base_name(&i.path).to_string(), from_stamp(base_name(&i.path))?))).collect();
    out.sort_by_key(|c| c.1);
    Ok(out)
}

/// The whole copy, and what came after it: number, moment, path.
async fn pieces(d: &Drive, server: &str, chain: &str) -> Result<(Option<String>, Vec<(i64, Time, String)>)> {
    let (mut base, mut out) = (None, vec![]);
    for i in d.list(&format!("{CONTINUOUS}/{server}/{chain}")).await? {
        match piece_name(base_name(&i.path)) {
            Some((n, at)) => out.push((n, at, i.path)),
            None if is_base(base_name(&i.path)) => base = Some(i.path),
            None => {}
        }
    }
    out.sort_by_key(|p| p.0);
    Ok((base, out))
}

enum Part {
    File(PathBuf),
    Bytes(Vec<u8>),
    End,
}

fn put_together(mut from: tokio::sync::mpsc::Receiver<Part>, keys: &Opener, vault: &Vault, ways: Option<&[vault::Way]>, to: &Path) -> Result<()> {
    let damaged = |e: std::io::Error| said!("this_backup_is_damaged", "error" = e);
    let mut out = archive(to, vault, ways)?;
    let mut last = HashMap::<String, String>::new(); // a row that has changed many times counts once
    while let Some(p) = from.blocking_recv() {
        let whole: Box<dyn Read> = match p {
            Part::File(p) => Box::new(std::fs::File::open(p)?),
            Part::Bytes(b) => Box::new(std::io::Cursor::new(b)),
            Part::End => {
                let all: Vec<&str> = last.values().map(|s| &**s).collect();
                add_bytes(&mut out, all.concat().as_bytes(), "changes.jsonl")?;
                return Ok(close(out)?);
            }
        };
        let plain = crate::backup::opened(whole, keys)?;
        let mut tar = tar::Archive::new(GzDecoder::new(plain));
        for f in tar.entries().map_err(damaged)? {
            let mut f = f.map_err(damaged)?;
            let name = f.path().map_err(damaged)?.into_owned();
            if name != Path::new("changes.jsonl") {
                let mut h = f.header().clone();
                out.append_data(&mut h, &name, &mut f).map_err(damaged)?;
                continue;
            }
            #[derive(Deserialize)]
            struct Change {
                t: String,
                k: Value,
            }
            let (mut lines, mut line) = (BufReader::new(f), String::new());
            while lines.read_line(&mut line).map_err(damaged)? > 0 {
                let c: Change = serde_json::from_str(&line).map_err(|e| said!("this_backup_is_damaged", "error" = e))?;
                if !line.ends_with('\n') {
                    line.push('\n');
                }
                last.insert(format!("{} {}", c.t, c.k), std::mem::take(&mut line));
            }
        }
    }
    Err(other("the storage stopped giving the backup"))
}

/// Lets one return to a moment begin at a time. Once everything is back the program is about to start again: it is not the moment for
/// another one.
fn claim(work: &Mutex<Option<MomentsWork>>) -> bool {
    let mut w = work.lock().unwrap();
    if w.as_ref().is_some_and(|g| matches!(g.step, "reading" | "writing") || g.step == "done" && g.file.is_empty()) {
        return false;
    }
    *w = Some(MomentsWork { step: "reading", ..Default::default() });
    true
}

/// Brings everything back to a moment while the server is off. It looks in the storage of the continuous backup, or in any other for
/// backups.
pub async fn restore_moment(app: &App, at: Time, who: &mut Asker) -> Result<Time> {
    let mut stores: Vec<i64> = app.db.list("SELECT id FROM storage_locations WHERE type = $1 ORDER BY id", &[&STORE_BACKUP]).await?;
    let first = app.settings().backup_continuous_storage;
    if first != 0 {
        stores.insert(0, first);
    }
    std::fs::create_dir_all(app.path("tmp"))?;
    let tmp = app.tmp(".tar.gz");
    let mut err = said!("there_is_nothing_that_old");
    for storage in stores {
        let l = match app.timelines(storage).await {
            Ok(l) => l,
            Err(e) => {
                err = e;
                continue;
            }
        };
        for t in l {
            loop {
                let w = Back { storage, server: t.server.clone(), at, code: who.typed.clone(), file: false };
                match app.moment_file(&w, &tmp, false, &|_, _| {}).await {
                    Ok(got) => {
                        let (cfg, p) = (app.cfg.clone(), tmp.clone());
                        let done = tokio::task::spawn_blocking(move || restore(&cfg, &p, &mut Asker::default())).await.map_err(other)?;
                        let _ = std::fs::remove_file(&tmp);
                        return done.map(|_| got);
                    }
                    Err(e) if is_wrong(&e) && who.ask.is_some() => {
                        who.typed = who.ask.as_ref().map(|ask| ask()).unwrap_or_default();
                        err = said!("this_backup_opens_with_another_key");
                        if who.typed.is_empty() {
                            break;
                        }
                    }
                    Err(e) => {
                        err = if is_wrong(&e) { said!("this_backup_opens_with_another_key") } else { e };
                        break;
                    }
                }
            }
        }
    }
    let _ = std::fs::remove_file(&tmp);
    Err(err)
}

const APPLY: &str = "
DO $f$
DECLARE t text; same text; x record;
BEGIN
    CREATE TEMP TABLE links ON COMMIT DROP AS SELECT conrelid::regclass::text AS tbl, conname, pg_get_constraintdef(oid) AS def FROM pg_constraint WHERE contype = 'f' AND connamespace = 'public'::regnamespace;
    FOR x IN SELECT * FROM links LOOP EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I', x.tbl, x.conname); END LOOP;
    FOR t IN SELECT DISTINCT tbl FROM back LOOP
        SELECT string_agg(format('x.%1$I = p.%1$I', a.attname), ' AND ') INTO same FROM pg_index i JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY (i.indkey)
            WHERE i.indrelid = to_regclass(format('public.%I', t)) AND i.indisprimary;
        CONTINUE WHEN same IS NULL;
        EXECUTE format('DELETE FROM public.%1$I x USING back b, LATERAL jsonb_populate_record(NULL::public.%1$I, b.key) p WHERE b.tbl = %2$L AND ', t, t) || same;
        EXECUTE format('INSERT INTO public.%1$I SELECT p.* FROM back b, LATERAL jsonb_populate_record(NULL::public.%1$I, b.row) p WHERE b.tbl = %2$L AND b.row IS NOT NULL', t, t);
    END LOOP;
    FOR x IN SELECT * FROM links LOOP EXECUTE format('ALTER TABLE %s ADD CONSTRAINT %I %s', x.tbl, x.conname, x.def); END LOOP;
    FOR x IN SELECT c.table_name AS tbl, c.column_name AS col, pg_get_serial_sequence(format('public.%I', c.table_name), c.column_name) AS seq FROM information_schema.columns c
        JOIN information_schema.tables i USING (table_schema, table_name) WHERE c.table_schema = 'public' AND i.table_type = 'BASE TABLE' AND c.column_default LIKE 'nextval(%' LOOP
        CONTINUE WHEN x.seq IS NULL;
        EXECUTE format('SELECT setval(%L, GREATEST((SELECT coalesce(max(%I), 0) + 1 FROM public.%I), (SELECT last_value FROM %s)), false)', x.seq, x.col, x.tbl, x.seq);
    END LOOP;
END $f$";

/// Writes on a database just restored the changes that came after the copy. Without any, only the notes of then are in the way.
pub(crate) fn apply(cfg: &Config, file: Option<&Path>) -> Result<()> {
    tokio::runtime::Builder::new_current_thread().enable_all().build()?.block_on(async {
        let db = Db::open(&cfg.database, Arc::new(Vault::open(&cfg.keys)?.0)).await?;
        apply_to(&db, file).await
    })
}

pub(crate) async fn apply_to(db: &Db, file: Option<&Path>) -> Result<()> {
    let Some(file) = file else { return Ok(db.script(FORGET).await?) };
    let tx = db.begin().await?;
    tx.script(&format!("{FORGET} CREATE TEMP TABLE back (tbl text, key jsonb, row jsonb) ON COMMIT DROP")).await?;
    let mut lines = BufReader::new(std::fs::File::open(file)?);
    let (mut some, mut n) = (String::new(), 0);
    loop {
        let mut line = String::new();
        let more = lines.read_line(&mut line)? > 0;
        if more {
            some.push(if n == 0 { '[' } else { ',' });
            some += line.trim_end();
            n += 1;
        }
        if n > 0 && (!more || some.len() > 4 << 20 || n >= BATCH) {
            some.push(']');
            tx.run("INSERT INTO back SELECT x->>'t', x->'k', nullif(x->'r', 'null') FROM jsonb_array_elements($1::text::jsonb) x", &[&some]).await?;
            (some, n) = Default::default();
        }
        if !more {
            break;
        }
    }
    tx.script(APPLY).await?;
    Ok(tx.commit().await?)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn names_of_the_files() {
        let t = from_stamp("20261231T094200Z").unwrap();
        assert_eq!(stamp(t), "20261231T094200Z");
        assert_eq!(piece_name("0000000012_20261231T094200Z.tar.gz.age"), Some((12, t)));
        for bad in ["12_20261231T094200Z.tar.gz", "0000000012_20261331T094200Z.tar.gz", "base.tar.gz", "0000000012_20261231T094200Z.tar.gz.tmp"] {
            assert_eq!(piece_name(bad), None, "{bad}");
        }
        assert!(is_base("base.tar.gz") && is_base("base.tar.gz.age") && !is_base("base.tar.gz.tmp"));
    }

    #[test]
    fn the_last_change_wins() {
        let d = tempfile::tempdir().unwrap();
        let (vault, _) = Vault::open(&d.path().join("keys")).unwrap();
        let pack = |name: &str, files: &[(&str, &str)]| {
            let p = d.path().join(name);
            let mut a = archive(&p, &vault, None).unwrap();
            files.iter().for_each(|(n, b)| add_bytes(&mut a, b.as_bytes(), n).unwrap());
            close(a).unwrap();
            p
        };
        let base = pack("base", &[("database.sql", "SELECT 1;"), ("art/a.jpg", "old")]);
        let one = pack("one", &[("changes.jsonl", "{\"t\":\"a\",\"k\":{\"id\": 1},\"r\":{\"x\":1}}\n{\"t\":\"b\",\"k\":{\"id\":1}}\n"), ("art/a.jpg", "new")]);
        let two = pack("two", &[("changes.jsonl", "{\"t\":\"a\",\"k\":{\"id\":1},\"r\":{\"x\":2}}\n")]);
        let (tx, rx) = tokio::sync::mpsc::channel(9);
        tx.try_send(Part::File(base)).unwrap_or_default();
        for p in [one, two] {
            tx.try_send(Part::Bytes(std::fs::read(p).unwrap())).unwrap_or_default();
        }
        tx.try_send(Part::End).unwrap_or_default();
        let to = d.path().join("all");
        put_together(rx, &Opener::new(vec![], ""), &vault, None, &to).unwrap();
        let mut t = tar::Archive::new(GzDecoder::new(std::fs::File::open(to).unwrap()));
        let mut files = vec![];
        for f in t.entries().unwrap() {
            let mut f = f.unwrap();
            let mut s = String::new();
            f.read_to_string(&mut s).unwrap();
            files.push((f.path().unwrap().display().to_string(), s));
        }
        assert_eq!(files.iter().map(|f| &*f.0).collect::<Vec<_>>(), ["database.sql", "art/a.jpg", "art/a.jpg", "changes.jsonl"]);
        let mut l: Vec<&str> = files[3].1.lines().collect();
        l.sort();
        assert_eq!(l, ["{\"t\":\"a\",\"k\":{\"id\":1},\"r\":{\"x\":2}}", "{\"t\":\"b\",\"k\":{\"id\":1}}"]);
    }
}
