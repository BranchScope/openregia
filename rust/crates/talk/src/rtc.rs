//! Talks with browsers and programs through WebRTC. Everything goes through one port, the one of the DJs: UDP when the network lets it
//! through, TCP otherwise. It never looks for others: it is always the other side that calls.

use std::collections::HashMap;
use std::net::{IpAddr, Ipv4Addr, SocketAddr};
use std::sync::{Arc, Mutex, OnceLock};
use std::time::{Duration, Instant};
use str0m::change::SdpOffer;
use str0m::format::{Codec, FormatParams};
use str0m::media::Frequency;
use str0m::net::{Protocol, Receive, TcpType};
use str0m::{Candidate, Event, Input, Output, Rtc, RtcConfig};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::{TcpStream, UdpSocket, lookup_host};
use tokio::sync::mpsc;
use tokio::time::{sleep_until, timeout};

/// How long an address is trusted.
const KNOWN: Duration = Duration::from_secs(600);
/// Who has not connected after this long never will.
const LATE: Duration = Duration::from_secs(20);
/// Who has said nothing for this long is gone: even who only listens sends something every few seconds.
const QUIET: Duration = Duration::from_secs(30);

pub struct Server {
    udp: Arc<UdpSocket>,
    /// The one seen from outside.
    port: u16,
    /// An address written by who installed it.
    own: String,
    names: Mutex<HashMap<String, (Vec<Ipv4Addr>, Instant)>>,
    doors: Arc<Doors>,
}

/// Receives what is not for WebRTC.
type Stranger = Box<dyn Fn(&[u8], SocketAddr) + Send + Sync>;

/// Which session what arrives is for: the first letter says a name, the others are recognized by where they come from.
#[derive(Default)]
struct Doors {
    names: Mutex<HashMap<String, Line>>,
    from: Mutex<HashMap<(bool, SocketAddr), (String, Line)>>,
    others: OnceLock<Stranger>,
}

impl Doors {
    fn find(&self, tcp: bool, from: SocketAddr, b: &[u8]) -> Option<Line> {
        if let Some(name) = asked(b) {
            let to = self.names.lock().unwrap().get(name).cloned()?;
            self.from.lock().unwrap().insert((tcp, from), (name.into(), to.clone()));
            return Some(to);
        }
        self.from.lock().unwrap().get(&(tcp, from)).map(|(_, l)| l.clone())
    }

    fn close(&self, name: &str) {
        self.names.lock().unwrap().remove(name);
        self.from.lock().unwrap().retain(|_, (n, _)| n != name);
    }
}

/// The name that a STUN request asks for: the part of the username before the colon.
fn asked(b: &[u8]) -> Option<&str> {
    if b.len() < 20 || b[0] > 1 || b[4..8] != [0x21, 0x12, 0xa4, 0x42] {
        return None;
    }
    let mut at = 20;
    while let Some(h) = b.get(at..at + 4) {
        let n = u16::from_be_bytes([h[2], h[3]]) as usize;
        let v = b.get(at + 4..at + 4 + n)?;
        if h[..2] == [0, 6] {
            return std::str::from_utf8(v).ok()?.split(':').next();
        }
        at += 4 + n.next_multiple_of(4);
    }
    None
}

/// An address as this kind of socket wants it.
fn written(to: SocketAddr, v6: bool) -> SocketAddr {
    match to {
        SocketAddr::V4(a) if v6 => SocketAddr::new(a.ip().to_ipv6_mapped().into(), a.port()),
        a => a,
    }
}

/// What a session does with what happens in its connection.
pub(crate) trait Work: Send + 'static {
    fn event(&mut self, rtc: &mut Rtc, e: Event);
    /// The connection is over. Always the last call.
    fn over(&mut self);
}

/// What a program may send.
pub(crate) fn program() -> RtcConfig {
    let mut c = Rtc::builder().clear_codecs();
    let forms = c.codec_config();
    forms.add_config(111.into(), None, Codec::Opus, Frequency::FORTY_EIGHT_KHZ, Some(2), studio());
    for (i, level) in [0x42e01f, 0x42001f, 0x4d001f, 0x64001f, 0x640c1f].into_iter().enumerate() {
        forms.add_h264((102 + 2 * i as u8).into(), Some((103 + 2 * i as u8).into()), true, level);
    }
    c
}

