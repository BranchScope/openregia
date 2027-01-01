//! Answers the calls of a VoIP number. It registers with the provider as a desk phone does, always from the inside out: nothing has to be
//! opened in the firewall. The sound stays as the telephone network makes it (G.711): nobody encodes it again.

use crate::law::{A, MU, silence, turn};
use crate::rtp::Packet;
use crate::sip::{Challenge, Msg, display, param, service, uri, user};

use futures_util::future::BoxFuture;
use std::collections::HashMap;
use std::fmt;
use std::net::{IpAddr, SocketAddr};
use std::sync::atomic::{AtomicBool, AtomicU32, Ordering};
use std::sync::{Arc, LazyLock, Mutex, OnceLock, Weak};
use std::time::{Duration, Instant};
use tokio::io::{AsyncRead, AsyncReadExt, AsyncWrite, AsyncWriteExt};
use tokio::net::{TcpStream, UdpSocket};
use tokio::sync::{Notify, mpsc, watch};
use tokio::time::{MissedTickBehavior, interval, sleep, timeout};

/// What the provider gives.
#[derive(Clone, Default, PartialEq)]
pub struct Account {
    /// Name or address, with the port if it is not the usual one.
    pub server: String,
    /// udp, tcp, tls
    pub transport: String,
    pub user: String,
    /// If it is not the user.
    pub login: String,
    pub password: String,
}

/// How the line is doing.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct State {
    pub up: bool,
    /// What the provider said.
    pub error: String,
    /// Its number. 0: it never answered.
    pub code: u16,
    /// None: it has said nothing yet.
    pub since: Option<Instant>,
}

/// Who answers the phone.
pub trait Desk: Send + Sync + 'static {
    /// Refuses the addresses where nobody may be sent.
    fn allow(&self, ip: IpAddr) -> Result<(), String>;
    /// For each call: whether there is room for it.
    fn ring(&self, c: Arc<Call>) -> BoxFuture<'static, bool>;
    fn tell(&self, s: State);
}

enum Fail {
    /// An answer of the provider that is not a yes.
    Refused(u16, String),
    Other(String),
}

impl fmt::Display for Fail {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Fail::Refused(n, why) => write!(f, "{n} {why}"),
            Fail::Other(e) => f.write_str(e),
        }
    }
}

fn other(e: impl fmt::Display) -> Fail {
    Fail::Other(e.to_string())
}

const SECOND: Duration = Duration::from_secs(1);
/// Seconds of a registration.
const LASTS: u32 = 300;
/// The way in through a router closes when nothing passes.
const BEAT: Duration = Duration::from_secs(20);
/// Nobody heard for this long: they are not there anymore.
const STILL: Duration = Duration::from_secs(90);
/// Samples in 20 ms.
const TICK: usize = 160;

fn hex_of(n: usize) -> String {
    hex::encode((0..n).map(|_| rand::random::<u8>()).collect::<Vec<_>>())
}

async fn until(x: &mut watch::Receiver<bool>) {
    let _ = x.wait_for(|x| *x).await;
}

/// A number that can be called.
pub struct Line {
    me: Arc<Inner>,
    stop: watch::Sender<bool>,
    done: tokio::sync::Mutex<Option<tokio::task::JoinHandle<()>>>,
}

struct Inner {
    acc: Account,
    desk: Arc<dyn Desk>,
    state: Mutex<State>,
    calls: Mutex<HashMap<String, Arc<Call>>>,
}

impl Line {
    /// Begins to answer.
    pub fn open(acc: Account, desk: Arc<dyn Desk>) -> Line {
        let me = Arc::new(Inner { acc, desk, state: Mutex::default(), calls: Mutex::default() });
        let (stop, mut over) = watch::channel(false);
        let l = me.clone();
        let work = tokio::spawn(async move {
            let mut wait = Duration::ZERO;
            loop {
                tokio::select! {
                    _ = over.wait_for(|x| *x) => return,
                    _ = sleep(wait) => {}
                }
                let was = Instant::now();
                let e = l.serve(&mut over).await;
                if *over.borrow() {
                    return;
                }
                wait = (wait * 2).clamp(5 * SECOND, 300 * SECOND);
                if was.elapsed() > 600 * SECOND {
                    wait = Duration::ZERO;
                } else if matches!(e, Fail::Refused(..)) {
                    // Who insists with the wrong password gets locked out.
                    wait = wait.max(60 * SECOND);
                }
                l.set(Some(e));
            }
        });
        Line { me, stop, done: Some(work).into() }
    }

    /// Hangs up everything, and tells the provider that nobody answers anymore.
    pub async fn close(&self) {
        self.stop.send_replace(true);
        if let Some(w) = self.done.lock().await.take() {
            let _ = timeout(5 * SECOND, w).await;
        }
    }

    pub fn state(&self) -> State {
        self.me.state.lock().unwrap().clone()
    }
}

/// The address of ours from which another one is reached. Nothing leaves.
async fn here(to: SocketAddr) -> std::io::Result<IpAddr> {
    let s = UdpSocket::bind(if to.is_ipv4() { "0.0.0.0:0" } else { "[::]:0" }).await?;
    s.connect(to).await?;
    Ok(s.local_addr()?.ip())
}

impl Inner {
    /// None: it works.
    fn set(&self, e: Option<Fail>) {
        let mut s = State { up: e.is_none(), since: Some(Instant::now()), ..Default::default() };
        if let Some(e) = &e {
            s.error = e.to_string();
            if let Fail::Refused(n, _) = e {
                s.code = *n;
            }
        }
        {
            let mut was = self.state.lock().unwrap();
            if was.since.is_some() && was.up == s.up && was.error == s.error {
                return;
            }
            *was = s.clone();
        }
        match &e {
            None => tracing::info!(phone = self.acc.user, "the phone line works"),
            Some(e) => tracing::warn!(phone = self.acc.user, err = %e, "the phone line does not work"),
        }
        self.desk.tell(s);
    }

    fn call(&self, id: &str) -> Option<Arc<Call>> {
        self.calls.lock().unwrap().get(id).cloned()
    }

