//! Telegram: a bot answers the commands written in the groups, an account joins the calls (bots are not allowed to).

mod reel;
mod room;
mod sign;
#[cfg(test)]
mod tests;

use crate::account::{Call, Comment, Desk, Place, Problem, Service, Settings, problem};
use async_trait::async_trait;
use grammers_client::message::{InputMessage, Message};
use grammers_client::peer::Peer;
use grammers_client::sender::{ConnectionParams, SenderPoolFatHandle, UpdatesConfiguration};
use grammers_client::session::storages::MemorySession;
use grammers_client::session::types::{PeerId, PeerInfo, PeerKind, PeerRef, UpdateState, UpdatesState};
use grammers_client::session::updates::UpdatesLike;
use grammers_client::session::{Session, SessionData};
use grammers_client::tl::{enums, functions, types};
use grammers_client::update::Update;
use grammers_client::{Client, InvocationError, SenderPool};
use room::{Keys, Room};
use serde_json::Value;
use std::collections::HashMap;
use std::sync::atomic::{AtomicI64, Ordering};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::{Duration, Instant};
use tokio::sync::{Notify, mpsc};
use tokio::time::{sleep, timeout};

const NAMES: [&str; 6] = ["start", "help", "now", "play", "video", "stop"];
/// Comments waiting to be handed over.
const COMMENTS: usize = 100;
/// The list of the groups gets old after this long, in seconds: with somebody looking at it, and without.
const LOOKED: u64 = 20;
const ALONE: u64 = 3600;
/// A command written this long ago, in seconds, while the bot was away, is not carried out anymore.
const OLD: i64 = 300;

fn locked<T>(m: &Mutex<T>) -> MutexGuard<'_, T> {
    m.lock().unwrap_or_else(PoisonError::into_inner)
}

/// A connection to Telegram.
#[derive(Clone)]
struct Line {
    it: Client,
    handle: SenderPoolFatHandle,
    memory: Arc<MemorySession>,
}

type News = mpsc::Receiver<UpdatesLike>;

impl Line {
    fn open(api_id: i32, memory: Arc<MemorySession>) -> (Self, News) {
        let who = ConnectionParams { device_model: "OpenRegia".into(), system_version: "Radio".into(), app_version: "OpenRegia".into(), ..Default::default() };
        let SenderPool { runner, handle, updates } = SenderPool::with_configuration(memory.clone(), api_id, who);
        tokio::spawn(runner.run());
        (Self { it: Client::new(handle.clone()), handle, memory }, updates)
    }

    fn close(&self) {
        self.it.disconnect();
    }

    /// Where a chat is, if it has been seen. In the address of a call it has the number that everybody knows.
    async fn place(&self, chat: i64) -> Option<PeerRef> {
        self.memory.peer_ref(PeerId::from_bot_api_dialog_id(chat)?).await.ok()?
    }
}

/// The voice chat of a group we are in.
#[derive(Clone)]
struct Inside {
    call: i64,
    room: types::InputGroupCall,
    sound: u32,
    lost: Arc<Notify>,
}

#[derive(Default)]
pub struct Telegram {
    /// The servers of Telegram, for the tests.
    servers: Option<Arc<SessionData>>,
    bot: Mutex<Option<Line>>,
    me: Mutex<Option<Line>>,
    /// What the bot signed in with: a new sign-in for each connection would be too many.
    bot_memory: Mutex<Option<Arc<MemorySession>>>,
    sign: tokio::sync::Mutex<sign::Sign>,
    /// The step of the sign-in already taken.
    step: AtomicI64,
    /// When the groups of the account were last read.
    listed: Mutex<Option<Instant>>,
    /// The voice chat open in each group.
    rooms: Mutex<HashMap<i64, types::InputGroupCall>>,
    /// When each group was last asked to let the account in.
    invited: Mutex<HashMap<i64, Instant>>,
    inside: Mutex<HashMap<i64, Inside>>,
    /// People in the voice chats we play in.
    crowd: Mutex<HashMap<String, i64>>,
    /// Where the comments of the lives are written, and the group next to each channel.
    talk: Mutex<HashMap<i64, String>>,
    linked: Mutex<HashMap<i64, i64>>,
}

