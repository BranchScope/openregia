//! The ports. A listener is recognized before anything else reads their connection, so that it can be given whole to the process of the
//! station; the same for a DJ. Everything else goes to the web server.

use crate::listen::Heard;
use crate::{Body, Request, Response, Server, Way, agent_of, ctx::query, language, plain, plain_as_is};
use base::i18n;
use base64::Engine as _;
use base64::prelude::BASE64_STANDARD;
use bytes::Bytes;
use http::header::*;
use http::{HeaderMap, Method, StatusCode, Version};
use http_body_util::BodyExt;
use hyper::body::Incoming;
use hyper::service::service_fn;
use hyper_util::rt::{TokioExecutor, TokioIo, TokioTimer};
use hyper_util::server::conn::auto;
use porter::{Arrival, Doors, Listener};
use radio::feed::DJS;
use radio::live::{Coming, client_name};
use radio::{Line, one_line, song_text};
use std::convert::Infallible;
use std::net::SocketAddr;
use std::os::fd::OwnedFd;
use std::pin::Pin;
use std::sync::Arc;
use std::task::{Context, Poll};
use std::time::Duration;
use tokio::io::{AsyncRead, AsyncReadExt, AsyncWrite, AsyncWriteExt, ReadBuf};
use tokio::net::{TcpListener, TcpStream, UnixStream};
use tokio::time::timeout;

/// What a port is for.
#[derive(Clone, Copy, Debug, PartialEq)]
pub enum Door {
    Web,
    /// The same, with TLS.
    Https,
    /// Listeners and DJs, with the words of Icecast. TLS too, for those who begin with it.
    Stream,
    /// The DJs of the first Shoutcast.
    Shoutcast,
}

/// How long one may take to say what they want.
const SHY: Duration = Duration::from_secs(15);
const LONGEST_HEAD: usize = 64 << 10;
const TLS: u8 = 0x16;
const RTMP: u8 = 0x03;
const STUN: u8 = 0x00; // the length of a message, which is short

/// Takes care of whoever comes to a port, until the program ends.
pub async fn serve(s: Arc<Server>, l: TcpListener, d: Door) {
    let tls = match d {
        Door::Https => s.app.tls(false).ok(),
        Door::Stream => s.app.tls(true).ok(),
        _ => None,
    };
    loop {
        let (c, peer) = match l.accept().await {
            Ok(c) => c,
            Err(e) => {
                // Too many open files, for example: the others need the time to finish.
                tracing::warn!(err = %e, "a connection was not taken");
                tokio::time::sleep(Duration::from_millis(100)).await;
                continue;
            }
        };
        let _ = c.set_nodelay(true);
        let (s, tls) = (s.clone(), tls.clone());
        tokio::spawn(async move {
            match d {
                Door::Shoutcast => s.shoutcast(c, peer).await,
                _ => s.meet(c, peer, d, tls).await,
            }
        });
    }
}

/// Takes care of whoever comes through the doors of the carrier, where there is one: who knocks there, and who was waiting for OpenRegia to
/// come back from an update.
pub fn doors(s: Arc<Server>) {
    let here = tokio::runtime::Handle::current();
    let run = move || {
        let _in = here.enter();
        let tls = s.app.tls(true).ok();
        let mut told = false;
        loop {
            if let Ok(d) = Doors::knock().map(Arc::new) {
                s.app.attached(Some(d.clone()));
                let each = |a| match a {
                    Arrival::In(door, c) => {
                        let d = if door == porter::WEB { Door::Web } else { Door::Stream };
                        if let Some((c, peer)) = known(c) {
                            let (s, tls) = (s.clone(), tls.clone().filter(|_| d == Door::Stream));
                            here.spawn(async move { s.meet(c, peer, d, tls).await });
                        }
                    }
                    Arrival::Back(l, c) => drop(here.spawn(s.clone().back(*l, c))),
                    Arrival::All(station) => s.app.all_back(&station),
                };
                if d.attach().is_ok() {
                    if !std::mem::replace(&mut told, true) {
                        tracing::info!("listeners come in through the carrier");
                    }
                    let _ = d.run(each);
                }
                s.app.attached(None);
            }
            std::thread::sleep(Duration::from_secs(3));
        }
    };
    let _ = std::thread::Builder::new().name("doors".into()).spawn(run);
}

