//! The calls of Telegram and Discord are the job of another program (the `bots` folder), in its own optional container.
//! It asks for work every two seconds and says how things are going. The two share a secret, in a volume only they see.

use crate::App;
use data::Time;
use std::path::Path;
use std::sync::Mutex;

#[derive(Default)]
struct Known {
    token: String,
    seen: Time,
}

#[derive(Default)]
pub struct Bots(Mutex<Known>);

impl Bots {
    pub fn token(&self) -> String {
        self.0.lock().unwrap().token.clone()
    }

    /// Whether a request comes from the program of the bots.
    pub fn allowed(&self, token: &str) -> bool {
        let k = self.0.lock().unwrap();
        !k.token.is_empty() && crate::same(token, &k.token)
    }
}

impl App {
    /// Prepares the secret, if the volume shared with the bots is there.
    pub(crate) fn start_bots(&self) {
        let dir = crate::env("BOTS_DIR", "/bots");
        if !Path::new(&dir).is_dir() {
            return;
        }
        let p = Path::new(&dir).join("token");
        let mut token = std::fs::read_to_string(&p).unwrap_or_default().trim().to_string();
        if token.len() < 32 {
            token = hex::encode(vault::random::<32>());
            if let Err(e) = data_file(&p, token.as_bytes()) {
                tracing::warn!(err = %e, "the bots cannot be used");
                return;
            }
        }
        self.bots.0.lock().unwrap().token = token;
    }

    /// Whether that program is running.
    pub fn bots_on(&self) -> bool {
        self.bots.0.lock().unwrap().seen.ago() < 15.0
    }

    pub fn bots_seen(&self) {
        self.bots.0.lock().unwrap().seen = Time::now();
    }
}

/// A file that only we read.
pub(crate) fn data_file(p: &Path, b: &[u8]) -> std::io::Result<()> {
    use std::io::Write;
    use std::os::unix::fs::OpenOptionsExt;
    std::fs::OpenOptions::new().create(true).write(true).truncate(true).mode(0o600).open(p)?.write_all(b)
}
