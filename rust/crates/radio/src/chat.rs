//! The comments of every platform where the station is live, in one list. They stay in memory only: nobody asked those who write to be
//! remembered.

use crate::bots::BotMessage;
use crate::engine::Engine;
use crate::viewers::{self, Data, Items, NO_ANSWER, NO_CHANNEL, NO_KEYS, With, escape, telegram_chat};
use crate::{App, Error, Result, clip, refuse, said, token};
use base64::prelude::{BASE64_STANDARD, Engine as _};
use data::{BotAccount, LiveVideo, Time};
use film::Comment;
use reqwest::Method;
use serde::{Deserialize, Serialize};
use serde_json::json;
use std::collections::{HashMap, HashSet, VecDeque};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};
use tokio::io::{AsyncBufReadExt, AsyncReadExt, AsyncWriteExt, BufReader};
use tokio::task::AbortHandle;
use tokio::time::{sleep, timeout};

const KEPT: usize = 300;
/// How long a comment stays in the video.
const SHOWN: Duration = Duration::from_secs(12);

#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct ChatMessage {
    pub id: String,
    pub platform: String,
    /// The name of the live.
    pub place: String,
    pub author: String,
    pub text: String,
    pub at: Time,
}

/// How the chat of a live is doing.
#[derive(Clone, Debug, Serialize)]
pub struct ChatSource {
    pub platform: String,
    pub name: String,
    /// Why it does not arrive.
    pub error: String,
}

#[derive(Default)]
pub(crate) struct Room {
    list: VecDeque<ChatMessage>,
    seen: HashSet<String>,
    /// Somebody was looking.
    asked: Option<Instant>,
    sources: HashMap<i64, Source>,
    shown: Option<(Comment, Instant)>,
}

struct Source {
    live: LiveVideo,
    task: AbortHandle,
    error: String,
}

impl Drop for Source {
    fn drop(&mut self) {
        self.task.abort();
    }
}

/// The key that Kick signs with.
#[derive(Default)]
pub(crate) struct KickKey {
    key: Option<(Arc<Vec<u8>>, Instant)>,
    tried: Option<Instant>,
}

impl Engine {
    /// Takes a comment that has just arrived.
    pub(crate) async fn add_chat(self: &Arc<Self>, mut m: ChatMessage) {
        (m.text, m.author) = (clip(m.text.trim(), 500).into(), clip(m.author.trim(), 80).into());
        if m.text.is_empty() || self.vote_from_chat(&m.platform, &m.author, &m.text) {
            return; // a number is not worth a line in front of the host
        }
        if m.at == Time::ZERO {
            m.at = Time::now();
        }
        m.id = format!("{} {}", m.platform, if m.id.is_empty() { token(8) } else { m.id });
        {
            let mut r = self.chat.lock().unwrap();
            if !r.seen.insert(m.id.clone()) {
                return;
            }
            r.list.push_back(m.clone());
            if r.list.len() > KEPT
                && let Some(old) = r.list.pop_front()
            {
                r.seen.remove(&old.id);
            }
        }
        self.quiz_from_chat(&m.platform, &m.author, &m.text).await;
        self.app.bus.tell(self.id, "chat", &m, false);
    }

    /// The latest comments, where they come from, and the one in the video.
    pub fn chat(&self) -> (Vec<ChatMessage>, Vec<ChatSource>, Option<Comment>) {
        let mut r = self.chat.lock().unwrap();
        r.asked = Some(Instant::now());
        let mut from: Vec<_> = r.sources.values().map(|s| ChatSource { platform: s.live.platform.clone(), name: s.live.name.clone(), error: s.error.clone() }).collect();
        from.sort_by(|a, b| (&a.platform, &a.name).cmp(&(&b.platform, &b.name)));
        let list = r.list.iter().cloned().collect();
        drop(r);
        (list, from, self.chosen())
    }

    /// The comment that somebody of the station put in the video, while it stays there.
    pub(crate) fn chosen(&self) -> Option<Comment> {
        self.chat.lock().unwrap().shown.as_ref().filter(|s| s.1.elapsed() < SHOWN).map(|s| s.0.clone())
    }

