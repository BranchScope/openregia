//! A second OpenRegia server can stand by: it copies everything from the main one, watches it, and goes on air when the main one stops
//! answering. The main server knows only the hash of the pairing key and the address of the other one. The standby server keeps its own
//! settings in a file, because its database is replaced by the one of the main server at every copy.

use crate::backpack::{Bag, is_bag};
use crate::together::{Share, There};
use crate::transfer::{Passing, gone};
use crate::{App, Error, Noted, Result, VERSION, hash_token, refuse, said, token};
use async_trait::async_trait;
use data::{STORE_BACKUP, StorageLocation, Time};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use std::net::{IpAddr, SocketAddr};
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex};
use std::time::Duration;
use store::{Drive, Driver, Fail, Info, Reader, clean};
use tokio::io::AsyncWriteExt;
use tokio::task::AbortHandle;
use tokio::time::{Instant, sleep, timeout};
use url::Url;

// ---------------------------------------------------------------- on the main server

/// What the main server knows about its standby server.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct Peer {
    #[serde(skip_serializing_if = "String::is_empty")]
    pub key_hash: String,
    /// Where browsers and players find it.
    pub address: String,
    pub version: String,
    pub seen: Option<Time>,
    pub copied: Option<Time>,
    pub share: Share,
}

const ROW: &str = "standby";

impl App {
    pub async fn standby_peer(&self) -> Peer {
        self.db.setting(ROW).await.noted("the standby server").flatten().unwrap_or_default()
    }

    async fn save_peer(&self, p: &Peer) -> Result<()> {
        self.standby.peer.forget();
        Ok(self.db.put_setting(ROW, p).await?)
    }

    /// Creates the code to paste on the other server. The previous one stops working.
    pub async fn new_standby_code(&self, address: &str) -> Result<String> {
        let k = token(40);
        self.save_peer(&Peer { key_hash: hash_token(&k), ..Default::default() }).await?;
        Ok(format!("{}#{k}", address.trim_end_matches('/')))
    }

    pub async fn forget_standby(&self) -> Result<()> {
        self.db.run("DELETE FROM setting_rows WHERE key = $1", &[&ROW]).await?;
        self.standby.peer.forget();
        Ok(())
    }

    /// Checks the key of the standby server.
    pub async fn standby_key(&self, k: &str) -> bool {
        let p = self.standby_peer().await;
        !self.is_standby() && !p.key_hash.is_empty() && crate::same(&p.key_hash, &hash_token(k))
    }

    /// Records that the standby server is there.
    pub async fn standby_hello(&self, address: &str, version: &str, copied: Option<Time>) -> Result<()> {
        let old = self.standby_peer().await;
        let p =
            Peer { key_hash: old.key_hash, share: old.share, address: address.trim_end_matches('/').into(), version: version.into(), seen: Some(Time::now()), copied };
        self.save_peer(&p).await
    }

    /// The same as `standby_peer`, but it is not asked to the database each time.
    pub(crate) async fn peer(&self) -> Peer {
        self.standby.peer.get(Duration::from_secs(60), || async { Ok(self.db.setting::<Peer>(ROW).await?.unwrap_or_default()) }).await
    }

    /// How the listeners are shared from now on.
    pub async fn share_listeners(&self, s: Share) -> Result<()> {
        let mut p = self.standby_peer().await;
        p.share = s;
        self.save_peer(&p).await
    }

    /// The second address for players, if the standby server is ready to take over.
    pub async fn standby_address(&self) -> String {
        if self.is_standby() {
            return String::new();
        }
        let p = self.peer().await;
        match (p.seen, p.copied) {
            (Some(seen), Some(_)) if seen.ago() < 24.0 * 3600.0 => p.address,
            _ => String::new(),
        }
    }

    /// The archive for the standby server: database, images and keys. Its secrets are sealed: the key travels on its own.
    pub async fn snapshot(&self) -> Result<PathBuf> {
        Ok(self.archive(false, false).await?.1)
    }

    /// Closes the key of the secrets for the standby server, which must be able to go on air with them.
    pub fn hand_key(&self, pairing: &str) -> vault::Box {
        self.db.vault.current().hand(pairing)
    }

    /// Tells this installation from the others, without saying anything of it.
    pub fn instance_id(&self) -> String {
        hash_token(&format!("instance {}", self.settings().secret))[..16].into()
    }
}

