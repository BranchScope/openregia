//! How many people follow the station on the other platforms. A live only carries the video away, it never says who is watching: each
//! platform has to be asked, once a minute, and some of them do not tell anybody.

use crate::outside::body;
use crate::{App, Error, Noted, Result, refuse, said};
use data::{BotAccount, BotCall, LiveVideo, Time, ViewerSample};
use futures_util::future::join_all;
use regex::Regex;
use reqwest::{Client, Method, StatusCode};
use serde::Deserialize;
use serde::de::DeserializeOwned;
use std::collections::HashMap;
use std::sync::{Arc, LazyLock, Mutex};
use std::time::{Duration, Instant};

/// Seconds that a sample lasts.
const SPAN: i64 = 5 * 60;
/// Seconds after which an answer is too old to be shown.
const FRESH: f64 = 180.0;

pub(crate) const NO_KEYS: &str = "add_the_keys_to_count_the_viewers";
pub(crate) const NOT_LIVE: &str = "the_channel_is_not_live";
const HIDDEN: &str = "youtube_shows_no_public_live";
const PRIVATE: &str = "youtube_does_not_show_this_video";
pub(crate) const SILENT: &str = "this_platform_does_not_say_how_many";
pub(crate) const NO_ACCOUNT: &str = "link_a_telegram_account_to_count";
const BAD_KEYS: &str = "the_platform_refused_the_keys";
pub(crate) const NO_CHANNEL: &str = "the_channel_does_not_exist";
pub(crate) const NO_ANSWER: &str = "the_platform_does_not_answer";

/// What a platform answered last.
#[derive(Clone, Debug)]
struct Seen {
    station: i64,
    platform: String,
    name: String,
    people: Result<i64, String>,
    at: Time,
}

/// Where the station is on air right now, besides its own addresses.
#[derive(Clone, Debug, serde::Serialize)]
pub struct Away {
    /// live, call
    pub kind: &'static str,
    pub platform: String,
    pub name: String,
    pub viewers: Option<i64>,
    /// Why the viewers are not known.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub why: String,
}

/// The addresses of the platforms that have to be asked.
pub(crate) struct Places {
    pub twitch: String,
    pub twitch_tokens: String,
    pub kick: String,
    pub kick_tokens: String,
    pub youtube: String,
}

pub struct Viewers {
    http: Client,
    pub(crate) at: Places,
    now: Mutex<HashMap<(&'static str, i64), Seen>>,
    tokens: Mutex<HashMap<String, (String, Instant)>>,
    /// YouTube: the video that is live, for each live and what is written as its channel.
    lives: Mutex<HashMap<String, String>>,
    lists: Mutex<HashMap<String, String>>,
}

impl Viewers {
    pub fn new(http: Client) -> Viewers {
        Viewers {
            http,
            at: Places {
                twitch: "https://api.twitch.tv/helix/".into(),
                twitch_tokens: "https://id.twitch.tv/oauth2/token".into(),
                kick: crate::env("KICK_API", "https://api.kick.com/public/v1/"),
                kick_tokens: "https://id.kick.com/oauth/token".into(),
                youtube: crate::env("YOUTUBE_API", "https://www.googleapis.com/youtube/v3/"),
            },
            now: Default::default(),
            tokens: Default::default(),
            lives: Default::default(),
            lists: Default::default(),
        }
    }