/// A connection that was opened by somebody else, and who is at the other end.
fn known(c: OwnedFd) -> Option<(TcpStream, SocketAddr)> {
    let c = std::net::TcpStream::from(c);
    c.set_nonblocking(true).ok()?;
    let _ = c.set_nodelay(true);
    let peer = c.peer_addr().ok()?;
    Some((TcpStream::from_std(c).ok()?, peer))
}

/// Gives back first what was already read.
struct Again<T> {
    first: Bytes,
    then: T,
}

impl<T: AsyncRead + Unpin> AsyncRead for Again<T> {
    fn poll_read(mut self: Pin<&mut Self>, cx: &mut Context<'_>, buf: &mut ReadBuf<'_>) -> Poll<std::io::Result<()>> {
        if !self.first.is_empty() {
            let n = self.first.len().min(buf.remaining());
            buf.put_slice(&self.first.split_to(n));
            return Poll::Ready(Ok(()));
        }
        Pin::new(&mut self.then).poll_read(cx, buf)
    }
}

impl<T: AsyncWrite + Unpin> AsyncWrite for Again<T> {
    fn poll_write(mut self: Pin<&mut Self>, cx: &mut Context<'_>, b: &[u8]) -> Poll<std::io::Result<usize>> {
        Pin::new(&mut self.then).poll_write(cx, b)
    }
    fn poll_flush(mut self: Pin<&mut Self>, cx: &mut Context<'_>) -> Poll<std::io::Result<()>> {
        Pin::new(&mut self.then).poll_flush(cx)
    }
    fn poll_shutdown(mut self: Pin<&mut Self>, cx: &mut Context<'_>) -> Poll<std::io::Result<()>> {
        Pin::new(&mut self.then).poll_shutdown(cx)
    }
    fn poll_write_vectored(mut self: Pin<&mut Self>, cx: &mut Context<'_>, b: &[std::io::IoSlice<'_>]) -> Poll<std::io::Result<usize>> {
        Pin::new(&mut self.then).poll_write_vectored(cx, b)
    }
    fn is_write_vectored(&self) -> bool {
        self.then.is_write_vectored()
    }
}

fn end_of_head(b: &[u8]) -> Option<usize> {
    b.windows(4).position(|w| w == b"\r\n\r\n").map(|i| i + 4).or_else(|| b.windows(2).position(|w| w == b"\n\n").map(|i| i + 2))
}

/// Looks at how a connection begins, and leaves it as it is. None: they went away, or said nothing.
async fn look(c: &TcpStream, whole: bool) -> Option<(Vec<u8>, Option<usize>)> {
    let mut b = vec![0; 2048];
    let mut wait = 1;
    timeout(SHY, async {
        loop {
            let n = c.peek(&mut b).await.ok().filter(|n| *n > 0)?;
            if let Some(i) = end_of_head(&b[..n]) {
                return Some((b[..n].to_vec(), Some(i)));
            }
            if !whole && !wants(&b[..n]) {
                return Some((b[..n].to_vec(), None));
            }
            if n == b.len() {
                if n >= LONGEST_HEAD {
                    return Some((b, None));
                }
                b.resize(n * 2, 0);
                continue;
            }
            // The rest is on its way.
            tokio::time::sleep(Duration::from_millis(wait)).await;
            wait = (wait * 2).min(50);
        }
    })
    .await
    .ok()?
}

/// Whether what came so far may be from somebody who wants to listen.
fn wants(b: &[u8]) -> bool {
    let n = b.len().min(12);
    b[..n] == b"GET /listen/"[..n] || b.len() < 8
}

