//! Small programs that other people have written. Each says what it asks for, whoever installs it says yes or no, and here is what keeps it
//! inside what was granted: it speaks with the API in the name of that person, about one station, with those permissions and no others, and
//! with the servers that it has named. When none is installed, all of this is a list that is empty.

use crate::now::NowPlaying;
use crate::webhooks::TRIGGERS;
use crate::{App, Error, GLOBAL_ACTIONS, Noted, Result, STATION_ACTIONS, clip, refuse, said};
use base::Time;
use base64::Engine as _;
use base64::prelude::BASE64_STANDARD;
use data::{Extension, ExtensionAbout, ExtensionNote, ExtensionProgram, KeyLimits, Station, User};
use extension::{Fault, Host, Limits, Program};
use futures_util::future::BoxFuture;
use serde::Serialize;
use serde_json::{Map, Value, json};
use std::collections::{BTreeMap, HashMap, VecDeque};
use std::io::Read;
use std::path::Path;
use std::sync::{Arc, Mutex, OnceLock, RwLock};
use std::time::{Duration, Instant};
use tokio::runtime::Handle;
use tokio::sync::Semaphore;
use url::Url;

/// The button of its page.
pub const BUTTON: &str = "button";
/// It starts by itself at most so many times in a minute, on each station.
const OFTEN: u32 = 20;
/// Requests in one go.
const ASKS: u32 = 200;
const LINES: usize = 200;
const NOTES: usize = 64 << 10;
const PATIENCE: Duration = Duration::from_secs(20);
/// Of a program, in bytes.
pub const LARGEST: u64 = 32 << 20;

/// The API, asked from inside.
pub trait Inside: Send + Sync {
    fn ask(&self, who: User, method: String, path: String, body: Value) -> BoxFuture<'static, (u16, Value)>;
}

/// A line that an extension wrote.
#[derive(Clone, Debug, Serialize)]
pub struct ExtensionLine {
    pub at: Time,
    pub station_id: i64,
    pub text: String,
    pub error: bool,
}

#[derive(Default)]
struct Turn {
    running: bool,
    since: Option<Instant>,
    times: u32,
}

pub(crate) struct Extensions {
    on: RwLock<Arc<Vec<Arc<Extension>>>>,
    turns: Mutex<HashMap<(i64, i64), Turn>>,
    programs: Mutex<HashMap<i64, Arc<Program>>>,
    lines: Mutex<HashMap<i64, VecDeque<ExtensionLine>>>,
    /// Two work at the same time, and no more.
    places: Semaphore,
    inside: OnceLock<Box<dyn Inside>>,
}

impl Default for Extensions {
    fn default() -> Extensions {
        Extensions {
            on: Default::default(),
            turns: Default::default(),
            programs: Default::default(),
            lines: Default::default(),
            places: Semaphore::new(2),
            inside: OnceLock::new(),
        }
    }
}

/// Gives the turn back, whatever happens.
struct Busy(Arc<App>, (i64, i64));

impl Drop for Busy {
    fn drop(&mut self) {
        if let Some(t) = self.0.exts.turns.lock().unwrap().get_mut(&self.1) {
            t.running = false;
        }
    }
}

// ---------------------------------------------------------------- the package

/// Whether this is the name of a server, or "*.example.com" for all those of a domain.
fn is_host(h: &str) -> bool {
    let h = h.strip_prefix("*.").unwrap_or(h);
    h.contains('.')
        && h.parse::<std::net::IpAddr>().is_err()
        && h.split('.').all(|p| !p.is_empty() && p.bytes().all(|b| b.is_ascii_lowercase() || b.is_ascii_digit() || b == b'-'))
}

fn hosts_have(hosts: &[String], h: &str) -> bool {
    hosts.iter().any(|g| g == h || g.strip_prefix('*').is_some_and(|end| h.ends_with(end)))
}

