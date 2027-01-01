//! A backup that nobody has ever opened may not open. Once a week, at night, the last one is taken from where it was sent, and brought back
//! for real into a database of its own, which is deleted right after: see if the tables, the rows, the secrets and the music are there. The
//! radio's own database is only read.
//!
//! What is in the file may have been changed by whoever can write in that storage, and here nobody is looking: so it is written by a
//! database user made for the occasion, who owns that database and can do nothing else.

use crate::apart::{Place, Why, run};
use crate::backup::{self, Gone, database, only_sql, secret_file};
use crate::machine::disk;
use crate::moments::{Back, is_wrong};
use crate::{App, Config, Error, Noted, Result, Warning, hash_token, keys, moments, other, refuse, said, token};
use base::{i18n, note};
use data::{Db, STORE_BACKUP, StorageLocation, Time};
use flate2::read::GzDecoder;
use serde::{Deserialize, Serialize};
use std::collections::HashMap;
use std::io::{BufRead, BufReader, Read, Write};
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};
use tokio::io::AsyncRead;
use tokio_util::io::SyncIoBridge;
use vault::{Opener, locked};

const ROW: &str = "backup_trials";
const KEPT: usize = 10;
const MOST: Duration = Duration::from_secs(3 * 3600);
const WEEK: f64 = 7.0 * 86400.0;
/// Free disk that stays free.
const ROOM: u64 = 1 << 30;
/// From a storage on the internet, every week, the music in a backup bigger than this is not read.
const FAR: i64 = 5 << 30;

/// What came out of trying the backups.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Trial {
    pub at: Time,
    pub seconds: i64,
    pub by_hand: bool,
    pub parts: Vec<TrialPart>,
}

/// One backup that was tried.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct TrialPart {
    /// backup, continuous
    pub kind: String,
    pub storage: String,
    pub file: String,
    pub size: i64,
    /// Of the continuous one: the moment it gives back.
    pub made: Time,
    pub encrypted: bool,
    pub tables: i64,
    pub rows: i64,
    /// That came after the daily copy.
    pub changes: i64,
    pub secrets: i64,
    pub pictures: i64,
    pub tracks: i64,
    /// The music in it was not read.
    pub partial: bool,
    pub error: String,
    /// It was not even opened: the error is about this server, not about the backup.
    pub untried: bool,
}

/// How far it has gone.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct TrialWork {
    pub kind: String,
    /// reading, checking, stopped
    pub step: String,
    pub done: i64,
    pub total: i64,
    /// Why it was stopped.
    pub error: String,
}

#[derive(Clone, Default, Serialize, Deserialize)]
#[serde(default)]
struct Orders {
    kind: String,
    storage: i64,
    /// Where to bring it back.
    database: String,
    /// For what it has to put down: it goes together with it.
    folder: PathBuf,
    /// The music too, however much it is.
    all: bool,
    server: String,
    /// The continuous backup must have at least this piece.
    chain: String,
    number: i64,
}

#[derive(Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
enum Said {
    Work(TrialWork),
    Part(TrialPart),
}

#[derive(Default)]
pub(crate) struct Trying(Mutex<Option<TrialWork>>);

impl Trial {
    /// The first thing that went wrong. Empty: all is well.
    fn failed(&self) -> &str {
        self.parts.iter().find(|p| !p.error.is_empty() && !p.untried).map_or("", |p| &p.error)
    }
}

pub(crate) fn gb(n: u64) -> String {
    format!("{:.1}", n as f64 / 1e9)
}

fn seconds(t: std::time::SystemTime) -> i64 {
    t.duration_since(std::time::UNIX_EPOCH).map_or(0, |d| d.as_secs() as i64)
}

/// Soon after a backup, which is at night unless the computer is off then. Somebody who is live every night makes it wait, but not for ever.
fn due(now: Time, last: Option<Time>, made: Option<Time>) -> bool {
    let Some(made) = made else { return false };
    let (since, ago) = (now.since(made), last.map_or(f64::INFINITY, |t| now.since(t)));
    ago >= WEEK - 43200.0 && since >= 600.0 && (since < 4.0 * 3600.0 || last.is_some() && ago > WEEK + 3.0 * 86400.0)
}

