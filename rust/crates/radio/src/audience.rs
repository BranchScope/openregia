//! The other side of `crowd`: the program that pretends to be the listeners. It reads the sound as it comes and throws it away.

use crate::{Result, either, other};
use serde::{Deserialize, Serialize};
use std::io::Write;
use std::pin::Pin;
use std::sync::atomic::{AtomicI64, Ordering::Relaxed};
use std::sync::{Arc, LazyLock, Mutex};
use std::time::{Duration, Instant};
use tokio::io::{AsyncBufReadExt, AsyncRead, AsyncWrite, AsyncWriteExt, BufReader};
use tokio::task::{AbortHandle, JoinSet};
use tokio::time::{MissedTickBehavior, interval, sleep_until, timeout};

/// The word that says who is not a person.
pub(crate) const HEADER: &str = "x-openregia-crowd";
/// Who comes in, each second.
const PACE: u32 = 400;
/// Without anything new: a player with little set aside begins to be in trouble.
const LATE: Duration = Duration::from_millis(1500);
/// A connection that says nothing for this long is over.
const SILENT: Duration = Duration::from_secs(30);

/// What the other program needs to know.
#[derive(Clone, Default, Serialize, Deserialize)]
#[serde(default)]
pub(crate) struct Orders {
    pub address: String,
    pub secure: bool,
    pub host: String,
    pub key: String,
    /// The paths.
    pub direct: String,
    pub auto: String,
}

/// Where to climb to.
#[derive(Clone, Default, Serialize, Deserialize)]
#[serde(default)]
pub(crate) struct Goal {
    pub way: String,
    pub to: i64,
}

/// What it says, twice a second. The numbers go up from the beginning of each way.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub(crate) struct News {
    pub way: String,
    /// Seconds.
    pub at: f64,
    /// Who is getting the sound.
    #[serde(rename = "in")]
    pub here: i64,
    /// Who could not come in, or was sent away.
    pub out: i64,
    pub late: i64,
    pub bytes: i64,
    pub first: i64,
    /// Seconds of processor, and how many of them in the system.
    pub cpu: f64,
    pub system: f64,
    pub memory: u64,
}

// ---------------------------------------------------------------- a connection

pub(crate) trait Line: AsyncRead + AsyncWrite + Send {}
impl<T: AsyncRead + AsyncWrite + Send> Line for T {}

/// It does not look at the certificate: the name inside the server is not the one it was made for, and who answers is recognized another way.
#[derive(Debug)]
struct Whoever(Arc<rustls::crypto::CryptoProvider>);