/// Puts what it says about itself in order. The errors are for who wrote it, and say where to look.
fn checked(mut a: ExtensionAbout) -> Result<ExtensionAbout> {
    let wrong = |what: &str| Err(said!("extension_json_is_wrong", "what" = what));
    let name = |s: &str| s.len() <= 40 && !s.is_empty() && s.bytes().all(|b| b.is_ascii_lowercase() || b.is_ascii_digit() || b == b'-' || b == b'_');
    a.wants.stations = vec![];
    for (s, most) in [(&mut a.name, 80), (&mut a.version, 30), (&mut a.description, 500), (&mut a.author, 80), (&mut a.home, 300)] {
        *s = clip(s.trim(), most).into();
    }
    if !name(&a.id) {
        return wrong("id");
    }
    if a.name.is_empty() || a.version.is_empty() {
        return wrong("name, version");
    }
    if !a.home.is_empty() && !a.home.starts_with("https://") {
        return wrong("home");
    }
    if let Some(x) = a
        .wants
        .actions
        .iter()
        .find(|x| !STATION_ACTIONS.iter().any(|(k, _)| k == x))
        .or_else(|| a.wants.global.iter().find(|x| !GLOBAL_ACTIONS.iter().any(|(k, _)| k == x)))
    {
        return wrong(&format!("wants: {x}"));
    }
    if let Some(h) = a.hosts.iter().find(|h| !is_host(h)) {
        return wrong(&format!("hosts: {h}"));
    }
    if let Some(w) = a.when.iter().find(|w| *w != BUTTON && !TRIGGERS.iter().any(|(k, _)| k == w)) {
        return wrong(&format!("when: {w}"));
    }
    if a.minutes != 0 && !(1..=1440).contains(&a.minutes) || a.minutes == 0 && a.when.is_empty() {
        return wrong("when, minutes");
    }
    if let Some(f) = a.settings.iter().find(|f| !name(&f.key) || !["text", "number", "secret", "yes"].contains(&&*f.r#type)) {
        return wrong(&format!("settings: {}", f.key));
    }
    if a.settings.len() > 30 || a.hosts.len() > 30 {
        return wrong("settings, hosts");
    }
    Ok(a)
}

/// Reads a package: a zip with an extension.json and a program.wasm.
fn unpack(file: &Path) -> Result<(ExtensionAbout, Vec<u8>)> {
    let not_one = || said!("this_is_not_an_extension");
    let mut z = zip::ZipArchive::new(std::fs::File::open(file)?).map_err(|_| not_one())?;
    // Whoever makes a zip of a folder often leaves the folder in it.
    let at = z.file_names().flatten().filter(|n| n.matches('/').count() < 2).find_map(|n| n.strip_suffix("extension.json").map(str::to_string)).ok_or_else(not_one)?;
    let mut read = |name: &str, most: u64| -> Result<Vec<u8>> {
        let mut b = vec![];
        z.by_name(&format!("{at}{name}")).map_err(|_| not_one())?.take(most + 1).read_to_end(&mut b)?;
        if b.len() as u64 > most { Err(not_one()) } else { Ok(b) }
    };
    let about: Value = serde_json::from_slice(&read("extension.json", 64 << 10)?).map_err(|e| said!("extension_json_is_wrong", "what" = e.to_string()))?;
    let about = serde_json::from_value(about).map_err(|e| said!("extension_json_is_wrong", "what" = e.to_string()))?;
    let code = read("program.wasm", LARGEST)?;
    Program::new(&code).map_err(|why| said!("its_program_does_not_work_here", "why" = why))?;
    Ok((checked(about)?, code))
}

/// Whether it asks for something that nobody has granted yet.
pub fn asks_more(x: &Extension) -> bool {
    let (w, g) = (&x.about.wants, &x.granted);
    let beyond = |a: &[String], b: &[String]| a.iter().any(|k| !b.contains(k));
    beyond(&w.actions, &g.actions) || beyond(&w.global, &g.global) || beyond(&x.about.hosts, &x.hosts) || !w.reads && g.reads
}

/// What was written in its settings, with what it expects in place of what was not.
fn settings(x: &Extension) -> Map<String, Value> {
    let saved: Map<String, Value> = serde_json::from_str(&x.settings).unwrap_or_default();
    let of = |f: &data::ExtensionField| {
        let s = saved.get(&f.key).and_then(Value::as_str).filter(|s| !s.is_empty()).unwrap_or(&f.default);
        match &*f.r#type {
            "yes" => json!(s == "true"),
            "number" => s.trim().replace(',', ".").parse::<f64>().map_or(Value::Null, |n| if n.fract() == 0.0 && n.abs() < 1e15 { json!(n as i64) } else { json!(n) }),
            _ => json!(s),
        }
    };
    x.about.settings.iter().map(|f| (f.key.clone(), of(f))).collect()
}

