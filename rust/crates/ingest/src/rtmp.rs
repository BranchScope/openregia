//! RTMP, the way most programs send a live video.

use crate::Door;
use crate::tags::{Tags, tag};
use base::flv::{FACTS, PICTURE, SOUND};
use bytes::{Buf, BufMut, BytesMut};
use std::collections::HashMap;
use std::io;
use std::net::SocketAddr;
use std::time::Duration;
use tokio::io::{AsyncRead, AsyncReadExt, AsyncWrite, AsyncWriteExt, BufReader};
use tokio::time::timeout;
use tokio_util::sync::CancellationToken;

/// Bytes in each of our pieces: what we write is short.
const CHUNK: u32 = 60000;
/// Of one message, once we know who they are.
const LONGEST: usize = 16 << 20;
const QUIET: Duration = Duration::from_secs(20);
const TELL_EVERY: u64 = 1 << 20;

fn wrong(s: &'static str) -> io::Error {
    io::Error::new(io::ErrorKind::InvalidData, s)
}

/// Serves one program until it leaves.
pub async fn rtmp(c: impl AsyncRead + AsyncWrite + Send + Unpin, from: SocketAddr, door: impl Door) -> io::Result<()> {
    let leave = CancellationToken::new();
    let r = Rtmp { c: BufReader::with_capacity(64 << 10, c), size: 128, ours: 128, most: 64 << 10, streams: HashMap::new(), got: 0, told: 0 };
    tokio::select! {
        r = serve(r, from, door, leave.clone()) => r,
        _ = leave.cancelled() => Ok(()),
    }
}

async fn serve<C: AsyncRead + AsyncWrite + Send + Unpin>(mut r: Rtmp<C>, from: SocketAddr, door: impl Door, leave: CancellationToken) -> io::Result<()> {
    timeout(QUIET, r.shake()).await??;
    let (mut x, mut to, mut app) = (Tags::default(), None, String::new());
    loop {
        let m = timeout(QUIET, r.read()).await??;
        match m.kind {
            1 if m.body.len() >= 4 => r.size = (u32::from_be_bytes(*m.body.first_chunk().unwrap()) & 0x7fff_ffff).clamp(1, 1 << 20) as usize,
            SOUND | PICTURE if m.body.len() > 1 => {
                if let Some(to) = &mut to {
                    x.put(tag(m.kind, m.at, &m.body), to).await;
                }
            }
            FACTS => {
                // The recording does not want this name.
                let b = match value(&m.body, 0) {
                    Some((Value::Text(s), rest)) if s == "@setDataFrame" => rest,
                    _ => &m.body,
                };
                if let Some(to) = to.as_mut().filter(|_| !b.is_empty()) {
                    x.put(tag(FACTS, 0, b), to).await;
                }
            }
            20 | 17 => {
                let v = values(m.body.get((m.kind == 17) as usize..).unwrap_or_default());
                let [Value::Text(name), Value::Number(id), ..] = &v[..] else { continue };
                match name.as_str() {
                    "connect" => {
                        if let Some(Value::Map(o)) = v.get(2)
                            && let Some((_, Value::Text(a))) = o.iter().find(|(k, _)| k == "app")
                        {
                            app.clone_from(a);
                        }
                        r.control(5, 2_500_000).await?;
                        r.write(6, 0, &[0, 0x26, 0x25, 0xa0, 2]).await?;
                        r.control(1, CHUNK).await?;
                        r.ours = CHUNK as usize;
                        let server = map(&[("fmsVer", text("FMS/3,0,1,123")), ("capabilities", Value::Number(31.0))]);
                        let how = map(&[
                            ("level", text("status")),
                            ("code", text("NetConnection.Connect.Success")),
                            ("description", text("Connection succeeded.")),
                            ("objectEncoding", Value::Number(0.0)),
                        ]);
                        r.say(0, &[text("_result"), Value::Number(*id), server, how]).await?;
                    }
                    "createStream" => r.say(0, &[text("_result"), Value::Number(*id), Value::Nothing, Value::Number(1.0)]).await?,
                    "publish" => {
                        let key = if let Some(Value::Text(k)) = v.get(3) { plain(k) } else { String::new() };
                        drop(to.take());
                        match door.open("RTMP", &plain(&app), &key, from, leave.clone()).await {
                            Ok(f) => to = Some(f),
                            Err(why) => {
                                r.on(m.stream, "error", "NetStream.Publish.BadName", &why).await?;
                                tokio::time::sleep(Duration::from_millis(200)).await; // the reason must get there before the end
                                return Err(io::Error::other(why));
                            }
                        }
                        r.most = LONGEST;
                        r.on(m.stream, "status", "NetStream.Publish.Start", "Go on").await?;
                    }
                    "deleteStream" | "FCUnpublish" | "closeStream" if to.is_some() => return Ok(()),
                    _ => {}
                }
            }
            _ => {}
        }
    }
}

