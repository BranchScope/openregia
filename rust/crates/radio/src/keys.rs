//! The secrets of the radio are sealed with a key that lives in a file, away from the database: see the crate `vault`. Here is what the
//! database knows about that key, and what people can do with it.

use crate::{App, Noted, Result, refuse, said, token};
use data::{Column, Db, Time, Tx, Vault};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use std::collections::{BTreeMap, HashSet};
use std::path::Path;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use tokio::sync::Mutex;
use vault::{CODE, Key, PASSWORD, Way, key_of, locked, new_code};

const ROW: &str = "vault";
const OPENER: &str = "vault.opener";

/// The secrets kept among the settings, which are not a table of their own.
const ROWS: [(&str, &[&str]); 3] = [("settings", &["smtp_password", "turn_password", "secret"]), ("telegram", &["token"]), ("push", &["private"])];

/// What is written about a key: its number, and its closed copies.
#[derive(Clone, Default, Serialize, Deserialize)]
#[serde(default)]
struct Known {
    id: String,
    made: Time,
    /// By `CODE` or `PASSWORD`.
    #[serde(skip_serializing_if = "BTreeMap::is_empty")]
    ways: BTreeMap<String, Lent>,
}

/// A copy of the key, closed with a code or a password.
#[derive(Clone, Default, Serialize, Deserialize)]
#[serde(default)]
struct Lent {
    #[serde(flatten)]
    copy: vault::Box,
    made: Time,
    /// Sealed with the key itself: a backup needs it.
    opener: String,
}

#[derive(Clone, Default, Serialize, Deserialize)]
#[serde(default)]
struct All {
    keys: Vec<Known>,
}

#[derive(Default)]
pub struct Keys {
    /// One change at a time.
    one: Mutex<()>,
    /// Something needs a key that is not here.
    locked: AtomicBool,
}

/// A secret that needs a key which is not here.
#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct LockedSecret {
    /// The table, or the row of the settings.
    pub kind: String,
    pub id: i64,
    pub station_id: i64,
    pub name: String,
}

/// What the control panel shows.
#[derive(Clone, Debug, Default, Serialize)]
pub struct KeyState {
    pub id: String,
    pub made: Time,
    pub code_at: Option<Time>,
    pub password_at: Option<Time>,
    pub locked: Vec<LockedSecret>,
    /// With which of the two the locked ones open.
    pub hint: String,
}

/// A table whose secrets can stay locked: how to call the thing they belong to, where its station is, and how to turn it off when the
/// secret is given up.
fn lockable(table: &str) -> Option<(&'static str, &'static str, &'static str)> {
    Some(match table {
        "live_videos" | "webhooks" => ("name", "station_id", "is_enabled = false"),
        "bot_accounts" => ("kind", "station_id", "is_enabled = false"),
        "phone_lines" => ("number", "station_id", "is_enabled = false"),
        "gift_doors" => ("''", "station_id", ""),
        "station_apps" => ("name", "station_id", ""),
        "relays" => ("display_name", "station_id", ""),
        "storage_locations" => ("name", "0", ""),
        "sign_ins" => ("name", "0", "is_enabled = false"),
        "extensions" => ("slug", "0", "is_enabled = false"),
        "users" => ("email", "0", ""),
        _ => return None,
    })
}

/// Every sealed column, with its table.
fn sealed() -> impl Iterator<Item = (&'static str, &'static Column)> {
    data::tables().into_iter().flat_map(|(t, l)| l.iter().filter(|c| c.secret).map(move |c| (t, c)))
}

/// The same, by name.
pub(crate) fn secrets() -> impl Iterator<Item = (&'static str, &'static str)> {
    sealed().map(|(t, c)| (t, c.name))
}

/// How to read a sealed column as a text.
fn text(c: &Column) -> String {
    if c.sql == "jsonb" { format!("\"{}\" #>> '{{}}'", c.name) } else { format!("\"{}\"", c.name) }
}

