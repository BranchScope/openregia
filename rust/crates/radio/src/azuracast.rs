//! Moving from AzuraCast. Its backup is an archive with a dump of the database and, unless one leaves it out, the music. Stations,
//! playlists, schedule, DJs and qualities come over; what was here stays as it is.

use crate::{App, Error, Noted, Result, clean, credit, hash_password, other, refuse, said, slug, song_id, token};
use base::note;
use data::{Branding, BroadcastConfig, HlsStream, Media, Mount, Playlist, PlaylistFolder, ScheduleItem, Station, Streamer, Time, User, kind};
use regex::Regex;
use serde::Serialize;
use serde_json::Value;
use std::collections::HashMap;
use std::io::{self, BufRead, BufReader, ErrorKind, Read, Write};
use std::path::{Path, PathBuf};
use std::sync::LazyLock;
use std::time::{Duration, SystemTime};
use tokio::io::AsyncRead;
use tokio_util::io::SyncIoBridge;

/// A move under way, or the last one.
#[derive(Clone, Default, Serialize)]
pub struct Move {
    pub running: bool,
    /// files, music, stations
    pub step: &'static str,
    /// Taken out of the backup so far.
    pub files: i64,
    pub bytes: i64,
    pub error: String,
    pub stations: Vec<Moved>,
}

#[derive(Clone, Default, Serialize)]
pub struct Moved {
    pub id: i64,
    pub name: String,
    pub tracks: i64,
    /// Known to AzuraCast, but not in the backup.
    pub missing: i64,
    pub playlists: i64,
    pub slots: i64,
    pub djs: i64,
    pub mounts: i64,
    pub notes: Vec<String>,
}

fn not_azura() -> Error {
    said!("this_is_not_an_azuracast_backup")
}

fn broken(e: io::Error) -> Error {
    tracing::warn!(err = %e, "backup of AzuraCast");
    if e.kind() == ErrorKind::StorageFull { said!("the_disk_is_full") } else { said!("the_backup_is_damaged_or_incomplete") }
}

/// A folder that goes away with this.
struct Folder(PathBuf);

impl Drop for Folder {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.0);
    }
}

// ---------------------------------------------------------------- the archive

/// Told how large each file that was taken out is.
type Told<'a> = &'a dyn Fn(u64);

/// Takes out of a backup the dump and the files of the stations. All three formats of AzuraCast are fine.
fn unpack(r: impl Read, dir: &Path, told: Told<'_>) -> Result<()> {
    let mut b = BufReader::with_capacity(1 << 20, r);
    // What has arrived so far can be shorter than what tells the format.
    let mut head = vec![0; 262];
    let mut n = 0;
    while n < head.len() {
        match b.read(&mut head[n..]).map_err(broken)? {
            0 => break,
            more => n += more,
        }
    }
    head.truncate(n);
    let start = head.clone();
    let mut b = io::Cursor::new(head).chain(b);
    if start.starts_with(b"PK") {
        // The list of the files is at the end: it must be here in full.
        let mut f = std::fs::File::options().read(true).write(true).create(true).truncate(true).open(dir.join("backup.zip"))?;
        io::copy(&mut b, &mut f).map_err(broken)?;
        let mut z = zip::ZipArchive::new(f).map_err(|_| not_azura())?;
        for i in 0..z.len() {
            let e = z.by_index(i).map_err(|e| broken(io::Error::other(e)))?;
            if !e.is_file() {
                continue;
            }
            let when = e.last_modified().and_then(|t| {
                let (h, m, s) = (t.hour() as i8, t.minute() as i8, t.second() as i8);
                let d = jiff::civil::DateTime::new(t.year() as i16, t.month() as i8, t.day() as i8, h, m, s, 0).ok()?;
                let at = d.in_tz("UTC").ok()?.timestamp().as_second();
                Some(SystemTime::UNIX_EPOCH + Duration::from_secs(u64::try_from(at).ok()?))
            });
            let name = e.name().map_err(|e| broken(io::Error::other(e)))?.into_owned();
            keep(dir, &name, when, e, told).map_err(broken)?;
        }
        let _ = std::fs::remove_file(dir.join("backup.zip"));
        return Ok(());
    }
    if start.starts_with(&[0x1f, 0x8b]) {
        untar(flate2::read::MultiGzDecoder::new(b), dir, told)
    } else if start.starts_with(&[0x28, 0xb5, 0x2f, 0xfd]) {
        untar(zstd::Decoder::new(b).map_err(|_| not_azura())?, dir, told)
    } else if start.len() == 262 && &start[257..] == b"ustar" {
        untar(b, dir, told)
    } else {
        Err(not_azura())
    }
}