impl App {
    /// The last ones, the newest first.
    pub async fn trials(&self) -> Result<Vec<Trial>> {
        Ok(self.db.setting(ROW).await?.unwrap_or_default())
    }

    /// How it is going. None: nothing is being tried.
    pub fn trial_work(&self) -> Option<TrialWork> {
        self.trying.0.lock().unwrap().clone()
    }

    fn trying(&self, w: Option<TrialWork>) {
        *self.trying.0.lock().unwrap() = w;
    }

    /// For who looks after the server, until a trial goes well.
    pub async fn trial_trouble(&self) -> Result<Option<Warning>> {
        if !self.settings().backup_test {
            return Ok(None);
        }
        let l = self.trials().await?;
        let bad = l.first().map(|t| t.failed()).filter(|e| !e.is_empty());
        Ok(bad.map(|e| Warning {
            id: "trial",
            text: note("the_last_backup_did_not_pass_its_test", &[("error", &e)]),
            advice: note("make_a_new_backup_and_test_it", &[]),
        }))
    }

    // ------------------------------------------------------------ when

    /// Once a week, in the hours after the backups are made.
    pub(crate) async fn scheduled_trial(&self) -> Result<()> {
        let s = self.settings();
        if !s.backup_test || !s.backup_enabled && !s.backup_continuous {
            return Ok(());
        }
        let last = self.trials().await?.first().map(|t| t.at);
        let made = if s.backup_enabled { s.backup_last } else { self.last_copy().await };
        if !due(Time::now(), last, made) {
            return Ok(());
        }
        // Somebody is live, perhaps: in ten minutes.
        let Ok(place) = self.work_apart("trial", MOST) else { return Ok(()) };
        self.try_backups(place, false).await
    }

    /// Tries the backups now.
    pub fn start_trial(&self) -> Result<()> {
        let place = self.work_apart("trial", MOST)?;
        self.trying(Some(TrialWork { kind: "backup".into(), step: "reading".into(), ..Default::default() }));
        let me = self.arc();
        tokio::spawn(async move { me.try_backups(place, true).await.noted("the trial of the backups") });
        Ok(())
    }

    async fn try_backups(&self, place: Place, by_hand: bool) -> Result<()> {
        let mut t = Trial { at: Time::now(), by_hand, ..Default::default() };
        for o in self.what_to_try(by_hand).await? {
            let (mut p, r) = self.try_one(&place, &o).await;
            if let Some(why) = place.halt.now().filter(|w| *w != Why::Late) {
                // The backup has nothing to do with it: another time.
                tracing::info!(why = %why.error(), "the trial of the backups was stopped");
                self.trying(Some(TrialWork { kind: o.kind, step: "stopped".into(), error: why.error().pack(), ..Default::default() }));
                return Ok(());
            }
            if let Err(e) = r {
                p.error = e.pack();
            }
            t.parts.push(p);
        }
        t.seconds = t.at.ago() as i64;
        let mut all = self.trials().await?;
        all.insert(0, t.clone());
        all.truncate(KEPT);
        let kept = self.db.put_setting(ROW, &all).await;
        drop(place);
        self.trying(None);
        kept?;
        let bad = t.failed().to_string();
        match t.parts.iter().find(|p| p.untried) {
            Some(p) => tracing::warn!(err = i18n::show("en", &p.error), "a backup could not be tried"),
            None if bad.is_empty() => tracing::info!(seconds = t.seconds, backups = t.parts.len(), "the backups open"),
            None => {}
        }
        if bad.is_empty() {
            return Ok(());
        }
        tracing::error!(err = i18n::show("en", &bad), "a backup did not pass its trial");
        if !by_hand {
            let text = move |lang: &str| {
                format!(
                    "🧯 {}\n{}",
                    i18n::t(lang, "the_last_backup_did_not_pass_its_test", &[("error", i18n::show(lang, &bad))]),
                    i18n::t(lang, "make_a_new_backup_and_test_it", &[])
                )
            };
            self.tell(0, "logs", text).await;
        }
        Ok(())
    }

