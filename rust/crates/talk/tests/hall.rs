//! Four people in a hall, one of them on the phone, one through TCP, each with their own voice.

use std::collections::HashMap;
use std::net::{Ipv4Addr, SocketAddr};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};
use str0m::format::{Codec, FormatParams};
use str0m::media::{Direction, Frequency, MediaKind, Mid};
use str0m::net::{Protocol, Receive, TcpType};
use str0m::rtp::RtpWrite;
use str0m::{Candidate, Event as Heard, Input, Output, Rtc};
use talk::hall::{Event, Hall, Layout, Role, Seat};
use talk::law;
use talk::rtc::Server;
use talk::rtp::Packet;
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::{TcpListener, TcpStream, UdpSocket};
use tokio::sync::oneshot;
use tokio::task::JoinHandle;

const HOME: [Ipv4Addr; 1] = [Ipv4Addr::LOCALHOST];

/// One of the browsers.
struct Client {
    id: String,
    seat: Seat,
    role: Role,
    voice: u8,
    tcp: Option<SocketAddr>,
    seen: Arc<Mutex<Seen>>,
    stop: Option<oneshot::Sender<()>>,
    task: Option<JoinHandle<()>>,
    places: Vec<Mid>,
}

#[derive(Default)]
struct Seen {
    slots: Vec<String>,
    heard: HashMap<Mid, Vec<u8>>,
    last: HashMap<Mid, u16>,
    jumps: usize,
}

impl Client {
    async fn join(h: &Arc<Hall>, id: &str, role: Role, voice: u8, tcp: Option<SocketAddr>) -> Client {
        let seen = Arc::new(Mutex::new(Seen::default()));
        let to = seen.clone();
        let seat = h.sit(id, &format!("Name of {id}"), role, move |e: Event| {
            if let Some(s) = e.slots {
                to.lock().unwrap().slots = s;
            }
        });
        let mut c = Client { id: id.into(), seat, role, voice, tcp, seen, stop: None, task: None, places: vec![] };
        c.connect().await;
        c
    }

    async fn drop_line(&mut self) {
        drop(self.stop.take());
        if let Some(t) = self.task.take() {
            t.await.unwrap();
        }
    }

    async fn leave(mut self) {
        self.drop_line().await;
        self.seat.leave();
    }

