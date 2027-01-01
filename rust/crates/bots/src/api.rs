//! How this program talks with OpenRegia.

use reqwest::header::{HeaderMap, HeaderValue};
use serde::Serialize;
use serde_json::{Value, json};
use std::path::PathBuf;
use std::time::Duration;

pub const AGENT: &str = "OpenRegia-Bots";
pub type Wrong = crate::onnx::Wrong;

pub struct Api {
    pub http: reqwest::Client,
    base: String,
    token: PathBuf,
}

impl Api {
    pub fn new(base: String, token: PathBuf) -> Result<Self, Wrong> {
        Ok(Self { http: reqwest::Client::builder().user_agent(AGENT).connect_timeout(Duration::from_secs(6)).build()?, base, token })
    }

    fn headers(&self) -> Result<HeaderMap, Wrong> {
        let t = std::fs::read_to_string(&self.token)?; // OpenRegia may write a new one at any time
        Ok(HeaderMap::from_iter([("x-bots-token".parse()?, HeaderValue::from_str(t.trim())?), ("x-openregia".parse()?, HeaderValue::from_static("1"))]))
    }

    pub async fn post(&self, path: &str, body: &impl Serialize) -> Result<Value, Wrong> {
        let r = self.http.post(format!("{}{path}", self.base)).headers(self.headers()?).json(body).timeout(Duration::from_secs(20)).send().await?;
        if r.status() != 200 {
            return Err(format!("answer {}", r.status().as_u16()).into());
        }
        Ok(r.json().await?)
    }

    /// A text read aloud, or what went wrong.
    pub async fn spoke(&self, id: u64, sound: Vec<u8>, wrong: &str) -> Result<(), Wrong> {
        let r = self.http.post(format!("{}/api/bots/speech/{id}", self.base)).headers(self.headers()?).body(sound).timeout(Duration::from_secs(60));
        let r = if wrong.is_empty() { r } else { r.query(&[("error", wrong)]) };
        r.send().await?.error_for_status()?;
        Ok(())
    }

    /// Hands a command written in a chat to OpenRegia, which decides and answers with the text to show.
    pub async fn command(&self, account: i64, name: &str, place: &str, title: &str) -> Result<String, Wrong> {
        let r = self.post("/api/bots/command", &json!({"account": account, "command": name, "place": place, "title": title})).await?;
        Ok(r["text"].as_str().unwrap_or_default().into())
    }

    /// The public address of the station if it can be reached from here, otherwise the internal one.
    pub async fn pick(&self, url: &str, fallback: &str) -> String {
        for u in [url, fallback] {
            if tokio::time::timeout(Duration::from_secs(6), self.http.get(u).send()).await.is_ok_and(|r| r.is_ok_and(|r| r.status() == 200)) {
                return u.into();
            }
        }
        fallback.into()
    }
}
