//! S3 and what works like it.

use crate::cache::Far;
use crate::*;
use futures_util::{Stream, StreamExt};
use reqwest::{Client, Response, StatusCode};
use rusty_s3::actions::{CreateMultipartUpload, ListObjectsV2};
use rusty_s3::{Bucket, Credentials, Method, S3Action, UrlStyle};
use std::collections::HashSet;
use std::time::Duration;
use tokio::io::{AsyncReadExt, AsyncSeekExt};
use tokio::sync::{Notify, OnceCell};
use tokio_util::io::{ReaderStream, StreamReader};
use url::Url;

/// How long an address made for one request is good.
const VALID: Duration = Duration::from_secs(3600);
/// Bigger files go up in pieces.
const PIECE: u64 = 64 << 20;
const MAX_COPY: i64 = 5 << 30;
/// For the next bytes of a file.
const PATIENCE: Duration = Duration::from_secs(30);
/// For the next bytes to leave, and for the answer once they have all left.
const PATIENCE_UP: Duration = Duration::from_secs(if cfg!(test) { 1 } else { 120 });
/// For the storage to copy an object, or to put one together.
const PATIENCE_COPY: Duration = Duration::from_secs(1800);

/// What goes up with a request.
#[derive(Clone, Copy)]
enum Body<'a> {
    Empty,
    Text(&'a str),
    /// A piece of a file: where it begins, and how long it is.
    Piece(&'a Path, u64, u64),
}

impl Body<'_> {
    /// `beat` is told every time something leaves.
    async fn open(self, beat: &Arc<Notify>) -> Result<reqwest::Body> {
        Ok(match self {
            Body::Empty => "".into(),
            Body::Text(s) => s.to_string().into(),
            Body::Piece(file, from, size) => {
                let mut f = tokio::fs::File::open(file).await?;
                f.seek(std::io::SeekFrom::Start(from)).await?;
                let beat = beat.clone();
                reqwest::Body::wrap_stream(ReaderStream::with_capacity(f.take(size), 64 << 10).inspect(move |_| beat.notify_one()))
            }
        })
    }
}

/// Where the pieces of a big object come from.
#[derive(Clone, Copy)]
enum From<'a> {
    File(&'a Path),
    Object(&'a str),
}

pub struct S3 {
    http: Client,
    /// For what takes its time before the answer: the other one would give up after half a minute, even while a file is going up.
    slow: Client,
    endpoint: Url,
    style: UrlStyle,
    name: String,
    region: String,
    keys: Credentials,
    prefix: String,
    bucket: OnceCell<Bucket>,
    lock: Lock,
}

fn other(e: impl fmt::Display) -> Fail {
    Fail::Other(e.to_string())
}

/// The text of a reqwest error has the address with its signature: that must not end up in a page or in a log.
fn failed(e: reqwest::Error) -> Fail {
    let e = e.without_url();
    let mut s = e.to_string();
    let mut why = std::error::Error::source(&e);
    while let Some(w) = why {
        s += &format!(": {w}");
        why = w.source();
    }
    Fail::Other(s)
}

fn tag<'a>(xml: &'a str, name: &str) -> Option<&'a str> {
    let (_, rest) = xml.split_once(&format!("<{name}>"))?;
    Some(rest.split_once("</")?.0)
}

async fn check(r: Response) -> Result<Response> {
    let s = r.status();
    if s.is_success() {
        return Ok(r);
    }
    if s == StatusCode::NOT_FOUND {
        let body = r.text().await.unwrap_or_default();
        return Err(if body.contains("NoSuchBucket") { other("The specified bucket does not exist") } else { Fail::Missing });
    }
    let body = r.text().await.unwrap_or_default();
    Err(other(match (tag(&body, "Code"), tag(&body, "Message")) {
        (_, Some(m)) if !m.is_empty() => m.to_string(),
        (Some(c), _) => c.to_string(),
        _ => format!("the storage answers {s}"),
    }))
}

