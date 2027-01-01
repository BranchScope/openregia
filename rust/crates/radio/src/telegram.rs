//! The remote control: a Telegram bot of yours, which talks in private with the people who work at the station. Whoever connects can do
//! there what their account may do here. What the bot says is in the API (`remote`).

use crate::{App, Error, Noted, Result, can_station, either, other, refuse, said};
use data::{DjChat, TelegramChat};
use regex::Regex;
use serde::de::DeserializeOwned;
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use std::path::Path;
use std::sync::LazyLock;
use std::time::Duration;
use tokio::io::AsyncWriteExt;
use tokio::sync::watch;

/// The remote control as it is kept in the settings.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Bot {
    /// Empty: there is none.
    pub token: String,
    /// The username, without @.
    pub name: String,
}

pub(crate) struct Telegram(watch::Sender<Bot>);

impl Default for Telegram {
    fn default() -> Self {
        Telegram(watch::Sender::new(Bot::default()))
    }
}

pub fn api() -> &'static str {
    static API: LazyLock<String> = LazyLock::new(|| crate::env("TELEGRAM_API", "https://api.telegram.org").trim_end_matches('/').into());
    &API
}

#[derive(Deserialize)]
struct Answer {
    #[serde(default)]
    ok: bool,
    #[serde(default)]
    description: String,
    #[serde(default)]
    result: Value,
}

impl App {
    pub fn telegram_bot(&self) -> Bot {
        self.telegram.0.borrow().clone()
    }

    /// Hears when somebody chooses another bot.
    pub fn bot_changes(&self) -> watch::Receiver<Bot> {
        self.telegram.0.subscribe()
    }

    pub fn has_telegram(&self) -> bool {
        !self.telegram.0.borrow().token.is_empty()
    }

    pub fn telegram_name(&self) -> String {
        self.telegram_bot().name
    }

    pub(crate) async fn load_telegram(&self) -> Result<()> {
        let mut b = self.db.setting::<Bot>("telegram").await?.unwrap_or_default();
        b.token = self.db.vault.read("telegram.token", &b.token);
        if vault::locked(&b.token) {
            b.token.clear();
        }
        self.telegram.0.send_if_modified(|old| std::mem::replace(old, b.clone()) != b);
        Ok(())
    }