    /// The address of the provider: the one that its name announces for phones, or the plain one.
    async fn find(&self) -> Result<(String, SocketAddr), Fail> {
        let (tls, server) = (self.acc.transport == "tls", self.acc.server.trim());
        let usual = if tls { 5061 } else { 5060 };
        let (host, mut port) = match server.rsplit_once(':') {
            Some((h, p)) if !h.contains(':') || h.ends_with(']') => (h, p.parse().map_err(other)?),
            _ => (server, 0u16),
        };
        let host = host.trim_matches(['[', ']']).to_string();
        let mut name = host.clone();
        if port == 0 && host.parse::<IpAddr>().is_err() {
            let kind = match &*self.acc.transport {
                "tls" => "_sips._tcp",
                t => &format!("_sip._{t}"),
            };
            if let Some((n, p)) = service(&format!("{kind}.{host}")).await {
                (name, port) = (n, p);
            }
        }
        let port = if port == 0 { usual } else { port };
        let mut all: Vec<SocketAddr> = tokio::net::lookup_host((name.as_str(), port)).await.map_err(other)?.collect();
        all.sort_by_key(|a| a.is_ipv6());
        let mut why = other("no address");
        for a in all {
            let a = SocketAddr::new(a.ip().to_canonical(), a.port());
            match self.desk.allow(a.ip()) {
                Ok(()) => return Ok((host, a)),
                Err(e) => why = Fail::Other(e),
            }
        }
        Err(why)
    }

    /// Registers and answers, until the provider stops answering.
    async fn serve(self: &Arc<Self>, over: &mut watch::Receiver<bool>) -> Fail {
        let (d, end) = tokio::select! {
            _ = over.wait_for(|x| *x) => return other("closed"),
            d = timeout(20 * SECOND, self.reach()) => match d.unwrap_or_else(|_| Err(other("it does not answer"))) {
                Ok(d) => d,
                Err(e) => return e,
            },
        };
        let e = d.stay(over, end).await;
        let calls = std::mem::take(&mut *self.calls.lock().unwrap());
        for c in calls.into_values() {
            c.hang_up().await;
        }
        if !matches!(e, Fail::Refused(..)) {
            let _ = timeout(2 * SECOND, d.register(0)).await;
        }
        d.reader.get().inspect(|r| r.abort());
        e
    }

    async fn reach(self: &Arc<Self>) -> Result<(Arc<Room>, Arc<Notify>), Fail> {
        let (host, to) = self.find().await?;
        let mine = here(to).await.map_err(other)?;
        let end = Arc::new(Notify::new());
        let make = |wire| {
            Arc::new(Room {
                line: self.clone(),
                host: host.clone(),
                to,
                mine,
                public: Mutex::default(),
                secret: hex_of(8),
                id: hex_of(12),
                seq: AtomicU32::new(0),
                wire,
                waiting: Mutex::default(),
                said: Mutex::default(),
                acks: Mutex::default(),
                reader: OnceLock::new(),
            })
        };
        let (d, reader) = if self.acc.transport == "udp" {
            let s = Arc::new(UdpSocket::bind((mine, 0)).await.map_err(other)?);
            let at = s.local_addr().map_err(other)?;
            let d = make(Wire::Udp(s.clone()));
            *d.public.lock().unwrap() = Some(at);
            let r = tokio::spawn(d.clone().read_udp(s));
            (d, r)
        } else {
            let s = TcpStream::connect(to).await.map_err(other)?;
            let _ = s.set_nodelay(true);
            let (tx, rx) = mpsc::channel(64);
            let d = make(Wire::Stream(tx));
            let r = if self.acc.transport == "tls" {
                static TLS: LazyLock<tokio_rustls::TlsConnector> = LazyLock::new(|| {
                    let ring = Arc::new(rustls::crypto::aws_lc_rs::default_provider());
                    let roots = rustls::RootCertStore { roots: webpki_roots::TLS_SERVER_ROOTS.to_vec() };
                    let c = rustls::ClientConfig::builder_with_provider(ring).with_safe_default_protocol_versions().unwrap();
                    tokio_rustls::TlsConnector::from(Arc::new(c.with_root_certificates(roots).with_no_client_auth()))
                });
                let name = rustls::pki_types::ServerName::try_from(host.clone()).map_err(other)?;
                let s = TLS.connect(name, s).await.map_err(other)?;
                tokio::spawn(d.clone().read_stream(s, rx, end.clone()))
            } else {
                tokio::spawn(d.clone().read_stream(s, rx, end.clone()))
            };
            (d, r)
        };
        let _ = d.reader.set(reader.abort_handle());
        Ok((d, end))
    }
}

enum Wire {
    Udp(Arc<UdpSocket>),
    Stream(mpsc::Sender<Vec<u8>>),
}

/// The answers already given, for who asks once more. None: it is still thinking.
type Said = HashMap<String, (Instant, Option<Vec<u8>>)>;

/// A registration in progress.
struct Room {
    line: Arc<Inner>,
    host: String,
    to: SocketAddr,
    mine: IpAddr,
    /// How the provider sees us.
    public: Mutex<Option<SocketAddr>>,
    /// The name to call: only the provider knows it.
    secret: String,
    id: String,
    seq: AtomicU32,
    wire: Wire,
    waiting: Mutex<HashMap<String, mpsc::UnboundedSender<Msg>>>,
    said: Mutex<Said>,
    /// Who waits for the other side to say that it heard the answer, by call.
    acks: Mutex<HashMap<String, Arc<Notify>>>,
    reader: OnceLock<tokio::task::AbortHandle>,
}

impl Room {
    async fn send(&self, b: Vec<u8>, to: SocketAddr) {
        let _ = match &self.wire {
            Wire::Udp(s) => s.send_to(&b, to).await.is_ok(),
            Wire::Stream(tx) => tx.send(b).await.is_ok(),
        };
    }

    fn is_udp(&self) -> bool {
        matches!(self.wire, Wire::Udp(_))
    }

    async fn read_udp(self: Arc<Self>, s: Arc<UdpSocket>) {
        let mut b = vec![0; 65536];
        loop {
            match s.recv_from(&mut b).await {
                Ok((n, from)) => drop(base::guard::keep("phone", || self.clone().hear(&b[..n], from))),
                Err(_) => sleep(Duration::from_millis(100)).await, // somebody was not there: nothing of ours is broken
            }
        }
    }

    async fn read_stream(self: Arc<Self>, s: impl AsyncRead + AsyncWrite + Send, mut rx: mpsc::Receiver<Vec<u8>>, end: Arc<Notify>) {
        let (mut r, mut w) = tokio::io::split(s);
        let write = async {
            while let Some(b) = rx.recv().await {
                if w.write_all(&b).await.is_err() || w.flush().await.is_err() {
                    return;
                }
            }
        };
        let read = async {
            let mut b = Vec::new();
            while b.len() < 1 << 20 && r.read_buf(&mut b).await.is_ok_and(|n| n > 0) {
                loop {
                    let blank = b.iter().take_while(|c| matches!(c, b'\r' | b'\n')).count();
                    b.drain(..blank);
                    let Some(n) = Msg::length(&b) else { break };
                    base::guard::keep("phone", || self.clone().hear(&b[..n], self.to));
                    b.drain(..n);
                }
            }
        };
        tokio::select! {
            _ = write => {}
            _ = read => {}
        }
        end.notify_one();
    }