impl All {
    /// What is known about the key in use. It is added when it is new.
    fn current(&mut self, v: &Vault) -> &mut Known {
        let id = &v.current().id;
        let at = self.keys.iter().position(|k| k.id == *id).unwrap_or_else(|| {
            self.keys.push(Known { id: id.clone(), made: Time::now(), ways: BTreeMap::new() });
            self.keys.len() - 1
        });
        &mut self.keys[at]
    }
}

fn lend(v: &Vault, k: &mut Known, way: &str, secret: &str) -> Result<()> {
    let Some((copy, opener)) = v.current().lend(way, secret) else { refuse!("the_recovery_code_isnt_right") };
    k.ways.insert(way.into(), Lent { copy, made: Time::now(), opener: v.seal(OPENER, &opener) });
    Ok(())
}

/// Seals with the key in use everything that is still readable, or sealed with a key used before. It does nothing to what is in order,
/// and leaves alone what is locked.
async fn seal_all(tx: &Tx) -> Result<()> {
    let v = &tx.vault;
    let id = v.current().id.clone();
    let seal = |place: &str, old: &str| match v.open_text(place, old) {
        Ok(t) if !t.is_empty() && key_of(old) != Some(&id) && !locked(&t) => Some(v.seal(place, &t)),
        _ => None,
    };
    for (table, c) in sealed() {
        let t = text(c);
        for r in tx.rows(&format!("SELECT id, {t} FROM {table} WHERE coalesce({t}, '') NOT IN ('', '{{}}', '[]')"), &[]).await? {
            let (row, old): (i64, String) = (r.get(0), r.get(1));
            let Some(new) = seal(&format!("{table}.{}", c.name), &old) else { continue };
            let value = if c.sql == "jsonb" { "to_jsonb($1::text)" } else { "$1" };
            // Somebody may have just changed it.
            tx.run(&format!("UPDATE {table} SET \"{}\" = {value} WHERE id = $2 AND {t} = $3", c.name), &[&new, &row, &old]).await?;
        }
    }
    for (key, fields) in ROWS {
        let Some(mut m) = tx.setting::<data::Map>(key).await? else { continue };
        let mut changed = false;
        for f in fields {
            if let Some(Value::String(s)) = m.get_mut(*f)
                && let Some(new) = seal(&format!("{key}.{f}"), s)
            {
                *s = new;
                changed = true;
            }
        }
        if changed {
            tx.put_setting(key, &m).await?;
        }
    }
    Ok(())
}

/// A secret of a database, as it is written there.
pub(crate) struct Sealed {
    /// What it is sealed for.
    pub place: String,
    pub text: String,
    /// How to ask whether another database has the same one, and for which row.
    live: String,
    row: String,
}

impl Sealed {
    pub async fn same_in(&self, db: &Db) -> bool {
        db.value::<bool>(&self.live, &[&self.row, &self.text]).await.unwrap_or(false)
    }
}

/// Every secret of a database, which may be of another version: what it does not know is not looked for.
pub(crate) async fn sealed_in(db: &Db) -> Result<Vec<Sealed>> {
    let mut out = vec![];
    let there = "SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = 'public' AND table_name = $1 AND column_name = $2)";
    for (table, c) in sealed() {
        if !db.value::<bool>(there, &[&table, &c.name]).await? {
            continue;
        }
        let t = text(c);
        for r in db.rows(&format!("SELECT id::text, {t} FROM public.{table} WHERE coalesce({t}, '') NOT IN ('', '{{}}', '[]')"), &[]).await? {
            let live = format!("SELECT EXISTS (SELECT 1 FROM {table} WHERE id::text = $1 AND {t} = $2)");
            out.push(Sealed { place: format!("{table}.{}", c.name), text: r.get(1), live, row: r.get(0) });
        }
    }
    for (key, fields) in ROWS {
        for f in fields {
            let live = format!("SELECT EXISTS (SELECT 1 FROM setting_rows WHERE key = $1 AND value->>'{f}' = $2)");
            let l: Vec<String> = db.list(&format!("SELECT coalesce(value->>'{f}', '') FROM public.setting_rows WHERE key = $1"), &[&key]).await?;
            out.extend(l.into_iter().filter(|t| !t.is_empty()).map(|text| Sealed { place: format!("{key}.{f}"), text, live: live.clone(), row: key.into() }));
        }
    }
    Ok(out)
}

