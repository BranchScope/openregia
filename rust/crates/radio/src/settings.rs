//! The settings of the installation.

use crate::{App, Noted, Result, token};
use data::Time;
use serde::{Deserialize, Serialize};
use std::sync::Arc;

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Settings {
    pub setup_done: bool,
    pub instance_name: String,
    pub base_url: String,
    pub locale: String,
    /// The home page shows the list of stations.
    pub public_home: bool,
    pub main_station_id: i64,
    /// The home page is the page of the main station.
    pub main_home: bool,
    pub trust_proxy: bool,
    pub https_domain: String,
    pub force_https: bool,
    /// full, anonymous, none
    pub analytics_level: String,
    /// 0: forever.
    pub history_days: i64,
    pub listener_days: i64,
    pub sync_minutes: i64,
    /// What was deleted can be put back for this long. 0: it is deleted at once.
    pub bin_days: i64,
    /// Asks GitHub once a day whether a new version is out.
    pub update_check: bool,
    /// Local copies of each remote storage.
    pub cache_gb: i64,
    pub geo_auto: bool,
    pub custom_css: String,
    pub smtp_host: String,
    pub smtp_port: i64,
    pub smtp_secure: bool,
    pub smtp_user: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub smtp_password: String,
    pub smtp_from: String,
    pub smtp_from_name: String,
    /// For the guests of the live shows. Empty: `STUN`. "none": no server.
    pub stun_url: String,
    pub turn_url: String,
    /// Empty with a password: a secret shared with the server.
    pub turn_user: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub turn_password: String,
    pub backup_enabled: bool,
    /// HHMM
    pub backup_time: i64,
    pub backup_media: bool,
    pub backup_keep: i64,
    pub backup_storage_id: i64,
    /// The whole file, not only the secrets.
    pub backup_encrypt: bool,
    pub backup_last: Option<Time>,
    /// Every change leaves for the storage as it happens: see `moments`.
    pub backup_continuous: bool,
    /// 0: the first one for backups.
    pub backup_continuous_storage: i64,
    /// How far back one can go.
    pub backup_continuous_days: i64,
    pub backup_continuous_id: String,
    pub backup_last_error: String,
    /// Opens the last one, once a week: see `trial`.
    pub backup_test: bool,
    /// Salt for the addresses of the listeners.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub secret: String,
}

impl Default for Settings {
    fn default() -> Self {
        Settings {
            setup_done: false,
            instance_name: "OpenRegia".into(),
            base_url: String::new(),
            locale: "en".into(),
            public_home: true,
            main_station_id: 0,
            main_home: false,
            trust_proxy: false,
            https_domain: String::new(),
            force_https: false,
            analytics_level: "full".into(),
            history_days: 730,
            listener_days: 365,
            sync_minutes: 5,
            bin_days: 7,
            update_check: true,
            cache_gb: 5,
            geo_auto: false,
            custom_css: String::new(),
            smtp_host: String::new(),
            smtp_port: 587,
            smtp_secure: false,
            smtp_user: String::new(),
            smtp_password: String::new(),
            smtp_from: String::new(),
            smtp_from_name: String::new(),
            stun_url: String::new(),
            turn_url: String::new(),
            turn_user: String::new(),
            turn_password: String::new(),
            backup_enabled: true,
            backup_time: 330,
            backup_media: false,
            backup_keep: 7,
            backup_storage_id: 0,
            backup_encrypt: false,
            backup_last: None,
            backup_continuous: false,
            backup_continuous_storage: 0,
            backup_continuous_days: 7,
            backup_continuous_id: String::new(),
            backup_last_error: String::new(),
            backup_test: true,
            secret: String::new(),
        }
    }
}

/// Tells a browser what address it has on the internet: free, and no sound passes through it.
const STUN: &str = "stun:stun.cloudflare.com:3478";

impl Settings {
    /// The ones that the database keeps sealed.
    pub fn secrets(&mut self) -> [(&'static str, &mut String); 3] {
        [("smtp_password", &mut self.smtp_password), ("turn_password", &mut self.turn_password), ("secret", &mut self.secret)]
    }

    /// Who tells this server its address from outside. Empty when nobody must be asked.
    pub fn stun(&self) -> &str {
        self.stun_all().split_whitespace().next().filter(|u| *u != "none").unwrap_or_default()
    }

    pub fn stun_all(&self) -> &str {
        if self.stun_url.is_empty() { STUN } else { &self.stun_url }
    }

    pub fn mail_ready(&self) -> bool {
        !self.smtp_host.is_empty() && !self.smtp_from.is_empty()
    }
}

impl App {
    pub fn settings(&self) -> Arc<Settings> {
        self.settings.load_full()
    }

    pub(crate) async fn load_settings(&self) -> Result<()> {
        match self.db.setting::<Settings>("settings").await? {
            Some(mut s) => {
                for (name, v) in s.secrets() {
                    *v = self.db.vault.read(&format!("settings.{name}"), v);
                }
                self.use_settings(s);
                self.look_for_locked().await;
                self.load_telegram().await
            }
            None => self.save_settings(Settings { secret: token(24), ..Settings::default() }).await,
        }
    }

    async fn save_settings(&self, s: Settings) -> Result<()> {
        let mut kept = s.clone();
        for (name, v) in kept.secrets() {
            *v = self.db.vault.seal(&format!("settings.{name}"), v);
        }
        self.db.put_setting("settings", &kept).await?;
        self.use_settings(s);
        Ok(())
    }

    fn use_settings(&self, s: Settings) {
        self.store.set_limit((s.cache_gb.max(0) as u64) << 30);
        self.settings.store(Arc::new(s));
        for e in self.engines() {
            e.songs_changed(); // the addresses people are given may have changed
        }
    }

    /// Changes something and leaves the rest as it is, even when two changes come together. With an error nothing changes.
    pub async fn update_settings(&self, change: impl FnOnce(&mut Settings) -> Result<()>) -> Result<()> {
        let _one = self.writing.lock().await;
        let mut s = (*self.settings()).clone();
        change(&mut s)?;
        self.save_settings(s).await
    }

    /// An absolute public address.
    pub fn url(&self, p: &str) -> String {
        format!("{}{p}", self.settings().base_url.trim_end_matches('/'))
    }

    /// A text in the language chosen for the installation.
    pub fn t(&self, id: &str, args: &[(&str, String)]) -> String {
        base::i18n::t(&self.settings().locale, id, args)
    }

    /// Writes down who did what.
    pub async fn audit(&self, user: Option<&data::User>, op: &str, class: &str, id: &str, target: &str, station: i64, changes: data::Map) {
        let name = user.map_or("", |u| if u.name.is_empty() { &u.email } else { &u.name });
        let mut l = data::AuditLog {
            operation: op.into(),
            class: if class.is_empty() { String::new() } else { base::note(class, &[]) },
            target_id: id.into(),
            target: target.into(),
            station_id: station,
            changes: Some(serde_json::Value::Object(changes)),
            user_id: user.map_or(0, |u| u.id),
            user_name: name.into(),
            ..Default::default()
        };
        if let Some(c) = data::change::now() {
            (l.change, l.access) = (c.id, c.access());
            c.said.store(true, std::sync::atomic::Ordering::Relaxed);
        }
        self.db.insert(&mut l).await.noted("the activity is not written down");
    }
}