    fn hear(self: Arc<Self>, b: &[u8], from: SocketAddr) {
        let Some(m) = Msg::read(b) else { return };
        let from = SocketAddr::new(from.ip().to_canonical(), from.port());
        if m.code() > 0 {
            if let Some(w) = self.waiting.lock().unwrap().get(&m.branch()) {
                let _ = w.send(m);
            }
            return;
        }
        if m.method() == "ACK" {
            if let Some(n) = self.acks.lock().unwrap().get(m.call()) {
                n.notify_one();
            }
            return;
        }
        let key = format!("{} {}", m.method(), m.branch());
        let again = {
            let mut said = self.said.lock().unwrap();
            said.retain(|_, (at, _)| at.elapsed() < 40 * SECOND);
            match said.get(&key) {
                Some((_, b)) => Some(b.clone()),
                None => {
                    said.insert(key.clone(), (Instant::now(), None));
                    None
                }
            }
        };
        tokio::spawn(async move {
            match again {
                Some(Some(b)) => self.send(b, from).await,
                Some(None) => {}
                None => self.request(m, from, &key).await,
            }
        });
    }

    async fn answer(&self, key: &str, m: &Msg, to: SocketAddr) -> Vec<u8> {
        let b = m.write();
        self.said.lock().unwrap().insert(key.into(), (Instant::now(), Some(b.clone())));
        self.send(b.clone(), to).await;
        b
    }

    /// Gives an answer that the other side has to confirm. False: it never did.
    async fn insist(&self, key: &str, m: &Msg, to: SocketAddr) -> bool {
        let heard = Arc::new(Notify::new());
        self.acks.lock().unwrap().insert(m.call().into(), heard.clone());
        let b = self.answer(key, m, to).await;
        let (mut wait, begun, mut ok) = (SECOND / 2, Instant::now(), false);
        while !ok && begun.elapsed() < 32 * SECOND {
            ok = timeout(wait, heard.notified()).await.is_ok();
            if !ok && (self.is_udp() || m.code() == 200) {
                self.send(b.clone(), to).await;
            }
            wait = (wait * 2).min(4 * SECOND);
        }
        self.acks.lock().unwrap().remove(m.call());
        ok
    }

    async fn request(self: &Arc<Self>, m: Msg, from: SocketAddr, key: &str) {
        let call = self.line.call(m.call());
        let tag = call.as_ref().map_or_else(|| hex_of(6), |c| c.tag.clone());
        let say = |code, why| m.answer(code, why, from, &tag);
        let r = match (m.method(), call) {
            ("INVITE", None) => return self.invite(m, from, key).await,
            ("INVITE", Some(c)) => {
                // The same call, once more: the provider checks that it is alive, or changes something.
                let r = c.again(&m, from);
                self.insist(key, &r, from).await;
                return;
            }
            ("UPDATE", Some(c)) if !m.body.is_empty() => c.again(&m, from),
            ("BYE", Some(c)) => {
                self.answer(key, &say(200, "OK"), from).await;
                return c.end();
            }
            ("BYE", None) => say(481, "Call Does Not Exist"),
            ("CANCEL" | "OPTIONS" | "INFO" | "NOTIFY" | "UPDATE", _) => say(200, "OK"),
            _ => say(405, "Method Not Allowed"),
        };
        self.answer(key, &r, from).await;
    }

    /// Asks something and waits for the answer. The mark is put here.
    async fn ask(&self, mut m: Msg, to: SocketAddr) -> Result<Msg, Fail> {
        let branch = format!("z9hG4bK{}", hex_of(8));
        let at = self.public.lock().unwrap().map_or(self.mine.to_string(), |p| SocketAddr::new(self.mine, p.port()).to_string());
        let kind = self.line.acc.transport.to_uppercase();
        m.head.insert(0, ("Via".into(), format!("SIP/2.0/{kind} {at};branch={branch};rport")));
        m.put("Max-Forwards", "70");
        m.put("User-Agent", "OpenRegia");
        let (tx, mut rx) = mpsc::unbounded_channel();
        self.waiting.lock().unwrap().insert(branch.clone(), tx);
        let b = m.write();
        self.send(b.clone(), to).await;
        let (mut wait, begun) = (SECOND / 2, Instant::now());
        let out = loop {
            match timeout(wait, rx.recv()).await {
                Ok(Some(r)) if r.code() >= 200 => break Ok(r),
                Ok(Some(_)) => wait = 4 * SECOND,
                Ok(None) => break Err(other("closed")),
                Err(_) if begun.elapsed() > 20 * SECOND => break Err(other("it does not answer")),
                Err(_) => {
                    if self.is_udp() {
                        self.send(b.clone(), to).await;
                    }
                    wait = (wait * 2).min(4 * SECOND);
                }
            }
        };
        self.waiting.lock().unwrap().remove(&branch);
        out
    }

    /// The same, with the password if it is wanted.
    async fn ask_known(&self, make: impl Fn() -> Msg, to: SocketAddr) -> Result<Msg, Fail> {
        let m = make();
        let (method, uri) = (m.method().to_string(), m.to_whom().to_string());
        let r = self.ask(m, to).await?;
        let (a, c) = (&self.line.acc, Challenge::of(&r));
        let Some(c) = c.filter(|_| matches!(r.code(), 401 | 407)) else { return Ok(r) };
        let mut m = make();
        let login = if a.login.is_empty() { &a.user } else { &a.login };
        m.put(c.header, c.answer(&method, &uri, login, &a.password, &hex_of(8)));
        self.ask(m, to).await
    }

    fn contact(&self) -> String {
        let p = *self.public.lock().unwrap();
        let at = p.map_or(self.mine.to_string(), |p| p.to_string());
        let how = if self.is_udp() { String::new() } else { format!(";transport={}", self.line.acc.transport) };
        format!("<sip:{}@{at}{how}>", self.secret)
    }