/// The same for its page: a secret is there or is not, and that is all.
pub fn shown_settings(x: &Extension) -> BTreeMap<String, String> {
    let saved: BTreeMap<String, String> = serde_json::from_str(&x.settings).unwrap_or_default();
    let secret = |k: &str| x.about.settings.iter().any(|f| f.key == k && f.r#type == "secret");
    saved.into_iter().map(|(k, v)| if secret(&k) { (k, if v.is_empty() { v } else { "•".into() }) } else { (k, v) }).collect()
}

/// Writes them. An empty secret stays as it was.
pub fn write_settings(x: &mut Extension, new: &BTreeMap<String, String>) -> Result<()> {
    let mut all: BTreeMap<String, String> = serde_json::from_str(&x.settings).unwrap_or_default();
    all.retain(|k, _| x.about.settings.iter().any(|f| f.key == *k));
    for f in &x.about.settings {
        let Some(v) = new.get(&f.key) else { continue };
        if f.r#type == "secret" && (v.is_empty() || v == "•") {
            continue;
        }
        all.insert(f.key.clone(), clip(v.trim(), 2000).into());
    }
    x.settings = serde_json::to_string(&all)?;
    Ok(())
}

// ---------------------------------------------------------------- what it asks while it runs

struct Room {
    app: Arc<App>,
    rt: Handle,
    x: Arc<Extension>,
    station: i64,
    user: User,
    asked: u32,
    said: Vec<String>,
    notes: Option<String>,
}

impl Host for Room {
    fn answer(&mut self, ask: Value) -> Value {
        self.asked += 1;
        if self.asked > ASKS {
            return json!({"status": 429, "error": format!("no more than {ASKS} requests in one go")});
        }
        if let Some(n) = ask.get("remember") {
            let n = n.to_string();
            if n.len() > NOTES {
                return json!({"status": 413, "error": format!("no more than {NOTES} bytes to remember")});
            }
            self.notes = Some(n);
            return json!({"status": 200});
        }
        let rt = self.rt.clone();
        rt.block_on(async {
            let work = async { if ask.get("fetch").is_some() { self.fetch(&ask).await } else { self.call(&ask).await } };
            match tokio::time::timeout(PATIENCE, work).await {
                Ok(Ok(v)) => v,
                Ok(Err(e)) => json!({"status": 0, "error": e.say("en")}),
                Err(_) => json!({"status": 0, "error": "no answer in time"}),
            }
        })
    }

    fn said(&mut self, line: &str) {
        if self.said.len() < LINES {
            self.said.push(clip(line, 500).into());
        }
    }
}

impl Room {
    /// {"call": "GET /api/stations/{station}/queue", "body": …}
    async fn call(&self, a: &Value) -> Result<Value> {
        let what = a["call"].as_str().unwrap_or_default();
        let (method, path) = what.split_once(' ').ok_or_else(|| said!("invalid_address"))?;
        let path = path.trim().replace("{station}", &self.station.to_string());
        if !path.starts_with("/api/") {
            refuse!("invalid_address");
        }
        let inside = self.app.exts.inside.get().ok_or(Error::Missing)?;
        let (status, body) = inside.ask(self.user.clone(), method.to_uppercase(), path, a["body"].clone()).await;
        Ok(json!({"status": status, "body": body}))
    }

    /// {"fetch": "https://…", "method": "POST", "headers": {…}, "json": … or "body": "…"}
    async fn fetch(&self, a: &Value) -> Result<Value> {
        self.app.may_leave()?;
        let method = reqwest::Method::from_bytes(a["method"].as_str().unwrap_or("GET").to_uppercase().as_bytes()).map_err(crate::other)?;
        let first = Url::parse(a["fetch"].as_str().unwrap_or_default()).map_err(|_| said!("invalid_address"))?;
        let mut to = first.clone();
        for _ in 0..6 {
            let host = to.host_str().unwrap_or_default().to_string();
            if !matches!(to.scheme(), "https" | "http") || !hosts_have(&self.x.hosts, &host) {
                refuse!("this_extension_may_not_speak_with", "host" = host);
            }
            let mut r = self.app.http.still(method.clone(), to.as_str())?.timeout(PATIENCE);
            // Sent elsewhere, it does not bring its keys.
            if to.origin() == first.origin() {
                for (k, v) in a["headers"].as_object().into_iter().flatten().filter(|(k, _)| !k.eq_ignore_ascii_case("host")) {
                    r = r.header(k, v.as_str().map_or_else(|| v.to_string(), str::to_string));
                }
                r = match (a.get("json"), a["body"].as_str()) {
                    (Some(j), _) => r.json(j),
                    (_, Some(s)) => r.body(s.to_string()),
                    _ => r,
                };
            }
            let r = r.send().await?;
            let head = |k: &str| r.headers().get(k).and_then(|v| v.to_str().ok()).unwrap_or_default().to_string();
            let (code, kind, next) = (r.status(), head("content-type"), head("location"));
            if code.is_redirection() && !next.is_empty() && matches!(method, reqwest::Method::GET | reqwest::Method::HEAD) {
                to = to.join(&next).map_err(|_| said!("invalid_address"))?;
                continue;
            }
            let b = crate::outside::body(r, 2 << 20).await?;
            let mut out = json!({"status": code.as_u16(), "type": kind});
            match String::from_utf8(b) {
                Ok(s) => out["body"] = s.into(),
                Err(e) => out["base64"] = BASE64_STANDARD.encode(e.as_bytes()).into(),
            }
            return Ok(out);
        }
        refuse!("invalid_address")
    }
}