    /// Reads JSON from a platform. Keys travel in the headers, never in the address.
    pub(crate) async fn ask<T: DeserializeOwned>(&self, how: Method, to: &str, headers: &[(&str, &str)], with: With<'_>) -> (u16, Result<T>) {
        let silent = || said!(NO_ANSWER);
        let mut r = self.http.request(how, to).timeout(Duration::from_secs(10));
        for (k, v) in headers {
            r = r.header(*k, *v);
        }
        r = match with {
            With::Nothing => r,
            With::Form(f) => {
                let f = url::form_urlencoded::Serializer::new(String::new()).extend_pairs(f).finish();
                r.header("Content-Type", "application/x-www-form-urlencoded").body(f)
            }
            With::Json(v) => r.header("Content-Type", "application/json").body(v.to_string()),
        };
        let Ok(r) = r.send().await else { return (0, Err(silent())) };
        let code = r.status();
        if [StatusCode::UNAUTHORIZED, StatusCode::FORBIDDEN, StatusCode::BAD_REQUEST].contains(&code) {
            return (code.as_u16(), Err(said!(BAD_KEYS)));
        }
        let good = code.is_success();
        let b = body(r, 1 << 20).await.ok().filter(|_| good);
        (code.as_u16(), b.and_then(|b| serde_json::from_slice(if b.is_empty() { b"null" } else { &b }).ok()).ok_or_else(silent))
    }

    /// The token that a platform gives to an application, asking for a new one when needed.
    async fn token(&self, l: &LiveVideo, tokens: &str, again: bool) -> Result<String> {
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct Given {
            access_token: String,
            expires_in: i64,
        }
        let id = format!("{} {} {}", l.platform, l.app_id, l.app_secret);
        let known = self.tokens.lock().unwrap().get(&id).filter(|t| t.1 > Instant::now()).map(|t| t.0.clone());
        if let Some(t) = known.filter(|_| !again) {
            return Ok(t);
        }
        let form = [("grant_type", "client_credentials"), ("client_id", &l.app_id), ("client_secret", &l.app_secret)];
        let r: Given = self.ask(Method::POST, tokens, &[], With::Form(&form)).await.1?;
        if r.access_token.is_empty() {
            refuse!(BAD_KEYS);
        }
        let lasts = Duration::from_secs((r.expires_in - 120).max(60) as u64);
        self.tokens.lock().unwrap().insert(id, (r.access_token.clone(), Instant::now() + lasts));
        Ok(r.access_token)
    }

    /// Makes a request with that token.
    pub(crate) async fn as_app<T: DeserializeOwned>(&self, l: &LiveVideo, tokens: &str, to: &str) -> Result<T> {
        if l.channel.is_empty() || l.app_id.is_empty() || l.app_secret.is_empty() {
            refuse!(NO_KEYS);
        }
        let mut again = false;
        loop {
            let token = format!("Bearer {}", self.token(l, tokens, again).await?);
            let (code, r) = self.ask(Method::GET, to, &[("Authorization", &token), ("Client-Id", &l.app_id)], With::Nothing).await;
            if code != 401 || again {
                return r;
            }
            again = true;
        }
    }

    pub(crate) async fn twitch(&self, l: &LiveVideo) -> Result<i64> {
        #[derive(Deserialize)]
        struct Stream {
            #[serde(default)]
            viewer_count: i64,
        }
        let r: Data<Stream> = self.as_app(l, &self.at.twitch_tokens, &format!("{}streams?user_login={}", self.at.twitch, escape(&l.channel))).await?;
        Ok(r.data.first().ok_or_else(|| said!(NOT_LIVE))?.viewer_count)
    }

    pub(crate) async fn kick(&self, l: &LiveVideo) -> Result<i64> {
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct Stream {
            is_live: bool,
            viewer_count: i64,
        }
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct Channel {
            stream: Option<Stream>,
        }
        let r: Data<Channel> = self.as_app(l, &self.at.kick_tokens, &format!("{}channels?slug={}", self.at.kick, escape(&l.channel))).await?;
        let c = r.data.into_iter().next().ok_or_else(|| said!(NO_CHANNEL))?;
        Ok(c.stream.filter(|s| s.is_live).ok_or_else(|| said!(NOT_LIVE))?.viewer_count)
    }

