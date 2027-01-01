//! Discord: a bot joins the voice channels. Discord lets bots send sound only, no video.

use crate::account::{Call, Desk, Place, Problem, Service, problem};
use crate::ear::{Endless, Jar, RATE};
use async_trait::async_trait;
use futures_util::{SinkExt, StreamExt};
use reqwest::{Method, StatusCode};
use serde_json::{Value, json};
use songbird::driver::{Bitrate, Driver};
use songbird::input::{Input, RawAdapter, core::io::ReadOnlySource};
use songbird::{ConnectionInfo, CoreEvent, Event, EventContext, EventHandler, TrackEvent};
use std::collections::{BTreeMap, HashMap, HashSet};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::{Duration, Instant};
use symphonia as _;
use tokio::sync::{Notify, mpsc, watch};
use tokio::time::{interval, interval_at, sleep, timeout};
use tokio_tungstenite::tungstenite::Message;

const API: &str = "https://discord.com/api/v10";
/// What Discord asks of every program that calls it.
const AGENT: &str = "DiscordBot (https://github.com/BranchScope/openregia, 2.0)";
/// Servers, and who is in their voice channels.
const INTENTS: u64 = 1 | 1 << 7;

const ADMIN: u64 = 1 << 3;
const CONNECT: u64 = 1 << 20;
const SPEAK: u64 = 1 << 21;
/// Together with seeing the channels, writing in them, and asking to speak on a stage.
const WANTED: u64 = 1 << 10 | 1 << 11 | CONNECT | SPEAK | 1 << 32;
/// Who may use the commands that start and stop the calls.
const MANAGES: &str = "32";

const VOICE: u64 = 2;
const STAGE: u64 = 13;

#[derive(Clone, Debug, Default)]
struct Channel {
    name: String,
    kind: u64,
    order: i64,
    bitrate: u64,
    /// For whom (everybody, a role or a person), what is allowed and what is not.
    rules: Vec<(u64, u64, u64)>,
}

#[derive(Debug, Default)]
struct Guild {
    name: String,
    owner: u64,
    roles: HashMap<u64, u64>,
    /// The roles of the bot.
    mine: Vec<u64>,
    channels: HashMap<u64, Channel>,
    /// Who is in the voice channels, and whether it is a bot.
    inside: HashMap<u64, (u64, bool)>,
}

/// What Discord has told since the connection began.
#[derive(Debug, Default)]
struct World {
    me: u64,
    app: String,
    guilds: BTreeMap<u64, Guild>,
    /// Servers that have not been described yet.
    missing: HashSet<u64>,
    since: Option<Instant>,
}

/// They travel as text, because some languages cannot hold such large numbers.
fn id(v: &Value) -> u64 {
    v.as_str().and_then(|s| s.parse().ok()).or_else(|| v.as_u64()).unwrap_or_default()
}

fn list(v: &Value) -> &[Value] {
    v.as_array().map_or(&[], |l| l)
}

fn text(v: &Value) -> String {
    v.as_str().unwrap_or_default().into()
}

impl Channel {
    fn read(c: &Value) -> Option<(u64, Self)> {
        let kind = c["type"].as_u64().filter(|k| [VOICE, STAGE].contains(k))?;
        let rules = list(&c["permission_overwrites"]).iter().map(|r| (id(&r["id"]), id(&r["allow"]), id(&r["deny"]))).collect();
        Some((id(&c["id"]), Self { name: text(&c["name"]), kind, order: c["position"].as_i64().unwrap_or(0), bitrate: c["bitrate"].as_u64().unwrap_or(64000), rules }))
    }
}

impl Guild {
    fn read(g: &Value, me: u64) -> Self {
        let members: HashMap<_, _> = list(&g["members"]).iter().map(|m| (id(&m["user"]["id"]), m)).collect();
        let bot = |u| members.get(&u).is_some_and(|m| m["user"]["bot"] == true);
        Self {
            name: text(&g["name"]),
            owner: id(&g["owner_id"]),
            roles: list(&g["roles"]).iter().map(|r| (id(&r["id"]), id(&r["permissions"]))).collect(),
            mine: members.get(&me).map_or(vec![], |m| list(&m["roles"]).iter().map(id).collect()),
            channels: list(&g["channels"]).iter().filter_map(Channel::read).collect(),
            inside: list(&g["voice_states"]).iter().map(|v| (id(&v["user_id"]), (id(&v["channel_id"]), bot(id(&v["user_id"]))))).collect(),
        }
    }

    /// What the bot may do in a channel, as Discord says to work it out. `own` is the number of the server.
    fn may(&self, own: u64, me: u64, c: &Channel) -> u64 {
        let all = [own].iter().chain(&self.mine).filter_map(|r| self.roles.get(r)).fold(0, |a, p| a | p);
        if self.owner == me || all & ADMIN != 0 {
            return u64::MAX;
        }
        let rule = |of: &dyn Fn(u64) -> bool| c.rules.iter().filter(|r| of(r.0)).fold((0, 0), |(a, d), r| (a | r.1, d | r.2));
        [rule(&|r| r == own), rule(&|r| r != own && self.mine.contains(&r)), rule(&|r| r == me)].into_iter().fold(all, |p, (allow, deny)| p & !deny | allow)
    }
}

