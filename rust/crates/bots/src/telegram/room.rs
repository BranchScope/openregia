//! The way into a group call: WebRTC with the server that hands the sound and the picture to everybody in there. It always begins from here,
//! so nothing has to be opened in the firewall.

use super::reel::{CLOCK, Piece, What};
use crate::account::Problem;
use serde_json::{Value, json};
use std::collections::VecDeque;
use std::net::{IpAddr, SocketAddr};
use std::time::{Duration, Instant};
use str0m::channel::ChannelConfig;
use str0m::config::{DtlsCert, Fingerprint};
use str0m::format::{Codec, FormatParams};
use str0m::media::{Frequency, MediaKind};
use str0m::net::{Protocol, Receive};
use str0m::rtp::{Extension, ExtensionValues, RtpWrite};
use str0m::{Candidate, Event, IceConnectionState, IceCreds, Input, Output, Rtc, RtcConfig};
use tokio::net::UdpSocket;
use tokio::sync::mpsc::Receiver;
use tokio::time::sleep_until;

/// Who has not connected after this long never will.
const LATE: Duration = Duration::from_secs(20);
/// Waited for when nothing was left to send.
const RESERVE: Duration = Duration::from_secs(1);
/// Pieces taken in advance.
const AHEAD: usize = 400;
/// The most in a packet.
const MOST: usize = 1150;
/// Packets of a picture that leave together, every thousandth of a second: a complete one is heavy, and what comes after it must not wait.
const TOGETHER: usize = 5;
const OPUS: u8 = 111;
const MARKS: [(u8, Extension, &str); 3] = [
    (1, Extension::AudioLevel, "urn:ietf:params:rtp-hdrext:ssrc-audio-level"),
    (2, Extension::AbsoluteSendTime, "http://www.webrtc.org/experiments/rtp-hdrext/abs-send-time"),
    (3, Extension::TransportSequenceNumber, "http://www.ietf.org/id/draft-holmer-rmcat-transport-wide-cc-extensions-01"),
];

/// Who we are for the server of the calls.
pub struct Keys {
    cert: DtlsCert,
    ice: IceCreds,
    print: Fingerprint,
    pub sound: u32,
    /// The second one is for what has to be sent again.
    picture: Option<[u32; 2]>,
}

impl Keys {
    pub fn new(video: bool) -> Result<Self, Problem> {
        let cert = str0m::crypto::from_feature_flags().dtls_provider.generate_certificate().ok_or("no certificate")?;
        let ice = IceCreds::new();
        let print = RtcConfig::new().set_dtls_cert(cert.clone()).build(Instant::now()).direct_api().local_dtls_fingerprint().clone();
        let sound = rand::random_range(1..0x7fff_fff0);
        Ok(Self { cert, ice, print, sound, picture: video.then_some([sound + 1, sound + 2]) })
    }

    /// What is asked to come in. Telegram wants the numbers with their sign.
    pub fn asks(&self) -> Value {
        let print: Vec<String> = self.print.bytes.iter().map(|b| format!("{b:02X}")).collect();
        let groups: Vec<Value> = self.picture.iter().map(|p| json!({"semantics": "FID", "sources": p.map(|s| s as i32)})).collect();
        json!({
            "ufrag": self.ice.ufrag,
            "pwd": self.ice.pass,
            "fingerprints": [{"hash": self.print.hash_func, "setup": "passive", "fingerprint": print.join(":")}],
            "ssrc": self.sound as i32,
            "ssrc-groups": groups,
        })
    }
}

pub struct Room {
    rtc: Rtc,
    udp: UdpSocket,
    at: SocketAddr,
    keys: Keys,
    forms: [u8; 2],
    begun: Instant,
    connected: bool,
    pace: Pace,
    sounds: VecDeque<(Instant, Vec<u8>)>,
    pictures: VecDeque<(Instant, Vec<Vec<u8>>)>,
    packets: VecDeque<RtpWrite>,
    burst: Instant,
    sent: [u64; 2],
}