    /// Asks YouTube about some videos.
    async fn videos(&self, l: &LiveVideo, ids: &str) -> Result<Vec<Video>> {
        let to = format!("{}videos?part=liveStreamingDetails&id={}", self.at.youtube, escape(ids));
        Ok(self.ask::<Items<Video>>(Method::GET, &to, &[("X-Goog-Api-Key", &l.app_secret)], With::Nothing).await.1?.items)
    }

    /// Looks for the live among the latest videos of the channel, then follows that video: one or two requests a minute, out of the ten
    /// thousand a day that YouTube gives for free.
    pub(crate) async fn youtube(&self, l: &LiveVideo) -> Result<i64> {
        if l.channel.is_empty() || l.app_secret.is_empty() {
            refuse!(NO_KEYS);
        }
        let key = youtube_key(l);
        let known = self.lives.lock().unwrap().get(&key).cloned();
        let list = self.lists.lock().unwrap().get(&l.channel).cloned();
        // The name of a channel can look like the one of a video.
        let maybe = VIDEO.is_match(&l.channel);
        let mut there = false; // YouTube shows it: a private video is as good as missing
        if let Some(id) = known.or_else(|| maybe.then(|| l.channel.clone())) {
            let v = self.videos(l, &id).await?;
            there = !v.is_empty();
            if let Some(v) = v.iter().find(|v| v.on_air()) {
                return Ok(v.people());
            }
        }
        let hdr = [("X-Goog-Api-Key", &*l.app_secret)];
        let list = match list {
            Some(x) => x,
            None => {
                let mut id = l.channel.clone();
                if !CHANNEL.is_match(&id) {
                    #[derive(Deserialize)]
                    struct Found {
                        id: String,
                    }
                    let to = format!("{}channels?part=id&forHandle={}", self.at.youtube, escape(&id));
                    let r: Items<Found> = self.ask(Method::GET, &to, &hdr, With::Nothing).await.1?;
                    id = match r.items.into_iter().next() {
                        Some(f) if CHANNEL.is_match(&f.id) => f.id,
                        None if maybe && !there => refuse!(PRIVATE),
                        None if maybe => refuse!(NOT_LIVE),
                        _ => refuse!(NO_CHANNEL),
                    };
                }
                format!("UU{}", &id[2..]) // the uploads of a channel, where its lives are too
            }
        };
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct Details {
            #[serde(rename = "videoId")]
            id: String,
        }
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct Upload {
            #[serde(rename = "contentDetails")]
            details: Details,
        }
        let to = format!("{}playlistItems?part=contentDetails&maxResults=15&playlistId={list}", self.at.youtube);
        let ids: Vec<String> = match self.ask::<Items<Upload>>(Method::GET, &to, &hdr, With::Nothing).await {
            (404, _) => refuse!(HIDDEN), // nothing published yet
            (_, r) => r?.items.into_iter().map(|x| x.details.id).collect(),
        };
        let v = if ids.is_empty() { vec![] } else { self.videos(l, &ids.join(",")).await? };
        let v = v.iter().find(|v| v.on_air());
        self.lists.lock().unwrap().insert(l.channel.clone(), list);
        let mut lives = self.lives.lock().unwrap();
        match v {
            Some(v) => {
                lives.insert(key, v.id.clone());
                Ok(v.people())
            }
            None => {
                lives.remove(&key);
                Err(said!(HIDDEN))
            }
        }
    }

    /// The video of YouTube where a live is, once it has been counted.
    pub(crate) fn youtube_live(&self, l: &LiveVideo) -> String {
        self.lives.lock().unwrap().get(&youtube_key(l)).cloned().unwrap_or_else(|| l.channel.clone())
    }

