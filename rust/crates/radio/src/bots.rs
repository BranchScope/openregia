//! The calls of Telegram and Discord are the job of another program (the `bots` folder), in its own optional container.
//! It asks for work every two seconds and says how things are going. The two share a secret, in a volume only they see.

use crate::engine::Engine;
use crate::{App, Noted, Result, clip, either, one_line, refuse};
use base::note;
use data::{BotAccount, BotCall, BotState, Time};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use std::collections::HashMap;
use std::path::Path;
use std::sync::Mutex;
use vault::locked;

/// This program, as the containers next to it see it.
const INSIDE: &str = "http://openregia:8080";
/// Seconds without news from the bots, to say that they are off.
const SILENT: f64 = 15.0;
/// How long a station may take to start again, in seconds.
const BACK: f64 = 20.0;

#[derive(Default)]
struct Known {
    token: String,
    seen: Time,
    /// When somebody last had the page of the calls open.
    looked: Time,
    states: HashMap<i64, BotReport>,
    /// Sign-ins in progress. Never written to the database.
    steps: HashMap<i64, BotStep>,
    /// When each station was last on air.
    on: HashMap<i64, Time>,
}

#[derive(Default)]
pub struct Bots(Mutex<Known>);

/// What the program says about an account.
#[derive(Clone, Debug, Default, Deserialize)]
#[serde(default)]
pub struct BotReport {
    #[serde(flatten)]
    state: BotState,
    detail: String,
    session: String,
    login_seq: i64,
    login_error: String,
    pub(crate) calls: HashMap<String, CallReport>,
    /// Comments written where the lives are.
    messages: Vec<BotMessage>,
    /// People in the lives of these chats, -1 when there is no live.
    pub(crate) watching: HashMap<String, i64>,
}

#[derive(Clone, Debug, Default, Deserialize)]
#[serde(default)]
pub(crate) struct CallReport {
    pub status: String,
    error: String,
    detail: String,
    since: i64,
    pub people: Option<i64>,
}

#[derive(Clone, Debug, Default, Deserialize)]
#[serde(default)]
pub struct BotMessage {
    pub chat: String,
    pub id: String,
    pub author: String,
    pub text: String,
    pub at: i64,
}

/// One step of the sign-in on Telegram.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct BotStep {
    seq: i64,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub phone: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub code: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub password: String,
}

/// What an account has to do.
#[derive(Clone, Debug, Serialize)]
pub struct BotWork {
    id: i64,
    kind: String,
    token: String,
    api_id: i64,
    api_hash: String,
    session: String,
    login: Option<BotStep>,
    now: String,
    texts: Value,
    calls: Vec<CallWork>,
    /// Chats with a live of ours, whose viewers have to be counted.
    watch: Vec<String>,
    /// Somebody is choosing a group: the list must be fresh.
    look: bool,
}

#[derive(Clone, Debug, Serialize)]
struct CallWork {
    id: i64,
    place: String,
    video: bool,
    quality: String,
    volume: i64,
    /// Pictures a second.
    frames: i64,
    url: String,
    fallback: String,
    video_url: String,
}

/// What the program of the bots knows how to explain.
const TROUBLES: [&str; 16] = [
    "the_setup_is_not_finished",
    "the_api_id_or_hash_is_wrong",
    "the_bot_token_is_wrong",
    "telegram_does_not_know_this_number",
    "the_code_is_wrong",
    "the_code_has_expired",
    "the_password_is_wrong",
    "too_many_attempts_try_later",
    "the_account_signed_out",
    "start_the_call_or_make_the_account_admin",
    "the_account_is_not_in_the_group",
    "the_station_cannot_be_heard",
    "the_bot_cannot_see_the_channel",
    "the_bot_may_not_speak_there",
    "discord_does_not_answer",
    "the_bot_was_sent_away",
];

