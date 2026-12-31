//! What this program asks to the outside: a few files, and one long conversation with the server.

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
use tokio::io::{AsyncRead, AsyncWrite, AsyncWriteExt};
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

/// Connects to the server of an address.
pub async fn line(u: &Url) -> Result<Box<dyn Line>> {
    let connect = async {
        let at = u.socket_addrs(|| None)?;
        let c = TcpStream::connect(&*at).await?;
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