fn untar(r: impl Read, dir: &Path, told: Told<'_>) -> Result<()> {
    let mut t = tar::Archive::new(r);
    let mut each = || {
        for e in t.entries()? {
            let e = e?;
            if !e.header().entry_type().is_file() {
                continue;
            }
            let when = e.header().mtime().ok().and_then(|t| SystemTime::UNIX_EPOCH.checked_add(Duration::from_secs(t)));
            let name = String::from_utf8_lossy(&e.path_bytes()).into_owned();
            keep(dir, &name, when, e, told)?;
        }
        Ok(())
    };
    each().map_err(broken)
}

/// Writes one file of the archive, if it is of any use. Names come from outside: they must stay inside the folder.
fn keep(dir: &Path, name: &str, when: Option<SystemTime>, mut r: impl Read, told: Told<'_>) -> io::Result<()> {
    let name = store::clean(name);
    let base = name.rsplit('/').next().unwrap_or_default();
    let to = if base == "db.sql" && !name.contains("/stations/") {
        dir.join("db.sql")
    } else if name.is_empty() || name.starts_with("var/azuracast/storage/") || name.contains("/recordings/") || name.contains("/podcasts/") {
        return Ok(());
    } else {
        dir.join("files").join(&name)
    };
    std::fs::create_dir_all(to.parent().unwrap_or(dir))?;
    let mut f = std::fs::File::create(&to)?;
    let n = io::copy(&mut r, &mut f)?;
    f.flush()?;
    // A file just written waits for the next round of the scan: this one is complete.
    let old = SystemTime::now() - Duration::from_secs(3600);
    let since_1980 = SystemTime::UNIX_EPOCH + Duration::from_secs(10 * 365 * 86400);
    let _ = f.set_modified(when.filter(|w| *w < old && *w > since_1980).unwrap_or(old));
    told(n);
    Ok(())
}

// ---------------------------------------------------------------- the dump

/// Only the columns that are not NULL.
#[derive(Clone, Default, Debug)]
struct Row(HashMap<String, String>);

type Dump = HashMap<String, Vec<Row>>;

impl Row {
    fn text(&self, k: &str) -> &str {
        self.0.get(k).map_or("", |s| s)
    }
    fn own(&self, k: &str) -> String {
        self.text(k).into()
    }
    fn float(&self, k: &str) -> f64 {
        self.text(k).parse().unwrap_or(0.0)
    }
    fn num(&self, k: &str) -> i64 {
        self.float(k) as i64
    }
    fn yes(&self, k: &str) -> bool {
        self.num(k) != 0
    }
}

/// The tables of AzuraCast that matter here. The history of years of tracks and listeners is skipped without reading it.
const TABLES: [&str; 10] = [
    "station",
    "storage_location",
    "station_media",
    "station_playlists",
    "station_playlist_media",
    "station_playlist_folders",
    "station_schedules",
    "station_streamers",
    "station_mounts",
    "station_hls_streams",
];

fn until<'a>(s: &'a str, end: char) -> &'a str {
    s.split(end).next().unwrap_or_default()
}

/// Reads on until after one of these, or to the end. What was read is kept up to a size.
fn read_to(r: &mut impl BufRead, ends: &[u8], most: usize) -> io::Result<(Vec<u8>, Option<u8>)> {
    let mut out = vec![];
    loop {
        let b = r.fill_buf()?;
        if b.is_empty() {
            return Ok((out, None));
        }
        let at = b.iter().position(|c| ends.contains(c));
        let part = &b[..at.unwrap_or(b.len())];
        out.extend_from_slice(&part[..part.len().min(most.saturating_sub(out.len()))]);
        let (n, end) = (part.len() + at.is_some() as usize, at.map(|at| b[at]));
        r.consume(n);
        if end.is_some() {
            return Ok((out, end));
        }
    }
}