fn explain(id: &str, detail: &str) -> String {
    match id {
        "" => String::new(),
        id if TROUBLES.contains(&id) => note(id, &[]),
        _ => note("the_service_answered_error", &[("error", &detail)]),
    }
}

impl Bots {
    pub fn token(&self) -> String {
        self.0.lock().unwrap().token.clone()
    }

    /// Whether a request comes from the program of the bots.
    pub fn allowed(&self, token: &str) -> bool {
        let k = self.0.lock().unwrap();
        !k.token.is_empty() && crate::same(token, &k.token)
    }

    /// What it says of an account, if it is running.
    pub(crate) fn report(&self, account: i64) -> Option<BotReport> {
        let k = self.0.lock().unwrap();
        k.states.get(&account).filter(|_| k.seen.ago() < SILENT).cloned()
    }

    /// Hands over one step of the sign-in.
    pub fn login(&self, account: i64, mut s: BotStep) {
        s.seq = Time::now().millis();
        self.0.lock().unwrap().steps.insert(account, s);
    }
}

impl App {
    /// Prepares the secret, if the volume shared with the bots is there.
    pub(crate) fn start_bots(&self) {
        let dir = crate::env("BOTS_DIR", "/bots");
        if !Path::new(&dir).is_dir() {
            return;
        }
        let p = Path::new(&dir).join("token");
        let mut token = std::fs::read_to_string(&p).unwrap_or_default().trim().to_string();
        if token.len() < 32 {
            token = hex::encode(vault::random::<32>());
            if let Err(e) = data_file(&p, token.as_bytes()) {
                tracing::warn!(err = %e, "the bots cannot be used");
                return;
            }
        }
        self.bots.0.lock().unwrap().token = token;
    }

    /// Whether that program is running.
    pub fn bots_on(&self) -> bool {
        self.bots.0.lock().unwrap().seen.ago() < SILENT
    }

    /// Takes the news from the bots, and returns what they have to do.
    pub async fn sync_bots(&self, reports: HashMap<i64, BotReport>) -> Result<Vec<BotWork>> {
        {
            let mut k = self.bots.0.lock().unwrap();
            (k.seen, k.states) = (Time::now(), reports.clone());
            // Done: codes and passwords do not stay around.
            k.steps.retain(|id, s| reports.get(id).is_none_or(|r| r.login_seq != s.seq));
        }
        for (id, r) in &reports {
            self.bot_chat(*id, &r.messages).await.noted("comments from Telegram");
            // The signed-in account now and then renews what it signs in with.
            if !r.session.is_empty()
                && let Some(mut b) = self.db.get::<BotAccount>(*id).await?.filter(|b| b.session != r.session)
            {
                b.session.clone_from(&r.session);
                self.db.update(&mut b, &["session"]).await?;
            }
        }
        if self.passive() || self.may_leave().is_err() {
            return Ok(vec![]);
        }
        let second = self.is_standby();
        let mut work = vec![];
        for b in self.db.all::<BotAccount>("WHERE is_enabled ORDER BY id", &[]).await? {
            // Telegram signs an account out if it connects from two servers at the same time.
            if locked(&b.token) || locked(&b.api_hash) || locked(&b.session) || second && b.kind == "telegram" {
                continue;
            }
            work.push(self.work_of(b).await?);
        }
        Ok(work)
    }

