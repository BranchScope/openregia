//! The integrations of a station: whom to tell about what happens on air, and how each service wants to hear it.

use crate::now::NowPlaying;
use crate::{App, Result, hash_token, refuse, said};
use base::i18n;
use base::note;
use data::{Show, Time, Webhook};
use futures_util::{StreamExt, TryStreamExt};
use regex::Regex;
use reqwest::Method;
use reqwest::multipart::{Form, Part};
use serde::Serialize;
use serde::de::DeserializeOwned;
use serde_json::{Value, json};
use std::collections::{BTreeMap, HashMap};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, LazyLock, Mutex};
use std::time::Duration;

#[derive(Clone, Debug, Default, Serialize)]
pub struct WebhookField {
    pub key: &'static str,
    pub label: String,
    /// text, password, textarea, url
    pub r#type: &'static str,
    pub required: bool,
    pub default: String,
    pub help: String,
}

#[derive(Clone, Debug, Default, Serialize)]
pub struct WebhookType {
    pub r#type: &'static str,
    pub name: String,
    pub description: String,
    pub fields: Vec<WebhookField>,
    /// Empty: all.
    pub triggers: Vec<&'static str>,
}

pub(crate) const TRIGGERS: [(&str, &str); 13] = [
    ("song_changed", "the_track_on_air_changes"),
    ("song_changed_live", "the_track_changes_during_a_live"),
    ("listener_gained", "a_listener_connects"),
    ("listener_lost", "a_listener_leaves"),
    ("live_connect", "a_dj_goes_live"),
    ("live_disconnect", "a_dj_ends_the_live_show"),
    ("station_online", "the_station_goes_on_air"),
    ("station_offline", "the_station_stops"),
    ("silence", "long_silence_on_air"),
    ("silence_end", "audio_is_back_after_a_silence"),
    ("request", "a_track_request_arrives"),
    ("message", "a_message_for_the_studio_arrives"),
    ("show_soon", "a_show_is_about_to_start"),
];

/// What happens on air, and how it is said.
pub fn triggers() -> Vec<(&'static str, String)> {
    TRIGGERS.iter().map(|(t, id)| (*t, note(id, &[]))).collect()
}

