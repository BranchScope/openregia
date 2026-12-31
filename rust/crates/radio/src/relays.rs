//! Other servers that carry the station, and lists that are somewhere else.

use crate::outside::body;
use crate::{App, Result, lower, refuse, said};
use data::{Playlist, Relay};
use percent_encoding::{NON_ALPHANUMERIC, utf8_percent_encode};
use rand::seq::IndexedRandom;
use reqwest::Method;
use serde::Deserialize;
use std::collections::{HashMap, HashSet};
use std::sync::Mutex;
use std::time::Duration;

#[derive(Clone, Debug, Default, PartialEq)]
pub struct Heard {
    pub total: i64,
    pub unique: i64,
    pub error: String,
}

/// How many people listen on the other servers.
#[derive(Default)]
pub struct Relays(Mutex<HashMap<i64, Heard>>);

impl Relays {
    pub fn get(&self, id: i64) -> Heard {
        self.0.lock().unwrap().get(&id).cloned().unwrap_or_default()
    }
}

pub fn relay_name(r: &Relay) -> &str {
    if r.display_name.is_empty() { &r.url } else { &r.display_name }
}

fn number(r: &Relay) -> &str {
    Some(r.mount.trim_start_matches('/')).filter(|s| !s.is_empty()).unwrap_or("1")
}

pub fn relay_address(r: &Relay) -> String {
    let u = r.url.trim_end_matches('/');
    match &*r.r#type {
        "shoutcast1" => format!("{u}/;stream.nsv"),
        "shoutcast2" => format!("{u}/;stream/{}", number(r)),
        _ => format!("{u}/{}", r.mount.trim_start_matches('/')),
    }
}

impl App {
    pub(crate) async fn poll_relays(&self) -> Result<()> {
        for r in self.db.all::<Relay>("", &[]).await? {
            let me = self.arc();
            tokio::spawn(async move {
                let s = me.ask_relay(&r).await.unwrap_or_else(|e| Heard { error: e.pack(), ..Default::default() });
                me.relays.0.lock().unwrap().insert(r.id, s);
            });
        }
        Ok(())
    }

    async fn ask_relay(&self, r: &Relay) -> Result<Heard> {
        if vault::locked(&r.admin_password) {
            refuse!("a_key_is_locked");
        }
        let base = r.url.trim_end_matches('/');
        let get = async |path: String, signed: bool| {
            let mut q = self.far(Method::GET, &format!("{base}{path}")).await?.timeout(Duration::from_secs(10)).header("User-Agent", "Mozilla/5.0 (OpenRegia)");
            if signed {
                q = q.basic_auth(if r.admin_user.is_empty() { "admin" } else { &r.admin_user }, Some(&r.admin_password)); // not every server uses "admin"
            }
            let a = q.send().await.map_err(|_| said!("the_server_isnt_responding"))?;
            if a.status() != 200 {
                refuse!("the_server_answered_with_status_code", "code" = a.status().as_u16());
            }
            Ok(crate::text_of(&body(a, 4 << 20).await?))
        };
        let strange = || said!("unrecognized_answer");
        match &*r.r#type {
            "shoutcast2" => {
                #[derive(Deserialize)]
                struct Stats {
                    #[serde(default)]
                    currentlisteners: i64,
                    #[serde(default)]
                    uniquelisteners: i64,
                }
                let sid = utf8_percent_encode(number(r), NON_ALPHANUMERIC);
                let s: Stats = serde_json::from_str(&get(format!("/stats?json=1&sid={sid}"), false).await?).map_err(|_| strange())?;
                Ok(Heard { total: s.currentlisteners, unique: s.uniquelisteners, ..Default::default() })
            }
            "shoutcast1" => seven(&get("/7.html".into(), false).await?).ok_or_else(strange),
            _ => {
                let want = format!("/{}", r.mount.trim_start_matches('/'));
                let list = icecast(&get("/status-json.xsl".into(), false).await?).ok_or_else(strange)?;
                let Some((_, n)) = list.into_iter().find(|(p, _)| *p == want) else { refuse!("mount_name_not_found", "name" = want) };
                let mut h = Heard { total: n, unique: n, ..Default::default() };
                if !r.admin_password.is_empty() {
                    let q = utf8_percent_encode(&want, NON_ALPHANUMERIC);
                    if let Ok(b) = get(format!("/admin/listclients?mount={q}"), true).await {
                        let ips: HashSet<&str> = b.split("<IP>").skip(1).filter_map(|p| p.split('<').next()).collect();
                        if !ips.is_empty() {
                            h.unique = ips.len() as i64;
                        }
                    }
                }
                Ok(h)
            }
        }
    }

    /// Picks at random an entry of a list that is somewhere else (M3U or PLS).
    pub(crate) async fn pick_remote(&self, pl: &Playlist) -> Result<String> {
        let l = addresses(&crate::text_of(&self.fetch(&pl.remote_url, 2 << 20).await?));
        let u = l.choose(&mut rand::rng()).ok_or_else(|| crate::other("the list has no valid addresses"))?.clone();
        self.check_address(&u).await?;
        Ok(u)
    }
}