/// Reads the first lines of a request, as loosely as the programs of the radios write them.
fn request_of(head: &[u8]) -> Option<http::request::Parts> {
    let text: Vec<&[u8]> = head.split(|b| *b == b'\n').map(|l| l.strip_suffix(b"\r").unwrap_or(l)).collect();
    let first = String::from_utf8_lossy(text.first()?).into_owned();
    let mut words = first.split_ascii_whitespace();
    let (method, target, version) = (words.next()?, words.next()?, words.next().unwrap_or("HTTP/1.0"));
    let target = if target.starts_with('/') { target.to_string() } else { format!("/{target}") };
    let mut r = http::Request::builder()
        .method(Method::from_bytes(method.as_bytes()).ok()?)
        .uri(target.as_str())
        .version(if version == "HTTP/1.1" { Version::HTTP_11 } else { Version::HTTP_10 })
        .body(())
        .ok()?
        .into_parts()
        .0;
    for l in &text[1..] {
        let Some(i) = l.iter().position(|b| *b == b':') else { continue };
        if let (Ok(k), Ok(v)) = (HeaderName::from_bytes(l[..i].trim_ascii()), HeaderValue::from_bytes(l[i + 1..].trim_ascii())) {
            r.headers.append(k, v);
        }
    }
    Some(r)
}

/// Who did not come through a proxy wrote these by themselves.
fn unbelieved(h: &mut HeaderMap, peer: SocketAddr) {
    if !radio::near(peer.ip()) {
        for k in ["cf-connecting-ip", "x-real-ip", "x-forwarded-for"] {
            h.remove(k);
        }
    }
}

fn basic(h: &HeaderMap) -> Option<(String, String)> {
    let v = h.get(AUTHORIZATION)?.to_str().ok()?;
    let (kind, v) = v.split_once(' ')?;
    let b = BASE64_STANDARD.decode(v.trim()).ok().filter(|_| kind.eq_ignore_ascii_case("basic"))?;
    let s = radio::old_text(&b);
    s.split_once(':').map(|(a, b)| (a.to_string(), b.to_string()))
}

/// "station:user:password": the first Shoutcast only has the password, so it carries the station too.
fn split_password(s: &str) -> Option<(&str, &str)> {
    s.trim().split_once(':').filter(|(_, r)| r.contains(':'))
}

const TITLE_TAKEN: &str = r#"<?xml version="1.0"?><iceresponse><message>Metadata update successful</message><return>1</return></iceresponse>"#;

impl Server {
    /// A listener who was with the carrier.
    async fn back(self: Arc<Self>, l: Listener, c: OwnedFd) {
        if l.new {
            let peer = std::net::TcpStream::from(c);
            let (Ok(at), Some(mut h)) = (peer.peer_addr(), request_of(&l.asked)) else { return };
            unbelieved(&mut h.headers, at);
            let (ip, _) = self.app.who_calls(at, &h.headers, false).await;
            let new = Some((ip, agent_of(&h.headers).to_string(), query(h.uri.query().unwrap_or_default(), "tag")));
            return self.app.welcome_back(l, new, peer.into()).await;
        }
        self.app.welcome_back(l, None, c).await;
    }