// ---------------------------------------------------------------- the server

impl App {
    /// Who answers to the requests that come from inside.
    pub fn set_inside(&self, i: impl Inside + 'static) {
        let _ = self.exts.inside.set(Box::new(i));
    }

    /// Reads again which ones work.
    pub async fn load_extensions(&self) -> Result<()> {
        let l: Vec<_> = self.db.all::<Extension>("WHERE is_enabled ORDER BY id", &[]).await?.into_iter().map(Arc::new).collect();
        self.exts.programs.lock().unwrap().retain(|id, _| l.iter().any(|x| x.id == *id));
        *self.exts.on.write().unwrap() = Arc::new(l);
        Ok(())
    }

    /// Installs a package, or the new version of one that is there. Nothing starts until somebody has said yes to what it asks for.
    pub async fn install_extension(&self, file: &Path, by: i64) -> Result<Extension> {
        let f = file.to_owned();
        let (about, code) = tokio::task::spawn_blocking(move || unpack(&f)).await.map_err(crate::other)??;
        let old = self.db.one::<Extension>("WHERE slug = $1", &[&about.id]).await?;
        let mut x = old.unwrap_or_else(|| Extension { slug: about.id.clone(), created_at: Time::now(), user_id: by, ..Default::default() });
        x.about = about;
        x.last_error.clear();
        x.is_enabled &= !asks_more(&x);
        let tx = self.db.begin().await?;
        tx.save(&mut x).await?;
        tx.run("DELETE FROM extension_programs WHERE id = $1", &[&x.id]).await?;
        tx.run("INSERT INTO extension_programs (id, code) VALUES ($1, $2)", &[&x.id, &code]).await?;
        tx.commit().await?;
        self.exts.programs.lock().unwrap().remove(&x.id);
        self.load_extensions().await?;
        Ok(x)
    }

    pub async fn remove_extension(&self, id: i64) -> Result<()> {
        let tx = self.db.begin().await?;
        for sql in ["DELETE FROM extension_programs WHERE id = $1", "DELETE FROM extension_notes WHERE extension_id = $1", "DELETE FROM extensions WHERE id = $1"] {
            tx.run(sql, &[&id]).await?;
        }
        tx.commit().await?;
        self.exts.lines.lock().unwrap().remove(&id);
        self.load_extensions().await
    }

    /// What it has written lately, the newest last.
    pub fn extension_lines(&self, id: i64) -> Vec<ExtensionLine> {
        self.exts.lines.lock().unwrap().get(&id).map(|l| l.iter().cloned().collect()).unwrap_or_default()
    }

    /// Starts those that wait for this.
    pub(crate) fn extend(&self, station: i64, when: &str, np: Option<&Arc<NowPlaying>>) {
        let l = self.exts.on.read().unwrap().clone();
        for x in l.iter().filter(|x| x.about.when.iter().any(|w| w == when) && (x.stations.is_empty() || x.stations.contains(&station))) {
            self.extension_soon(x.clone(), station, when, np.cloned());
        }
    }

    /// Starts, once a minute, those that go by the clock.
    pub(crate) fn extend_by_clock(&self) {
        let l = self.exts.on.read().unwrap().clone();
        let minute = Time::now().unix() / 60;
        for x in l.iter().filter(|x| x.about.minutes > 0 && minute % x.about.minutes == 0) {
            for e in self.running().into_iter().filter(|e| x.stations.is_empty() || x.stations.contains(&e.id)) {
                self.extension_soon(x.clone(), e.id, "minutes", None);
            }
        }
    }

