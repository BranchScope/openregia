//! The pictures of a station.

use crate::{App, slug};
use data::Station;
use std::collections::HashSet;
use std::path::{Path, PathBuf};
use std::time::Duration;

pub const BRANDS: [&str; 4] = ["logo", "background", "default_art", "app_icon"];

async fn copy(from: &Path, to: &Path) {
    if !tokio::fs::try_exists(from).await.unwrap_or(false) {
        return; // there is no such picture
    }
    if let Some(d) = to.parent() {
        let _ = tokio::fs::create_dir_all(d).await;
    }
    if let Err(e) = tokio::fs::copy(from, to).await {
        tracing::warn!(err = %e, "picture not copied");
    }
}

fn pictures(folder: &Path) -> Vec<PathBuf> {
    std::fs::read_dir(folder).into_iter().flatten().flatten().map(|f| f.path()).filter(|p| p.extension().is_some_and(|e| e == "webp")).collect()
}

fn id_of(p: &Path) -> String {
    p.file_stem().unwrap_or_default().to_string_lossy().into_owned()
}

impl App {
    /// Where the logo, the background and the default cover of a station are.
    pub fn brand_path(&self, st: &Station, kind: &str) -> PathBuf {
        let ext = if kind == "logo" || kind == "app_icon" { "png" } else { "jpg" };
        self.path("branding").join(format!("{}-{}-{kind}.{ext}", slug(&st.short_name), st.id))
    }

    fn pictures_folder(&self, station: i64) -> PathBuf {
        self.path("branding/pictures").join(station.to_string())
    }

    /// Where a picture used by the themes of a station is.
    pub fn picture_path(&self, station: i64, id: &str) -> PathBuf {
        self.pictures_folder(station).join(format!("{id}.webp"))
    }

    /// Keeps the pictures of a station when its address changes.
    pub async fn rename_branding(&self, old: &Station, new: &Station) {
        for k in BRANDS {
            let _ = tokio::fs::rename(self.brand_path(old, k), self.brand_path(new, k)).await;
        }
    }

    /// Gives a copied station its own pictures: the page of the original can change without touching it.
    pub(crate) async fn copy_branding(&self, from: &Station, to: &Station) {
        for k in BRANDS {
            copy(&self.brand_path(from, k), &self.brand_path(to, k)).await;
        }
        for f in pictures(&self.pictures_folder(from.id)) {
            copy(&f, &self.picture_path(to.id, &id_of(&f))).await;
        }
    }

    pub(crate) async fn drop_branding(&self, st: &Station) {
        let _ = tokio::fs::remove_dir_all(self.pictures_folder(st.id)).await;
        for k in BRANDS {
            let _ = tokio::fs::remove_file(self.brand_path(st, k)).await;
        }
    }

    /// Removes the pictures that no theme uses. The recent ones stay: someone may be about to save them.
    pub fn clean_pictures(&self, st: &Station) {
        let used: HashSet<&str> = st.branding.themes.iter().flat_map(|t| &t.blocks).map(|b| &*b.image).collect();
        for f in pictures(&self.pictures_folder(st.id)) {
            let old = f.metadata().and_then(|m| m.modified()).is_ok_and(|t| t.elapsed().is_ok_and(|d| d > Duration::from_secs(48 * 3600)));
            if old && !used.contains(&*id_of(&f)) {
                let _ = std::fs::remove_file(f);
            }
        }
    }
}