/// What those who talk with others may send. RTP packets are passed on as they are.
pub(crate) fn room() -> RtcConfig {
    let mut c = Rtc::builder().clear_codecs().set_rtp_mode(true);
    let forms = c.codec_config();
    forms.add_config(111.into(), None, Codec::Opus, Frequency::FORTY_EIGHT_KHZ, Some(2), studio());
    forms.enable_pcmu(true, false);
    forms.enable_pcma(true, false);
    forms.add_config(96.into(), Some(97.into()), Codec::Vp8, Frequency::NINETY_KHZ, None, FormatParams::default());
    forms.add_h264(102.into(), Some(103.into()), true, 0x42e01f);
    c
}

fn studio() -> FormatParams {
    FormatParams { min_p_time: Some(10), use_inband_fec: Some(true), stereo: Some(true), sprop_stereo: Some(true), ..Default::default() }
}

type Deed = Box<dyn FnOnce(&mut Rtc, &mut dyn std::any::Any) + Send>;

enum In {
    Packet {
        tcp: bool,
        from: SocketAddr,
        body: Vec<u8>,
    },
    /// Where to write for who came by TCP.
    Wire(SocketAddr, mpsc::Sender<Vec<u8>>),
    Do(Deed),
    End,
}

/// The way to a session.
#[derive(Clone)]
pub(crate) struct Line(mpsc::Sender<In>);

impl Line {
    /// Does something in the session, if it is still there and keeps up.
    pub fn go<W: Work>(&self, f: impl FnOnce(&mut Rtc, &mut W) + Send + 'static) {
        let _ = self.0.try_send(In::Do(Box::new(move |rtc, w| {
            if let Some(w) = w.downcast_mut() {
                f(rtc, w);
            }
        })));
    }

    pub fn end(&self) {
        let (tx, end) = (self.0.clone(), In::End);
        if let Err(mpsc::error::TrySendError::Full(end)) = tx.try_send(end) {
            tokio::spawn(async move { tx.send(end).await });
        }
    }
}

impl Server {
    /// Uses a port that is already open. The TCP connections arrive with `call`.
    pub fn new(udp: UdpSocket, port: u16, own: &str) -> Arc<Server> {
        let s = Arc::new(Server { udp: Arc::new(udp), port, own: own.into(), names: Mutex::default(), doors: Arc::default() });
        let (udp, doors) = (s.udp.clone(), Arc::downgrade(&s.doors));
        tokio::spawn(async move {
            let mut b = vec![0; 2048];
            loop {
                let r = udp.recv_from(&mut b).await;
                let Some(doors) = doors.upgrade() else { return };
                let Ok((n, from)) = r else { continue };
                let from = SocketAddr::new(from.ip().to_canonical(), from.port());
                // Everybody's packets come through here.
                base::guard::keep("packets", || {
                    if let Some(l) = doors.find(false, from, &b[..n]) {
                        let _ = l.0.try_send(In::Packet { tcp: false, from, body: b[..n].to_vec() });
                    } else if let Some(f) = doors.others.get() {
                        f(&b[..n], from);
                    }
                });
            }
        });
        s
    }

    /// Hands over the packets that belong to no session: the same port is used by SRT too.
    pub fn strangers(&self, f: impl Fn(&[u8], SocketAddr) + Send + Sync + 'static) {
        let _ = self.doors.others.set(Box::new(f));
    }