    /// Puts a comment in the video for a while. An empty id takes it away.
    pub async fn show_comment(self: &Arc<Self>, id: &str) -> Result<()> {
        {
            let mut r = self.chat.lock().unwrap();
            r.shown = None;
            if !id.is_empty() {
                let m = r.list.iter().find(|m| m.id == id).ok_or_else(|| said!("that_comment_is_no_longer_there"))?;
                let c = Comment { author: m.author.clone(), text: m.text.clone() };
                r.shown = Some((c, Instant::now()));
            }
        }
        self.refresh_video();
        if !id.is_empty() {
            let me = self.clone();
            tokio::spawn(async move {
                sleep(SHOWN + Duration::from_millis(100)).await;
                me.refresh_video();
            });
        }
        Ok(())
    }

    /// Opens the chat of the lives on air and closes the others.
    async fn follow_chat(self: &Arc<Self>) {
        let on: HashMap<i64, LiveVideo> = self.live_ones().await.into_iter().map(|l| (l.id, l)).collect();
        let mut r = self.chat.lock().unwrap();
        let who = |l: &LiveVideo| (l.channel.clone(), l.app_id.clone(), l.app_secret.clone(), l.key.clone());
        r.sources.retain(|id, s| on.get(id).is_some_and(|l| who(l) == who(&s.live)));
        for (id, l) in on {
            if r.sources.contains_key(&id) {
                continue;
            }
            let (me, live) = (self.clone(), l.clone());
            let task = tokio::spawn(async move { me.read_chat(live).await }).abort_handle();
            r.sources.insert(id, Source { live: l, task, error: String::new() });
        }
    }

    fn chat_state(&self, live: i64, why: Option<Error>) {
        if let Some(s) = self.chat.lock().unwrap().sources.get_mut(&live) {
            s.error = why.map(|e| e.pack()).unwrap_or_default();
        }
    }

    async fn read_chat(self: Arc<Self>, l: LiveVideo) {
        let first = Duration::from_secs(5);
        let mut wait = first;
        loop {
            let start = Instant::now();
            let r = match &*l.platform {
                "twitch" => self.twitch_chat(&l).await,
                "youtube" => self.youtube_chat(&l).await,
                "kick" => self.kick_chat(&l).await,
                "telegram" => self.telegram_chat(&l).await,
                _ => return self.chat_state(l.id, Some(said!("this_platform_keeps_its_comments_to_itself"))),
            };
            self.chat_state(l.id, r.err().map(for_chat));
            if start.elapsed() > Duration::from_secs(60) {
                wait = first;
            }
            sleep(wait).await;
            wait = (wait * 2).min(Duration::from_secs(120));
        }
    }

    /// The chat of Twitch is open to whoever wants to read it, without an account.
    async fn twitch_chat(self: &Arc<Self>, l: &LiveVideo) -> Result<()> {
        if l.channel.is_empty() {
            refuse!("write_the_name_of_the_channel");
        }
        let silent = |_| said!(NO_ANSWER);
        let u = url::Url::parse(&crate::env("TWITCH_CHAT", "tls://irc.chat.twitch.tv:6697")).map_err(crate::other)?;
        let (host, port) = (u.host_str().unwrap_or_default().to_string(), u.port().unwrap_or(6697));
        let c = timeout(Duration::from_secs(10), tokio::net::TcpStream::connect((&*host, port))).await.map_err(|_| said!(NO_ANSWER))?.map_err(silent)?;
        let mut c: Box<dyn crate::Line> = if u.scheme() == "tls" {
            let name = rustls::pki_types::ServerName::try_from(host).map_err(crate::other)?;
            Box::new(crate::outside::connector()?.connect(name, c).await.map_err(silent)?)
        } else {
            Box::new(c)
        };
        let nick = 10000 + Time::now().0.unsigned_abs() % 80000;
        c.write_all(format!("CAP REQ :twitch.tv/tags\r\nNICK justinfan{nick}\r\nJOIN #{}\r\n", l.channel).as_bytes()).await.map_err(silent)?;
        let mut c = BufReader::with_capacity(1 << 16, c);
        loop {
            let mut line = vec![];
            // It says something every five minutes.
            let read = timeout(Duration::from_secs(7 * 60), (&mut c).take(1 << 16).read_until(b'\n', &mut line)).await;
            if !matches!(read, Ok(Ok(n)) if n > 0) {
                refuse!(NO_ANSWER);
            }
            let line = String::from_utf8_lossy(&line);
            let line = line.trim_end_matches(['\r', '\n']);
            if let Some(rest) = line.strip_prefix("PING") {
                c.get_mut().write_all(format!("PONG{rest}\r\n").as_bytes()).await.map_err(silent)?;
            } else if let Some(m) = parse_twitch(line) {
                self.add_chat(ChatMessage { place: l.name.clone(), ..m }).await;
            } else if line.contains(" JOIN #") {
                self.chat_state(l.id, None);
            }
        }
    }