    async fn work_of(&self, b: BotAccount) -> Result<BotWork> {
        let e = self.engine(b.station_id);
        let (np, telegram) = (e.now_playing().await, b.kind == "telegram");
        let (login, look, token, back) = {
            let mut k = self.bots.0.lock().unwrap();
            if np.online {
                k.on.insert(b.station_id, Time::now());
            }
            // It is starting again: nobody leaves a call for that.
            let last = k.on.get(&b.station_id).copied().unwrap_or_default().max(self.started);
            (k.steps.get(&b.id).cloned(), k.looked.ago() < SILENT, k.token.clone(), e.st().is_enabled && last.ago() < BACK)
        };
        let mut calls = vec![];
        if np.online || back {
            // For when the sound of the station itself cannot be had.
            let best = np.mounts.iter().filter(|m| m.kind == "mount").map(|m| (sound_rank(&m.format, m.bitrate), &m.url)).filter(|(r, _)| *r >= 0);
            let listen = best.max_by_key(|(r, _)| *r).map_or(&np.listen_url, |(_, u)| u);
            let to = |what: &str, end: &str| format!("{INSIDE}/api/bots/{what}/{token}/{}{end}", b.station_id);
            for c in e.calls().await.iter().filter(|c| c.account_id == b.id) {
                let video = c.video && telegram;
                calls.push(CallWork {
                    id: c.id,
                    place: c.place.clone(),
                    video,
                    quality: c.quality.clone(),
                    volume: c.volume,
                    frames: if video { e.calls_pace().await } else { 0 },
                    url: to(if telegram { "opus" } else { "sound" }, ""), // Telegram takes the sound already encoded
                    fallback: format!("{INSIDE}{}", local_path(listen)),
                    video_url: if video { to("video", "/video.m3u8") } else { String::new() },
                });
            }
        }
        Ok(BotWork {
            now: np.now.as_ref().filter(|_| np.online).map(|n| n.text.clone()).unwrap_or_default(),
            texts: self.bot_texts(),
            watch: if telegram { e.telegram_lives().await } else { vec![] },
            id: b.id,
            kind: b.kind,
            token: b.token,
            api_id: b.api_id,
            api_hash: b.api_hash,
            session: b.session,
            login,
            calls,
            look,
        })
    }

    fn bot_texts(&self) -> Value {
        let t = |id| self.t(id, &[]);
        json!({
            "commands": {"play": t("bot_play"), "video": t("bot_video"), "stop": t("bot_stop"), "now": t("bot_now")},
            "only_in_groups": t("bot_only_in_groups"), "only_admins": t("bot_only_admins"), "join_a_channel_first": t("bot_join_a_channel_first"),
        })
    }

    /// Fills in how an account is doing.
    pub fn show_bot(&self, b: &mut BotAccount) {
        b.signed_in = !b.session.is_empty();
        let mut k = self.bots.0.lock().unwrap();
        k.looked = Time::now();
        let Some(r) = k.states.get(&b.id).filter(|_| b.is_enabled && k.seen.ago() < SILENT) else {
            b.state = Some(BotState { status: "off".into(), ..Default::default() });
            return;
        };
        let mut s = r.state.clone();
        s.error = explain(either(&s.error, &r.login_error), &r.detail);
        if k.steps.contains_key(&b.id) {
            s.need = "wait".into();
        }
        b.state = Some(s);
    }

    /// Fills in how a call is going.
    pub fn show_call(&self, c: &mut BotCall) {
        c.status = "off".into();
        c.viewers = self.watching("call", c.id).0;
        let r = self.bots.report(c.account_id).filter(|_| c.is_enabled);
        let Some(s) = r.as_ref().and_then(|r| r.calls.get(&c.id.to_string())) else { return };
        c.status.clone_from(&s.status);
        c.since = (s.since > 0).then(|| Time::from_unix(s.since));
        c.error = explain(&s.error, &s.detail);
    }