fn wrong_app(e: &InvocationError) -> bool {
    e.is("API_ID_INVALID") || e.is("API_ID_PUBLISHED_FLOOD")
}

fn signed_out(e: &InvocationError) -> bool {
    matches!(e, InvocationError::Rpc(r) if r.code == 401) || e.is("AUTH_KEY_DUPLICATED")
}

fn outside(e: &InvocationError) -> bool {
    ["CHANNEL_PRIVATE", "CHANNEL_INVALID", "PEER_ID_INVALID", "CHAT_ID_INVALID", "USER_NOT_PARTICIPANT", "CHAT_FORBIDDEN"].iter().any(|n| e.is(n))
}

fn may_not(e: &InvocationError) -> bool {
    ["CHAT_ADMIN_REQUIRED", "GROUPCALL_FORBIDDEN", "CHAT_WRITE_FORBIDDEN"].iter().any(|n| e.is(n))
}

/// Groups and channels only, while we are in there.
fn place_of(p: &Peer) -> Option<Place> {
    let (kind, there) = match p {
        Peer::Group(g) => match &g.raw {
            enums::Chat::Chat(c) => ("group", !c.left && !c.deactivated),
            enums::Chat::Channel(c) => ("group", !c.left),
            _ => ("group", false),
        },
        Peer::Channel(c) => ("channel", !c.raw.left),
        _ => return None,
    };
    there.then(|| Place { id: p.id().bot_api_dialog_id_unchecked().to_string(), title: p.name().unwrap_or_default().into(), kind })
}

fn news_in(u: enums::Updates) -> Vec<enums::Update> {
    match u {
        enums::Updates::Updates(u) => u.updates,
        enums::Updates::Combined(u) => u.updates,
        enums::Updates::UpdateShort(u) => vec![u.update],
        _ => vec![],
    }
}

fn of(call: &enums::InputGroupCall) -> Option<&types::InputGroupCall> {
    if let enums::InputGroupCall::Call(c) = call { Some(c) } else { None }
}

impl Telegram {
    // ---------------------------------------------------------------- connection

    /// The bot, signed in.
    async fn connect_bot(&self, s: &Settings) -> Result<(Line, News), Problem> {
        let memory = locked(&self.bot_memory).get_or_insert_with(|| Arc::new(self.blank().into())).clone();
        let (line, news) = Line::open(s.api_id, memory);
        *locked(&self.bot) = Some(line.clone());
        if !line.it.is_authorized().await.map_err(|e| if wrong_app(&e) { problem("the_api_id_or_hash_is_wrong") } else { e.into() })?
            && let Err(e) = line.it.bot_sign_in(&s.token, &s.api_hash).await
        {
            return Err(match e {
                e if wrong_app(&e) => problem("the_api_id_or_hash_is_wrong"),
                e if e.is("ACCESS_TOKEN_*") => problem("the_bot_token_is_wrong"),
                e => e.into(),
            });
        }
        Ok((line, news))
    }

    fn blank(&self) -> SessionData {
        let Some(s) = &self.servers else { return SessionData::default() };
        SessionData { home_dc: s.home_dc, dc_options: s.dc_options.clone(), ..Default::default() }
    }