    /// On YouTube every question costs, so it is asked only while somebody looks.
    async fn youtube_chat(self: &Arc<Self>, l: &LiveVideo) -> Result<()> {
        #[derive(Default, Deserialize)]
        #[serde(default, rename_all = "camelCase")]
        struct Snippet {
            display_message: String,
            published_at: String,
        }
        #[derive(Default, Deserialize)]
        #[serde(default, rename_all = "camelCase")]
        struct Author {
            display_name: String,
        }
        #[derive(Default, Deserialize)]
        #[serde(default, rename_all = "camelCase")]
        struct Said {
            id: String,
            snippet: Snippet,
            author_details: Author,
        }
        #[derive(Default, Deserialize)]
        #[serde(default, rename_all = "camelCase")]
        struct Page {
            next_page_token: String,
            polling_interval_millis: u64,
            items: Vec<Said>,
        }
        let v = &self.app.viewers;
        if l.channel.is_empty() || l.app_secret.is_empty() {
            refuse!(NO_KEYS);
        }
        v.youtube(l).await?; // it finds which video is live
        let hdr = [("X-Goog-Api-Key", &*l.app_secret)];
        let to = format!("{}videos?part=liveStreamingDetails&id={}", v.at.youtube, escape(&v.youtube_live(l)));
        let r: Items<viewers::Video> = v.ask(Method::GET, &to, &hdr, With::Nothing).await.1?;
        let chat = r.items.into_iter().next().and_then(|v| v.live).map(|l| l.active_live_chat_id).filter(|c| !c.is_empty());
        let chat = escape(&chat.ok_or_else(|| said!("the_chat_of_this_live_is_off"))?);
        self.chat_state(l.id, None);
        let mut page = String::new();
        loop {
            let looking = self.chat.lock().unwrap().asked.is_some_and(|t| t.elapsed() < Duration::from_secs(60));
            let mut wait = Duration::from_secs(5);
            if looking {
                let to = format!("{}liveChat/messages?part=snippet,authorDetails&maxResults=200&liveChatId={chat}&pageToken={}", v.at.youtube, escape(&page));
                let r: Page = v.ask(Method::GET, &to, &hdr, With::Nothing).await.1?;
                for x in r.items {
                    self.add_chat(ChatMessage {
                        id: x.id,
                        platform: "youtube".into(),
                        place: l.name.clone(),
                        author: x.author_details.display_name,
                        text: x.snippet.display_message,
                        at: Time::parse(&x.snippet.published_at).unwrap_or_default(),
                    })
                    .await;
                }
                (page, wait) = (r.next_page_token, Duration::from_millis(r.polling_interval_millis).max(Duration::from_secs(10)));
            }
            sleep(wait).await;
        }
    }

    /// Kick calls this server for every comment, at the address written in its app.
    async fn kick_chat(self: &Arc<Self>, l: &LiveVideo) -> Result<()> {
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct Channel {
            broadcaster_user_id: i64,
        }
        if !self.app.settings().base_url.starts_with("https://") {
            refuse!("kick_sends_its_comments_only_to_https");
        }
        let v = &self.app.viewers;
        let r: Data<Channel> = v.as_app(l, &v.at.kick_tokens, &format!("{}channels?slug={}", v.at.kick, escape(&l.channel))).await?;
        let who = r.data.first().ok_or_else(|| said!(NO_CHANNEL))?.broadcaster_user_id;
        let ask = json!({"broadcaster_user_id": who, "method": "webhook", "events": [{"name": "chat.message.sent", "version": 1}]});
        let auth = format!("Bearer {}", v.app_token(l).await?);
        v.ask::<serde_json::Value>(Method::POST, &format!("{}events/subscriptions", v.at.kick), &[("Authorization", &auth)], With::Json(&ask)).await.1?;
        self.chat_state(l.id, None);
        std::future::pending().await
    }