impl rustls::client::danger::ServerCertVerifier for Whoever {
    fn verify_server_cert(
        &self,
        _: &rustls::pki_types::CertificateDer<'_>,
        _: &[rustls::pki_types::CertificateDer<'_>],
        _: &rustls::pki_types::ServerName<'_>,
        _: &[u8],
        _: rustls::pki_types::UnixTime,
    ) -> std::result::Result<rustls::client::danger::ServerCertVerified, rustls::Error> {
        Ok(rustls::client::danger::ServerCertVerified::assertion())
    }

    fn verify_tls12_signature(
        &self,
        m: &[u8],
        c: &rustls::pki_types::CertificateDer<'_>,
        s: &rustls::DigitallySignedStruct,
    ) -> std::result::Result<rustls::client::danger::HandshakeSignatureValid, rustls::Error> {
        rustls::crypto::verify_tls12_signature(m, c, s, &self.0.signature_verification_algorithms)
    }

    fn verify_tls13_signature(
        &self,
        m: &[u8],
        c: &rustls::pki_types::CertificateDer<'_>,
        s: &rustls::DigitallySignedStruct,
    ) -> std::result::Result<rustls::client::danger::HandshakeSignatureValid, rustls::Error> {
        rustls::crypto::verify_tls13_signature(m, c, s, &self.0.signature_verification_algorithms)
    }

    fn supported_verify_schemes(&self) -> Vec<rustls::SignatureScheme> {
        self.0.signature_verification_algorithms.supported_schemes()
    }
}

static TLS: LazyLock<tokio_rustls::TlsConnector> = LazyLock::new(|| {
    let ring = Arc::new(rustls::crypto::aws_lc_rs::default_provider());
    let c = rustls::ClientConfig::builder_with_provider(ring.clone()).with_safe_default_protocol_versions().expect("these versions are there");
    Arc::new(c.dangerous().with_custom_certificate_verifier(Arc::new(Whoever(ring))).with_no_client_auth()).into()
});

pub(crate) async fn dial(o: &Orders) -> Result<Pin<Box<dyn Line>>> {
    let c = tokio::net::TcpStream::connect(&o.address).await?;
    if !o.secure {
        return Ok(Box::pin(c));
    }
    let name = rustls::pki_types::ServerName::try_from(o.host.clone()).map_err(other)?;
    Ok(Box::pin(TLS.connect(name, c).await?))
}

pub(crate) async fn ask(c: &mut (impl AsyncWrite + Unpin), o: &Orders, method: &str, path: &str) -> Result<()> {
    let s = format!("{method} {path} HTTP/1.1\r\nHost: {}\r\nUser-Agent: OpenRegia crowd\r\n{HEADER}: {}\r\n\r\n", o.host, o.key);
    c.write_all(s.as_bytes()).await?;
    Ok(c.flush().await?)
}

/// How the body of an answer ends.
#[derive(Debug, Default, PartialEq)]
pub(crate) struct Head {
    length: Option<u64>,
    chunked: bool,
}

/// Reads the beginning of an answer, which has to be a good one.
pub(crate) async fn head(r: &mut (impl AsyncBufReadExt + Unpin)) -> Result<Head> {
    let (mut line, mut h, mut first, mut all) = (String::new(), Head::default(), true, 0);
    loop {
        line.clear();
        let n = timeout(SILENT, r.read_line(&mut line)).await.map_err(other)??;
        all += n;
        if n == 0 || all > 16 << 10 {
            return Err(other("cut"));
        }
        let l = line.trim_end();
        if first {
            if l.split(' ').nth(1) != Some("200") {
                return Err(other(l));
            }
            first = false;
        } else if l.is_empty() {
            return Ok(h);
        } else if let Some((k, v)) = l.split_once(':') {
            match &*k.to_ascii_lowercase() {
                "content-length" => h.length = v.trim().parse().ok(),
                "transfer-encoding" => h.chunked = v.contains("chunked"),
                _ => {}
            }
        }
    }
}

// ---------------------------------------------------------------- those who listen

/// Those who listen in the same way.
#[derive(Default)]
struct Audience {
    way: String,
    orders: Orders,
    here: AtomicI64,
    out: AtomicI64,
    late: AtomicI64,
    bytes: AtomicI64,
    /// Milliseconds that each of them waited for the first sound.
    firsts: Mutex<Vec<i64>>,
    all: Mutex<JoinSet<()>>,
}

/// Somebody who is getting the sound.
struct Here<'a>(&'a Audience);

impl Drop for Here<'_> {
    fn drop(&mut self) {
        self.0.here.fetch_sub(1, Relaxed);
    }
}

fn own_time() -> (f64, f64) {
    let s = std::fs::read_to_string("/proc/self/stat").unwrap_or_default();
    let n: Vec<f64> = s.rsplit_once(") ").map_or("", |x| x.1).split_whitespace().map(|w| w.parse().unwrap_or(0.0)).collect();
    let of = |i: usize| n.get(i).copied().unwrap_or(0.0) / 100.0;
    (of(11) + of(12), of(12))
}

/// The bytes of memory that a program holds.
pub(crate) fn resident(id: u32) -> u64 {
    let all = std::fs::read_to_string(format!("/proc/{id}/status")).unwrap_or_default();
    all.lines().find_map(|l| l.strip_prefix("VmRSS:")?.split_whitespace().next()?.parse::<u64>().ok()).unwrap_or(0) * 1024
}

impl Audience {
    fn news(&self, began: Instant) -> News {
        let mut l = self.firsts.lock().unwrap().clone();
        l.sort_unstable();
        let (cpu, system) = own_time();
        News {
            way: self.way.clone(),
            at: began.elapsed().as_secs_f64(),
            here: self.here.load(Relaxed),
            out: self.out.load(Relaxed),
            late: self.late.load(Relaxed),
            bytes: self.bytes.load(Relaxed),
            first: l.get(l.len() * 19 / 20).copied().unwrap_or(0),
            cpu,
            system,
            memory: resident(std::process::id()),
        }
    }

    /// Lets some more in, a few at a time.
    async fn grow(self: Arc<Self>, n: i64) {
        let mut t = interval(Duration::from_secs(1) / PACE);
        t.set_missed_tick_behavior(MissedTickBehavior::Burst);
        for _ in 0..n {
            t.tick().await;
            let me = self.clone();
            self.all.lock().unwrap().spawn(async move {
                let _ = if me.way == "auto" { me.auto().await } else { me.direct().await }; // it ends only when it goes wrong
                me.out.fetch_add(1, Relaxed);
            });
        }
    }