pub static WEBHOOK_TYPES: LazyLock<Vec<WebhookType>> = LazyLock::new(|| {
    let id = |s: &str| note(s, &[]);
    let f = |key, label: &str, r#type, required| WebhookField { key, label: note(label, &[]), r#type, required, ..Default::default() };
    let usual = id("now_playing_on_station_name_now");
    let text =
        |default: &str| WebhookField { default: default.into(), help: note("you_can_use_now_title_now", &[]), ..f("message", "message_text_to_send", "textarea", true) };
    let says = |label: &str, x: WebhookField| WebhookField { label: label.into(), ..x };
    let from = |default: &str, x: WebhookField| WebhookField { default: default.into(), ..x };
    let t =
        |r#type, name: &str, about: &str, fields: Vec<WebhookField>| WebhookType { r#type, name: name.into(), description: note(about, &[]), fields, triggers: vec![] };
    let only = |when, x: WebhookType| WebhookType { triggers: vec![when], ..x };
    let hook = || f("url", "webhook_address", "url", true);
    vec![
        t(
            "generic",
            &id("generic_webhook"),
            "sends_whats_on_air_in_json",
            vec![f("url", "address", "url", true), f("username", "user_optional", "text", false), f("password", "password_optional", "password", false)],
        ),
        t(
            "email",
            "Email",
            "notifies_one_or_more_people",
            vec![f("to", "recipients_separated_by_commas", "text", true), from("{{station.name}}: {{event}}", f("subject", "subject", "text", true)), text(&usual)],
        ),
        t(
            "telegram",
            "Telegram",
            "posts_in_a_telegram_chat_group",
            vec![
                WebhookField { help: id("botfather_creates_it"), ..f("token", "bot_token", "password", true) },
                f("chat_id", "chat_id_or_channel", "text", true),
                text(&usual),
            ],
        ),
        t("discord", "Discord", "posts_in_a_discord_channel", vec![hook(), text(&usual)]),
        t("slack", "Slack", "posts_in_a_slack_channel", vec![hook(), text(&usual)]),
        t(
            "ntfy",
            "ntfy",
            "a_notification_on_your_phone_useful",
            vec![from("https://ntfy.sh/", f("url", "topic_address", "url", true)), f("token", "token_optional", "password", false), text("{{station.name}}: {{event}}")],
        ),
        t("groupme", "GroupMe", "posts_in_a_groupme_group", vec![f("bot_id", "bot_id", "text", true), text(&usual)]),
        t(
            "mastodon",
            "Mastodon",
            "publishes_a_post_from_your_account",
            vec![
                from("https://mastodon.social", f("instance", "instance_address", "url", true)),
                f("token", "access_token", "password", true),
                from("unlisted", f("visibility", "visibility_public_unlisted_private", "text", false)),
                text(&usual),
            ],
        ),
        t(
            "bluesky",
            "Bluesky",
            "publishes_a_post_from_your_account",
            vec![f("handle", "username", "text", true), f("app_password", "app_password", "password", true), text(&usual)],
        ),
        only(
            "song_changed",
            t(
                "tunein",
                "TuneIn",
                "tells_tunein_whats_on_air",
                vec![
                    f("station_id", "station_id", "text", true),
                    says("Partner ID", f("partner_id", "", "text", true)),
                    says("Partner Key", f("partner_key", "", "password", true)),
                ],
            ),
        ),
        only(
            "song_changed",
            t(
                "radiode",
                "radio.de",
                "tells_radio_de_and_radio",
                vec![f("broadcast", "station_name_on_radio_de", "text", true), f("api_key", "api_key", "password", true)],
            ),
        ),
        only(
            "periodic",
            t(
                "ga4",
                "Google Analytics 4",
                "every_minute_sends_the_number_of_connected",
                vec![f("measurement_id", "measurement_id_g", "text", true), says("API secret", f("api_secret", "", "password", true))],
            ),
        ),
        only(
            "periodic",
            t(
                "matomo",
                "Matomo",
                "every_minute_sends_the_number",
                vec![f("url", "matomo_address", "url", true), f("site_id", "site_id", "text", true), f("token", "token_optional", "password", false)],
            ),
        ),
    ]
});

pub fn webhook_type(t: &str) -> Option<&'static WebhookType> {
    WEBHOOK_TYPES.iter().find(|x| x.r#type == t)
}

/// Replaces the placeholders {{…}} with what is on air. {{ now.title }} is the same as {{now.title}}.
pub fn render(lang: &str, text: &str, trigger: &str, np: &NowPlaying) -> String {
    static HOLE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"\{\{\s*([\w.]+)\s*\}\}").unwrap());
    let text = i18n::show(lang, text);
    let event = || TRIGGERS.iter().find(|t| t.0 == trigger).map_or(trigger.into(), |t| i18n::t(lang, t.1, &[]));
    let of = |f: fn(&crate::now::SongView) -> &String| np.now.as_ref().map(|s| f(s).clone()).unwrap_or_default();
    let show = |f: &dyn Fn(&ShowSoon) -> String| np.show.as_ref().map(|s| f(s)).unwrap_or_default();
    let put = |c: &regex::Captures| match &c[1] {
        "show.name" => show(&|s| s.name.clone()),
        "show.time" => show(&|s| s.when.clone()),
        "show.hosts" => show(&|s| s.hosts.join(", ")),
        "show.url" => show(&|s| s.url.clone()),
        "now.title" => of(|s| &s.title),
        "now.artist" => of(|s| &s.artist),
        "now.album" => of(|s| &s.album),
        "now.text" => of(|s| &s.text),
        "now.playlist" => of(|s| &s.playlist),
        "next.text" => np.next.as_ref().map(|s| s.text.clone()).unwrap_or_default(),
        "station.name" => np.station.name.clone(),
        "station.url" => np.public_url.clone(),
        "listen_url" => np.listen_url.clone(),
        "live.streamer" => np.live.streamer.clone(),
        "listeners.total" => np.listeners.total.to_string(),
        "listeners.unique" => np.listeners.unique.to_string(),
        "event" => event(),
        name => format!("{{{{{name}}}}}"),
    };
    HOLE.replace_all(&text, put).into_owned()
}