    /// Tells the provider where we are, or that we leave. How many seconds it gave, and whether we are somewhere else than we said.
    async fn register(&self, seconds: u32) -> Result<(u32, bool), Fail> {
        let (a, mut seconds) = (&self.line.acc, seconds);
        let home = format!("sip:{}", if self.host.contains(':') { format!("[{}]", self.host) } else { self.host.clone() });
        let me = format!("<sip:{}@{}>", a.user, &home[4..]);
        let tag = hex_of(6);
        let r = loop {
            let make = || {
                let mut m = Msg { first: format!("REGISTER {home} SIP/2.0"), ..Default::default() };
                m.put("From", format!("{me};tag={tag}"));
                m.put("To", me.as_str());
                m.put("Call-ID", self.id.as_str());
                m.put("CSeq", format!("{} REGISTER", self.seq.fetch_add(1, Ordering::Relaxed) + 1));
                m.put("Contact", self.contact());
                m.put("Expires", seconds.to_string());
                m
            };
            let r = self.ask_known(make, self.to).await?;
            // It wants longer ones.
            let least = r.get("Min-Expires").and_then(|n| n.trim().parse().ok()).unwrap_or(0);
            if r.code() != 423 || seconds == 0 || !(seconds + 1..=7200).contains(&least) {
                break r;
            }
            seconds = least;
        };
        if r.code() != 200 {
            return Err(Fail::Refused(r.code(), r.reason().into()));
        }
        let more = |v: Option<&str>| v.and_then(|n| n.trim().parse::<u32>().ok()).filter(|n| *n > 0);
        let mine = r.all("Contact").find(|c| user(uri(c)) == self.secret).and_then(|c| param(c, "expires"));
        let granted = more(mine).or_else(|| more(r.get("Expires"))).unwrap_or(seconds);
        // The answer says from which address we came out of the router: that is the one to call.
        let mut moved = false;
        if seconds > 0
            && let Some(v) = r.all("Via").next()
        {
            let sent = v.split(';').next().and_then(|s| s.split_whitespace().last()).unwrap_or_default();
            let sent: Option<SocketAddr> = sent.parse().ok();
            let ip = param(v, "received").and_then(|x| x.trim_matches(['[', ']']).parse::<IpAddr>().ok()).or(sent.map(|s| s.ip()));
            let port = param(v, "rport").and_then(|x| x.parse::<u16>().ok()).or(sent.map(|s| s.port())).filter(|p| *p > 0);
            if let (Some(ip), Some(port)) = (ip, port) {
                let now = Some(SocketAddr::new(ip.to_canonical(), port));
                moved = std::mem::replace(&mut *self.public.lock().unwrap(), now) != now;
            }
        }
        Ok((granted, moved))
    }

    /// Keeps the registration alive.
    async fn stay(&self, over: &mut watch::Receiver<bool>, end: Arc<Notify>) -> Fail {
        let mut missed = 0;
        loop {
            let work = async {
                let r = match self.register(LASTS).await {
                    Ok((_, true)) => self.register(LASTS).await,
                    r => r,
                };
                let next = match r {
                    Ok((granted, _)) => {
                        missed = 0;
                        self.line.set(None);
                        let next = granted.max(40) * 8 / 10;
                        // If the connection falls, only a new registration can open it again.
                        if self.is_udp() { next } else { next.min(60) }
                    }
                    Err(e) => {
                        missed += 1;
                        if missed > 2 || matches!(e, Fail::Refused(..)) || !self.line.state.lock().unwrap().up {
                            return Some(e);
                        }
                        5 // perhaps only a packet got lost
                    }
                };
                let until = Instant::now() + next * SECOND;
                while let Some(left) = until.checked_duration_since(Instant::now()).filter(|l| !l.is_zero()) {
                    sleep(left.min(BEAT)).await;
                    if self.is_udp() {
                        self.send(b"\r\n\r\n".to_vec(), self.to).await;
                    }
                }
                None
            };
            let e = tokio::select! {
                _ = over.wait_for(|x| *x) => Some(other("closed")),
                _ = end.notified() => Some(other("the connection was closed")),
                e = work => e,
            };
            if let Some(e) = e {
                return e;
            }
        }
    }

    /// Somebody calls.
    async fn invite(self: &Arc<Self>, m: Msg, from: SocketAddr, key: &str) {
        let tag = hex_of(6);
        let say = |code, why| m.answer(code, why, from, &tag);
        let u = user(m.to_whom());
        if u != self.secret && u != self.line.acc.user && from.ip() != self.to.ip() {
            self.insist(key, &say(404, "Not Found"), from).await;
            return;
        }
        let Some(theirs) = Media::read(&m.body) else {
            self.insist(key, &say(488, "Not Acceptable Here"), from).await;
            return;
        };
        if m.call().is_empty() || m.get("From").is_none() {
            self.answer(key, &say(400, "Bad Request"), from).await;
            return;
        }
        self.send(say(100, "Trying").write(), from).await;
        let c = match Call::new(self, &m, from, &theirs, tag.clone()).await {
            Ok(c) => c,
            Err(e) => {
                tracing::warn!(phone = self.line.acc.user, err = %e, "a call cannot be answered");
                self.insist(key, &say(500, "Server Error"), from).await;
                return;
            }
        };
        self.line.calls.lock().unwrap().insert(c.id.clone(), c.clone());
        if !self.line.desk.ring(c.clone()).await {
            c.end();
            self.line.calls.lock().unwrap().remove(&c.id);
            self.insist(key, &say(486, "Busy Here"), from).await;
            return;
        }
        tokio::spawn(c.clone().run());
        if !self.insist(key, &c.accept(&m, from), from).await {
            tracing::info!(phone = self.line.acc.user, "a call was not picked up");
            c.end();
            self.line.calls.lock().unwrap().remove(&c.id);
            return;
        }
        c.answered.store(true, Ordering::Relaxed);
        if *c.over.borrow() {
            // They were sent away in the meantime.
            c.hang_up().await;
        }
    }

    /// Where the sound goes: never to an address that is off limits, whatever the offer says.
    fn place(&self, to: SocketAddr) -> SocketAddr {
        if self.line.desk.allow(to.ip()).is_ok() { to } else { SocketAddr::new(self.to.ip(), to.port()) }
    }
}

/// Where the other side wants its sound, and in which form.
#[derive(Clone, Debug, PartialEq)]
struct Media {
    to: SocketAddr,
    law: u8,
    /// sendrecv, sendonly, recvonly, inactive
    way: String,
    /// The number that means "somebody pressed a key", which has to be repeated.
    event: String,
}