    /// The token of an application, for what is not a question.
    pub(crate) async fn app_token(&self, l: &LiveVideo) -> Result<String> {
        self.token(l, &self.at.kick_tokens, false).await
    }
}

/// What goes with a question.
pub(crate) enum With<'a> {
    Nothing,
    Form(&'a [(&'a str, &'a str)]),
    Json(&'a serde_json::Value),
}

#[derive(Deserialize)]
#[serde(default, bound = "T: Deserialize<'de>")]
pub(crate) struct Data<T> {
    pub data: Vec<T>,
}

impl<T> Default for Data<T> {
    fn default() -> Self {
        Data { data: vec![] }
    }
}

#[derive(Deserialize)]
#[serde(default, bound = "T: Deserialize<'de>")]
pub(crate) struct Items<T> {
    pub items: Vec<T>,
}

impl<T> Default for Items<T> {
    fn default() -> Self {
        Items { items: vec![] }
    }
}

#[derive(Default, Deserialize)]
#[serde(default)]
pub(crate) struct Video {
    pub id: String,
    #[serde(rename = "liveStreamingDetails")]
    pub live: Option<Streaming>,
}

#[derive(Default, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub(crate) struct Streaming {
    actual_start_time: String,
    actual_end_time: String,
    /// Missing with nobody watching, or when the owner hides it.
    concurrent_viewers: String,
    pub active_live_chat_id: String,
}

impl Video {
    fn on_air(&self) -> bool {
        self.live.as_ref().is_some_and(|l| !l.actual_start_time.is_empty() && l.actual_end_time.is_empty())
    }

    fn people(&self) -> i64 {
        self.live.as_ref().and_then(|l| l.concurrent_viewers.parse().ok()).unwrap_or_default()
    }
}

static VIDEO: LazyLock<Regex> = LazyLock::new(|| Regex::new("^[A-Za-z0-9_-]{11}$").unwrap());
static CHANNEL: LazyLock<Regex> = LazyLock::new(|| Regex::new("^UC[A-Za-z0-9_-]{22}$").unwrap());

fn youtube_key(l: &LiveVideo) -> String {
    format!("{} {}", l.id, l.channel)
}

pub(crate) fn escape(s: &str) -> String {
    url::form_urlencoded::byte_serialize(s.as_bytes()).collect()
}

/// Accepts the name of a channel or its address, the way people copy it from the browser.
pub(crate) fn clean_channel(platform: &str, s: &str) -> String {
    let mut s = s.trim().to_string();
    let youtube = platform == "youtube";
    let whole = if s.contains("://") || !s.contains('/') { s.clone() } else { format!("https://{s}") };
    if let Some(u) = url::Url::parse(&whole).ok().filter(|u| u.has_host()) {
        if let Some((_, v)) = u.query_pairs().find(|(k, v)| youtube && k == "v" && !v.is_empty()) {
            return v.into_owned();
        }
        let mut parts = u.path().split('/').filter(|p| !p.is_empty());
        let Some(first) = parts.next() else { return String::new() };
        let inside = youtube && ["channel", "live", "c", "user", "shorts", "video", "embed"].contains(&first);
        s = parts.next().filter(|_| inside).unwrap_or(first).into();
    }
    if !youtube {
        return s.trim_start_matches('@').to_lowercase();
    }
    if !s.is_empty() && !CHANNEL.is_match(&s) && !VIDEO.is_match(&s) && !s.starts_with('@') {
        s.insert(0, '@');
    }
    s
}

/// Where a live goes on Telegram: the key that it gives begins with the number of the channel.
pub(crate) fn telegram_chat(l: &LiveVideo) -> String {
    static KEY: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"^(\d{5,16}):").unwrap());
    KEY.captures(&l.key).map(|m| format!("-100{}", &m[1])).unwrap_or_default()
}

