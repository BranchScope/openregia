//! What this program asks to the outside: a few files, and one long conversation with the server.

use base64::Engine as _;
use base64::prelude::BASE64_STANDARD;
use bytes::Bytes;
use http::{Request, Response, StatusCode, header};
use http_body_util::{BodyExt, Empty};
use hyper::body::Incoming;
use hyper_util::rt::TokioIo;
use rustls::pki_types::ServerName;
use sha2::{Digest, Sha256};
use std::io::{Error, ErrorKind::*, Result};
use std::path::Path;
use std::sync::{Arc, LazyLock};
use std::time::Duration;
use tokio::io::{AsyncRead, AsyncReadExt, AsyncWrite, AsyncWriteExt};
use tokio::net::TcpStream;
use tokio::time::timeout;
use tokio_rustls::TlsConnector;
use url::Url;

/// How long the other side may stay silent.
pub const PATIENCE: Duration = Duration::from_secs(20);

pub trait Line: AsyncRead + AsyncWrite + Send + Unpin {}
impl<T: AsyncRead + AsyncWrite + Send + Unpin> Line for T {}

fn bad(e: impl Into<Box<dyn std::error::Error + Send + Sync>>) -> Error {
    Error::new(Other, e)
}

static TLS: LazyLock<TlsConnector> = LazyLock::new(|| {
    #[allow(unused_mut)]
    let mut roots = rustls::RootCertStore { roots: webpki_roots::TLS_SERVER_ROOTS.to_vec() };
    #[cfg(not(target_os = "macos"))]
    roots.add_parsable_certificates(rustls_native_certs::load_native_certs().certs);
    #[allow(deprecated)] // the others want a compiler for each system
    let ring = Arc::new(rustls::crypto::ring::default_provider());
    let c = rustls::ClientConfig::builder_with_provider(ring).with_safe_default_protocol_versions().expect("these versions are there");
    TlsConnector::from(Arc::new(c.with_root_certificates(roots).with_no_client_auth()))
});

/// The proxy of this computer for an address, if it has one: HTTPS_PROXY, HTTP_PROXY and NO_PROXY, as other programs read them.
fn proxy(u: &Url, env: impl Fn(&str) -> Option<String>) -> Option<Url> {
    let var = |n: &str| env(n).or_else(|| env(&n.to_lowercase())).filter(|v| !v.is_empty());
    let host = u.host_str()?.to_lowercase();
    let here = host == "localhost" || host.trim_matches(['[', ']']).parse::<std::net::IpAddr>().is_ok_and(|a| a.is_loopback());
    let left_out = |l: String| {
        l.split(',')
            .map(|n| n.trim().trim_start_matches("*.").trim_start_matches('.').to_lowercase())
            .any(|n| n == "*" || !n.is_empty() && (host == n || host.ends_with(&format!(".{n}"))))
    };
    if here || var("NO_PROXY").is_some_and(left_out) {
        return None;
    }
    let p = var(if matches!(u.scheme(), "https" | "wss") { "HTTPS_PROXY" } else { "HTTP_PROXY" })?;
    Url::parse(&if p.contains("://") { p } else { format!("http://{p}") }).ok().filter(|p| p.scheme() == "http")
}

/// Asks a proxy to lead to a server.
async fn through(p: &Url, u: &Url) -> Result<TcpStream> {
    let mut c = TcpStream::connect(&*p.socket_addrs(|| Some(80))?).await?;
    let to = format!("{}:{}", u.host_str().unwrap_or_default(), u.port_or_known_default().unwrap_or(443));
    let who = match p.username() {
        "" => String::new(),
        _ => {
            let plain = |s: &str| percent_encoding::percent_decode_str(s).decode_utf8_lossy().into_owned();
            format!("Proxy-Authorization: Basic {}\r\n", BASE64_STANDARD.encode(format!("{}:{}", plain(p.username()), plain(p.password().unwrap_or_default()))))
        }
    };
    c.write_all(format!("CONNECT {to} HTTP/1.1\r\nHost: {to}\r\n{who}\r\n").as_bytes()).await?;
    let mut head = vec![];
    while !head.ends_with(b"\r\n\r\n") {
        // A byte at a time: what comes after it belongs to the server.
        head.push(c.read_u8().await?);
        if head.len() > 8192 {
            return Err(bad("the proxy does not answer as one"));
        }
    }
    let first = String::from_utf8_lossy(&head).lines().next().unwrap_or_default().to_string();
    if first.split(' ').nth(1) == Some("200") { Ok(c) } else { Err(bad(format!("the proxy refused: {first}"))) }
}