impl Media {
    fn read(b: &[u8]) -> Option<Media> {
        let text = String::from_utf8_lossy(b);
        let (mut host, mut sound, mut found) = ("", false, None::<(u16, u8)>);
        let (mut way, mut event) = ("sendrecv", "");
        for (k, v) in text.lines().filter_map(|l| l.trim().split_once('=')) {
            match k {
                "m" => {
                    let f: Vec<&str> = v.split_whitespace().collect();
                    sound = false;
                    if f.len() < 4 || f[0] != "audio" || found.is_some() {
                        continue;
                    }
                    let port = f[1].split('/').next()?.parse::<u16>().ok().filter(|p| *p > 0)?;
                    let law = f[3..].iter().find_map(|x| x.parse().ok().filter(|n| matches!(*n, MU | A)))?;
                    if f[2] != "RTP/AVP" {
                        return None;
                    }
                    (sound, found) = (true, Some((port, law)));
                }
                "c" => {
                    if let [_, _, h] = v.split_whitespace().collect::<Vec<_>>()[..]
                        && (sound || host.is_empty())
                    {
                        host = h.split('/').next()?;
                    }
                }
                "a" if sound || found.is_none() => match v {
                    "sendonly" | "recvonly" | "inactive" | "sendrecv" => way = v,
                    _ => {
                        if let Some(x) = v.strip_prefix("rtpmap:").filter(|x| x.contains("telephone-event/8000")) {
                            let n = x.split(' ').next()?;
                            // It is said back to them: nothing but a number.
                            if n.bytes().all(|b| b.is_ascii_digit()) && n.parse::<u8>().is_ok_and(|n| n < 128) {
                                event = n;
                            }
                        }
                    }
                },
                _ => {}
            }
        }
        let (port, law) = found?;
        Some(Media { to: SocketAddr::new(host.parse::<IpAddr>().ok()?.to_canonical(), port), law, way: way.into(), event: event.into() })
    }
}

#[derive(Default)]
struct Way {
    to: Option<SocketAddr>,
    seq: u16,
    ts: u32,
    last: Option<Instant>,
    /// What the desk sends now, and until where.
    source: Option<u32>,
    at: u32,
}

/// Somebody on the phone.
pub struct Call {
    pub id: String,
    /// Empty when they hide it.
    pub number: String,
    pub name: String,
    room: Weak<Room>,
    /// Our mark, and what it takes to speak of this call: from us, to them, who to ask for, the road, and from where they called.
    tag: String,
    us: String,
    them: String,
    target: String,
    road: Vec<String>,
    peer: SocketAddr,
    socket: UdpSocket,
    law: u8,
    /// Our side of the agreement. The direction is missing.
    own: String,
    ssrc: u32,
    hear: OnceLock<Box<dyn Fn(Packet) + Send + Sync>>,
    over: watch::Sender<bool>,
    /// They have heard that we picked up, and must be told when it ends.
    answered: AtomicBool,
    way: Mutex<Way>,
}