// ---------------------------------------------------------------- on the standby server

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct StandbyConfig {
    pub main: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub key: String,
    pub main_id: String,
    pub address: String,
    /// Seconds without an answer before going on air.
    pub wait: i64,
    /// Minutes between two copies.
    pub every: i64,
    pub copied: Option<Time>,
    pub error: String,
    /// Of Cloudflare.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub dns_token: String,
    pub dns_name: String,
    /// The address of this server; empty: found out by itself.
    pub dns_ip: String,
    /// What the record contained before the switch.
    pub main_ip: String,
    pub dns_error: String,
    /// Chosen on the main server.
    pub share: Share,
    /// It goes around: see `backpack`.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub bag: Option<Bag>,
}

/// What the control panel shows.
#[derive(Clone, Debug, Default, Serialize)]
pub struct StandbyState {
    #[serde(flatten)]
    pub set: StandbyConfig,
    pub answers: bool,
    /// Since when it answers, or doesn't.
    pub since: Time,
    pub active: bool,
    /// Put on air by a person: it does not go back by itself.
    pub forced: bool,
    pub copying: bool,
    pub has_dns: bool,
}

/// Everything about this, on both sides.
#[derive(Default)]
pub(crate) struct Standby {
    /// None on a main server.
    me: Mutex<Option<StandbyState>>,
    watching: Mutex<Option<AbortHandle>>,
    copying: Mutex<Option<AbortHandle>>,
    /// The database is being replaced: nobody goes on air in the meantime.
    replacing: tokio::sync::Mutex<()>,
    peer: crate::Kept<Peer>,
    pub(crate) there: Mutex<There>,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Status {
    instance: String,
    version: String,
    standby: Value,
}

fn no_answer() -> Error {
    said!("the_server_doesnt_answer")
}

/// A line of the list of the files.
#[derive(Default, Serialize, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
pub struct Listed {
    pub path: String,
    pub size: i64,
    pub mtime: i64,
    pub dir: bool,
}

/// The files of a storage of the main server.
struct Theirs {
    http: reqwest::Client,
    set: StandbyConfig,
    id: i64,
}

fn failed(e: Error) -> Fail {
    match e {
        Error::Said(m) => Fail::Said(m),
        e => Fail::Other(e.to_string()),
    }
}

fn never<T>() -> store::Result<T> {
    Err(Fail::Other("only read".into()))
}

#[async_trait]
impl Driver for Theirs {
    async fn walk(&self) -> store::Result<Vec<Info>> {
        let at = format!("files?storage={}", self.id);
        let mut r = ask(&self.http, &self.set, reqwest::Method::GET, &at, None).await.map_err(failed)?;
        let (mut out, mut rest) = (vec![], vec![]);
        while let Some(b) = r.chunk().await.map_err(|e| Fail::Other(e.to_string()))? {
            rest.extend_from_slice(&b);
            let Some(end) = rest.iter().rposition(|c| *c == b'\n') else { continue };
            for line in rest[..end].split(|c| *c == b'\n') {
                let i: Listed = serde_json::from_slice(line).map_err(|e| Fail::Other(e.to_string()))?;
                if i.path.is_empty() {
                    return Ok(out); // the end of the list
                }
                if i.path != clean(&i.path) {
                    return Err(Fail::Other("the path isn't valid".into()));
                }
                out.push(Info { path: i.path, size: i.size, mtime: i.mtime, dir: i.dir });
            }
            rest.drain(..=end);
        }
        Err(std::io::Error::from(std::io::ErrorKind::UnexpectedEof).into()) // the list was cut short
    }

    async fn open(&self, p: &str, _: u64, _: Option<u64>) -> store::Result<Reader> {
        let q = url::form_urlencoded::Serializer::new(String::new()).append_pair("storage", &self.id.to_string()).append_pair("path", p).finish();
        let r = ask(&self.http, &self.set, reqwest::Method::GET, &format!("file?{q}"), None).await.map_err(failed)?;
        let s = futures_util::TryStreamExt::map_err(r.bytes_stream(), std::io::Error::other);
        Ok(Box::pin(tokio_util::io::StreamReader::new(s)))
    }