/// Understands what mariadb-dump writes: CREATE TABLE with the names of the columns, then INSERT with the rows.
fn read_dump(r: impl Read) -> Result<Dump> {
    let mut r = BufReader::with_capacity(1 << 20, r);
    let (mut out, mut cols) = (Dump::new(), HashMap::<String, Vec<String>>::new());
    let mut table = String::new();
    loop {
        // An INSERT can be a single line of many megabytes: up to the first parenthesis there is all that matters of it.
        let (line, end) = read_to(&mut r, b"\n(", 4096).map_err(broken)?;
        if line.is_empty() && end.is_none() {
            break;
        }
        let mut s = String::from_utf8_lossy(&line).into_owned();
        if let Some(rest) = s.strip_prefix("INSERT INTO `") {
            let name = until(rest, '`').to_string();
            let mut names = cols.get(&name).cloned().unwrap_or_default();
            let mut open = end == Some(b'(');
            if !s.contains("VALUES") && open {
                let (list, _) = read_to(&mut r, b")", 1 << 16).map_err(broken)?;
                names = String::from_utf8_lossy(&list).split('`').skip(1).step_by(2).map(Into::into).collect();
                open = false;
            }
            if TABLES.contains(&&*name) {
                let rows = read_rows(&mut r, &names, open).map_err(broken)?;
                out.entry(name).or_default().extend(rows);
                continue;
            }
        }
        if end == Some(b'(') {
            let (rest, _) = read_to(&mut r, b"\n", 0).map_err(broken)?;
            drop(rest);
            s.push('(');
        }
        if let Some(rest) = s.strip_prefix("CREATE TABLE `") {
            table = until(rest, '`').into();
            cols.insert(table.clone(), vec![]);
        } else if let Some(rest) = s.strip_prefix("  `") {
            if let Some(l) = cols.get_mut(&table) {
                l.push(until(rest, '`').into());
            }
        } else if s.starts_with(')') {
            table.clear();
        }
    }
    if out.get("station").is_none_or(|l| l.is_empty()) {
        return Err(not_azura());
    }
    Ok(out)
}

/// Reads `(1,'text',NULL),(…);` up to the semicolon. `open` when the first parenthesis was read already.
fn read_rows(r: &mut impl BufRead, cols: &[String], open: bool) -> io::Result<Vec<Row>> {
    let mut out = vec![];
    let (mut row, mut v, mut n) = (Row::default(), Vec::<u8>::new(), 0);
    let (mut text, mut inside) = (false, open);
    let next = |r: &mut dyn BufRead| -> io::Result<u8> {
        let c = *r.fill_buf()?.first().ok_or(ErrorKind::UnexpectedEof)?;
        r.consume(1);
        Ok(c)
    };
    loop {
        let c = next(r)?;
        match c {
            b'(' if !inside => (inside, row, n) = (true, Row::default(), 0),
            b';' if !inside => return Ok(out),
            _ if !inside => {}
            b'\'' => {
                text = true;
                loop {
                    match next(r)? {
                        b'\\' => v.push(match next(r)? {
                            b'n' => b'\n',
                            b'r' => b'\r',
                            b't' => b'\t',
                            b'0' => 0,
                            b'Z' => 26,
                            b'b' => 8,
                            c => c,
                        }),
                        b'\'' if r.fill_buf()?.first() == Some(&b'\'') => {
                            r.consume(1);
                            v.push(b'\'');
                        }
                        b'\'' => break,
                        c => v.push(c),
                    }
                }
            }
            b',' | b')' => {
                if let Some(name) = cols.get(n)
                    && (text || v != b"NULL")
                {
                    row.0.insert(name.clone(), clean(&String::from_utf8_lossy(&v)));
                }
                (n, text) = (n + 1, false);
                v.clear();
                if c == b')' {
                    out.push(std::mem::take(&mut row));
                    inside = false;
                }
            }
            b' ' | b'\n' | b'\r' => {}
            c => v.push(c),
        }
    }
}

/// The number written in a value, or in a text such as "-2 dB".
fn number(v: &Value) -> Option<f64> {
    v.as_f64().or_else(|| v.as_str()?.trim().trim_end_matches(" dB").parse().ok())
}

/// Turns the password of a DJ as PHP keeps it (`$argon2id$v=19$m=65536,t=4,p=1$salt$hash`) into ours: the recipe is the same, so nobody has
/// to change it. None when it was made in another way.
fn foreign_hash(h: &str) -> Option<String> {
    let f: Vec<&str> = h.split('$').collect();
    let ["", "argon2id", "v=19", how, salt, hash] = f[..] else { return None };
    let v: HashMap<&str, u32> = how.split(',').filter_map(|x| x.split_once('=')).filter_map(|(k, n)| Some((k, n.parse().ok()?))).collect();
    let (m, t, p) = (*v.get("m")?, *v.get("t")?, *v.get("p")?);
    let fine = (8..=256 << 10).contains(&m) && (1..=20).contains(&t) && (1..=16).contains(&p) && salt.len() >= 8 && hash.len() >= 16;
    fine.then(|| format!("argon2id${t}${m}${p}${salt}${hash}"))
}