    /// Follows what happens from now on. It comes back when Telegram cannot be reached for a while.
    async fn follow(&self, d: &Arc<Desk>, me: &Arc<Self>, line: Line, news: News, bot: bool) -> Result<(), Problem> {
        let enums::updates::State::State(s) = line.it.invoke(&functions::updates::GetState {}).await?;
        let now = UpdatesState { pts: s.pts, qts: s.qts, date: s.date, seq: s.seq, channels: vec![] };
        line.memory.set_update_state(UpdateState::All(now)).await?;
        let mut all = line.it.stream_updates(news, UpdatesConfiguration { catch_up: true }).await?;
        // A line that fell comes back when something is asked, and only then Telegram tells the news again.
        let every = Duration::from_secs(if self.servers.is_some() { 1 } else { 30 });
        let awake = async {
            loop {
                sleep(every).await;
                match line.it.invoke(&functions::updates::GetState {}).await {
                    Err(e) if signed_out(&e) => return e,
                    _ => {}
                }
            }
        };
        let mut wrong = 0;
        let listen = async {
            loop {
                match all.next_raw().await {
                    Ok((u, state, peers)) => {
                        wrong = 0;
                        if !bot {
                            let gone = |p: PeerId| peers.get(p).is_some_and(|p| place_of(p).is_none());
                            self.happened(d, me, &u, gone);
                        }
                        if let Update::NewMessage(m) = Update::from_raw(&line.it, u, state, peers) {
                            if !bot {
                                self.comment(d, &m);
                            } else if !m.outgoing() && m.date().as_second() > base::time::unix() - OLD {
                                let (d, line) = (d.clone(), line.clone());
                                tokio::spawn(async move {
                                    if let Err(e) = command(&d, &line, m.into_inner()).await {
                                        tracing::warn!("Telegram, a command: {}", e.detail);
                                    }
                                });
                            }
                        }
                    }
                    Err(e) if signed_out(&e) || wrong >= 10 => return e,
                    Err(_) => {
                        wrong += 1;
                        sleep(Duration::from_secs(3 * wrong)).await;
                    }
                }
            }
        };
        let e = tokio::select! { e = listen => e, e = awake => e };
        Err(if signed_out(&e) && !bot { problem("the_account_signed_out") } else { e.into() })
    }

    /// News about the calls.
    fn happened(&self, d: &Arc<Desk>, me: &Arc<Self>, u: &enums::Update, gone: impl Fn(PeerId) -> bool) {
        let all: Vec<(i64, Inside)> = locked(&self.inside).iter().map(|(chat, i)| (*chat, i.clone())).collect();
        let over: Option<i64> = match u {
            enums::Update::GroupCall(u) => match &u.call {
                enums::GroupCall::Discarded(c) => all.iter().find(|(_, i)| i.room.id == c.id).map(|x| x.0),
                enums::GroupCall::Call(_) => None,
            },
            enums::Update::GroupCallParticipants(u) => {
                // Out of the call, but not of the group: the account is in there from somewhere else, perhaps.
                let out = |p: &enums::GroupCallParticipant| {
                    let enums::GroupCallParticipant::Participant(p) = p;
                    p.left.then_some(p.source as u32)
                };
                let left: Vec<u32> = u.participants.iter().filter_map(out).collect();
                all.iter().filter(|(_, i)| Some(i.room.id) == of(&u.call).map(|c| c.id) && left.contains(&i.sound)).for_each(|(_, i)| i.lost.notify_one());
                None
            }
            enums::Update::Channel(u) => PeerId::channel(u.channel_id).filter(|p| gone(*p)).map(|p| p.bot_api_dialog_id_unchecked()),
            enums::Update::Chat(u) => PeerId::chat(u.chat_id).filter(|p| gone(*p)).map(|p| p.bot_api_dialog_id_unchecked()),
            _ => None,
        };
        let Some(i) = over.and_then(|chat| locked(&self.inside).remove(&chat)) else { return };
        for c in d.calls().into_iter().filter(|c| c.settings.id == i.call) {
            let (d, me) = (d.clone(), me.clone());
            tokio::spawn(async move {
                locked(&me.rooms).retain(|_, r| r.id != i.room.id);
                c.give_up(&d).await;
            });
        }
    }

    /// The groups and channels of the account.
    async fn list(&self, d: &Desk, me: &Line) -> Result<(), InvocationError> {
        let (mut all, mut found) = (me.it.iter_dialogs().limit(300), vec![]);
        while let Some(x) = all.next().await? {
            found.extend(place_of(x.peer()));
        }
        found.truncate(200);
        d.state().places = found;
        *locked(&self.listed) = Some(Instant::now());
        Ok(())
    }