    /// The last backup of the storage that gets them, and the continuous one.
    async fn what_to_try(&self, by_hand: bool) -> Result<Vec<Orders>> {
        let s = self.settings();
        let first = self.db.one::<StorageLocation>("WHERE type = $1 ORDER BY id", &[&STORE_BACKUP]).await?.map_or(0, |l| l.id);
        let or = |id: i64| if id == 0 { first } else { id };
        let mut out = vec![];
        if s.backup_enabled || by_hand && !s.backup_continuous {
            out.push(Orders { kind: "backup".into(), storage: or(s.backup_storage_id), all: by_hand, ..Default::default() });
        }
        if s.backup_continuous && !s.backup_continuous_id.is_empty() {
            let (chain, number) = self.line_so_far().await.unwrap_or_default();
            out.push(Orders {
                kind: "continuous".into(),
                storage: or(s.backup_continuous_storage),
                server: s.backup_continuous_id.clone(),
                chain,
                number,
                ..Default::default()
            });
        }
        Ok(out)
    }

    // ------------------------------------------------------------ the throwaway database

    /// Always the same name, so that what a sudden stop leaves behind is found at the next start.
    fn trial_name(&self) -> String {
        url::Url::parse(&self.cfg.database).map_or_else(|_| "openregia_trial".into(), |u| format!("openregia_trial_{}", &hash_token(u.path())[..10]))
    }

    /// Creates a database, and the only user who can write in it. It gives its address.
    async fn make_throwaway(&self) -> Result<String> {
        self.drop_throwaway().await?;
        let mut u = url::Url::parse(&self.cfg.database).map_err(other)?;
        let me = self.db.rows("SELECT rolsuper, rolcreatedb AND rolcreaterole FROM pg_roles WHERE rolname = current_user", &[]).await?;
        let (most, able) = me.first().map_or((false, false), |r| (r.get::<_, bool>(0), r.get::<_, bool>(1)));
        if !most && !able {
            refuse!("the_database_user_cannot_make_a_test_database", "user" = u.username());
        }
        let (n, password) = (self.trial_name(), hash_token(&token(24)));
        let until = Time::now().plus(MOST.as_secs_f64() + 3600.0).at(&jiff::tz::TimeZone::UTC).strftime("%Y-%m-%dT%H:%M:%SZ").to_string();
        let mut todo = vec![format!("CREATE ROLE {n} LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE CONNECTION LIMIT 8 PASSWORD '{password}' VALID UNTIL '{until}'")];
        if !most {
            todo.push(format!("GRANT {n} TO CURRENT_USER"));
        }
        todo.push(format!("CREATE DATABASE {n} OWNER {n} TEMPLATE template0 ENCODING 'UTF8'"));
        todo.push(format!("REVOKE ALL ON DATABASE {n} FROM PUBLIC"));
        for q in todo {
            self.db.script(&q).await.map_err(|e| said!("the_test_database_could_not_be_made_error", "error" = e))?;
        }
        let _ = (u.set_username(&n), u.set_password(Some(&password)));
        u.set_path(&n);
        Ok(u.into())
    }

    /// Takes it away, whoever is using it.
    async fn drop_throwaway(&self) -> Result<()> {
        let n = self.trial_name();
        for q in [format!("DROP DATABASE IF EXISTS {n} WITH (FORCE)"), format!("DROP ROLE IF EXISTS {n}")] {
            self.db.script(&q).await?;
        }
        Ok(())
    }

    /// Deletes what a sudden stop left behind.
    pub(crate) async fn tidy_trial(&self) {
        if self.passive() {
            return;
        }
        let n = self.trial_name();
        let there = "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1) OR EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)";
        if self.db.value::<bool>(there, &[&n]).await.unwrap_or(false) {
            self.drop_throwaway().await.noted("the database of a trial of the backups is still there");
        }
        for f in std::fs::read_dir(self.path("tmp")).into_iter().flatten().flatten() {
            if f.file_name().to_string_lossy().starts_with("trial-") {
                let _ = std::fs::remove_dir_all(f.path());
            }
        }
    }

