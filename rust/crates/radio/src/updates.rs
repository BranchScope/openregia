//! Updates. Once a day GitHub is asked which versions are out. Installing one is the job of a helper of its own
//! (./openregia.sh updates on): it is the only one that can touch Docker, and from here it accepts a version number and nothing else, left in
//! a folder that the two share.

use crate::{App, Error, Result, VERSION, env, other, refuse};
use data::Time;
use serde::{Deserialize, Serialize};
use std::path::PathBuf;
use std::sync::Mutex;
use std::time::Duration;

const RELEASES: &str = "https://api.github.com/repos/BranchScope/openregia/releases?per_page=30";

#[derive(Clone, Debug, Serialize)]
pub struct Release {
    pub version: String,
    pub title: String,
    pub date: Time,
    /// Markdown, in English.
    pub notes: String,
    pub url: String,
}

#[derive(Clone, Debug, Default, Serialize)]
pub struct Updates {
    pub version: String,
    /// Empty: nothing newer than this one.
    pub latest: String,
    /// Newer than this one, the last first.
    pub news: Vec<Release>,
    pub checked_at: Option<Time>,
    pub error: String,
    /// button, command, source
    pub way: String,
    pub state: String,
    pub target: String,
    /// The same as state, for the last time the container of the bots was turned on or off.
    pub bots: String,
    pub log: String,
}

#[derive(Default)]
pub(crate) struct Known(Mutex<(Vec<Release>, Option<Time>, Option<Error>)>);

fn numbered(v: &str) -> bool {
    let n: Vec<&str> = v.split('.').collect();
    n.len() == 3 && n.iter().all(|x| !x.is_empty() && x.bytes().all(|b| b.is_ascii_digit()))
}

/// Compares two versions such as 1.10.0 and 1.9.2.
pub fn newer(a: &str, b: &str) -> bool {
    let n = |v: &str| -> [u32; 3] { std::array::from_fn(|i| v.split('.').nth(i).and_then(|x| x.parse().ok()).unwrap_or(0)) };
    n(a) > n(b)
}

fn folder() -> PathBuf {
    env("UPDATES_DIR", "/updates").into()
}

fn fresh(name: &str, within: u64) -> bool {
    std::fs::metadata(folder().join(name)).and_then(|m| m.modified()).is_ok_and(|t| t.elapsed().is_ok_and(|e| e < Duration::from_secs(within)))
}

fn ask_helper(what: &str) -> Result<()> {
    let p = folder().join("request");
    let new = p.with_extension("new");
    std::fs::write(&new, what)?;
    Ok(std::fs::rename(new, p)?)
}

impl App {
    /// Runs every hour and asks once a day: more often would be of no use to anyone.
    pub(crate) async fn look_for_updates(&self) {
        let old = {
            let k = self.known.0.lock().unwrap();
            k.1.is_none_or(|t| t.ago() > 23.0 * 3600.0) || k.2.is_some()
        };
        if old && self.settings().update_check {
            let _ = self.check_updates().await;
        }
    }

    /// Asks GitHub now. It says nothing about this installation, not even its version.
    pub async fn check_updates(&self) -> Result<()> {
        let got = self.releases().await;
        let mut k = self.known.0.lock().unwrap();
        k.1 = Some(Time::now());
        match got {
            Ok(l) => (k.0, k.2) = (l, None),
            Err(e) => {
                k.2 = Some(e.clone());
                return Err(e);
            }
        }
        Ok(())
    }