/// Takes away what some programs add around a name.
fn plain(s: &str) -> String {
    let s = s.trim_matches(['/', ' ']).split('?').next().unwrap_or_default();
    percent_encoding::percent_decode_str(s).decode_utf8().map_or(s.into(), |s| s.into_owned())
}

struct Rtmp<C> {
    c: BufReader<C>,
    /// Bytes in each of their pieces, and in ours.
    size: usize,
    ours: usize,
    /// Bytes of a message: few, until we know who they are.
    most: usize,
    streams: HashMap<u32, Chunks>,
    got: u64,
    told: u64,
}

#[derive(Default)]
struct Chunks {
    at: u32,
    delta: u32,
    /// The time does not fit in three bytes.
    long: bool,
    n: usize,
    kind: u8,
    stream: u32,
    body: Vec<u8>,
}

struct Message {
    kind: u8,
    at: u32,
    stream: u32,
    body: Vec<u8>,
}

impl<C: AsyncRead + AsyncWrite + Send + Unpin> Rtmp<C> {
    async fn shake(&mut self) -> io::Result<()> {
        let mut hello = vec![0; 1537];
        self.c.read_exact(&mut hello).await?;
        if hello[0] != 3 {
            return Err(wrong("not RTMP"));
        }
        let mut out = vec![0; 1537];
        out[0] = 3;
        rand::fill(&mut out[9..]);
        out.extend_from_slice(&hello[1..]);
        self.c.get_mut().write_all(&out).await?;
        self.c.read_exact(&mut hello[1..]).await?;
        Ok(())
    }

    async fn full(&mut self, b: &mut [u8]) -> io::Result<()> {
        self.c.read_exact(b).await?;
        self.got += b.len() as u64;
        if self.got - self.told > TELL_EVERY {
            self.told = self.got;
            self.control(3, self.got as u32).await?;
        }
        Ok(())
    }

    async fn read(&mut self) -> io::Result<Message> {
        let mut h = [0; 11];
        loop {
            self.full(&mut h[..1]).await?;
            let (how, mut id) = (h[0] >> 6, (h[0] & 0x3f) as u32);
            if id < 2 {
                let n = id as usize + 1;
                self.full(&mut h[..n]).await?;
                id = h[0] as u32 + 64 + if n == 2 { (h[1] as u32) << 8 } else { 0 };
            }
            if self.streams.len() > 64 && !self.streams.contains_key(&id) {
                return Err(wrong("too many streams"));
            }
            let mut x = self.streams.remove(&id).unwrap_or_default();
            let fresh = x.body.is_empty();
            if how < 3 {
                let n = [11, 7, 3][how as usize];
                self.full(&mut h[..n]).await?;
                let mut b = &h[..n];
                x.delta = b.get_uint(3) as u32;
                x.long = x.delta == 0xff_ffff;
                if how < 2 {
                    if !fresh {
                        return Err(wrong("a message began inside another one")); // that one would never end
                    }
                    (x.n, x.kind) = (b.get_uint(3) as usize, b.get_u8());
                }
                if how == 0 {
                    x.stream = b.get_u32_le();
                }
            }
            if x.long {
                self.full(&mut h[..4]).await?;
                if how < 3 {
                    x.delta = u32::from_be_bytes(*h.first_chunk().unwrap());
                }
            }
            if fresh {
                if how == 0 {
                    x.at = std::mem::take(&mut x.delta);
                } else {
                    x.at = x.at.wrapping_add(x.delta);
                }
            }
            if x.n > self.most {
                return Err(wrong("the message is too long"));
            }
            let from = x.body.len();
            x.body.resize(from + self.size.min(x.n.saturating_sub(from)), 0);
            self.full(&mut x.body[from..]).await?;
            let whole = x.body.len() == x.n;
            let m = whole.then(|| Message { kind: x.kind, at: x.at, stream: x.stream, body: std::mem::take(&mut x.body) });
            self.streams.insert(id, x);
            if let Some(m) = m {
                return Ok(m);
            }
        }
    }