    fn heard(&self, since: Instant) -> Here<'_> {
        self.firsts.lock().unwrap().push(since.elapsed().as_millis() as i64);
        self.here.fetch_add(1, Relaxed);
        Here(self)
    }

    /// One connection that never ends.
    async fn direct(&self) -> Result<()> {
        let began = Instant::now();
        let mut c = timeout(SILENT, dial(&self.orders)).await.map_err(other)??;
        ask(&mut c, &self.orders, "GET", &self.orders.direct).await?;
        let mut r = BufReader::with_capacity(4096, c);
        head(&mut r).await?;
        let (mut here, mut last) = (None, Instant::now());
        loop {
            let n = timeout(SILENT, r.fill_buf()).await.map_err(other)??.len();
            if n == 0 {
                return Ok(());
            }
            r.consume(n);
            if here.is_none() {
                here = Some(self.heard(began));
            } else if last.elapsed() > LATE {
                self.late.fetch_add(1, Relaxed);
            }
            last = Instant::now();
            self.bytes.fetch_add(n as i64, Relaxed);
        }
    }

    /// Takes what is in a list, and nothing of a piece: the sound is thrown away as it comes.
    async fn get(&self, r: &mut BufReader<Pin<Box<dyn Line>>>, name: &str) -> Result<String> {
        ask(r, &self.orders, "GET", &format!("{}{name}", self.orders.auto)).await?;
        let h = head(r).await?;
        let mut list = name.contains(".m3u8").then(Vec::new);
        let take = async |r: &mut BufReader<_>, mut left: u64, list: &mut Option<Vec<u8>>| {
            while left > 0 {
                let b = timeout(SILENT, r.fill_buf()).await.map_err(other)??;
                let n = b.len().min(left.try_into().unwrap_or(usize::MAX));
                if n == 0 {
                    return Err(other("cut"));
                }
                if let Some(l) = list {
                    l.extend_from_slice(&b[..n]);
                }
                r.consume(n);
                left -= n as u64;
                self.bytes.fetch_add(n as i64, Relaxed);
            }
            Ok(())
        };
        if h.chunked {
            let mut line = String::new();
            loop {
                line.clear();
                timeout(SILENT, r.read_line(&mut line)).await.map_err(other)??;
                let n = u64::from_str_radix(line.split(';').next().unwrap_or_default().trim(), 16).map_err(other)?;
                take(r, n, &mut list).await?;
                timeout(SILENT, r.read_line(&mut line)).await.map_err(other)??;
                if n == 0 {
                    break;
                }
            }
        } else {
            take(r, h.length.ok_or_else(|| other("how long?"))?, &mut list).await?;
        }
        Ok(String::from_utf8_lossy(&list.unwrap_or_default()).into_owned())
    }

    /// Takes the sound in pieces, as a player does: the list, and then what is new in it, always at the best quality.
    async fn auto(&self) -> Result<()> {
        let began = Instant::now();
        let mut r = BufReader::with_capacity(4096, timeout(SILENT, dial(&self.orders)).await.map_err(other)??);
        let list = best(&self.get(&mut r, "live.m3u8").await?);
        let (mut next, mut last, mut here, mut fresh) = (String::new(), String::new(), None, Instant::now());
        loop {
            let at = tokio::time::Instant::now();
            let l = List::read(&self.get(&mut r, &format!("{list}{next}")).await?);
            let from = l.pieces.iter().position(|p| *p == last).map_or(l.pieces.len().saturating_sub(3), |i| i + 1);
            for p in &l.pieces[from..] {
                let t = Instant::now();
                self.get(&mut r, p).await?;
                if t.elapsed() > LATE || fresh.elapsed() > 2 * l.long + LATE {
                    self.late.fetch_add(1, Relaxed);
                }
                (last, fresh) = (p.clone(), Instant::now());
                if here.is_none() {
                    here = Some(self.heard(began));
                }
            }
            next = l.next;
            if next.is_empty() {
                sleep_until(at + l.long).await; // otherwise the server answers when there is something new
            }
        }
    }
}

/// The best quality of a list of qualities.
fn best(list: &str) -> String {
    let (mut name, mut most, mut take) = (String::new(), -1, false);
    for l in list.lines().map(|l| l.trim()) {
        if let Some((_, rest)) = l.split_once("BANDWIDTH=").filter(|_| l.starts_with("#EXT-X-STREAM-INF")) {
            let k = rest.split(',').next().and_then(|n| n.parse::<i64>().ok()).unwrap_or(0);
            (take, most) = (k > most, most.max(k));
        } else if !l.is_empty() && !l.starts_with('#') && take {
            (name, take) = (l.into(), false);
        }
    }
    name
}

/// What a player understands of a list.
#[derive(Debug, Default, PartialEq)]
struct List {
    pieces: Vec<String>,
    /// How long one is.
    long: Duration,
    /// How to ask for the list that has the next one, when the server can wait for it.
    next: String,
}