    /// Somebody has the page of the calls open: a group joined a moment ago must be in the list.
    async fn keep_listed(&self, d: &Desk, me: &Line) -> Result<(), Problem> {
        loop {
            sleep(Duration::from_secs(3)).await;
            let old = if d.settings().look { LOOKED } else { ALONE };
            if locked(&self.listed).is_none_or(|l| l.elapsed().as_secs() > old) {
                match self.list(d, me).await {
                    Err(e) if signed_out(&e) => return Err(problem("the_account_signed_out")),
                    Err(_) => sleep(Duration::from_secs(30)).await,
                    Ok(()) => {}
                }
            }
        }
    }

    // ---------------------------------------------------------------- how many people

    /// Every half minute, how many people are in our calls and in the lives that OpenRegia sends by itself.
    async fn count(&self, d: &Desk, me: &Line) -> Result<(), Problem> {
        loop {
            sleep(Duration::from_secs(5)).await;
            let mut wait = 25;
            let known: Vec<String> = d.state().places.iter().map(|p| p.id.clone()).collect();
            // In a small group the number has no prefix.
            let small = |chat: &str| format!("-{}", chat.strip_prefix("-100").unwrap_or(chat));
            let lives: Vec<(String, String)> = d.settings().watch.iter().map(|w| (w.clone(), if known.contains(w) { w.clone() } else { small(w) })).collect();
            let calls: Vec<String> = d.calls().iter().filter(|c| c.on_air()).map(|c| c.settings.place.clone()).collect();
            let mut all: Vec<&String> = calls.iter().chain(lives.iter().map(|l| &l.1).filter(|l| known.contains(l))).collect();
            all.sort_unstable();
            all.dedup();
            let (mut crowd, mut talk) = (HashMap::new(), HashMap::new());
            for chat in all {
                let Ok(n) = chat.parse() else { continue };
                match self.people_in(me, n).await {
                    Ok(people) => {
                        crowd.insert(chat.clone(), people);
                        for (watched, _) in lives.iter().filter(|l| people >= 0 && l.1 == *chat) {
                            talk.insert(n, watched.clone());
                            talk.extend(locked(&self.linked).get(&n).map(|l| (*l, watched.clone())));
                        }
                    }
                    Err(InvocationError::Rpc(e)) if e.is("FLOOD_WAIT") => {
                        wait = wait.max(u64::from(e.value.unwrap_or(0)) + 5);
                        break;
                    }
                    Err(_) => {}
                }
            }
            d.state().watching = lives.iter().filter_map(|(w, p)| Some((w.clone(), *crowd.get(p)?))).collect();
            *locked(&self.talk) = talk;
            crowd.retain(|k, v| *v >= 0 && calls.contains(k));
            *locked(&self.crowd) = crowd;
            sleep(Duration::from_secs(wait)).await;
        }
    }

    /// How many people are in the voice chat of a group, -1 when there is none.
    async fn people_in(&self, me: &Line, chat: i64) -> Result<i64, InvocationError> {
        let ask = async |room: types::InputGroupCall| match me.it.invoke(&functions::phone::GetGroupCall { call: room.into(), limit: 1 }).await {
            Ok(enums::phone::GroupCall::Call(c)) => Ok(if let enums::GroupCall::Call(c) = c.call { Some(c.participants_count as i64) } else { None }),
            Err(InvocationError::Rpc(e)) if e.code == 400 || e.code == 403 => Ok(None),
            Err(e) => Err(e),
        };
        let room = locked(&self.rooms).get(&chat).cloned();
        if let Some(room) = room {
            if let Some(n) = ask(room).await? {
                return Ok(n);
            }
            locked(&self.rooms).remove(&chat);
        }
        let Some(room) = self.room(me, chat).await? else { return Ok(-1) };
        Ok(ask(room).await?.unwrap_or(-1))
    }