    pub(crate) fn free_disk(&self) -> u64 {
        disk(&self.cfg.data).map_or(1 << 62, |d| d.0)
    }

    /// Whether so many bytes fit, leaving some for the database.
    pub fn has_room(&self, n: u64) -> bool {
        self.free_disk() >= n.saturating_add(crate::backup::ROOM)
    }

    /// Makes room for a backup, has it tried, and cleans up.
    async fn try_one(&self, place: &Place, o: &Orders) -> (TrialPart, Result<()>) {
        let mut p = TrialPart { kind: o.kind.clone(), made: Time::now(), untried: true, ..Default::default() };
        let mut o = Orders { folder: self.path("tmp").join(format!("trial-{}", token(8))), ..o.clone() };
        let r = self.try_it(place, &mut o, &mut p).await;
        let _ = tokio::fs::remove_dir_all(&o.folder).await;
        self.drop_throwaway().await.noted("the database of the trial is still there: it goes at the next start");
        (p, r)
    }

    async fn try_it(&self, place: &Place, o: &mut Orders, p: &mut TrialPart) -> Result<()> {
        let Some(l) = self.db.one::<StorageLocation>("WHERE type = $1 AND id = $2", &[&STORE_BACKUP, &o.storage]).await? else { refuse!("no_storage_for_backups") };
        p.storage = l.name;
        let size: i64 = self.db.value("SELECT pg_database_size(current_database())", &[]).await?;
        let need = 2 * size as u64 + ROOM;
        let narrow = |free: u64| said!("testing_the_backup_needs_n_gb", "need" = gb(need), "free" = gb(free));
        let free = self.free_disk();
        if free < need {
            return Err(narrow(free));
        }
        std::fs::create_dir_all(&o.folder)?;
        o.database = self.make_throwaway().await?;
        p.untried = false;
        let orders = serde_json::to_vec(o)?;
        let name = p.storage.clone();
        let hear = |b: &[u8]| match serde_json::from_slice(b) {
            Ok(Said::Work(w)) => self.trying(Some(w)),
            Ok(Said::Part(x)) => *p = TrialPart { storage: name.clone(), ..x },
            Err(_) => {}
        };
        // A file that grows while it opens must not take the disk of the radio.
        let full = async {
            loop {
                tokio::time::sleep(Duration::from_secs(2)).await;
                let free = self.free_disk();
                if free < ROOM {
                    return narrow(free);
                }
            }
        };
        tokio::select! {
            r = run(&place.halt, "test-backup", &orders[..], hear) => r,
            e = full => Err(e),
        }
    }
}

// ---------------------------------------------------------------- the one who reads

fn say(s: &Said) {
    let mut out = std::io::stdout().lock();
    let _ = serde_json::to_writer(&mut out, s).map_err(other).and_then(|_| Ok(out.write_all(b"\n").and_then(|_| out.flush())?));
}

/// What the other copy of the program does: it brings a backup back into the database it is given, and tells what it has found.
pub async fn try_backup(cfg: Config) -> Result<()> {
    let mut orders = vec![];
    std::io::stdin().lock().read_to_end(&mut orders)?;
    let Ok(orders) = serde_json::from_slice::<Orders>(&orders) else {
        return Err(other("this command is for OpenRegia itself: the button is in System > Backups"));
    };
    let app = App::attach(cfg).await?;
    let to = Config { database: orders.database.clone(), ..app.cfg.clone() };
    let part = TrialPart { kind: orders.kind.clone(), made: Time::now(), ..Default::default() };
    let mut t = Tester { app, orders, to, part, files: HashMap::new(), copied: None, later: None };
    if let Err(e) = t.run().await {
        t.part.error = e.pack();
    }
    say(&Said::Part(t.part));
    Ok(())
}

struct Tester {
    app: Arc<App>,
    orders: Orders,
    /// The throwaway database.
    to: Config,
    part: TrialPart,
    /// What is in the archive besides the database.
    files: HashMap<String, i64>,
    /// When the database was copied.
    copied: Option<Time>,
    /// The file with the changes that came after.
    later: Option<Gone>,
}