/// What the page 7.html of a Shoutcast says: listeners now, state, the most, how many may come, how many are different.
fn seven(page: &str) -> Option<Heard> {
    let at = lower(page).find("<body>").map_or(0, |i| i + 6);
    let n: Vec<i64> = page.get(at..)?.split([',', '<']).take(5).map(|s| s.trim().parse()).collect::<Result<_, _>>().ok()?;
    (n.len() == 5).then(|| Heard { total: n[0], unique: n[4], ..Default::default() })
}

/// The addresses of an Icecast, with how many listen to each. With a single one it sends an object, not a list.
fn icecast(b: &str) -> Option<Vec<(String, i64)>> {
    let v: serde_json::Value = serde_json::from_str(b).ok()?;
    let s = v.get("icestats")?.get("source").cloned().unwrap_or_default();
    let list = match s {
        serde_json::Value::Array(l) => l,
        x => vec![x],
    };
    Some(list.iter().filter_map(|x| Some((url::Url::parse(x.get("listenurl")?.as_str()?).ok()?.path().to_string(), x.get("listeners")?.as_i64()?))).collect())
}

fn addresses(list: &str) -> Vec<String> {
    let line = |l: &str| match l.trim().split_once('=') {
        Some((k, v)) if lower(k).starts_with("file") => v.trim().to_string(),
        _ => l.trim().to_string(),
    };
    list.lines().map(line).filter(|l| l.starts_with("http://") || l.starts_with("https://")).collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn answers_of_the_servers() {
        assert_eq!(seven("<HTML><body>12,1,40,100,9,128,Song</body></html>"), Some(Heard { total: 12, unique: 9, ..Default::default() }));
        assert_eq!(seven("<html>no</html>"), None);
        let one = r#"{"icestats":{"source":{"listenurl":"http://x:8000/radio.mp3","listeners":3}}}"#;
        let two = r#"{"icestats":{"source":[{"listenurl":"http://x:8000/a","listeners":1},{"listenurl":"http://x:8000/b","listeners":2},{"dummy":null}]}}"#;
        assert_eq!(icecast(one), Some(vec![("/radio.mp3".into(), 3)]));
        assert_eq!(icecast(two), Some(vec![("/a".into(), 1), ("/b".into(), 2)]));
        assert!(icecast(r#"{"icestats":{}}"#).unwrap().is_empty() && icecast("<html>").is_none());
    }

    #[test]
    fn lists_from_elsewhere() {
        assert_eq!(addresses("[playlist]\nFile1=http://a/1.mp3\nTitle1=x\nfile2 = https://b/2.mp3\n"), ["http://a/1.mp3", "https://b/2.mp3"]);
        assert_eq!(addresses("#EXTM3U\n#EXTINF:1,x\n http://a/1.mp3 \n/etc/passwd\nftp://x\n"), ["http://a/1.mp3"]);
    }
}