    /// The voice chat of a group, if there is one.
    async fn room(&self, me: &Line, chat: i64) -> Result<Option<types::InputGroupCall>, InvocationError> {
        let place = me.place(chat).await.ok_or(InvocationError::Dropped("a chat never seen"))?;
        let enums::messages::ChatFull::Full(full) = if place.id.kind() == PeerKind::Channel {
            me.it.invoke(&functions::channels::GetFullChannel { channel: place.into() }).await?
        } else {
            me.it.invoke(&functions::messages::GetFullChat { chat_id: place.id.bare_id_unchecked() }).await?
        };
        let (room, linked) = match full.full_chat {
            enums::ChatFull::Full(c) => (c.call, None),
            enums::ChatFull::ChannelFull(c) => (c.call, c.linked_chat_id),
            _ => (None, None),
        };
        if let Some(l) = linked.and_then(PeerId::channel) {
            locked(&self.linked).insert(chat, l.bot_api_dialog_id_unchecked());
        }
        let room = room.as_ref().and_then(of).cloned();
        locked(&self.rooms).extend(room.clone().map(|r| (chat, r)));
        Ok(room)
    }

    /// What people write where a live is, or in the group of its channel.
    fn comment(&self, d: &Desk, m: &Message) {
        let chat = m.peer_id().bot_api_dialog_id_unchecked();
        let Some(live) = locked(&self.talk).get(&chat).cloned() else { return };
        if m.outgoing() || m.text().is_empty() || m.text().starts_with('/') {
            return;
        }
        let name = match m.sender() {
            Some(Peer::User(u)) => u.full_name(),
            Some(p) => p.name().unwrap_or_default().into(),
            None => String::new(),
        };
        let author = if name.trim().is_empty() { "Telegram".into() } else { name };
        let one = Comment { chat: live, id: format!("{chat}/{}", m.id()), author, text: m.text().chars().take(500).collect(), at: m.date().as_second() };
        let all = &mut d.state().messages;
        all.push(one);
        let old = all.len().saturating_sub(COMMENTS);
        all.drain(..old);
    }

    // ---------------------------------------------------------------- calls

    /// Brings the account into the group, if the bot is allowed to invite people. Only for a call turned on in OpenRegia: anyone can add the
    /// bot to a group of their own, and the account must not follow it there by itself.
    async fn invite(&self, d: &Desk, me: &Line, chat: i64) -> Result<bool, InvocationError> {
        if locked(&self.invited).get(&chat).is_some_and(|t| t.elapsed() < Duration::from_secs(600)) {
            return Ok(false); // it did not work a moment ago: Telegram is not to be bothered at every attempt
        }
        locked(&self.invited).insert(chat, Instant::now());
        self.list(d, me).await?; // perhaps it is in there already, since a moment ago
        if d.state().places.iter().any(|p| p.id == chat.to_string()) {
            return Ok(true);
        }
        let (Some(bot), Some(id)) = (locked(&self.bot).clone(), PeerId::from_bot_api_dialog_id(chat)) else { return Ok(false) };
        let place = bot.place(chat).await.unwrap_or_else(|| id.to_ambient_ref());
        let ask = functions::messages::ExportChatInvite {
            legacy_revoke_permanent: false,
            request_needed: false,
            peer: place.into(),
            expire_date: None,
            usage_limit: Some(1),
            title: None,
            subscription_pricing: None,
        };
        let link = match bot.it.invoke(&ask).await {
            Ok(enums::ExportedChatInvite::ChatInviteExported(l)) => l,
            Ok(_) => return Ok(false),
            Err(e) => {
                tracing::warn!("the bot could not invite the account: {e}");
                return Ok(false);
            }
        };
        let hash = link.link.rsplit('/').next().unwrap_or_default().trim_start_matches('+').to_string();
        match me.it.invoke(&functions::messages::ImportChatInvite { hash }).await {
            Ok(enums::messages::ChatInviteJoinResult::Ok(_)) => {}
            Ok(_) => return Ok(false), // it wants somebody to answer some questions first
            Err(e) if e.is("USER_ALREADY_PARTICIPANT") => {}
            Err(e) => {
                tracing::warn!("the account could not go in: {e}");
                return Ok(false);
            }
        }
        self.list(d, me).await?;
        Ok(true)
    }