impl App {
    /// Asks every platform where the station is on air, and keeps the answers for the statistics.
    pub(crate) async fn sample_viewers(self: &Arc<Self>) {
        let now = Time::now().unix();
        let span = Time::from_unix(now - now.rem_euclid(SPAN));
        let all = join_all(self.engines().into_iter().filter(|e| e.running() || e.tv_is_on()).map(|e| async move {
            let mut out = vec![];
            for l in e.live_ones().await {
                let people = self.count_live(&l).await.map_err(|e| e.pack());
                out.push((("live", l.id), Seen { station: e.id, platform: l.platform, name: l.name, people, at: Time::now() }));
            }
            for c in e.calls().await.iter() {
                if let Some((platform, n)) = self.count_call(c).await {
                    out.push((("call", c.id), Seen { station: e.id, platform, name: c.title.clone(), people: Ok(n), at: Time::now() }));
                }
            }
            if e.tv_is_on() {
                out.push((("tv", e.id), Seen { station: e.id, platform: "tv".into(), name: String::new(), people: Ok(e.tv_watching()), at: Time::now() }));
            }
            let mut rows = vec![];
            for ((kind, id), s) in &out {
                if let Ok(n) = s.people {
                    rows.push(sample(e.id, kind, *id, span, &s.platform, &s.name, n));
                }
            }
            if !rows.is_empty() {
                // Everybody together, for the peak: the busiest moment of each place is not the same for all.
                let total: i64 = rows.iter().map(|r| r.max).sum::<i64>() + self.hub.count(e.id).total;
                rows.push(sample(e.id, "all", 0, span, "", "", total));
            }
            for r in &rows {
                self.add_sample(r).await.noted("the viewers");
            }
            out
        }))
        .await;
        *self.viewers.now.lock().unwrap() = all.into_iter().flatten().collect();
    }

    async fn add_sample(&self, s: &ViewerSample) -> Result<()> {
        self.db
            .run(
                "INSERT INTO viewer_samples (station_id, kind, ref_id, moment, platform, name, max, avg, samples) VALUES ($1, $2, $3, $4, $5, $6, $7, $8::float8, 1)
                 ON CONFLICT (station_id, kind, ref_id, moment) DO UPDATE SET max = GREATEST(viewer_samples.max, excluded.max), name = excluded.name,
                 avg = (viewer_samples.avg * viewer_samples.samples + excluded.avg) / (viewer_samples.samples + 1), samples = viewer_samples.samples + 1",
                &[&s.station_id, &s.kind, &s.ref_id, &s.moment, &s.platform, &s.name, &s.max, &s.avg],
            )
            .await?;
        Ok(())
    }

    /// How many people watch one of the lives or of the calls right now, and why it is not known.
    pub fn watching(&self, kind: &'static str, id: i64) -> (Option<i64>, String) {
        match self.viewers.now.lock().unwrap().get(&(kind, id)).filter(|v| v.at.ago() < FRESH).map(|v| v.people.clone()) {
            Some(Ok(n)) => (Some(n), String::new()),
            Some(Err(why)) => (None, why),
            None => (None, String::new()),
        }
    }

    /// Where a station is on air right now, besides its own addresses.
    pub fn elsewhere(&self, station: i64) -> Vec<Away> {
        let now = self.viewers.now.lock().unwrap();
        let mut out: Vec<Away> = now
            .iter()
            .filter(|(_, v)| v.station == station && v.at.ago() < FRESH)
            .map(|((kind, _), v)| Away {
                kind,
                platform: v.platform.clone(),
                name: v.name.clone(),
                viewers: v.people.clone().ok(),
                why: v.people.clone().err().unwrap_or_default(),
            })
            .collect();
        out.sort_by(|x, y| (&x.platform, &x.name).cmp(&(&y.platform, &y.name)));
        out
    }

    /// Asks the bots how many people are in a call, without counting them.
    async fn count_call(&self, c: &BotCall) -> Option<(String, i64)> {
        let b = self.db.get::<BotAccount>(c.account_id).await.ok()??;
        let r = self.bots.report(c.account_id)?;
        let x = r.calls.get(&c.id.to_string()).filter(|x| x.status == "on_air")?;
        Some((b.kind, x.people?))
    }