    async fn meet(self: Arc<Self>, c: TcpStream, peer: SocketAddr, d: Door, tls: Option<Arc<rustls::ServerConfig>>) {
        let Some((first, end)) = (if d == Door::Https { Some((vec![TLS], None)) } else { look(&c, false).await }) else { return };
        match first[0] {
            TLS if tls.is_some() => {
                let Ok(Ok(mut c)) = timeout(SHY, tokio_rustls::TlsAcceptor::from(tls.unwrap()).accept(c)).await else { return };
                let way = Way { peer, tls: true };
                if c.get_ref().1.alpn_protocol() == Some(b"h2") {
                    return self.http(c, way, d).await;
                }
                // What comes is not for the eyes of the kernel: it is read here, and given back.
                let mut b = Vec::with_capacity(2048);
                let end = timeout(SHY, async {
                    loop {
                        match c.read_buf(&mut b).await {
                            Ok(0) | Err(_) => return None,
                            Ok(_) => {}
                        }
                        let end = end_of_head(&b);
                        if end.is_some() || b.len() > LONGEST_HEAD || b[0] == RTMP {
                            return Some(end);
                        }
                    }
                })
                .await;
                let Ok(Some(end)) = end else { return };
                if b[0] == RTMP && d == Door::Stream {
                    return self.app.rtmp(Box::new(Again { first: b.into(), then: c }), peer).await;
                }
                if let Some(end) = end
                    && let Some(h) = request_of(&b[..end])
                {
                    if let Some(g) = self.guest(&h, peer, true, d).await {
                        let hello = g.hello(h.version);
                        if let Some((ours, theirs)) = pair()
                            && self.app.welcome(g.station, g.visitor, hello, theirs)
                        {
                            return join(c, ours, &[]).await;
                        }
                        return;
                    }
                    if d == Door::Stream && is_source(&h) {
                        return self.source(h, Bytes::copy_from_slice(&b[end..]), peer, true, Come::Line(Box::new(c))).await;
                    }
                }
                self.http(Again { first: b.into(), then: c }, way, d).await;
            }
            RTMP if d == Door::Stream => self.app.rtmp(Box::new(c), peer).await,
            STUN if d == Door::Stream => self.app.rtc_line(c, peer).await,
            _ => {
                let way = Way { peer, tls: false };
                // The words of Icecast are not always those of HTTP.
                let end = if end.is_none() && d == Door::Stream { look(&c, true).await.and_then(|x| x.1.map(|e| (x.0, e))) } else { end.map(|e| (first, e)) };
                if let Some((b, end)) = end
                    && let Some(h) = request_of(&b[..end])
                {
                    if let Some(g) = self.guest(&h, peer, false, d).await {
                        let hello = g.hello(h.version);
                        if let Some(c) = taken(c, end).await.and_then(given) {
                            self.app.welcome(g.station, g.visitor, hello, c);
                        }
                        return;
                    }
                    if d == Door::Stream && is_source(&h) {
                        let Some(c) = taken(c, end).await else { return };
                        return self.source(h, Bytes::new(), peer, false, Come::Socket(c)).await;
                    }
                }
                self.http(c, way, d).await;
            }
        }
    }

    /// Somebody who can go straight to the station. None: the web server knows what to say to them.
    async fn guest(&self, h: &http::request::Parts, peer: SocketAddr, tls: bool, d: Door) -> Option<Box<crate::listen::Guest>> {
        if h.method != "GET" {
            return None;
        }
        let path = h.uri.path();
        let path = match d {
            Door::Stream => {
                let p = path.trim_matches('/');
                let p = p.strip_prefix("listen/").unwrap_or(p);
                p.contains('/').then_some(p).filter(|p| !p.starts_with("admin"))?
            }
            _ => path.strip_prefix("/listen/")?,
        };
        let mut heads = h.headers.clone();
        if d == Door::Stream {
            unbelieved(&mut heads, peer);
        }
        let (ip, secure) = self.app.who_calls(peer, &heads, tls).await;
        if d != Door::Stream && crate::rules::only_https(&self.app, h, secure).1.is_some() {
            return None;
        }
        match self.listen(h, path, &ip, secure).await {
            Heard::Come(g) => Some(g),
            Heard::Said(_) => None,
        }
    }

    /// The web server.
    async fn http(self: Arc<Self>, c: impl Line, way: Way, d: Door) {
        let mut b = auto::Builder::new(TokioExecutor::new());
        b.http1().title_case_headers(true).timer(TokioTimer::new()).header_read_timeout(SHY).half_close(false).max_buf_size(LONGEST_HEAD.max(128 << 10));
        b.http2().timer(TokioTimer::new()).keep_alive_interval(Some(Duration::from_secs(60)));
        let answer = service_fn(move |r: http::Request<Incoming>| {
            let me = self.clone();
            async move {
                let r: Request = r.map(|b| Body::new(b.map_err(|e| e.into())));
                Ok::<_, Infallible>(if d == Door::Stream { me.stream_answer(r, way).await } else { me.answer(r, way).await })
            }
        });
        let _ = b.serve_connection_with_upgrades(TokioIo::new(c), answer).await;
    }