/// Opens the folder of the keys.
pub(crate) fn open(folder: &Path, data: &Path) -> Result<Arc<Vault>> {
    let (v, made) = match Vault::open(folder) {
        Err(e) if e.kind() == std::io::ErrorKind::PermissionDenied => refuse!("the_folder_of_the_key_cant", "folder" = folder.display()),
        v => v?,
    };
    if made {
        tracing::info!(key = v.current().id, "a new key seals the secrets of this server: make a recovery code in System > Backups");
        // Up to 1.8 the key was in the data folder, and here comes a place of its own: it moves there.
        let old = data.join("secret");
        if old != folder {
            v.bring(&old)?;
        }
    }
    Ok(Arc::new(v))
}

impl App {
    fn vault(&self) -> &Vault {
        &self.db.vault
    }

    async fn known(&self) -> All {
        self.db.setting::<All>(ROW).await.noted("what is known about the keys can't be read").flatten().unwrap_or_default()
    }

    /// Comes at the start: a new key becomes known, and whatever was readable gets sealed.
    pub(crate) async fn open_keys(&self) -> Result<()> {
        let mut all = self.known().await;
        all.current(self.vault());
        let tx = self.db.begin().await?;
        tx.put_setting(ROW, &all).await?;
        seal_all(&tx).await?;
        tx.commit().await?;
        // The passwords between 1.x and its own Liquidsoap: nobody types them, so new ones will do.
        for mut s in self.db.all::<data::Station>("", &[]).await? {
            if locked(&s.api_secret) || locked(&s.harbor_pass) {
                (s.api_secret, s.harbor_pass) = (token(24), token(18));
                self.db.update(&mut s, &["api_secret", "harbor_pass"]).await?;
            }
        }
        Ok(())
    }

    /// Whether there are secrets that do not open.
    pub fn some_locked(&self) -> bool {
        self.keys.locked.load(Ordering::Relaxed)
    }

    pub(crate) async fn look_for_locked(&self) {
        let l = self.locked_secrets().await;
        self.keys.locked.store(!l.is_empty(), Ordering::Relaxed);
    }

    /// The secrets that do not open. Empty, as it should be: everything does.
    pub async fn locked_secrets(&self) -> Vec<LockedSecret> {
        let mut out: Vec<LockedSecret> = vec![];
        let known: Vec<String> = self.vault().keys().iter().map(|k| k.id.clone()).collect();
        // A database that was not brought up to date yet has fewer.
        let there = "SELECT table_name || '.' || column_name FROM information_schema.columns WHERE table_schema = 'public'";
        let there: HashSet<String> = self.db.list(there, &[]).await.noted("the columns").unwrap_or_default().into_iter().collect();
        for (table, c) in sealed() {
            if !there.contains(&format!("{table}.{}", c.name)) {
                continue;
            }
            let Some((name, station, _)) = lockable(table) else { continue };
            let t = text(c);
            let sql = format!(
                "SELECT id, ({station})::bigint, ({name})::text FROM {table} WHERE {t} ~ '^enc1:[0-9a-f]{{12}}:' AND NOT split_part({t}, ':', 2) = ANY($1) ORDER BY id"
            );
            for r in self.db.rows(&sql, &[&known]).await.noted("the locked secrets can't be looked for").unwrap_or_default() {
                let s = LockedSecret { kind: table.into(), id: r.get(0), station_id: r.get(1), name: r.get::<_, Option<String>>(2).unwrap_or_default() };
                if !out.contains(&s) {
                    out.push(s);
                }
            }
        }
        let s = self.settings();
        let telegram = self.db.setting::<Value>("telegram").await.ok().flatten().unwrap_or_default();
        let bot = self.vault().read("telegram.token", telegram["token"].as_str().unwrap_or_default());
        for (what, v) in [("smtp", &s.smtp_password), ("telegram", &bot), ("turn", &s.turn_password)] {
            if locked(v) {
                out.push(LockedSecret { kind: what.into(), ..Default::default() });
            }
        }
        out
    }