impl World {
    fn find(&self, channel: u64) -> Option<(u64, &Guild, &Channel)> {
        self.guilds.iter().find_map(|(n, g)| Some((*n, g, g.channels.get(&channel)?)))
    }

    fn places(&self) -> Vec<Place> {
        let mut all = vec![];
        for (n, g) in &self.guilds {
            let mut l: Vec<_> = g.channels.iter().filter(|(_, c)| g.may(*n, self.me, c) & CONNECT != 0).collect();
            l.sort_by_key(|(i, c)| (c.kind, c.order, **i));
            all.extend(l.into_iter().map(|(i, c)| Place {
                id: i.to_string(),
                title: format!("{}: {}", g.name, c.name),
                kind: if c.kind == STAGE { "stage" } else { "voice" },
            }));
        }
        all.truncate(300);
        all
    }

    /// The small changes. What is not listed here does not matter to us.
    fn learn(&mut self, what: &str, v: &Value) {
        let me = self.me;
        match what {
            "GUILD_CREATE" => {
                self.missing.remove(&id(&v["id"]));
                self.guilds.insert(id(&v["id"]), Guild::read(v, me));
            }
            "GUILD_DELETE" => {
                self.missing.remove(&id(&v["id"]));
                self.guilds.remove(&id(&v["id"]));
            }
            _ => {
                let own = if what == "GUILD_UPDATE" { &v["id"] } else { &v["guild_id"] };
                let Some(g) = self.guilds.get_mut(&id(own)) else { return };
                match what {
                    "GUILD_UPDATE" => (g.name, g.owner) = (text(&v["name"]), id(&v["owner_id"])),
                    "CHANNEL_CREATE" | "CHANNEL_UPDATE" => g.channels.extend(Channel::read(v)),
                    "CHANNEL_DELETE" => drop(g.channels.remove(&id(&v["id"]))),
                    "GUILD_ROLE_CREATE" | "GUILD_ROLE_UPDATE" => drop(g.roles.insert(id(&v["role"]["id"]), id(&v["role"]["permissions"]))),
                    "GUILD_ROLE_DELETE" => drop(g.roles.remove(&id(&v["role_id"]))),
                    "GUILD_MEMBER_UPDATE" if id(&v["user"]["id"]) == me => g.mine = list(&v["roles"]).iter().map(id).collect(),
                    "VOICE_STATE_UPDATE" => {
                        let (who, channel) = (id(&v["user_id"]), id(&v["channel_id"]));
                        if channel == 0 {
                            g.inside.remove(&who);
                        } else {
                            // Who is not known is a person: bots are known from their status.
                            let bot = v["member"]["user"]["bot"].as_bool().unwrap_or_else(|| g.inside.get(&who).is_some_and(|w| w.1));
                            g.inside.insert(who, (channel, bot));
                        }
                    }
                    _ => {}
                }
            }
        }
    }
}

/// How to reach the voice of a server. It comes in two pieces, and may change while the call goes on.
#[derive(Clone, Debug, Default, PartialEq)]
struct Link {
    channel: u64,
    session: String,
    endpoint: String,
    token: String,
}

impl Link {
    fn whole(&self) -> bool {
        self.channel != 0 && ![&self.session, &self.endpoint, &self.token].into_iter().any(String::is_empty)
    }
}

struct Joined {
    call: i64,
    link: watch::Sender<Link>,
}

/// How to go on after the connection to Discord fell.
enum Next {
    Again,
    FromScratch,
}

#[derive(Clone, Default)]
struct Session {
    url: String,
    id: String,
    last: Option<u64>,
}

pub struct Discord {
    api: String,
    world: Mutex<World>,
    joined: Mutex<HashMap<u64, Joined>>,
    /// The way to the connection, while there is one.
    out: Mutex<Option<mpsc::UnboundedSender<Value>>>,
    /// The last time that the connection was in trouble.
    shaky: Mutex<Option<Instant>>,
    shown: Mutex<String>,
    /// The voice is not sent: for the tests.
    mute: bool,
}

fn locked<T>(m: &Mutex<T>) -> MutexGuard<'_, T> {
    m.lock().unwrap_or_else(PoisonError::into_inner)
}

/// Notices when the voice ends by itself.
struct Ends(Arc<Notify>);

#[async_trait]
impl EventHandler for Ends {
    async fn act(&self, _: &EventContext<'_>) -> Option<Event> {
        self.0.notify_one();
        None
    }
}

impl Discord {
    pub fn new() -> Self {
        Self::at(API.into(), false)
    }

    fn at(api: String, mute: bool) -> Self {
        Self { api, world: Mutex::default(), joined: Mutex::default(), out: Mutex::default(), shaky: Mutex::default(), shown: Mutex::default(), mute }
    }

    fn send(&self, op: u64, d: Value) {
        if let Some(o) = &*locked(&self.out) {
            let _ = o.send(json!({"op": op, "d": d}));
        }
    }

