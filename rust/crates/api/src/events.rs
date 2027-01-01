//! What happens, told to the browsers as it happens.

use crate::{Answer, Ctx, full};
use base::i18n;
use bytes::Bytes;
use futures_util::FutureExt;
use futures_util::future::BoxFuture;
use http::header::{CACHE_CONTROL, CONTENT_TYPE, HeaderValue};
use http_body::Frame;
use http_body_util::{BodyExt, StreamBody};
use radio::News;
use serde::Serialize;
use std::convert::Infallible;
use std::time::Duration;
use tokio::sync::broadcast::error::RecvError;
use tokio::sync::mpsc::Sender;
use tokio::time::{Instant, interval_at};

/// The first things a page is told.
#[derive(Default)]
pub struct Hello(Vec<(&'static str, Vec<u8>)>);

impl Hello {
    pub fn say(&mut self, kind: &'static str, v: &(impl Serialize + ?Sized)) {
        if let Ok(b) = serde_json::to_vec(v) {
            self.0.push((kind, b));
        }
    }
}

fn event(lang: &str, kind: &str, b: &[u8]) -> Bytes {
    let mut out = format!("event: {kind}\ndata: ").into_bytes();
    out.extend_from_slice(&i18n::json(lang, b.to_vec()));
    out.extend_from_slice(b"\n\n");
    out.into()
}

/// Where the events of a page go.
pub struct Out {
    tx: Sender<Bytes>,
    lang: String,
}

impl Out {
    /// False: the page is not there anymore, or takes nothing.
    async fn send(&self, b: Bytes) -> bool {
        matches!(tokio::time::timeout(Duration::from_secs(15), self.tx.send(b)).await, Ok(Ok(())))
    }

    pub async fn say(&self, kind: &str, v: &(impl Serialize + ?Sized)) -> bool {
        match serde_json::to_vec(v) {
            Ok(b) => self.send(event(&self.lang, kind, &b)).await,
            Err(_) => false,
        }
    }
}

/// Who looks at what happens before it is told.
pub trait Guard: Send + 'static {
    /// Whether it may be told, and with what in it.
    fn lets<'a>(&'a mut self, n: &'a mut News) -> BoxFuture<'a, bool>;
}

struct Only<F>(F);

impl<F: Fn(&News) -> bool + Send + 'static> Guard for Only<F> {
    fn lets<'a>(&'a mut self, n: &'a mut News) -> BoxFuture<'a, bool> {
        std::future::ready((self.0)(n)).boxed()
    }
}

/// Goes on until the page is closed.
pub fn tell(c: &Ctx, station: i64, may: impl Fn(&News) -> bool + Send + 'static, hello: Hello) -> Answer {
    tell_through(c, station, Only(may), hello)
}

pub fn tell_through(c: &Ctx, station: i64, mut guard: impl Guard, hello: Hello) -> Answer {
    let mut news = c.app.bus.follow();
    flow(c, hello, move |out| async move {
        let every = Duration::from_secs(20);
        let mut beat = interval_at(Instant::now() + every, every);
        loop {
            let b = tokio::select! {
                _ = beat.tick() => event(&out.lang, "ping", b"{}"),
                n = news.recv() => match n {
                    Ok(mut n) if n.station == station => {
                        if !guard.lets(&mut n).await {
                            continue;
                        }
                        event(&out.lang, n.kind, &n.data)
                    }
                    Ok(_) | Err(RecvError::Lagged(_)) => continue,
                    Err(RecvError::Closed) => return,
                },
            };
            if !out.send(b).await {
                return;
            }
        }
    })
}

/// Events that somebody makes. Whoever makes them is stopped when the page is closed.
pub fn flow<R: Future<Output = ()> + Send + 'static>(c: &Ctx, hello: Hello, make: impl FnOnce(Out) -> R) -> Answer {
    let mut first = b"retry: 3000\n\n".to_vec();
    first.extend(event(&c.lang, "build", &serde_json::to_vec(&c.s.build)?));
    for (k, b) in &hello.0 {
        first.extend(event(&c.lang, k, b));
    }
    let (tx, mut rx) = tokio::sync::mpsc::channel::<Bytes>(16);
    let _ = tx.try_send(first.into());
    let made = make(Out { tx: tx.clone(), lang: c.lang.clone() });
    tokio::spawn(async move {
        tokio::select! {
            _ = tx.closed() => {}
            _ = made => {}
        }
    });
    let body = futures_util::stream::poll_fn(move |cx| rx.poll_recv(cx).map(|b| b.map(|b| Ok::<_, Infallible>(Frame::data(b)))));
    let mut r = crate::Response::new(full(""));
    *r.body_mut() = StreamBody::new(body).map_err(|e| match e {}).boxed_unsync();
    for (k, v) in [(CONTENT_TYPE, "text/event-stream"), (CACHE_CONTROL, "no-store")] {
        r.headers_mut().insert(k, HeaderValue::from_static(v));
    }
    r.headers_mut().insert("x-accel-buffering", HeaderValue::from_static("no"));
    Ok(r)
}