    async fn list(&self, _: &str) -> store::Result<Vec<Info>> {
        never()
    }
    async fn stat(&self, _: &str) -> store::Result<Info> {
        never()
    }
    async fn put(&self, _: &str, _: &Path) -> store::Result<()> {
        never()
    }
    async fn delete(&self, _: &str) -> store::Result<()> {
        never()
    }
    async fn rename(&self, _: &str, _: &str) -> store::Result<()> {
        never()
    }
    async fn mkdir(&self, _: &str) -> store::Result<()> {
        never()
    }
    async fn local(&self, _: &str) -> store::Result<PathBuf> {
        never()
    }
    async fn ready(&self, _: &str) -> Option<PathBuf> {
        None
    }
}

/// Asks the main server something. A copy can take a long time to begin.
async fn ask(http: &reqwest::Client, s: &StandbyConfig, how: reqwest::Method, path: &str, body: Option<Value>) -> Result<reqwest::Response> {
    let mut r = http.request(how, format!("{}/api/standby/{path}", s.main)).header("X-Standby-Key", &s.key);
    if let Some(b) = body {
        r = r.json(&b);
    }
    let r = timeout(Duration::from_secs(900), r.send()).await.map_err(|_| no_answer())??;
    if r.status() != 200 {
        let status = r.status().to_string();
        let why = r.json::<Value>().await.ok().and_then(|v| Some(v["error"].as_str()?.to_string())).filter(|s| !s.is_empty());
        return Err(said!("the_main_server_refused_error", "error" = why.unwrap_or(status)));
    }
    Ok(r)
}

impl App {
    fn standby_file(&self) -> PathBuf {
        self.path("standby.json")
    }

    pub(crate) fn load_standby(&self) {
        let Ok(b) = std::fs::read(self.standby_file()) else { return };
        match serde_json::from_slice::<StandbyConfig>(&b) {
            Ok(set) if !set.main.is_empty() => {
                *self.standby.me.lock().unwrap() = {
                    // A backpack turned off in the middle of a trip goes on with it.
                    let active = set.away();
                    Some(StandbyState { set, answers: !active, since: Time::now(), active, forced: active, ..Default::default() })
                };
            }
            r => tracing::error!(err = ?r.err(), "the settings of the standby server can't be read"),
        }
    }

    /// Begins to look after the main server. Stations that are still playing were on air because it had stopped.
    pub(crate) fn watch_main(&self, on_air: bool) {
        if !self.is_standby() {
            return;
        }
        let (me, bag) = (self.arc(), self.is_bag());
        self.change_standby(|s| s.active |= on_air && !bag);
        let task = tokio::spawn(async move { if bag { me.run_bag().await } else { me.run_standby().await } });
        if let Some(old) = self.standby.watching.lock().unwrap().replace(task.abort_handle()) {
            old.abort();
        }
    }

    /// None on a main server.
    pub fn standby_state(&self) -> Option<StandbyState> {
        let mut s = self.standby.me.lock().unwrap().clone()?;
        s.has_dns = !s.set.dns_token.is_empty();
        Some(s)
    }

    pub fn is_standby(&self) -> bool {
        self.standby.me.lock().unwrap().is_some()
    }

    /// Whether this is a standby server that is waiting: it does not play and accepts no changes.
    pub fn passive(&self) -> bool {
        self.standby.me.lock().unwrap().as_ref().is_some_and(|s| !s.active)
    }

    /// Updates the settings and writes them to disk.
    fn change_standby(&self, change: impl FnOnce(&mut StandbyState)) {
        let mut s = self.standby.me.lock().unwrap();
        let Some(s) = s.as_mut() else { return };
        change(s);
        let (to, new) = (self.standby_file(), self.standby_file().with_extension("json.tmp"));
        let write = || {
            use std::io::Write;
            crate::backup::secret_file(&new)?.write_all(&serde_json::to_vec_pretty(&s.set)?)?;
            std::fs::rename(&new, &to)
        };
        write().noted("the settings of the standby server can't be saved");
    }

    pub(crate) fn set_active(&self, on: bool) {
        self.change_standby(|s| (s.active, s.forced) = (on, on));
    }

    /// Changes the choices of the administrator.
    pub fn set_standby(&self, change: impl FnOnce(&mut StandbyConfig)) {
        self.change_standby(|s| {
            change(&mut s.set);
            (s.set.wait, s.set.every) = (s.set.wait.clamp(10, 600), s.set.every.clamp(5, 1440));
        });
    }