fn or(a: &str, b: &str) -> String {
    if a.is_empty() { b } else { a }.into()
}

/// What a stream can be called: it ends up in addresses.
static MOUNT_NAME: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"^[A-Za-z0-9][A-Za-z0-9._-]{0,60}$").unwrap());

const COLORS: [&str; 8] = ["#2f6f73", "#b4552d", "#5b6abf", "#8a5a9e", "#3f7d4e", "#b0842a", "#a8445c", "#4a7796"];

// ---------------------------------------------------------------- putting everything in its place

/// One station that comes over.
struct Mover<'a> {
    app: &'a App,
    db: &'a Dump,
    /// Where the archive was unpacked.
    dir: &'a Path,
    st: Station,
    done: Moved,
}

impl App {
    pub fn azura_move(&self) -> Move {
        self.mover.lock().unwrap().clone()
    }

    fn moved(&self, change: impl FnOnce(&mut Move)) {
        change(&mut self.mover.lock().unwrap());
    }

    /// Reads a backup as it arrives. When it returns without errors, the rest goes on by itself: see `azura_move`.
    pub async fn move_from_azuracast(&self, from: impl AsyncRead + Send + 'static, by: Option<User>) -> Result<()> {
        {
            let mut m = self.mover.lock().unwrap();
            if m.running {
                refuse!("a_move_is_already_under_way");
            }
            *m = Move { running: true, step: "files", ..Default::default() };
        }
        let (me, dir) = (self.arc(), Folder(self.tmp("-azuracast")));
        let work = move || {
            std::fs::create_dir_all(&dir.0)?;
            let told = |n: u64| me.moved(|m| (m.files, m.bytes) = (m.files + 1, m.bytes + n as i64));
            unpack(SyncIoBridge::new(Box::pin(from)), &dir.0, &told)?;
            let db = read_dump(std::fs::File::open(dir.0.join("db.sql")).map_err(|_| not_azura())?)?;
            Ok::<_, Error>((dir, db))
        };
        let over = |me: &App, r: Option<&Error>| me.moved(|m| (m.running, m.error) = (false, r.map(Error::pack).unwrap_or_default()));
        let (dir, db) = match tokio::task::spawn_blocking(work).await.map_err(other).flatten() {
            Ok(x) => x,
            Err(e) => {
                over(self, Some(&e));
                return Err(e);
            }
        };
        let me = self.arc();
        tokio::spawn(async move {
            let r = me.settle(&db, &dir.0, by.as_ref()).await;
            if let Err(e) = &r {
                tracing::error!(err = %e, "moving from AzuraCast");
            }
            over(&me, r.as_ref().err());
        });
        Ok(())
    }

    async fn settle(&self, db: &Dump, dir: &Path, by: Option<&User>) -> Result<()> {
        let mut stores = HashMap::new(); // two stations may share the music there: they do here too
        for s in &db["station"] {
            self.move_station(db, s, dir, &mut stores, by).await?;
        }
        Ok(())
    }

