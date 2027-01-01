//! The opening of an address: a sound that whoever connects hears before the station. It goes out as it is, so it has to be in the format and at
//! the quality of its address: the name of the file says which ones they are.

use crate::{App, Noted, Result, token};
use data::Mount;
use regex::Regex;
use std::path::{Path, PathBuf};
use std::sync::LazyLock;

static KIND: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"-(mp3|aac|aacplus)-\d+$").unwrap());

/// Whether an address can have an opening. What is inside Ogg, and FLAC, has a beginning of its own that no other sound can come before.
pub fn has_intro(format: &str) -> bool {
    matches!(format, "mp3" | "aac" | "aacplus")
}

fn kind_of(m: &Mount) -> String {
    format!("-{}-{}", m.format, m.bitrate)
}

/// Whether the opening of an address can go out as it is.
pub fn intro_fits(m: &Mount) -> bool {
    !m.intro_path.is_empty() && has_intro(&m.format) && m.intro_path.ends_with(&kind_of(m))
}

impl App {
    fn intros(&self, m: &Mount) -> String {
        self.path("stations").join(format!("{}/intro-{}", m.station_id, m.id)).to_string_lossy().into()
    }

    /// Where a new opening of an address goes.
    pub fn intro_path(&self, m: &Mount) -> PathBuf {
        format!("{}-{}{}", self.intros(m), token(6), kind_of(m)).into()
    }

    /// Takes away the openings that an address had, in all their formats, apart from the one it has now.
    pub async fn drop_intro(&self, m: &Mount, now: &Path) {
        let all = self.intros(m);
        let all = Path::new(&all);
        let (Some(dir), Some(name)) = (all.parent(), all.file_name().map(|n| n.to_string_lossy())) else { return };
        for f in std::fs::read_dir(dir).into_iter().flatten().flatten() {
            let n = f.file_name();
            let n = n.to_string_lossy();
            if (*n == *name || n.starts_with(&format!("{name}-"))) && f.path() != now {
                self.discard_local(&f.path()).await;
            }
        }
    }

    /// Makes again the openings of the addresses that changed format or quality. The ones they had stay, for when somebody goes back.
    #[allow(clippy::manual_async_fn)] // a reload calls this, and this a reload: the type has to be written
    pub(crate) fn fit_intros(&self, station: i64, l: Vec<Mount>) -> impl Future<Output = ()> + Send {
        async move {
            let _one = self.fitting.lock().await;
            let mut done = false;
            for m in l {
                let to = format!("{}{}", KIND.replace(&m.intro_path, ""), kind_of(&m));
                if !Path::new(&to).exists() {
                    let tmp = PathBuf::from(format!("{to}.tmp"));
                    if let Err(e) = files::convert(Path::new(&m.intro_path), &tmp, &m.format, m.bitrate).await {
                        let _ = tokio::fs::remove_file(&tmp).await;
                        tracing::warn!(station, mount = m.name, err = %e, "the opening of an address was not made again");
                        continue;
                    }
                    if tokio::fs::rename(&tmp, &to).await.is_err() {
                        continue;
                    }
                }
                let sql = "UPDATE mounts SET intro_path = $3 WHERE id = $1 AND intro_path = $2";
                done |= self.db.run(sql, &[&m.id, &m.intro_path, &to]).await.noted("the opening of an address").is_some_and(|n| n > 0);
            }
            if done {
                self.engine(station).reload().await.noted("the new opening of an address");
            }
        }
    }

    /// Gives the addresses of a copied station the openings of the original.
    pub(crate) async fn copy_intros(&self, from: i64, to: i64) -> Result<()> {
        for o in self.db.all::<Mount>("WHERE station_id = $1 AND intro_path <> ''", &[&from]).await? {
            let Some(mut m) = self.db.one::<Mount>("WHERE station_id = $1 AND name = $2", &[&to, &o.name]).await? else { continue };
            let kind = KIND.find(&o.intro_path).map_or("", |k| k.as_str());
            let f = format!("{}-{}{kind}", self.intros(&m), token(6));
            if let Some(dir) = Path::new(&f).parent() {
                let _ = tokio::fs::create_dir_all(dir).await;
            }
            if tokio::fs::copy(&o.intro_path, &f).await.is_ok() {
                m.intro_path = f;
                self.db.update(&mut m, &["intro_path"]).await?;
            }
        }
        Ok(())
    }
}

#[test]
fn what_an_opening_is_made_for() {
    let mut m = Mount { format: "mp3".into(), bitrate: 128, intro_path: "/data/stations/1/intro-4-abc-mp3-128".into(), ..Default::default() };
    assert!(intro_fits(&m));
    m.bitrate = 64;
    assert!(!intro_fits(&m));
    assert_eq!(KIND.replace(&m.intro_path, ""), "/data/stations/1/intro-4-abc");
    m = Mount { format: "opus".into(), intro_path: "/data/stations/1/intro-4".into(), ..m };
    assert!(!intro_fits(&m) && !has_intro(&m.format));
    assert_eq!(KIND.replace(&m.intro_path, ""), "/data/stations/1/intro-4", "one of a version of the past");
}