    pub async fn key_state(&self) -> KeyState {
        let mut all = self.known().await;
        let k = all.current(self.vault()).clone();
        let at = |way: &str| k.ways.get(way).map(|w| w.made);
        let mut s = KeyState { code_at: at(CODE), password_at: at(PASSWORD), locked: self.locked_secrets().await, id: k.id, made: k.made, hint: String::new() };
        if !s.locked.is_empty() {
            for way in all.keys.iter().filter(|k| !self.vault().has(&k.id)).flat_map(|k| k.ways.keys()) {
                if !s.hint.contains(way.as_str()) {
                    s.hint = format!("{} {way}", s.hint).trim().into();
                }
            }
        }
        s
    }

    /// Tells whether the database comes from a server with another key, which left a way to open it.
    pub async fn sealed(&self) -> bool {
        self.known().await.keys.iter().any(|k| !k.ways.is_empty() && !self.vault().has(&k.id))
    }

    /// Tells whether something would open the key if its file were lost.
    pub async fn recoverable(&self) -> bool {
        !self.known().await.current(self.vault()).ways.is_empty()
    }

    /// Makes a code that opens the key, instead of the one before. It is shown once, and kept nowhere.
    pub async fn new_recovery_code(&self) -> Result<String> {
        let _one = self.keys.one.lock().await;
        let mut all = self.known().await;
        let code = new_code();
        lend(self.vault(), all.current(self.vault()), CODE, &code)?;
        self.db.put_setting(ROW, &all).await?;
        Ok(code)
    }

    /// Chooses the password that opens the key. An empty one takes it away.
    pub async fn set_backup_password(&self, p: &str) -> Result<()> {
        let _one = self.keys.one.lock().await;
        let mut all = self.known().await;
        let k = all.current(self.vault());
        if p.is_empty() {
            k.ways.remove(PASSWORD);
            if k.ways.is_empty() && self.settings().backup_encrypt {
                refuse!("encrypted_backups_need_a_way");
            }
        } else {
            lend(self.vault(), k, PASSWORD, p)?;
        }
        Ok(self.db.put_setting(ROW, &all).await?)
    }

    /// Makes a new key and seals everything with it. The code before stops working for what is written from now on; the password goes on.
    pub async fn change_key(&self) -> Result<String> {
        let _one = self.keys.one.lock().await;
        let v = self.vault();
        let next = Key::new();
        let mut all = self.known().await;
        let mut new = Known { id: next.id.clone(), made: Time::now(), ways: BTreeMap::new() };
        let mut opener = String::new();
        if let Some(w) = all.current(v).ways.get(PASSWORD) {
            opener = v.open_text(OPENER, &w.opener)?;
            let copy = next.relend(PASSWORD, &w.copy, &opener).ok_or(vault::Wrong)?;
            new.ways.insert(PASSWORD.into(), Lent { copy, made: w.made, opener: String::new() });
        }
        // First the file, which goes on opening what the key before sealed: whatever happens next, nothing gets lost.
        v.use_key(next)?;
        for w in new.ways.values_mut() {
            w.opener = v.seal(OPENER, &opener);
        }
        let code = new_code();
        lend(v, &mut new, CODE, &code)?;
        all.keys.push(new);
        let tx = self.db.begin().await?;
        tx.put_setting(ROW, &all).await?;
        // How things were is sealed with the key of before.
        tx.run("DELETE FROM openregia_undo WHERE tbl NOT LIKE '@%'", &[]).await?;
        seal_all(&tx).await?;
        tx.commit().await?;
        Ok(code)
    }

