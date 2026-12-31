//! What happens, told to the browsers as it happens.

use crate::{Answer, Ctx, full};
use base::i18n;
use bytes::Bytes;
use http::header::{CACHE_CONTROL, CONTENT_TYPE, HeaderValue};
use http_body::Frame;
use http_body_util::{BodyExt, StreamBody};
use radio::News;
use serde::Serialize;
use std::convert::Infallible;
use std::time::Duration;
use tokio::sync::broadcast::error::RecvError;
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

/// Goes on until the page is closed.
pub fn tell(c: &Ctx, station: i64, may: impl Fn(&News) -> bool + Send + Sync + 'static, hello: Hello) -> Answer {
    let mut news = c.app.bus.follow();
    let lang = c.lang.clone();
    let mut first = b"retry: 3000\n\n".to_vec();
    first.extend(event(&lang, "build", &serde_json::to_vec(&c.s.build)?));
    for (k, b) in &hello.0 {
        first.extend(event(&lang, k, b));
    }
    let (tx, mut rx) = tokio::sync::mpsc::channel::<Bytes>(16);
    let _ = tx.try_send(first.into());
    tokio::spawn(async move {
        let every = Duration::from_secs(20);
        let mut beat = interval_at(Instant::now() + every, every);
        loop {
            let b = tokio::select! {
                _ = tx.closed() => return,
                _ = beat.tick() => event(&lang, "ping", b"{}"),
                n = news.recv() => match n {
                    Ok(n) if n.station == station && may(&n) => event(&lang, n.kind, &n.data),
                    Ok(_) | Err(RecvError::Lagged(_)) => continue,
                    Err(RecvError::Closed) => return,
                },
            };
            // A page that takes nothing for this long is not there anymore.
            if !matches!(tokio::time::timeout(Duration::from_secs(15), tx.send(b)).await, Ok(Ok(()))) {
                return;
            }
        }
    });
    let flow = futures_util::stream::poll_fn(move |cx| rx.poll_recv(cx).map(|b| b.map(|b| Ok::<_, Infallible>(Frame::data(b)))));
    let mut r = crate::Response::new(full(""));
    *r.body_mut() = StreamBody::new(flow).map_err(|e| match e {}).boxed_unsync();
    for (k, v) in [(CONTENT_TYPE, "text/event-stream"), (CACHE_CONTROL, "no-store")] {
        r.headers_mut().insert(k, HeaderValue::from_static(v));
    }
    r.headers_mut().insert("x-accel-buffering", HeaderValue::from_static("no"));
    Ok(r)
}