    async fn count_live(&self, l: &LiveVideo) -> Result<i64> {
        match &*l.platform {
            "telegram" => self.count_telegram(l).await,
            "twitch" => self.viewers.twitch(l).await,
            "youtube" => self.viewers.youtube(l).await,
            "kick" => self.viewers.kick(l).await,
            _ => Err(said!(SILENT)),
        }
    }

    pub(crate) async fn count_telegram(&self, l: &LiveVideo) -> Result<i64> {
        let chat = telegram_chat(l);
        if chat.is_empty() {
            refuse!(SILENT);
        }
        let accounts = self.db.all::<BotAccount>("WHERE station_id = $1 AND kind = 'telegram' AND is_enabled AND session <> ''", &[&l.station_id]).await?;
        if accounts.is_empty() || !self.bots_on() {
            refuse!(NO_ACCOUNT);
        }
        for b in accounts {
            match self.bots.report(b.id).and_then(|r| r.watching.get(&chat).copied()) {
                Some(n) if n >= 0 => return Ok(n),
                Some(_) => refuse!(NOT_LIVE),
                None => {}
            }
        }
        Err(said!("the_account_is_not_in_the_group"))
    }
}

fn sample(station: i64, kind: &str, id: i64, moment: Time, platform: &str, name: &str, n: i64) -> ViewerSample {
    ViewerSample {
        station_id: station,
        kind: kind.into(),
        ref_id: id,
        moment,
        platform: platform.into(),
        name: name.into(),
        max: n,
        avg: n as f64,
        samples: 1,
        ..Default::default()
    }
}