    /// Turns this server into the standby of another one. Everything it contains is replaced.
    pub async fn join_main(&self, code: &str, address: &str) -> Result<()> {
        // A backpack at home takes another code. What it has of a trip would be lost.
        if self.is_standby() && !self.is_bag() {
            refuse!("this_is_already_a_standby_server");
        }
        if self.standby_state().is_some_and(|s| s.set.trip().is_some()) {
            refuse!("while_this_server_is_on_air");
        }
        if self.cfg.trial {
            refuse!("a_trial_sends_nothing_outside");
        }
        let good = code.trim().split_once('#').filter(|(m, k)| Url::parse(m).is_ok_and(|u| u.has_host()) && k.len() >= 20);
        let Some((main, key)) = good else { return Err(said!("the_code_isnt_right_copy")) };
        let chosen = self.standby_state().and_then(|s| s.set.bag);
        let mut set = StandbyConfig {
            main: main.into(),
            key: key.into(),
            address: address.trim_end_matches('/').into(),
            wait: 30,
            every: 30,
            bag: is_bag(key).then(|| chosen.unwrap_or(Bag { by_itself: true, ..Default::default() })),
            ..Default::default()
        };
        let id = self.ask_status(&set).await.map_err(|e| said!("the_main_server_cant_be_reached", "error" = e.pack()))?.instance;
        if id == self.instance_id() && !self.is_standby() {
            // The copy of a standby server has its number too.
            refuse!("the_code_is_from_this_same");
        }
        set.main_id = id;
        self.hello(&set).await?;
        drop(self.stop_copy().await);
        *self.standby.me.lock().unwrap() = Some(StandbyState { set, answers: true, since: Time::now(), ..Default::default() });
        self.change_standby(|_| {});
        self.stop_engines().await;
        self.watch_main(false);
        if self.is_bag() {
            tokio::spawn(self.arc().speak_to_main());
        }
        Ok(())
    }

    /// Makes this server a main one: it stops watching the other and keeps what it has.
    pub async fn promote(&self) -> Result<()> {
        if !self.is_standby() || self.is_bag() {
            return Ok(());
        }
        if let Some(w) = self.standby.watching.lock().unwrap().take() {
            w.abort();
        }
        let _still = self.stop_copy().await;
        let was = self.standby.me.lock().unwrap().take();
        let _ = tokio::fs::remove_file(self.standby_file()).await;
        self.forget_standby().await.noted("the pairing");
        if was.is_some_and(|s| !s.active) {
            self.close_open(&[], &[], &[]).await?;
        }
        self.engines_again().await
    }

    /// Asks the main server whether it is alive. Once the DNS record has been switched the name leads here, so the question goes straight
    /// to the old address. That connection carries no secrets, and the certificate may belong to a proxy: only the identity in the answer
    /// matters.
    async fn ask_status(&self, s: &StandbyConfig) -> Result<Status> {
        let r = self.status_at(s, &s.main).await;
        match s.main.strip_prefix("https://") {
            Some(rest) if r.is_err() && !s.main_ip.is_empty() => self.status_at(s, &format!("http://{rest}")).await, // Cloudflare can talk to the server without HTTPS
            _ => r,
        }
    }

    async fn status_at(&self, s: &StandbyConfig, base: &str) -> Result<Status> {
        let mut c = reqwest::Client::builder().no_proxy().pool_max_idle_per_host(0).connect_timeout(Duration::from_secs(5)).timeout(Duration::from_secs(6));
        let ip = s.main_ip.parse::<IpAddr>().ok();
        if let Some(ip) = ip {
            let host = Url::parse(base).ok().and_then(|u| Some(u.host_str()?.to_string())).unwrap_or_default();
            c = c.tls_danger_accept_invalid_certs(true).resolve(&host, SocketAddr::new(ip, 0));
        }
        let r = c.build()?.get(format!("{base}/api/status")).send().await?;
        if r.status() != 200 {
            return Err(no_answer());
        }
        let st: Status = r.json().await.map_err(|_| no_answer())?;
        let second = st.standby.as_bool().unwrap_or(!st.standby.is_null());
        if st.instance.is_empty() || second || !s.main_id.is_empty() && st.instance != s.main_id {
            return Err(no_answer());
        }
        Ok(st)
    }

    pub(crate) async fn ask_main(&self, s: &StandbyConfig, path: &str, body: Value) -> Result<reqwest::Response> {
        timeout(Duration::from_secs(10), ask(&self.http.patient, s, reqwest::Method::POST, path, Some(body))).await.map_err(|_| no_answer())?
    }