/// The region written in the address of Amazon.
fn region_in(host: &str) -> Option<&str> {
    let h = host.strip_suffix(".amazonaws.com").or_else(|| host.strip_suffix(".amazonaws.com.cn"))?;
    let r = h.strip_prefix("s3.").or_else(|| h.strip_prefix("s3-"))?;
    Some(r.trim_start_matches("dualstack.")).filter(|r| r.contains('-') && *r != "accelerate")
}

impl S3 {
    pub fn new(l: &StorageLocation, lock: Lock) -> Result<S3> {
        let mut at = l.s3_endpoint.trim().trim_end_matches('/').to_string();
        if at.is_empty() {
            at = "s3.amazonaws.com".into();
        }
        if !at.starts_with("http://") && !at.starts_with("https://") {
            at = format!("https://{at}");
        }
        if l.s3_bucket.is_empty() {
            return Err(err("the_s3_bucket_name_is_missing", &[]).into());
        }
        let endpoint = Url::parse(&at).map_err(other)?;
        let host = endpoint.host_str().unwrap_or_default();
        let simple = l.s3_bucket.len() >= 3 && l.s3_bucket.chars().all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || c == '-');
        let known = ["amazonaws.com", "amazonaws.com.cn", "storage.googleapis.com", "aliyuncs.com"].iter().any(|h| host.ends_with(h));
        let client = || Client::builder().connect_timeout(Duration::from_secs(8)).tcp_keepalive(Duration::from_secs(30));
        Ok(S3 {
            http: client().read_timeout(PATIENCE).build().map_err(failed)?,
            slow: client().build().map_err(failed)?,
            style: if known && simple && !l.s3_path_style { UrlStyle::VirtualHost } else { UrlStyle::Path },
            region: if l.s3_region.is_empty() { region_in(host).unwrap_or_default().to_string() } else { l.s3_region.clone() },
            endpoint,
            name: l.s3_bucket.clone(),
            keys: Credentials::new(l.s3_access_key.clone(), l.s3_secret_key.clone()),
            prefix: clean(&l.path),
            bucket: OnceCell::new(),
            lock,
        })
    }

    fn with(&self, region: &str) -> Result<Bucket> {
        Bucket::new(self.endpoint.clone(), self.style, self.name.clone(), region.to_string()).map_err(other)
    }

    /// The bucket, after asking where it is if nobody said it.
    async fn bucket(&self) -> Result<&Bucket> {
        self.bucket
            .get_or_try_init(async || {
                if !self.region.is_empty() {
                    return self.with(&self.region);
                }
                let b = self.with("us-east-1")?;
                let r = self.http.get(b.list_objects_v2(Some(&self.keys)).sign(VALID)).send().await.map_err(failed)?;
                if let Some(region) = r.headers().get("x-amz-bucket-region").and_then(|h| h.to_str().ok()) {
                    return self.with(region);
                }
                let body = r.text().await.unwrap_or_default();
                match tag(&body, "Region") {
                    Some(region) => self.with(region),
                    None => Ok(b),
                }
            })
            .await
    }

    fn key(&self, p: &str) -> String {
        let p = clean(p);
        if self.prefix.is_empty() || p.is_empty() { format!("{}{p}", self.prefix) } else { format!("{}/{p}", self.prefix) }
    }

    fn rel(&self, key: &str) -> String {
        key.strip_prefix(&self.prefix).unwrap_or(key).trim_start_matches('/').to_string()
    }

    /// Sends a request, again when the storage is busy or the line drops.
    async fn send(&self, m: Method, url: Url, headers: &[(&str, String)], body: Body<'_>) -> Result<Response> {
        let m = match m {
            Method::Head => reqwest::Method::HEAD,
            Method::Get => reqwest::Method::GET,
            Method::Post => reqwest::Method::POST,
            Method::Put => reqwest::Method::PUT,
            Method::Delete => reqwest::Method::DELETE,
        };
        let (mut n, beat) = (0, Arc::new(Notify::new()));
        let slow = m == reqwest::Method::PUT || m == reqwest::Method::POST;
        loop {
            let mut r = if slow { &self.slow } else { &self.http }.request(m.clone(), url.clone());
            for (k, v) in headers {
                r = r.header(*k, v);
            }
            if slow {
                r = r.body(body.open(&beat).await?);
            }
            let sent = r.send();
            tokio::pin!(sent);
            let patience = match body {
                _ if !slow => Duration::MAX,
                Body::Piece(..) => PATIENCE_UP,
                _ => PATIENCE_COPY,
            };
            let r = loop {
                tokio::select! {
                    r = &mut sent => break r,
                    left = tokio::time::timeout(patience, beat.notified()) => if left.is_err() {
                        return Err(Fail::Down(String::new())); // the connection is open, and nothing goes through it
                    },
                }
            };
            n += 1;
            let again = match &r {
                Ok(r) => r.status().is_server_error() || r.status() == StatusCode::TOO_MANY_REQUESTS,
                Err(e) => !e.is_builder() && !e.is_timeout(), // whoever did not answer for so long is frozen
            };
            if again && n < 3 {
                tokio::time::sleep(Duration::from_millis(300 << n)).await;
                continue;
            }
            return check(r.map_err(failed)?).await;
        }
    }

    async fn ask(&self, m: Method, url: Url) -> Result<Response> {
        self.send(m, url, &[], Body::Empty).await
    }

    /// Every object whose name begins like this, or only those of one level.
    async fn objects(&self, prefix: &str, one_level: bool, most: Option<usize>) -> Result<Vec<Info>> {
        let b = self.bucket().await?;
        let (mut out, mut next) = (vec![], None);
        loop {
            let mut q = b.list_objects_v2(Some(&self.keys));
            if !prefix.is_empty() {
                q.with_prefix(prefix);
            }
            if one_level {
                q.with_delimiter("/");
            }
            if let Some(n) = most {
                q.with_max_keys(n);
            }
            if let Some(t) = next.take() {
                q.with_continuation_token(t);
            }
            let xml = self.ask(ListObjectsV2::METHOD, q.sign(VALID)).await?.text().await.map_err(failed)?;
            let l = ListObjectsV2::parse_response(&xml).map_err(other)?;
            out.extend(l.common_prefixes.into_iter().map(|p| Info { path: p.prefix, dir: true, ..Default::default() }));
            for o in l.contents {
                let mtime = o.last_modified.map_or(0, |t| base::Time::parse(&t.to_string()).map_or(0, |t| t.unix()));
                out.push(Info { dir: o.key.ends_with('/'), path: o.key, size: o.size.unwrap_or(0) as i64, mtime });
            }
            next = l.next_continuation_token;
            if next.is_none() || most.is_some() {
                return Ok(out);
            }
        }
    }

    async fn head(&self, key: &str) -> Result<Info> {
        let b = self.bucket().await?;
        let r = self.ask(Method::Head, b.head_object(Some(&self.keys), key).sign(VALID)).await?;
        let h = |n: &str| r.headers().get(n).and_then(|h| h.to_str().ok()).unwrap_or_default().to_string();
        let mtime = base::Time::from_http(&h("last-modified")).map_or(0, |t| t.unix());
        Ok(Info { path: key.to_string(), size: h("content-length").parse().unwrap_or(0), mtime, dir: false })
    }

    async fn remove(&self, key: &str) -> Result<()> {
        let b = self.bucket().await?;
        match self.ask(Method::Delete, b.delete_object(Some(&self.keys), key).sign(VALID)).await {
            Err(e) if e != Fail::Missing => Err(e),
            _ => Ok(()),
        }
    }

    /// Sends one piece, and answers with its tag.
    async fn piece(&self, key: &str, source: From<'_>, id: &str, n: u16, from: u64, size: u64) -> Result<String> {
        let b = self.bucket().await?;
        let mut q = b.upload_part(Some(&self.keys), key, n, id);
        match source {
            From::File(file) => {
                let r = self.send(Method::Put, q.sign(VALID), &[("content-length", size.to_string())], Body::Piece(file, from, size)).await?;
                r.headers().get("etag").and_then(|h| h.to_str().ok()).map(str::to_string).ok_or_else(|| other("the storage does not say what it received"))
            }
            From::Object(source) => {
                let headers = [("x-amz-copy-source", source.to_string()), ("x-amz-copy-source-range", format!("bytes={from}-{}", from + size - 1))];
                for (k, v) in &headers {
                    q.headers_mut().insert(*k, v.clone());
                }
                let xml = self.send(Method::Put, q.sign(VALID), &headers, Body::Empty).await?.text().await.map_err(failed)?;
                said(&xml)?;
                Ok(tag(&xml, "ETag").unwrap_or_default().replace("&quot;", "\""))
            }
        }
    }

    /// Makes a big object out of pieces.
    async fn pieces(&self, key: &str, size: u64, source: From<'_>) -> Result<()> {
        let b = self.bucket().await?;
        let xml = self.ask(Method::Post, b.create_multipart_upload(Some(&self.keys), key).sign(VALID)).await?.text().await.map_err(failed)?;
        let id = CreateMultipartUpload::parse_response(&xml).map_err(other)?.upload_id().to_string();
        let done = async {
            let each = PIECE.max(size.div_ceil(9000));
            let mut tags = vec![];
            for n in 0..size.div_ceil(each) {
                let from = n * each;
                tags.push(self.piece(key, source, &id, n as u16 + 1, from, each.min(size - from)).await?);
            }
            let q = b.complete_multipart_upload(Some(&self.keys), key, &id, tags.iter().map(|t| t.as_str()));
            let url = q.sign(VALID);
            let body = q.body().map_err(other)?;
            let r = self.send(Method::Post, url, &[], Body::Text(&body)).await?;
            said(&r.text().await.map_err(failed)?)
        }
        .await;
        if done.is_err() {
            let _ = self.ask(Method::Delete, b.abort_multipart_upload(Some(&self.keys), key, &id).sign(VALID)).await;
        }
        done
    }

    async fn there(&self, p: &str) -> Result<bool> {
        match self.stat(p).await {
            Ok(_) => Ok(true),
            Err(Fail::Missing) => Ok(false),
            Err(e) => Err(e),
        }
    }

    async fn copy(&self, from: &str, size: i64, to: &str) -> Result<()> {
        let b = self.bucket().await?;
        // The name of the source goes in a header, written like in an address.
        let source = format!("/{}/{}", self.name, b.object_url(from).path().strip_prefix(b.base_url().path()).unwrap_or(from));
        if size < MAX_COPY {
            let mut q = b.put_object(Some(&self.keys), to);
            q.headers_mut().insert("x-amz-copy-source", source.clone());
            let r = self.send(Method::Put, q.sign(VALID), &[("x-amz-copy-source", source)], Body::Empty).await?;
            said(&r.text().await.map_err(failed)?)
        } else {
            self.pieces(to, size as u64, From::Object(&source)).await.map(|_| ())
        }
    }
}