    /// What the port of the listeners says to whoever did not simply come to listen.
    async fn stream_answer(self: &Arc<Self>, r: Request, way: Way) -> Response {
        let (mut h, body) = r.into_parts();
        unbelieved(&mut h.headers, way.peer);
        let p = h.uri.path().trim_matches('/').to_string();
        let mut r = if is_source(&h) {
            // In pieces, or on a connection that has already been used.
            let Some((ours, theirs)) = pair() else { return plain(503, "not available") };
            let (tell, told) = tokio::sync::oneshot::channel();
            let (me, peer) = (self.clone(), way.peer);
            tokio::spawn(async move { me.source(h, Bytes::new(), peer, way.tls, Come::Pieces { tell, body, ours, theirs }).await });
            told.await.unwrap_or_else(|_| plain(503, "not available"))
        } else if p == "admin/metadata" || p == "admin.cgi" {
            let (ip, _) = self.app.who_calls(way.peer, &h.headers, way.tls).await;
            self.title(&h, &ip).await
        } else if p == "status-json.xsl" {
            self.icecast_status()
        } else {
            let (ip, secure) = self.app.who_calls(way.peer, &h.headers, way.tls).await;
            self.sound(&h, &format!("/listen/{}", p.strip_prefix("listen/").unwrap_or(&p)), &ip, secure).await
        };
        r.headers_mut().insert(SERVER, HeaderValue::from_static("OpenRegia"));
        r
    }

    /// A program that wants to go live.
    async fn source(self: Arc<Self>, mut h: http::request::Parts, first: Bytes, peer: SocketAddr, tls: bool, come: Come) {
        unbelieved(&mut h.headers, peer);
        let p = h.uri.path().trim_matches('/').to_string();
        let name = p.split('/').next().unwrap_or_default();
        let Some(st) = self.station_by_name(name) else { return come.deny(404, "Station not found: use /station-name as the mount").await };
        let ip = radio::net_of(&self.app.who_calls(peer, &h.headers, tls).await.0);
        if !DJS.allow(&ip, 12, Duration::from_secs(60)) {
            return come.deny(429, "Too many attempts, try again in a minute").await;
        }
        let (user, password) = basic(&h.headers).unwrap_or_default();
        let e = self.app.engine(st.id);
        let dj = match self.app.auth_streamer(st.id, &user, &password).await {
            Ok(s) => s,
            Err(x) => {
                tracing::info!(station = st.short_name, user, reason = %x, "DJ refused");
                e.log(&format!("Live show refused for {user:?}: {x}"));
                return come.deny(401, &x.to_string()).await;
            }
        };
        DJS.reset(&ip);
        let head = |n: HeaderName| h.headers.get(n).and_then(|v| v.to_str().ok()).unwrap_or_default().to_string();
        let waits = head(EXPECT).eq_ignore_ascii_case("100-continue");
        let (kind, client) = (head(CONTENT_TYPE), client_name(&head(USER_AGENT)));
        let show = |socket: OwnedFd, head: Vec<u8>, hello: &[u8]| Coming {
            kind,
            client,
            after: String::new(),
            socket,
            head,
            hello: hello.to_vec(),
            held: 0.0,
            session: None,
            recorded_elsewhere: false,
        };
        let yes: &[u8] = if waits { b"HTTP/1.1 100 Continue\r\n\r\n" } else { b"HTTP/1.0 200 OK\r\nServer: OpenRegia\r\n\r\n" };
        match come {
            Come::Socket(c) => {
                let (Some(ours), Some(socket)) = (again(&c), given(c)) else { return };
                if let Err(x) = e.go_live(&dj, show(socket, first.to_vec(), yes)).await {
                    let ours = std::net::TcpStream::from(ours);
                    if let Ok(c) = TcpStream::from_std(ours) {
                        Come::Socket(c).deny(403, &x.to_string()).await;
                    }
                }
            }
            Come::Line(c) => {
                let Some((ours, theirs)) = pair() else { return };
                match e.go_live(&dj, show(theirs, first.to_vec(), yes)).await {
                    Ok(_) => join(c, ours, &[]).await,
                    Err(x) => Come::Line(c).deny(403, &x.to_string()).await,
                }
            }
            Come::Pieces { tell, mut body, mut ours, theirs } => match e.go_live(&dj, show(theirs, vec![], b"")).await {
                Ok(l) => {
                    let _ = tell.send(Response::new(crate::empty()));
                    let over = l.ended();
                    let feed = async {
                        while let Some(Ok(f)) = body.frame().await {
                            if let Some(b) = f.data_ref()
                                && ours.write_all(b).await.is_err()
                            {
                                break;
                            }
                        }
                    };
                    tokio::select! { _ = feed => {}, _ = over => {} }
                }
                Err(x) => drop(tell.send(plain(403, &x.to_string()))),
            },
        }
    }

