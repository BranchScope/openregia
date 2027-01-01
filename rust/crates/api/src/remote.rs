//! The remote control on Telegram: buttons in the private chat with a bot. Every button goes through the same requests that the control
//! panel makes, in the name of the person: permissions, checks and the log of the changes stay the same.

use crate::{Answer, As, Body, Ctx, Fault, Server, Table, Way, bad, full};
use base::i18n::{self, show, t};
use base::{Time, note};
use data::{DjChat, Station, Streamer, StudioMessage, TelegramChat, User};
use http_body_util::BodyExt;
use radio::live::dj_name;
use radio::telegram::Bot;
use radio::{Error, Noted, can_station, clip, is_super, token};
use serde::Deserialize;
use serde_json::{Map, Value, json};
use std::collections::HashMap;
use std::sync::{Arc, Mutex};
use std::time::Duration;
use tokio::sync::broadcast::error::RecvError;
use tokio::time::{Instant, sleep, timeout};

/// Links that connect a chat, used once: who each one is for.
type Invites = HashMap<String, (i64, Instant)>;

#[derive(Default)]
pub struct Remote {
    people: Mutex<Invites>,
    /// The same for the reminders of a DJ.
    djs: Mutex<Invites>,
    /// The last recording received in each chat.
    voices: Mutex<HashMap<i64, String>>,
    /// The menu that each chat sees. One at a time: who presses a button, and who keeps the menus up to date.
    turn: tokio::sync::Mutex<HashMap<i64, String>>,
}

const GOOD_FOR: Duration = Duration::from_secs(900);

fn invite(all: &Mutex<Invites>, who: i64) -> String {
    let code = token(18);
    let mut all = all.lock().unwrap();
    all.retain(|_, (w, until)| *w != who && Instant::now() < *until);
    all.insert(code.clone(), (who, Instant::now() + GOOD_FOR));
    code
}

fn invited(all: &Mutex<Invites>, code: &str) -> Option<i64> {
    all.lock().unwrap().remove(code).filter(|(_, until)| Instant::now() < *until).map(|(w, _)| w)
}

pub fn routes(r: &mut Table) {
    r.on("GET", "/api/me/telegram", "user", "your_remote_control", |c| async move {
        let chats = c.app.db.all::<TelegramChat>("WHERE user_id = $1 ORDER BY id", &[&c.me().id]).await?;
        c.json(&json!({"bot": c.app.telegram_name(), "chats": chats, "can_choose": is_super(c.me())}))
    });
    r.on("POST", "/api/me/telegram", "user", "connect_a_telegram_chat", |c| async move {
        let b = c.s.remote_bot()?;
        c.json(&json!({"url": format!("https://t.me/{}?start={}", b.name, invite(&c.s.remote.people, c.me().id))}))
    });
    r.on("DELETE", "/api/me/telegram/{id}", "user", "disconnect_a_telegram_chat", |c| async move {
        c.app.db.run("DELETE FROM telegram_chats WHERE user_id = $1 AND id = $2", &[&c.me().id, &c.id("id")]).await?;
        c.ok()
    });
    r.on("PUT", "/api/system/telegram", "super", "choose_the_bot_of_the_remote_control", choose);
}

async fn choose(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        token: String,
    }
    c.app.set_telegram_bot(&c.json_in::<In>().await?.token).await?;
    c.audit("update", "system", "", &note("remote_control_on_telegram", &[]), Map::new()).await;
    c.ok()
}

impl Server {
    fn remote_bot(&self) -> Result<Bot, Fault> {
        let b = self.app.telegram_bot();
        if b.token.is_empty() { Err(bad("the_remote_control_is_off")) } else { Ok(b) }
    }

    /// The address that connects the Telegram of a DJ.
    pub fn dj_invite(&self, d: &Streamer) -> Result<String, Fault> {
        let b = self.remote_bot()?;
        Ok(format!("https://t.me/{}?start=dj-{}", b.name, invite(&self.remote.djs, d.id)))
    }

