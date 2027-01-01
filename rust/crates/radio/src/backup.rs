//! The backups: an archive with the database, the pictures and, on request, all the music.

use crate::trial::gb;
use crate::vitals::Warning;
use crate::{App, Config, Error, Noted, Result, Settings, VERSION, hash_token, other, refuse, said, token};
use base::note;
use data::{STORE_BACKUP, StorageLocation, Time};
use flate2::read::GzDecoder;
use flate2::write::GzEncoder;
use serde::Serialize;
use std::collections::HashMap;
use std::fs::File;
use std::io::{BufRead, BufReader, BufWriter, Read, Seek, SeekFrom, Write};
use std::os::unix::fs::OpenOptionsExt;
use std::path::{Component, Path, PathBuf};
use std::process::Command;
use std::time::Duration;
use vault::{Opener, Vault, Way};

/// A backup in a storage.
#[derive(Clone, Debug, PartialEq, Serialize)]
pub struct BackupFile {
    pub storage_id: i64,
    pub storage: String,
    pub path: String,
    pub size: i64,
    pub created_at: Time,
    pub encrypted: bool,
}

/// In the header of the database: the version that made the backup.
const MADE_BY: &str = "OPENREGIA.version";
const PREFIX: &str = "openregia-";
const END: &str = ".tar.gz";
/// Free disk that stays free.
pub(crate) const ROOM: u64 = 200 << 20;
/// The folders of our own data that every backup holds. The words of the recordings took hours of work to write.
pub(crate) const FOLDERS: [&str; 4] = ["art", "branding", "keys", "transcripts"];
/// The continuous backup, in its storage.
pub(crate) const CONTINUOUS: &str = "continuous";

/// Recognizes a backup from its name, encrypted or not.
pub fn is_backup(name: &str) -> bool {
    name.strip_suffix(".age").unwrap_or(name).ends_with(END)
}

/// How pg_dump and psql reach the database. The password travels in the environment: as an argument every process could see it.
pub(crate) fn database(cfg: &Config) -> Result<Vec<(&'static str, String)>> {
    let u = url::Url::parse(&cfg.database).map_err(other)?;
    let plain = |s: &str| percent_encoding::percent_decode_str(s).decode_utf8_lossy().into_owned();
    let mode = u.query_pairs().find(|(k, _)| k == "sslmode").map_or("prefer".into(), |(_, v)| v.into_owned());
    Ok(vec![
        ("PGHOST", u.host_str().unwrap_or_default().trim_matches(['[', ']']).into()),
        ("PGPORT", u.port().unwrap_or(5432).to_string()),
        ("PGUSER", plain(u.username())),
        ("PGPASSWORD", plain(u.password().unwrap_or_default())),
        ("PGDATABASE", plain(u.path().trim_matches('/'))),
        ("PGSSLMODE", mode),
    ])
}

/// What only the program may read.
pub(crate) fn secret_file(p: &Path) -> std::io::Result<File> {
    let _ = std::fs::remove_file(p);
    std::fs::OpenOptions::new().create_new(true).write(true).mode(0o600).open(p)
}

/// An archive that is being written, encrypted or not.
pub(crate) enum Closed {
    Open(BufWriter<File>),
    Sealed(Box<age::stream::StreamWriter<BufWriter<File>>>),
}

impl Closed {
    pub fn new(f: File, vault: &Vault, ways: Option<&[Way]>) -> std::io::Result<Closed> {
        let f = BufWriter::with_capacity(256 << 10, f);
        Ok(match ways {
            Some(w) => Closed::Sealed(Box::new(vault.encrypt(f, w)?)),
            None => Closed::Open(f),
        })
    }

    pub fn finish(self) -> std::io::Result<()> {
        let mut f = match self {
            Closed::Open(f) => f,
            Closed::Sealed(s) => s.finish()?,
        };
        f.flush()
    }
}