type From = Box<dyn AsyncRead + Send + Unpin>;

fn damaged(e: impl std::fmt::Display) -> Error {
    said!("the_copy_is_damaged_error", "error" = e)
}

fn unreachable(e: Error) -> Error {
    said!("the_storage_cant_be_reached_error", "error" = e.pack())
}

fn not_restored(e: impl std::fmt::Display) -> Error {
    said!("restoring_the_database_failed_error", "error" = e)
}

impl Tester {
    fn work(&self, step: &str, done: i64, total: i64) {
        say(&Said::Work(TrialWork { kind: self.orders.kind.clone(), step: step.into(), done, total, error: String::new() }));
    }

    async fn run(&mut self) -> Result<()> {
        let from = self.open().await?;
        // Everything of the reading happens in one thread, as it arrives.
        let keys = Opener::new(self.app.db.vault.keys(), "");
        let mut r = Reader {
            keys,
            to: self.to.clone(),
            part: std::mem::take(&mut self.part),
            folder: self.orders.folder.clone(),
            files: HashMap::new(),
            copied: None,
            later: None,
        };
        let (r, rows) = tokio::task::spawn_blocking(move || {
            let rows = r.read(SyncIoBridge::new(from));
            (r, rows)
        })
        .await
        .map_err(other)?;
        (self.part, self.files, self.copied, self.later) = (r.part, r.files, r.copied, r.later);
        let rows = rows?;
        self.work("checking", 0, 0);
        self.check(&rows).await
    }

    /// Finds the last backup. Of the continuous one it puts the pieces together, as for going back to this moment.
    async fn open(&mut self) -> Result<From> {
        let (a, o) = (&self.app, &self.orders);
        let d = a.driver(o.storage).await?;
        if o.kind == "backup" {
            let Some(l) = a.db.get::<StorageLocation>(o.storage).await? else { refuse!("storage_not_found") };
            let Some(b) = a.backups_in(&l).await.map_err(unreachable)?.into_iter().next() else { refuse!("there_is_no_backup_in", "storage" = l.name) };
            self.part.partial = !o.all && !d.is_local() && b.size > FAR;
            (self.part.file, self.part.size, self.part.made, self.part.encrypted) = (b.path.clone(), b.size, b.created_at, b.encrypted);
            return Ok(Box::new(Box::pin(d.open(&b.path, 0, None).await?)));
        }
        a.whole_line(o.storage, &o.server, &o.chain, o.number).await?;
        let tmp = o.folder.join("moment.tar.gz");
        let w = Back { storage: o.storage, server: o.server.clone(), at: Time::now(), ..Default::default() };
        let got = a.moment_file(&w, &tmp, false, &|done, total| self.work("reading", done, total)).await;
        let got = got.map_err(|e| if is_wrong(&e) { said!("this_backup_opens_with_another_key") } else { e })?;
        let f = tokio::fs::File::open(&tmp).await?;
        (self.part.made, self.part.encrypted, self.part.size) = (got, a.settings().backup_encrypt, f.metadata().await?.len() as i64);
        Ok(Box::new(f))
    }

    // ------------------------------------------------------------ what should be there

    async fn check(&mut self, want: &HashMap<String, i64>) -> Result<()> {
        for n in ["stations", "users", "media", "playlists", "setting_rows"] {
            if !want.contains_key(n) {
                refuse!("the_backup_has_no_table_named", "table" = n);
            }
        }
        let db = Db::open(&self.to.database, self.app.db.vault.clone()).await?;
        self.count(&db, Some(want)).await?;
        if let Some(f) = &self.later {
            let mut lines = BufReader::with_capacity(1 << 16, std::fs::File::open(&f.0)?);
            while lines.skip_until(b'\n')? > 0 {
                self.part.changes += 1;
            }
        }
        db.forget_connections(); // the tables are about to change under them
        moments::apply_to(&db, self.later.as_ref().map(|f| &*f.0)).await.map_err(not_restored)?;
        if self.part.changes > 0 {
            self.part.rows = 0;
            self.count(&db, None).await?;
        }
        self.old(&db).await?;
        self.secrets(&db).await?;
        if self.part.pictures == 0 && self.has_pictures() {
            refuse!("the_pictures_are_not_in_the_backup");
        }
        self.music(&db).await
    }