/// Gives up on a download that stops halfway with the connection still open: whoever asked for it would wait forever.
fn patient<T>(s: impl Stream<Item = std::io::Result<T>> + Send) -> impl Stream<Item = std::io::Result<T>> + Send {
    futures_util::stream::unfold(Some(Box::pin(s)), |s| async move {
        let mut s = s?;
        match tokio::time::timeout(PATIENCE, s.next()).await {
            Ok(next) => next.map(|x| (x, Some(s))),
            Err(_) => Some((Err(std::io::ErrorKind::TimedOut.into()), None)),
        }
    })
}

/// Some requests answer "all right" and then tell what went wrong.
fn said(xml: &str) -> Result<()> {
    if xml.contains("<Error>") { Err(other(tag(xml, "Message").unwrap_or("the storage refuses"))) } else { Ok(()) }
}

#[async_trait]
impl Far for S3 {
    async fn walk(&self) -> Result<Vec<Info>> {
        let prefix = if self.prefix.is_empty() { String::new() } else { format!("{}/", self.prefix) };
        let mut folders = HashSet::new();
        let mut out = vec![];
        for o in self.objects(&prefix, false, None).await? {
            let path = self.rel(o.path.trim_end_matches('/'));
            if path.is_empty() || under(&path, BIN) {
                continue;
            }
            let mut d = if o.dir { path.as_str() } else { folder_of(&path) };
            while !d.is_empty() && folders.insert(d.to_string()) {
                out.push(Info { path: d.into(), mtime: o.mtime, dir: true, size: 0 });
                d = folder_of(d);
            }
            if !o.dir {
                out.push(Info { path, ..o });
            }
        }
        Ok(out)
    }