/// When each piece has to leave.
struct Pace {
    turn: u32,
    zero: Instant,
    first: i64,
    last: Instant,
}

fn later(t: Instant, ticks: i64) -> Instant {
    let d = Duration::from_nanos(ticks.unsigned_abs() * 100_000 / 9);
    if ticks < 0 { t.checked_sub(d).unwrap_or(t) } else { t + d }
}

impl Pace {
    fn due(&mut self, now: Instant, p: &Piece) -> Instant {
        if self.turn != p.turn {
            (self.turn, self.first, self.zero) = (p.turn, p.at, now.max(self.last) + Duration::from_millis(50));
        }
        let mut due = later(self.zero, p.at - self.first);
        if due < now {
            self.zero += now - due + RESERVE; // it arrived too late: a pause, instead of many small ones
            due = now + RESERVE;
        }
        self.last = self.last.max(due);
        due
    }
}

fn text(v: &Value) -> String {
    v.as_str().map_or_else(|| v.to_string(), Into::into)
}

fn list(v: &Value) -> &[Value] {
    v.as_array().map_or(&[], |l| l)
}

fn number<N: std::str::FromStr>(v: &Value) -> Option<N> {
    text(v).parse().ok()
}

impl Room {
    /// Begins to go in, with what the server answered.
    pub async fn open(keys: Keys, answer: &Value) -> Result<Self, Problem> {
        let way = &answer["transport"];
        if way.is_null() {
            return Err("this live comes from another program".into());
        }
        let form = |what: &str, name: &str| {
            let all = list(&answer[what]["payload-types"]);
            let one = all.iter().filter(|f| text(&f["name"]).eq_ignore_ascii_case(name));
            let id = |f: &Value| number::<u8>(&f["id"]);
            let best = one.clone().find(|f| number(&f["parameters"]["packetization-mode"]) == Some(1)).or(one.clone().next()).and_then(id)?;
            Some((best, all.iter().find(|f| f["name"] == "rtx" && number(&f["parameters"]["apt"]) == Some(best)).and_then(id)))
        };
        let sound = form("audio", "opus").map_or(OPUS, |f| f.0);
        let picture = form("video", "h264");
        let mut set =
            RtcConfig::new().clear_codecs().set_rtp_mode(true).clear_extension_map().set_dtls_cert(keys.cert.clone()).set_local_ice_credentials(keys.ice.clone());
        set.codec_config().add_config(sound.into(), None, Codec::Opus, Frequency::FORTY_EIGHT_KHZ, Some(2), FormatParams::default());
        if keys.picture.is_some() {
            let (pt, again) = picture.ok_or("this call takes no video of this kind")?;
            set.codec_config().add_h264(pt.into(), again.map(Into::into), true, 0x42e01f);
        }
        for (usual, mark, name) in MARKS {
            let all = ["audio", "video"].into_iter().flat_map(|w| list(&answer[w]["rtp-hdrexts"]));
            let said = all.clone().find(|e| e["uri"] == name).and_then(|e| number(&e["id"]));
            if let Some(id) = said.or_else(|| all.clone().next().is_none().then_some(usual)) {
                set = set.set_extension(id, mark);
            }
        }
        let mut rtc = set.build(Instant::now());

        // Where the server is, and which of our addresses leads there.
        let place = |c: &Value| (c["protocol"] == "udp").then(|| Some(SocketAddr::new(number::<IpAddr>(&c["ip"])?, number(&c["port"])?)))?;
        let mut places: Vec<SocketAddr> = list(&way["candidates"]).iter().filter_map(place).collect();
        if places.iter().any(SocketAddr::is_ipv4) {
            places.retain(SocketAddr::is_ipv4);
        }
        let first = places.first().ok_or("the call has no address")?;
        let any: SocketAddr = if first.is_ipv4() { ([0, 0, 0, 0], 0).into() } else { ([0u16; 8], 0).into() };
        let look = UdpSocket::bind(any).await?;
        look.connect(first).await?;
        let udp = UdpSocket::bind(SocketAddr::new(look.local_addr()?.ip(), 0)).await?;
        let at = udp.local_addr()?;
        rtc.add_local_candidate(Candidate::host(at, Protocol::Udp)?);
        for p in places {
            rtc.add_remote_candidate(Candidate::host(p, Protocol::Udp)?);
        }

        let print = list(&way["fingerprints"]).first().ok_or("the call does not say who it is")?;
        let mut api = rtc.direct_api();
        api.set_remote_ice_credentials(IceCreds { ufrag: text(&way["ufrag"]), pass: text(&way["pwd"]) });
        api.set_remote_fingerprint(format!("{} {}", text(&print["hash"]), text(&print["fingerprint"])).parse::<Fingerprint>()?);
        api.set_ice_controlling(true);
        api.start_dtls(false)?;
        api.start_sctp(true);
        api.create_data_channel(ChannelConfig { label: "data".into(), ..Default::default() });
        api.declare_media("0".into(), MediaKind::Audio);
        api.declare_stream_tx(keys.sound.into(), None, "0".into(), None);
        if let Some([one, again]) = keys.picture {
            api.declare_media("1".into(), MediaKind::Video);
            api.declare_stream_tx(one.into(), Some(again.into()), "1".into(), None);
        }
        let now = Instant::now();
        Ok(Self {
            rtc,
            udp,
            at,
            keys,
            forms: [sound, picture.map_or(0, |p| p.0)],
            begun: now,
            connected: false,
            pace: Pace { turn: 0, zero: now, first: 0, last: now },
            sounds: VecDeque::new(),
            pictures: VecDeque::new(),
            packets: VecDeque::new(),
            burst: now,
            sent: [0; 2],
        })
    }