    async fn connect(&mut self) {
        let mut set = Rtc::builder().clear_codecs().set_rtp_mode(true);
        set.codec_config().add_config(
            111.into(),
            None,
            Codec::Opus,
            Frequency::FORTY_EIGHT_KHZ,
            Some(2),
            FormatParams { use_inband_fec: Some(true), ..Default::default() },
        );
        set.codec_config().enable_pcmu(true, false);
        let mut rtc = set.build(Instant::now());
        let udp = UdpSocket::bind("127.0.0.1:0").await.unwrap();
        let mut tcp = None;
        let at = match self.tcp {
            Some(to) => {
                let c = TcpStream::connect(to).await.unwrap();
                let at = c.local_addr().unwrap();
                rtc.add_local_candidate(Candidate::builder().tcp().host(at).tcptype(TcpType::Active).build().unwrap());
                tcp = Some(c.into_split());
                at
            }
            None => {
                let at = udp.local_addr().unwrap();
                rtc.add_local_candidate(Candidate::host(at, Protocol::Udp).unwrap());
                at
            }
        };
        let mut api = rtc.sdp_api();
        let mut add = |d| api.add_media(MediaKind::Audio, d, None, None, None);
        let sound = add(Direction::SendOnly);
        let extra = if self.role == Role::Desk { vec![add(Direction::SendOnly), add(Direction::SendOnly)] } else { vec![] };
        self.places = (0..4).map(|_| add(Direction::RecvOnly)).collect();
        let (offer, pending) = api.apply().unwrap();
        let mut l = Layout { sound: sound.to_string(), voices: self.places[..3].iter().map(|m| m.to_string()).collect(), ..Default::default() };
        l.phones = vec![self.places[3].to_string()];
        if let [mic, call] = extra[..] {
            (l.mic, l.calls) = (mic.to_string(), vec![call.to_string()]);
        }
        let answer = self.seat.connect(&offer.to_sdp_string(), &l, &HOME).unwrap();
        let rate = if self.role == Role::Desk { "maxaveragebitrate=256000" } else { "maxaveragebitrate=128000" };
        assert!(answer.contains(rate) && answer.contains("a=ice-lite") && answer.contains("a=setup:passive"), "{answer}");
        // This library would call the place for UDP even from TCP, or the other way round.
        let answer: String = answer.lines().filter(|l| !l.starts_with("a=candidate") || l.contains(" tcp ") == tcp.is_some()).map(|l| format!("{l}\r\n")).collect();
        rtc.sdp_api().accept_answer(pending, str0m::change::SdpAnswer::from_sdp_string(&answer).unwrap()).unwrap();

        let (stop, mut stopped) = oneshot::channel::<()>();
        let (seen, voice) = (self.seen.clone(), self.voice);
        let sends: Vec<(Mid, Codec, Vec<u8>, u32)> = [(sound, Codec::Opus, opus(voice), 960)]
            .into_iter()
            .chain(extra.first().map(|m| (*m, Codec::Opus, opus(voice + 100), 960)))
            .chain(extra.get(1).map(|m| (*m, Codec::PCMU, vec![0x55; 160], 160)))
            .collect();
        self.stop = Some(stop);
        self.task = Some(tokio::spawn(async move {
            let (mut n, mut tick) = (0u32, tokio::time::interval(Duration::from_millis(20)));
            let (mut b, mut held) = (vec![0; 2000], Vec::<u8>::new());
            loop {
                let until = loop {
                    match rtc.poll_output().unwrap() {
                        Output::Timeout(t) => break t,
                        Output::Transmit(t) => match &mut tcp {
                            Some((_, w)) => {
                                let mut b = (t.contents.len() as u16).to_be_bytes().to_vec();
                                b.extend_from_slice(&t.contents);
                                let _ = w.write_all(&b).await;
                            }
                            None => _ = udp.send_to(&t.contents, t.destination).await,
                        },
                        Output::Event(Heard::RtpPacket(p)) => {
                            let mid = rtc.direct_api().stream_rx(&p.header.ssrc).unwrap().mid();
                            let mut s = seen.lock().unwrap();
                            if s.last.insert(mid, p.header.sequence_number).is_some_and(|l| l.wrapping_add(1) != p.header.sequence_number) {
                                s.jumps += 1;
                            }
                            s.heard.insert(mid, p.payload.to_vec());
                        }
                        Output::Event(_) => {}
                    }
                };
                let mut got = None;
                tokio::select! {
                    _ = &mut stopped => return,
                    _ = tokio::time::sleep_until(until.into()) => {}
                    _ = tick.tick() => {
                        let up = rtc.is_connected();
                        for (mid, codec, body, step) in sends.iter().filter(|_| up) {
                            let pt = rtc.codec_config().params().iter().find(|p| p.spec().codec == *codec).unwrap().pt();
                            let mut api = rtc.direct_api();
                            api.stream_tx_by_mid(*mid, None).unwrap().write_rtp(RtpWrite::new(pt, (n as u64 + 1).into(), n * step, Instant::now(), &body[..]));
                        }
                        n += up as u32;
                    }
                    r = async { match &mut tcp { Some((r, _)) => r.read(&mut b).await, None => udp.recv(&mut b).await } } => got = r.ok(),
                }
                let take = |rtc: &mut Rtc, proto, from: &[u8]| {
                    let source = SocketAddr::new(HOME[0].into(), PORT.load(std::sync::atomic::Ordering::Relaxed));
                    let _ = rtc.handle_input(Input::Receive(Instant::now(), Receive { proto, source, destination: at, contents: from.try_into().unwrap() }));
                };
                match (got, tcp.is_some()) {
                    (Some(n), false) => take(&mut rtc, Protocol::Udp, &b[..n]),
                    (Some(n), true) => {
                        held.extend_from_slice(&b[..n]);
                        while held.len() > 1 && held.len() >= 2 + u16::from_be_bytes([held[0], held[1]]) as usize {
                            let n = 2 + u16::from_be_bytes([held[0], held[1]]) as usize;
                            take(&mut rtc, Protocol::Tcp, &held[2..n]);
                            held.drain(..n);
                        }
                    }
                    _ => rtc.handle_input(Input::Timeout(Instant::now())).unwrap(),
                }
            }
        }));
    }

    /// Who is where, and what arrives from there.
    fn hears(&self) -> Vec<(String, u8)> {
        let s = self.seen.lock().unwrap();
        let mut out: Vec<_> =
            s.slots.iter().zip(&self.places).filter_map(|(id, mid)| Some((id.clone(), *s.heard.get(mid)?.last()?))).filter(|x| !x.0.is_empty()).collect();
        out.sort();
        out
    }

    async fn soon(&self, what: &str, want: &[(&str, u8)]) {
        for _ in 0..200 {
            if self.hears().iter().map(|(a, b)| (a.as_str(), *b)).eq(want.iter().copied()) {
                return;
            }
            tokio::time::sleep(Duration::from_millis(50)).await;
        }
        panic!("{}: {what}: {:?}, up {}", self.id, self.hears(), self.seat.up());
    }
}

