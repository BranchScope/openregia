//! How the programs of this computer reach the server: this door adds the key, which stays out of their command lines.

use crate::net;
use bytes::Bytes;
use film::far::{HEADER, PATH};
use http::{Request, Response, StatusCode, header};
use http_body_util::{Either, Full};
use hyper::body::Incoming;
use hyper::service::service_fn;
use hyper_util::rt::TokioIo;
use std::convert::Infallible;
use std::io::{Read, Result, Write};
use std::net::{TcpListener as Listener, TcpStream};
use std::path::Path;
use std::sync::Arc;
use std::time::Duration;
use tokio::net::TcpListener;
use tokio::task::JoinHandle;
use url::Url;

/// What it says to whoever has nothing to ask.
pub const ITSELF: &str = "openregia-video";

pub struct Door {
    server: Arc<Url>,
    key: Arc<str>,
    at: String, // http://127.0.0.1:port/secret/
    here: Option<JoinHandle<()>>,
}

type Body = Either<Incoming, Full<Bytes>>;

impl Door {
    /// None: this program is already running for the same station.
    pub fn open(server: Url, key: &str) -> Option<Door> {
        let mut d = Door { server: Arc::new(server), key: key.into(), at: String::new(), here: None };
        let port = 41000 + (fnv(key.as_bytes()) % 2000) as u16;
        let l = match Listener::bind(("127.0.0.1", port)) {
            Ok(l) => l,
            Err(_) if who(port).is_ok_and(|w| w.ends_with(ITSELF)) => return None,
            Err(_) => match Listener::bind("127.0.0.1:0") {
                Ok(l) => l,
                Err(_) => return Some(d), // no films, then
            },
        };
        let _ = l.set_nonblocking(true);
        let (Ok(at), Ok(l)) = (l.local_addr(), TcpListener::from_std(l)) else { return Some(d) };
        let secret: String = (0..32).map(|_| rand::random_range(b'a'..=b'z') as char).collect();
        d.at = format!("http://{at}/{secret}/");
        let (server, key, secret): (_, _, Arc<str>) = (d.server.clone(), d.key.clone(), format!("/{secret}/").into());
        d.here = Some(tokio::spawn(async move {
            loop {
                let Ok((c, _)) = l.accept().await else { continue };
                let (server, key, secret) = (server.clone(), key.clone(), secret.clone());
                let pass = service_fn(move |r| pass(server.clone(), key.clone(), secret.clone(), r));
                tokio::spawn(hyper::server::conn::http1::Builder::new().serve_connection(TokioIo::new(c), pass));
            }
        }));
        Some(d)
    }

    /// Where a film can be read from.
    pub fn film(&self) -> impl Fn(&str) -> String + Send + 'static {
        let at = self.at.clone();
        move |name| format!("{at}{name}")
    }

    /// Saves something of the server.
    pub async fn get(&self, what: &str, to: &Path) -> Result<()> {
        net::save(net::get(&under(&self.server, what), &[(HEADER, &self.key)]).await?, to, None).await
    }

    /// The next one that starts looks here to know whether it is alone.
    pub async fn close(&mut self) {
        if let Some(h) = self.here.take() {
            h.abort();
            let _ = h.await;
        }
    }
}

/// An address of the server for the computers. The server may have a path of its own.
pub fn under(server: &Url, what: &str) -> Url {
    let mut u = server.clone();
    u.set_path(&format!("{}{PATH}{what}", server.path().trim_end_matches('/')));
    u.set_query(None);
    u
}

async fn pass(server: Arc<Url>, key: Arc<str>, secret: Arc<str>, r: Request<Incoming>) -> std::result::Result<Response<Body>, Infallible> {
    let Some(name) = r.uri().path().strip_prefix(&*secret).filter(|n| !n.contains('/')) else {
        return Ok(Response::new(Either::Right(Full::from(ITSELF))));
    };
    let mut headers = vec![(HEADER, &*key)];
    if let Some(range) = r.headers().get(header::RANGE).and_then(|v| v.to_str().ok()) {
        headers.push(("range", range));
    }
    Ok(match net::get(&under(&server, &format!("/clip/{name}")), &headers).await {
        Ok(mut a) => {
            a.headers_mut().remove(header::CONNECTION);
            a.headers_mut().remove(header::TRANSFER_ENCODING);
            a.map(Either::Left)
        }
        Err(_) => {
            let mut a = Response::new(Either::Right(Full::default()));
            *a.status_mut() = StatusCode::BAD_GATEWAY;
            a
        }
    })
}

/// Asks who is behind a port of this computer.
fn who(port: u16) -> Result<String> {
    let mut c = TcpStream::connect(("127.0.0.1", port))?;
    c.set_read_timeout(Some(Duration::from_secs(2)))?;
    c.write_all(b"GET / HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n")?;
    let mut b = vec![];
    c.take(2000).read_to_end(&mut b)?;
    Ok(String::from_utf8_lossy(&b).trim_end().into())
}

fn fnv(b: &[u8]) -> u32 {
    b.iter().fold(0x811c_9dc5, |h, x| (h ^ *x as u32).wrapping_mul(0x0100_0193))
}

#[cfg(test)]
mod tests {
    use super::*;
    use http_body_util::BodyExt;

    /// The films pass from here: the program that reads them asks this computer, and this computer asks the server with the key.
    #[tokio::test]
    async fn films_come_through() {
        let far = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let at = format!("http://{}", far.local_addr().unwrap());
        tokio::spawn(async move {
            while let Ok((c, _)) = far.accept().await {
                let tell = service_fn(|r: Request<Incoming>| async move {
                    let h = |n: &str| r.headers().get(n).and_then(|v| v.to_str().ok()).unwrap_or_default().to_string();
                    Ok::<_, Infallible>(Response::new(Full::<Bytes>::from(format!("{} {} {}", r.uri().path(), h(HEADER), h("range")))))
                });
                tokio::spawn(hyper::server::conn::http1::Builder::new().serve_connection(TokioIo::new(c), tell));
            }
        });
        for (path, want) in [("", "/api/computer/clip/film"), ("/", "/api/computer/clip/film"), ("/radio", "/radio/api/computer/clip/film")] {
            let key = format!("a-key{path}");
            let mut d = Door::open(Url::parse(&format!("{at}{path}")).unwrap(), &key).unwrap();
            let ask = async |to: &str| {
                let a = net::get(&Url::parse(to).unwrap(), &[("range", "bytes=5-")]).await.unwrap();
                String::from_utf8(a.into_body().collect().await.unwrap().to_bytes().to_vec()).unwrap()
            };
            assert_eq!(ask(&d.film()("film")).await, format!("{want} {key} bytes=5-"));
            let port = Url::parse(&d.film()("")).unwrap().port().unwrap();
            assert_eq!(ask(&format!("http://127.0.0.1:{port}/film")).await, ITSELF, "without the secret");
            let (same, other) = (d.server.clone(), tokio::task::spawn_blocking(move || who(port)).await.unwrap().unwrap());
            assert!(other.ends_with(ITSELF) && *same == *d.server);
            d.close().await;
            assert!(who(port).is_err());
        }
        assert_eq!(fnv(b"foobar"), 0xbf9c_f968);
    }
}