    /// The voice chat of a group, opened if nobody did.
    async fn enter(&self, me: &Line, chat: i64) -> Result<types::InputGroupCall, InvocationError> {
        if let Some(r) = self.room(me, chat).await? {
            return Ok(r);
        }
        let peer = me.place(chat).await.ok_or(InvocationError::Dropped("a chat never seen"))?.into();
        let ask = functions::phone::CreateGroupCall { rtmp_stream: false, peer, random_id: rand::random(), title: None, schedule_date: None };
        let made = me.it.invoke(&ask).await?;
        let new = news_in(made).into_iter().find_map(|u| match u {
            enums::Update::GroupCall(types::UpdateGroupCall { call: enums::GroupCall::Call(c), .. }) => {
                Some(types::InputGroupCall { id: c.id, access_hash: c.access_hash })
            }
            _ => None,
        });
        new.ok_or(InvocationError::Dropped("the new call is not there"))
    }

    async fn join(&self, me: &Line, room: &types::InputGroupCall, keys: &Keys, video: bool) -> Result<Value, InvocationError> {
        let ask = functions::phone::JoinGroupCall {
            muted: false,
            video_stopped: !video,
            call: room.clone().into(),
            join_as: enums::InputPeer::PeerSelf,
            invite_hash: None,
            public_key: None,
            block: None,
            params: types::DataJson { data: keys.asks().to_string() }.into(),
        };
        let answer = news_in(me.it.invoke(&ask).await?).into_iter().find_map(|u| match u {
            enums::Update::GroupCallConnection(c) if !c.presentation => {
                let enums::DataJson::Json(j) = c.params;
                serde_json::from_str(&j.data).ok()
            }
            _ => None,
        });
        answer.ok_or(InvocationError::Dropped("no way into the call"))
    }

    /// Comes back when Telegram says that we are not in the call anymore.
    async fn still_there(&self, me: &Line, i: &Inside) {
        loop {
            tokio::select! {
                () = i.lost.notified() => return,
                () = sleep(Duration::from_secs(10)) => {}
            }
            let source = i.sound as i32;
            match me.it.invoke(&functions::phone::CheckGroupCall { call: i.room.clone().into(), sources: vec![source] }).await {
                Ok(l) if l.contains(&source) => {}
                Err(InvocationError::Rpc(e)) if !e.is("GROUPCALL_*") => {}
                Ok(_) | Err(InvocationError::Rpc(_)) => return,
                Err(_) => {}
            }
        }
    }

    /// Goes out, if we are in there.
    async fn out(&self, call: i64) {
        let found = {
            let mut all = locked(&self.inside);
            let chat = all.iter().find(|(_, i)| i.call == call).map(|(c, _)| *c);
            chat.and_then(|c| all.remove(&c))
        };
        let me = locked(&self.me).clone();
        if let (Some(i), Some(me)) = (found, me) {
            let _ = me.it.invoke(&functions::phone::LeaveGroupCall { call: i.room.into(), source: i.sound as i32 }).await;
        }
    }
}

// ---------------------------------------------------------------- commands in the groups

/// The command in a message, if it is for this bot.
fn asked<'a>(text: &'a str, me: &str) -> Option<&'a str> {
    let first = text.strip_prefix('/')?.split_whitespace().next()?;
    let (name, who) = first.split_once('@').unwrap_or((first, me));
    who.eq_ignore_ascii_case(me).then_some(name)
}