static PORT: std::sync::atomic::AtomicU16 = std::sync::atomic::AtomicU16::new(0);

fn opus(n: u8) -> Vec<u8> {
    vec![0xf8, 0xff, 0xfe, n]
}

#[tokio::test(flavor = "multi_thread")]
async fn voices_meet() {
    let _ = tracing_subscriber::fmt().with_env_filter("info,str0m=warn").try_init();
    let udp = UdpSocket::bind("127.0.0.1:0").await.unwrap();
    let port = udp.local_addr().unwrap().port();
    PORT.store(port, std::sync::atomic::Ordering::Relaxed);
    let calls = TcpListener::bind(("127.0.0.1", port)).await.unwrap();
    let tcp = Some(calls.local_addr().unwrap());
    let s = Server::new(udp, port, "");
    let door = s.clone();
    tokio::spawn(async move {
        while let Ok((c, from)) = calls.accept().await {
            let s = door.clone();
            tokio::spawn(async move { s.call(c, from).await });
        }
    });
    assert_eq!(s.places("localhost:8080", "").await, HOME);
    let h = Hall::new(s);
    let host = Client::join(&h, "host", Role::Desk, 1, None).await;
    let mut ann = Client::join(&h, "ann", Role::Guest, 2, tcp).await;
    let bob = Client::join(&h, "bob", Role::Guest, 3, None).await;
    host.soon("the others", &[("ann", 2), ("bob", 3)]).await;
    ann.soon("the others, through TCP", &[("bob", 3), ("host", 1)]).await;
    bob.soon("the others", &[("ann", 2), ("host", 1)]).await;

    let dir = tempfile::tempdir().unwrap();
    let begun = Instant::now() - Duration::from_secs(2);
    h.record(dir.path().into(), begun);

    let dialed = Arc::new(Mutex::new(0u8));
    let to = dialed.clone();
    let (tel, say) = h.call("tel", "Someone", Arc::new(move |p: Packet| *to.lock().unwrap() = p.body[0]));
    let talks = tokio::spawn(async move {
        for n in 0..=u32::MAX {
            say(Packet { kind: law::MU, seq: n as u16, ts: n * 160, ssrc: 9, body: Arc::from([0x33u8; 160]), ..Default::default() });
            tokio::time::sleep(Duration::from_millis(20)).await;
        }
    });
    host.seat.dial(0, "tel");
    host.soon("who is on the phone", &[("ann", 2), ("bob", 3), ("tel", 0x33)]).await;
    ann.soon("who is on the phone", &[("bob", 3), ("host", 1), ("tel", 0x33)]).await;
    tokio::time::sleep(Duration::from_millis(100)).await;
    assert_eq!(*dialed.lock().unwrap(), 0x55, "who is on the phone hears what the desk makes for them");
    talks.abort();
    tel.leave();

    bob.leave().await;
    ann.soon("bob left", &[("host", 1)]).await;
    let eve = Client::join(&h, "eve", Role::Guest, 4, None).await;
    ann.soon("another one takes the place", &[("eve", 4), ("host", 1)]).await;
    let jumps = ann.seen.lock().unwrap().jumps;
    assert!(jumps <= 2, "{jumps} holes: a place is one long stream, whoever is in it");

    // The line of ann drops, and she calls again: she is the same person, and nobody loses the others.
    ann.drop_line().await;
    *ann.seen.lock().unwrap() = Seen::default();
    ann.connect().await;
    ann.soon("everybody again", &[("eve", 4), ("host", 1)]).await;
    eve.soon("ann is back", &[("ann", 2), ("host", 1)]).await;

    let took = begun.elapsed().as_secs_f64();
    h.stop().await;
    let list = talk::tape::found(dir.path());
    let mut names: Vec<&str> = list.iter().map(|v| v.name.as_str()).collect();
    names.sort();
    assert_eq!(names, ["Name of ann", "Name of bob", "Name of eve", "Name of host", "Someone"]);
    for v in &list {
        assert_eq!(v.path.extension().unwrap(), if v.name == "Someone" { "wav" } else { "ogg" });
        let out = std::process::Command::new("ffprobe").args(["-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0"]).arg(&v.path).output();
        let Ok(out) = out else { continue };
        let d: f64 = String::from_utf8_lossy(&out.stdout).trim().parse().unwrap_or(0.0);
        // They all last as the show: they can be put one below the other.
        assert!((d - took).abs() < 0.3, "{} lasts {d} s instead of {took}: {}", v.name, String::from_utf8_lossy(&out.stderr));
    }
    host.leave().await;
    ann.leave().await;
    eve.leave().await;
}