impl Write for Closed {
    fn write(&mut self, b: &[u8]) -> std::io::Result<usize> {
        match self {
            Closed::Open(f) => f.write(b),
            Closed::Sealed(s) => s.write(b),
        }
    }

    fn flush(&mut self) -> std::io::Result<()> {
        match self {
            Closed::Open(f) => f.flush(),
            Closed::Sealed(s) => s.flush(),
        }
    }
}

pub(crate) type Archive = tar::Builder<GzEncoder<Closed>>;

/// Music and pictures do not get any smaller: the processor is for the station.
pub(crate) fn archive(to: &Path, vault: &Vault, ways: Option<&[Way]>) -> std::io::Result<Archive> {
    Ok(tar::Builder::new(GzEncoder::new(Closed::new(secret_file(to)?, vault, ways)?, flate2::Compression::fast())))
}

pub(crate) fn close(a: Archive) -> std::io::Result<()> {
    a.into_inner()?.finish()?.finish()
}

pub(crate) fn add_file(a: &mut Archive, from: &Path, name: &str) -> std::io::Result<()> {
    let f = File::open(from)?;
    let m = f.metadata()?;
    let mut h = tar::Header::new_gnu();
    h.set_mode(0o644);
    h.set_size(m.len());
    h.set_mtime(m.modified().ok().and_then(|t| t.duration_since(std::time::UNIX_EPOCH).ok()).map_or(0, |d| d.as_secs()));
    // It may grow meanwhile, or be cut.
    let whole = f.take(m.len()).chain(std::io::repeat(0)).take(m.len());
    a.append_data(&mut h, name, whole)
}

pub(crate) fn add_bytes(a: &mut Archive, b: &[u8], name: &str) -> std::io::Result<()> {
    let mut h = tar::Header::new_gnu();
    h.set_mode(0o644);
    h.set_size(b.len() as u64);
    h.set_mtime(Time::now().unix().max(0) as u64);
    a.append_data(&mut h, name, b)
}

/// Everything in a folder, except what is hidden.
pub(crate) fn add_folder(a: &mut Archive, from: &Path, name: &str) -> std::io::Result<()> {
    let mut l: Vec<_> = std::fs::read_dir(from).into_iter().flatten().flatten().collect();
    l.sort_by_key(|e| e.file_name());
    for e in l {
        let own = e.file_name().to_string_lossy().into_owned();
        let Ok(kind) = e.file_type() else { continue };
        if own.starts_with('.') {
            continue;
        }
        let to = format!("{name}/{own}");
        match () {
            _ if kind.is_dir() => add_folder(a, &e.path(), &to)?,
            _ if kind.is_file() => match add_file(a, &e.path(), &to) {
                Err(e) if e.kind() == std::io::ErrorKind::NotFound => {} // deleted in the meantime: with all the music this takes a while
                r => r?,
            },
            _ => {}
        }
    }
    Ok(())
}

/// How much the files of a folder weigh.
fn weight(folder: &Path) -> u64 {
    let one = |e: std::fs::DirEntry| match e.file_type() {
        Ok(t) if t.is_dir() => weight(&e.path()),
        Ok(t) if t.is_file() => e.metadata().map_or(0, |m| m.len()),
        _ => 0,
    };
    std::fs::read_dir(folder).into_iter().flatten().flatten().map(one).sum()
}

/// Copies the database into a file.
pub(crate) async fn dump(cfg: &Config, to: &Path) -> Result<()> {
    let mut f = secret_file(to)?;
    writeln!(f, "{CLEAR}")?; // whichever version restores it
    let mut c = tokio::process::Command::new("nice");
    c.args(["-n", "10", "pg_dump", "--clean", "--if-exists", "--no-owner", "--no-privileges", "--exclude-table-data=public.openregia_undo"])
        .arg("--exclude-table-data=public.room_messages") // these are deleted after a few hours: a copy would keep them
        .envs(database(cfg)?)
        .kill_on_drop(true);
    let c = c.stdout(f).stderr(std::process::Stdio::piped()).spawn()?;
    let out = tokio::time::timeout(Duration::from_secs(3600), c.wait_with_output()).await.map_err(|_| Error::Network(crate::Network::Late))??;
    if !out.status.success() {
        let said = String::from_utf8_lossy(&out.stderr).trim().to_string();
        refuse!("copying_the_database_failed_error", "error" = said);
    }
    Ok(())
}