    /// One request to Discord. When it says to wait, it waits.
    async fn ask(&self, d: &Desk, how: Method, path: &str, body: Value) -> Result<(StatusCode, Value), Problem> {
        for _ in 0..3 {
            let mut r = d.api.http.request(how.clone(), format!("{}{path}", self.api)).header("user-agent", AGENT).timeout(Duration::from_secs(20));
            r = r.header("authorization", format!("Bot {}", d.settings().token));
            if !body.is_null() {
                r = r.json(&body);
            }
            let r = r.send().await.map_err(|e| e.without_url())?;
            let code = r.status();
            let answer: Value = r.json().await.unwrap_or_default();
            if code != StatusCode::TOO_MANY_REQUESTS {
                return Ok((code, answer));
            }
            sleep(Duration::from_secs_f64(answer["retry_after"].as_f64().unwrap_or(1.0).clamp(0.1, 30.0))).await;
        }
        Err("too many requests".into())
    }

    /// One connection to Discord, until it falls.
    async fn talk(&self, d: &Arc<Desk>, me: &Arc<Self>, s: &mut Session) -> Result<Next, Problem> {
        let (line, _) = timeout(Duration::from_secs(20), tokio_tungstenite::connect_async(format!("{}/?v=10&encoding=json", s.url.trim_end_matches('/')))).await??;
        let (mut to, mut from) = line.split();
        let (out, mut todo) = mpsc::unbounded_channel();
        *locked(&self.out) = Some(out);
        let (mut beat, mut answered) = (None, true);
        let mut look = interval(Duration::from_secs(4));
        loop {
            let pulse = async {
                match &mut beat {
                    Some(b) => tokio::time::Interval::tick(b).await,
                    None => std::future::pending().await,
                }
            };
            let m = tokio::select! {
                m = timeout(Duration::from_secs(120), from.next()) => m,
                _ = pulse => {
                    if !answered {
                        return Ok(Next::Again); // nobody is on the other side any more
                    }
                    answered = false;
                    to.send(Message::text(json!({"op": 1, "d": s.last}).to_string())).await?;
                    continue;
                }
                Some(v) = todo.recv() => {
                    to.send(Message::text(v.to_string())).await?;
                    continue;
                }
                _ = look.tick() => {
                    self.look(d);
                    continue;
                }
            };
            let v: Value = match m {
                Ok(Some(Ok(Message::Text(t)))) => serde_json::from_str(&t)?,
                Ok(Some(Ok(Message::Close(Some(c))))) => {
                    return match u16::from(c.code) {
                        4004 => Err(problem("the_bot_token_is_wrong")),
                        4010..=4014 => Err(c.reason.to_string().into()),
                        1000 | 1001 | 4007 | 4009 => Ok(Next::FromScratch),
                        _ => Ok(Next::Again),
                    };
                }
                Ok(Some(Ok(Message::Ping(_) | Message::Pong(_) | Message::Binary(_) | Message::Frame(_)))) => continue,
                _ => return Ok(Next::Again),
            };
            match v["op"].as_u64() {
                Some(0) => {
                    s.last = v["s"].as_u64().or(s.last);
                    self.event(d, me, s, v["t"].as_str().unwrap_or_default(), &v["d"]);
                }
                Some(1) => to.send(Message::text(json!({"op": 1, "d": s.last}).to_string())).await?,
                Some(7) => return Ok(Next::Again),
                Some(9) => {
                    sleep(Duration::from_millis(rand::random_range(1000..5000))).await; // Discord wants it so
                    return Ok(if v["d"] == true { Next::Again } else { Next::FromScratch });
                }
                Some(10) => {
                    let every = Duration::from_millis(v["d"]["heartbeat_interval"].as_u64().unwrap_or(41250).max(100));
                    beat = Some(interval_at(tokio::time::Instant::now() + every.mul_f64(rand::random()), every));
                    let token = &d.settings().token;
                    let hello = if s.id.is_empty() {
                        let what = json!({"os": "linux", "browser": "openregia", "device": "openregia"});
                        json!({"op": 2, "d": {"token": token, "intents": INTENTS, "properties": what}})
                    } else {
                        json!({"op": 6, "d": {"token": token, "session_id": s.id, "seq": s.last}})
                    };
                    to.send(Message::text(hello.to_string())).await?;
                }
                Some(11) => answered = true,
                _ => {}
            }
        }
    }