    /// Hands over the pieces as they come. It ends when they do, or with the connection. `heard`: people can hear.
    pub async fn play(mut self, mut from: Receiver<Piece>, heard: impl FnOnce() + Send) -> Result<(), Problem> {
        let mut heard = Some(heard);
        let mut b = vec![0; 2048];
        loop {
            let wake = self.events()?;
            if self.connected {
                heard.take().into_iter().for_each(|f| f());
            } else if self.begun.elapsed() > LATE {
                return Err("the call does not answer".into());
            }
            let now = Instant::now();
            if self.connected && self.send(now) {
                self.rtc.handle_input(Input::Timeout(now))?;
                continue;
            }
            tokio::select! {
                r = self.udp.recv_from(&mut b) => {
                    let Ok((n, source)) = r else { continue };
                    let Ok(contents) = b[..n].try_into() else { continue };
                    self.rtc.handle_input(Input::Receive(Instant::now(), Receive { proto: Protocol::Udp, source, destination: self.at, contents }))?;
                }
                p = from.recv(), if self.connected && self.sounds.len() + self.pictures.len() < AHEAD => {
                    let Some(p) = p else { return Ok(()) };
                    let due = self.pace.due(Instant::now(), &p);
                    match p.what {
                        What::Sound(s) => self.sounds.push_back((due, s)),
                        What::Picture(p) => self.pictures.push_back((due, p)),
                    }
                }
                () = sleep_until(self.next().map_or(wake, |n| n.min(wake)).into()) => self.rtc.handle_input(Input::Timeout(Instant::now()))?,
            }
        }
    }

    /// Lets the connection do what it has to, until the moment that it says.
    fn events(&mut self) -> Result<Instant, Problem> {
        loop {
            match self.rtc.poll_output()? {
                Output::Timeout(t) => return Ok(t),
                Output::Transmit(t) => drop(self.udp.try_send_to(&t.contents, t.destination)),
                Output::Event(Event::Connected) => self.connected = true,
                Output::Event(Event::IceConnectionStateChange(IceConnectionState::Disconnected)) => return Err("the call was lost".into()),
                Output::Event(_) => {}
            }
        }
    }