    async fn write(&mut self, kind: u8, stream: u32, b: &[u8]) -> io::Result<()> {
        let id = if kind < 7 { 2 } else { 3 };
        let mut h = BytesMut::with_capacity(b.len() + 32);
        h.put_u8(id);
        h.put_slice(&[0; 3]);
        h.put_uint(b.len() as u64, 3);
        h.put_u8(kind);
        h.put_u32_le(stream);
        for (i, part) in b.chunks(self.ours).enumerate() {
            if i > 0 {
                h.put_u8(0xc0 | id);
            }
            h.put_slice(part);
        }
        let c = self.c.get_mut();
        c.write_all(&h).await?;
        c.flush().await
    }

    async fn control(&mut self, kind: u8, v: u32) -> io::Result<()> {
        self.write(kind, 0, &v.to_be_bytes()).await
    }

    async fn say(&mut self, stream: u32, l: &[Value]) -> io::Result<()> {
        let mut b = BytesMut::new();
        l.iter().for_each(|v| v.write(&mut b));
        self.write(20, stream, &b).await
    }

    async fn on(&mut self, stream: u32, level: &str, code: &str, why: &str) -> io::Result<()> {
        let how = map(&[("level", text(level)), ("code", text(code)), ("description", text(why))]);
        self.say(stream, &[text("onStatus"), Value::Number(0.0), Value::Nothing, how]).await
    }
}

// ---------------------------------------------------------------- AMF0, the way RTMP writes values

#[derive(Clone, Debug, PartialEq)]
enum Value {
    Number(f64),
    Yes(bool),
    Text(String),
    Map(Vec<(String, Value)>),
    Nothing,
}

fn text(s: &str) -> Value {
    Value::Text(s.into())
}

fn map(l: &[(&str, Value)]) -> Value {
    Value::Map(l.iter().map(|(k, v)| (k.to_string(), v.clone())).collect())
}

impl Value {
    fn write(&self, b: &mut BytesMut) {
        let word = |b: &mut BytesMut, s: &str| {
            let s = &s.as_bytes()[..s.len().min(60000)];
            b.put_u16(s.len() as u16);
            b.put_slice(s);
        };
        match self {
            Value::Number(n) => {
                b.put_u8(0);
                b.put_f64(*n);
            }
            Value::Yes(y) => b.put_slice(&[1, *y as u8]),
            Value::Text(s) => {
                b.put_u8(2);
                word(b, s);
            }
            Value::Map(l) => {
                b.put_u8(3);
                for (k, v) in l {
                    word(b, k);
                    v.write(b);
                }
                b.put_slice(&[0, 0, 9]);
            }
            Value::Nothing => b.put_u8(5),
        }
    }
}

fn values(mut b: &[u8]) -> Vec<Value> {
    let mut out = vec![];
    while out.len() < 32
        && let Some((v, rest)) = value(b, 0)
    {
        out.push(v);
        b = rest;
    }
    out
}

fn word(b: &[u8]) -> Option<(String, &[u8])> {
    let (n, b) = b.split_first_chunk()?;
    let (s, b) = b.split_at_checked(u16::from_be_bytes(*n) as usize)?;
    Some((String::from_utf8_lossy(s).into_owned(), b))
}

/// Reads a value. It gives back what comes after it.
fn value(b: &[u8], deep: u8) -> Option<(Value, &[u8])> {
    let (kind, b) = b.split_first()?;
    match kind {
        0 => b.split_first_chunk().map(|(n, b)| (Value::Number(f64::from_be_bytes(*n)), b)),
        1 => b.split_first().map(|(y, b)| (Value::Yes(*y != 0), b)),
        2 => word(b).map(|(s, b)| (Value::Text(s), b)),
        3 | 8 if deep < 8 => {
            let mut b = if *kind == 8 { b.get(4..)? } else { b };
            let mut l = vec![];
            loop {
                if let Some(rest) = b.strip_prefix(&[0, 0, 9]) {
                    return Some((Value::Map(l), rest));
                }
                if l.len() > 200 {
                    return None;
                }
                let (k, rest) = word(b)?;
                let (v, rest) = value(rest, deep + 1)?;
                l.push((k, v));
                b = rest;
            }
        }
        5 | 6 => Some((Value::Nothing, b)),
        _ => None,
    }
}

#[cfg(test)]
pub mod tests {
    use super::*;
    use crate::Feed;
    use crate::Piece;
    use crate::tags::tests::Shelf;
    use bytes::Bytes;
    use std::process::Stdio;
    use std::sync::{Arc, Mutex};

    /// Lets in who has the right key.
    #[derive(Clone, Default)]
    pub struct Porch(pub Arc<Mutex<Shelf>>);