/// The show that is about to start.
#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct ShowSoon {
    pub id: i64,
    pub name: String,
    pub hosts: Vec<String>,
    pub starts: Time,
    /// As people read it.
    #[serde(skip)]
    pub when: String,
    pub url: String,
    /// Where the picture is.
    pub poster: String,
    #[serde(skip)]
    pub picture: Vec<u8>,
}

impl ShowSoon {
    /// What gets written under the poster.
    pub fn text(&self) -> String {
        let mut out = vec![self.name.clone(), self.when.clone()];
        if !self.hosts.is_empty() {
            out.push(self.hosts.join(", "));
        }
        out.push(self.url.clone());
        out.join("\n")
    }
}

fn cut(s: &str, n: usize) -> String {
    s.chars().take(n).collect()
}

/// A picture with some words, the way Telegram, Discord and Mastodon take it.
fn form(name: &'static str, picture: &[u8], fields: &[(&'static str, String)]) -> Result<Form> {
    let mut f = Form::new();
    for (k, v) in fields {
        f = f.text(*k, v.clone());
    }
    Ok(f.part(name, Part::bytes(picture.to_vec()).file_name("poster.jpg").mime_str("image/jpeg")?))
}

/// What is sent to somebody.
enum Sent {
    Nothing,
    Json(Value),
    Form(Form),
    Text(String),
    Raw(Vec<u8>, &'static str),
}

struct Call<'a> {
    app: &'a App,
    c: &'a BTreeMap<String, String>,
    trigger: &'a str,
    np: &'a NowPlaying,
    /// The other side may have what was sent, whatever went wrong: a second attempt could make two of it.
    arrived: AtomicBool,
}