    /// Opens what another key sealed, with its code, its password or its file.
    pub async fn unlock(&self, typed: &str) -> Result<()> {
        let _one = self.keys.one.lock().await;
        let typed = typed.trim();
        let mut all = self.known().await;
        let v = self.vault();
        let mut key = Key::parse(typed).ok();
        for k in all.keys.iter().filter(|k| !v.has(&k.id)) {
            for (way, w) in &k.ways {
                if key.is_none() {
                    key = w.copy.give(way, &k.id, typed).ok();
                }
            }
        }
        let key = key.ok_or_else(|| said!("this_doesnt_open_the_key"))?;
        // A server just installed takes the key of the one before, with the code people already have.
        if all.current(v).ways.is_empty() {
            v.use_key(key)?
        } else {
            v.add(key)?
        }
        let tx = self.db.begin().await?;
        seal_all(&tx).await?;
        tx.commit().await?;
        self.secrets_changed().await
    }

    /// Empties the secrets that nobody can open anymore, and turns off what needed them. People type them again.
    pub async fn give_up(&self) -> Result<()> {
        let _one = self.keys.one.lock().await;
        let list = self.locked_secrets().await;
        let id = self.vault().current().id.clone();
        let tx = self.db.begin().await?;
        for (table, c) in sealed() {
            let Some((_, _, off)) = lockable(table) else { continue };
            let t = text(c);
            let (name, empty) = (c.name, if c.sql == "jsonb" { "'{}'::jsonb" } else { "''" });
            let off = if off.is_empty() { String::new() } else { format!(", {off}") };
            let sql =
                format!("UPDATE {table} SET \"{name}\" = CASE WHEN {t} ~ '^enc1:' AND split_part({t}, ':', 2) <> $1 THEN {empty} ELSE \"{name}\" END{off} WHERE id = $2");
            for s in list.iter().filter(|s| s.kind == table) {
                tx.run(&sql, &[&id, &s.id]).await?;
            }
        }
        for (key, fields) in ROWS {
            let Some(mut m) = tx.setting::<data::Map>(key).await? else { continue };
            for f in fields {
                if m.get(*f).and_then(|v| v.as_str()).and_then(key_of).is_some_and(|k| k != id) {
                    m.insert(f.to_string(), json!(""));
                }
            }
            tx.put_setting(key, &m).await?;
        }
        let mine = self.known().await.current(self.vault()).clone();
        tx.put_setting(ROW, &All { keys: vec![mine] }).await?;
        tx.commit().await?;
        self.secrets_changed().await
    }

    /// Makes the parts that keep a secret at hand read it again.
    async fn secrets_changed(&self) -> Result<()> {
        self.secrets_new.send_modify(|n| *n += 1);
        self.load_settings().await?;
        if self.settings().secret.is_empty() {
            self.update_settings(|s| {
                s.secret = token(24);
                Ok(())
            })
            .await?;
        }
        self.look_for_locked().await;
        for e in self.engines() {
            e.reload().await.noted("a station is not read again");
        }
        Ok(())
    }

    /// The other ways to open an encrypted backup.
    pub(crate) async fn ways(&self) -> Vec<Way> {
        let mut out = vec![];
        for (kind, w) in &self.known().await.current(self.vault()).ways {
            match self.vault().open_text(OPENER, &w.opener) {
                Ok(o) if !locked(&o) => out.push(Way { kind: kind.clone(), copy: w.copy.clone(), opener: o }),
                _ => tracing::error!(way = kind, "a way to open the backup is missing"),
            }
        }
        out
    }

    /// The file of the key, to keep a copy of it elsewhere.
    pub fn key_file(&self) -> String {
        self.vault().current().file()
    }
}