    /// The linked account reads the chat where the live is.
    async fn telegram_chat(self: &Arc<Self>, l: &LiveVideo) -> Result<()> {
        loop {
            match self.app.count_telegram(l).await {
                Err(e) if !viewers::is(&e, viewers::NOT_LIVE) => return Err(e),
                _ => self.chat_state(l.id, None),
            }
            sleep(Duration::from_secs(20)).await;
        }
    }
}

/// Says it for who is waiting for the comments: the same accounts and keys also count the viewers.
fn for_chat(e: Error) -> Error {
    for (id, say) in [
        (viewers::NO_ACCOUNT, "to_read_the_comments_link_a_telegram_account"),
        (NO_KEYS, "to_read_the_comments_add_the_channel_and_the_key"),
        (viewers::SILENT, "this_platform_keeps_its_comments_to_itself"),
    ] {
        if viewers::is(&e, id) {
            return said!(say);
        }
    }
    e
}

/// Reads "@display-name=Anna;id=x;… :anna!anna@anna.tmi.twitch.tv PRIVMSG #radio :Hello".
fn parse_twitch(line: &str) -> Option<ChatMessage> {
    let (tags, line) = match line.strip_prefix('@') {
        Some(l) => l.split_once(' ')?,
        None => ("", line),
    };
    let tag = |k: &str| tags.split(';').filter_map(|x| x.split_once('=')).find(|x| x.0 == k).map(|x| x.1).unwrap_or_default();
    let (from, rest) = line.strip_prefix(':').unwrap_or(line).split_once(" PRIVMSG ")?;
    let (_, text) = rest.split_once(" :")?;
    let nick = from.split('!').next().unwrap_or_default();
    let mut author = String::new();
    let mut it = tag("display-name").chars();
    while let Some(c) = it.next() {
        author.push(match c {
            '\\' => match it.next() {
                Some('s') => ' ',
                Some(':') => ';',
                Some(x) => x,
                None => break,
            },
            c => c,
        });
    }
    if author.is_empty() {
        author = nick.into();
    }
    let text = text.strip_prefix("\x01ACTION ").unwrap_or(text);
    Some(ChatMessage { id: tag("id").into(), platform: "twitch".into(), author, text: text.strip_suffix('\x01').unwrap_or(text).into(), ..Default::default() })
}

impl App {
    /// Every few seconds: opens the chats of the lives on air and closes the others.
    pub(crate) async fn follow_chats(&self) {
        for e in self.engines() {
            e.follow_chat().await;
        }
    }

    /// Takes a comment that Kick delivers. Its signature says that it really comes from there.
    pub async fn kick_event(&self, id: &str, at: &str, signature: &str, b: &[u8]) -> Result<()> {
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct Channel {
            channel_slug: String,
        }
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct Sender {
            username: String,
        }
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct Event {
            message_id: String,
            broadcaster: Channel,
            sender: Sender,
            content: String,
        }
        if Time::parse(at).is_none_or(|t| t.ago().abs() > 600.0) {
            refuse!("this_request_is_too_old");
        }
        let sig = BASE64_STANDARD.decode(signature).map_err(crate::other)?;
        let key = self.kick_key().await?;
        let mut whole = format!("{id}.{at}.").into_bytes();
        whole.extend_from_slice(b);
        signed(&key, &whole, &sig)?;
        let m: Event = serde_json::from_slice(b)?;
        let slug = m.broadcaster.channel_slug.to_lowercase();
        for l in self.db.all::<LiveVideo>("WHERE platform = 'kick' AND is_enabled AND channel = $1", &[&slug]).await? {
            self.engine(l.station_id)
                .add_chat(ChatMessage {
                    id: m.message_id.clone(),
                    platform: "kick".into(),
                    place: l.name,
                    author: m.sender.username.clone(),
                    text: m.content.clone(),
                    ..Default::default()
                })
                .await;
        }
        Ok(())
    }