impl Call<'_> {
    fn g(&self, k: &str) -> &str {
        self.c.get(k).map(|s| s.as_str()).unwrap_or_default()
    }

    /// A text of the settings, with what is on air in it.
    fn text(&self, k: &str) -> String {
        let s = self.g(k);
        // The text is about the music: for a show it would say nothing.
        if let Some(show) = self.np.show.as_ref().filter(|_| k == "message" && !s.contains("{{show.")) {
            return show.text();
        }
        render(&self.app.settings().locale, s, self.trigger, self.np)
    }

    fn picture(&self) -> Option<&[u8]> {
        self.np.show.as_ref().map(|s| &*s.picture).filter(|p| !p.is_empty())
    }

    async fn ask(&self, method: Method, address: &str, body: Sent, auth: Option<String>) -> Result<Vec<u8>> {
        let mut r = self.app.http.hook(method, address)?.timeout(WAIT);
        if let Some(a) = auth {
            r = r.header("Authorization", a);
        }
        let r = match body {
            Sent::Nothing => r,
            Sent::Json(v) => r.json(&v),
            Sent::Form(f) => r.multipart(f),
            Sent::Text(s) => r.header("Content-Type", "text/plain; charset=utf-8").body(s),
            Sent::Raw(b, kind) => r.header("Content-Type", kind).body(b),
        };
        let r = r.send().await.inspect_err(|e| {
            if e.is_timeout() && !e.is_connect() {
                self.arrived.store(true, Ordering::Relaxed);
            }
        })?;
        let code = r.status();
        // Everything about a song that the whole world knows takes more than one.
        let b = crate::outside::body(r, 16 << 20).await;
        if code.as_u16() >= 300 {
            let text = crate::clip(&crate::one_line(&String::from_utf8_lossy(&b.unwrap_or_default())), 200).to_string();
            refuse!("the_service_answered_with_status_code", "code" = code.as_u16(), "text" = text);
        }
        b
    }

    async fn post(&self, address: &str, v: Value, auth: Option<String>) -> Result<()> {
        self.ask(Method::POST, address, Sent::Json(v), auth).await.map(drop)
    }

    async fn get<T: DeserializeOwned>(&self, address: &str, body: Sent, auth: Option<String>) -> Result<T> {
        Ok(serde_json::from_slice(&self.ask(Method::POST, address, body, auth).await?)?)
    }

    fn song(&self) -> (&str, &str) {
        self.np.now.as_ref().map(|s| (&*s.artist, &*s.title)).unwrap_or_default()
    }

    async fn send(&self, kind: &str) -> Result<()> {
        let bearer = |k: &str| Some(self.g(k)).filter(|t| !t.is_empty()).map(|t| format!("Bearer {t}"));
        let https = |s: &str| s.starts_with("https://");
        match kind {
            "generic" => {
                let who = format!("{}:{}", self.g("username"), self.g("password"));
                let auth = (!self.g("username").is_empty()).then(|| format!("Basic {}", base64::Engine::encode(&base64::engine::general_purpose::STANDARD, who)));
                self.post(self.g("url"), json!({"event": self.trigger, "data": self.np}), auth).await
            }
            "email" => {
                let to: Vec<_> = self.g("to").split(',').collect();
                match self.app.mail(&to, &self.text("subject"), &self.text("message"), "").await? {
                    Some(refused) => {
                        self.arrived.store(true, Ordering::Relaxed);
                        Err(refused)
                    }
                    None => Ok(()),
                }
            }
            "telegram" => {
                let bot = format!("{}/bot{}", crate::telegram::api(), self.g("token"));
                if let Some(p) = self.picture() {
                    let words = [("chat_id", self.g("chat_id").into()), ("caption", cut(&self.text("message"), 1024))];
                    return self.ask(Method::POST, &format!("{bot}/sendPhoto"), Sent::Form(form("photo", p, &words)?), None).await.map(drop);
                }
                self.post(&format!("{bot}/sendMessage"), json!({"chat_id": self.g("chat_id"), "text": self.text("message")}), None).await
            }
            "discord" => {
                let mut body = json!({"content": self.text("message"), "allowed_mentions": {"parse": []}});
                if let Some(p) = self.picture() {
                    let f = form("files[0]", p, &[("payload_json", body.to_string())])?;
                    return self.ask(Method::POST, self.g("url"), Sent::Form(f), None).await.map(drop);
                }
                if let Some(s) = self.np.now.as_ref().filter(|s| https(&s.art)) {
                    body["embeds"] = json!([{"title": s.title, "description": s.artist, "url": self.np.public_url, "thumbnail": {"url": s.art}}]);
                }
                self.post(self.g("url"), body, None).await
            }
            "slack" => {
                let mut body = json!({"text": self.text("message")});
                if let Some(s) = self.np.show.as_ref().filter(|s| https(&s.poster)) {
                    body["attachments"] = json!([{"image_url": s.poster, "fallback": s.name}]);
                }
                self.post(self.g("url"), body, None).await
            }
            "ntfy" => self.ask(Method::POST, self.g("url"), Sent::Text(self.text("message")), bearer("token")).await.map(drop),
            "groupme" => self.post("https://api.groupme.com/v3/bots/post", json!({"bot_id": self.g("bot_id"), "text": self.text("message")}), None).await,
            "mastodon" => {
                let (base, auth) = (self.g("instance").trim_end_matches('/'), Some(format!("Bearer {}", self.g("token"))));
                let mut post = json!({"status": self.text("message"), "visibility": self.g("visibility")});
                if let (Some(p), Some(s)) = (self.picture(), &self.np.show) {
                    let up: Value = self.get(&format!("{base}/api/v2/media"), Sent::Form(form("file", p, &[("description", s.text())])?), auth.clone()).await?;
                    post["media_ids"] = json!([up["id"]]);
                }
                self.post(&format!("{base}/api/v1/statuses"), post, auth).await
            }
            "bluesky" => {
                const API: &str = "https://bsky.social/xrpc/com.atproto";
                let who = json!({"identifier": self.g("handle").trim_start_matches('@'), "password": self.g("app_password")});
                let s: Value = self.get(&format!("{API}.server.createSession"), Sent::Json(who), None).await?;
                let auth = Some(format!("Bearer {}", s["accessJwt"].as_str().unwrap_or_default()));
                let now = Time::now().utc().strftime("%Y-%m-%dT%H:%M:%SZ").to_string();
                let mut post = json!({"$type": "app.bsky.feed.post", "text": cut(&self.text("message"), 300), "createdAt": now});
                if let (Some(p), Some(s)) = (self.picture(), &self.np.show) {
                    let up: Value = self.get(&format!("{API}.repo.uploadBlob"), Sent::Raw(p.to_vec(), "image/jpeg"), auth.clone()).await?;
                    post["embed"] = json!({"$type": "app.bsky.embed.images", "images": [{"alt": s.text(), "image": up["blob"]}]});
                }
                self.post(&format!("{API}.repo.createRecord"), json!({"repo": s["did"], "collection": "app.bsky.feed.post", "record": post}), auth).await
            }
            "tunein" => {
                let (artist, title) = self.song();
                let q = [("partnerId", self.g("partner_id")), ("partnerKey", self.g("partner_key")), ("id", self.g("station_id")), ("title", title), ("artist", artist)];
                self.ask(Method::GET, &with("https://air.radiotime.com/Playing.ashx", &q), Sent::Nothing, None).await.map(drop)
            }
            "radiode" => {
                let (artist, title) = self.song();
                let q = [("broadcast", self.g("broadcast")), ("apikey", self.g("api_key")), ("title", title), ("artist", artist)];
                self.ask(Method::GET, &with("https://api.radio.de/info/v2/pushmetadata/playingsong", &q), Sent::Nothing, None).await.map(drop)
            }
            // No IP address leaves.
            "ga4" => {
                let u = with("https://www.google-analytics.com/mp/collect", &[("measurement_id", self.g("measurement_id")), ("api_secret", self.g("api_secret"))]);
                let u = &u;
                several(self.app.hub.clients(self.np.station.id), |l| async move {
                    let id = &hash_token(&format!("{}{}", l.hash, self.app.settings().secret))[..20];
                    let what = json!({"station": self.np.station.short_name, "engagement_time_msec": 60000, "session_id": id});
                    self.post(u, json!({"client_id": id, "events": [{"name": "listening", "params": what}]}), None).await
                })
                .await
            }
            "matomo" => {
                let mut all = vec![];
                for l in self.app.hub.clients(self.np.station.id) {
                    let id = &hash_token(&format!("{}{}", l.hash, self.app.settings().secret))[..16];
                    let (what, at) = (format!("Listening / {}", self.np.station.name), self.app.url(&format!("/listen/{}", l.mount)));
                    let q = [("idsite", self.g("site_id")), ("rec", "1"), ("_id", id), ("action_name", &what), ("url", &at), ("ua", &l.agent), ("ping", "1")];
                    all.push(with("", &q));
                }
                // It writes them down one by one, and would not answer in time.
                for some in all.chunks(200) {
                    let mut body = json!({"requests": some});
                    if !self.g("token").is_empty() {
                        body["token_auth"] = self.g("token").into();
                    }
                    self.post(&format!("{}/matomo.php", self.g("url").trim_end_matches('/')), body, None).await?;
                }
                Ok(())
            }
            _ => Err(said!("unknown_type_of_integration")),
        }
    }
}