async fn command(d: &Desk, line: &Line, m: Message) -> Result<(), Problem> {
    let me = d.state().name.trim_start_matches('@').to_string();
    let Some(name) = asked(m.text(), &me).map(str::to_lowercase).filter(|n| NAMES.contains(&n.as_str())) else { return Ok(()) };
    let say = |t: &str| InputMessage::new().text(t).link_preview(false);
    let group = matches!(m.peer(), Some(Peer::Group(_)));
    if ["play", "video", "stop"].contains(&name.as_str()) {
        let no = if !group {
            "only_in_groups"
        } else if !in_charge(line, &m).await {
            "only_admins"
        } else {
            ""
        };
        if !no.is_empty() {
            m.reply(say(d.settings().text(no))).await?;
            return Ok(());
        }
    }
    let place = if group { m.peer_id().bot_api_dialog_id_unchecked().to_string() } else { String::new() };
    let title = m.peer().and_then(Peer::name).unwrap_or_default();
    let said = d.api.command(d.id, &name, &place, title).await.map_err(|e| e.to_string())?;
    if !said.is_empty() {
        m.reply(say(&said)).await?;
    }
    Ok(())
}

async fn in_charge(line: &Line, m: &Message) -> bool {
    if m.sender_id() == Some(m.peer_id()) {
        return true; // an administrator without a name
    }
    let (Ok(Some(chat)), Ok(Some(who))) = (m.peer_ref().await, m.sender_ref().await) else { return false };
    who.id.kind() == PeerKind::User && line.it.get_permissions(chat, who).await.is_ok_and(|p| p.is_admin())
}

/// The service, as the accounts hold it: what it starts on its own has to hold it too.
#[derive(Default)]
pub struct Shared(pub Arc<Telegram>);

#[async_trait]
impl Service for Shared {
    async fn connect(&self, d: &Arc<Desk>) -> Result<(), Problem> {
        let me = &self.0;
        self.disconnect(d).await;
        d.status("connecting");
        let s = d.settings();
        if s.api_id == 0 || s.api_hash.is_empty() || s.token.is_empty() {
            return Err(problem("the_setup_is_not_finished"));
        }
        let (bot, bot_news) = me.connect_bot(&s).await?;
        let who = bot.it.get_me().await?;
        let name = who.username().unwrap_or_default();
        {
            let mut state = d.state();
            state.name = format!("@{name}");
            state.invite = format!("https://t.me/{name}?startgroup=openregia&admin=invite_users+manage_video_chats");
        }
        let text = |v: &Value| v.as_str().unwrap_or_default().to_string();
        let commands =
            s.texts["commands"].as_object().into_iter().flatten().map(|(k, v)| types::BotCommand { command: k.clone(), description: text(v), ephemeral: false }.into());
        let _ = bot.it.invoke(&functions::bots::SetBotCommands { scope: enums::BotCommandScope::Default, lang_code: String::new(), commands: commands.collect() }).await;
        let answers = me.follow(d, me, bot, bot_news, true);
        if s.session.is_empty() {
            {
                let mut state = d.state();
                (state.status, state.error) = ("waiting", "");
                if state.need.is_empty() {
                    state.need = "phone";
                }
            }
            return answers.await;
        }

        let memory: SessionData = sign::read(&s.session, me.blank()).ok_or_else(|| problem("the_account_signed_out"))?;
        let (line, news) = Line::open(s.api_id, Arc::new(memory.into()));
        *locked(&me.me) = Some(line.clone());
        let who = match line.it.get_me().await {
            Ok(w) => w,
            Err(e) if signed_out(&e) => {
                let mut state = d.state();
                if state.need.is_empty() {
                    state.need = "phone"; // unless somebody is already signing in again
                }
                return Err(problem("the_account_signed_out"));
            }
            Err(e) => return Err(e.into()),
        };
        {
            let mut state = d.state();
            state.user = who.full_name();
            state.need = "";
            state.session.clear();
        }
        line.memory.cache_peer(PeerInfo::User { id: who.id().bare_id_unchecked(), auth: None, bot: Some(false), is_self: Some(true) }).await?;
        me.list(d, &line).await?;
        d.status("ready");
        tokio::select! {
            r = answers => r,
            r = me.follow(d, me, line.clone(), news, false) => r,
            r = me.keep_listed(d, &line) => r,
            r = me.count(d, &line) => r,
        }
    }