    /// A moment when what is in the backup was certainly already there: copying a big database takes a while.
    fn before(&self) -> Time {
        self.copied.filter(|_| self.part.changes == 0).unwrap_or(self.part.made).plus(-3600.0)
    }

    /// Counts the rows of every table, and compares them with the ones that were written.
    async fn count(&mut self, db: &Db, want: Option<&HashMap<String, i64>>) -> Result<()> {
        let all = r"SELECT relname::text FROM pg_class WHERE relkind = 'r' AND relnamespace = 'public'::regnamespace AND relname NOT LIKE 'openregia\_%' ORDER BY 1";
        let names: Vec<String> = db.list(all, &[]).await?;
        for name in &names {
            let n: i64 = db.value(&format!("SELECT count(*) FROM public.{}", moments::quoted(name)), &[]).await?;
            if let Some(w) = want.map(|w| w.get(name).copied().unwrap_or_default()).filter(|w| *w != n) {
                refuse!("a_table_did_not_come_back_whole", "table" = name, "n" = n, "want" = w);
            }
            self.part.rows += n;
        }
        if let Some(n) = want.into_iter().flat_map(|w| w.keys()).find(|n| !n.starts_with("openregia_") && !names.contains(n)) {
            refuse!("the_backup_has_no_table_named", "table" = n);
        }
        self.part.tables = names.len() as i64;
        Ok(())
    }

    /// Looks in the backup for what the radio had long before it, and still has: a backup can be in perfect order, and empty.
    async fn old(&self, db: &Db) -> Result<()> {
        for t in ["stations", "users", "playlists"] {
            let ids: Vec<i64> = self.app.db.list(&format!("SELECT id FROM {t} WHERE created_at < $1"), &[&self.before()]).await?;
            let q = format!(
                "SELECT count(*) FROM unnest($1::bigint[]) v(id) WHERE NOT EXISTS (SELECT 1 FROM public.{t} t WHERE t.id = v.id) AND v.id <= coalesce((SELECT max(id) FROM public.{t}), 9223372036854775807)"
            );
            let missing: i64 = db.value(&q, &[&ids]).await?;
            if missing > 0 {
                refuse!("n_things_are_not_in_the_backup", "n" = missing, "what" = note(t, &[]));
            }
        }
        Ok(())
    }

    /// Opens every one with the keys of this server. One that the radio itself can't open today is not a fault of the backup.
    async fn secrets(&mut self, db: &Db) -> Result<()> {
        let mut shut = 0;
        for s in keys::sealed_in(db).await? {
            if self.app.db.vault.open_text(&s.place, &s.text).is_ok_and(|v| !locked(&v)) {
                self.part.secrets += 1;
            } else if !s.same_in(&self.app.db).await {
                shut += 1;
            }
        }
        if shut > 0 {
            refuse!("n_secrets_do_not_open", "n" = shut);
        }
        Ok(())
    }

    fn has_pictures(&self) -> bool {
        fn any(d: &Path, before: Time) -> bool {
            std::fs::read_dir(d).into_iter().flatten().flatten().any(|f| match f.file_type() {
                Ok(t) if t.is_dir() => any(&f.path(), before),
                Ok(t) if t.is_file() && !f.file_name().to_string_lossy().starts_with('.') => {
                    f.metadata().and_then(|m| m.modified()).is_ok_and(|m| Time::from_unix(seconds(m)) < before)
                }
                _ => false,
            })
        }
        ["art", "branding"].iter().any(|d| any(&self.app.path(d), self.before()))
    }