    /// When there is something to send.
    fn next(&self) -> Option<Instant> {
        if !self.connected {
            return None;
        }
        let burst = (!self.packets.is_empty()).then_some(self.burst);
        [self.sounds.front().map(|s| s.0), self.pictures.front().map(|p| p.0), burst].into_iter().flatten().min()
    }

    fn send(&mut self, now: Instant) -> bool {
        let mut some = false;
        let when = |t: Instant, rate: u128| (t.duration_since(self.begun).as_nanos() * rate).div_ceil(1_000_000_000) as u32;
        while let Some((at, sound)) = self.sounds.pop_front_if(|s| s.0 <= now) {
            let marks = ExtensionValues { audio_level: Some(-20), voice_activity: Some(true), ..Default::default() };
            self.sent[0] += 1;
            let p = RtpWrite::new(self.forms[0].into(), self.sent[0].into(), when(at, 48_000), at, sound).marker(self.sent[0] == 1).ext_vals(marks);
            if let Some(s) = self.rtc.direct_api().stream_tx(&self.keys.sound.into()) {
                s.write_rtp(p);
            }
            some = true;
        }
        while let Some((at, picture)) = self.pictures.pop_front_if(|p| p.0 <= now) {
            let l = cut(&picture);
            let end = l.len() - 1;
            for (i, p) in l.into_iter().enumerate() {
                self.sent[1] += 1;
                let p = RtpWrite::new(self.forms[1].into(), self.sent[1].into(), when(at, CLOCK as u128), at, p);
                self.packets.push_back(p.marker(i == end).nackable(true));
            }
        }
        if let Some([one, _]) = self.keys.picture
            && self.burst <= now
            && !self.packets.is_empty()
        {
            let n = self.packets.len().min(TOGETHER);
            if let Some(s) = self.rtc.direct_api().stream_tx(&one.into()) {
                self.packets.drain(..n).for_each(|p| s.write_rtp(p));
            }
            self.burst = now + Duration::from_millis(1);
            some = true;
        }
        some
    }
}

/// Cuts a picture into packets (RFC 6184): the small parts travel together, the big ones in pieces.
fn cut(parts: &[Vec<u8>]) -> Vec<Vec<u8>> {
    let mut out = vec![];
    let mut small: Vec<&Vec<u8>> = vec![];
    fn leave(small: &mut Vec<&Vec<u8>>, out: &mut Vec<Vec<u8>>) {
        match small[..] {
            [] => {}
            [one] => out.push(one.clone()),
            _ => {
                let high = small.iter().map(|p| p[0] & 0x60).max().unwrap_or(0);
                let mut b = vec![high | 24];
                small.iter().for_each(|p| b.extend([&(p.len() as u16).to_be_bytes()[..], p].concat()));
                out.push(b);
            }
        }
        small.clear();
    }
    for p in parts {
        if 1 + small.iter().chain([&p]).map(|p| 2 + p.len()).sum::<usize>() > MOST {
            leave(&mut small, &mut out);
        }
        if p.len() <= MOST {
            small.push(p);
            continue;
        }
        leave(&mut small, &mut out);
        let pieces = p[1..].chunks(MOST - 2);
        let end = pieces.len() - 1;
        for (i, b) in pieces.enumerate() {
            let edge = if i == 0 { 0x80 } else { 0 } | if i == end { 0x40 } else { 0 };
            out.push([&[p[0] & 0xe0 | 28, edge | p[0] & 0x1f], b].concat());
        }
    }
    leave(&mut small, &mut out);
    out
}

#[cfg(test)]
pub(super) mod tests {
    use super::super::reel::tests::{FILM, ffmpeg};
    use super::*;
    use tokio::sync::mpsc;

    pub struct Heard {
        pub form: u8,
        pub source: u32,
        pub at: u32,
        pub mark: bool,
        pub body: Vec<u8>,
        pub when: Instant,
    }