    fn event(&self, d: &Arc<Desk>, me: &Arc<Self>, s: &mut Session, what: &str, v: &Value) {
        match what {
            "READY" => {
                s.id = text(&v["session_id"]);
                if let Some(u) = v["resume_gateway_url"].as_str().filter(|u| !u.is_empty()) {
                    s.url = u.into();
                }
                let (user, app) = (&v["user"], text(&v["application"]["id"]));
                let tag = text(&user["discriminator"]);
                let name = text(&user["username"]) + &if tag.is_empty() || tag == "0" { String::new() } else { format!("#{tag}") };
                {
                    let mut state = d.state();
                    state.name = name;
                    state.invite = format!("https://discord.com/oauth2/authorize?client_id={app}&scope=bot+applications.commands&permissions={WANTED}");
                }
                let missing = list(&v["guilds"]).iter().map(|g| id(&g["id"])).collect();
                *locked(&self.world) = World { me: id(&user["id"]), app, missing, since: Some(Instant::now()), ..Default::default() };
                locked(&self.shown).clear();
                let (d, me) = (d.clone(), me.clone());
                tokio::spawn(async move { me.teach(&d).await });
            }
            "RESUMED" => {
                *locked(&self.shaky) = Some(Instant::now());
                d.status("ready");
                return;
            }
            "INTERACTION_CREATE" => {
                let (d, me, v) = (d.clone(), me.clone(), v.clone());
                tokio::spawn(async move {
                    if let Err(e) = me.command(&d, &v).await {
                        tracing::warn!("Discord, a command: {}", e.detail);
                    }
                });
            }
            "VOICE_SERVER_UPDATE" => {
                if let Some(j) = locked(&self.joined).get(&id(&v["guild_id"])) {
                    j.link.send_modify(|l| (l.endpoint, l.token) = (text(&v["endpoint"]), text(&v["token"])));
                }
            }
            _ => {
                let mut w = locked(&self.world);
                w.learn(what, v);
                if what == "VOICE_STATE_UPDATE"
                    && id(&v["user_id"]) == w.me
                    && let Some(j) = locked(&self.joined).get(&id(&v["guild_id"]))
                {
                    j.link.send_modify(|l| (l.channel, l.session) = (id(&v["channel_id"]), text(&v["session_id"])));
                }
            }
        }
        let w = locked(&self.world);
        if d.state().status != "ready" && w.since.is_some() && w.missing.is_empty() {
            drop(w);
            self.look(d);
        }
    }

    /// Keeps the list of channels fresh, and the track on air next to the name of the bot.
    fn look(&self, d: &Desk) {
        {
            let w = locked(&self.world);
            // A server may be in trouble and never come.
            if !w.since.is_some_and(|s| w.missing.is_empty() || s.elapsed() > Duration::from_secs(5)) {
                return;
            }
            d.state().places = w.places();
        }
        if d.state().status != "ready" {
            d.status("ready");
        }
        let now: String = if d.calls().iter().any(|c| c.on_air()) { d.settings().now.chars().take(120).collect() } else { String::new() };
        let mut shown = locked(&self.shown);
        if *shown != now {
            let what = if now.is_empty() { json!([]) } else { json!([{"name": now, "type": 2}]) };
            self.send(3, json!({"since": null, "activities": what, "status": "online", "afk": false}));
            *shown = now;
        }
    }

    // ---------------------------------------------------------------- commands

    /// Tells Discord which commands there are, in the language of the station.
    async fn teach(&self, d: &Desk) {
        let s = d.settings();
        let all = ["play", "stop", "now"].map(|n| {
            let what: String = s.texts["commands"][n].as_str().unwrap_or(n).chars().take(100).collect();
            let perms = if n == "now" { Value::Null } else { MANAGES.into() };
            json!({"name": n, "type": 1, "description": what, "default_member_permissions": perms, "dm_permission": n == "now"})
        });
        let path = format!("/applications/{}/commands", locked(&self.world).app);
        match self.ask(d, Method::PUT, &path, json!(all)).await {
            Ok((c, _)) if c.is_success() => {}
            Ok((c, v)) => tracing::warn!("Discord did not take the commands: {c} {}", v["message"]),
            Err(e) => tracing::warn!("Discord did not take the commands: {}", e.detail),
        }
    }

    async fn command(&self, d: &Desk, v: &Value) -> Result<(), Problem> {
        if v["type"] != 2 {
            return Ok(());
        }
        let (name, guild) = (text(&v["data"]["name"]), id(&v["guild_id"]));
        let first = format!("/interactions/{}/{}/callback", id(&v["id"]), text(&v["token"]));
        let only_them = if name == "now" { 0 } else { 64 };
        let (mut place, mut title) = (String::new(), String::new());
        match name.as_str() {
            "play" => {
                let who = id(&v["member"]["user"]["id"]);
                let there = {
                    let w = locked(&self.world);
                    w.guilds.get(&guild).and_then(|g| {
                        let at = g.inside.get(&who)?.0;
                        Some((at.to_string(), format!("{}: {}", g.name, g.channels.get(&at)?.name)))
                    })
                };
                let Some(there) = there else {
                    let no = json!({"type": 4, "data": {"content": d.settings().text("join_a_channel_first"), "flags": 64}});
                    self.ask(d, Method::POST, &first, no).await?;
                    return Ok(());
                };
                (place, title) = there;
            }
            "stop" => {
                let here = |p: &str| locked(&self.world).guilds.get(&guild).is_some_and(|g| p.parse().is_ok_and(|p| g.channels.contains_key(&p)));
                let mut all = d.calls().into_iter().map(|c| c.settings.place.clone()).filter(|p| here(p));
                place = all.next().unwrap_or_default();
                for other in all {
                    let _ = d.api.command(d.id, "stop", &other, "").await;
                }
            }
            "now" => {}
            _ => return Ok(()),
        }
        self.ask(d, Method::POST, &first, json!({"type": 5, "data": {"flags": only_them}})).await?;
        let said = d.api.command(d.id, &name, &place, &title).await.map_err(|e| e.to_string())?;
        let said: String = if said.is_empty() { "OK".into() } else { said.chars().take(2000).collect() };
        let app = locked(&self.world).app.clone();
        self.ask(d, Method::PATCH, &format!("/webhooks/{app}/{}/messages/@original", text(&v["token"])), json!({"content": said})).await?;
        Ok(())
    }

