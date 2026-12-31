//! Uploading music with an SFTP program. Each user sees only the folder of their own station.

use crate::Server;
use data::{SftpUser, StorageLocation};
use radio::{App, Error, check_password, net_of};
use std::path::PathBuf;
use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering};
use std::time::Duration;
use store::{Door, PublicKey, Room, SftpServer, public_key};
use tokio::net::TcpListener;

struct Who {
    s: Arc<Server>,
    net: String,
}

impl Who {
    async fn user(&self, name: &str) -> Option<SftpUser> {
        if self.s.app.passive() {
            return None;
        }
        self.s.app.db.one::<SftpUser>("WHERE username = $1", &[&name]).await.ok()?
    }

    async fn room(&self, u: SftpUser) -> Option<Room> {
        let st = self.s.app.engine(u.station_id).st();
        let l = self.s.app.db.get::<StorageLocation>(st.media_storage_id).await.ok()?.filter(|l| l.adapter == "local");
        let Some(l) = l else {
            tracing::warn!(station = st.short_name, "SFTP: the station's storage isn't local");
            return None;
        };
        let soon = Arc::new(Soon { app: self.s.app.clone(), storage: l.id, turn: AtomicU64::new(0) });
        Some(Room { folder: PathBuf::from(l.path), changed: Arc::new(move || soon.touch()) })
    }
}

impl Door for Who {
    async fn password(&self, user: &str, password: &str) -> Option<Room> {
        if !self.s.limit.allow(&format!("sftp|{}", self.net), 15, Duration::from_secs(60)) {
            return None;
        }
        let u = self.user(user).await.filter(|u| !u.password_hash.is_empty())?;
        if !check_password(&u.password_hash, password).await {
            return None;
        }
        self.room(u).await
    }

    async fn key(&self, user: &str, key: &PublicKey) -> Option<Room> {
        let u = self.user(user).await?;
        if !u.public_keys.lines().filter_map(public_key).any(|k| k.key_data() == key.key_data()) {
            return None;
        }
        self.room(u).await
    }
}

/// Many changes, one look at the folder.
struct Soon {
    app: Arc<App>,
    storage: i64,
    turn: AtomicU64,
}

impl Soon {
    fn touch(self: &Arc<Self>) {
        let (me, turn) = (self.clone(), self.turn.fetch_add(1, Ordering::Relaxed) + 1);
        tokio::spawn(async move {
            loop {
                tokio::time::sleep(Duration::from_secs(4)).await;
                if me.turn.load(Ordering::Relaxed) != turn {
                    return;
                }
                // Files that are still fresh are picked up at the next round, otherwise they would be left out until the periodic scan.
                match me.app.sync_storage(me.storage, false).await {
                    Ok(r) if r.fresh > 0 => {}
                    Err(Error::Said(m)) if m.id == "a_scan_is_already_running" => {}
                    _ => return,
                }
            }
        });
    }
}

pub async fn sftp(s: Arc<Server>, l: TcpListener) -> Result<(), String> {
    let server = Arc::new(SftpServer::new(&s.app.path("keys").join("ssh_host_ed25519"))?);
    loop {
        let Ok((c, from)) = l.accept().await else {
            tokio::time::sleep(Duration::from_millis(100)).await;
            continue;
        };
        let who = Arc::new(Who { s: s.clone(), net: net_of(&from.ip().to_canonical().to_string()) });
        let server = server.clone();
        tokio::spawn(async move { server.serve(c, who).await });
    }
}