/// Whether an error says that one thing.
pub(crate) fn is(e: &Error, id: &str) -> bool {
    matches!(e, Error::Said(m) if m.id == id)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::platforms::check_live_video;
    use std::sync::atomic::{AtomicUsize, Ordering};
    use tokio::io::{AsyncBufReadExt, AsyncReadExt, AsyncWriteExt, BufReader};

    type Say = Arc<Mutex<dyn FnMut(&url::Url, &HashMap<String, String>, &str) -> (u16, String) + Send>>;

    /// All the platforms, played by this function.
    async fn platforms(say: Say) -> (Viewers, Arc<AtomicUsize>) {
        let l = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
        let at = format!("http://{}", l.local_addr().unwrap());
        let (asked, n) = (Arc::new(AtomicUsize::new(0)), Arc::new(AtomicUsize::new(0)));
        let count = asked.clone();
        tokio::spawn(async move {
            loop {
                let (c, _) = l.accept().await.unwrap();
                let (say, n) = (say.clone(), count.clone());
                tokio::spawn(async move {
                    let mut c = BufReader::new(c);
                    let (mut first, mut head) = (String::new(), HashMap::new());
                    c.read_line(&mut first).await.unwrap();
                    loop {
                        let mut s = String::new();
                        c.read_line(&mut s).await.unwrap();
                        let Some((k, v)) = s.trim().split_once(": ") else { break };
                        head.insert(k.to_lowercase(), v.to_string());
                    }
                    let mut b = vec![0; head.get("content-length").map_or(0, |n| n.parse().unwrap())];
                    c.read_exact(&mut b).await.unwrap();
                    let u = url::Url::parse(&format!("http://x{}", first.split(' ').nth(1).unwrap())).unwrap();
                    assert!(!u.as_str().contains("s3cret"), "a key in the address: {u}");
                    n.fetch_add(1, Ordering::Relaxed);
                    let (code, s) = say.lock().unwrap()(&u, &head, std::str::from_utf8(&b).unwrap());
                    c.write_all(format!("HTTP/1.1 {code} x\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{s}", s.len()).as_bytes()).await.unwrap();
                });
            }
        });
        drop(n);
        let mut v = Viewers::new(Client::new());
        v.at = Places {
            twitch: format!("{at}/helix/"),
            twitch_tokens: format!("{at}/token"),
            kick: format!("{at}/v1/"),
            kick_tokens: format!("{at}/token"),
            youtube: format!("{at}/yt/"),
        };
        (v, asked)
    }

    fn live(platform: &str, channel: &str) -> LiveVideo {
        LiveVideo { id: 7, platform: platform.into(), key: "k".into(), channel: channel.into(), app_id: "app".into(), app_secret: "s3cret".into(), ..Default::default() }
    }

    #[tokio::test]
    async fn people_on_twitch() {
        let now = Arc::new(Mutex::new(("old", r#"{"data":[{"type":"live","viewer_count":37}]}"#)));
        let it = now.clone();
        let (v, asked) = platforms(Arc::new(Mutex::new(move |u: &url::Url, h: &HashMap<String, String>, form: &str| {
            let (token, streams) = *it.lock().unwrap();
            if u.path() == "/token" {
                let good = form.contains("client_secret=s3cret");
                return if good { (200, format!(r#"{{"access_token":"{token}","expires_in":5000000}}"#)) } else { (400, "{}".into()) };
            }
            assert!(u.query().unwrap().contains("user_login=radiolina"), "{u}");
            if h["authorization"] != format!("Bearer {token}") || h["client-id"] != "app" { (401, "{}".into()) } else { (200, streams.into()) }
        })))
        .await;
        let mut l = live("twitch", "https://www.twitch.tv/RadioLina?x=1");
        check_live_video(&mut l).unwrap();
        assert_eq!(l.channel, "radiolina");
        assert_eq!((v.twitch(&l).await.unwrap(), v.twitch(&l).await.unwrap()), (37, 37));
        assert_eq!(asked.load(Ordering::Relaxed), 3, "the token has to be kept");
        now.lock().unwrap().0 = "new"; // the platform forgot the first one
        assert_eq!(v.twitch(&l).await.unwrap(), 37);
        now.lock().unwrap().1 = r#"{"data":[]}"#;
        assert!(is(&v.twitch(&l).await.unwrap_err(), NOT_LIVE));
        l.app_secret = "wrong".into();
        assert!(is(&v.twitch(&l).await.unwrap_err(), BAD_KEYS));
        l.app_secret.clear();
        assert!(is(&v.twitch(&l).await.unwrap_err(), NO_KEYS));
    }

    #[tokio::test]
    async fn people_on_kick() {
        let now = Arc::new(Mutex::new(r#"{"is_live":true,"viewer_count":12}"#));
        let it = now.clone();
        let (v, _) = platforms(Arc::new(Mutex::new(move |u: &url::Url, _: &HashMap<String, String>, _: &str| match u.path() {
            "/token" => (200, r#"{"access_token":"x","expires_in":3600,"token_type":"Bearer"}"#.into()),
            _ => (200, format!(r#"{{"data":[{{"slug":"radiolina","stream":{}}}],"message":"OK"}}"#, it.lock().unwrap())),
        })))
        .await;
        let l = live("kick", "radiolina");
        assert_eq!(v.kick(&l).await.unwrap(), 12);
        *now.lock().unwrap() = r#"{"is_live":false,"viewer_count":0}"#;
        assert!(is(&v.kick(&l).await.unwrap_err(), NOT_LIVE));
    }

    #[tokio::test]
    async fn people_on_youtube() {
        const ID: &str = "UCabcdefghijklmnopqrstuv";
        let on = r#"{"id":"live0000001","liveStreamingDetails":{"actualStartTime":"2026-12-30T00:00:00Z","concurrentViewers":"254"}}"#;
        let now = Arc::new(Mutex::new((on, vec![])));
        let it = now.clone();
        let (v, asked) = platforms(Arc::new(Mutex::new(move |u: &url::Url, h: &HashMap<String, String>, _: &str| {
            let q: HashMap<_, _> = u.query_pairs().into_owned().collect();
            let q = |k: &str| q.get(k).cloned().unwrap_or_default();
            let r = match u.path() {
                _ if h["x-goog-api-key"] != "s3cret" => return (400, "{}".into()),
                "/yt/channels" if q("forHandle") == "@radiolina" => format!(r#"{{"items":[{{"id":"{ID}"}}]}}"#),
                "/yt/playlistItems" if q("playlistId") == format!("UU{}", &ID[2..]) => {
                    r#"{"items":[{"contentDetails":{"videoId":"old00000001"}},{"contentDetails":{"videoId":"live0000001"}}]}"#.into()
                }
                "/yt/videos" => {
                    let mut i = it.lock().unwrap();
                    i.1.push(q("id"));
                    format!(r#"{{"items":[{{"id":"old00000001"}},{}]}}"#, i.0)
                }
                _ => r#"{"items":[]}"#.into(),
            };
            (200, r)
        })))
        .await;
        let mut l = live("youtube", "youtube.com/@radiolina/live");
        check_live_video(&mut l).unwrap();
        assert_eq!((&*l.channel, &*l.app_id), ("@radiolina", ""));
        for _ in 0..3 {
            assert_eq!(v.youtube(&l).await.unwrap(), 254);
        }
        assert_eq!(asked.load(Ordering::Relaxed), 5); // handle, uploads, videos, then only the video
        now.lock().unwrap().0 = r#"{"id":"live0000001","liveStreamingDetails":{"actualStartTime":"2026-12-30T00:00:00Z"}}"#;
        assert_eq!(v.youtube(&l).await.unwrap(), 0, "nobody watching is zero");
        now.lock().unwrap().0 = r#"{"id":"live0000001","liveStreamingDetails":{"actualStartTime":"2026-12-30T00:00:00Z","actualEndTime":"2026-12-30T01:00:00Z"}}"#;
        assert!(is(&v.youtube(&l).await.unwrap_err(), HIDDEN)); // over, or unlisted: it says to paste the link
        now.lock().unwrap().0 = on;
        assert_eq!(v.youtube(&l).await.unwrap(), 254);
        l.channel = "https://youtu.be/hidden00001".into(); // the link of another live, pasted in place of the channel
        check_live_video(&mut l).unwrap();
        now.lock().unwrap().1.clear();
        let _ = v.youtube(&l).await;
        assert_eq!(now.lock().unwrap().1[0], "hidden00001", "it still looks at the live of before");
    }

    #[test]
    fn names_of_channels() {
        for (p, s, want) in [
            ("twitch", "RadioLina", "radiolina"),
            ("twitch", "https://m.twitch.tv/radiolina/", "radiolina"),
            ("kick", "@Lina", "lina"),
            ("kick", "kick.com/lina", "lina"),
            ("youtube", "radiolinafm", "radiolinafm"),
            ("youtube", "@radiolinafm", "@radiolinafm"),
            ("youtube", "lina", "@lina"),
            ("youtube", "https://www.youtube.com/channel/UCabcdefghijklmnopqrstuv", "UCabcdefghijklmnopqrstuv"),
            ("youtube", "https://www.youtube.com/watch?v=abcdefghijk&t=3", "abcdefghijk"),
            ("youtube", "https://youtu.be/abcdefghijk", "abcdefghijk"),
            ("youtube", "https://www.youtube.com/live/abcdefghijk?si=1", "abcdefghijk"),
            ("youtube", "https://studio.youtube.com/video/abcdefghijk/livestreaming", "abcdefghijk"),
            ("youtube", "", ""),
        ] {
            assert_eq!(clean_channel(p, s), want, "{p} {s}");
        }
    }

    #[test]
    fn where_telegram_is() {
        for (k, want) in [("1234567890:AbC_d-1", "-1001234567890"), ("abc:1", ""), ("", ""), ("12:x", "")] {
            assert_eq!(telegram_chat(&LiveVideo { key: k.into(), ..Default::default() }), want, "{k}");
        }
    }
}