    // ---------------------------------------------------------------- calls

    fn voice(&self, guild: u64, channel: Option<u64>) {
        self.send(4, json!({"guild_id": guild.to_string(), "channel_id": channel.map(|c| c.to_string()), "self_mute": false, "self_deaf": true}));
    }

    /// Connects the voice, or moves it to where Discord says.
    async fn reach(&self, driver: &mut Driver, guild: u64, l: &Link) -> Result<(), Problem> {
        if self.mute {
            return Ok(());
        }
        let n = |n: u64| std::num::NonZeroU64::new(n).ok_or_else(|| problem("discord_does_not_answer"));
        let info = ConnectionInfo {
            channel_id: n(l.channel)?.into(),
            guild_id: n(guild)?.into(),
            user_id: n(locked(&self.world).me)?.into(),
            endpoint: l.endpoint.clone(),
            session_id: l.session.clone(),
            token: l.token.clone(),
        };
        match timeout(Duration::from_secs(20), driver.connect(info)).await {
            Ok(Ok(())) => Ok(()),
            Ok(Err(e)) => Err(Problem { id: "discord_does_not_answer", detail: e.to_string() }),
            Err(_) => Err(problem("discord_does_not_answer")),
        }
    }
}

impl Default for Discord {
    fn default() -> Self {
        Self::new()
    }
}

/// The service, as the accounts hold it: what it starts on its own has to hold it too.
pub struct Shared(pub Arc<Discord>);

#[async_trait]
impl Service for Shared {
    async fn connect(&self, d: &Arc<Desk>) -> Result<(), Problem> {
        let me = &self.0;
        d.status("connecting");
        if d.settings().token.is_empty() {
            return Err(problem("the_setup_is_not_finished"));
        }
        let (code, v) = me.ask(d, Method::GET, "/gateway/bot", Value::Null).await?;
        if code == StatusCode::UNAUTHORIZED {
            return Err(problem("the_bot_token_is_wrong"));
        }
        let first = text(&v["url"]);
        if first.is_empty() {
            return Err(format!("{code} {}", v["message"]).into());
        }
        let mut s = Session { url: first.clone(), ..Default::default() };
        let mut tries = 0;
        loop {
            let began = Instant::now();
            let end = me.talk(d, me, &mut s).await;
            *locked(&me.out) = None;
            *locked(&me.shaky) = Some(Instant::now());
            d.status("connecting");
            tries = if began.elapsed() > Duration::from_secs(60) { 0 } else { tries + 1 };
            match end {
                Ok(Next::Again) => {}
                Ok(Next::FromScratch) => s = Session { url: first.clone(), ..Default::default() },
                Err(e) if !s.id.is_empty() && e.id == "the_service_answered_error" && tries < 5 => tracing::info!("Discord: {}", e.detail),
                Err(e) => return Err(e),
            }
            if tries >= 5 {
                return Ok(()); // the account waits longer and longer
            }
            sleep(Duration::from_secs(tries)).await;
        }
    }

    async fn disconnect(&self, _: &Desk) {
        *locked(&self.0.out) = None;
    }

    fn people(&self, c: &Call) -> Option<i64> {
        let (w, place) = (locked(&self.0.world), c.settings.place.parse().ok()?);
        let (_, g, _) = w.find(place)?;
        Some(g.inside.iter().filter(|(who, (at, bot))| *at == place && !bot && **who != w.me).count() as i64)
    }

