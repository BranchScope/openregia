//! Make-believe services for the tests.

use serde_json::{Value, json};
use std::sync::Arc;
use std::time::Duration;
use tokio::io::{AsyncBufReadExt, AsyncReadExt, AsyncWriteExt, BufReader};
use tokio::net::TcpListener;
use tokio::sync::mpsc::{UnboundedReceiver, UnboundedSender};
use tokio::time::{sleep, timeout};

/// What was asked, and with what.
pub type Asked = (String, Value);

/// OpenRegia, a station at `/sound` and whatever else answers over HTTP. It writes down what it is asked, and says where it is.
pub async fn web(note: UnboundedSender<Asked>, sound: Vec<u8>, answer: impl Fn(&str) -> Vec<u8> + Send + Sync + 'static) -> String {
    let web = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let at = format!("http://{}", web.local_addr().unwrap());
    let all = Arc::new((note, sound, answer));
    tokio::spawn(async move {
        while let Ok((c, _)) = web.accept().await {
            let all = all.clone();
            tokio::spawn(async move {
                let mut c = BufReader::new(c);
                loop {
                    let (mut first, mut long) = (String::new(), 0);
                    if c.read_line(&mut first).await.unwrap_or(0) == 0 {
                        return;
                    }
                    loop {
                        let mut l = String::new();
                        c.read_line(&mut l).await.unwrap();
                        if l.trim().is_empty() {
                            break;
                        }
                        if let Some(v) = l.to_lowercase().strip_prefix("content-length:") {
                            long = v.trim().parse().unwrap();
                        }
                    }
                    let mut b = vec![0; long];
                    c.read_exact(&mut b).await.unwrap();
                    let what = first.rsplit_once(' ').unwrap().0.to_string();
                    if what == "GET /sound" {
                        let _ = c.write_all(b"HTTP/1.1 200 OK\r\n\r\n").await;
                        while c.write_all(&all.1).await.is_ok() {
                            sleep(Duration::from_millis(100)).await;
                        }
                        return;
                    }
                    let said = if what == "POST /api/bots/command" { json!({"text": "done"}).to_string().into() } else { all.2(&what) };
                    let _ = all.0.send((what, serde_json::from_slice(&b).unwrap_or_default()));
                    let head = format!("HTTP/1.1 200 OK\r\ncontent-length: {}\r\n\r\n", said.len());
                    let _ = c.write_all(&[head.as_bytes(), &said].concat()).await;
                }
            });
        }
    });
    at
}

/// The next request of a kind, whatever comes before.
pub async fn wait(asked: &mut UnboundedReceiver<Asked>, what: &str) -> Value {
    let all = async {
        loop {
            let (w, v) = asked.recv().await.unwrap();
            if w == what {
                return v;
            }
        }
    };
    timeout(Duration::from_secs(20), all).await.unwrap_or_else(|_| panic!("nobody asked for {what}"))
}

pub async fn until(what: &str, ok: impl Fn() -> bool) {
    for _ in 0..400 {
        if ok() {
            return;
        }
        sleep(Duration::from_millis(50)).await;
    }
    panic!("it never came: {what}");
}
