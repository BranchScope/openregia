//! A computer of whoever makes the radio can draw and encode the live videos, see `film::far`. Here is who may do it.

use crate::engine::Engine;
use crate::{App, Noted, Result, clip, hash_token, one_line, token};
use base::flv::Codec;
use data::{Computer, Time};
use film::far::{Far, Hello};
use std::collections::BTreeMap;
use std::path::PathBuf;
use std::sync::Arc;

/// The systems there is a program for.
pub const SYSTEMS: [&str; 5] = ["windows-amd64", "darwin-arm64", "darwin-amd64", "linux-amd64", "linux-arm64"];

/// The words of the program. They travel with the welcome, so it speaks the language of the server.
const TEXTS: [&str; 12] = [
    "pc_ready",
    "pc_waiting",
    "pc_makes",
    "pc_stops",
    "pc_failed",
    "pc_lost",
    "pc_off",
    "pc_another_one",
    "pc_keep_open",
    "pc_at_login",
    "pc_at_login_yes",
    "pc_at_login_no",
];

/// The file of the program for a system. It is compressed with gzip.
pub fn computer_program(system: &str) -> Option<PathBuf> {
    let dir = crate::env("PROGRAMS_DIR", "/app/programs");
    let p = PathBuf::from(dir).join(format!("openregia-video-{system}.gz"));
    (SYSTEMS.contains(&system) && p.is_file()).then_some(p)
}

/// Gives a computer a new key: whoever has the old one cannot come in any more.
pub fn new_computer_key(c: &mut Computer) {
    c.key = token(24);
    c.key_hash = hash_token(&c.key);
}

impl App {
    /// Finds a computer by its key.
    pub async fn computer_by(&self, key: &str) -> Result<Option<Computer>> {
        if key.len() < 20 {
            return Ok(None);
        }
        let c = self.db.one::<Computer>("WHERE key_hash = $1", &[&hash_token(key)]).await?;
        Ok(c.filter(|c| !vault::locked(&c.key)))
    }

    /// The words of the program, in the language of the server.
    pub fn computer_texts(&self) -> BTreeMap<String, String> {
        TEXTS.iter().map(|k| (k.to_string(), self.t(k, &[]))).collect()
    }

    /// Writes down what a computer says of itself, and gives its name to who connects.
    pub async fn computer_here(&self, c: &mut Computer, hello: &mut Hello) -> Result<()> {
        let say = |s: &str, n| clip(&one_line(s), n).to_string();
        (c.system, c.card, c.codec) = (say(&hello.system, 40), say(&hello.card, 80), say(&hello.codec, 40));
        c.seen_at = Some(Time::now());
        hello.newer.retain(|codec, _| Codec::newer(codec).is_some());
        self.db.update(c, &["system", "card", "codec", "seen_at"]).await?;
        (hello.name, hello.id, hello.limit) = (c.name.clone(), c.id, c.upload * 1000);
        Ok(())
    }

    /// The computer went away.
    pub async fn computer_gone(&self, id: i64) {
        self.db.run("UPDATE computers SET seen_at = now() WHERE id = $1", &[&id]).await.noted("a computer that went away");
    }
}

impl Engine {
    /// The computer that is connected, if there is one.
    pub fn helper(&self) -> Option<Arc<Far>> {
        self.video()?.helper()
    }

    /// For after somebody changed or removed one.
    pub async fn computers_changed(self: &Arc<Self>, id: i64, gone: bool) {
        let Some(v) = self.video() else { return };
        if let Some(f) = v.helper().filter(|f| f.hello.id == id) {
            let c = self.app.db.get::<Computer>(id).await.ok().flatten();
            let same = |c: Computer| c.is_enabled && c.name == f.hello.name && c.upload * 1000 == f.hello.limit;
            if gone || !c.is_some_and(same) {
                f.dismiss(); // with a new name or another limit it comes back in a moment
            }
        }
        self.sync_video().await;
    }

    /// Adds what each one is doing.
    pub fn show_computers(&self, list: &mut [Computer]) {
        let Some(v) = self.video() else { return };
        let Some(f) = v.helper() else { return };
        for c in list.iter_mut().filter(|c| c.id == f.hello.id) {
            (c.online, c.up, c.down) = (true, f.got.read().kbps, f.sent.read().kbps);
            c.newer = f.codecs().into_iter().map(|c| c.id().into()).collect();
            c.newer.sort();
            for x in v.encoders().iter().filter(|x| !x.by.is_empty()) {
                let fps = if x.quality.frames > 0 { x.quality.frames as i64 } else { film::FPS };
                let codec = if x.quality.codec == Codec::H264 { String::new() } else { format!(" {}", x.quality.codec.name()) };
                c.makes.push(format!("{}p{fps}{codec}", x.quality.size.w.min(x.quality.size.h)));
            }
            c.works = c.makes.len() as i64;
        }
    }
}