impl Call {
    async fn new(d: &Arc<Room>, m: &Msg, from: SocketAddr, theirs: &Media, tag: String) -> std::io::Result<Arc<Call>> {
        let socket = UdpSocket::bind((d.mine, 0)).await?;
        let port = socket.local_addr()?.port();
        let private = match d.to.ip() {
            IpAddr::V4(a) => a.is_private(),
            IpAddr::V6(a) => a.is_unique_local(),
        };
        let at = d.public.lock().unwrap().filter(|_| !private).map_or(d.mine, |p| p.ip());
        let kind = if at.is_ipv6() { "IP6" } else { "IP4" };
        let (law, name) = (theirs.law, if theirs.law == A { "PCMA" } else { "PCMU" });
        let (mut form, mut key) = (law.to_string(), String::new());
        if !theirs.event.is_empty() {
            let e = &theirs.event;
            form += &format!(" {e}");
            key = format!("a=rtpmap:{e} telephone-event/8000\r\na=fmtp:{e} 0-15\r\n");
        }
        let now = std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).unwrap_or_default().as_secs();
        let own = format!(
            "v=0\r\no=OpenRegia {now} {now} IN {kind} {at}\r\ns=OpenRegia\r\nc=IN {kind} {at}\r\nt=0 0\r\nm=audio {port} RTP/AVP {form}\r\na=rtpmap:{law} {name}/8000\r\n{key}a=ptime:20\r\n"
        );
        let (number, name) = who(m);
        let (to, us) = (m.get("To").unwrap_or_default(), m.get("From").unwrap_or_default());
        Ok(Arc::new(Call {
            id: m.call().into(),
            number,
            name,
            room: Arc::downgrade(d),
            us: format!("{to};tag={tag}"),
            them: us.into(),
            tag,
            target: m.get("Contact").map_or_else(|| uri(us), uri).into(),
            road: m.all("Record-Route").map(str::to_string).collect(),
            peer: from,
            socket,
            law,
            own,
            ssrc: rand::random(),
            hear: OnceLock::new(),
            over: watch::Sender::new(false),
            answered: AtomicBool::new(false),
            way: Mutex::new(Way { to: Some(d.place(theirs.to)), seq: rand::random(), ts: rand::random(), ..Default::default() }),
        }))
    }

    /// Yes to an offer.
    fn accept(&self, m: &Msg, from: SocketAddr) -> Msg {
        let way = match Media::read(&m.body).map(|t| t.way).unwrap_or_default().as_str() {
            "sendonly" => "recvonly",
            "recvonly" => "sendonly",
            "inactive" => "inactive",
            _ => "sendrecv",
        };
        let mut r = m.answer(200, "OK", from, &self.tag);
        if let Some(d) = self.room.upgrade() {
            r.put("Contact", d.contact());
        }
        r.put("Content-Type", "application/sdp");
        r.body = format!("{}a={way}\r\n", self.own).into_bytes();
        r
    }

    /// A new offer for the same call.
    fn again(&self, m: &Msg, from: SocketAddr) -> Msg {
        if !m.body.is_empty() {
            let Some(t) = Media::read(&m.body) else { return m.answer(488, "Not Acceptable Here", from, &self.tag) };
            if self.room.upgrade().is_some_and(|d| d.line.desk.allow(t.to.ip()).is_ok()) {
                self.way.lock().unwrap().to = Some(t.to);
            }
        }
        self.accept(m, from)
    }

    /// Receives the voice of who is on the phone. It has to be set before `ring` says yes.
    pub fn hear(&self, f: impl Fn(Packet) + Send + Sync + 'static) {
        let _ = self.hear.set(Box::new(f));
    }

    /// Until the call is over.
    pub async fn done(&self) {
        let _ = self.over.subscribe().wait_for(|x| *x).await;
    }

    fn end(&self) {
        // Before the answer has been heard, the last word of the other side has still to find us.
        if !self.over.send_replace(true)
            && self.answered.load(Ordering::Relaxed)
            && let Some(d) = self.room.upgrade()
        {
            d.line.calls.lock().unwrap().remove(&self.id);
        }
    }

    /// Ends the call from here.
    pub async fn hang_up(&self) {
        self.end();
        if !self.answered.swap(false, Ordering::Relaxed) {
            return;
        }
        let Some(d) = self.room.upgrade() else { return };
        d.line.calls.lock().unwrap().remove(&self.id);
        let make = || {
            let mut m = Msg { first: format!("BYE {} SIP/2.0", self.target), ..Default::default() };
            self.road.iter().for_each(|r| m.put("Route", r.as_str()));
            m.put("From", self.us.as_str());
            m.put("To", self.them.as_str());
            m.put("Call-ID", self.id.as_str());
            m.put("CSeq", format!("{} BYE", d.seq.fetch_add(1, Ordering::Relaxed) + 1));
            m
        };
        let _ = timeout(5 * SECOND, d.ask_known(make, self.peer)).await;
    }

    /// Sends a piece of sound that lasts so many samples.
    fn put(&self, w: &mut Way, body: Arc<[u8]>, step: u32) {
        (w.seq, w.ts) = (w.seq.wrapping_add(1), w.ts.wrapping_add(step));
        let p = Packet { kind: self.law, mark: false, seq: w.seq, ts: w.ts, ssrc: self.ssrc, body };
        if let Some(to) = w.to {
            let _ = self.socket.try_send_to(&p.write(), to);
        }
    }

    /// Sends to the phone what the desk mixed for it.
    pub fn say(&self, p: &Packet) {
        if p.body.is_empty() {
            return;
        }
        // The browser and the phone may have chosen two different ones.
        let body = if p.kind == self.law { p.body.clone() } else { turn(&p.body, self.law).into() };
        let mut w = self.way.lock().unwrap();
        let mut step = body.len() as u32;
        if w.source == Some(p.ssrc) {
            match p.ts.wrapping_sub(w.at) {
                0 | 0x8000_0000.. => return, // an old one
                n if n < 8000 => step = n,   // what got lost leaves a hole of the right length
                _ => {}
            }
        }
        (w.source, w.at, w.last) = (Some(p.ssrc), p.ts, Some(Instant::now()));
        self.put(&mut w, body, step);
    }

    fn hush(&self, quiet: &Arc<[u8]>) {
        let mut w = self.way.lock().unwrap();
        if w.last.is_none_or(|l| l.elapsed() > Duration::from_millis(60)) {
            w.source = None;
            self.put(&mut w, quiet.clone(), TICK as u32);
        }
    }

    async fn run(self: Arc<Self>) {
        let quiet: Arc<[u8]> = vec![silence(self.law); TICK].into();
        let mut over = self.over.subscribe();
        let mut tick = interval(Duration::from_millis(20));
        tick.set_missed_tick_behavior(MissedTickBehavior::Skip);
        let (mut b, mut heard, mut from) = ([0; 1600], Instant::now(), None);
        loop {
            tokio::select! {
                _ = until(&mut over) => return,
                _ = tick.tick() => {
                    if heard.elapsed() > STILL {
                        tracing::info!(call = self.id, "a call has been silent for too long");
                        return self.hang_up().await;
                    }
                    // Until the desk sends something, silence: it opens the way back through the router, and the other side knows where we are.
                    self.hush(&quiet);
                }
                r = self.socket.recv_from(&mut b) => {
                    let Ok((n, src)) = r else {
                        sleep(Duration::from_millis(5)).await;
                        continue;
                    };
                    let Some(p) = Packet::read(&b[..n]) else { continue };
                    let src = SocketAddr::new(src.ip().to_canonical(), src.port());
                    if from != Some(src) {
                        if from.is_some() && heard.elapsed() < 2 * SECOND {
                            continue; // somebody else tries to get in
                        }
                        from = Some(src);
                        // It answers from where it hears: routers want so.
                        self.way.lock().unwrap().to = Some(src);
                    }
                    heard = Instant::now();
                    if matches!(p.kind, MU | A)
                        && !p.body.is_empty()
                        && let Some(f) = self.hear.get()
                    {
                        f(p);
                    }
                }
            }
        }
    }
}

/// The number that calls, and its name if the provider sends one.
fn who(m: &Msg) -> (String, String) {
    let from = m.get("From").unwrap_or_default();
    let (mut number, name) = (user(uri(from)).to_string(), display(from));
    if let Some(v) = m.get("P-Asserted-Identity") {
        if let Some((_, rest)) = v.split_once("sip:") {
            if let Some((u, _)) = rest.split_once('@').filter(|(u, _)| !u.is_empty()) {
                number = u.into();
            }
        } else if let Some((_, rest)) = v.split_once("tel:") {
            number = rest.trim_end_matches(['>', ';', ' ']).into();
        }
    }
    let number = number.split(';').next().unwrap_or_default();
    if ["", "anonymous", "unavailable", "unknown", "restricted"].contains(&number.to_lowercase().as_str()) {
        return Default::default();
    }
    (clean(number, 32), clean(if name == number { "" } else { name }, 60))
}