    pub struct Guest(Arc<Mutex<Shelf>>);

    impl Feed for Guest {
        fn head(&mut self, b: Bytes, sound: Option<&'static str>) {
            self.0.lock().unwrap().head(b, sound);
        }
        async fn sound(&mut self, b: Bytes) {
            self.0.lock().unwrap().heard.push(b);
        }
        fn piece(&mut self, p: Piece) {
            self.0.lock().unwrap().piece(p);
        }
    }

    impl Door for Porch {
        type Feed = Guest;
        async fn open(&self, _: &'static str, station: &str, key: &str, _: SocketAddr, _: CancellationToken) -> Result<Guest, String> {
            if (station, key) == ("demo", "the-key-of-the-dj") { Ok(Guest(self.0.clone())) } else { Err("this key is not valid".into()) }
        }
    }

    #[test]
    fn numbers_words_and_lists() {
        let v = [text("connect"), Value::Number(1.0), map(&[("app", text("live")), ("ok", Value::Yes(true)), ("in", map(&[("x", Value::Nothing)]))]), Value::Nothing];
        let mut b = BytesMut::new();
        v.iter().for_each(|v| v.write(&mut b));
        assert_eq!(values(&b), v);
        for n in 0..b.len() {
            values(&b[..n]); // whatever is missing, it does not break
        }
        assert_eq!((plain("/demo/ "), plain("a%20b?x=1")), ("demo".into(), "a b".into()));
    }

    fn piece(kind: u8, stream: u32, n: usize) -> Vec<u8> {
        [&[3, 0, 0, 0][..], &(n as u32).to_be_bytes()[1..], &[kind], &stream.to_le_bytes()].concat()
    }

    /// Somebody who says all this, and nothing else. What the door got is in the porch.
    async fn said(b: &[u8]) -> (io::Result<()>, Porch) {
        let (porch, all) = (Porch::default(), [&[3][..], &[0; 2 * 1536], b].concat());
        let r = rtmp(tokio::io::join(&all[..], tokio::io::sink()), ([127, 0, 0, 1], 9).into(), porch.clone()).await;
        (r, porch)
    }

    #[tokio::test]
    async fn a_message_inside_another_ends_the_connection() {
        // It says 300 bytes, sends 128, and then begins again with fewer than those already here.
        let b = [&piece(20, 0, 300)[..], &[0; 128], &piece(20, 0, 1), &[0; 200]].concat();
        assert_eq!(said(&b).await.0.unwrap_err().to_string(), "a message began inside another one");
    }

    #[test]
    fn nothing_that_arrives_breaks_it() {
        let words = |v: &[Value]| {
            let mut b = BytesMut::new();
            v.iter().for_each(|v| v.write(&mut b));
            b.to_vec()
        };
        let connect = words(&[text("connect"), Value::Number(1.0), map(&[("app", text("demo")), ("ok", Value::Yes(true)), ("in", map(&[("x", Value::Nothing)]))])]);
        let publish = words(&[text("publish"), Value::Number(2.0), Value::Nothing, text("the-key-of-the-dj"), text("live")]);
        let whole = |kind, stream, b: &[u8]| [&piece(kind, stream, b.len())[..], b].concat();
        let (sound, picture): (&[u8], &[u8]) = (&[0xaf, 0, 0x12, 0x10], &[0x17, 0, 0, 0, 0, 1, 66, 0, 31, 0xff, 0xe1, 0, 5, 0x67, 66, 0, 31, 9, 1, 0, 2, 0x68, 1]);
        let big = [&whole(1, 0, &4096u32.to_be_bytes())[..], &whole(20, 0, &connect), &whole(20, 1, &publish)].concat();
        let show =
            [&big[..], &whole(8, 1, sound), &whole(9, 1, picture), &whole(8, 1, &[0xaf, 1, 1, 2, 3]), &whole(9, 1, &[0x27, 1, 0, 0, 0, 0, 0, 0, 2, 0x41, 1])].concat();
        let run = tokio::runtime::Builder::new_current_thread().enable_all().build().unwrap();
        assert!(!run.block_on(said(&show)).1.0.lock().unwrap().heads.is_empty(), "the sample gets in");
        noise::spoil(&[&show, &big, &whole(20, 0, &connect)], 300, |b| drop(run.block_on(said(b))));
        noise::spoil(&[&connect, &publish], 20_000, |b| drop(values(b)));
    }