    async fn move_station(&self, db: &Dump, s: &Row, dir: &Path, stores: &mut HashMap<i64, i64>, by: Option<&User>) -> Result<()> {
        let there = s.num("media_storage_location_id");
        let name = or(s.text("name"), "AzuraCast");
        let mut st = Station {
            name: name.clone(),
            description: s.own("description"),
            genre: s.own("genre"),
            url: s.own("url"),
            timezone: s.own("timezone"),
            is_enabled: true,
            enable_public_page: s.yes("enable_public_page"),
            enable_requests: s.yes("enable_requests"),
            request_delay: s.num("request_delay"),
            request_threshold: s.num("request_threshold"),
            enable_streamers: s.yes("enable_streamers"),
            enable_hls: s.yes("enable_hls"),
            enable_on_demand: s.yes("enable_on_demand"),
            enable_on_demand_download: s.yes("enable_on_demand_download"),
            history_items: s.num("api_history_items").min(50),
            disconnect_ban: s.num("disconnect_deactivate_streamer").max(60),
            broadcast: BroadcastConfig::standard(),
            branding: Branding { accent: "#e4572e".into(), ..Default::default() },
            media_storage_id: stores.get(&there).copied().unwrap_or_default(),
            ..Default::default()
        };
        st.broadcast.live_message = self.t("live", &[]);
        let mut done = Moved { name, ..Default::default() };
        let conf: Value = serde_json::from_str(s.text("backend_config")).unwrap_or_default();
        if let Some(v) = conf["crossfade"].as_f64().filter(|v| (0.0..=15.0).contains(v)) {
            st.broadcast.crossfade_seconds = v;
        }
        if let Some(v) = conf["duplicate_prevention_time_range"].as_f64().filter(|v| *v >= 0.0) {
            st.broadcast.duplicate_window = v as i64;
        }
        if let Some(v) = conf["record_streams"].as_bool() {
            st.broadcast.record_streams = v;
        }
        let mut code = conf.as_object().into_iter().flatten().filter(|(k, _)| k.starts_with("custom_config"));
        if code.any(|(_, v)| v.as_str().is_some_and(|t| !t.trim().is_empty())) {
            done.notes.push(note("your_liquidsoap_code_was_not_moved", &[]));
        }
        let base = [slug(s.text("short_name")), slug(&st.name), "radio".into()].into_iter().find(|s| !s.is_empty()).unwrap_or_default();
        for i in 1.. {
            st.short_name = if i > 1 { format!("{base}-{i}") } else { base.clone() };
            if self.db.count::<Station>("WHERE short_name = $1", &[&st.short_name]).await? == 0 {
                break;
            }
        }
        self.create_station(&mut st).await?;
        self.audit(by, "create", "station", &st.id.to_string(), &st.name, st.id, Default::default()).await;
        done.id = st.id;
        self.db.run("DELETE FROM playlists WHERE station_id = $1", &[&st.id]).await?; // its own come in a moment
        let mut m = Mover { app: self, db, dir, st, done };
        self.moved(|m| m.step = "music");
        let media = m.music(there, stores).await?;
        self.moved(|m| m.step = "stations");
        m.playlists(s, &media).await?;
        m.djs(s).await?;
        m.streams(s).await?;
        self.engine(m.st.id).reload().await?;
        self.moved(|x| x.stations.push(m.done));
        Ok(())
    }

    /// An address of AzuraCast, if it is one that could be written here too.
    async fn moved_address(&self, s: &str) -> String {
        let s = s.trim();
        let web = url::Url::parse(s).is_ok_and(|u| matches!(u.scheme(), "http" | "https"));
        if web && self.check_address(s).await.is_ok() { s.into() } else { String::new() }
    }
}