impl App {
    /// Creates an archive and puts it in the chosen storage. 0: the first one for backups.
    pub async fn backup(&self, storage: i64, media: bool) -> Result<String> {
        let Ok(_one) = self.backing_up.try_lock() else { refuse!("a_backup_is_already_running") };
        let storage = match storage {
            0 => self.db.one::<StorageLocation>("WHERE type = $1 ORDER BY id", &[&STORE_BACKUP]).await?.ok_or_else(|| said!("no_storage_for_backups"))?.id,
            n => n,
        };
        let to = self.driver(storage).await?;
        let (name, tmp) = self.archive(media, self.settings().backup_encrypt).await?;
        let sent = to.take(&name, &tmp).await; // on the same disk a copy would need as much room again
        let _ = tokio::fs::remove_file(&tmp).await;
        sent?;
        Ok(name)
    }

    /// Leaves the archive in the backup folder of this server, whatever storage is chosen in the settings: the installation script needs it,
    /// and then copies it out of the container.
    pub async fn backup_here(&self, media: bool) -> Result<String> {
        let (name, tmp) = self.archive(media, self.settings().backup_encrypt).await?;
        tokio::fs::create_dir_all(self.path("backups")).await?;
        tokio::fs::rename(&tmp, self.path("backups").join(&name)).await?;
        Ok(name)
    }

    /// The one made before a new version touches anything. With another name than the others, it is not deleted to make room for them.
    pub(crate) async fn backup_before(&self) -> Result<String> {
        let (name, tmp) = self.archive(false, self.settings().backup_encrypt).await?;
        let name = name.replacen(&format!("{PREFIX}data-"), &format!("before-{}-", VERSION.split('.').next().unwrap_or_default()), 1);
        tokio::fs::create_dir_all(self.path("backups")).await?;
        tokio::fs::rename(&tmp, self.path("backups").join(&name)).await?;
        Ok(name)
    }

    /// The storages that a whole backup takes with it.
    async fn on_this_disk(&self) -> Result<Vec<(PathBuf, String)>> {
        let l = self.db.all::<StorageLocation>("WHERE adapter = 'local' AND type <> $1 ORDER BY id", &[&STORE_BACKUP]).await?;
        let inside = |l: StorageLocation| Path::new(&l.path).strip_prefix(&self.cfg.data).ok().map(|r| (l.path.clone().into(), r.to_string_lossy().into_owned()));
        Ok(l.into_iter().filter_map(inside).collect())
    }

    /// Refuses a backup that would not fit. It is made on this disk, and the database is there in plain text too, for a while: a disk that
    /// gets full stops the database, and the station with it.
    async fn room_for(&self, media: bool, folders: &[(PathBuf, String)]) -> Result<()> {
        let sql = "SELECT coalesce(sum(pg_table_size(oid)), 0)::bigint FROM pg_class WHERE relkind = 'r' AND relnamespace = 'public'::regnamespace";
        let mut need = self.db.value::<i64>(sql, &[]).await? as u64;
        if media {
            let all: Vec<PathBuf> = folders.iter().map(|f| f.0.clone()).collect();
            need += tokio::task::spawn_blocking(move || all.iter().map(|f| weight(f)).sum::<u64>()).await.map_err(other)?;
        }
        if !self.has_room(need) {
            refuse!("making_a_backup_needs_n_gb", "need" = gb(need + ROOM), "free" = gb(self.free_disk()));
        }
        Ok(())
    }

