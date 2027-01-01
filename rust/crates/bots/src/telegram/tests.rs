//! A make-believe Telegram: the real program signs in, answers and joins the calls, and never leaves this computer.

use super::room::tests::{Heard, server};
use super::*;
use crate::account::{Account, CallSettings, Step};
use crate::api::Api;
use crate::fake::{self, Asked, until, wait};
use grammers_client::session::types::DcOption;
use grammers_client::tl::{Deserializable, Identifiable};
use grammers_crypto::{AuthKey, aes};
use serde_json::json;
use sha2::{Digest, Sha256};
use std::io::Read;
use std::net::{SocketAddr, SocketAddrV4, SocketAddrV6};
use std::time::{SystemTime, UNIX_EPOCH};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::{TcpListener, TcpStream};
use tokio::sync::{broadcast, mpsc};

/// Something written as Telegram does.
#[derive(Clone, Default, Debug)]
struct Tl(Vec<u8>);

impl Tl {
    fn of<T: Identifiable>() -> Self {
        Self::default().n(T::CONSTRUCTOR_ID)
    }

    fn n(mut self, n: u32) -> Self {
        self.0.extend(n.to_le_bytes());
        self
    }

    fn l(mut self, n: i64) -> Self {
        self.0.extend(n.to_le_bytes());
        self
    }

    fn s(mut self, s: impl AsRef<[u8]>) -> Self {
        let s = s.as_ref();
        let head = if s.len() < 254 { vec![s.len() as u8] } else { [&[254], &(s.len() as u32).to_le_bytes()[..3]].concat() };
        self.0.extend([&head, s].concat());
        self.0.resize(self.0.len() + (4 - (head.len() + s.len()) % 4) % 4, 0);
        self
    }

    fn add(mut self, t: Tl) -> Self {
        self.0.extend(t.0);
        self
    }

    fn list(self, l: impl IntoIterator<Item = Tl>) -> Self {
        let l: Vec<Tl> = l.into_iter().collect();
        l.iter().fold(self.n(0x1cb5_c415).n(l.len() as u32), |s, t| s.add(t.clone()))
    }

    fn zeros(mut self, n: usize) -> Self {
        self.0.resize(self.0.len() + 4 * n, 0);
        self
    }
}

const NO: u32 = 0xbc79_9737;
const YES: u32 = 0x9972_75b5;
/// The bot and the account have their own key, and live in two places.
const KEYS: [[u8; 256]; 2] = [[7; 256], [9; 256]];
/// A group where the account is, and one where it is not yet.
const GROUP: i64 = -1_000_000_000_100;
const FAR: i64 = -1_000_000_000_200;
const ROOM: i64 = 77;

fn user(id: i64, name: &str, me: bool, bot: bool) -> Tl {
    let t = Tl::of::<types::User>().n(1 | 2 | 8 | u32::from(me) << 10 | u32::from(bot) << 14).n(0).l(id).l(1).s(name).s("radio_bot");
    if bot { t.n(1) } else { t }
}

fn group(id: i64) -> Tl {
    Tl::of::<types::Channel>().n(1 << 8 | 1 << 13).n(0).l(id).l(1).s(format!("Group {id}")).n(types::ChatPhotoEmpty::CONSTRUCTOR_ID).n(0)
}

fn channel(id: i64) -> Tl {
    Tl::of::<types::PeerChannel>().l(id)
}

fn updates(l: impl IntoIterator<Item = Tl>) -> Tl {
    Tl::of::<types::Updates>().list(l).list([user(5, "Ada", false, false)]).list([group(100)]).n(1).n(0)
}

fn live(people: u32) -> Tl {
    Tl::of::<types::GroupCall>().n(0).l(ROOM).l(1).n(people).n(0).n(0)
}

fn written(text: &str, id: u32, pts: u32) -> Tl {
    let m = Tl::of::<types::Message>().n(1 << 8).n(0).n(id).add(Tl::of::<types::PeerUser>().l(5)).add(channel(100)).n(now()).s(text);
    updates([Tl::of::<types::UpdateNewChannelMessage>().add(m).n(pts).n(1)])
}

struct Telegraph {
    note: mpsc::UnboundedSender<Asked>,
    heard: mpsc::UnboundedSender<mpsc::UnboundedReceiver<Heard>>,
    tell: broadcast::Sender<(usize, Tl)>,
    /// The bot is signed in; the voice chat is open; the account is in the far group too; the password was wrong once.
    did: Mutex<[bool; 4]>,
}