    /// Does what somebody asked in a chat, and returns the answer to write there.
    pub async fn bot_command(&self, account: i64, command: &str, place: &str, title: &str) -> Result<String> {
        let b = self.db.get::<BotAccount>(account).await?.ok_or(crate::Error::Missing)?;
        let e = self.engine(b.station_id);
        let np = e.now_playing().await;
        let t = |id| self.t(id, &[]);
        let named = |id, name: &str| self.t(id, &[("name", name.to_string())]);
        let name = &e.st().name;
        Ok(match command {
            "start" | "help" => {
                format!("{}\n\n/play {}\n/video {}\n/stop {}\n/now {}", named("bot_hello", name), t("bot_play"), t("bot_video"), t("bot_stop"), t("bot_now"))
            }
            "now" => {
                let Some(now) = np.now.as_ref().filter(|_| np.online) else { return Ok(named("bot_off_air", name)) };
                let next = np.next.as_ref().map(|n| format!("\n{}", named("next_track_name", &n.text))).unwrap_or_default();
                format!("{}{next}\n{}", now.text, np.public_url)
            }
            "play" | "video" => {
                if place.is_empty() {
                    return Ok(t("bot_only_in_groups"));
                }
                if b.kind == "telegram" && b.session.is_empty() {
                    return Ok(t("bot_no_account_yet"));
                }
                let known = self.db.one::<BotCall>("WHERE account_id = $1 AND place = $2", &[&b.id, &place]).await?;
                let mut c = known.unwrap_or_else(|| BotCall {
                    station_id: b.station_id,
                    account_id: b.id,
                    place: place.into(),
                    quality: "1080".into(),
                    volume: 100,
                    asked: true,
                    ..Default::default()
                });
                // Anyone can put the bot in a group of their own, where they are in charge: a new place starts with a yes from here.
                c.asked &= !b.open;
                (c.is_enabled, c.video) = (!c.asked, command == "video");
                if !title.is_empty() {
                    c.title = clip(&one_line(title), 200).into();
                }
                self.db.save(&mut c).await?;
                if c.asked {
                    let sql = "DELETE FROM bot_calls WHERE asked AND account_id = $1 AND id NOT IN (SELECT id FROM bot_calls WHERE asked AND account_id = $1 ORDER BY id DESC LIMIT 20)";
                    self.db.run(sql, &[&b.id]).await?;
                    return Ok(named("bot_ask_first", name));
                }
                e.sync_video().await;
                named(if np.online { "bot_here_i_come" } else { "bot_off_air" }, name)
            }
            "stop" | "closed" => {
                self.db.run("UPDATE bot_calls SET is_enabled = false WHERE account_id = $1 AND place = $2", &[&b.id, &place]).await?;
                e.sync_video().await;
                if command == "stop" { t("bot_bye") } else { String::new() }
            }
            _ => String::new(),
        })
    }
}

impl Engine {
    /// The calls that are turned on.
    pub async fn calls(&self) -> std::sync::Arc<Vec<BotCall>> {
        self.calls
            .get(crate::lives::LIVES_KEPT, || async {
                Ok(std::sync::Arc::new(self.app.db.all::<BotCall>("WHERE station_id = $1 AND is_enabled ORDER BY id", &[&self.id]).await?))
            })
            .await
    }

    /// Whether some call shows the video of the station: the best quality that they ask for, and its pictures a second.
    pub(crate) async fn bots_video(&self) -> Option<(String, String)> {
        let calls = self.calls().await;
        let best = calls.iter().filter(|c| c.video).max_by_key(|c| c.quality.parse::<i64>().unwrap_or(0));
        best.map(|c| (c.quality.clone(), c.frames.clone()))
    }
}

/// How good the addresses of a station are as a source. AAC says more with fewer bits. The Ogg family comes last: it starts a new stream at
/// every track, which would leave a hole in the sound.
pub(crate) fn sound_rank(format: &str, bitrate: i64) -> i64 {
    match format {
        "mp3" => bitrate * 10,
        "aac" => bitrate * 13,
        "aacplus" => bitrate * 11,
        _ => -1,
    }
}

fn local_path(u: &str) -> String {
    if u.starts_with('/') {
        return u.into(); // the radio has no public address yet
    }
    url::Url::parse(u).map_or("/".into(), |u| u[url::Position::BeforePath..url::Position::AfterQuery].into())
}