    /// Asks Telegram for news. Nothing has to be reachable from outside.
    pub async fn listen_telegram(self: Arc<Self>) {
        let mut changes = self.app.bot_changes();
        let (mut offset, mut said, mut whose) = (0, String::new(), String::new());
        loop {
            let b = changes.borrow_and_update().clone();
            // Two servers cannot read the same bot: the main one does.
            if b.token.is_empty() || self.app.passive() || self.app.may_leave().is_err() {
                let _ = timeout(Duration::from_secs(60), changes.changed()).await;
                continue;
            }
            if b.name != whose {
                (offset, whose) = (0, b.name.clone()); // each bot counts on its own
            }
            let ask = json!({"offset": offset, "timeout": 50, "allowed_updates": ["message", "callback_query"]});
            match self.app.telegram::<Vec<Update>>(&b, "getUpdates", ask).await {
                Ok(news) => {
                    said.clear();
                    offset = 0; // told once, it is enough: after a quiet week Telegram begins to count from another number, maybe a lower one
                    for u in news {
                        offset = u.update_id + 1;
                        let (me, b) = (self.clone(), b.clone());
                        // On its own: whatever happens to one does not stop the others.
                        let _ = tokio::spawn(async move { me.answer_chat(b, u).await }).await;
                    }
                }
                Err(e) => {
                    let e = e.to_string();
                    if e != said {
                        tracing::warn!(err = e, "remote control on Telegram");
                        said = e;
                    }
                    let _ = timeout(Duration::from_secs(10), changes.changed()).await;
                }
            }
        }
    }

    /// Keeps the last menu of every chat as things are now, only that one. It works only when something happens at the station, and writes
    /// to Telegram only when the text is really different. Changing a message makes no sound on the phone. If Telegram refuses, for example
    /// because they deleted the message, it stops until they open another menu.
    pub async fn follow_on_air(self: Arc<Self>) {
        /// At least, between one change and the next.
        const PAUSE: Duration = Duration::from_secs(15);
        let mut news = self.app.bus.follow();
        // Stations with something new and when to look, and the last time.
        let (mut moved, mut done) = (HashMap::<i64, Instant>::new(), HashMap::<i64, Instant>::new());
        let mut tick = tokio::time::interval(Duration::from_secs(2));
        loop {
            tokio::select! {
                n = news.recv() => {
                    let n = match n {
                        Ok(n) => n,
                        Err(RecvError::Lagged(_)) => continue,
                        Err(RecvError::Closed) => return,
                    };
                    let wait = match n.kind {
                        "nowplaying" | "status" | "live" | "message" => 2,
                        "listeners" => 60, // people come and go all the time
                        _ => continue,
                    };
                    let mut at = Instant::now() + Duration::from_secs(wait);
                    if let Some(last) = done.get(&n.station) {
                        at = at.max(*last + PAUSE);
                    }
                    moved.entry(n.station).and_modify(|was| *was = at.min(*was)).or_insert(at);
                }
                _ = tick.tick() => {
                    let now = Instant::now();
                    for id in moved.extract_if(|_, at| *at <= now).map(|(id, _)| id).collect::<Vec<_>>() {
                        done.insert(id, now);
                        let me = self.clone();
                        let _ = tokio::spawn(async move { me.refresh_menus(id).await.noted("the menus on Telegram") }).await;
                    }
                }
            }
        }
    }