type Said = Result<Tl, (i32, &'static str)>;

impl Telegraph {
    async fn answer(&self, who: usize, b: &[u8]) -> Said {
        use functions::{auth, channels, messages, phone, updates as up, users};
        let did = *locked(&self.did);
        let set = |n: usize| locked(&self.did)[n] = true;
        let note = |what: &str, v: Value| drop(self.note.send((what.into(), v)));
        let call = || Tl::of::<types::InputGroupCall>().l(ROOM).l(1);
        let signed = |u: Tl| Ok(Tl::of::<types::auth::Authorization>().n(0).add(u));
        Ok(match u32::from_le_bytes(b[..4].try_into().unwrap()) {
            0xda9b_0d0d => Tl::of::<types::Config>().n(0).n(0).n(0).n(NO).n(1).list([]).zeros(40),
            up::GetState::CONSTRUCTOR_ID if who == 0 && !did[0] => return Err((401, "AUTH_KEY_UNREGISTERED")),
            up::GetState::CONSTRUCTOR_ID => Tl::of::<types::updates::State>().zeros(5),
            up::GetDifference::CONSTRUCTOR_ID => Tl::of::<types::updates::DifferenceEmpty>().n(1).n(0),
            up::GetChannelDifference::CONSTRUCTOR_ID => Tl::of::<types::updates::ChannelDifferenceEmpty>().n(1).n(1),
            auth::ImportBotAuthorization::CONSTRUCTOR_ID => {
                set(0);
                return signed(user(1, "Radio", true, true));
            }
            users::GetUsers::CONSTRUCTOR_ID => Tl::default().list([if who == 0 { user(1, "Radio", true, true) } else { user(2, "Zoe", true, false) }]),
            functions::bots::SetBotCommands::CONSTRUCTOR_ID => {
                let c = functions::bots::SetBotCommands::from_bytes(&b[4..]).unwrap();
                let enums::BotCommand::Command(c) = &c.commands[0];
                note("commands", json!([c.command, c.description]));
                Tl::default().n(YES)
            }
            // The account lives elsewhere, and has a password.
            auth::SendCode::CONSTRUCTOR_ID if who == 0 => return Err((303, "PHONE_MIGRATE_2")),
            auth::SendCode::CONSTRUCTOR_ID => Tl::of::<types::auth::SentCode>().n(0).add(Tl::of::<types::auth::SentCodeTypeApp>().n(5)).s("hash"),
            auth::SignIn::CONSTRUCTOR_ID => {
                let s = auth::SignIn::from_bytes(&b[4..]).unwrap();
                assert_eq!((&s.phone_number[..], &s.phone_code_hash[..]), ("+39", "hash"));
                return Err(if s.phone_code.unwrap() == "12345" { (401, "SESSION_PASSWORD_NEEDED") } else { (400, "PHONE_CODE_INVALID") });
            }
            functions::account::GetPassword::CONSTRUCTOR_ID => {
                let id = types::PasswordKdfAlgoSha256Sha256Pbkdf2Hmacsha512iter100000Sha256ModPow::CONSTRUCTOR_ID;
                let algo = Tl::default().n(id).s([1; 8]).s([2; 8]).n(3).s(prime());
                let none = Tl::of::<types::SecurePasswordKdfAlgoUnknown>();
                Tl::of::<types::account::Password>().n(4).add(algo.clone()).s([5; 256]).l(1).add(algo).add(none).s([6; 256])
            }
            auth::CheckPassword::CONSTRUCTOR_ID if !did[3] => {
                set(3);
                return Err((400, "PASSWORD_HASH_INVALID"));
            }
            auth::CheckPassword::CONSTRUCTOR_ID => return signed(user(2, "Zoe", true, false)),
            messages::GetDialogs::CONSTRUCTOR_ID => {
                let all = [Some(100), did[2].then_some(200)].into_iter().flatten();
                let quiet = || Tl::of::<types::PeerNotifySettings>().n(0);
                let one = |id: i64| Tl::of::<types::Dialog>().n(0).add(channel(id)).zeros(7).add(quiet());
                Tl::of::<types::messages::Dialogs>().list(all.clone().map(one)).list([]).list(all.map(group)).list([])
            }
            channels::GetFullChannel::CONSTRUCTOR_ID => {
                let enums::InputChannel::Channel(c) = channels::GetFullChannel::from_bytes(&b[4..]).unwrap().channel else { panic!() };
                let open = did[1] && c.channel_id == 100;
                let t = Tl::of::<types::ChannelFull>().n(u32::from(open) << 21).n(0).l(c.channel_id).zeros(4).add(Tl::of::<types::PhotoEmpty>().l(0));
                let t = t.add(Tl::of::<types::PeerNotifySettings>().n(0)).list([]).n(0);
                Tl::of::<types::messages::ChatFull>().add(if open { t.add(call()) } else { t }).list([group(c.channel_id)]).list([])
            }
            channels::GetParticipant::CONSTRUCTOR_ID => {
                // The one who writes is an administrator only while the voice chat is open.
                let one = if did[1] {
                    Tl::of::<types::ChannelParticipantAdmin>().n(0).l(5).l(6).n(0).add(Tl::of::<types::ChatAdminRights>().n(2))
                } else {
                    Tl::of::<types::ChannelParticipant>().n(0).l(5).n(0)
                };
                Tl::of::<types::channels::ChannelParticipant>().add(one).list([]).list([])
            }
            messages::SendMessage::CONSTRUCTOR_ID => {
                let m = messages::SendMessage::from_bytes(&b[4..]).unwrap();
                note("said", json!([m.message, m.no_webpage]));
                updates([Tl::of::<types::UpdateMessageId>().n(900).l(m.random_id)])
            }
            messages::ExportChatInvite::CONSTRUCTOR_ID => {
                assert!(who == 0, "only the bot invites");
                Tl::of::<types::ChatInviteExported>().n(0).s("https://t.me/+abc").l(1).n(0)
            }
            messages::ImportChatInvite::CONSTRUCTOR_ID => {
                assert!(who == 1);
                note("invited", messages::ImportChatInvite::from_bytes(&b[4..]).unwrap().hash.into());
                set(2);
                Tl::of::<types::messages::ChatInviteJoinResultOk>().add(updates([]))
            }
            phone::CreateGroupCall::CONSTRUCTOR_ID => {
                let enums::InputPeer::Channel(c) = phone::CreateGroupCall::from_bytes(&b[4..]).unwrap().peer else { panic!() };
                if c.channel_id == 200 {
                    return Err((400, "CHAT_ADMIN_REQUIRED"));
                }
                set(1);
                updates([Tl::of::<types::UpdateGroupCall>().n(0).add(live(0))])
            }
            phone::JoinGroupCall::CONSTRUCTOR_ID => {
                let enums::DataJson::Json(j) = phone::JoinGroupCall::from_bytes(&b[4..]).unwrap().params;
                let asks: Value = serde_json::from_str(&j.data).unwrap();
                let (answer, heard) = server(&asks).await;
                self.heard.send(heard).unwrap();
                note("join", asks);
                updates([Tl::of::<types::UpdateGroupCallConnection>().n(0).add(Tl::of::<types::DataJson>().s(answer.to_string()))])
            }
            phone::GetGroupCall::CONSTRUCTOR_ID => Tl::of::<types::phone::GroupCall>().add(live(5)).list([]).s("").list([]).list([]),
            phone::EditGroupCallParticipant::CONSTRUCTOR_ID => {
                note("volume", phone::EditGroupCallParticipant::from_bytes(&b[4..]).unwrap().volume.into());
                updates([])
            }
            phone::CheckGroupCall::CONSTRUCTOR_ID => {
                let l = phone::CheckGroupCall::from_bytes(&b[4..]).unwrap().sources;
                note("check", l.clone().into());
                Tl::default().list(l.iter().map(|s| Tl::default().n(*s as u32)))
            }
            phone::LeaveGroupCall::CONSTRUCTOR_ID => {
                note("leave", phone::LeaveGroupCall::from_bytes(&b[4..]).unwrap().source.into());
                updates([])
            }
            id => {
                note("unknown", format!("{id:08x}").into());
                return Err((400, "METHOD_INVALID"));
            }
        })
    }

    async fn talk(self: Arc<Self>, c: TcpStream) {
        let (mut from, mut to) = c.into_split();
        let (read, mut frames) = mpsc::channel(9);
        tokio::spawn(async move {
            while let Ok(n) = from.read_u32_le().await {
                let mut b = vec![0; n as usize - 4];
                from.read_exact(&mut b).await.unwrap();
                read.send(b[4..b.len() - 4].to_vec()).await.unwrap();
            }
        });
        let mut told = self.tell.subscribe();
        let (mut who, mut session, mut count) = (None, 0, 0u32);
        loop {
            let mut out = vec![];
            tokio::select! {
                b = frames.recv() => {
                    let Some(b) = b else { return };
                    let w = KEYS.iter().position(|k| AuthKey::from_bytes(*k).key_id() == b[..8]).unwrap();
                    who = Some(w);
                    let mut plain = b[24..].to_vec();
                    let (key, iv) = keys(&KEYS[w], &b[8..24], 0);
                    aes::ige_decrypt(&mut plain, &key, &iv);
                    session = i64::from_le_bytes(plain[8..16].try_into().unwrap());
                    for (id, b) in parts(&plain[16..]) {
                        match u32::from_le_bytes(b[..4].try_into().unwrap()) {
                            0x62d6_b459 => {}
                            0xf342_7b8c => out.push(Tl::default().n(0x3477_73c5).l(id).add(Tl(b[4..12].to_vec()))),
                            0xb921_bd04 => out.push(Tl::default().n(0xae50_0895).l(id).n(now()).n(1).n(0).n(now() + 90_000).l(0)),
                            _ => out.push(Tl::default().n(0xf35c_6d01).l(id).add(match self.answer(w, &b).await {
                                Ok(t) => t,
                                Err((code, why)) => Tl::default().n(0x2144_ca19).n(code as u32).s(why),
                            })),
                        }
                    }
                }
                Ok((w, t)) = told.recv() => {
                    if who == Some(w) {
                        if t.0.is_empty() {
                            return; // the network falls
                        }
                        out.push(t);
                    }
                }
            }
            for t in out {
                let w = who.unwrap();
                let id = i64::from(now()) << 32 | i64::from(count * 4 + 1);
                let mut b = Tl::default().l(0).l(session).l(id).n(count * 2 + 1).n(t.0.len() as u32).add(t).0;
                b.resize(b.len() + 16 + (16 - b.len() % 16), 0);
                let key = Sha256::new().chain_update(&KEYS[w][96..128]).chain_update(&b).finalize()[8..24].to_vec();
                let (k, iv) = keys(&KEYS[w], &key, 8);
                aes::ige_encrypt(&mut b, &k, &iv);
                let b = [&AuthKey::from_bytes(KEYS[w]).key_id()[..], &key, &b].concat();
                let b = [&(b.len() as u32 + 12).to_le_bytes()[..], &count.to_le_bytes(), &b].concat();
                count += 1;
                let _ = to.write_all(&[&b[..], &crc32fast::hash(&b).to_le_bytes()].concat()).await;
            }
        }
    }
}

fn now() -> u32 {
    SystemTime::now().duration_since(UNIX_EPOCH).unwrap().as_secs() as u32
}

/// The messages in one: the number of each, and what it says.
fn parts(b: &[u8]) -> Vec<(i64, Vec<u8>)> {
    let long = |b: &[u8]| u32::from_le_bytes(b[12..16].try_into().unwrap()) as usize;
    let id = i64::from_le_bytes(b[..8].try_into().unwrap());
    let body = open(&b[16..16 + long(b)]);
    if body[..4] != 0x73f1_f8dcu32.to_le_bytes() {
        return vec![(id, body)];
    }
    let (mut b, mut out) = (&body[8..], vec![]);
    while !b.is_empty() {
        out.extend(parts(b));
        b = &b[16 + long(b)..];
    }
    out
}

fn open(b: &[u8]) -> Vec<u8> {
    if b[..4] != 0x3072_cfa1u32.to_le_bytes() {
        return b.to_vec();
    }
    let mut out = vec![];
    flate2::read::GzDecoder::new(&Vec::<u8>::from_bytes(&b[4..]).unwrap()[..]).read_to_end(&mut out).unwrap();
    out
}

fn keys(k: &[u8; 256], key: &[u8], x: usize) -> ([u8; 32], [u8; 32]) {
    let a = Sha256::new().chain_update(key).chain_update(&k[x..x + 36]).finalize();
    let b = Sha256::new().chain_update(&k[40 + x..76 + x]).chain_update(key).finalize();
    let mix = |a: &[u8], b: &[u8]| [&a[..8], &b[8..24], &a[24..]].concat().try_into().unwrap();
    (mix(&a, &b), mix(&b, &a))
}

/// The one that Telegram itself uses.
fn prime() -> Vec<u8> {
    let s = "C71CAEB9C6B1C9048E6C522F70F13F73980D40238E3E21C14934D037563D930F48198A0AA7C14058229493D22530F4DBFA336F6E0AC925139543AED44CCE7C37\
        20FD51F69458705AC68CD4FE6B6B13ABDC9746512969328454F18FAF8C595F642477FE96BB2A941D5BCD1D4AC8CC49880708FA9B378E3C4F3A9060BEE67CF9A4\
        A4A695811051907E162753B56B0F6B410DBA74D8A84B2A14B3144E0EF1284754FD17ED950D5965B4B9DD46582DB1178D169C6BC465B0D6FF9CA3928FEF5B9AE4\
        E418FC15E83EBEA0F87FA9FF5EED70050DED2849F47BF959D956850CE929851F0D8115F635B105EE2E4E15D04B2454BF6F4FADF034B10403119CD8E3B92FCC5B";
    (0..256).map(|i| u8::from_str_radix(&s[2 * i..2 * i + 2], 16).unwrap()).collect()
}

/// Everything, as it happens the first time: the bot, the account signed in one step at a time, a call and its end.
#[tokio::test]
async fn a_radio_on_telegram() {
    let (note, mut asked) = mpsc::unbounded_channel();
    let (heard, mut calls) = mpsc::unbounded_channel();
    let at = fake::web(note.clone(), super::reel::tests::ffmpeg(super::reel::tests::SOUND), |_| b"{}".to_vec()).await;
    let gate = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let SocketAddr::V4(here) = gate.local_addr().unwrap() else { panic!() };
    let t = Arc::new(Telegraph { note, heard, tell: broadcast::channel(9).0, did: Mutex::default() });
    let f = t.clone();
    tokio::spawn(async move {
        while let Ok((c, _)) = gate.accept().await {
            tokio::spawn(f.clone().talk(c));
        }
    });
    let place = |id: i32| DcOption {
        id,
        ipv4: SocketAddrV4::new(*here.ip(), here.port()),
        ipv6: SocketAddrV6::new(here.ip().to_ipv6_mapped(), here.port(), 0, 0),
        auth_key: Some(KEYS[id as usize - 1]),
    };
    let servers = Arc::new(SessionData { home_dc: 1, dc_options: [(1, place(1)), (2, place(2))].into(), ..Default::default() });

    let token = std::env::temp_dir().join(format!("token-telegram-{}", std::process::id()));
    std::fs::write(&token, "secret").unwrap();
    let base = Settings {
        id: 7,
        kind: "telegram".into(),
        token: "1:x".into(),
        api_id: 11,
        api_hash: "h".into(),
        texts: json!({"commands": {"play": "suona"}, "only_admins": "solo chi comanda"}),
        ..Default::default()
    };
    let api = Arc::new(Api::new(at.clone(), token).unwrap());
    let begin = |s: Settings| Account::new(api.clone(), s, Arc::new(Shared(Arc::new(Telegram { servers: Some(servers.clone()), ..Default::default() }))));
    let a = begin(base.clone());
    let report = |a: &Account| serde_json::to_value(a.report()).unwrap();

    // The bot by itself, waiting for the account. Who is not in charge cannot start anything.
    assert_eq!(wait(&mut asked, "commands").await, json!(["play", "suona"]));
    until("the bot waits", || a.report().status == "waiting").await;
    let r = a.report();
    assert!(r.name == "@radio_bot" && r.need == "phone" && r.invite.starts_with("https://t.me/radio_bot?"), "{r:?}");
    sleep(Duration::from_millis(300)).await;
    t.tell.send((0, written("/play@radio_bot now", 1, 2))).unwrap();
    assert_eq!(wait(&mut asked, "said").await, json!(["solo chi comanda", true]));
    t.tell.send((0, written("/play@another_bot", 2, 3))).unwrap();

    // Signing in.
    let step = |seq: i64, phone: &str, code: &str, password: &str| {
        let login = Some(Step { seq, phone: phone.into(), code: code.into(), password: password.into() });
        a.update(Settings { login, ..base.clone() });
    };
    let done = async |seq: i64, need: &str, wrong: &str| {
        until(&format!("step {seq}"), || a.report().login_seq == seq).await;
        let r = a.report();
        assert_eq!((r.need, r.login_error), (need, wrong), "{r:?}");
    };
    step(1, "+39", "", "");
    done(1, "code", "").await;
    step(2, "", "11111", "");
    done(2, "code", "the_code_is_wrong").await;
    step(3, "", "12345", "");
    done(3, "password", "").await;
    step(4, "", "", "one");
    done(4, "password", "the_password_is_wrong").await;
    step(5, "", "", "two");
    done(5, "", "").await;
    let session = a.report().session;
    assert_eq!(BASE64_LONG, session.len(), "as the program of 1.x writes it");

    // With what it gave, the account comes in and plays. In a group where it is not, the bot invites it.
    let call = |id: i64, place: i64, volume: u32| CallSettings { id, place: place.to_string(), volume: volume as _, url: format!("{at}/sound"), ..Default::default() };
    let with = |calls: Vec<CallSettings>| Settings { session: session.clone(), watch: vec![GROUP.to_string()], calls, ..base.clone() };
    a.close().await;
    let a = begin(with(vec![]));
    a.update(with(vec![call(1, GROUP, 80), call(2, FAR, 100)]));
    let asks = wait(&mut asked, "join").await;
    assert_eq!(asks["ssrc-groups"], json!([]));
    assert_eq!(wait(&mut asked, "volume").await, 8000);
    until("the call", || report(&a)["calls"]["1"]["status"] == "on_air").await;
    let r = a.report();
    assert!(r.status == "ready" && r.user == "Zoe" && r.places.iter().any(|p| p.id == GROUP.to_string() && p.title == "Group 100" && p.kind == "group"), "{r:?}");
    until("the far group", || report(&a)["calls"]["2"]["error"] == "start_the_call_or_make_the_account_admin").await;
    assert!(a.report().places.iter().any(|p| p.id == FAR.to_string()), "the account was let in");
    let mut sound = calls.recv().await.unwrap();
    for _ in 0..50 {
        let h = timeout(Duration::from_secs(2), sound.recv()).await.unwrap().unwrap();
        assert!(h.form == 111 && h.body.len() >= 1270 && i64::from(h.source as i32) == asks["ssrc"]);
    }

    // The network falls, and it comes back by itself.
    (0..2).for_each(|w| drop(t.tell.send((w, Tl::default()))));
    sleep(Duration::from_secs(3)).await;

    // Who is in charge starts something; people are counted, and what they write is handed over.
    t.tell.send((0, written("/play", 3, 4))).unwrap();
    assert_eq!(wait(&mut asked, "POST /api/bots/command").await, json!({"account": 7, "command": "play", "place": GROUP.to_string(), "title": "Group 100"}));
    assert_eq!(wait(&mut asked, "said").await, json!(["done", true]));
    until("the people", || report(&a)["calls"]["1"]["people"] == 4 && a.report().watching.get(&GROUP.to_string()) == Some(&5)).await;
    t.tell.send((1, written("hello", 4, 2))).unwrap();
    until("the comment", || a.report().messages.iter().any(|m| m.author == "Ada" && m.text == "hello" && m.chat == GROUP.to_string() && m.at > 1_700_000_000)).await;
    assert_eq!(wait(&mut asked, "check").await[0], asks["ssrc"]);

    // Somebody ends the voice chat: it is turned off in OpenRegia too, and nobody opens it again.
    t.tell.send((1, updates([Tl::of::<types::UpdateGroupCall>().n(0).add(Tl::of::<types::GroupCallDiscarded>().l(ROOM).l(1).n(9))]))).unwrap();
    assert_eq!(wait(&mut asked, "POST /api/bots/command").await, json!({"account": 7, "command": "closed", "place": GROUP.to_string(), "title": ""}));
    a.close().await;
    while let Ok((w, v)) = asked.try_recv() {
        assert!(w != "join" && w != "unknown", "{w} {v}");
    }
}

const BASE64_LONG: usize = 362;

#[test]
fn who_is_asked() {
    assert_eq!((asked("/play now", "radio_bot"), asked("/stop@Radio_Bot", "radio_bot")), (Some("play"), Some("stop")));
    assert_eq!((asked("/play@other", "radio_bot"), asked("play", "radio_bot"), asked("/", "radio_bot")), (None, None, None));
}