    pub(crate) async fn hello(&self, s: &StandbyConfig) -> Result<()> {
        let body = json!({"address": s.address, "version": VERSION, "copied": s.copied});
        let r = timeout(Duration::from_secs(20), ask(&self.http.patient, s, reqwest::Method::POST, "hello", Some(body))).await.map_err(|_| no_answer())??;
        let st: Status = r.json().await.unwrap_or_default();
        if st.version != VERSION {
            return Err(said!("the_two_servers_must_have", "main" = st.version, "here" = VERSION));
        }
        Ok(())
    }

    /// Whether the main server answers, and writes it down.
    pub(crate) async fn main_answers(&self) -> bool {
        let Some(st) = self.standby_state() else { return false };
        let answers = self.ask_status(&st.set).await.is_ok();
        if answers != st.answers {
            self.change_standby(|s| (s.answers, s.since) = (answers, Time::now()));
            tracing::info!(answers, "main server");
        }
        answers
    }

    /// Copies and watches until the server is promoted or shut down.
    async fn run_standby(self: Arc<Self>) {
        let never = Instant::now() - Duration::from_secs(3600);
        let (mut next, mut greet, mut dns, mut told) = (Instant::now(), never, never, never);
        let mut each = tokio::time::interval(Duration::from_secs(3));
        each.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Delay);
        loop {
            each.tick().await;
            self.main_answers().await;
            let Some(st) = self.standby_state() else { return };
            let quiet = st.since.ago();
            if !st.answers && !st.active && st.set.copied.is_some() && quiet > st.set.wait as f64 {
                self.take_over(false).await;
                dns = never;
            } else if st.answers && st.active && !st.forced && quiet > 60.0 {
                self.give_back().await;
                next = Instant::now() + Duration::from_secs(60);
            }
            let Some(st) = self.standby_state() else { return };
            let again = dns.elapsed() > Duration::from_secs(20);
            if st.active && st.has_dns && st.set.main_ip.is_empty() && again {
                dns = Instant::now();
                self.switch_dns(true).await;
            }
            if st.answers && !st.active && !st.set.main_ip.is_empty() && again {
                dns = Instant::now(); // restarted while it was on air
                self.switch_dns(false).await;
            }
            if st.answers && !st.active {
                // Who listens from here is news. Without them, now and then it asks whether it has to begin.
                if self.carrying() || told.elapsed() > Duration::from_secs(20) {
                    told = Instant::now();
                    self.tell_main().await;
                }
                if greet.elapsed() > Duration::from_secs(300) {
                    greet = Instant::now();
                    let _ = self.hello(&st.set).await;
                }
                if Instant::now() > next {
                    // After one that fails, not so soon.
                    next = Instant::now() + if st.set.error.is_empty() { Duration::from_secs(st.set.every as u64 * 60) } else { Duration::from_secs(60) };
                    let _ = self.copy_main();
                }
            }
        }
    }

    // ------------------------------------------------------------ copy

    /// Copies database, images and music from the main server, on its own.
    pub fn copy_main(&self) -> Result<()> {
        let mut going = self.standby.copying.lock().unwrap();
        if going.as_ref().is_some_and(|c| !c.is_finished()) {
            refuse!("a_copy_is_already_under_way");
        }
        let Some(st) = self.standby_state().filter(|s| !s.active) else { return Err(said!("while_this_server_is_on_air")) };
        let me = self.arc();
        self.change_standby(|s| s.copying = true);
        let task = tokio::spawn(async move {
            let r = me.copy_all_from(&st.set).await;
            if let Err(e) = &r {
                tracing::warn!(err = %e, "copy from the main server failed");
            }
            me.change_standby(|s| {
                (s.copying, s.set.error) = (false, r.as_ref().err().map(Error::pack).unwrap_or_default());
                if r.is_ok() {
                    s.set.copied = Some(Time::now());
                }
            });
            if let (Ok(()), Some(st)) = (r, me.standby_state()) {
                let _ = me.hello(&st.set).await;
            }
        });
        *going = Some(task.abort_handle());
        Ok(())
    }

