use bytes::Bytes;
use serde::Serialize;
use tokio::sync::broadcast;

/// What travels to the browsers that are connected.
#[derive(Clone, Debug)]
pub struct News {
    pub station: i64,
    pub kind: &'static str,
    /// JSON.
    pub data: Bytes,
    /// People who are not signed in may see it.
    pub public: bool,
}

pub struct Bus(broadcast::Sender<News>);

impl Default for Bus {
    fn default() -> Self {
        Bus(broadcast::channel(256).0) // a browser that is stuck loses the oldest, and slows nobody down
    }
}

impl Bus {
    pub fn follow(&self) -> broadcast::Receiver<News> {
        self.0.subscribe()
    }

    pub fn tell(&self, station: i64, kind: &'static str, data: &(impl Serialize + ?Sized), public: bool) {
        if self.0.receiver_count() > 0
            && let Ok(b) = serde_json::to_vec(data)
        {
            let _ = self.0.send(News { station, kind, data: b.into(), public });
        }
    }
}