    /// Looks for the tracks, when the backup has them: the ones on this server, each with its size.
    async fn music(&mut self, db: &Db) -> Result<()> {
        if self.part.partial || !self.part.file.contains("-full-") {
            return Ok(());
        }
        let (mut missing, mut which, before) = (0, String::new(), self.before());
        for r in db
            .rows("SELECT l.path, m.path, m.size FROM public.media m JOIN public.storage_locations l ON l.id = m.storage_id WHERE l.adapter IN ('', 'local')", &[])
            .await?
        {
            let (root, p, size): (String, String, i64) = (r.get(0), r.get(1), r.get(2));
            let (root, p) = (PathBuf::from(root), store::clean(&p));
            let Ok(rel) = root.strip_prefix(&self.app.cfg.data) else { continue }; // another disk: it is not in the backups
            if self.files.get(&format!("{}/{p}", rel.display())) == Some(&size) {
                self.part.tracks += 1;
            } else if std::fs::metadata(root.join(&p)).is_ok_and(|m| m.len() as i64 == size && m.modified().is_ok_and(|t| Time::from_unix(seconds(t)) < before)) {
                missing += 1; // still here, and it was here then
                which = p;
            }
        }
        if missing > 0 {
            refuse!("n_tracks_are_not_in_the_backup", "n" = missing, "name" = which);
        }
        Ok(())
    }
}

// ---------------------------------------------------------------- from the beginning to the end

struct Reader {
    keys: Opener,
    to: Config,
    part: TrialPart,
    folder: PathBuf,
    files: HashMap<String, i64>,
    copied: Option<Time>,
    later: Option<Gone>,
}

/// Tells how much has been read, every now and then.
struct Counted<R> {
    from: R,
    n: i64,
    last: Instant,
    work: TrialWork,
}

impl<R: Read> Read for Counted<R> {
    fn read(&mut self, b: &mut [u8]) -> std::io::Result<usize> {
        let n = self.from.read(b)?;
        self.n += n as i64;
        if self.last.elapsed() > Duration::from_secs(1) {
            self.last = Instant::now();
            say(&Said::Work(TrialWork { done: self.n, ..self.work.clone() }));
        }
        Ok(n)
    }
}

impl Reader {
    /// Goes through the archive, and brings the database back. It tells how many rows each table should have.
    fn read(&mut self, from: impl Read + Send + 'static) -> Result<HashMap<String, i64>> {
        let work = TrialWork { kind: self.part.kind.clone(), step: "reading".into(), total: self.part.size, ..Default::default() };
        say(&Said::Work(work.clone()));
        let from = Counted { from, n: 0, last: Instant::now(), work };
        let plain = backup::opened(Box::new(from), &self.keys).map_err(|e| if is_wrong(&e) { said!("this_backup_opens_with_another_key") } else { e })?;
        let mut tar = tar::Archive::new(GzDecoder::new(plain));
        let mut rows = None;
        for f in tar.entries().map_err(damaged)? {
            let mut f = f.map_err(damaged)?;
            if !f.header().entry_type().is_file() {
                continue;
            }
            let name = store::clean(&f.path().map_err(damaged)?.to_string_lossy());
            match (name.as_str(), name.split('/').next().unwrap_or_default()) {
                ("database.sql", _) => {
                    self.copied = f.header().mtime().ok().filter(|t| *t > 0).map(|t| Time::from_unix(t as i64));
                    rows = Some(self.pour(&mut f)?);
                }
                ("changes.jsonl", _) => {
                    let p = Gone(self.folder.join("changes.jsonl"));
                    std::io::copy(&mut f, &mut secret_file(&p.0)?).map_err(damaged)?;
                    self.later = Some(p);
                }
                (_, "art" | "branding") => self.part.pictures += 1,
                (_, d) if crate::backup::FOLDERS.contains(&d) => {}
                _ if self.part.partial => return rows.ok_or_else(|| said!("the_database_is_missing")),
                _ => _ = self.files.insert(name, f.size() as i64),
            }
        }
        std::io::copy(&mut tar.into_inner(), &mut std::io::sink()).map_err(damaged)?; // the sum at the end
        rows.ok_or_else(|| said!("the_database_is_missing"))
    }