    async fn list(&self, p: &str) -> Result<Vec<Info>> {
        let key = self.key(p);
        let prefix = if key.is_empty() { key } else { format!("{key}/") };
        let l = self.objects(&prefix, true, None).await?;
        Ok(l.into_iter().filter(|o| o.path != prefix).map(|o| Info { path: self.rel(o.path.trim_end_matches('/')), ..o }).filter(|o| p == BIN || o.path != BIN).collect())
    }

    async fn stat(&self, p: &str) -> Result<Info> {
        let key = self.key(p);
        let r = if key.is_empty() { Err(Fail::Missing) } else { self.head(&key).await };
        if r.is_err() && self.objects(&format!("{key}/"), false, Some(1)).await.is_ok_and(|l| !l.is_empty()) {
            return Ok(Info { path: clean(p), dir: true, ..Default::default() });
        }
        r.map(|i| Info { path: clean(p), ..i })
    }

    async fn open(&self, p: &str, from: u64, size: Option<u64>) -> Result<Reader> {
        if size == Some(0) {
            return Ok(Box::pin(tokio::io::empty()));
        }
        let b = self.bucket().await?;
        let key = self.key(p);
        let range = match size {
            Some(n) => format!("bytes={from}-{}", from + n - 1),
            None => format!("bytes={from}-"),
        };
        let headers = if from == 0 && size.is_none() { vec![] } else { vec![("range", range)] };
        let r = self.send(Method::Get, b.get_object(Some(&self.keys), &key).sign(VALID), &headers, Body::Empty).await?;
        let s = patient(futures_util::TryStreamExt::map_err(r.bytes_stream(), |e| std::io::Error::other(failed(e))));
        Ok(Box::pin(StreamReader::new(s)))
    }