    /// Ends a copy that is going on, but not while the database is being replaced. Until what it returns goes away, no other one can do
    /// that.
    pub(crate) async fn stop_copy(&self) -> tokio::sync::MutexGuard<'_, ()> {
        let still = self.standby.replacing.lock().await;
        if let Some(c) = self.standby.copying.lock().unwrap().take()
            && !c.is_finished()
        {
            c.abort();
            self.change_standby(|s| s.copying = false);
        }
        still
    }

    /// While the database is being replaced nobody is known here: who asks in that moment waits for it.
    pub async fn settled(&self) {
        drop(self.standby.replacing.lock().await);
    }

    async fn copy_all_from(&self, s: &StandbyConfig) -> Result<()> {
        let http = &self.http.patient;
        self.hello(s).await?;
        // The key of the main server becomes the one of this server too: the recovery code is then the same.
        let b: vault::Box = ask(http, s, reqwest::Method::GET, "key", None).await?.json().await?;
        let k = b.take(&s.key).map_err(|_| said!("the_code_isnt_right_copy"))?;
        if k.id != self.db.vault.current().id {
            self.db.vault.use_key(k)?;
        }
        let file = Passing(self.tmp(".tar.gz"));
        let mut r = ask(http, s, reqwest::Method::GET, "snapshot", None).await?;
        let mut f = tokio::fs::File::create(&file.0).await?;
        while let Some(b) = r.chunk().await? {
            f.write_all(&b).await?;
        }
        f.flush().await?;
        {
            let _one = self.standby.replacing.lock().await;
            if !self.passive() {
                refuse!("while_this_server_is_on_air");
            }
            self.restore_live(&file.0).await?;
            if let Some(b) = &s.bag {
                self.settle_in(b).await?;
            }
        }
        // The videos of the TV are in no storage: theirs is number 0.
        let places = match &s.bag {
            Some(b) => self.bag_places(b).await?,
            None => {
                let all = self.db.all::<StorageLocation>("WHERE adapter = 'local' AND type <> $1 ORDER BY id", &[&STORE_BACKUP]).await?;
                all.into_iter().chain([self.tv_place()]).collect()
            }
        };
        for l in places {
            if !Path::new(&l.path).starts_with(&self.cfg.data) {
                continue;
            }
            let from: Drive = Arc::new(Theirs { http: http.clone(), set: s.clone(), id: l.id });
            let to = self.store.build(&l)?;
            if s.bag.is_some() {
                self.fits_in_bag(&from, &to).await?;
            }
            let (_, theirs, ours) = self.copy_all(l.id, &from, &to).await?;
            let old = gone(&theirs, &ours);
            let _one = self.standby.replacing.lock().await;
            if self.passive() {
                // On air it may have recordings of its own.
                for p in old {
                    let _ = to.delete(&p).await;
                }
            }
        }
        match &s.bag {
            Some(b) if b.usual_address => self.take_certificate(s).await, // the last one: without it the rest is here anyway
            _ => Ok(()),
        }
    }

    // ------------------------------------------------------------ switching

    /// Puts this server on air. `forced` when a person asked for it. A copy that is going on brings the music that is still missing, but no
    /// longer touches the database, nor deletes anything.
    pub async fn take_over(&self, forced: bool) {
        let _still = self.standby.replacing.lock().await;
        let Some(st) = self.standby_state().filter(|s| !s.active) else { return };
        tracing::warn!(forced, "the standby server goes on air");
        self.change_standby(|s| (s.active, s.forced) = (true, forced));
        self.close_open(&[], &[], &[]).await.noted("what was open");
        self.engines_again().await.noted("the stations of the standby server");
        self.tell_admins("the_standby_server_is_on_air", "the_main_server_address_doesnt_answer", &st.set.main);
    }

    /// Takes this server off the air.
    pub async fn give_back(&self) {
        let Some(st) = self.standby_state().filter(|s| s.active) else { return };
        tracing::info!("the main server is back: the standby server stops");
        if !st.set.main_ip.is_empty() {
            if !self.switch_dns(false).await {
                return; // it tries again: switching off now would leave listeners without a station
            }
            sleep(Duration::from_secs(90)).await; // time for players to move
        }
        self.change_standby(|s| (s.active, s.forced) = (false, false));
        if self.carrying() {
            // Whoever listens from here stays: from now on the sound is the one of the main server.
            futures_util::future::join_all(self.engines().iter().map(|e| e.stop())).await;
            self.carry().await.noted("the addresses of the main server");
        } else {
            self.stop_engines().await;
        }
        self.tell_admins("the_main_server_is_back", "the_main_server_address_answers_again", &st.set.main);
    }

    fn tell_admins(&self, subject: &'static str, text: &'static str, main: &str) {
        if !self.settings().mail_ready() {
            return;
        }
        let (me, args) = (self.arc(), [("address", main.to_string())]);
        tokio::spawn(async move {
            let sql = "SELECT DISTINCT u.email FROM users u JOIN user_roles ur ON ur.user_id = u.id JOIN roles r ON r.id = ur.role_id WHERE r.is_super";
            for to in me.db.list::<String>(sql, &[]).await.unwrap_or_default() {
                me.send_mail(&[&to], &me.t(subject, &[]), &me.t(text, &args)).await.noted("notice not sent");
            }
        });
    }

    // ------------------------------------------------------------ Cloudflare DNS

    async fn cloudflare(&self, token: &str, how: reqwest::Method, path: &str, body: Option<Value>) -> Result<Value> {
        self.may_leave()?;
        let base = if self.cfg.cloudflare.is_empty() { "https://api.cloudflare.com/client/v4" } else { &self.cfg.cloudflare };
        let mut q = self.http.near.request(how, format!("{base}{path}")).bearer_auth(token);
        if let Some(b) = body {
            q = q.json(&b);
        }
        let r = q.send().await?;
        let status = r.status().to_string();
        let mut v: Value = r.json().await.map_err(|_| said!("cloudflare_gave_an_answer_that_cant", "status" = status))?;
        if v["success"] != true {
            return Err(said!("cloudflare_refused_error", "error" = v["errors"][0]["message"].as_str().unwrap_or(&status)));
        }
        Ok(v["result"].take())
    }

    /// The record of a name: its zone, its number and the address in it.
    async fn dns_record(&self, token: &str, name: &str) -> Result<[String; 3]> {
        let enc = |s: &str| url::form_urlencoded::byte_serialize(s.as_bytes()).collect::<String>();
        let mut zone = name;
        while let Some((_, up)) = zone.split_once('.') {
            let zones = self.cloudflare(token, reqwest::Method::GET, &format!("/zones?name={}", enc(zone)), None).await?;
            if let Some(z) = zones[0]["id"].as_str() {
                let at = format!("/zones/{z}/dns_records?type=A&name={}", enc(name));
                let r = &self.cloudflare(token, reqwest::Method::GET, &at, None).await?[0];
                match (r["id"].as_str(), r["content"].as_str()) {
                    (Some(id), Some(ip)) => return Ok([z.into(), id.into(), ip.into()]),
                    _ => break,
                }
            }
            zone = up;
        }
        Err(said!("there_is_no_a_record", "name" = name))
    }

    /// Tries the key without changing anything.
    pub async fn check_dns(&self, token: &str, name: &str) -> Result<()> {
        self.dns_record(token, name).await.map(drop)
    }

    /// Points the name to this server, or back to the main one.
    async fn switch_dns(&self, here: bool) -> bool {
        let Some(s) = self.standby_state().map(|s| s.set).filter(|s| !s.dns_token.is_empty()) else { return true };
        let change = async {
            let [zone, id, now] = self.dns_record(&s.dns_token, &s.dns_name).await?;
            let ip = match (here, s.dns_ip.is_empty()) {
                (false, _) => s.main_ip.clone(),
                (true, false) => s.dns_ip.clone(),
                (true, true) => self.public_ip().await?,
            };
            if here && now == ip {
                return Ok(());
            }
            self.cloudflare(&s.dns_token, reqwest::Method::PATCH, &format!("/zones/{zone}/dns_records/{id}"), Some(json!({"content": ip}))).await?;
            tracing::info!(name = s.dns_name, to_this_server = here, "DNS record changed");
            self.change_standby(|s| s.set.main_ip = if here { now } else { String::new() });
            Ok::<_, Error>(())
        };
        let r = change.await;
        if let Err(e) = &r {
            tracing::warn!(err = %e, "DNS record not changed");
        }
        self.change_standby(|s| s.set.dns_error = r.as_ref().err().map(Error::pack).unwrap_or_default());
        r.is_ok()
    }

    async fn public_ip(&self) -> Result<String> {
        let t = self.http.near.get("https://1.1.1.1/cdn-cgi/trace").timeout(Duration::from_secs(10)).send().await?.text().await?;
        let ip = t.lines().filter_map(|l| l.strip_prefix("ip=")).find(|ip| ip.parse::<std::net::Ipv4Addr>().is_ok());
        ip.map(Into::into).ok_or_else(|| said!("the_address_of_this_server_cant"))
    }
}