/// Connects to the server of an address.
pub async fn line(u: &Url) -> Result<Box<dyn Line>> {
    let connect = async {
        let c = match proxy(u, |n| std::env::var(n).ok()) {
            Some(p) => through(&p, u).await?,
            None => TcpStream::connect(&*u.socket_addrs(|| None)?).await?,
        };
        c.set_nodelay(true)?;
        Ok::<Box<dyn Line>, Error>(if matches!(u.scheme(), "https" | "wss") {
            let name = u.host_str().unwrap_or_default().trim_matches(['[', ']']).to_string();
            Box::new(TLS.connect(ServerName::try_from(name).map_err(bad)?, c).await?)
        } else {
            Box::new(c)
        })
    };
    timeout(PATIENCE, connect).await?
}

/// Asks for a file. What it carries in its headers goes only to the server that was asked first.
pub async fn get(address: &Url, headers: &[(&str, &str)]) -> Result<Response<Incoming>> {
    let mut u = address.clone();
    for _ in 0..8 {
        let (mut to, line) = hyper::client::conn::http1::handshake(TokioIo::new(line(&u).await?)).await.map_err(bad)?;
        tokio::spawn(line);
        let mut r = Request::get(&u[url::Position::BeforePath..url::Position::AfterQuery]).header(header::HOST, &u[url::Position::BeforeHost..url::Position::AfterPort]);
        r = r.header(header::USER_AGENT, "openregia-video");
        if u.origin() == address.origin() {
            r = headers.iter().fold(r, |r, (k, v)| r.header(*k, *v));
        }
        let a = timeout(PATIENCE, to.send_request(r.body(Empty::<Bytes>::new()).map_err(bad)?)).await?.map_err(bad)?;
        match a.headers().get(header::LOCATION).and_then(|l| l.to_str().ok()) {
            Some(l) if a.status().is_redirection() => {
                let next = u.join(l).map_err(bad)?;
                if u.scheme() == "https" && next.scheme() != "https" {
                    return Err(bad("it leads to a place that is not safe"));
                }
                u = next;
            }
            _ => return Ok(a),
        }
    }
    Err(bad("too many redirects"))
}

/// Saves the content of an answer. With a sum, the file must be that one.
pub async fn save(mut a: Response<Incoming>, to: &Path, sum: Option<&str>) -> Result<()> {
    if a.status() != StatusCode::OK {
        return Err(bad(a.status().to_string()));
    }
    let part = to.with_added_extension("part");
    let take = async {
        let mut f = tokio::fs::File::create(&part).await?;
        let mut h = Sha256::new();
        while let Some(p) = timeout(PATIENCE, a.frame()).await? {
            // A connection that ends before the end is an error here.
            if let Ok(b) = p.map_err(bad)?.into_data() {
                h.update(&b);
                f.write_all(&b).await?;
            }
        }
        f.flush().await?;
        let got: String = h.finalize().iter().map(|b| format!("{b:02x}")).collect();
        match sum {
            Some(s) if s != got => Err(bad("the file that arrived is not the right one")),
            _ => tokio::fs::rename(&part, to).await,
        }
    };
    let done = take.await;
    if done.is_err() {
        let _ = tokio::fs::remove_file(&part).await;
    }
    done
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn when_there_is_a_proxy() {
        let u = |s: &str| Url::parse(s).unwrap();
        let env = |n: &str| match n {
            "HTTPS_PROXY" => Some("proxy.test:3128".to_string()),
            "http_proxy" => Some("http://me:a%40b@other.test".to_string()),
            "NO_PROXY" => Some("10.0.0.5, .inside.test".to_string()),
            _ => None,
        };
        let of = |s: &str| proxy(&u(s), env).map(|p| p.to_string());
        assert_eq!(of("https://radio.test/").as_deref(), Some("http://proxy.test:3128/"));
        assert_eq!(of("ws://radio.test/").as_deref(), Some("http://me:a%40b@other.test/"));
        for s in ["https://localhost:8443/", "http://127.0.0.1/", "http://[::1]/", "https://10.0.0.5/", "https://a.inside.test/", "https://inside.test/"] {
            assert_eq!(of(s), None, "{s}");
        }
        assert_eq!(proxy(&u("https://radio.test/"), |_| None), None);
    }

    #[tokio::test]
    async fn through_a_proxy() {
        let l = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
        let p = Url::parse(&format!("http://me:a%40b@{}", l.local_addr().unwrap())).unwrap();
        let server = tokio::spawn(async move {
            let (mut c, _) = l.accept().await.unwrap();
            let mut b = vec![0; 1024];
            let n = c.read(&mut b).await.unwrap();
            c.write_all(b"HTTP/1.1 200 Connection established\r\n\r\nhello").await.unwrap();
            String::from_utf8_lossy(&b[..n]).into_owned()
        });
        let mut c = through(&p, &Url::parse("wss://radio.test/a").unwrap()).await.unwrap();
        let mut b = [0; 5];
        c.read_exact(&mut b).await.unwrap();
        assert_eq!(&b, b"hello");
        let asked = server.await.unwrap();
        assert!(asked.starts_with("CONNECT radio.test:443 HTTP/1.1\r\n") && asked.contains("Basic bWU6YUBi\r\n"), "{asked}");
    }
}