impl<'a> Mover<'a> {
    fn table(&self, name: &str) -> &'a [Row] {
        self.db.get(name).map_or(&[], |l| l)
    }

    fn of<'b>(&self, name: &str, s: &'b Row) -> impl Iterator<Item = &'b Row> + use<'a, 'b>
    where
        'a: 'b,
    {
        let rows: &'a [Row] = self.table(name);
        rows.iter().filter(|r| r.text("station_id") == s.text("id"))
    }

    /// Brings the files, and returns the tracks by the number they had there.
    async fn music(&mut self, there: i64, stores: &mut HashMap<i64, i64>) -> Result<HashMap<i64, i64>> {
        let (app, store) = (self.app, self.st.media_storage_id);
        if let std::collections::hash_map::Entry::Vacant(e) = stores.entry(there) {
            e.insert(store);
            let place = self.table("storage_location").iter().find(|l| l.num("id") == there).map(|l| l.text("path")).unwrap_or_default();
            let from = self.dir.join("files").join(store::clean(place));
            let d = app.driver(store).await?;
            // Covers and other files that AzuraCast makes by itself begin with a dot: this leaves them out.
            for f in store::Driver::walk(&store::Local::new(&from)).await.unwrap_or_default().into_iter().filter(|f| !f.dir) {
                d.put(&f.path, &from.join(&f.path)).await.map_err(|e| broken(io::Error::other(e.to_string())))?;
            }
            // The scan of a new station may be going on: it began before these files were there.
            while let Err(e) = app.sync_storage(store, true).await {
                match e {
                    Error::Said(m) if m.id == "a_scan_is_already_running" => tokio::time::sleep(Duration::from_secs(1)).await,
                    e => return Err(e),
                }
            }
        }
        let list = app.db.all::<Media>("WHERE storage_id = $1", &[&store]).await?;
        let mut by_path: HashMap<String, Media> = list.into_iter().map(|m| (m.path.clone(), m)).collect();
        let mut out = HashMap::new();
        for r in self.table("station_media").iter().filter(|r| r.num("storage_location_id") == there) {
            let Some(m) = by_path.get_mut(r.text("path").trim_start_matches('/')) else {
                self.done.missing += 1;
                continue;
            };
            out.insert(r.num("id"), m.id);
            let old = m.clone();
            for (k, to) in
                [("title", &mut m.title), ("artist", &mut m.artist), ("album", &mut m.album), ("genre", &mut m.genre), ("isrc", &mut m.isrc), ("lyrics", &mut m.lyrics)]
            {
                if !r.text(k).is_empty() {
                    *to = r.own(k);
                }
            }
            credit(&old, m);
            m.song_id = song_id(&m.artist, &m.title);
            let x: Value = serde_json::from_str(r.text("extra_metadata")).unwrap_or_default();
            for (k, to) in [
                ("amplify", &mut m.amplify),
                ("cue_in", &mut m.cue_in),
                ("cue_out", &mut m.cue_out),
                ("fade_in", &mut m.fade_in),
                ("fade_out", &mut m.fade_out),
                ("cross_start_next", &mut m.start_next),
            ] {
                let v = if x[k].is_null() { &x[format!("liq_{k}")] } else { &x[k] };
                *to = number(v).or(*to);
            }
            let cols = ["title", "artist", "artists", "album", "genre", "isrc", "lyrics", "song_id", "amplify", "cue_in", "cue_out", "fade_in", "fade_out", "start_next"];
            app.db.update(m, &cols).await.noted("a track of AzuraCast");
        }
        self.done.tracks = out.len() as i64;
        Ok(out)
    }

    async fn slots(&mut self, col: &str, id: &str, playlist: Option<i64>, dj: Option<i64>) -> Result<()> {
        for x in self.table("station_schedules").iter().filter(|x| x.text(col) == id) {
            let mut it = ScheduleItem {
                playlist_id: playlist,
                streamer_id: dj,
                start_time: x.num("start_time"),
                end_time: x.num("end_time"),
                start_date: x.own("start_date"),
                end_date: x.own("end_date"),
                loop_once: x.yes("loop_once"),
                days: x.text("days").split(',').filter_map(|d| d.trim().parse().ok()).filter(|d| (1..=7).contains(d)).collect(),
                ..Default::default()
            };
            self.app.db.insert(&mut it).await?;
            self.done.slots += 1;
        }
        Ok(())
    }

    async fn playlists(&mut self, s: &Row, media: &HashMap<i64, i64>) -> Result<()> {
        let (app, st, mut groups) = (self.app, self.st.id, 0i64);
        for (i, r) in self.of("station_playlists", s).enumerate() {
            let mut p = Playlist {
                station_id: st,
                name: r.own("name"),
                description: r.own("description"),
                color: COLORS[i % COLORS.len()].into(),
                is_enabled: r.yes("is_enabled"),
                r#type: match r.text("type") {
                    "once_per_x_songs" => kind::PER_SONGS,
                    "once_per_x_minutes" => kind::PER_MINUTES,
                    "once_per_hour" => kind::PER_HOUR,
                    "custom" => kind::ADVANCED,
                    _ => kind::DEFAULT,
                }
                .into(),
                source: kind::SONGS.into(),
                order: match &*or(r.text("playback_order"), r.text("order")) {
                    "random" => kind::RANDOM,
                    "sequential" => kind::SEQUENTIAL,
                    _ => kind::SHUFFLE,
                }
                .into(),
                weight: r.num("weight").clamp(1, 25),
                per_songs: r.num("play_per_songs"),
                per_minutes: r.num("play_per_minutes"),
                per_hour_minute: r.num("play_per_hour_minute"),
                is_jingle: r.yes("is_jingle"),
                avoid_duplicates: r.yes("avoid_duplicates"),
                interrupt: r.text("backend_options").contains("interrupt"),
                in_requests: r.yes("include_in_requests"),
                in_on_demand: r.yes("include_in_on_demand"),
                created_at: Time::now(),
                ..Default::default()
            };
            match r.text("source") {
                "songs" | "" => {}
                "remote_url" => {
                    p.source = kind::REMOTE.into();
                    p.remote_url = app.moved_address(r.text("remote_url")).await;
                    p.remote_type = if r.text("remote_type") == "playlist" { "playlist" } else { "stream" }.into();
                    p.remote_buffer = r.float("remote_timeout").clamp(1.0, 60.0);
                    p.is_enabled &= !p.remote_url.is_empty();
                }
                _ => {
                    // Groups of playlists work in another way here.
                    p.is_enabled = false;
                    groups += 1;
                }
            }
            if let Err(e) = app.db.insert(&mut p).await {
                tracing::warn!(playlist = p.name, err = %e, "moving from AzuraCast");
                continue;
            }
            self.done.playlists += 1;
            self.slots("playlist_id", r.text("id"), Some(p.id), None).await?;
            let of_it = |x: &&&Row| x.text("playlist_id") == r.text("id");
            let mut inside: Vec<&Row> = self.table("station_playlist_media").iter().collect::<Vec<_>>().iter().filter(of_it).copied().collect();
            inside.sort_by_key(|x| x.num("weight"));
            for folder in [false, true] {
                let ids: Vec<i64> = inside.iter().filter(|x| !x.text("folder_id").is_empty() == folder).filter_map(|x| media.get(&x.num("media_id")).copied()).collect();
                app.add_to_playlist(p.id, &ids, folder).await?;
            }
            for f in self.table("station_playlist_folders").iter().filter(|f| f.text("playlist_id") == r.text("id")) {
                let mut f = PlaylistFolder { playlist_id: p.id, path: store::clean(f.text("path")), ..Default::default() };
                app.db.insert(&mut f).await?;
                app.sync_folder(self.st.media_storage_id, p.id, &f.path).await?;
            }
        }
        if groups > 0 {
            self.done.notes.push(note("groups_of_playlists_are_off_n", &[("n", &groups)]));
        }
        Ok(())
    }

    async fn djs(&mut self, s: &Row) -> Result<()> {
        let mut lost = 0i64;
        for d in self.of("station_streamers", s) {
            let mut x = Streamer {
                station_id: self.st.id,
                username: d.own("streamer_username"),
                display_name: d.own("display_name"),
                comments: d.own("comments"),
                is_active: d.yes("is_active"),
                enforce_schedule: d.yes("enforce_schedule"),
                password_hash: match foreign_hash(d.text("streamer_password")) {
                    Some(h) => h,
                    None => {
                        lost += 1;
                        hash_password(&token(18)).await
                    }
                },
                ..Default::default()
            };
            if self.app.db.insert(&mut x).await.noted("a DJ of AzuraCast").is_some() {
                self.done.djs += 1;
                self.slots("streamer_id", d.text("id"), None, Some(x.id)).await?;
            }
        }
        if lost > 0 {
            self.done.notes.push(note("djs_who_need_a_new_password_n", &[("n", &lost)]));
        }
        Ok(())
    }

    async fn streams(&mut self, s: &Row) -> Result<()> {
        let (app, id) = (self.app, self.st.id);
        let mut mounts = vec![];
        for m in self.of("station_mounts", s) {
            let (form, name) = (m.text("autodj_format"), m.text("name").trim_matches('/'));
            if !["mp3", "ogg", "aac", "opus", "flac"].contains(&form) || !MOUNT_NAME.is_match(name) || !m.yes("enable_autodj") {
                continue;
            }
            mounts.push(Mount {
                station_id: id,
                name: name.into(),
                display_name: m.own("display_name"),
                is_default: m.yes("is_default"),
                is_visible: m.yes("is_visible_on_public_pages"),
                format: form.into(),
                bitrate: m.num("autodj_bitrate").clamp(32, 320),
                relay_url: app.moved_address(m.text("relay_url")).await,
                custom_url: app.moved_address(m.text("custom_listen_url")).await,
                max_listener_hours: m.num("max_listener_duration") / 3600,
                ..Default::default()
            });
        }
        let hls = self.of("station_hls_streams", s).filter_map(|h| {
            let name = slug(h.text("name")).replace('-', "_");
            let good = h.num("bitrate") > 0 && !name.is_empty() && name != "live";
            good.then(|| HlsStream { station_id: id, name, format: "aac".into(), bitrate: h.num("bitrate").clamp(24, 320), ..Default::default() })
        });
        let mut hls: Vec<HlsStream> = hls.collect();
        // The addresses that people already have in their players.
        let tx = app.db.begin().await?;
        if !mounts.is_empty() {
            tx.run("DELETE FROM mounts WHERE station_id = $1", &[&id]).await?;
            for m in &mut mounts {
                tx.insert(m).await?;
            }
        }
        if !hls.is_empty() {
            tx.run("DELETE FROM hls_streams WHERE station_id = $1", &[&id]).await?;
            for h in &mut hls {
                tx.insert(h).await?;
            }
        }
        if tx.commit().await.noted("the streams of AzuraCast").is_some() {
            self.done.mounts = mounts.len() as i64;
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_dump() {
        let long = "(1,'INSERT INTO `station` VALUES (9)'),".repeat(90000);
        let sql = format!(
            "-- dump\nDROP TABLE IF EXISTS `listener`;\nCREATE TABLE `listener` (\n  `id` int(11) NOT NULL,\n  `ip` text\n) ENGINE=InnoDB;\nINSERT INTO `listener` VALUES {long}(2,'x');\n\
             CREATE TABLE `station` (\n  `id` int(11) NOT NULL,\n  `name` varchar(100),\n  `url` varchar(9),\n  PRIMARY KEY (`id`)\n) ENGINE=InnoDB;\nINSERT INTO `station` VALUES\n(1,'It\\'s; \"my\" (radio)\\n☕',NULL),\n(2,'a''b\\\\','NULL');\nUNLOCK TABLES;\n\
             CREATE TABLE `station_mounts` (\n  `id` int(11),\n  `name` text\n);\nINSERT INTO `station_mounts` (`name`, `id`) VALUES ('/x.mp3',7);\nINSERT INTO `station_mounts` VALUES (8,'');\n"
        );
        let d = read_dump(sql.as_bytes()).unwrap();
        let s = &d["station"];
        assert_eq!((s.len(), s[0].text("name"), s[1].text("name"), s[1].text("url")), (2, "It's; \"my\" (radio)\n☕", "a'b\\", "NULL"));
        assert!(!s[0].0.contains_key("url") && !d.contains_key("listener"), "NULL is not a text");
        let m = &d["station_mounts"];
        assert_eq!((m.len(), m[0].text("name"), m[0].num("id"), m[1].num("id")), (2, "/x.mp3", 7, 8));
        for bad in ["", "hello", "CREATE TABLE `station` (\n  `id` int\n);\nINSERT INTO `station` VALUES (1,'cut"] {
            assert!(read_dump(bad.as_bytes()).is_err(), "{bad}");
        }
    }

    #[tokio::test]
    async fn the_password_of_a_dj() {
        let ours = hash_password("secret-dj").await;
        let f: Vec<&str> = ours.split('$').collect();
        let php = format!("$argon2id$v=19$m={},t={},p={}${}${}", f[2], f[1], f[3], f[4], f[5]);
        let h = foreign_hash(&php).unwrap();
        assert!(crate::check_password(&h, "secret-dj").await && !crate::check_password(&h, "other").await);
        for h in ["", "$2y$10$abcdefghijklmnopqrstuv", "$argon2id$v=19$m=99999999,t=4,p=1$c2FsdHNhbHQ$aGFzaGhhc2hoYXNoaGFzaA"] {
            assert_eq!(foreign_hash(h), None);
        }
    }

    #[test]
    fn it_stays_inside() {
        let d = tempfile::tempdir().unwrap();
        let dir = d.path().join("in");
        for n in [
            "../../evil.mp3",
            "/var/azuracast/stations/a/media/../../../../../../etc/x.mp3",
            r"..\..\evil2.mp3",
            "var/azuracast/stations/a/media/ok.mp3",
            "var/azuracast/stations/a/recordings/no.mp3",
            "tmp/x/db.sql",
        ] {
            keep(&dir, n, None, &b"x"[..], &|_| {}).unwrap();
        }
        assert_eq!(std::fs::read_dir(d.path()).unwrap().count(), 1, "written outside");
        for f in ["db.sql", "files/evil.mp3", "files/evil2.mp3", "files/etc/x.mp3", "files/var/azuracast/stations/a/media/ok.mp3"] {
            assert!(dir.join(f).is_file(), "{f}");
        }
        assert!(!dir.join("files/var/azuracast/stations/a/recordings").exists());
    }
}