    fn extension_soon(&self, x: Arc<Extension>, station: i64, when: &str, np: Option<Arc<NowPlaying>>) {
        {
            let mut turns = self.exts.turns.lock().unwrap();
            let t = turns.entry((x.id, station)).or_default();
            if t.since.is_none_or(|s| s.elapsed().as_secs() >= 60) {
                (t.since, t.times) = (Some(Instant::now()), 0);
            }
            t.times += 1;
            if t.times > OFTEN || t.running {
                return; // it would go round in circles, or it is still at the last one
            }
        }
        let (me, when) = (self.arc(), when.to_string());
        tokio::spawn(async move {
            if let Err(err) = me.run_extension(&x, station, &when, np).await {
                tracing::warn!(station, name = x.about.name, %err, "extension failed");
            }
        });
    }

    /// Runs one from the beginning to the end.
    pub async fn run_extension(self: &Arc<Self>, x: &Arc<Extension>, station: i64, when: &str, np: Option<Arc<NowPlaying>>) -> Result<()> {
        {
            let mut turns = self.exts.turns.lock().unwrap();
            let t = turns.entry((x.id, station)).or_default();
            if t.running {
                refuse!("it_is_already_running");
            }
            t.running = true;
        }
        let _busy = Busy(self.clone(), (x.id, station));
        let done = self.extension(x, station, when, np).await;
        let error = done.as_ref().err().map(Error::pack).unwrap_or_default();
        if let Err(e) = &done {
            self.extension_says(x.id, station, e.pack(), true);
        }
        self.db.run("UPDATE extensions SET last_run = now(), last_error = $2 WHERE id = $1", &[&x.id, &error]).await?;
        done
    }

    fn extension_says(&self, id: i64, station_id: i64, text: String, error: bool) {
        let mut all = self.exts.lines.lock().unwrap();
        let l = all.entry(id).or_default();
        if l.len() >= LINES {
            l.pop_front();
        }
        l.push_back(ExtensionLine { at: Time::now(), station_id, text, error });
    }

    async fn program(&self, id: i64) -> Result<Arc<Program>> {
        if let Some(p) = self.exts.programs.lock().unwrap().get(&id) {
            return Ok(p.clone());
        }
        let code = self.db.get::<ExtensionProgram>(id).await?.ok_or(Error::Missing)?.code;
        let p = tokio::task::spawn_blocking(move || Program::new(&code)).await.map_err(crate::other)?;
        let p = Arc::new(p.map_err(|why| said!("its_program_does_not_work_here", "why" = why))?);
        self.exts.programs.lock().unwrap().insert(id, p.clone());
        Ok(p)
    }