    async fn put(&self, p: &str, file: &Path) -> Result<()> {
        self.lock.check()?;
        let size = tokio::fs::metadata(file).await?.len();
        let b = self.bucket().await?;
        let key = self.key(p);
        if size <= PIECE {
            self.send(Method::Put, b.put_object(Some(&self.keys), &key).sign(VALID), &[("content-length", size.to_string())], Body::Piece(file, 0, size)).await?;
            return Ok(());
        }
        self.pieces(&key, size, From::File(file)).await
    }

    async fn delete(&self, p: &str) -> Result<()> {
        self.lock.check()?;
        let key = self.key(p);
        for o in self.objects(&format!("{key}/"), false, None).await? {
            self.remove(&o.path).await?;
        }
        self.remove(&key).await
    }

    async fn rename(&self, from: &str, to: &str) -> Result<()> {
        self.lock.check()?;
        let i = self.stat(from).await?;
        if self.there(to).await? {
            return Err(taken(to));
        }
        let (a, b) = (self.key(from), self.key(to));
        let all = if i.dir { self.objects(&format!("{a}/"), false, None).await? } else { vec![Info { path: a.clone(), ..i }] };
        let moved = |o: &Info| format!("{b}{}", &o.path[a.len()..]);
        // Nothing is deleted before everything has its copy: a folder is never in two halves.
        for (n, o) in all.iter().enumerate() {
            if let Err(e) = self.copy(&o.path, o.size, &moved(o)).await {
                for o in &all[..n] {
                    let _ = self.remove(&moved(o)).await;
                }
                return Err(e);
            }
        }
        for o in &all {
            if let Err(e) = self.remove(&o.path).await {
                tracing::warn!(file = o.path, err = %e.say("en"), "a file stays in the old place too");
            }
        }
        Ok(())
    }