/// Cleans up what people write.
pub fn check_bot_account(b: &mut BotAccount) -> Result<()> {
    (b.token, b.api_hash) = (b.token.trim().into(), b.api_hash.trim().into());
    match &*b.kind {
        "telegram" if b.api_id <= 0 || b.api_hash.len() != 32 => refuse!("the_api_id_or_hash_is_wrong"),
        "telegram" => {}
        "discord" => (b.api_id, b.api_hash) = (0, String::new()),
        _ => refuse!("unknown_platform"),
    }
    if b.token.len() < 30 || b.token.contains([' ', '\t', '\r', '\n', '"', '\'']) {
        refuse!("the_bot_token_is_wrong");
    }
    Ok(())
}

pub fn check_bot_call(c: &mut BotCall) -> Result<()> {
    if c.place.parse::<i64>().unwrap_or(0) == 0 {
        refuse!("choose_where_to_play");
    }
    if !(1..=200).contains(&c.volume) {
        c.volume = 100;
    }
    if crate::platforms::quality(&c.quality).is_none() {
        c.quality = "1080".into();
    }
    c.frames = crate::platforms::clean_frames(&c.frames).into();
    Ok(())
}

/// A file that only we read.
pub(crate) fn data_file(p: &Path, b: &[u8]) -> std::io::Result<()> {
    use std::io::Write;
    use std::os::unix::fs::OpenOptionsExt;
    std::fs::OpenOptions::new().create(true).write(true).truncate(true).mode(0o600).open(p)?.write_all(b)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn accounts() {
        let good = BotAccount { kind: "telegram".into(), token: format!(" {} ", "1".repeat(40)), api_id: 5, api_hash: "a".repeat(32), ..Default::default() };
        let mut b = good.clone();
        assert!(check_bot_account(&mut b).is_ok() && b.token.len() == 40);
        for bad in [
            BotAccount { api_id: 0, ..good.clone() },
            BotAccount { api_hash: "a".into(), ..good.clone() },
            BotAccount { token: "short".into(), ..good.clone() },
            BotAccount { token: format!("{} {}", "1".repeat(20), "1".repeat(20)), ..good.clone() },
            BotAccount { kind: "icq".into(), ..good.clone() },
        ] {
            assert!(check_bot_account(&mut bad.clone()).is_err(), "{bad:?}");
        }
        let mut d = BotAccount { kind: "discord".into(), ..good };
        assert!(check_bot_account(&mut d).is_ok() && d.api_id == 0 && d.api_hash.is_empty());
    }

    #[test]
    fn calls() {
        let mut c = BotCall { place: "-1001".into(), volume: 900, quality: "9000".into(), frames: "75".into(), ..Default::default() };
        assert!(check_bot_call(&mut c).is_ok());
        assert_eq!((c.volume, &*c.quality, &*c.frames), (100, "1080", ""));
        assert!(check_bot_call(&mut BotCall { place: "here".into(), ..Default::default() }).is_err());
    }

    #[test]
    fn addresses() {
        assert_eq!(local_path("https://radio.example/listen/a/b.mp3?x=1#z"), "/listen/a/b.mp3?x=1");
        assert_eq!(local_path("nothing"), "/");
        assert!(sound_rank("aac", 128) > sound_rank("mp3", 128) && sound_rank("ogg", 500) < 0);
    }

    #[test]
    fn what_the_bots_say() {
        let r: BotReport = serde_json::from_value(json!({"status": "ready", "name": "x", "need": "", "places": [{"id": "1", "title": "a", "kind": "group"}],
            "login_seq": 7, "calls": {"3": {"status": "on_air", "people": 4}}, "watching": {"-100": -1}}))
        .unwrap();
        assert_eq!((r.state.status.as_str(), r.login_seq, r.calls["3"].people, r.watching["-100"]), ("ready", 7, Some(4), -1));
        assert!(explain("strange", "boom").contains("boom") && explain("", "x").is_empty());
    }
}