    /// Sends packets from this port.
    pub fn sender(&self) -> impl Fn(&[u8], SocketAddr) + Send + Sync + 'static {
        let (udp, v6) = (self.udp.clone(), self.udp.local_addr().is_ok_and(|a| a.is_ipv6()));
        move |b, to| {
            let _ = udp.try_send_to(b, written(to, v6));
        }
    }

    /// Somebody who comes by TCP: every packet has its length in front (RFC 4571).
    pub async fn call(&self, mut c: TcpStream, from: SocketAddr) {
        let _ = c.set_nodelay(true);
        let from = SocketAddr::new(from.ip().to_canonical(), from.port());
        let (mut r, mut w) = c.split();
        let (tx, mut rx) = mpsc::channel::<Vec<u8>>(512);
        let doors = self.doors.clone();
        let read = async {
            let mut met = false;
            loop {
                let wait = if met { Duration::from_secs(60) } else { Duration::from_secs(10) };
                let next = async {
                    let mut b = vec![0; r.read_u16().await? as usize];
                    r.read_exact(&mut b).await?;
                    std::io::Result::Ok(b)
                };
                let Ok(Ok(body)) = timeout(wait, next).await else { return };
                let Some(l) = doors.find(true, from, &body) else { if met { continue } else { return } };
                if !met {
                    met = true;
                    let _ = l.0.send(In::Wire(from, tx.clone())).await;
                }
                let _ = l.0.send(In::Packet { tcp: true, from, body }).await;
            }
        };
        let write = async {
            while let Some(b) = rx.recv().await {
                if w.write_all(&b).await.is_err() {
                    return;
                }
            }
        };
        tokio::select! {
            _ = read => {}
            _ = write => {}
        }
        self.doors.from.lock().unwrap().remove(&(true, from));
    }

    /// Answers to an offer. `at` are the addresses of this server, as the other side can see them.
    pub(crate) fn open<W: Work>(&self, set: RtcConfig, offer: &str, at: &[Ipv4Addr], mut work: W) -> Result<(String, Line), String> {
        let mut rtc = set.set_ice_lite(true).build(Instant::now());
        let place = SocketAddr::new(at.first().copied().unwrap_or(Ipv4Addr::LOCALHOST).into(), self.port);
        let host = Candidate::host(place, Protocol::Udp).map_err(|e| e.to_string())?;
        rtc.add_local_candidate(host);
        let host = Candidate::builder().tcp().host(place).tcptype(TcpType::Passive).build().map_err(|e| e.to_string())?;
        rtc.add_local_candidate(host);
        let offer = SdpOffer::from_sdp_string(offer).map_err(|e| e.to_string())?;
        let answer = rtc.sdp_api().accept_offer(offer).map_err(|e| e.to_string())?.to_sdp_string();
        let name = rtc.direct_api().local_ice_credentials().ufrag;
        let (tx, rx) = mpsc::channel(1024);
        let line = Line(tx);
        self.doors.names.lock().unwrap().insert(name.clone(), line.clone());
        let (udp, doors) = (self.udp.clone(), self.doors.clone());
        tokio::spawn(async move {
            run(rtc, rx, udp, place, &mut work).await;
            doors.close(&name);
            work.over();
        });
        Ok((addressed(&answer, at, self.port), line))
    }

    /// The addresses of this server: that of the page the other side is on, that seen by a STUN server, and the one written by who
    /// installed it.
    pub async fn places(&self, host: &str, stun: &str) -> Vec<Ipv4Addr> {
        let mut out: Vec<Ipv4Addr> = vec![];
        let mut add = |l: Vec<Ipv4Addr>| {
            l.into_iter().for_each(|a| {
                if !out.contains(&a) {
                    out.push(a)
                }
            })
        };
        if !self.own.is_empty() {
            add(self.look(&self.own, resolve(&self.own)).await);
        }
        let host = match host.rsplit_once(':') {
            Some((h, p)) if p.parse::<u16>().is_ok() && (!h.contains(':') || h.ends_with(']')) => h,
            _ => host,
        };
        match host.trim_matches(['[', ']']).parse::<IpAddr>() {
            Ok(IpAddr::V4(a)) => add(vec![a]),
            Ok(IpAddr::V6(a)) => add(a.to_ipv4_mapped().into_iter().collect()),
            Err(_) if host == "localhost" || host.ends_with(".localhost") => add(vec![Ipv4Addr::LOCALHOST]),
            Err(_) if !host.is_empty() => add(self.look(host, resolve(host)).await),
            Err(_) => {}
        }
        if !stun.is_empty() {
            add(self.look(&format!("stun {stun}"), seen(stun)).await);
        }
        out
    }

    async fn look(&self, name: &str, find: impl Future<Output = Option<Vec<Ipv4Addr>>>) -> Vec<Ipv4Addr> {
        if let Some((l, at)) = self.names.lock().unwrap().get(name)
            && at.elapsed() < KNOWN
        {
            return l.clone();
        }
        let l = timeout(Duration::from_secs(2), find).await.ok().flatten().unwrap_or_default();
        let mut names = self.names.lock().unwrap();
        if names.len() > 200 {
            names.clear();
        }
        names.insert(name.into(), (l.clone(), Instant::now()));
        l
    }
}