    /// The secrets in the database are always sealed; `encrypt` closes the whole file too, and then its name ends with .age.
    pub(crate) async fn archive(&self, media: bool, encrypt: bool) -> Result<(String, PathBuf)> {
        let ways = if encrypt { Some(self.ways().await) } else { None };
        let mut folders: Vec<(PathBuf, String)> = FOLDERS.iter().map(|d| (self.path(d), d.to_string())).collect();
        if media {
            folders.extend(self.on_this_disk().await?);
            folders.push((self.path("tv"), "tv".into()));
        }
        self.room_for(media, &folders).await?;
        let (sql, tmp) = (self.tmp(".sql"), self.tmp(END));
        let made = async {
            dump(&self.cfg, &sql).await?;
            let (sql, tmp, vault) = (sql.clone(), tmp.clone(), self.db.vault.clone());
            let write = move || {
                let mut a = archive(&tmp, &vault, ways.as_deref())?;
                a.append_pax_extensions([(MADE_BY, VERSION.as_bytes())])?;
                add_file(&mut a, &sql, "database.sql")?;
                for (from, name) in &folders {
                    add_folder(&mut a, from, name)?;
                }
                close(a)
            };
            tokio::task::spawn_blocking(write).await.map_err(other)??;
            Ok::<_, Error>(())
        }
        .await;
        let _ = tokio::fs::remove_file(&sql).await;
        if let Err(e) = made {
            let _ = tokio::fs::remove_file(&tmp).await;
            return Err(e);
        }
        let (kind, age) = (if media { "full" } else { "data" }, if encrypt { ".age" } else { "" });
        let when = Time::now().at(&jiff::tz::TimeZone::system()).strftime("%Y-%m-%d_%H-%M-%S").to_string();
        Ok((format!("{PREFIX}{kind}-{when}{END}{age}"), tmp))
    }

    /// All of them, the last first.
    pub async fn backups(&self) -> Result<Vec<BackupFile>> {
        let mut out = vec![];
        for l in self.db.all::<StorageLocation>("WHERE type = $1 ORDER BY id", &[&STORE_BACKUP]).await? {
            out.extend(self.backups_in(&l).await.noted("the backups in a storage").unwrap_or_default());
        }
        out.sort_by_key(|b| std::cmp::Reverse(b.created_at));
        Ok(out)
    }

    /// Those of a storage, the last first.
    pub(crate) async fn backups_in(&self, l: &StorageLocation) -> Result<Vec<BackupFile>> {
        let mut out = vec![];
        for i in self.store.get(l)?.walk().await? {
            if !i.dir && is_backup(&i.path) && !store::under(&i.path, CONTINUOUS) {
                let encrypted = i.path.ends_with(".age");
                out.push(BackupFile { storage_id: l.id, storage: l.name.clone(), path: i.path, size: i.size, created_at: Time::from_unix(i.mtime), encrypted });
            }
        }
        out.sort_by_key(|b| std::cmp::Reverse(b.created_at));
        Ok(out)
    }

    /// Every minute: makes the one of the day when its time comes.
    pub(crate) async fn scheduled_backup(&self) -> Result<()> {
        let s = self.settings();
        if self.started.ago() < 120.0 {
            return Ok(());
        }
        let now = Time::now();
        if !due(&s, now, &jiff::tz::TimeZone::system()) {
            return Ok(());
        }
        let made = self.backup(s.backup_storage_id, s.backup_media).await;
        let error = made.as_ref().err().map(|e| e.pack()).unwrap_or_default();
        self.update_settings(|s| {
            (s.backup_last, s.backup_last_error) = (Some(now), error);
            Ok(())
        })
        .await?;
        made?;
        if s.backup_keep > 0 {
            let mut n = HashMap::<i64, i64>::new();
            for b in self.backups().await?.into_iter().filter(|b| b.path.starts_with(PREFIX)) {
                let n = n.entry(b.storage_id).or_default();
                *n += 1;
                if *n > s.backup_keep {
                    self.driver(b.storage_id).await?.delete(&b.path).await?;
                }
            }
        }
        Ok(())
    }
}