    /// A make-believe server of the calls. It answers to who asks to come in, and gives back what it hears.
    pub async fn server(asks: &Value) -> (Value, mpsc::UnboundedReceiver<Heard>) {
        let udp = UdpSocket::bind("127.0.0.1:0").await.unwrap();
        let at = udp.local_addr().unwrap();
        let mut set = RtcConfig::new().clear_codecs().set_rtp_mode(true);
        set.codec_config().add_config(111.into(), None, Codec::Opus, Frequency::FORTY_EIGHT_KHZ, Some(2), FormatParams::default());
        set.codec_config().add_h264(104.into(), Some(105.into()), true, 0x42e01f);
        let mut rtc = set.build(Instant::now());
        rtc.add_local_candidate(Candidate::host(at, Protocol::Udp).unwrap());
        let print = &asks["fingerprints"][0];
        assert_eq!(print["setup"], "passive");
        let mut api = rtc.direct_api();
        api.set_remote_ice_credentials(IceCreds { ufrag: text(&asks["ufrag"]), pass: text(&asks["pwd"]) });
        api.set_remote_fingerprint(format!("{} {}", text(&print["hash"]), text(&print["fingerprint"])).parse().unwrap());
        api.set_ice_controlling(false);
        api.start_dtls(true).unwrap();
        api.start_sctp(false);
        api.declare_media("0".into(), MediaKind::Audio);
        api.declare_media("1".into(), MediaKind::Video);
        let source = |v: &Value| (v.as_i64().unwrap() as i32 as u32).into();
        api.expect_stream_rx(source(&asks["ssrc"]), None, "0".into(), None);
        if let Some(g) = asks["ssrc-groups"].get(0) {
            api.expect_stream_rx(source(&g["sources"][0]), Some(source(&g["sources"][1])), "1".into(), None);
        }
        let mine = api.local_ice_credentials();
        let print = api.local_dtls_fingerprint().to_string();
        let (hash, print) = print.split_once(' ').unwrap();
        let answer = json!({
            "transport": {
                "ufrag": mine.ufrag, "pwd": mine.pass, "fingerprints": [{"hash": hash, "setup": "active", "fingerprint": print}],
                "candidates": [{"generation": "0", "component": "1", "protocol": "udp", "port": at.port().to_string(), "ip": "127.0.0.1", "foundation": "1", "priority": "2130706431", "type": "host", "network": "0"}],
            },
            "audio": {"payload-types": [{"id": 111, "name": "opus", "clockrate": 48000, "channels": 2}], "rtp-hdrexts": [{"id": 1, "uri": MARKS[0].2}]},
            "video": {"payload-types": [
                {"id": 100, "name": "VP8", "clockrate": 90000},
                {"id": 104, "name": "H264", "clockrate": 90000, "parameters": {"packetization-mode": 1}},
                {"id": 105, "name": "rtx", "clockrate": 90000, "parameters": {"apt": "104"}},
            ]},
        });
        let (tell, heard) = mpsc::unbounded_channel();
        tokio::spawn(async move {
            let mut b = [0; 2048];
            loop {
                let wake = loop {
                    match rtc.poll_output().unwrap() {
                        Output::Timeout(t) => break t,
                        Output::Transmit(t) => drop(udp.try_send_to(&t.contents, t.destination)),
                        Output::Event(Event::RtpPacket(p)) => {
                            let h = &p.header;
                            let h = Heard { form: *h.payload_type, source: *h.ssrc, at: h.timestamp, mark: h.marker, body: p.payload.to_vec(), when: Instant::now() };
                            if tell.send(h).is_err() {
                                return;
                            }
                        }
                        Output::Event(_) => {}
                    }
                };
                let i = tokio::select! {
                    r = udp.recv_from(&mut b) => {
                        let (n, source) = r.unwrap();
                        Input::Receive(Instant::now(), Receive { proto: Protocol::Udp, source, destination: at, contents: b[..n].try_into().unwrap() })
                    }
                    () = sleep_until(wake.into()) => Input::Timeout(Instant::now()),
                };
                rtc.handle_input(i).unwrap();
            }
        });
        (answer, heard)
    }