    async fn play(&self, d: &Arc<Desk>, c: &Arc<Call>) -> Result<(), Problem> {
        let me = &self.0;
        if c.is_gone() {
            sleep(Duration::from_secs(10)).await; // OpenRegia is about to turn it off
        }
        c.back();
        let place = c.settings.place.parse().unwrap_or(0);
        let (guild, stage, bitrate) = {
            let w = locked(&me.world);
            let (n, g, ch) = w.find(place).ok_or_else(|| problem("the_bot_cannot_see_the_channel"))?;
            let may = g.may(n, w.me, ch);
            if may & CONNECT == 0 || may & SPEAK == 0 && ch.kind != STAGE {
                return Err(problem("the_bot_may_not_speak_there"));
            }
            (n, ch.kind == STAGE, ch.bitrate)
        };
        // One channel per server, Discord does not allow more: the last one asked for wins.
        for other in d.calls() {
            let same = other.settings.place.parse().is_ok_and(|p| locked(&me.world).find(p).is_some_and(|f| f.0 == guild));
            if other.settings.id != c.settings.id && other.on_air() && same {
                other.give_up(d).await;
            }
        }
        if locked(&me.joined).remove(&guild).is_some() {
            me.voice(guild, None);
        }
        if !timeout(Duration::from_secs(6), d.api.http.get(&c.settings.url).send()).await.is_ok_and(|r| r.is_ok_and(|r| r.status() == 200)) {
            return Err(problem("the_station_cannot_be_heard"));
        }
        let (link, mut news) = watch::channel(Link::default());
        locked(&me.joined).insert(guild, Joined { call: c.settings.id, link });
        me.voice(guild, Some(place));
        let mut now = match timeout(Duration::from_secs(20), news.wait_for(Link::whole)).await {
            Ok(Ok(l)) => l.clone(),
            _ => return Err(problem("discord_does_not_answer")),
        };
        let mut driver = Driver::new(songbird::Config::default());
        let lost = Arc::new(Notify::new());
        driver.add_global_event(CoreEvent::DriverDisconnect.into(), Ends(lost.clone()));
        driver.set_bitrate(Bitrate::Bits(bitrate.clamp(64_000, 384_000) as i32));
        me.reach(&mut driver, guild, &now).await?;
        if stage {
            // Without the right to speak by itself it stays among the public, and who runs the stage can call it.
            let _ = me.ask(d, Method::PATCH, &format!("/guilds/{guild}/voice-states/@me"), json!({"channel_id": place.to_string(), "suppress": false})).await;
        }
        let jar = Jar::default();
        let file = RawAdapter::new(ReadOnlySource::new(Endless::new(jar.clone())), RATE as u32, 2);
        let track = driver.play_only_input(Input::from(file));
        let _ = track.set_volume(c.settings.volume.clamp(1, 200) as f32 / 100.0);
        let broken = Arc::new(Notify::new());
        let _ = track.add_event(Event::Track(TrackEvent::Error), Ends(broken.clone()));
        c.live();
        let fill = jar.fill(&d.api, &c.settings.url);
        tokio::pin!(fill);
        loop {
            tokio::select! {
                () = &mut fill => return Ok(()),
                () = c.ended.notified() => return Ok(()),
                () = lost.notified() => break,
                () = broken.notified() => return Err(Problem { id: "the_station_cannot_be_heard", detail: "the sound cannot be read".into() }),
                r = news.changed() => {
                    if r.is_err() {
                        return Ok(()); // another call took its place
                    }
                    let l = news.borrow_and_update().clone();
                    if l.channel == 0 {
                        break;
                    }
                    if l.whole() && l != now {
                        me.reach(&mut driver, guild, &l).await?; // Discord moved it to another computer, or somebody to another channel
                        now = l;
                    }
                }
            }
        }
        // It is out of the channel and did not leave by itself: unless the network is to blame, somebody wanted it so. The news may come a
        // moment later than the end.
        let out = timeout(Duration::from_secs(1), news.wait_for(|l| l.channel == 0)).await.is_ok_and(|r| r.is_ok());
        if out && !locked(&me.shaky).is_some_and(|s| s.elapsed() < Duration::from_secs(20)) {
            c.give_up(d).await;
            return Ok(());
        }
        Err(problem("the_bot_was_sent_away"))
    }