/// Whether the backup of today is still to be made. If the server was off at the planned time, it is made as soon as possible. If it failed
/// it is tried again every hour, for a while: a storage that is down for ten minutes is not worth a day.
fn due(s: &Settings, now: Time, zone: &jiff::tz::TimeZone) -> bool {
    let due = base::schedule::moment(now.at(zone).date(), s.backup_time, zone);
    if !s.backup_enabled || now < due {
        return false;
    }
    match s.backup_last {
        Some(last) if last >= due => !s.backup_last_error.is_empty() && now.since(last) >= 3600.0 && now.since(due) < 5.0 * 3600.0,
        _ => true,
    }
}

impl App {
    /// For who looks after the server, until a backup goes well.
    pub(crate) fn backup_trouble(&self) -> Option<Warning> {
        let s = self.settings();
        let warn = |id, text: &str, e: &String| Some(Warning { id, text: note(text, &[("error", e)]), advice: note("check_the_storage_and_make_one_by_hand", &[]) });
        if s.backup_enabled && !s.backup_last_error.is_empty() {
            return warn("backup", "the_last_automatic_backup_failed_error", &s.backup_last_error);
        }
        let m = self.moments_state().filter(|m| s.backup_continuous && m.stuck())?;
        warn("moments", "the_continuous_backup_is_stuck", &m.error)
    }
}

/// Gets from a person what opens a backup when the keys of this server do not: a recovery code, a password, the text of a key. An empty
/// answer stops there. The right one is asked for only once.
#[derive(Default)]
pub struct Asker {
    pub ask: Option<Box<dyn Fn() -> String>>,
    pub typed: String,
}

/// Reads a backup, encrypted or not.
pub fn open_backup(cfg: &Config, file: &Path, who: &mut Asker) -> Result<Box<dyn Read>> {
    let mut f = File::open(file)?;
    let mut start = vec![];
    Read::by_ref(&mut f).take(64).read_to_end(&mut start)?;
    f.seek(SeekFrom::Start(0))?;
    if !vault::encrypted(&start) {
        return Ok(Box::new(f));
    }
    let (keys, _) = Vault::open(&cfg.keys)?;
    let mut typed = who.typed.clone();
    loop {
        match Opener::new(keys.keys(), &typed).open(BufReader::new(f.try_clone()?)) {
            Ok(r) => {
                who.typed = typed;
                return Ok(Box::new(r));
            }
            Err(e) if e.get_ref().is_some_and(|e| e.is::<vault::Wrong>()) => {}
            Err(e) => return Err(e.into()),
        }
        typed = who.ask.as_ref().map(|ask| ask()).unwrap_or_default();
        if typed.is_empty() {
            refuse!("this_backup_opens_with_another_key");
        }
        f.seek(SeekFrom::Start(0))?;
    }
}

/// What is in an encrypted file, or the file as it is. It answers `vault::Wrong` when these keys do not open it.
pub(crate) fn opened(from: Box<dyn Read>, keys: &Opener) -> Result<Box<dyn Read>> {
    let damaged = |e: std::io::Error| said!("this_backup_is_damaged", "error" = e);
    let mut b = BufReader::with_capacity(64 << 10, from);
    if !vault::encrypted(b.fill_buf().map_err(damaged)?) {
        return Ok(Box::new(b));
    }
    let wrong = |e: &std::io::Error| e.get_ref().is_some_and(|e| e.is::<vault::Wrong>());
    Ok(Box::new(keys.open(b).map_err(|e| if wrong(&e) { other(vault::Wrong) } else { damaged(e) })?))
}