    /// The titles that the programs of the DJs send while they play.
    async fn title(&self, h: &http::request::Parts, ip: &str) -> Response {
        let lang = language(&h.uri, &h.headers);
        let q = |n: &str| raw_query(h.uri.query().unwrap_or_default(), n);
        let mut mount = q("mount").trim_matches('/').to_string();
        let (user, mut password) = basic(&h.headers).unwrap_or_else(|| (String::new(), q("pass"))); // Shoutcast passes the password in the address
        if mount.is_empty()
            && let Some((s, rest)) = split_password(&password.clone())
        {
            (mount, password) = (s.into(), rest.into());
        }
        let no = |code: u16, id: &str| plain(code, &i18n::t(&lang, id, &[]));
        let Some(st) = self.station_by_name(mount.split('/').next().unwrap_or_default()) else { return no(404, "station_not_found") };
        let mut song = q("song");
        if song.is_empty() {
            song = song_text(&q("artist"), &q("title"));
        }
        let ip = radio::net_of(ip);
        if !DJS.allow(&ip, 12, Duration::from_secs(60)) {
            return no(429, "too_many_attempts_try_again"); // the same passwords open the live show
        }
        let dj = match self.app.auth_streamer(st.id, &user, &password).await {
            Ok(s) => s,
            Err(e) => {
                let mut r = plain(401, &e.say(&lang));
                r.headers_mut().insert(WWW_AUTHENTICATE, HeaderValue::from_static("Basic realm=\"OpenRegia\""));
                return r;
            }
        };
        DJS.reset(&ip);
        let e = self.app.engine(st.id);
        let Some(l) = e.live().filter(|l| l.streamer == dj.id) else { return no(400, "you_arent_live") };
        let song = one_line(&song);
        if !song.is_empty() {
            e.set_live_title(&l, &song).await;
        }
        let mut r = plain_as_is(TITLE_TAKEN.into());
        r.headers_mut().insert(CONTENT_TYPE, HeaderValue::from_static("text/xml"));
        r
    }

