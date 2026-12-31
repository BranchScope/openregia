//! Connections that stay open in both directions, from the pages of the studio.

use crate::{Answer, Ctx, Response, empty, plain};
use bytes::Bytes;
use futures_util::stream::{SplitSink, SplitStream};
use futures_util::{SinkExt, StreamExt};
use http::StatusCode;
use http::header::{CONNECTION, HeaderValue, SEC_WEBSOCKET_ACCEPT, UPGRADE};
use hyper::upgrade::{OnUpgrade, Upgraded};
use hyper_util::rt::TokioIo;
use serde::Serialize;
use serde::de::DeserializeOwned;
use std::sync::Arc;
use std::time::Duration;
use tokio::sync::Mutex;
use tokio::time::timeout;
use tokio_tungstenite::WebSocketStream;
use tokio_tungstenite::tungstenite::Message;
use tokio_tungstenite::tungstenite::handshake::derive_accept_key;
use tokio_tungstenite::tungstenite::protocol::frame::coding::CloseCode;
use tokio_tungstenite::tungstenite::protocol::{CloseFrame, Role, WebSocketConfig};

type Line = WebSocketStream<TokioIo<Upgraded>>;

/// What they say.
pub struct Ear(SplitStream<Line>);

/// What they are told.
#[derive(Clone)]
pub struct Mouth(Arc<Mutex<SplitSink<Line, Message>>>);

pub enum Said {
    Text(Bytes),
    Sound(Bytes),
}

/// Opens the connection, and goes on by itself. Nothing of what they send is longer than `most`.
pub fn open<F, R>(mut c: Ctx, most: usize, talk: F) -> Answer
where
    F: FnOnce(Ctx, Ear, Mouth) -> R + Send + 'static,
    R: Future<Output = ()> + Send + 'static,
{
    let has = |name: &str, what: &str| c.header(name).split(',').any(|v| v.trim().eq_ignore_ascii_case(what));
    if !has("connection", "upgrade") || !has("upgrade", "websocket") || c.header("sec-websocket-version") != "13" {
        let mut r = plain(426, "this address speaks WebSocket");
        r.headers_mut().insert(UPGRADE, HeaderValue::from_static("websocket"));
        return Ok(r);
    }
    // No other site can open one in the name of whoever is reading it.
    let from = c.header("origin");
    if !from.is_empty() {
        let theirs = url::Url::parse(from).ok().map(|u| u[url::Position::BeforeHost..url::Position::AfterPort].to_lowercase());
        if theirs.is_none_or(|h| h != crate::host(&c.head).to_lowercase()) {
            return Ok(plain(403, "the request comes from another site"));
        }
    }
    let key = derive_accept_key(c.header("sec-websocket-key").as_bytes());
    let Some(up) = c.head.extensions.remove::<OnUpgrade>() else { return Ok(plain(426, "this connection cannot change protocol")) };
    tokio::spawn(async move {
        let Ok(line) = up.await else { return };
        let limits = WebSocketConfig::default().max_message_size(Some(most)).max_frame_size(Some(most));
        let (to, from) = WebSocketStream::from_raw_socket(TokioIo::new(line), Role::Server, Some(limits)).await.split();
        talk(c, Ear(from), Mouth(Arc::new(Mutex::new(to)))).await;
    });
    let mut r = Response::new(empty());
    *r.status_mut() = StatusCode::SWITCHING_PROTOCOLS;
    let h = r.headers_mut();
    h.insert(CONNECTION, HeaderValue::from_static("Upgrade"));
    h.insert(UPGRADE, HeaderValue::from_static("websocket"));
    h.insert(SEC_WEBSOCKET_ACCEPT, HeaderValue::from_str(&key).expect("base64"));
    Ok(r)
}

impl Ear {
    /// None: they are gone.
    pub async fn next(&mut self) -> Option<Said> {
        loop {
            if let Some(said) = self.sign().await? {
                return Some(said);
            }
        }
    }

    /// The same, for who has to know that they are still there: they may answer without saying anything.
    pub async fn sign(&mut self) -> Option<Option<Said>> {
        Some(match self.0.next().await?.ok()? {
            Message::Text(t) => Some(Said::Text(t.into())),
            Message::Binary(b) => Some(Said::Sound(b)),
            Message::Close(_) => return None,
            _ => None,
        })
    }

    /// The first message, which says who they are: so passwords are neither in the address nor in the logs.
    pub async fn first<T: DeserializeOwned>(&mut self) -> Option<T> {
        match timeout(Duration::from_secs(15), self.next()).await.ok()?? {
            Said::Text(b) => serde_json::from_slice(&b).ok(),
            _ => None,
        }
    }
}

impl Mouth {
    async fn put(&self, m: Message) -> bool {
        timeout(Duration::from_secs(10), async { self.0.lock().await.send(m).await }).await.is_ok_and(|r| r.is_ok())
    }

    /// False: they cannot be reached any more.
    pub async fn tell(&self, v: &(impl Serialize + ?Sized)) -> bool {
        self.put(Message::text(serde_json::to_string(v).unwrap_or_default())).await
    }

    pub async fn text(&self, s: String) -> bool {
        self.put(Message::text(s)).await
    }

    pub async fn sound(&self, b: Bytes) -> bool {
        self.put(Message::binary(b)).await
    }

    /// Proxies close the connections where nothing passes.
    pub async fn ping(&self) -> bool {
        self.put(Message::Ping(Bytes::new())).await
    }

    /// Says goodbye. `refused`: they cannot come in.
    pub async fn close(&self, refused: bool) {
        self.bye(if refused { CloseCode::Policy } else { CloseCode::Normal }, "").await;
    }

    /// Says goodbye, and why.
    pub async fn close_saying(&self, why: &'static str) {
        self.bye(CloseCode::Normal, why).await;
    }

    async fn bye(&self, code: CloseCode, why: &'static str) {
        self.put(Message::Close(Some(CloseFrame { code, reason: why.into() }))).await;
    }
}