/// How long an answer is waited for.
const WAIT: Duration = Duration::from_secs(15);
/// How many messages of an integration leave together: a service that answers slowly, when a thousand listeners come at once, would have a
/// thousand connections.
const TOGETHER: usize = 8;
/// How many wait for their turn, at most.
const WAITING: usize = 2000;

/// Keeps what each integration has to say from piling up.
#[derive(Default)]
pub(crate) struct Turns(Mutex<HashMap<i64, Places>>);

struct Places {
    free: Arc<tokio::sync::Semaphore>,
    all: usize,
}

pub(crate) struct Turn<'a> {
    turns: &'a Turns,
    hook: i64,
    _place: Option<tokio::sync::OwnedSemaphorePermit>,
}

impl Turns {
    /// Waits for a place. What is sent every minute does not wait: if the last time is not over yet, the next one will do.
    pub(crate) async fn take(&self, hook: i64, regular: bool) -> Option<Turn<'_>> {
        let free = {
            let mut all = self.0.lock().unwrap();
            let p = all.entry(hook).or_insert_with(|| Places { free: Arc::new(tokio::sync::Semaphore::new(TOGETHER)), all: 0 });
            if regular && p.all > 0 || p.all >= WAITING {
                return None;
            }
            p.all += 1;
            p.free.clone()
        };
        let mut turn = Turn { turns: self, hook, _place: None };
        turn._place = free.acquire_owned().await.ok();
        Some(turn)
    }
}