    async fn mkdir(&self, p: &str) -> Result<()> {
        self.lock.check()?;
        let b = self.bucket().await?;
        let key = format!("{}/", self.key(p));
        self.send(Method::Put, b.put_object(Some(&self.keys), &key).sign(VALID), &[], Body::Empty).await.map(|_| ())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_address_tells_where_the_bucket_is() {
        assert_eq!(region_in("s3.eu-central-1.amazonaws.com"), Some("eu-central-1"));
        assert_eq!(region_in("s3-us-west-2.amazonaws.com"), Some("us-west-2"));
        assert_eq!(region_in("s3.amazonaws.com"), None);
        assert_eq!(region_in("s3.eu-central-003.backblazeb2.com"), None);
        let at = |endpoint: &str, bucket: &str, path: bool| {
            S3::new(
                &StorageLocation { s3_endpoint: endpoint.into(), s3_bucket: bucket.into(), s3_path_style: path, path: "/radio/".into(), ..Default::default() },
                Lock(false),
            )
            .unwrap()
        };
        let url = |s: &S3| s.with("x").unwrap().object_url(&s.key("a b/c.mp3")).to_string();
        assert_eq!(url(&at("", "music", false)), "https://music.s3.amazonaws.com/radio/a%20b/c.mp3");
        assert_eq!(url(&at("", "my.music", false)), "https://s3.amazonaws.com/my.music/radio/a%20b/c.mp3");
        assert_eq!(url(&at("http://minio:9000/", "music", false)), "http://minio:9000/music/radio/a%20b/c.mp3");
        assert_eq!(at("", "music", true).rel("radio/x/y.mp3"), "x/y.mp3");
    }

    #[test]
    fn an_error_can_hide_in_a_good_answer() {
        assert!(said("<CopyObjectResult><ETag>x</ETag></CopyObjectResult>").is_ok());
        assert_eq!(said("<Error><Code>InternalError</Code><Message>Try again</Message></Error>"), Err(Fail::Other("Try again".into())));
    }

    /// A storage that reads what arrives a little at a time, and stops for good after so much.
    async fn lazy(most: usize) -> StorageLocation {
        use tokio::io::AsyncWriteExt;
        let l = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
        let at = l.local_addr().unwrap();
        tokio::spawn(async move {
            while let Ok((mut c, _)) = l.accept().await {
                tokio::spawn(async move {
                    let (mut b, mut got) = (vec![0; 1 << 20], 0);
                    while got < most {
                        let Ok(n) = c.read(&mut b).await else { return };
                        got += n;
                        if n == 0 {
                            return;
                        }
                        if got > 8 << 20 {
                            let _ = c.write_all(b"HTTP/1.1 200 OK\r\ncontent-length: 0\r\n\r\n").await;
                            return;
                        }
                        tokio::time::sleep(Duration::from_millis(400)).await;
                    }
                    std::future::pending::<()>().await;
                });
            }
        });
        StorageLocation {
            s3_endpoint: format!("http://{at}"),
            s3_region: "us-east-1".into(),
            s3_bucket: "radio".into(),
            s3_access_key: "a".into(),
            s3_secret_key: "b".into(),
            s3_path_style: true,
            ..Default::default()
        }
    }

    #[tokio::test]
    async fn a_slow_upload_goes_on_and_one_that_is_stuck_ends() {
        let f = tempfile::NamedTempFile::new().unwrap();
        f.as_file().set_len(8 << 20).unwrap();
        let t = std::time::Instant::now();
        let s = S3::new(&lazy(usize::MAX).await, Lock(false)).unwrap();
        assert_eq!(s.put("a.mp3", f.path()).await, Ok(()));
        assert!(t.elapsed() > PATIENCE_UP * 2, "{:?}", t.elapsed());
        let s = S3::new(&lazy(1 << 20).await, Lock(false)).unwrap();
        let t = std::time::Instant::now();
        assert_eq!(s.put("a.mp3", f.path()).await, Err(Fail::Down(String::new())));
        assert!(t.elapsed() < PATIENCE_UP * 4, "{:?}", t.elapsed());
    }
}