/// Reads a backup up to its end: one that is damaged or cut is found before touching anything.
pub(crate) fn check(cfg: &Config, file: &Path, who: &mut Asker) -> Result<()> {
    let mut gz = GzDecoder::new(open_backup(cfg, file, who)?);
    if gz.header().is_none() {
        // Nothing at all, something else, or the first piece of an encrypted one was changed.
        return Err(match gz.read(&mut [0]) {
            Err(e) if e.kind() != std::io::ErrorKind::InvalidInput && e.kind() != std::io::ErrorKind::UnexpectedEof => said!("this_backup_is_damaged", "error" = e),
            _ => said!("the_file_isnt_an_openregia_backup"),
        });
    }
    std::io::copy(&mut gz, &mut std::io::sink()).map_err(|e| said!("this_backup_is_damaged", "error" = e))?;
    Ok(())
}

/// What comes before the content of a database: everything that is there goes. A version after the one of the backup may have added tables
/// that hold on to the others, and the function of the continuous backup would stay on them.
const CLEAR: &str = "DROP FUNCTION IF EXISTS public.openregia_changed() CASCADE;
DROP FUNCTION IF EXISTS public.openregia_remember() CASCADE;
DO $$ DECLARE t text; BEGIN
  FOR t IN SELECT relname FROM pg_class c WHERE relnamespace = 'public'::regnamespace AND relkind IN ('r', 'p')
    AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.objid = c.oid AND d.deptype = 'e') LOOP EXECUTE format('DROP TABLE IF EXISTS public.%I CASCADE', t); END LOOP;
END $$;";

/// Copies the content of a database so that psql runs nothing but SQL: its own commands, which can start programs, stay closed behind a key
/// that whoever wrote the file cannot know. Our backups have such a lock too, with another key: it goes. Each line is shown to `look`.
pub(crate) fn only_sql(to: impl Write, from: impl Read, mut look: impl FnMut(&[u8])) -> std::io::Result<()> {
    let (mut w, mut r) = (BufWriter::new(to), BufReader::with_capacity(1 << 16, from));
    writeln!(w, "\\restrict {}", hash_token(&token(24)))?;
    writeln!(w, "{CLEAR}")?;
    let mut line = vec![];
    while r.read_until(b'\n', &mut line)? > 0 {
        if !line.starts_with(b"\\restrict ") && !line.starts_with(b"\\unrestrict ") {
            w.write_all(&line)?;
            look(&line);
        }
        line.clear();
    }
    w.flush()
}

/// A name in an archive that stays inside the folder of the data.
fn inside(name: &Path) -> Option<PathBuf> {
    let mut out = PathBuf::new();
    for c in name.components() {
        match c {
            Component::Normal(n) => out.push(n),
            Component::CurDir => {}
            _ => return None,
        }
    }
    (!out.as_os_str().is_empty()).then_some(out)
}

/// Makes the folders that a file needs. None of them may be a link to somewhere else.
fn room_for(root: &Path, name: &Path) -> std::io::Result<PathBuf> {
    let mut at = root.to_path_buf();
    for c in name.parent().into_iter().flat_map(|p| p.components()) {
        at.push(c);
        match std::fs::symlink_metadata(&at) {
            Ok(m) if m.is_dir() => {}
            Ok(_) => return Err(std::io::Error::other(format!("{} is not a folder", at.display()))),
            Err(_) => std::fs::create_dir(&at)?,
        }
    }
    at.push(name.file_name().unwrap_or_default());
    if std::fs::symlink_metadata(&at).is_ok_and(|m| m.is_symlink()) {
        std::fs::remove_file(&at)?;
    }
    Ok(at)
}

pub(crate) struct Gone(pub PathBuf);

impl Drop for Gone {
    fn drop(&mut self) {
        let _ = std::fs::remove_file(&self.0);
    }
}

