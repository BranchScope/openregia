//! Files on their way in. They come in parts, so that a large upload is not lost when the connection drops: it goes on from where it was.

use crate::{Answer, Ctx, Fault, bad, fault};
use http_body_util::BodyExt;
use std::collections::HashSet;
use std::path::PathBuf;
use std::sync::{LazyLock, Mutex};
use store::Drive;
use tokio::io::AsyncWriteExt;

const MOST: u64 = 4 << 30;
const OFFSET: http::HeaderName = http::HeaderName::from_static("x-upload-offset");

/// The parts being written now.
static BUSY: LazyLock<Mutex<HashSet<PathBuf>>> = LazyLock::new(Default::default);

struct Busy(PathBuf);

impl Drop for Busy {
    fn drop(&mut self) {
        BUSY.lock().unwrap().remove(&self.0);
    }
}

/// Adds a part to a file. The path comes back only when the file is complete, and whoever gets it removes it.
pub async fn part(c: &Ctx) -> Result<Option<PathBuf>, Fault> {
    part_of(c, &c.me().id.to_string(), MOST).await
}

pub fn good_id(id: &str) -> bool {
    (8..=64).contains(&id.len()) && id.bytes().all(|b| b.is_ascii_alphanumeric() || b == b'-')
}

/// The same, for whoever is not a person.
pub async fn part_of(c: &Ctx, who: &str, most: u64) -> Result<Option<PathBuf>, Fault> {
    let id = c.q("id");
    if !good_id(&id) {
        return Err(bad("invalid_upload"));
    }
    let from: u64 = c.q("offset").parse().unwrap_or(0);
    let total = c.q("total").parse::<u64>().ok().filter(|t| (1..=most).contains(t)).ok_or_else(|| bad("the_file_is_empty_or_larger"))?;
    let p = c.app.path("uploads").join(format!("{who}-{id}"));
    if !BUSY.lock().unwrap().insert(p.clone()) {
        return Err(fault(409, "this_part_is_already_arriving"));
    }
    let _busy = Busy(p.clone());
    let have = tokio::fs::metadata(&p).await.map_or(0, |m| m.len());
    if from != have {
        if from != 0 {
            c.set(OFFSET, &have.to_string()); // the browser starts again from the right point
            return Err(Fault { tag: "resume".into(), ..fault(409, "resuming_the_upload") });
        }
        let _ = tokio::fs::remove_file(&p).await;
    }
    if !c.app.has_room(total.saturating_sub(from)) {
        // Found at once, not after an hour of upload, and the database needs room to write too.
        let _ = tokio::fs::remove_file(&p).await;
        // Otherwise the browser sees a connection that drops, and tries again.
        let (mut body, mut n) = (c.take_body().unwrap_or_else(crate::empty), 0);
        while n < 64 << 20
            && let Some(Ok(part)) = body.frame().await
        {
            n += part.data_ref().map_or(0, |b| b.len());
        }
        return Err(bad("the_disk_is_full"));
    }
    let mut f = tokio::fs::OpenOptions::new().create(true).append(true).open(&p).await?;
    let mut n = from;
    let mut body = c.take_body().unwrap_or_else(crate::empty);
    let mut cut = false;
    while let Some(part) = body.frame().await {
        let Ok(part) = part else {
            cut = true;
            break;
        };
        if let Some(b) = part.data_ref() {
            n += b.len() as u64;
            if n > total {
                break;
            }
            f.write_all(b).await?;
        }
    }
    f.flush().await?;
    drop(f);
    if cut {
        return Err(bad("the_connection_dropped_during_the_upload"));
    }
    if n > total {
        let _ = tokio::fs::remove_file(&p).await;
        return Err(bad("the_file_received_is_larger"));
    }
    if n < total {
        c.set(OFFSET, &n.to_string());
        return Ok(None);
    }
    Ok(Some(p))
}

impl Ctx {
    pub fn not_done(&self) -> Answer {
        self.json(&serde_json::json!({"done": false}))
    }

    /// A picture that somebody sent.
    pub async fn picture_in(&self) -> Result<bytes::Bytes, Fault> {
        self.bytes(25 << 20).await.map_err(|_| bad("the_image_cant_be_read_use"))
    }

    /// The name of a file that somebody sent, if it is one of sound.
    pub fn sound_name(&self) -> Result<String, Fault> {
        let name = radio::safe_name(radio::base_name(&self.q("name").replace('\\', "/")));
        if files::is_audio(&name) { Ok(name) } else { Err(radio::said!("name_isnt_a_supported_audio_file", "name" = name).into()) }
    }

    /// A file of a storage, to be heard here or saved.
    pub async fn give(&self, d: &Drive, path: &str, name: &str, kind: &str, save: bool) -> Answer {
        let mut r = crate::send::stored(&self.head.headers, d, path, kind).await?;
        if save {
            r.headers_mut().insert(http::header::CONTENT_DISPOSITION, crate::send::save_as(name).parse().map_err(|_| bad("invalid_data"))?);
        }
        Ok(r)
    }
}