impl Drop for Turn<'_> {
    fn drop(&mut self) {
        let mut all = self.turns.0.lock().unwrap();
        if let Some(p) = all.get_mut(&self.hook) {
            p.all -= 1;
            if p.all == 0 {
                all.remove(&self.hook);
            }
        }
    }
}

/// Sends one thing for each listener, a few at a time, and stops at the first that goes wrong.
async fn several<T, F: Future<Output = Result<()>>>(l: impl IntoIterator<Item = T>, send: impl FnMut(T) -> F) -> Result<()> {
    futures_util::stream::iter(l).map(send).buffer_unordered(10).try_collect().await
}

/// An address with its questions.
fn with(address: &str, q: &[(&str, &str)]) -> String {
    let mut s = url::form_urlencoded::Serializer::new(String::new());
    s.extend_pairs(q.iter());
    format!("{address}?{}", s.finish())
}

fn sealed(h: &Webhook) -> bool {
    h.config.values().any(|v| vault::locked(v))
}

impl App {
    /// Tells every integration interested in what has happened.
    pub(crate) async fn fire(&self, station: i64, trigger: &str, np: Option<Arc<NowPlaying>>) {
        self.extend(station, trigger, np.as_ref());
        self.automate(station, trigger, np.clone(), None).await;
        let Ok(hooks) = self.db.all::<Webhook>("WHERE station_id = $1 AND is_enabled", &[&station]).await else { return };
        let mut np = np;
        for h in hooks {
            let Some(t) = webhook_type(&h.r#type).filter(|_| !sealed(&h)) else { continue };
            let wants = if t.triggers.is_empty() { h.triggers.iter().any(|t| t == trigger) } else { t.triggers.contains(&trigger) };
            if !wants {
                continue;
            }
            let np = match &np {
                Some(np) => np.clone(),
                None => np.insert(Arc::new(self.engine(station).now_playing().await)).clone(),
            };
            let (me, trigger) = (self.arc(), trigger.to_string());
            tokio::spawn(async move {
                let Some(_turn) = me.turns.take(h.id, trigger == "periodic").await else {
                    return tracing::warn!(name = h.name, kind = h.r#type, event = trigger, "an integration does not keep up: something was not sent");
                };
                if let Err(err) = me.send_hook(&h, t, &trigger, &np).await {
                    tracing::warn!(name = h.name, kind = h.r#type, %err, "integration failed");
                }
            });
        }
    }

    pub(crate) async fn send_hook(&self, h: &Webhook, t: &WebhookType, trigger: &str, np: &NowPlaying) -> Result<()> {
        self.may_leave()?;
        if let Some(f) = t.fields.iter().find(|f| f.required && h.config.get(f.key).is_none_or(|v| v.is_empty())) {
            refuse!("the_field_name_is_missing", "name" = f.label);
        }
        let call = Call { app: self, c: &h.config, trigger, np, arrived: AtomicBool::new(false) };
        let mut done = call.send(t.r#type).await;
        if done.is_err() && trigger != "periodic" && !call.arrived.load(Ordering::Relaxed) {
            // A second attempt gets over a bad moment.
            tokio::time::sleep(Duration::from_secs(3)).await;
            done = call.send(t.r#type).await;
        }
        let kept = match &done {
            Ok(()) => self.db.run("UPDATE webhooks SET last_error = '', last_sent = now() WHERE id = $1", &[&h.id]).await,
            Err(e) => self.db.run("UPDATE webhooks SET last_error = $2 WHERE id = $1", &[&h.id, &e.pack()]).await,
        };
        kept?;
        done
    }

    pub async fn test_webhook(&self, h: &Webhook) -> Result<()> {
        let t = webhook_type(&h.r#type).ok_or_else(|| said!("unknown_type_of_integration"))?;
        let trigger = h.triggers.first().map_or("song_changed", |t| &**t);
        let e = self.engine(h.station_id);
        let mut np = e.now_playing().await;
        if trigger == "show_soon" {
            let sh: Show = self.db.one("WHERE station_id = $1 ORDER BY id", &[&h.station_id]).await?.ok_or_else(|| said!("first_add_a_show"))?;
            let at = self.next_start(&sh, Time::now()).await?.unwrap_or_else(Time::now);
            np.show = Some(Box::new(self.show_soon(&sh, at).await?));
        }
        self.send_hook(h, t, trigger, &np).await
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::atomic::AtomicUsize;

    #[test]
    fn texts_with_what_is_on_air() {
        let song = crate::now::SongView { title: "One {{now.artist}}".into(), artist: "Two".into(), ..Default::default() };
        let mut np = NowPlaying { now: Some(song), ..Default::default() };
        np.station.name = "Radio".into();
        assert_eq!(
            render("en", "{{ now.title }} / {{now.artist}} / {{station.name}} / {{what}} / {{next.text}}.", "", &np),
            "One {{now.artist}} / Two / Radio / {{what}} / ."
        );
        assert_ne!(render("en", "{{event}}", "silence", &np), "silence");
    }

    #[tokio::test]
    async fn one_round_for_each_minute_and_a_few_messages_at_a_time() {
        let (t, most, now) = (Turns::default(), AtomicUsize::new(0), AtomicUsize::new(0));
        let one = async || {
            let Some(_turn) = t.take(7, false).await else { return false };
            most.fetch_max(now.fetch_add(1, Ordering::Relaxed) + 1, Ordering::Relaxed);
            tokio::time::sleep(Duration::from_millis(1)).await;
            now.fetch_sub(1, Ordering::Relaxed);
            true
        };
        let sent = futures_util::future::join_all((0..3000).map(|_| one())).await;
        assert_eq!((sent.iter().filter(|s| **s).count(), most.load(Ordering::Relaxed)), (WAITING, TOGETHER));
        assert!(t.0.lock().unwrap().is_empty());
        let first = t.take(7, true).await;
        assert!(t.take(7, true).await.is_none(), "two rounds of the same minute together");
        assert!(t.take(8, true).await.is_some(), "another one has nothing to do with it");
        drop(first);
        assert!(t.take(7, true).await.is_some(), "the next minute");
    }

    #[tokio::test]
    async fn a_round_is_over_within_the_minute() {
        let began = std::time::Instant::now();
        several(0..300, |_| async {
            tokio::time::sleep(Duration::from_millis(10)).await;
            Ok(())
        })
        .await
        .unwrap();
        assert!(began.elapsed() < Duration::from_millis(1500), "{:?}", began.elapsed());
        let n = AtomicUsize::new(0);
        let no = several(0..300, |_| async {
            n.fetch_add(1, Ordering::Relaxed);
            Err(crate::other("no"))
        });
        assert!(no.await.is_err() && n.load(Ordering::Relaxed) <= 10, "it insisted {} times", n.load(Ordering::Relaxed));
    }

    #[test]
    fn every_type_can_be_shown() {
        for t in WEBHOOK_TYPES.iter() {
            assert!(!t.name.is_empty() && !t.fields.is_empty(), "{}", t.r#type);
            assert!(t.fields.iter().all(|f| !f.label.is_empty()), "{}", t.r#type);
        }
    }
}