    /// The parts of the pictures, put together again.
    fn joined(packets: &[&Heard]) -> Vec<Vec<u8>> {
        let mut out: Vec<Vec<u8>> = vec![];
        for p in packets {
            let b = &p.body[..];
            match b[0] & 0x1f {
                24 => {
                    let mut b = &b[1..];
                    while b.len() > 2 {
                        let n = u16::from_be_bytes([b[0], b[1]]) as usize;
                        out.push(b[2..2 + n].to_vec());
                        b = &b[2 + n..];
                    }
                }
                28 if b[1] & 0x80 != 0 => out.push([&[b[0] & 0xe0 | b[1] & 0x1f], &b[2..]].concat()),
                28 => out.last_mut().unwrap().extend(&b[2..]),
                _ => out.push(b.to_vec()),
            }
        }
        out
    }

    #[tokio::test]
    async fn a_film_in_a_call() {
        let keys = Keys::new(true).unwrap();
        let asks = keys.asks();
        let (answer, mut heard) = server(&asks).await;
        let room = Room::open(keys, &answer).await.unwrap();
        let (to, from) = mpsc::channel(64);
        let film = super::super::reel::tests::film(&ffmpeg(FILM));
        let sent: Vec<_> = film.iter().map(|(at, w)| (*at, if let What::Picture(p) = w { Some(p.clone()) } else { None })).collect();
        tokio::spawn(async move {
            for (at, what) in film {
                to.send(Piece { turn: 1, at, what }).await.unwrap();
            }
            tokio::time::sleep(Duration::from_millis(2600)).await; // what is left goes out
        });
        let (live, on) = tokio::sync::oneshot::channel();
        room.play(from, || live.send(()).unwrap()).await.unwrap();
        on.await.unwrap();
        let mut all = vec![];
        while let Ok(h) = heard.try_recv() {
            all.push(h);
        }
        let (sounds, pictures): (Vec<_>, Vec<_>) = all.iter().partition(|h| h.form == 111);
        assert!(sounds.len() >= 100 && sounds.iter().all(|s| s.source == asks["ssrc"].as_u64().unwrap() as u32 && s.body.len() >= 1270), "{}", sounds.len());
        assert!(sounds.windows(2).all(|s| s[1].at - s[0].at == 960), "no holes in the sound");
        assert!(pictures.iter().all(|p| p.form == 104 && p.body.len() <= MOST));
        assert_eq!(pictures.iter().filter(|p| p.mark).count(), 60);
        assert_eq!(joined(&pictures), sent.iter().filter_map(|p| p.1.clone()).flatten().collect::<Vec<_>>(), "as it was");
        // Each at its moment: the first picture is a heavy one and takes a little longer.
        let late = |l: &[&Heard], rate: f64| l.iter().map(|h| (h.when - l[0].when).as_secs_f64() - (h.at - l[0].at) as f64 / rate).fold(0.0, |a: f64, b| a.max(b.abs()));
        assert!(late(&sounds, 48_000.0) < 0.1 && late(&pictures, 90_000.0) < 0.15, "{} {}", late(&sounds, 48_000.0), late(&pictures, 90_000.0));
    }

    #[test]
    fn a_pause_when_it_comes_late() {
        let now = Instant::now();
        let mut p = Pace { turn: 0, zero: now, first: 0, last: now };
        let mut due = |ms: u64, turn: u32, at: i64| {
            let t = now + Duration::from_millis(ms);
            p.due(t, &Piece { turn, at: at * CLOCK / 1000, what: What::Sound(vec![]) }).duration_since(now).as_millis()
        };
        assert_eq!((due(0, 1, 500), due(10, 1, 520), due(1000, 1, 540)), (50, 70, 2000), "one second aside");
        assert_eq!((due(1000, 1, 560), due(1500, 2, 0)), (2020, 2070), "another turn goes after the one before");
    }
}