async fn resolve(name: &str) -> Option<Vec<Ipv4Addr>> {
    let l = lookup_host((name, 0)).await.ok()?;
    let v4 = l.filter_map(|a| if let IpAddr::V4(a) = a.ip().to_canonical() { Some(a) } else { None });
    let mut out: Vec<Ipv4Addr> = v4.collect();
    out.dedup();
    out.truncate(4);
    Some(out)
}

/// Asks a STUN server which address this one has from outside.
async fn seen(server: &str) -> Option<Vec<Ipv4Addr>> {
    let server = server.strip_prefix("stun:").unwrap_or(server);
    let server = if server.contains(':') { server.to_string() } else { format!("{server}:3478") };
    let to = lookup_host(server).await.ok()?.find(|a| a.is_ipv4())?;
    let s = UdpSocket::bind("0.0.0.0:0").await.ok()?;
    s.connect(to).await.ok()?;
    let mut ask = vec![0, 1, 0, 0, 0x21, 0x12, 0xa4, 0x42];
    ask.extend(rand::random::<[u8; 12]>());
    let mut b = [0; 1500];
    for _ in 0..3 {
        s.send(&ask).await.ok()?;
        if let Ok(Ok(n)) = timeout(Duration::from_millis(600), s.recv(&mut b)).await
            && let Some(a) = mapped(&b[..n], &ask[8..])
        {
            return Some(vec![a]);
        }
    }
    None
}

/// The address in a STUN answer.
fn mapped(b: &[u8], id: &[u8]) -> Option<Ipv4Addr> {
    if b.get(..2)? != [1, 1] || b.get(8..20)? != id {
        return None;
    }
    let mut at = 20;
    loop {
        let h = b.get(at..at + 4)?;
        let n = u16::from_be_bytes([h[2], h[3]]) as usize;
        let v = b.get(at + 4..at + 4 + n)?;
        if h[..2] == [0, 0x20] && n == 8 && v[1] == 1 {
            return Some(Ipv4Addr::new(v[4] ^ 0x21, v[5] ^ 0x12, v[6] ^ 0xa4, v[7] ^ 0x42));
        }
        at += 4 + n.next_multiple_of(4);
    }
}

/// Writes in the answer the addresses that work from outside, in place of those of this computer.
fn addressed(sdp: &str, at: &[Ipv4Addr], port: u16) -> String {
    let mut own = vec![];
    for (i, ip) in at.iter().enumerate() {
        let n = i + 1;
        own.push(format!("a=candidate:{n} 1 udp {} {ip} {port} typ host", 2130706431 - i));
        own.push(format!("a=candidate:{n}0 1 tcp {} {ip} {port} typ host tcptype passive", 1671430143 - i));
    }
    own.push("a=end-of-candidates".into());
    let (mut out, mut media) = (vec![], 0);
    for l in sdp.lines().filter(|l| !l.starts_with("a=candidate:") && *l != "a=end-of-candidates") {
        if l.starts_with("m=") {
            media += 1;
            if media == 2 {
                out.append(&mut own);
            }
        }
        out.push(l.to_string());
    }
    if media > 0 {
        out.append(&mut own);
    }
    out.join("\r\n") + "\r\n"
}