    /// The first Shoutcast: a password, a few headers, and then the sound.
    async fn shoutcast(self: Arc<Self>, mut c: TcpStream, peer: SocketAddr) {
        let read_line = async |c: &mut TcpStream| {
            let mut l = vec![];
            // A byte at a time: what follows is for the station.
            while l.len() < 8192 {
                match c.read_u8().await {
                    Ok(b'\n') => return Some(radio::old_text(&l).trim_end_matches('\r').to_string()),
                    Ok(b) => l.push(b),
                    Err(_) => return None,
                }
            }
            None
        };
        let long = Duration::from_secs(20);
        let Ok(Some(first)) = timeout(long, read_line(&mut c)).await else { return };
        if first.starts_with("GET ") {
            // A title, on the same port.
            let mut head = format!("{first}\r\n");
            loop {
                let Ok(Some(l)) = timeout(long, read_line(&mut c)).await else { return };
                head += &format!("{l}\r\n");
                if l.is_empty() || head.len() > LONGEST_HEAD {
                    break;
                }
            }
            let Some(mut h) = request_of(head.as_bytes()) else { return };
            unbelieved(&mut h.headers, peer);
            let ip = self.app.who_calls(peer, &h.headers, false).await.0;
            let _ = c.write_all(&raw(self.title(&h, &ip).await).await).await;
            return;
        }
        let ip = radio::net_of(&peer.ip().to_canonical().to_string());
        let found = split_password(&first).and_then(|(n, rest)| Some((self.station_by_name(n)?, rest.to_string())));
        let dj = match found.filter(|_| DJS.allow(&ip, 12, Duration::from_secs(60))) {
            Some((st, rest)) => self.app.auth_streamer(st.id, "", &rest).await.ok().map(|s| (st, s)),
            None => None,
        };
        let Some((st, dj)) = dj else {
            let _ = c.write_all(b"invalid password\r\n").await;
            return;
        };
        DJS.reset(&ip);
        if c.write_all(b"OK2\r\nicy-caps:11\r\n\r\n").await.is_err() {
            return;
        }
        let mut kind = "audio/mpeg".to_string();
        loop {
            let Ok(Some(l)) = timeout(long, read_line(&mut c)).await else { return };
            match l.trim().split_once(':') {
                Some((k, v)) if k.eq_ignore_ascii_case("content-type") => kind = v.trim().into(),
                None if l.trim().is_empty() => break,
                _ => {}
            }
        }
        let Some(socket) = given(c) else { return };
        let show = Coming {
            kind,
            client: "Shoutcast v1".into(),
            after: String::new(),
            socket,
            head: vec![],
            hello: vec![],
            held: 0.0,
            session: None,
            recorded_elsewhere: false,
        };
        if let Err(e) = self.app.engine(st.id).go_live(&dj, show).await {
            tracing::info!(station = st.short_name, reason = %e, "DJ refused");
        }
    }
}

/// How the connection of a DJ got here.
enum Come {
    Socket(TcpStream),
    Line(Box<dyn Line>),
    Pieces { tell: tokio::sync::oneshot::Sender<Response>, body: Body, ours: UnixStream, theirs: OwnedFd },
}

impl Come {
    async fn deny(self, code: u16, why: &str) {
        let text = StatusCode::from_u16(code).ok().and_then(|c| c.canonical_reason()).unwrap_or_default();
        let ask = if code == 401 { "WWW-Authenticate: Basic realm=\"OpenRegia\"\r\n" } else { "" };
        let s = format!("HTTP/1.0 {code} {text}\r\nServer: OpenRegia\r\n{ask}Content-Type: text/plain; charset=utf-8\r\nContent-Length: {}\r\n\r\n{why}", why.len());
        match self {
            Come::Socket(mut c) => bye(&mut c, s.as_bytes()).await,
            Come::Line(mut c) => bye(&mut c, s.as_bytes()).await,
            Come::Pieces { tell, .. } => drop(tell.send(plain(code, why))),
        }
    }
}

/// Says something and closes. Whoever is still sending would not hear it, if their bytes were not read.
async fn bye(c: &mut (impl AsyncRead + AsyncWrite + Unpin), s: &[u8]) {
    let _ = c.write_all(s).await;
    let _ = c.shutdown().await;
    let mut b = [0; 4096];
    let _ = timeout(Duration::from_secs(2), async { while c.read(&mut b).await.is_ok_and(|n| n > 0) {} }).await;
}

fn is_source(h: &http::request::Parts) -> bool {
    h.method.as_str() == "SOURCE" || h.method == Method::PUT || h.method == Method::POST && h.uri.path().len() > 1 && !h.uri.path().starts_with("/admin")
}

/// Reads from the connection what was only looked at.
async fn taken(mut c: TcpStream, n: usize) -> Option<TcpStream> {
    let mut b = vec![0; n];
    timeout(SHY, c.read_exact(&mut b)).await.ok()?.ok()?;
    Some(c)
}