    async fn extension(self: &Arc<Self>, x: &Arc<Extension>, station: i64, when: &str, np: Option<Arc<NowPlaying>>) -> Result<()> {
        let _place = self.exts.places.acquire().await.map_err(crate::other)?;
        let mut user = self.user_by_id(x.user_id).await?.ok_or_else(|| said!("whoever_installed_it_is_no_longer"))?;
        user.limits = Some(Box::new(KeyLimits { stations: vec![station], ..x.granted.clone() }));
        let st = self.db.get::<Station>(station).await?.ok_or(Error::Missing)?;
        let np = match np {
            Some(np) => np,
            None => Arc::new(self.engine(station).now_playing().await),
        };
        let note = self.db.one::<ExtensionNote>("WHERE extension_id = $1 AND station_id = $2", &[&x.id, &station]).await?;
        let notes: Value = note.and_then(|n| serde_json::from_str(&n.notes).ok()).unwrap_or_default();
        let first = json!({
            "event": when,
            "time": Time::now(),
            "station": {"id": st.id, "name": st.name, "short_name": st.short_name, "timezone": st.timezone},
            "now": &*np,
            "settings": settings(x),
            "notes": notes,
            "version": crate::VERSION,
        });
        let program = self.program(x.id).await?;
        let room = Room { app: self.clone(), rt: Handle::current(), x: x.clone(), station, user, asked: 0, said: vec![], notes: None };
        // A thread of its own, which gives way to the sound.
        let (tx, rx) = tokio::sync::oneshot::channel();
        let work = move || {
            let _ = rustix::process::setpriority_process(None, 15);
            let _ = tx.send(program.run(&first, room, Limits::default()));
        };
        std::thread::Builder::new().name("extension".into()).spawn(work)?;
        let (room, done) = rx.await.map_err(crate::other)?;
        for l in room.said {
            self.extension_says(x.id, station, l, false);
        }
        if let Some(n) = room.notes {
            let sql = "INSERT INTO extension_notes (extension_id, station_id, notes) VALUES ($1, $2, $3) ON CONFLICT (extension_id, station_id) DO UPDATE SET notes = excluded.notes";
            self.db.run(sql, &[&x.id, &station, &n]).await.noted("the notes of an extension");
        }
        done.map_err(|f| match f {
            Fault::Work => said!("it_worked_too_long_and_was_stopped"),
            Fault::Memory => said!("it_asked_for_too_much_memory"),
            Fault::Time => said!("it_took_more_than_a_minute"),
            Fault::Left(n) => said!("it_ended_with_error_n", "n" = n),
            Fault::Broken(why) => said!("it_broke", "why" = why),
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn about(more: Value) -> Result<ExtensionAbout> {
        let mut v = json!({"id": "weather", "name": "Weather", "version": "1.0", "when": ["button"]});
        v.as_object_mut().unwrap().extend(more.as_object().unwrap().clone());
        checked(serde_json::from_value(v).unwrap())
    }

    #[test]
    fn what_it_says_about_itself() {
        assert!(about(json!({})).is_ok() && about(json!({"minutes": 15, "when": []})).is_ok());
        let good = about(json!({"hosts": ["api.example.com", "*.example.org"], "wants": {"actions": ["media"], "global": ["storage"], "stations": [3]}})).unwrap();
        assert!(good.wants.stations.is_empty(), "the stations are chosen by who installs it");
        for wrong in [
            json!({"id": "A b"}),
            json!({"name": " "}),
            json!({"when": []}),
            json!({"when": ["whenever"]}),
            json!({"minutes": 2000}),
            json!({"hosts": ["127.0.0.1"]}),
            json!({"hosts": ["*"]}),
            json!({"hosts": ["localhost"]}),
            json!({"wants": {"actions": ["everything"]}}),
            json!({"home": "javascript:alert(1)"}),
            json!({"settings": [{"key": "k", "type": "file"}]}),
        ] {
            assert!(about(wrong.clone()).is_err(), "{wrong}");
        }
    }

    #[test]
    fn only_where_it_may() {
        let l = ["api.example.com".to_string(), "*.example.org".into()];
        assert!(hosts_have(&l, "api.example.com") && hosts_have(&l, "a.b.example.org"));
        assert!(!hosts_have(&l, "example.com") && !hosts_have(&l, "example.org") && !hosts_have(&l, "badexample.org") && !hosts_have(&l, "api.example.com.evil.net"));
    }

    #[test]
    fn a_new_version_that_wants_more_waits_for_a_yes() {
        let mut x = Extension { about: about(json!({"wants": {"actions": ["media"]}, "hosts": ["a.example.com"]})).unwrap(), ..Default::default() };
        assert!(asks_more(&x));
        (x.granted, x.hosts) = (x.about.wants.clone(), x.about.hosts.clone());
        assert!(!asks_more(&x));
        x.about.wants.actions.push("broadcast".into());
        assert!(asks_more(&x));
        x.about = about(json!({"wants": {"reads": true}})).unwrap();
        assert!(!asks_more(&x), "less is always fine");
        (x.granted, x.hosts) = (x.about.wants.clone(), vec![]);
        x.about.wants.reads = false;
        assert!(asks_more(&x), "from reading to writing");
    }

    #[test]
    fn its_settings() {
        let fields = json!({"settings": [{"key": "city", "type": "text", "default": "Rome"}, {"key": "key", "type": "secret"}, {"key": "n", "type": "number", "default": "3"}, {"key": "loud", "type": "yes"}]});
        let mut x = Extension { about: about(fields).unwrap(), ..Default::default() };
        assert_eq!(Value::Object(settings(&x)), json!({"city": "Rome", "key": "", "n": 3, "loud": false}));
        let w = |l: &[(&str, &str)]| l.iter().map(|(k, v)| (k.to_string(), v.to_string())).collect::<BTreeMap<_, _>>();
        write_settings(&mut x, &w(&[("city", " Bari "), ("key", "abc"), ("n", "2,5"), ("loud", "true"), ("other", "x")])).unwrap();
        assert_eq!(Value::Object(settings(&x)), json!({"city": "Bari", "key": "abc", "n": 2.5, "loud": true}));
        assert_eq!(shown_settings(&x)["key"], "•");
        write_settings(&mut x, &w(&[("key", "•")])).unwrap();
        write_settings(&mut x, &w(&[("key", "")])).unwrap();
        assert_eq!(settings(&x)["key"], "abc");
    }
}