async fn run(mut rtc: Rtc, mut rx: mpsc::Receiver<In>, udp: Arc<UdpSocket>, place: SocketAddr, work: &mut (impl Work + std::any::Any)) {
    let mut wires: HashMap<SocketAddr, mpsc::Sender<Vec<u8>>> = HashMap::new();
    let (v6, begun, mut met) = (udp.local_addr().is_ok_and(|a| a.is_ipv6()), Instant::now(), false);
    let mut heard = begun;
    loop {
        let until = loop {
            match rtc.poll_output() {
                Err(_) => return,
                Ok(Output::Timeout(t)) => break t,
                Ok(Output::Transmit(t)) => match t.proto {
                    Protocol::Udp => {
                        let _ = udp.try_send_to(&t.contents, written(t.destination, v6));
                    }
                    _ => {
                        if let Some(w) = wires.get(&t.destination) {
                            let mut b = (t.contents.len() as u16).to_be_bytes().to_vec();
                            b.extend_from_slice(&t.contents);
                            let _ = w.try_send(b);
                        }
                    }
                },
                Ok(Output::Event(e)) => {
                    met |= matches!(e, Event::Connected);
                    work.event(&mut rtc, e);
                }
            }
        };
        if !rtc.is_alive() || !met && begun.elapsed() > LATE || heard.elapsed() > QUIET {
            return;
        }
        let i = tokio::select! {
            i = rx.recv() => i,
            _ = sleep_until(until.into()) => {
                if rtc.handle_input(Input::Timeout(Instant::now())).is_err() {
                    return;
                }
                continue;
            }
        };
        match i {
            None | Some(In::End) => return,
            Some(In::Wire(from, w)) => drop(wires.insert(from, w)),
            Some(In::Do(f)) => f(&mut rtc, work),
            Some(In::Packet { tcp, from, body }) => {
                heard = Instant::now();
                let proto = if tcp { Protocol::Tcp } else { Protocol::Udp };
                let Ok(contents) = body.as_slice().try_into() else { continue };
                if rtc.handle_input(Input::Receive(Instant::now(), Receive { proto, source: from, destination: place, contents })).is_err() {
                    return;
                }
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn nothing_that_arrives_breaks_it() {
        let ask = b"\0\x01\0\x0c\x21\x12\xa4\x42abcdefghijkl\0\x06\0\x07abc:def\0";
        let told = b"\x01\x01\0\x0c\x21\x12\xa4\x42abcdefghijkl\0\x20\0\x08\0\x01\x11\x22\x33\x44\x55\x66";
        noise::spoil(&[ask, told], 50_000, |b| _ = (asked(b), mapped(b, b"abcdefghijkl")));
    }

    #[test]
    fn the_answer_has_the_right_addresses() {
        let sdp = "v=0\r\ns=-\r\nm=audio 9 X\r\na=candidate:1 1 udp 1 10.0.0.1 5 typ host\r\na=mid:0\r\na=end-of-candidates\r\nm=video 9 X\r\na=mid:1\r\n";
        let out = addressed(sdp, &["1.2.3.4".parse().unwrap(), "5.6.7.8".parse().unwrap()], 8005);
        let l: Vec<&str> = out.lines().collect();
        assert_eq!(l[2..5], ["m=audio 9 X", "a=mid:0", "a=candidate:1 1 udp 2130706431 1.2.3.4 8005 typ host"]);
        assert_eq!(l[7], "a=candidate:20 1 tcp 1671430142 5.6.7.8 8005 typ host tcptype passive");
        assert_eq!(l[8..], ["a=end-of-candidates", "m=video 9 X", "a=mid:1"]);
    }

    #[test]
    fn stun() {
        let mut b = vec![0, 1, 0, 0, 0x21, 0x12, 0xa4, 0x42];
        b.extend([7; 12]);
        b.extend([0x80, 0x22, 0, 3, 1, 2, 3, 0]);
        b.extend([0, 6, 0, 7]);
        b.extend(b"abcd:xy\0");
        assert_eq!((asked(&b), asked(&b[..30]), asked(&[0x80; 40])), (Some("abcd"), None, None));
        let mut a = vec![1, 1, 0, 12, 0x21, 0x12, 0xa4, 0x42];
        a.extend([7; 12]);
        a.extend([0, 0x20, 0, 8, 0, 1, 0, 0, 0x21 ^ 9, 0x12 ^ 8, 0xa4 ^ 7, 0x42 ^ 6]);
        assert_eq!((mapped(&a, &[7; 12]), mapped(&a, &[8; 12]), mapped(&a[..25], &[7; 12])), (Some(Ipv4Addr::new(9, 8, 7, 6)), None, None));
    }
}
