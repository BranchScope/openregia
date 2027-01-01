//! The shop of the community: themes, layouts of the video, automations, jingles and extensions made by others, all of them free. It is a
//! list on a server somewhere, read only when somebody opens its page, and every file has to be exactly the one of the list.

use crate::outside::Sum;
use crate::{App, Error, Result, said};
use data::Media;
use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::collections::BTreeMap;
use std::path::PathBuf;
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};
use url::Url;

/// What arrives as a JSON, for the pages to put where it goes.
const PAPERS: [&str; 3] = ["theme", "layout", "automation"];
const FRESH: Duration = Duration::from_secs(600);
const PATIENCE: Duration = Duration::from_secs(20);
/// Of a file, in bytes.
const LARGEST: u64 = 34 << 20;

#[derive(Clone, Debug, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct ShopFile {
    /// From where the list is.
    #[serde(skip_serializing)]
    pub path: String,
    pub size: u64,
    pub sha256: String,
}

#[derive(Clone, Debug, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct ShopItem {
    /// "theme/seaside": what it is, and its name among its own.
    pub id: String,
    pub kind: String,
    /// By language. English is always there.
    pub name: BTreeMap<String, String>,
    pub about: BTreeMap<String, String>,
    pub author: String,
    pub home: String,
    pub license: String,
    pub version: String,
    pub file: ShopFile,
    /// A picture, or a sound to listen to.
    pub preview: Option<ShopFile>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default)]
struct List {
    /// Of the way in which it is written: a newer one asks for a newer OpenRegia.
    format: i64,
    items: Vec<ShopItem>,
}

#[derive(Default)]
pub(crate) struct Shop(Mutex<Option<(Instant, Arc<Vec<ShopItem>>)>>);

/// Whether an item is written as it should be.
fn fine(x: &ShopItem) -> bool {
    let word = |s: &str| !s.is_empty() && s.len() <= 60 && s.bytes().all(|b| b.is_ascii_lowercase() || b.is_ascii_digit() || b == b'-');
    let file = |f: &ShopFile| f.sha256.len() == 64 && f.size <= LARGEST && !f.path.is_empty();
    let id = x.id.split_once('/').is_some_and(|(k, n)| k == x.kind && word(n));
    let kind = PAPERS.contains(&&*x.kind) || matches!(&*x.kind, "jingle" | "extension");
    id && kind && x.name.contains_key("en") && file(&x.file) && x.preview.as_ref().is_none_or(file) && (x.home.is_empty() || x.home.starts_with("https://"))
}

/// Downloaded, and gone when it is no longer needed.
pub struct Fetched(pub PathBuf);

impl Drop for Fetched {
    fn drop(&mut self) {
        let _ = std::fs::remove_file(&self.0);
    }
}

impl App {
    fn shop_address(&self) -> Result<Url> {
        Url::parse(&self.cfg.shop).map_err(|_| said!("the_shop_is_closed"))
    }

    /// What there is. `again`: even if it was just read.
    pub async fn shop(&self, again: bool) -> Result<Arc<Vec<ShopItem>>> {
        if let Some((at, l)) = &*self.shop.0.lock().unwrap()
            && !again
            && at.elapsed() < FRESH
        {
            return Ok(l.clone());
        }
        self.may_leave()?;
        let r = self.http.near.get(self.shop_address()?).timeout(PATIENCE).send().await.and_then(|r| r.error_for_status());
        let b = crate::outside::body(r.map_err(|_| said!("the_shop_does_not_answer"))?, 4 << 20).await?;
        let l: List = serde_json::from_slice(&b).map_err(|_| said!("the_shop_does_not_answer"))?;
        if l.format > 1 {
            return Err(said!("the_shop_asks_for_a_newer_openregia"));
        }
        let l = Arc::new(l.items.into_iter().filter(fine).collect::<Vec<_>>());
        *self.shop.0.lock().unwrap() = Some((Instant::now(), l.clone()));
        Ok(l)
    }

    pub async fn shop_item(&self, id: &str) -> Result<ShopItem> {
        self.shop(false).await?.iter().find(|x| x.id == id).cloned().ok_or(Error::Missing)
    }

    /// Downloads one of its files, only if it is exactly the one of the list.
    pub async fn shop_file(&self, f: &ShopFile) -> Result<Fetched> {
        self.may_leave()?;
        let from = self.shop_address()?.join(&f.path).map_err(|_| Error::Missing)?;
        let end = f.path.rsplit_once('.').map_or(String::new(), |(_, e)| format!(".{e}"));
        let to = Fetched(self.tmp(if end.len() <= 5 && !end.contains('/') { &end } else { "" }));
        self.download(from.as_str(), &to.0, Sum::Sha256(&f.sha256), f.size, &|_| ()).await.map_err(|_| said!("this_file_did_not_arrive_whole"))?;
        Ok(to)
    }

    /// A theme, a layout or an automation.
    pub async fn shop_paper(&self, x: &ShopItem) -> Result<Value> {
        if !PAPERS.contains(&&*x.kind) || x.file.size > 256 << 10 {
            return Err(Error::Missing);
        }
        let f = self.shop_file(&x.file).await?;
        serde_json::from_slice(&tokio::fs::read(&f.0).await?).map_err(|_| said!("this_file_did_not_arrive_whole"))
    }

    /// Puts a jingle among the music, in a folder of its own. Taken twice it stays one, and it never covers a file of the station.
    pub async fn shop_jingle(&self, storage: i64, x: &ShopItem) -> Result<Media> {
        if x.kind != "jingle" {
            return Err(Error::Missing);
        }
        let f = self.shop_file(&x.file).await?;
        let end = x.file.path.rsplit_once('.').map_or("mp3", |(_, e)| e);
        let name = x.id.rsplit_once('/').map_or(&*x.id, |(_, n)| n);
        let to = format!("Jingles/{name}.{end}");
        if let Some(m) = self.db.one::<Media>("WHERE storage_id = $1 AND path = $2", &[&storage, &to]).await?
            && m.size == x.file.size as i64
        {
            return Ok(m);
        }
        let to = crate::media::free_name(&self.driver(storage).await?, &to).await?;
        self.store_upload(storage, &to, &f.0).await
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn what_is_in_the_shop_is_looked_at() {
        let file = ShopFile { path: "theme/sea/item.json".into(), size: 300, sha256: "a".repeat(64) };
        let good =
            ShopItem { id: "theme/sea".into(), kind: "theme".into(), name: [("en".to_string(), "Sea".to_string())].into(), file: file.clone(), ..Default::default() };
        assert!(fine(&good));
        let but = |f: &dyn Fn(&mut ShopItem)| {
            let mut x = good.clone();
            f(&mut x);
            fine(&x)
        };
        assert!(!but(&|x| x.id = "theme/../sea".into()) && !but(&|x| x.id = "jingle/sea".into()) && !but(&|x| x.name.clear()));
        assert!(!but(&|x| x.kind = "program".into()) && !but(&|x| x.file.sha256.clear()) && !but(&|x| x.home = "javascript:1".into()));
        assert!(!but(&|x| x.preview = Some(ShopFile { size: LARGEST + 1, ..file.clone() })));
    }
}