    async fn kick_key(&self) -> Result<Arc<Vec<u8>>> {
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct Key {
            public_key: String,
        }
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct Given {
            data: Key,
        }
        let mut k = self.kick.lock().await;
        if let Some((key, _)) = k.key.as_ref().filter(|k| k.1.elapsed() < Duration::from_secs(24 * 3600)) {
            return Ok(key.clone());
        }
        // Anyone can knock here: Kick isn't to be asked every time.
        if k.tried.is_some_and(|t| t.elapsed() < Duration::from_secs(30)) {
            refuse!(NO_ANSWER);
        }
        k.tried = Some(Instant::now());
        let r: Given = self.viewers.ask(Method::GET, &format!("{}public-key", self.viewers.at.kick), &[], With::Nothing).await.1?;
        let key = Arc::new(pem(&r.data.public_key).ok_or_else(|| said!(NO_ANSWER))?);
        k.key = Some((key.clone(), Instant::now()));
        Ok(key)
    }

    /// Takes the comments that the account of a station has read.
    pub(crate) async fn bot_chat(&self, account: i64, list: &[BotMessage]) -> Result<()> {
        if list.is_empty() {
            return Ok(());
        }
        let Some(b) = self.db.get::<BotAccount>(account).await? else { return Ok(()) };
        let e = self.engine(b.station_id);
        let lives = e.lives().await;
        for m in list {
            if let Some(l) = lives.iter().find(|l| l.platform == "telegram" && telegram_chat(l) == m.chat) {
                e.add_chat(ChatMessage {
                    id: m.id.clone(),
                    platform: "telegram".into(),
                    place: l.name.clone(),
                    author: m.author.clone(),
                    text: m.text.clone(),
                    at: Time::from_unix(m.at),
                })
                .await;
            }
        }
        Ok(())
    }
}

/// What is inside "-----BEGIN PUBLIC KEY-----".
fn pem(s: &str) -> Option<Vec<u8>> {
    let b: String = s.split("-----").nth(2)?.split_whitespace().collect();
    BASE64_STANDARD.decode(b).ok().filter(|b| !b.is_empty())
}

fn signed(key: &[u8], what: &[u8], sig: &[u8]) -> Result<()> {
    use aws_lc_rs::signature::{RSA_PKCS1_2048_8192_SHA256, UnparsedPublicKey};
    UnparsedPublicKey::new(&RSA_PKCS1_2048_8192_SHA256, key).verify(what, sig).map_err(|_| crate::other("wrong signature"))
}

/// One question to Kick at a time.
pub(crate) type Kick = tokio::sync::Mutex<KickKey>;

/// The rooms of the stations.
pub(crate) type Chat = Mutex<Room>;

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn comments_of_twitch() {
        for (line, id, author, text) in [
            (r"@badge-info=;display-name=Anna\sB;id=x1;mod=0 :anna!anna@anna.tmi.twitch.tv PRIVMSG #radio :Hello: how are you?", "x1", "Anna B", "Hello: how are you?"),
            (":bob!bob@bob.tmi.twitch.tv PRIVMSG #radio :\x01ACTION dances\x01", "", "bob", "dances"),
        ] {
            let m = parse_twitch(line).unwrap();
            assert_eq!((&*m.id, &*m.author, &*m.text, &*m.platform), (id, author, text, "twitch"));
        }
        for line in ["", "@a=b", ":tmi.twitch.tv 001 justinfan1 :Welcome", ":x!x@x JOIN #radio", "@a=b :x PRIVMSG #radio"] {
            assert_eq!(parse_twitch(line), None, "{line}");
        }
    }

    #[test]
    fn what_kick_signs() {
        use aws_lc_rs::encoding::AsDer;
        use aws_lc_rs::rsa::{KeyPair, KeySize};
        use aws_lc_rs::signature::{KeyPair as _, RSA_PKCS1_SHA256};
        let k = KeyPair::generate(KeySize::Rsa2048).unwrap();
        let der: aws_lc_rs::encoding::PublicKeyX509Der = k.public_key().as_der().unwrap();
        let text = format!("-----BEGIN PUBLIC KEY-----\n{}\n-----END PUBLIC KEY-----\n", BASE64_STANDARD.encode(der.as_ref()));
        let mut sig = vec![0; k.public_modulus_len()];
        k.sign(&RSA_PKCS1_SHA256, &aws_lc_rs::rand::SystemRandom::new(), b"id.at.{}", &mut sig).unwrap();
        let key = pem(&text).unwrap();
        assert!(signed(&key, b"id.at.{}", &sig).is_ok());
        assert!(signed(&key, b"id.at.{ }", &sig).is_err());
        assert_eq!(pem("nothing"), None);
    }
}