    /// Sends a film with ffmpeg, as any program would.
    pub async fn film(to: &str, form: &str, seconds: u32) -> (bool, String) {
        film_from(0, to, form, seconds).await
    }

    /// The same, from a program that has been sending for this long.
    pub async fn film_from(after: u32, to: &str, form: &str, seconds: u32) -> (bool, String) {
        let mut c = tokio::process::Command::new("ffmpeg");
        let (view, tone) = (format!("testsrc=s=320x180:r=30:d={seconds}"), format!("sine=440:r=48000:d={seconds}"));
        c.args(["-v", "error", "-re", "-f", "lavfi", "-i", &view, "-f", "lavfi", "-i", &tone, "-ac", "2"]);
        c.args(["-c:v", "libx264", "-g", "30", "-pix_fmt", "yuv420p", "-c:a", "aac"]).args(["-output_ts_offset", &after.to_string(), "-f", form, to]).kill_on_drop(true);
        let o = timeout(Duration::from_secs(20), c.stdin(Stdio::null()).output()).await.unwrap().unwrap();
        (o.status.success(), String::from_utf8_lossy(&o.stderr).into_owned())
    }

    /// The times of RTMP stop fitting in three bytes after 4 hours and 39 minutes, and go on in four.
    #[tokio::test(flavor = "multi_thread")]
    async fn after_hours() {
        let l = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
        let to = format!("rtmp://{}/demo/the-key-of-the-dj", l.local_addr().unwrap());
        let porch = Porch::default();
        let p = porch.clone();
        tokio::spawn(async move {
            let (c, from) = l.accept().await.unwrap();
            rtmp(c, from, p).await
        });
        film_from(16771, &to, "flv", 10).await;
        whole(&porch.0.lock().unwrap(), 10);
    }

    /// Where something is missing. A program that closes at once may leave a bit of the end behind, never one in the middle.
    fn holes(times: &[i64], seconds: usize, far: std::ops::Range<i64>) -> Vec<(i64, i64)> {
        let end = (seconds as i64 * 1000 + 300).min(times.last().unwrap_or(&0) - 300);
        times.windows(2).filter(|t| t[0] < end && !far.contains(&(t[1] - t[0]))).map(|t| (t[0], t[1])).collect()
    }

    /// The film is there from a moment on, without holes, and it can be read again from what the feed received.
    pub fn whole(s: &Shelf, seconds: usize) {
        let times: Vec<i64> = s.pieces.iter().filter(|p| p.picture && p.data.len() > 20).map(|p| p.at).collect();
        assert!(times.len() >= seconds * 30 - 3, "{} pictures", times.len());
        assert_eq!(holes(&times, seconds, 30..37), []);
        let times: Vec<i64> = s.pieces.iter().filter(|p| !p.picture).map(|p| p.at).collect();
        assert_eq!(holes(&times, seconds, 18..26), []);
        assert!(s.heard.len() >= seconds * 42 - 6, "{} pieces of sound", s.heard.len());
        assert_eq!(s.heads.last().unwrap().1, Some("audio/aac"));
        let mut b = s.heads.last().unwrap().0.to_vec();
        s.pieces.iter().for_each(|p| b.extend_from_slice(&p.data));
        let d = tempfile::tempdir().unwrap();
        let f = d.path().join("x.flv");
        std::fs::write(&f, b).unwrap();
        let o = std::process::Command::new("ffmpeg").args(["-v", "error", "-i"]).arg(&f).args(["-f", "null", "-"]).output().unwrap();
        assert!(o.status.success() && o.stderr.is_empty(), "{}", String::from_utf8_lossy(&o.stderr));
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn a_program_comes_in() {
        let l = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
        let port = l.local_addr().unwrap().port();
        let porch = Porch::default();
        let p = porch.clone();
        tokio::spawn(async move {
            while let Ok((c, from)) = l.accept().await {
                tokio::spawn(rtmp(c, from, p.clone()));
            }
        });
        let (ok, said) = film(&format!("rtmp://127.0.0.1:{port}/demo/another"), "flv", 2).await;
        assert!(!ok && porch.0.lock().unwrap().pieces.is_empty(), "{said}");
        let (ok, said) = film(&format!("rtmp://127.0.0.1:{port}/demo/the-key-of-the-dj"), "flv", 2).await;
        // On a busy computer FFmpeg may find the door closed while it says goodbye: what counts is that everything arrived.
        assert!(ok || said.contains("Error closing file"), "{said}");
        tokio::time::sleep(Duration::from_millis(200)).await;
        whole(&porch.0.lock().unwrap(), 2);
    }
}