    /// Writes the database of the backup in the throwaway one.
    fn pour(&self, from: &mut impl Read) -> Result<HashMap<String, i64>> {
        // One core at a time, and nobody waits for the disk: if the power goes, this database goes too.
        let calm = "-c client_min_messages=warning -c synchronous_commit=off -c max_parallel_maintenance_workers=0 -c max_parallel_workers_per_gather=0 -c jit=off";
        let said = self.folder.join("psql.log");
        let mut c = Command::new("psql");
        c.args(["-X", "-v", "ON_ERROR_STOP=1", "--single-transaction", "-q", "-f", "-"]).envs(database(&self.to)?).env("PGOPTIONS", calm);
        let mut c = c.stdin(Stdio::piped()).stdout(Stdio::null()).stderr(secret_file(&said)?).spawn()?;
        let mut rows = Copied::default();
        let to = c.stdin.take().ok_or_else(|| other("no pipe"))?;
        // A reader that fails ends it there: what was written must not become final.
        let sent = only_sql(&to, from, |b| rows.line(b));
        if let Err(e) = sent
            && e.kind() != std::io::ErrorKind::BrokenPipe
        {
            let _ = c.kill();
            drop(to);
            let _ = c.wait();
            return Err(damaged(e));
        }
        drop(to);
        let done = c.wait()?;
        if !done.success() {
            let all = std::fs::read(&said).unwrap_or_default();
            let all = String::from_utf8_lossy(&all[all.len().saturating_sub(2000)..]).trim().to_string();
            return Err(not_restored(if all.is_empty() { done.to_string() } else { all }));
        }
        Ok(rows.rows)
    }
}

/// Counts the rows of each table while its text goes by.
#[derive(Default)]
struct Copied {
    table: String,
    rows: HashMap<String, i64>,
}

impl Copied {
    fn line(&mut self, b: &[u8]) {
        if !self.table.is_empty() {
            if b.trim_ascii_end() == br"\." {
                self.table.clear();
            } else if let Some(n) = self.rows.get_mut(&self.table) {
                *n += 1;
            }
        } else if let Some(rest) = b.strip_prefix(b"COPY public.") {
            let end = rest.windows(2).position(|w| w == b" (").unwrap_or(rest.len());
            self.table = String::from_utf8_lossy(&rest[..end]).trim_matches('"').to_string();
            self.rows.insert(self.table.clone(), 0);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn when_to_try() {
        let now = Time::now();
        let ago = |h: f64| Some(now.plus(-h * 3600.0));
        for (last, made, want) in [
            (None, None, false),
            (None, ago(1.0), true),
            (None, ago(0.1), false),                 // it has just been made
            (None, ago(9.0), false),                 // it is day
            (ago(24.0), ago(1.0), false),            // not a week yet
            (ago(7.0 * 24.0 - 2.0), ago(1.0), true), // more or less at the same time
            (ago(8.0 * 24.0), ago(9.0), false),
            (ago(11.0 * 24.0), ago(9.0), true), // somebody is live every night
        ] {
            assert_eq!(due(now, last, made), want, "{last:?} {made:?}");
        }
    }

    #[test]
    fn rows_are_counted() {
        let mut c = Copied::default();
        for l in
            "SET x;\nCOPY public.users (id, name) FROM stdin;\n1\tAnn\n2\tBob\n\\.\n\nCOPY public.\"order\" (id) FROM stdin;\n\\.\nCREATE INDEX;\n".split_inclusive('\n')
        {
            c.line(l.as_bytes());
        }
        assert_eq!(c.rows, HashMap::from([("users".into(), 2), ("order".into(), 0)]));
    }

    #[test]
    fn only_what_is_about_the_backup_is_a_failure() {
        let part = |error: &str, untried| TrialPart { error: error.into(), untried, ..Default::default() };
        let t = |parts| Trial { parts, ..Default::default() };
        assert_eq!(t(vec![part("", false), part("no room", true)]).failed(), "");
        assert_eq!(t(vec![part("no room", true), part("damaged", false)]).failed(), "damaged");
    }
}