impl List {
    fn read(text: &str) -> List {
        let mut out = List::default();
        let low = text.contains("CAN-BLOCK-RELOAD=YES");
        let seconds = |s: &str| Duration::from_millis((s.split(',').next().and_then(|n| n.trim().parse::<f64>().ok()).unwrap_or(0.0).max(0.0) * 1000.0).round() as u64);
        for l in text.lines().map(|l| l.trim()) {
            let uri = l.split_once("URI=\"").map_or("", |x| x.1.trim_end_matches('"'));
            if low {
                if let Some(s) = l.strip_prefix("#EXT-X-PART:DURATION=") {
                    out.pieces.push(uri.into());
                    out.long = seconds(s);
                } else if l.starts_with("#EXT-X-PRELOAD-HINT:") {
                    // quality_120.3.m4s
                    let n = uri.rsplit('_').next().unwrap_or_default().trim_end_matches(".m4s");
                    let (n, part) = n.split_once('.').unwrap_or((n, ""));
                    out.next = format!("?_HLS_msn={n}&_HLS_part={part}");
                }
            } else if let Some(s) = l.strip_prefix("#EXTINF:") {
                out.long = seconds(s);
            } else if !l.is_empty() && !l.starts_with('#') {
                out.pieces.push(l.into());
            }
        }
        out
    }
}

/// Pretends to be as many listeners as it is told, until nobody tells it anything any more.
pub async fn pretend() -> Result<()> {
    let mut said = BufReader::new(tokio::io::stdin()).lines();
    let first = said.next_line().await?.unwrap_or_default();
    let Some(orders) = serde_json::from_str::<Orders>(either(&first, "{}")).ok().filter(|o| !o.address.is_empty()) else {
        return Err(other("this command is for OpenRegia itself: the button is in System > Server status"));
    };
    let began = Instant::now();
    let (mut now, mut asked, mut doors) = (Arc::new(Audience::default()), 0, Vec::<AbortHandle>::new());
    let mut t = interval(Duration::from_millis(500));
    loop {
        tokio::select! {
            l = said.next_line() => {
                let Ok(Some(l)) = l else { return Ok(()) };
                let g: Goal = serde_json::from_str(&l)?;
                if g.way != now.way || g.to == 0 {
                    doors.drain(..).for_each(|d| d.abort());
                    now.all.lock().unwrap().abort_all();
                    (now, asked) = (Arc::new(Audience { way: g.way.clone(), orders: orders.clone(), ..Default::default() }), 0);
                }
                doors.push(tokio::spawn(now.clone().grow(g.to - asked)).abort_handle());
                asked = g.to;
            }
            _ = t.tick() => {
                let mut out = std::io::stdout().lock();
                serde_json::to_writer(&mut out, &now.news(began))?;
                out.write_all(b"\n").and_then(|_| out.flush())?;
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn lists_are_read() {
        let all = "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=64000,CODECS=\"mp4a.40.2\"\nlow.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=192000,CODECS=\"mp4a.40.2\"\nhigh.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=128000\nmid.m3u8\n";
        assert_eq!(best(all), "high.m3u8");
        let l = List::read("#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:5.94,\nhigh_10.aac\n#EXTINF:5.94,\nhigh_11.aac\n");
        assert_eq!(l, List { pieces: vec!["high_10.aac".into(), "high_11.aac".into()], long: Duration::from_millis(5940), next: String::new() });
        let l = List::read(
            "#EXTM3U\n#EXT-X-SERVER-CONTROL:CAN-BLOCK-RELOAD=YES,PART-HOLD-BACK=2.2\n#EXT-X-PART:DURATION=0.74304,INDEPENDENT=YES,URI=\"my_radio_10.0.m4s\"\n#EXTINF:2.9,\nmy_radio_10.m4s\n#EXT-X-PRELOAD-HINT:TYPE=PART,URI=\"my_radio_11.2.m4s\"\n",
        );
        assert_eq!(l, List { pieces: vec!["my_radio_10.0.m4s".into()], long: Duration::from_millis(743), next: "?_HLS_msn=11&_HLS_part=2".into() });
    }

    #[tokio::test]
    async fn answers_are_read() {
        let mut r = &b"HTTP/1.1 200 OK\r\nContent-Type: audio/aac\r\nContent-Length: 12\r\n\r\nx"[..];
        assert_eq!(head(&mut r).await.unwrap(), Head { length: Some(12), chunked: false });
        assert_eq!(r, b"x");
        assert!(head(&mut &b"HTTP/1.1 403 Forbidden\r\n\r\n"[..]).await.is_err());
        assert!(head(&mut &b"HTTP/1.1 200 OK\r\n"[..]).await.is_err());
    }
}