    async fn leave(&self, _: &Desk, c: &Call) {
        let guild = {
            let mut all = locked(&self.0.joined);
            let guild = all.iter().find(|(_, j)| j.call == c.settings.id).map(|(g, _)| *g);
            guild.inspect(|g| drop(all.remove(g)))
        };
        if let Some(g) = guild {
            self.0.voice(g, None);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::account::{Account, CallSettings, Settings};
    use crate::api::Api;
    use tokio::io::{AsyncBufReadExt, AsyncReadExt, AsyncWriteExt, BufReader};
    use tokio::net::TcpListener;

    /// A make-believe Discord, with OpenRegia and a station behind the same address. It writes down what it is asked.
    struct Fake {
        at: String,
        asked: mpsc::UnboundedReceiver<(String, Value)>,
        tell: mpsc::UnboundedSender<Value>,
    }

    impl Fake {
        async fn new() -> Self {
            let (web, gate) = (TcpListener::bind("127.0.0.1:0").await.unwrap(), TcpListener::bind("127.0.0.1:0").await.unwrap());
            let (at, gate_at) = (format!("http://{}", web.local_addr().unwrap()), format!("ws://{}", gate.local_addr().unwrap()));
            let (note, asked) = mpsc::unbounded_channel();
            let (tell, mut told) = mpsc::unbounded_channel::<Value>();
            let n = note.clone();
            tokio::spawn(async move {
                while let Ok((c, _)) = web.accept().await {
                    let (n, gate) = (n.clone(), gate_at.clone());
                    tokio::spawn(async move {
                        let mut c = BufReader::new(c);
                        loop {
                            let (mut first, mut long) = (String::new(), 0);
                            if c.read_line(&mut first).await.unwrap_or(0) == 0 {
                                return;
                            }
                            loop {
                                let mut l = String::new();
                                c.read_line(&mut l).await.unwrap();
                                if l.trim().is_empty() {
                                    break;
                                }
                                if let Some(v) = l.to_lowercase().strip_prefix("content-length:") {
                                    long = v.trim().parse().unwrap();
                                }
                            }
                            let mut b = vec![0; long];
                            c.read_exact(&mut b).await.unwrap();
                            let what = first.rsplit_once(' ').unwrap().0.to_string();
                            if what == "GET /sound" {
                                let _ = c.write_all(b"HTTP/1.1 200 OK\r\ncontent-type: audio/wav\r\n\r\n").await;
                                while c.write_all(&[9; 17640]).await.is_ok() {
                                    sleep(Duration::from_millis(100)).await;
                                }
                                return;
                            }
                            let answer = match what.as_str() {
                                "GET /gateway/bot" => json!({"url": gate}),
                                "POST /api/bots/command" => json!({"text": "done"}),
                                _ => json!({}),
                            };
                            let _ = n.send((what, serde_json::from_slice(&b).unwrap_or_default()));
                            let answer = answer.to_string();
                            let _ = c.write_all(format!("HTTP/1.1 200 OK\r\ncontent-length: {}\r\n\r\n{answer}", answer.len()).as_bytes()).await;
                        }
                    });
                }
            });
            tokio::spawn(async move {
                while let Ok((c, _)) = gate.accept().await {
                    let (mut to, mut from) = tokio_tungstenite::accept_async(c).await.unwrap().split();
                    to.send(Message::text(r#"{"op":10,"d":{"heartbeat_interval":400}}"#)).await.unwrap();
                    loop {
                        tokio::select! {
                            m = from.next() => {
                                let Some(Ok(Message::Text(t))) = m else { break };
                                let v: Value = serde_json::from_str(&t).unwrap();
                                if v["op"] == 1 {
                                    to.send(Message::text(r#"{"op":11}"#)).await.unwrap();
                                } else {
                                    let _ = note.send((format!("op {}", v["op"]), v["d"].clone()));
                                }
                            }
                            Some(v) = told.recv() => {
                                if v == "fall" {
                                    break;
                                }
                                to.send(Message::text(v.to_string())).await.unwrap();
                            }
                        }
                    }
                }
            });
            Self { at, asked, tell }
        }

        fn say(&self, n: u64, what: &str, d: Value) {
            self.tell.send(json!({"op": 0, "s": n, "t": what, "d": d})).unwrap();
        }

        /// The next request of a kind, whatever comes before.
        async fn wait(&mut self, what: &str) -> Value {
            let all = async {
                loop {
                    let (w, v) = self.asked.recv().await.unwrap();
                    if w == what {
                        return v;
                    }
                }
            };
            timeout(Duration::from_secs(15), all).await.unwrap_or_else(|_| panic!("nobody asked for {what}"))
        }

        /// The bot asks to enter a channel, and Discord lets it in.
        async fn lets_in(&mut self, n: u64, channel: &str) {
            while self.wait("op 4").await["channel_id"] != channel {}
            self.say(n, "VOICE_STATE_UPDATE", json!({"guild_id": "9", "channel_id": channel, "user_id": "1", "session_id": "v"}));
            self.say(n + 1, "VOICE_SERVER_UPDATE", json!({"guild_id": "9", "endpoint": "voice.test", "token": "t"}));
        }
    }

    fn guild() -> Value {
        let voice = |id: &str, name: &str, kind: u64, rules: Value| json!({"id": id, "name": name, "type": kind, "position": 1, "bitrate": 96000, "permission_overwrites": rules});
        json!({
            "id": "9", "name": "Radio", "owner_id": "5",
            "roles": [{"id": "9", "permissions": (CONNECT | SPEAK).to_string()}, {"id": "20", "permissions": "0"}],
            "members": [{"user": {"id": "1", "bot": true}, "roles": ["20"]}, {"user": {"id": "3", "bot": true}, "roles": []}],
            "channels": [
                voice("11", "one", VOICE, json!([])), voice("12", "two", VOICE, json!([])), voice("13", "stage", STAGE, json!([])),
                voice("14", "closed", VOICE, json!([{"id": "9", "type": 0, "allow": "0", "deny": CONNECT.to_string()}])),
                voice("15", "for bots", VOICE, json!([{"id": "9", "type": 0, "allow": "0", "deny": CONNECT.to_string()}, {"id": "20", "type": 0, "allow": CONNECT.to_string(), "deny": "0"}])),
                {"id": "16", "name": "chat", "type": 0},
            ],
            "voice_states": [{"user_id": "2", "channel_id": "11"}, {"user_id": "3", "channel_id": "11"}],
        })
    }

    async fn until(what: &str, ok: impl Fn() -> bool) {
        for _ in 0..300 {
            if ok() {
                return;
            }
            sleep(Duration::from_millis(50)).await;
        }
        panic!("it never came: {what}");
    }

    #[tokio::test]
    async fn the_rules_of_the_calls() {
        let mut f = Fake::new().await;
        let token = std::env::temp_dir().join(format!("token-{}", std::process::id()));
        std::fs::write(&token, "secret").unwrap();
        let api = Arc::new(Api::new(f.at.clone(), token).unwrap());
        let call = |id: i64, place: &str| CallSettings { id, place: place.into(), volume: 100, url: format!("{}/sound", f.at), ..Default::default() };
        let texts = json!({"commands": {"play": "suona", "stop": "esce", "now": "in onda"}, "join_a_channel_first": "prima entra"});
        let settings = |calls: Vec<CallSettings>| Settings {
            id: 7,
            kind: "discord".into(),
            token: "x".into(),
            now: "A song".into(),
            texts: texts.clone(),
            calls,
            ..Default::default()
        };
        let (one, two) = (call(1, "11"), call(2, "12"));
        let me = Arc::new(Discord::at(f.at.clone(), true));
        let a = Account::new(api, settings(vec![]), Arc::new(Shared(me.clone())));
        let calls = |a: &Account| serde_json::to_value(a.report()).unwrap()["calls"].clone();

        assert_eq!(f.wait("op 2").await["intents"], 129);
        f.say(1, "READY", json!({"session_id": "s", "resume_gateway_url": "", "user": {"id": "1", "username": "radio", "discriminator": "0"}, "application": {"id": "77"}, "guilds": [{"id": "9", "unavailable": true}]}));
        assert_eq!(f.wait("PUT /applications/77/commands").await[0]["description"], "suona");
        assert_eq!(a.report().status, "connecting", "its server has not been described yet");
        f.say(2, "GUILD_CREATE", guild());
        until("ready", || a.report().status == "ready").await;
        let r = a.report();
        assert_eq!(
            r.places.iter().map(|p| (p.id.as_str(), p.title.as_str(), p.kind)).collect::<Vec<_>>(),
            [("11", "Radio: one", "voice"), ("12", "Radio: two", "voice"), ("15", "Radio: for bots", "voice"), ("13", "Radio: stage", "stage")]
        );
        assert!(r.name == "radio" && r.invite.contains("client_id=77"), "{r:?}");

        // A call, with a person and another bot in the channel, and the track next to the name.
        a.update(settings(vec![one.clone()]));
        f.lets_in(3, "11").await;
        until("the first call", || calls(&a)["1"]["status"] == "on_air").await;
        f.say(5, "VOICE_STATE_UPDATE", json!({"guild_id": "9", "channel_id": "11", "user_id": "4", "session_id": "z"}));
        until("two people", || calls(&a)["1"]["people"] == 2).await;
        assert_eq!(f.wait("op 3").await["activities"][0]["name"], "A song");

        // Another channel of the same server: only the last one stays, and turning the first one off does not touch it.
        a.update(settings(vec![one.clone(), two.clone()]));
        assert_eq!(f.wait("POST /api/bots/command").await, json!({"account": 7, "command": "closed", "place": "11", "title": ""}));
        f.lets_in(6, "12").await;
        until("the second call", || calls(&a)["2"]["status"] == "on_air").await;
        a.update(settings(vec![two.clone()]));
        sleep(Duration::from_millis(300)).await;
        assert!(calls(&a)["2"]["status"] == "on_air" && locked(&me.joined)[&9].call == 2, "stopping the old call must not touch the new one");

        // The commands.
        let order = |name: &str, who: &str| json!({"type": 2, "id": "50", "token": "tok", "guild_id": "9", "data": {"name": name}, "member": {"user": {"id": who}}});
        f.say(8, "INTERACTION_CREATE", order("play", "99"));
        assert_eq!(f.wait("POST /interactions/50/tok/callback").await["data"]["content"], "prima entra");
        f.say(9, "INTERACTION_CREATE", order("play", "4"));
        assert_eq!(f.wait("POST /api/bots/command").await, json!({"account": 7, "command": "play", "place": "11", "title": "Radio: one"}));
        assert_eq!(f.wait("PATCH /webhooks/77/tok/messages/@original").await["content"], "done");
        f.say(10, "INTERACTION_CREATE", order("stop", "4"));
        assert_eq!(f.wait("POST /api/bots/command").await["place"], "12");

        // The network falls: it goes on from where it was, and being out of the channel is not somebody's choice.
        f.tell.send("fall".into()).unwrap();
        assert_eq!(f.wait("op 6").await, json!({"token": "x", "session_id": "s", "seq": 10}));
        f.say(11, "RESUMED", json!({}));
        f.say(12, "VOICE_STATE_UPDATE", json!({"guild_id": "9", "channel_id": null, "user_id": "1", "session_id": "v"}));
        until("an error", || calls(&a)["2"]["error"] == "the_bot_was_sent_away").await;
        f.lets_in(13, "12").await;
        until("back by itself", || calls(&a)["2"]["status"] == "on_air").await;

        // Somebody sends it away: it must not come back uninvited.
        *locked(&me.shaky) = None;
        f.say(15, "VOICE_STATE_UPDATE", json!({"guild_id": "9", "channel_id": null, "user_id": "1", "session_id": "v"}));
        assert_eq!(f.wait("POST /api/bots/command").await, json!({"account": 7, "command": "closed", "place": "12", "title": ""}));
        sleep(Duration::from_secs(5)).await;
        while let Ok((w, v)) = f.asked.try_recv() {
            assert!(w != "op 4" || v["channel_id"].is_null(), "it came back uninvited");
        }
        a.close().await;
    }

    /// Who may enter where.
    #[test]
    fn what_may_be_done() {
        let mut g = Guild::read(&guild(), 1);
        let may = |g: &Guild, c: u64| g.may(9, 1, &g.channels[&c]) & CONNECT != 0;
        assert!(may(&g, 11) && !may(&g, 14) && may(&g, 15));
        g.mine.clear();
        assert!(!may(&g, 15), "the role opened it");
        g.owner = 1;
        assert!(may(&g, 14), "the owner goes everywhere");
        (g.owner, g.mine) = (5, vec![20]);
        g.roles.insert(20, ADMIN);
        assert!(may(&g, 14), "and so do administrators");
        g.roles.insert(20, 0);
        g.channels.get_mut(&14).unwrap().rules.push((1, CONNECT, 0));
        assert!(may(&g, 14), "the bot itself was let in");
    }
}