/// Brings database and files back to the state of the backup. The server must be started again right after.
pub fn restore(cfg: &Config, file: &Path, who: &mut Asker) -> Result<()> {
    if std::fs::metadata(file)?.len() < 4 << 30 {
        check(cfg, file, who)?; // with all the music it would take too long
    }
    let tmp = cfg.data.join("tmp"); // emptied at every start: a restore that is stopped halfway leaves nothing behind
    std::fs::create_dir_all(&tmp)?;
    let mut tar = tar::Archive::new(GzDecoder::new(open_backup(cfg, file, who)?));
    let (mut done, mut changes) = (false, None);
    for f in tar.entries().map_err(|_| said!("the_file_isnt_an_openregia_backup"))? {
        let mut f = f?;
        if !f.header().entry_type().is_file() {
            continue;
        }
        let Some(name) = inside(&f.path()?) else { return Err(other("the backup holds a file that would end up elsewhere")) };
        match name.to_str() {
            // What came after the copy: see `moments`.
            Some("changes.jsonl") => {
                let p = Gone(tmp.join("restore.jsonl"));
                std::io::copy(&mut f, &mut secret_file(&p.0)?)?;
                changes = Some(p);
            }
            Some("database.sql") => {
                let by = f.pax_extensions()?.into_iter().flatten().flatten().find(|x| x.key() == Ok(MADE_BY)).and_then(|x| x.value().ok().map(String::from));
                if let Some(v) = by.filter(|v| crate::newer(v, VERSION)) {
                    refuse!("this_backup_is_of_a_newer_version", "version" = v, "here" = VERSION); // nothing has been touched yet: the database comes first
                }
                let p = Gone(tmp.join("restore.sql"));
                only_sql(secret_file(&p.0)?, &mut f, |_| {})?;
                let out = Command::new("psql")
                    .args(["-v", "ON_ERROR_STOP=1", "--single-transaction", "-q", "-f"])
                    .arg(&p.0)
                    .envs(database(cfg)?)
                    .env("PGOPTIONS", "-c client_min_messages=warning")
                    .output()?;
                if !out.status.success() {
                    let said = String::from_utf8_lossy(&out.stderr).trim().to_string();
                    refuse!("restoring_the_database_failed_error", "error" = said);
                }
                done = true;
            }
            _ => {
                let to = room_for(&cfg.data, &name)?;
                let mut o = File::create(&to)?;
                std::io::copy(&mut f, &mut o)?;
                let when = std::time::UNIX_EPOCH + Duration::from_secs(f.header().mtime().unwrap_or(0));
                let _ = o.set_modified(when);
            }
        }
    }
    if !done {
        refuse!("the_database_is_missing");
    }
    crate::moments::apply(cfg, changes.as_ref().map(|p| &*p.0)).map_err(|e| said!("restoring_the_database_failed_error", "error" = e))?;
    // The continuous backup starts again from a new copy.
    match std::fs::remove_dir_all(cfg.data.join(CONTINUOUS)) {
        Err(e) if e.kind() != std::io::ErrorKind::NotFound => Err(e.into()),
        _ => Ok(()),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn when_the_backup_is_due() {
        let zone = jiff::tz::TimeZone::UTC;
        let at = |day: i8, h: i8, m: i8| Time::from(&jiff::civil::date(2026, 12, day).at(h, m, 0, 0).in_tz("UTC").unwrap());
        for (now, last, error, yes) in [
            (at(5, 2, 59), Some(at(4, 3, 0)), "", false),
            (at(5, 3, 0), Some(at(4, 3, 0)), "", true),
            (at(5, 3, 1), Some(at(5, 3, 0)), "", false),
            (at(5, 21, 0), Some(at(4, 3, 0)), "", true), // the server was off
            (at(5, 21, 0), None, "", true),
            (at(5, 3, 30), Some(at(5, 3, 0)), "down", false),
            (at(5, 4, 0), Some(at(5, 3, 0)), "down", true),
            (at(5, 9, 0), Some(at(5, 7, 30)), "down", false), // in the morning somebody looks at it
        ] {
            let s = Settings { backup_enabled: true, backup_time: 300, backup_last: last, backup_last_error: error.into(), ..Default::default() };
            assert_eq!(due(&s, now, &zone), yes, "{now} {last:?} {error}");
            assert!(!due(&Settings { backup_enabled: false, ..s }, now, &zone));
        }
    }

    #[test]
    fn names_and_places() {
        for (n, yes) in [("openregia-data-1.tar.gz", true), ("a.tar.gz.age", true), ("a.tar", false), ("a.age", false)] {
            assert_eq!(is_backup(n), yes, "{n}");
        }
        for (n, want) in [("./art/a.jpg", Some("art/a.jpg")), ("../x", None), ("/etc/passwd", None), ("a/../../b", None), (".", None)] {
            assert_eq!(inside(Path::new(n)).as_deref(), want.map(Path::new), "{n}");
        }
        let c = Config { database: "postgres://me:p%40ss@db/radio?sslmode=disable".into(), ..Default::default() };
        let l: HashMap<_, _> = database(&c).unwrap().into_iter().collect();
        assert_eq!((&*l["PGPASSWORD"], &*l["PGPORT"], &*l["PGDATABASE"], &*l["PGSSLMODE"]), ("p@ss", "5432", "radio", "disable"));
    }

    #[test]
    fn only_sql_reaches_the_database() {
        let long = "x".repeat(1 << 17);
        let from = format!("\\restrict abc\nSELECT 1;\n{long}\\unrestrict abc\n\\unrestrict abc\n\\! touch /tmp/x\n");
        let mut out = vec![];
        only_sql(&mut out, from.as_bytes(), |_| {}).unwrap();
        let s = String::from_utf8(out).unwrap();
        assert!(s.contains(CLEAR));
        let s = s.replace(CLEAR, "clear");
        let l: Vec<&str> = s.lines().collect();
        assert!(l[0].starts_with("\\restrict ") && l[0] != "\\restrict abc" && l[2] == "SELECT 1;", "{}", l[0]);
        // What tries to get out stays behind the lock, where psql refuses it.
        assert_eq!((l.len(), l[4]), (5, "\\! touch /tmp/x"));
        assert!(!s.lines().skip(1).any(|l| l.starts_with("\\unrestrict") || l.starts_with("\\restrict")));
    }

    #[test]
    fn an_archive_and_back() {
        let d = tempfile::tempdir().unwrap();
        let (vault, _) = Vault::open(&d.path().join("keys")).unwrap();
        let cfg = Config { data: d.path().join("data"), keys: d.path().join("keys"), ..Default::default() };
        std::fs::create_dir_all(d.path().join("art/deep")).unwrap();
        std::fs::write(d.path().join("art/deep/a.jpg"), "cover").unwrap();
        std::fs::write(d.path().join("art/.hidden"), "no").unwrap();
        for ways in [None, Some(&[][..])] {
            let to = d.path().join("b.tar.gz");
            let mut a = archive(&to, &vault, ways).unwrap();
            add_folder(&mut a, &d.path().join("art"), "art").unwrap();
            add_bytes(&mut a, b"x", "database.sql").unwrap();
            close(a).unwrap();
            check(&cfg, &to, &mut Asker::default()).unwrap();
            let mut t = tar::Archive::new(GzDecoder::new(open_backup(&cfg, &to, &mut Asker::default()).unwrap()));
            let names: Vec<_> = t.entries().unwrap().map(|e| e.unwrap().path().unwrap().display().to_string()).collect();
            assert_eq!(names, ["art/deep/a.jpg", "database.sql"]);
            // A cut one is found out, and so is something else.
            let b = std::fs::read(&to).unwrap();
            for part in [&b[..b.len() - 9], &b"hello"[..], &b""[..]] {
                std::fs::write(&to, part).unwrap();
                assert!(check(&cfg, &to, &mut Asker::default()).is_err(), "{} bytes", part.len());
            }
        }
    }
}