    async fn refresh_menus(self: &Arc<Self>, station: i64) -> Result<(), Error> {
        /// Seconds after the last time they touched it: a menu nobody looks at is left alone.
        const FOLLOWS: i64 = 12 * 3600;
        let b = self.app.telegram_bot();
        if b.token.is_empty() || self.app.passive() {
            return Ok(());
        }
        const SOME: &str = "WHERE station_id = $1 AND menu <> 0 AND menu_at > $2";
        let since = Time::now().unix() - FOLLOWS;
        for c in self.app.db.all::<TelegramChat>(SOME, &[&station, &since]).await? {
            let last = self.remote.turn.lock().await;
            // Meanwhile they may have opened something else.
            let Some(row) = self.app.db.one::<TelegramChat>("WHERE id = $1 AND station_id = $2 AND menu <> 0", &[&c.id, &station]).await? else { continue };
            let Some(who) = self.app.user_by_id(row.user_id).await? else { continue };
            let lang = first(&[&who.locale, &row.locale, "en"]);
            let mut c = Chat { s: self.clone(), bot: b.clone(), lang, quiet: true, last };
            let mut me = Known { row, user: who };
            let menu = me.row.menu;
            let _ = timeout(Duration::from_secs(10), c.menu(&mut me, menu)).await;
        }
        Ok(())
    }