/// Leaves out what a screen should not show.
fn clean(s: &str, most: usize) -> String {
    s.chars().filter(|c| !c.is_control() && !matches!(*c, '\u{202a}'..='\u{202e}' | '\u{2066}'..='\u{2069}')).take(most).collect()
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::atomic::AtomicUsize;
    use tokio::net::TcpListener;
    use tokio::sync::Mutex as Turn;

    #[test]
    fn nothing_that_arrives_breaks_it() {
        noise::spoil(
            &[b"v=0\r\nc=IN IP4 1.2.3.4\r\nm=audio 4000 RTP/AVP 0 8 101\r\nc=IN IP4 5.6.7.8/127\r\na=rtpmap:101 telephone-event/8000\r\na=sendonly\r\n"],
            50_000,
            |b| drop(Media::read(b)),
        );
    }

    #[test]
    fn offers() {
        for (offer, law) in [
            ("v=0\r\nc=IN IP4 1.2.3.4\r\nm=audio 4000 RTP/AVP 18 8 0\r\n", Some(8)),
            ("v=0\nc=IN IP4 1.2.3.4\nm=video 5000 RTP/AVP 96\nm=audio 4000/2 RTP/AVP 0\nc=IN IP4 5.6.7.8/127\na=sendonly\n", Some(0)),
            ("v=0\r\nc=IN IP4 1.2.3.4\r\nm=audio 4000 RTP/SAVP 8\r\n", None),
            ("v=0\r\nm=audio 4000 RTP/AVP 8\r\n", None),
            ("m=audio 99999 RTP/AVP 8\r\nc=IN IP4 1.2.3.4\r\n", None),
            ("", None),
            ("m=audio", None),
            ("c=IN IP4\r\nm=audio 1 RTP/AVP 0", None),
        ] {
            assert_eq!(Media::read(offer.as_bytes()).map(|m| m.law), law, "{offer:?}");
        }
        let m = Media::read(b"v=0\nc=IN IP4 1.2.3.4\nm=audio 4000 RTP/AVP 0 101\nc=IN IP4 5.6.7.8\na=rtpmap:101 telephone-event/8000\na=sendonly\n").unwrap();
        assert_eq!((m.to.to_string().as_str(), m.way.as_str(), m.event.as_str()), ("5.6.7.8:4000", "sendonly", "101"));
    }

    #[test]
    fn who_calls() {
        let ask = |head: &[(&str, &str)]| who(&Msg { head: head.iter().map(|(k, v)| (k.to_string(), v.to_string())).collect(), ..Default::default() });
        assert_eq!(ask(&[("From", "\"Marta \u{202e}x\" <sip:+39010@phones>;tag=1")]), ("+39010".into(), "Marta x".into()));
        assert_eq!(ask(&[("From", "\"+39010\" <sip:+39010@phones>")]).1, "");
        assert_eq!(ask(&[("From", "<sip:anonymous@anonymous.invalid>")]), Default::default());
        assert_eq!(ask(&[("From", "<sip:trunk@phones>"), ("P-Asserted-Identity", "\"M\" <sip:+3902;x=y@phones>")]).0, "+3902");
        assert_eq!(ask(&[("From", "<sip:trunk@phones>"), ("P-Asserted-Identity", "<tel:+3903>")]).0, "+3903");
    }

    /// The smallest telephone company.
    struct Company {
        at: SocketAddr,
        udp: Option<Arc<UdpSocket>>,
        tcp: Mutex<Option<mpsc::UnboundedSender<Vec<u8>>>>,
        client: Mutex<Option<(String, SocketAddr)>>,
        came: mpsc::UnboundedSender<Msg>,
        news: Turn<mpsc::UnboundedReceiver<Msg>>,
        left: AtomicBool,
        asked: AtomicUsize,
    }

    impl Company {
        async fn open(tcp: bool) -> Arc<Company> {
            let (came, news) = mpsc::unbounded_channel();
            let udp = Arc::new(UdpSocket::bind("127.0.0.1:0").await.unwrap());
            let l = TcpListener::bind("127.0.0.1:0").await.unwrap();
            let at = if tcp { l.local_addr() } else { udp.local_addr() }.unwrap();
            let c = Arc::new(Company {
                at,
                udp: (!tcp).then(|| udp.clone()),
                tcp: Mutex::default(),
                client: Mutex::default(),
                came,
                news: Turn::new(news),
                left: false.into(),
                asked: 0.into(),
            });
            let me = c.clone();
            tokio::spawn(async move {
                let mut b = vec![0; 65536];
                if !tcp {
                    while let Ok((n, from)) = udp.recv_from(&mut b).await {
                        me.hear(&b[..n], from).await;
                    }
                }
                let (mut s, from) = l.accept().await.unwrap();
                let (tx, mut rx) = mpsc::unbounded_channel::<Vec<u8>>();
                *me.tcp.lock().unwrap() = Some(tx);
                let mut all = vec![];
                loop {
                    tokio::select! {
                        b = rx.recv() => { let _ = s.write_all(&b.unwrap()).await; }
                        r = s.read_buf(&mut all) => {
                            if r.unwrap_or(0) == 0 { return; }
                            while let Some(n) = Msg::length(&all) {
                                me.hear(&all.drain(..n).collect::<Vec<_>>(), from).await;
                            }
                        }
                    }
                }
            });
            c
        }

        async fn send(&self, m: &Msg, to: SocketAddr) {
            match &self.udp {
                Some(u) => drop(u.send_to(&m.write(), to).await),
                None => drop(self.tcp.lock().unwrap().as_ref().unwrap().send(m.write())),
            }
        }

        async fn hear(&self, b: &[u8], from: SocketAddr) {
            let Some(m) = Msg::read(b) else { return };
            match m.method() {
                "REGISTER" => {
                    self.asked.fetch_add(1, Ordering::Relaxed);
                    let mut want = Msg { first: "SIP/2.0 401 Unauthorized".into(), ..Default::default() };
                    want.put("WWW-Authenticate", "Digest realm=\"phones\", nonce=\"n0nce\", algorithm=MD5");
                    let good = Challenge::of(&want).unwrap().answer("REGISTER", m.to_whom(), "radio", "right", "");
                    let r = match m.get("Authorization") {
                        None => {
                            let mut r = m.answer(401, "Unauthorized", from, "co");
                            r.put("WWW-Authenticate", want.get("WWW-Authenticate").unwrap());
                            r
                        }
                        Some(a) if a != good => m.answer(403, "Forbidden", from, "co"),
                        Some(_) => {
                            *self.client.lock().unwrap() = Some((uri(m.get("Contact").unwrap()).into(), from));
                            self.left.store(m.get("Expires") == Some("0"), Ordering::Relaxed);
                            let mut r = m.answer(200, "OK", from, "co");
                            r.put("Expires", "120");
                            r
                        }
                    };
                    self.send(&r, from).await;
                }
                "BYE" => {
                    self.send(&m.answer(200, "OK", from, "co"), from).await;
                    let _ = self.came.send(m);
                }
                _ => drop(self.came.send(m)),
            }
        }

        /// Somebody dials the number: the answer, after the last word about it.
        async fn call(&self, id: &str, forms: &str, port: u16) -> Msg {
            let mut offer = self.letter("INVITE", id, "");
            offer.put("Contact", format!("<sip:company@{}>", self.at));
            offer.body = format!("v=0\r\nc=IN IP4 127.0.0.1\r\nm=audio {port} RTP/AVP {forms}\r\na=rtpmap:101 telephone-event/8000\r\na=sendrecv\r\n").into();
            let to = self.client.lock().unwrap().clone().unwrap().1;
            self.send(&offer, to).await;
            let r = self.next(|m| m.code() >= 200 && m.call() == id).await;
            self.send(&self.letter("ACK", id, r.get("To").unwrap()), to).await;
            r
        }

        fn letter(&self, method: &str, id: &str, to: &str) -> Msg {
            let mut m = Msg { first: format!("{method} {} SIP/2.0", self.client.lock().unwrap().as_ref().unwrap().0), ..Default::default() };
            m.put("Via", format!("SIP/2.0/UDP {};branch=z9hG4bK{id}{method};rport", self.at));
            m.put("From", "\"Marta\" <sip:+390101234567@phones>;tag=abc");
            m.put("To", if to.is_empty() { "<sip:radio@phones>" } else { to });
            m.put("Call-ID", id);
            m.put("CSeq", format!("1 {method}"));
            m
        }

        async fn next(&self, what: impl Fn(&Msg) -> bool) -> Msg {
            let mut l = self.news.lock().await;
            let wait = async {
                loop {
                    let m = l.recv().await.unwrap();
                    if what(&m) {
                        return m;
                    }
                }
            };
            timeout(5 * SECOND, wait).await.expect("nothing comes")
        }
    }

    struct Studio {
        full: AtomicBool,
        shut: bool,
        calls: mpsc::UnboundedSender<Arc<Call>>,
        heard: mpsc::UnboundedSender<Packet>,
    }

    impl Desk for Studio {
        fn allow(&self, _: IpAddr) -> Result<(), String> {
            if self.shut { Err("not there".into()) } else { Ok(()) }
        }
        fn ring(&self, c: Arc<Call>) -> BoxFuture<'static, bool> {
            let (yes, heard) = (!self.full.load(Ordering::Relaxed), self.heard.clone());
            if yes {
                c.hear(move |p| drop(heard.send(p)));
                let _ = self.calls.send(c);
            }
            Box::pin(async move { yes })
        }
        fn tell(&self, _: State) {}
    }

    async fn soon(what: &str, f: impl Fn() -> bool) {
        for _ in 0..500 {
            if f() {
                return;
            }
            sleep(Duration::from_millis(10)).await;
        }
        panic!("{what}");
    }

    async fn talk(tcp: bool) {
        let c = Company::open(tcp).await;
        let ((calls, mut came), (heard, mut voices)) = (mpsc::unbounded_channel(), mpsc::unbounded_channel());
        let studio = Arc::new(Studio { full: false.into(), shut: false, calls, heard });
        let acc =
            Account { server: c.at.to_string(), transport: if tcp { "tcp" } else { "udp" }.into(), user: "radio".into(), password: "right".into(), ..Default::default() };
        let l = Line::open(acc, studio.clone());
        soon("it does not register", || l.state().up).await;

        let phone = UdpSocket::bind("127.0.0.1:0").await.unwrap();
        let port = phone.local_addr().unwrap().port();
        let r = c.call("one", "8 101", port).await;
        let call = came.recv().await.unwrap();
        assert_eq!((call.number.as_str(), call.name.as_str(), r.code()), ("+390101234567", "Marta", 200));
        let m = Media::read(&r.body).unwrap();
        assert_eq!((m.law, m.way.as_str(), m.event.as_str()), (A, "sendrecv", "101"));
        // Silence comes at once, to open the way.
        let mut b = [0; 2000];
        let mut next = async || {
            let n = timeout(2 * SECOND, phone.recv(&mut b)).await.expect("no sound").unwrap();
            Packet::read(&b[..n]).unwrap()
        };
        let p = next().await;
        assert_eq!((p.kind, p.body[0], p.body.len()), (A, 0xd5, 160));
        let voice = Packet { kind: A, seq: 7, ts: 160, ssrc: 5, body: Arc::from([1u8, 2, 3]), ..Default::default() };
        phone.send_to(&voice.write(), m.to).await.unwrap();
        assert_eq!(voices.recv().await.unwrap(), voice);
        // What the desk says, in the other form: it has to be changed.
        for i in 0..5 {
            call.say(&Packet { kind: MU, ssrc: 9, ts: 1000 + 160 * i, body: Arc::from([0x80u8, 0]), ..Default::default() });
        }
        while next().await.body[..] != turn(&[0x80, 0], A) {}
        // They hang up.
        let desk = c.client.lock().unwrap().clone().unwrap().1;
        c.send(&c.letter("BYE", "one", r.get("To").unwrap()), desk).await;
        timeout(2 * SECOND, call.done()).await.expect("it goes on after they hung up");
        // We hang up.
        assert_eq!(Media::read(&c.call("two", "0 8", port).await.body).unwrap().law, MU, "the first form they like");
        let call = came.recv().await.unwrap();
        soon("they never hear the answer", || call.answered.load(Ordering::Relaxed)).await;
        call.hang_up().await;
        let bye = c.next(|m| m.method() == "BYE").await;
        assert_eq!((bye.call(), bye.to_whom(), param(bye.get("To").unwrap(), "tag")), ("two", &*format!("sip:company@{}", c.at), Some("abc")));

        studio.full.store(true, Ordering::Relaxed);
        assert_eq!(c.call("three", "0 8", port).await.code(), 486, "nobody is in the studio");
        assert_eq!(c.call("four", "9 18", port).await.code(), 488, "a sound nobody understands");
        soon("calls left behind", || l.me.calls.lock().unwrap().is_empty()).await;
        l.close().await;
        assert!(c.left.load(Ordering::Relaxed), "it goes away without a word");
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn a_call_over_udp() {
        talk(false).await;
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn a_call_over_tcp() {
        talk(true).await;
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn the_provider_says_no() {
        let c = Company::open(false).await;
        let studio = |shut| Arc::new(Studio { full: false.into(), shut, calls: mpsc::unbounded_channel().0, heard: mpsc::unbounded_channel().0 });
        let acc = |password: &str| Account { server: c.at.to_string(), transport: "udp".into(), user: "radio".into(), password: password.into(), ..Default::default() };
        let l = Line::open(acc("wrong"), studio(false));
        soon("it does not say that the password is wrong", || l.state().code == 403).await;
        assert_eq!((l.state().error.as_str(), c.asked.load(Ordering::Relaxed)), ("403 Forbidden", 2), "and it does not insist");
        let o = Line::open(acc("right"), studio(true));
        soon("it goes where it may not", || o.state().error == "not there").await;
        l.close().await;
    }
}