fn given(c: TcpStream) -> Option<OwnedFd> {
    c.into_std().ok().map(OwnedFd::from)
}

/// Keeps a connection open a little longer than whoever got it.
fn again(c: &TcpStream) -> Option<OwnedFd> {
    use std::os::fd::AsFd;
    c.as_fd().try_clone_to_owned().ok()
}

fn pair() -> Option<(UnixStream, OwnedFd)> {
    let (a, b) = std::os::unix::net::UnixStream::pair().ok()?;
    a.set_nonblocking(true).ok()?;
    Some((UnixStream::from_std(a).ok()?, b.into()))
}

/// Everything from one to the other, until one of them leaves.
async fn join(mut a: impl AsyncRead + AsyncWrite + Unpin, mut b: UnixStream, first: &[u8]) {
    if b.write_all(first).await.is_ok() {
        let _ = tokio::io::copy_bidirectional_with_sizes(&mut a, &mut b, 4096, 16 << 10).await;
    }
}

/// An answer written by hand, for whoever does not speak HTTP well.
async fn raw(r: Response) -> Vec<u8> {
    let (h, b) = r.into_parts();
    let b = b.collect().await.map(|b| b.to_bytes()).unwrap_or_default();
    let mut s = format!("HTTP/1.0 {} {}\r\nContent-Length: {}\r\n", h.status.as_u16(), h.status.canonical_reason().unwrap_or_default(), b.len()).into_bytes();
    for (k, v) in &h.headers {
        s.extend_from_slice(k.as_str().as_bytes());
        s.extend_from_slice(b": ");
        s.extend_from_slice(v.as_bytes());
        s.extend_from_slice(b"\r\n");
    }
    s.extend_from_slice(b"\r\n");
    s.extend_from_slice(&b);
    s
}

/// The same as `query`, also for the programs that write the letters of Western Europe with a byte each.
fn raw_query(all: &str, name: &str) -> String {
    let find = |p: &str| {
        let (k, v) = p.split_once('=').unwrap_or((p, ""));
        (k == name).then(|| radio::old_text(&percent_encoding::percent_decode_str(&v.replace('+', " ")).collect::<Vec<u8>>()))
    };
    all.split('&').find_map(find).unwrap_or_default()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn requests_as_programs_write_them() {
        let h = request_of(b"SOURCE /radio ICE/1.0\r\nAuthorization: Basic ZGo6cGFzczp3b3Jk\r\ncontent-type:audio/mpeg\r\nice-name: \xe8\r\nbroken\r\n\r\n").unwrap();
        assert!(is_source(&h));
        assert_eq!((h.method.as_str(), h.uri.path(), h.version), ("SOURCE", "/radio", Version::HTTP_10));
        assert_eq!(basic(&h.headers).unwrap(), ("dj".into(), "pass:word".into()));
        assert_eq!(h.headers[CONTENT_TYPE], "audio/mpeg");
        let h = request_of(b"SOURCE radio HTTP/1.0\n\n").unwrap();
        assert_eq!(h.uri.path(), "/radio");
        assert!(request_of(b"\r\n").is_none());
    }

    #[test]
    fn beginnings() {
        for (b, want) in [("GET /li", true), ("GET /listen/x", true), ("GET /api/x", false), ("POST /listen", false), ("G", true)] {
            assert_eq!(wants(b.as_bytes()), want, "{b}");
        }
        assert_eq!(end_of_head(b"a\r\nb\r\n\r\nrest"), Some(8));
        assert_eq!(end_of_head(b"a\n\nrest"), Some(3));
        assert_eq!(end_of_head(b"a\r\nb\r\n"), None);
    }

    #[test]
    fn titles_with_old_letters() {
        let q = "mode=updinfo&song=Caf%E9+del+Mar&pass=r%3Adj%3Ax";
        assert_eq!(raw_query(q, "song"), "Café del Mar");
        assert_eq!(split_password(&raw_query(q, "pass")), Some(("r", "dj:x")));
        assert_eq!(split_password("only"), None);
        assert_eq!(split_password("a:b"), None);
    }
}