    async fn answer_chat(self: Arc<Self>, bot: Bot, u: Update) {
        let last = self.remote.turn.lock().await;
        let (m, from, press) = match (u.callback_query, u.message) {
            (Some(p), _) => (p.message, p.from, Some((p.id, p.data))),
            (None, Some(m)) => {
                let from = m.from.clone();
                (Some(m), from, None)
            }
            _ => return,
        };
        let Some(m) = m.filter(|m| m.chat.r#type == "private" && m.chat.id == from.id) else { return };
        let mut c = Chat { s: self.clone(), bot, lang: i18n::matching(&from.language_code).unwrap_or_else(|| "en".into()), quiet: false, last };
        if press.is_none()
            && let Some(code) = m.text.strip_prefix("/start ")
        {
            let done = match code.trim().strip_prefix("dj-") {
                Some(code) => c.connect_dj(code, &from).await,
                None => c.connect(code.trim(), &from).await,
            };
            done.noted("a chat on Telegram");
            return;
        }
        let row = self.app.db.one::<TelegramChat>("WHERE chat_id = $1", &[&m.chat.id]).await.noted("the chats of the remote control").flatten();
        let user = match &row {
            Some(r) => self.app.user_by_id(r.user_id).await.noted("who has a chat").flatten(),
            None => None,
        };
        let (Some(row), Some(user)) = (row, user) else {
            if let Some((id, _)) = &press {
                c.note(id, "").await;
            }
            if self.limit.allow(&format!("tg|{}", m.chat.id), 3, Duration::from_secs(3600)) {
                let _ = c.write(m.chat.id, 0, &c.t("i_dont_know_you_yet"), &[]).await;
            }
            return;
        };
        if !user.locale.is_empty() {
            c.lang.clone_from(&user.locale);
        }
        let mut me = Known { row, user };
        match (press, m.voice.or(m.audio)) {
            (Some((id, data)), _) => c.press(&mut me, &id, m.message_id, &data).await,
            (None, Some(f)) => c.recording(&mut me, f).await,
            _ => c.menu(&mut me, 0).await,
        }
    }
}

fn first(l: &[&str]) -> String {
    l.iter().find(|s| !s.is_empty()).map(|s| s.to_string()).unwrap_or_default()
}

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
struct Person {
    id: i64,
    first_name: String,
    language_code: String,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Place {
    id: i64,
    r#type: String,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Sound {
    file_id: String,
    file_size: i64,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Written {
    message_id: i64,
    from: Person,
    chat: Place,
    text: String,
    voice: Option<Sound>,
    audio: Option<Sound>,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Press {
    id: String,
    from: Person,
    message: Option<Written>,
    data: String,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Update {
    update_id: i64,
    message: Option<Written>,
    callback_query: Option<Press>,
}

/// One conversation with a person of the station.
struct Chat<'a> {
    s: Arc<Server>,
    bot: Bot,
    lang: String,
    /// Nobody asked, so only what changed is sent.
    quiet: bool,
    last: tokio::sync::MutexGuard<'a, HashMap<i64, String>>,
}

struct Known {
    row: TelegramChat,
    user: User,
}

impl Known {
    fn can(&self, action: &str) -> bool {
        can_station(&self.user, self.row.station_id, action)
    }

    fn at(&self, path: &str) -> String {
        format!("/api/stations/{}{path}", self.row.station_id)
    }
}

type Keys = Vec<Vec<(String, String)>>;

fn key(text: String, data: impl Into<String>) -> (String, String) {
    (text, data.into())
}

impl Chat<'_> {
    fn t(&self, id: &str) -> String {
        t(&self.lang, id, &[])
    }

    async fn connect_dj(&self, code: &str, from: &Person) -> Result<(), Error> {
        let db = &self.s.app.db;
        let d = match invited(&self.s.remote.djs, code) {
            Some(id) => db.get::<Streamer>(id).await?,
            None => None,
        };
        let Some(d) = d else {
            let _ = self.write(from.id, 0, &self.t("this_link_is_no_longer_good"), &[]).await;
            return Ok(());
        };
        db.run("DELETE FROM dj_chats WHERE chat_id = $1 AND streamer_id = $2", &[&from.id, &d.id]).await?;
        let mut n = DjChat { station_id: d.station_id, streamer_id: d.id, chat_id: from.id, locale: self.lang.clone(), created_at: Time::now(), ..Default::default() };
        db.insert(&mut n).await?;
        let args = [("name", dj_name(&d).to_string()), ("station", self.s.app.engine(d.station_id).st().name.clone())];
        let _ = self.write(from.id, 0, &format!("👋 {}", t(&self.lang, "you_will_be_reminded_of_your_shows", &args)), &[]).await;
        Ok(())
    }

    async fn connect(&mut self, code: &str, from: &Person) -> Result<(), Error> {
        let app = self.s.app.clone();
        let who = match invited(&self.s.remote.people, code) {
            Some(id) => app.user_by_id(id).await?,
            None => None,
        };
        let Some(who) = who else {
            let _ = self.write(from.id, 0, &self.t("this_link_is_no_longer_good"), &[]).await;
            return Ok(());
        };
        app.db.run("DELETE FROM telegram_chats WHERE chat_id = $1", &[&from.id]).await?;
        let mut row = TelegramChat {
            chat_id: from.id,
            user_id: who.id,
            name: clip(&from.first_name, 60).into(),
            locale: self.lang.clone(),
            alerts: true,
            created_at: Time::now(),
            ..Default::default()
        };
        app.db.insert(&mut row).await?;
        if !who.locale.is_empty() {
            self.lang.clone_from(&who.locale);
        }
        app.audit(Some(&who), "create", "system", "", &note("remote_control_on_telegram", &[]), 0, Map::new()).await;
        let name = first(&[&who.name, &who.email]);
        let _ = self.write(from.id, 0, &format!("👋 {}", t(&self.lang, "you_are_connected_as_name", &[("name", name)])), &[]).await;
        self.menu(&mut Known { row, user: who }, 0).await;
        Ok(())
    }

    /// Writes a message, or changes the one with that number. If that was the menu, it no longer is.
    async fn send(&self, me: &mut Known, edit: i64, text: &str, keys: &[Vec<(String, String)>]) {
        if edit != 0 && edit == me.row.menu {
            self.keep(me, 0).await;
        }
        if matches!(self.write(me.row.chat_id, edit, text, keys).await, Err(Error::Gone)) {
            self.forget(me).await;
        }
    }

    async fn forget(&self, me: &Known) {
        self.s.app.db.delete::<TelegramChat>(me.row.id).await.noted("a chat that was closed");
    }

    /// Remembers which message is the menu, and that they are looking at it.
    async fn keep(&self, me: &mut Known, menu: i64) {
        if me.row.menu != menu || !self.quiet {
            (me.row.menu, me.row.menu_at) = (menu, Time::now().unix());
            self.s.app.db.update(&mut me.row, &["menu", "menu_at"]).await.noted("the menu of a chat");
        }
    }

    async fn write(&self, to: i64, edit: i64, text: &str, keys: &[Vec<(String, String)>]) -> Result<i64, Error> {
        let mut m = json!({"chat_id": to, "text": text, "link_preview_options": {"is_disabled": true}});
        if !keys.is_empty() {
            let line = |l: &Vec<(String, String)>| l.iter().map(|(t, d)| json!({"text": t, "callback_data": d})).collect::<Value>();
            m["reply_markup"] = json!({"inline_keyboard": keys.iter().map(line).collect::<Vec<_>>()});
        }
        if edit != 0 {
            m["message_id"] = edit.into();
            self.s.app.telegram::<Value>(&self.bot, "editMessageText", m).await?;
            return Ok(edit);
        }
        let out: Value = self.s.app.telegram(&self.bot, "sendMessage", m).await?;
        Ok(out["message_id"].as_i64().unwrap_or(0))
    }

    /// Answers a button with a line at the top of the chat.
    async fn note(&self, id: &str, text: &str) {
        let what = json!({"callback_query_id": id, "text": clip(text, 190)});
        let _ = self.s.app.telegram::<Value>(&self.bot, "answerCallbackQuery", what).await;
    }

    /// Makes a request to OpenRegia in the name of this person.
    async fn ask(&self, me: &Known, method: &str, path: &str, body: Body) -> Result<Value, String> {
        let mut r = http::Request::builder().method(method).uri(path).header("x-language", &self.lang).body(body).map_err(|e| e.to_string())?;
        r.extensions_mut().insert(As(me.user.clone()));
        let way = Way { peer: ([127, 0, 0, 1], 0).into(), tls: false };
        let r = Box::pin(self.s.answer(r, way)).await;
        let code = r.status();
        let b = r.into_body().collect().await.map(|b| b.to_bytes()).unwrap_or_default();
        let v: Value = serde_json::from_slice(&b).unwrap_or_default();
        if code.is_success() { Ok(v) } else { Err(v["error"].as_str().filter(|e| !e.is_empty()).map_or_else(|| code.to_string(), str::to_string)) }
    }

    /// Those this person works at. It also makes sure that one of them is chosen.
    async fn stations(&self, me: &mut Known) -> Vec<Station> {
        let mut l = self.s.app.db.all::<Station>("WHERE is_enabled ORDER BY name", &[]).await.noted("the stations").unwrap_or_default();
        l.retain(|s| can_station(&me.user, s.id, "view"));
        if let Some(f) = l.first().filter(|_| !l.iter().any(|s| s.id == me.row.station_id)) {
            self.choose(me, f.id).await;
        }
        l
    }

    async fn choose(&self, me: &mut Known, station: i64) {
        me.row.station_id = station;
        self.s.app.db.update(&mut me.row, &["station_id"]).await.noted("the station of a chat");
    }

    async fn menu(&mut self, me: &mut Known, edit: i64) {
        let list = self.stations(me).await;
        if list.is_empty() {
            return self.send(me, edit, &self.t("no_station_for_you_yet"), &[]).await;
        }
        let o = match self.ask(me, "GET", &me.at("/overview"), full("")).await {
            Ok(o) => o,
            Err(_) if self.quiet => return,
            Err(e) => return self.send(me, edit, &format!("⚠️ {e}"), &[]).await,
        };
        let on = o["status"]["running"] == true;
        let word = |v: &Value| v.as_str().unwrap_or_default().to_string();
        let mut text = vec![format!("📻 {}", word(&o["station"]["name"]))];
        text.push(if on { format!("🔴 {}", self.t("on_air")) } else { format!("⚫️ {}", self.t("the_station_is_off")) });
        if on && o["on_air"].is_object() {
            let song = format!("{} – {}", word(&o["on_air"]["artist"]), word(&o["on_air"]["title"]));
            text.push(format!("🎵 {}", song.trim_matches([' ', '–'])));
        }
        text.push(format!("🎧 {}: {}", self.t("listeners"), o["listeners"].as_i64().unwrap_or(0)));
        let watching: i64 = o["elsewhere"].as_array().into_iter().flatten().filter_map(|x| x["viewers"].as_i64()).sum();
        if watching > 0 {
            text.push(format!("📺 {}: {watching}", self.t("live_video")));
        }
        let mut keys: Keys = vec![];
        let mut add = |ok: bool, l: Vec<(String, String)>| {
            if ok {
                keys.push(l);
            }
        };
        add(on && me.can("broadcast"), vec![key(format!("⏭ {}", self.t("skip_track")), "skip")]);
        if me.can("studio") {
            let n = self.s.app.db.count::<StudioMessage>("WHERE station_id = $1 AND NOT is_read", &[&me.row.station_id]).await.unwrap_or(0);
            let more = if n > 0 { format!(" ({n})") } else { String::new() };
            add(true, vec![key(format!("💬 {}{more}", self.t("messages_from_listeners")), "messages")]);
        }
        add(me.can("webhooks"), vec![key(format!("🎥 {}", self.t("live_video")), "lives")]);
        add(!on && me.can("broadcast"), vec![key(format!("▶️ {}", self.t("go_on_air")), "start")]);
        add(on && me.can("broadcast"), vec![key(format!("⏹ {}", self.t("stop_broadcasting")), "stop?")]);
        add(list.len() > 1, vec![key(format!("📻 {}", self.t("change_station")), "stations")]);
        let bell = if me.row.alerts { format!("🔔 {}", self.t("alerts_are_on")) } else { format!("🔕 {}", self.t("alerts_are_off")) };
        add(true, vec![key(format!("🔄 {}", self.t("refresh")), "menu"), key(bell, "bell")]);

        let text = text.join("\n");
        let seen = |edit: i64| format!("{edit} {text} {keys:?}");
        if self.quiet && self.last.get(&me.row.chat_id) == Some(&seen(edit)) {
            return;
        }
        let now = match self.write(me.row.chat_id, edit, &text, &keys).await {
            Ok(id) => id,
            Err(Error::Gone) => return self.forget(me).await,
            Err(e) if e.to_string().contains("is not modified") => edit,
            Err(Error::Network(_)) => return, // it did not answer: the next change will tell
            Err(_) => 0,
        };
        self.keep(me, now).await;
        self.last.insert(me.row.chat_id, seen(now));
    }

    fn back(&self) -> Vec<(String, String)> {
        vec![key(format!("⬅️ {}", self.t("back")), "menu")]
    }

    /// Presses, tells how it went, and shows how things are now.
    async fn act(&mut self, me: &mut Known, id: &str, message: i64, done: &str, path: &str) {
        match self.ask(me, "POST", &me.at(path), full("")).await {
            Err(e) => self.note(id, &format!("⚠️ {e}")).await,
            Ok(_) => {
                self.note(id, &format!("✅ {}", self.t(done))).await;
                sleep(Duration::from_millis(1500)).await; // the next track needs a moment
                self.menu(me, message).await;
            }
        }
    }

    async fn press(&mut self, me: &mut Known, id: &str, message: i64, data: &str) {
        self.stations(me).await;
        let (verb, arg) = data.split_once(':').unwrap_or((data, ""));
        match verb {
            "skip" => self.act(me, id, message, "skip_track", "/skip").await,
            "start" => self.act(me, id, message, "go_on_air", "/start").await,
            "stop" => self.act(me, id, message, "stop_broadcasting", "/stop").await,
            "stop?" => {
                self.note(id, "").await;
                let keys = [vec![key(format!("⏹ {}", self.t("stop_broadcasting")), "stop")], self.back()];
                self.send(me, message, &format!("⏹ {}", self.t("stop_broadcasting_question")), &keys).await;
            }
            "messages" => {
                self.note(id, "").await;
                self.messages(me, message).await;
            }
            "lives" => {
                self.note(id, "").await;
                self.lives(me, message).await;
            }
            "live" => {
                let (n, on) = arg.split_once(':').unwrap_or((arg, ""));
                let path = me.at(&format!("/lives/{}", n.parse::<u32>().unwrap_or(0)));
                match self.ask(me, "PUT", &path, full(json!({"is_enabled": on == "1"}).to_string())).await {
                    Err(e) => self.note(id, &format!("⚠️ {e}")).await,
                    Ok(_) => {
                        self.note(id, "✅").await;
                        sleep(Duration::from_secs(1)).await;
                        self.lives(me, message).await;
                    }
                }
            }
            "stations" => {
                self.note(id, "").await;
                let mut keys: Keys = self.stations(me).await.into_iter().map(|s| vec![key(format!("📻 {}", s.name), format!("use:{}", s.id))]).collect();
                keys.push(self.back());
                self.send(me, message, &self.t("change_station"), &keys).await;
            }
            "use" => {
                if let Some(n) = arg.parse::<i64>().ok().filter(|n| can_station(&me.user, *n, "view")) {
                    self.choose(me, n).await;
                }
                self.note(id, "").await;
                self.menu(me, message).await;
            }
            "bell" => {
                me.row.alerts = !me.row.alerts;
                self.s.app.db.update(&mut me.row, &["alerts"]).await.noted("the alerts of a chat");
                self.note(id, &self.t(if me.row.alerts { "alerts_are_on" } else { "alerts_are_off" })).await;
                self.menu(me, message).await;
            }
            "voice" => self.use_voice(me, id, message, arg).await,
            _ => {
                self.note(id, "").await;
                self.menu(me, message).await;
            }
        }
    }

    async fn messages(&self, me: &mut Known, edit: i64) {
        let rows = match self.ask(me, "GET", &me.at("/messages"), full("")).await {
            Ok(v) => serde_json::from_value::<Vec<StudioMessage>>(v["rows"].clone()).unwrap_or_default(),
            Err(e) => return self.send(me, edit, &format!("⚠️ {e}"), &[self.back()]).await,
        };
        let mut text = format!("💬 {}", self.t("no_messages"));
        if !rows.is_empty() {
            let zone = self.s.app.engine(me.row.station_id).zone();
            let line = |m: &StudioMessage| {
                // The voices are listened to in the studio, or in the control panel.
                let voice = if m.length > 0.0 { format!("🎙 {}:{:02} ", m.length as i64 / 60, m.length as i64 % 60) } else { String::new() };
                let (new, at) = (if m.is_read { "" } else { "🆕 " }, m.created_at.at(&zone).strftime("%H:%M").to_string());
                format!("{new}{at} {}: {voice}{}", if m.name.is_empty() { "?" } else { &m.name }, clip(&m.text, 400))
            };
            // The newest at the bottom, as in any chat.
            let lines: Vec<String> = rows.iter().take(8).rev().map(line).collect();
            // Telegram takes no more than this, and an emoji counts for two: the oldest ones stay out.
            let fits = |l: &[String]| l.join("\n\n").encode_utf16().count() <= 4096;
            let from = (0..lines.len() - 1).find(|i| fits(&lines[*i..])).unwrap_or(lines.len() - 1);
            text = lines[from..].join("\n\n");
            let _ = self.ask(me, "POST", &me.at("/messages/read"), full("")).await;
        }
        self.send(me, edit, &text, &[vec![key(format!("🔄 {}", self.t("refresh")), "messages")], self.back()]).await;
    }

    async fn lives(&self, me: &mut Known, edit: i64) {
        let rows = match self.ask(me, "GET", &me.at("/lives"), full("")).await {
            Ok(v) => v.as_array().cloned().unwrap_or_default(),
            Err(e) => return self.send(me, edit, &format!("⚠️ {e}"), &[self.back()]).await,
        };
        let (mut lines, mut keys): (_, Keys) = (vec![format!("🎥 {}", self.t("live_video"))], vec![]);
        for l in &rows {
            let word = |k: &str| l[k].as_str().unwrap_or_default();
            let (id, name, on) = (l["id"].as_i64().unwrap_or(0), word("name"), l["is_enabled"] == true);
            lines.push(match () {
                () if !on => format!("⚫️ {name}"),
                () if !word("error").is_empty() => format!("⚠️ {name}: {}", word("error")),
                () if word("status") != "on_air" => format!("⏳ {name}"),
                () => format!("🔴 {name}{}", l["viewers"].as_i64().map(|n| format!(": 👁 {n}")).unwrap_or_default()),
            });
            keys.push(vec![if on { key(format!("⏹ {name}"), format!("live:{id}:0")) } else { key(format!("▶️ {name}"), format!("live:{id}:1")) }]);
        }
        if rows.is_empty() {
            lines.push(self.t("no_live_videos_yet"));
        }
        keys.push(vec![key(format!("🔄 {}", self.t("refresh")), "lives")]);
        keys.push(self.back());
        self.send(me, edit, &lines.join("\n"), &keys).await;
    }

    /// Asks what to do with a voice message.
    async fn recording(&mut self, me: &mut Known, f: Sound) {
        self.stations(me).await;
        if !me.can("media") || f.file_size > 20 << 20 {
            return self.menu(me, 0).await;
        }
        self.s.remote.voices.lock().unwrap().insert(me.row.chat_id, f.file_id);
        let mut keys: Keys = vec![];
        if me.can("broadcast") {
            keys.push(vec![key(format!("🎙 {}", self.t("on_air_after_this_track")), "voice:next")]);
        }
        keys.push(vec![key(format!("💾 {}", self.t("keep_it_among_the_music")), "voice:")]);
        keys.push(vec![key(format!("🗑 {}", self.t("delete")), "voice:no")]);
        self.send(me, 0, &self.t("what_to_do_with_the_recording"), &keys).await;
    }

    async fn use_voice(&self, me: &mut Known, id: &str, message: i64, when: &str) {
        let file = self.s.remote.voices.lock().unwrap().remove(&me.row.chat_id);
        let Some(file) = file.filter(|_| when != "no") else {
            self.note(id, "").await;
            return self.send(me, message, "🗑", &[]).await;
        };
        let to = self.s.app.tmp(".voice");
        let done = async {
            self.s.app.telegram_file(&self.bot, &file, &to).await.map_err(|e| show(&self.lang, &e.pack()))?;
            let b = tokio::fs::read(&to).await.map_err(|e| e.to_string())?;
            let when = if when == "next" { "next" } else { "" };
            self.ask(me, "POST", &me.at(&format!("/voice?when={when}")), full(b)).await
        }
        .await;
        let _ = tokio::fs::remove_file(&to).await;
        match done {
            Err(e) => {
                self.note(id, "").await;
                self.send(me, message, &format!("⚠️ {e}"), &[]).await;
            }
            Ok(_) => {
                self.note(id, "✅").await;
                let what = if when == "next" { "on_air_after_this_track" } else { "keep_it_among_the_music" };
                self.send(me, message, &format!("✅ {}", self.t(what)), &[]).await;
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_link_is_good_once() {
        let all = Mutex::default();
        let (old, new) = (invite(&all, 1), invite(&all, 1));
        assert_eq!(invited(&all, &old), None, "a new one takes its place");
        let other = invite(&all, 2);
        assert_eq!((invited(&all, &new), invited(&all, &new), invited(&all, &other)), (Some(1), None, Some(2)));
        all.lock().unwrap().insert("x".into(), (3, Instant::now()));
        assert_eq!(invited(&all, "x"), None, "too late");
    }
}