    /// Checks a token and keeps it. An empty one turns the remote control off.
    pub async fn set_telegram_bot(&self, token: &str) -> Result<()> {
        static SHAPE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"^\d{5,20}:[A-Za-z0-9_-]{20,80}$").unwrap());
        #[derive(Deserialize)]
        struct Me {
            #[serde(default)]
            username: String,
        }
        let mut b = Bot { token: token.trim().into(), name: String::new() };
        if !b.token.is_empty() {
            if !SHAPE.is_match(&b.token) {
                refuse!("the_bot_token_is_wrong");
            }
            b.name = self.telegram::<Me>(&b, "getMe", json!({})).await?.username;
        }
        self.db.put_setting("telegram", &Bot { token: self.db.vault.seal("telegram.token", &b.token), name: b.name.clone() }).await?;
        if self.telegram_name() != b.name {
            // A bot can only write to who wrote to it first.
            self.db.run("DELETE FROM telegram_chats", &[]).await?;
            self.db.run("DELETE FROM dj_chats", &[]).await?;
        }
        self.telegram.0.send_replace(b);
        Ok(())
    }

    /// Calls the Bot API. The token never ends up in an error, and so never in the logs.
    pub async fn telegram<T: DeserializeOwned>(&self, b: &Bot, method: &str, what: Value) -> Result<T> {
        self.may_leave()?;
        let r = self.http.patient.post(format!("{}/bot{}/{method}", api(), b.token)).timeout(Duration::from_secs(75)).json(&what).send();
        let r = r.await.map_err(|e| match Error::from(e.without_url()) {
            e @ Error::Network(_) => e,
            e => Error::Busy(e.to_string()),
        })?;
        let code = r.status();
        let raw = crate::outside::body(r, 8 << 20).await?;
        let a = serde_json::from_slice(&raw).unwrap_or(Answer { ok: false, description: String::new(), result: Value::Null });
        match code.as_u16() {
            _ if a.ok => Ok(serde_json::from_value(a.result)?),
            401 | 404 => Err(said!("the_bot_token_is_wrong")),
            409 => Err(other("another program reads the messages of this bot")),
            403 => Err(Error::Gone),
            n => {
                let why = format!("Telegram: {}", either(&a.description, code.as_str()));
                Err(if n == 429 || n >= 500 { Error::Busy(why) } else { other(why) })
            }
        }
    }

    /// Downloads what somebody sent to the bot. Telegram stops at 20 MB.
    pub async fn telegram_file(&self, b: &Bot, id: &str, to: &Path) -> Result<()> {
        #[derive(Deserialize)]
        struct File {
            #[serde(default)]
            file_path: String,
        }
        let f: File = self.telegram(b, "getFile", json!({"file_id": id})).await?;
        let r = self.http.patient.get(format!("{}/file/bot{}/{}", api(), b.token, f.file_path)).timeout(Duration::from_secs(120)).send().await;
        let mut r = r.ok().filter(|r| r.status() == 200).ok_or_else(|| said!("the_platform_does_not_answer"))?;
        let (mut out, mut left) = (tokio::fs::File::create(to).await?, 25usize << 20);
        while let Some(b) = r.chunk().await.map_err(|_| said!("the_platform_does_not_answer"))? {
            out.write_all(&b[..b.len().min(left)]).await?;
            left = left.saturating_sub(b.len());
        }
        Ok(out.flush().await?)
    }

    /// Who wants to know what happens at a station, with the language they speak.
    pub(crate) async fn chats_of(&self, station: i64, action: &str) -> Result<Vec<(TelegramChat, String)>> {
        let mut out = vec![];
        for c in self.db.all::<TelegramChat>("WHERE alerts ORDER BY id", &[]).await? {
            if let Ok(Some(u)) = self.user_by_id(c.user_id).await
                && can_station(&u, station, action)
            {
                let lang = either(&u.locale, &c.locale).into();
                out.push((c, lang));
            }
        }
        Ok(out)
    }

    /// Writes to one of them. A chat that was closed is forgotten.
    pub(crate) async fn write_to(&self, c: &TelegramChat, text: &str) -> Result<()> {
        let r = self.telegram::<Value>(&self.telegram_bot(), "sendMessage", json!({"chat_id": c.chat_id, "text": text})).await;
        if matches!(r, Err(Error::Gone)) {
            self.db.delete::<TelegramChat>(c.id).await.noted("a chat that was closed");
        }
        r.map(|_| ())
    }

    /// Writes to the people of a station who want to know, each in their own language. It returns at once. A notice is written once: when the
    /// line is down it must not get lost.
    pub async fn tell(&self, station: i64, action: &'static str, text: impl Fn(&str) -> String + Send + 'static) {
        if !self.has_telegram() {
            return;
        }
        let me = self.arc();
        tokio::spawn(async move {
            let who = me.chats_of(station, action).await.noted("the chats of the remote control").unwrap_or_default();
            me.tell_all(who, text).await;
        });
    }

    pub(crate) async fn tell_all(&self, mut who: Vec<(TelegramChat, String)>, text: impl Fn(&str) -> String) {
        for wait in [0, 15, 120] {
            if who.is_empty() {
                return;
            }
            tokio::time::sleep(Duration::from_secs(wait)).await;
            let mut left = vec![];
            for (c, lang) in who {
                let text = text(&lang);
                if self.write_to(&c, &text).await.is_err_and(|e| matches!(e, Error::Network(_) | Error::Busy(_))) {
                    left.push((c, lang));
                }
            }
            who = left;
        }
        if !who.is_empty() {
            tracing::warn!(people = who.len(), "a notice on Telegram did not get through");
        }
    }

    /// Writes to a DJ. A chat that was closed is forgotten.
    pub async fn tell_dj(&self, c: &DjChat, text: &str) {
        let what = json!({"chat_id": c.chat_id, "text": text});
        if matches!(self.telegram::<Value>(&self.telegram_bot(), "sendMessage", what).await, Err(Error::Gone)) {
            self.db.delete::<DjChat>(c.id).await.noted("a chat that was closed");
        }
    }
}