    async fn releases(&self) -> Result<Vec<Release>> {
        let r = self.http.near.get(env("RELEASES_URL", RELEASES)).header("User-Agent", "OpenRegia").send().await?;
        if r.status().as_u16() != 200 {
            refuse!("github_answered_code_try_later", "code" = r.status().as_u16());
        }
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct One {
            tag_name: String,
            name: Option<String>,
            body: Option<String>,
            html_url: String,
            published_at: Option<Time>,
            draft: bool,
            prerelease: bool,
        }
        let l: Vec<One> = serde_json::from_slice(&crate::outside::body(r, 4 << 20).await?)?;
        let good = l.into_iter().filter(|x| !x.draft && !x.prerelease && x.html_url.starts_with("https://github.com/")).filter_map(|x| {
            let v = x.tag_name.trim_start_matches('v');
            numbered(v).then(|| Release {
                version: v.into(),
                title: x.name.unwrap_or_default(),
                date: x.published_at.unwrap_or_default(),
                notes: x.body.unwrap_or_default(),
                url: x.html_url,
            })
        });
        Ok(good.collect())
    }

    /// The last version, if it is newer than this one.
    pub fn update_ready(&self) -> String {
        if !numbered(VERSION) {
            return String::new(); // the version in progress
        }
        let k = self.known.0.lock().unwrap();
        let mut last = String::new();
        for n in &k.0 {
            if newer(&n.version, VERSION) && (last.is_empty() || newer(&n.version, &last)) {
                last = n.version.clone();
            }
        }
        last
    }

    /// What is new, and how an update is going.
    pub fn updates(&self) -> Updates {
        let mut u = Updates { version: VERSION.into(), latest: self.update_ready(), way: "command".into(), ..Default::default() };
        {
            let k = self.known.0.lock().unwrap();
            if !u.latest.is_empty() {
                u.news = k.0.iter().filter(|n| newer(&n.version, VERSION)).cloned().collect();
            }
            u.checked_at = k.1;
            u.error = k.2.as_ref().map(|e| e.pack()).unwrap_or_default();
        }
        if fresh("alive", 30) {
            u.way = "button".into();
        }
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct State {
            state: String,
            version: String,
        }
        if let Some(s) = std::fs::read(folder().join("state")).ok().and_then(|b| serde_json::from_slice::<State>(&b).ok()) {
            (u.state, u.target) = (s.state, s.version);
            if u.state == "running" && !fresh("log", 1800) {
                u.state = "failed".into(); // it was cut short: the computer went off, perhaps
            }
            if u.state != "done" {
                u.log = crate::tail(&folder().join("log"), 20_000);
            }
        }
        if fresh("request", 60) {
            u.target = std::fs::read_to_string(folder().join("request")).unwrap_or_default();
            (u.state, u.log) = ("running".into(), String::new());
        }
        if u.target.starts_with("bots ") {
            u.bots = std::mem::take(&mut u.state);
            (u.target, u.log) = Default::default();
            if u.bots == "done" && !fresh("state", 120) {
                u.bots.clear();
            }
        } else if !numbered(&u.target) {
            u.target.clear();
        }
        u
    }

    fn helper_ready(&self) -> Result<Updates> {
        let u = self.updates();
        if u.way != "button" {
            refuse!("updates_from_here_are_off");
        }
        if u.state == "running" || u.bots == "running" {
            refuse!("an_update_is_already_running");
        }
        Ok(u)
    }

    /// Asks the helper to move to a version that is known to be out.
    pub fn update_to(&self, version: &str) -> Result<()> {
        if !self.helper_ready()?.news.iter().any(|n| n.version == version) {
            refuse!("this_version_is_not_newer");
        }
        ask_helper(version).map_err(other)
    }

    /// Asks the helper to start the container of the voice and of the calls, or to stop it.
    pub fn turn_bots(&self, on: bool) -> Result<()> {
        self.helper_ready()?;
        ask_helper(if on { "bots on" } else { "bots off" }).map_err(other)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn versions() {
        for (a, b, want) in [("1.10.0", "1.9.2", true), ("1.9.2", "1.10.0", false), ("2.0.0", "1.99.99", true), ("1.9.1", "1.9.1", false), ("1.9.2", "1.9", true)] {
            assert_eq!(newer(a, b), want, "{a} {b}");
        }
        assert!(numbered("1.10.0") && !numbered("2.0.0-dev") && !numbered("1.2") && !numbered("bots on"));
    }
}