    async fn disconnect(&self, d: &Desk) {
        let me = &self.0;
        d.status("connecting");
        d.state().watching.clear();
        locked(&me.crowd).clear();
        locked(&me.talk).clear();
        locked(&me.linked).clear();
        locked(&me.rooms).clear();
        locked(&me.inside).clear();
        for l in [&me.me, &me.bot] {
            locked(l).take().iter().for_each(Line::close);
        }
    }

    fn people(&self, c: &Call) -> Option<i64> {
        locked(&self.0.crowd).get(&c.settings.place).map(|n| (n - 1).max(0)) // we are in there too
    }

    async fn play(&self, d: &Arc<Desk>, c: &Arc<Call>) -> Result<(), Problem> {
        let me = &self.0;
        if c.is_gone() {
            sleep(Duration::from_secs(10)).await; // OpenRegia is about to turn it off
        }
        c.back();
        let s = &c.settings;
        let chat: i64 = s.place.parse().unwrap_or(0);
        let Some(line) = locked(&me.me).clone() else { return Ok(()) };
        let film = s.video && !s.video_url.is_empty();
        let url = if film { &s.video_url } else { &s.url };
        if !timeout(Duration::from_secs(6), d.api.http.get(url).send()).await.is_ok_and(|r| r.is_ok_and(|r| r.status() == 200)) {
            return Err(problem("the_station_cannot_be_heard"));
        }
        let explain = |e: InvocationError| match e {
            e if may_not(&e) => problem("start_the_call_or_make_the_account_admin"),
            e if outside(&e) => problem("the_account_is_not_in_the_group"),
            e => e.into(),
        };
        let mut room = if line.place(chat).await.is_some() { me.enter(&line, chat).await } else { Err(InvocationError::Dropped("")) };
        if room.as_ref().is_err_and(|e| outside(e) || matches!(e, InvocationError::Dropped(""))) {
            if !me.invite(d, &line, chat).await.map_err(explain)? {
                return Err(problem("the_account_is_not_in_the_group"));
            }
            room = me.enter(&line, chat).await;
        }
        let room = room.map_err(explain)?;
        let keys = Keys::new(film)?;
        let inside = Inside { call: s.id, room: room.clone(), sound: keys.sound, lost: Arc::default() };
        locked(&me.inside).insert(chat, inside.clone());
        let answer = me.join(&line, &room, &keys, film).await.map_err(explain)?;
        let way = Room::open(keys, &answer).await?;
        let loud = functions::phone::EditGroupCallParticipant {
            call: room.into(),
            participant: enums::InputPeer::PeerSelf,
            muted: None,
            volume: Some(s.volume.clamp(1, 200) as i32 * 100),
            raise_hand: None,
            video_stopped: None,
            video_paused: None,
            presentation_paused: None,
        };
        let (to, from) = mpsc::channel(64);
        let fill = async move { if film { reel::film(&d.api, url, &to).await } else { reel::sound(&d.api, url, &to).await } };
        let play = way.play(from, || c.live());
        let end = tokio::select! {
            r = async { tokio::join!(play, fill).0 } => r,
            () = c.ended.notified() => Ok(()),
            () = me.still_there(&line, &inside) => Ok(()),
            () = async {
                let _ = line.it.invoke(&loud).await;
                std::future::pending().await
            } => Ok(()),
        };
        me.out(s.id).await;
        end
    }

    async fn leave(&self, _: &Desk, c: &Call) {
        self.0.out(c.settings.id).await;
    }

    fn changed(&self, d: &Arc<Desk>) {
        let Some(step) = d.settings().login.clone() else { return };
        if self.0.step.swap(step.seq, Ordering::Relaxed) != step.seq {
            let (d, me) = (d.clone(), self.0.clone());
            tokio::spawn(async move { me.sign_in(&d, &step).await });
        }
    }
}
