//! The streams, the qualities, the other servers, and what is heard when nothing else can play.

use crate::auth::valid_url;
use crate::crud::{Resource, register};
use crate::{Answer, Ctx, Fault, Table, bad};
use data::{HlsStream, Mount, Relay, Tx};
use radio::intro::has_intro;
use radio::{either, said, slug, token};
use regex::Regex;
use serde::Deserialize;
use serde_json::{Map, json};
use std::path::Path;
use std::sync::LazyLock;
use url::Url;

/// What the browser sees in place of a secret, and sends back when it does not change.
pub const HIDDEN: &str = "••••••••";

pub fn routes(r: &mut Table) {
    register::<Mount>(r);
    r.on("POST", "/api/stations/{station}/mounts/{id}/intro", "station:mounts", "upload_the_streams_intro", |c| async move {
        let mut m: Mount = c.own().await?;
        if !has_intro(&m.format) {
            return Err(bad("only_mp3_and_aac_can_have_an_intro"));
        }
        let to = c.app.intro_path(&m);
        c.sound_in(&to, &m.format, m.bitrate).await?;
        c.app.drop_intro(&m, &to).await;
        m.intro_path = to.to_string_lossy().into();
        c.app.db.update(&mut m, &["intro_path"]).await?;
        c.reloaded().await
    });
    r.on("DELETE", "/api/stations/{station}/mounts/{id}/intro", "station:mounts", "remove_the_intro", |c| async move {
        let mut m: Mount = c.own().await?;
        c.app.drop_intro(&m, Path::new("")).await;
        m.intro_path.clear();
        c.app.db.update(&mut m, &["intro_path"]).await?;
        c.reloaded().await
    });
    r.on("POST", "/api/stations/{station}/fallback", "station:profile", "upload_the_emergency_track", |c| async move {
        let to = c.app.path("stations").join(format!("{}/courtesy-{}.mp3", c.st.id, token(8)));
        c.sound_in(&to, "mp3", 192).await?;
        c.emergency(&to.to_string_lossy()).await
    });
    r.on("DELETE", "/api/stations/{station}/fallback", "station:profile", "remove_the_emergency_track", |c| async move { c.emergency("").await });
    r.on("POST", "/api/stations/{station}/quality", "station:mounts", "choose_a_ready_made_set", quality);
    register::<HlsStream>(r);
    register::<Relay>(r);
}

impl Ctx {
    pub async fn reloaded(&self) -> Answer {
        self.engine().reload().await?;
        self.ok()
    }

    /// Refuses an address that goes beyond what the station may have.
    async fn allowed(&self, new: bool, kbps: i64) -> Result<(), Fault> {
        let l = &self.st.limits;
        if l.bitrate > 0 && kbps > l.bitrate {
            return Err(said!("this_station_can_have_up_to_kbps", "kbps" = l.bitrate).into());
        }
        if new && l.mounts > 0 && self.engine().taken().await?.mounts >= l.mounts {
            return Err(said!("this_station_can_have_up_to_count", "count" = l.mounts).into());
        }
        Ok(())
    }

    /// The track that is heard when nothing else can play.
    async fn emergency(&self, path: &str) -> Answer {
        if !self.st.fallback_path.is_empty() {
            self.app.discard_local(Path::new(&self.st.fallback_path)).await;
        }
        self.app.db.run("UPDATE stations SET fallback_path = $2 WHERE id = $1", &[&self.st.id, &path]).await?;
        self.reloaded().await
    }

    /// Receives a sound and turns it into the format that is needed.
    async fn sound_in(&self, to: &Path, format: &str, kbps: i64) -> Result<(), Fault> {
        let tmp = self.save_body(200 << 20).await?;
        let new = to.with_file_name(format!("{}.tmp", to.file_name().unwrap_or_default().to_string_lossy()));
        if let Some(dir) = to.parent() {
            tokio::fs::create_dir_all(dir).await?;
        }
        let done = files::convert(&tmp, &new, format, kbps).await;
        let _ = tokio::fs::remove_file(&tmp).await;
        if done.is_err() {
            let _ = tokio::fs::remove_file(&new).await;
            return Err(bad("the_file_isnt_valid_audio"));
        }
        self.app.discard_local(to).await;
        Ok(tokio::fs::rename(&new, to).await?)
    }
}

impl Resource for Mount {
    const PATH: &'static str = "mounts";
    const PERM: &'static str = "mounts";
    const CLASS: &'static str = "stream";

    fn name(&self) -> String {
        self.name.clone()
    }

    fn hide(&mut self) {
        self.relay_url = crate::auth::bare(&self.relay_url);
    }

    async fn defaults(_: &Ctx, m: &mut Self) -> Result<(), Fault> {
        (m.is_visible, m.format, m.bitrate) = (true, "mp3".into(), 128);
        Ok(())
    }

    async fn check(c: &Ctx, _: Option<&Self>, m: &mut Self) -> Result<(), Fault> {
        static NAME: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"^[a-zA-Z0-9][a-zA-Z0-9._-]{0,60}$").unwrap());
        m.name = m.name.trim().trim_matches('/').into();
        if !NAME.is_match(&m.name) {
            return Err(bad("the_name_can_only_contain_letters"));
        }
        if !["mp3", "aac", "aacplus", "ogg", "opus", "flac"].contains(&&*m.format) {
            return Err(bad("unsupported_audio_format"));
        }
        if !["", "plain", "ear"].contains(&&*m.sound) {
            return Err(bad("invalid_audio_setting"));
        }
        m.ear.kept();
        m.bitrate = base::bitrate::closest(&m.format, m.bitrate);
        c.allowed(m.id == 0, if m.format == "flac" { i64::MAX } else { m.bitrate }).await?;
        for u in [&m.relay_url, &m.custom_url].into_iter().filter(|u| !u.is_empty()) {
            valid_url(u)?;
        }
        if !m.relay_url.is_empty() {
            c.app.check_address(&m.relay_url).await?;
        }
        if c.app.db.count::<Mount>("WHERE station_id = $1 AND name = $2 AND id <> $3", &[&c.st.id, &m.name, &m.id]).await? > 0 {
            return Err(bad("a_stream_with_this_name_already"));
        }
        Ok(())
    }

    async fn saved(c: &Ctx, tx: &Tx, _: Option<&Self>, m: &mut Self) -> Result<(), Fault> {
        if m.is_default {
            tx.run("UPDATE mounts SET is_default = false WHERE station_id = $1 AND id <> $2", &[&c.st.id, &m.id]).await?;
        }
        Ok(())
    }

    async fn after(c: &Ctx, old: Option<&Self>, m: Option<&Self>) {
        if let (Some(old), None) = (old, m) {
            c.app.drop_intro(old, Path::new("")).await;
        }
        let _ = c.engine().reload().await;
    }
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Chosen {
    set: String,
    hls: Option<bool>,
    on_demand: Option<bool>,
}

async fn quality(c: Ctx) -> Answer {
    let i: Chosen = c.json_in().await?;
    let noted = |k: &str, was: bool, is: bool| {
        let m: Map<_, _> = [(k.to_string(), json!([was, is]))].into_iter().collect();
        c.audit("update", "station", c.st.id, &c.st.name, m)
    };
    if let Some(on) = i.on_demand {
        let was = c.st.broadcast.encode_on_demand;
        let mut st = (*c.st).clone();
        st.broadcast.encode_on_demand = on;
        c.app.db.update(&mut st, &["broadcast"]).await?;
        noted("encode_on_demand", was, on).await;
        if i.set.is_empty() && i.hls.is_none() {
            return c.reloaded().await;
        }
    }
    let set = radio::QUALITIES.iter().find(|q| q.name == i.set);
    if set.is_none() && (!i.set.is_empty() || i.hls.is_none()) {
        return Err(bad("unknown_set_of_qualities"));
    }
    let on = i.hls.unwrap_or(true);
    if let Some(q) = set {
        let most = q.steps.iter().filter(|_| on).copied().max().unwrap_or(0).max(q.main);
        c.allowed(false, most).await?;
        let (l, n) = (&c.st.limits, 1 + if on { q.steps.len() as i64 } else { 0 });
        if l.mounts > 0 && n > l.mounts {
            return Err(said!("this_station_can_have_up_to_count", "count" = l.mounts).into());
        }
    }
    let tx = c.app.db.begin().await?;
    if let Some(q) = set {
        radio::apply_quality(&tx, c.st.id, q).await?;
    }
    tx.run("UPDATE stations SET enable_hls = $2 WHERE id = $1", &[&c.st.id, &on]).await?;
    tx.commit().await?;
    noted("enable_hls", c.st.enable_hls, on).await;
    c.reloaded().await
}

impl Resource for HlsStream {
    const PATH: &'static str = "hls";
    const PERM: &'static str = "mounts";
    const CLASS: &'static str = "hls_quality";

    fn name(&self) -> String {
        self.name.clone()
    }

    async fn defaults(_: &Ctx, h: &mut Self) -> Result<(), Fault> {
        (h.format, h.bitrate) = ("aac".into(), 128);
        Ok(())
    }

    async fn check(c: &Ctx, _: Option<&Self>, h: &mut Self) -> Result<(), Fault> {
        let named = !h.name.trim().is_empty();
        h.name = slug(&h.name).replace('-', "_");
        if h.name.is_empty() && named {
            h.name = format!("aac_{}", h.bitrate); // written in letters that an address cannot have
        }
        if h.name.is_empty() || h.name == "live" {
            return Err(bad("give_the_quality_a_name"));
        }
        (h.format, h.bitrate) = ("aac".into(), h.bitrate.clamp(24, 320));
        c.allowed(h.id == 0, h.bitrate).await?;
        if c.app.db.count::<HlsStream>("WHERE station_id = $1 AND name = $2 AND id <> $3", &[&c.st.id, &h.name, &h.id]).await? > 0 {
            return Err(bad("a_quality_with_this_name_already"));
        }
        Ok(())
    }

    async fn after(c: &Ctx, _: Option<&Self>, _: Option<&Self>) {
        let _ = c.engine().reload().await;
    }
}

/// Whether a new address is of the same server, reached the same way or a safer one: a secret must not go to anybody else.
pub fn same_host(old: &str, new: &str) -> bool {
    let of = |s: &str| Url::parse(s.trim()).ok().map(|u| (u.host_str().unwrap_or_default().to_lowercase(), u.port_or_known_default(), u.scheme().to_string()));
    let (Some(a), Some(b)) = (of(old), of(new)) else { return old == new };
    let safer = matches!(&*b.2, "https" | "rtmps");
    a.0 == b.0 && (a.2 == b.2 && a.1 == b.1 || safer && a.2 != b.2 && (a.1 == b.1 || (a.1, b.1) == (Some(80), Some(443))))
}

impl Resource for Relay {
    const PATH: &'static str = "relays";
    const PERM: &'static str = "relays";
    const CLASS: &'static str = "relay";

    fn name(&self) -> String {
        either(&self.display_name, &self.url).into()
    }

    async fn defaults(_: &Ctx, r: &mut Self) -> Result<(), Fault> {
        (r.r#type, r.is_visible, r.format, r.bitrate, r.source_port) = ("icecast".into(), true, "mp3".into(), 128, 8000);
        (r.admin_user, r.source_user) = ("admin".into(), "source".into());
        Ok(())
    }

    async fn check(c: &Ctx, old: Option<&Self>, r: &mut Self) -> Result<(), Fault> {
        if let Some(old) = old {
            let moved = r.admin_password == HIDDEN && !same_host(&old.url, &r.url)
                || r.source_password == HIDDEN && (&r.source_host, r.source_port) != (&old.source_host, old.source_port);
            if moved {
                return Err(bad("type_the_secret_again"));
            }
            for (new, old) in [(&mut r.admin_password, &old.admin_password), (&mut r.source_password, &old.source_password)] {
                if new == HIDDEN {
                    *new = old.clone();
                }
            }
        }
        if !["icecast", "shoutcast1", "shoutcast2"].contains(&&*r.r#type) {
            return Err(bad("invalid_server_type"));
        }
        valid_url(&r.url)?;
        if r.enable_autodj && (r.source_host.is_empty() || !(1..=65535).contains(&r.source_port)) {
            return Err(bad("to_broadcast_to_the_server_you"));
        }
        c.app.check_address(&r.url).await?;
        if r.enable_autodj {
            let host = r.source_host.trim_matches(['[', ']']);
            let host = if host.contains(':') { format!("[{host}]") } else { host.into() };
            c.app.check_address(&format!("icecast://{host}:{}", r.source_port)).await?;
        }
        r.bitrate = base::bitrate::closest(&r.format, r.bitrate);
        Ok(())
    }

    async fn after(c: &Ctx, _: Option<&Self>, _: Option<&Self>) {
        let _ = c.engine().reload().await;
    }

    /// The passwords never go back to the browser.
    async fn show(c: &Ctx, l: &mut [Self]) -> Result<(), Fault> {
        for r in l {
            let s = c.app.relays.get(r.id);
            (r.listeners_total, r.listeners_unique, r.last_error) = (s.total, s.unique, s.error);
            for p in [&mut r.admin_password, &mut r.source_password].into_iter().filter(|p| !p.is_empty()) {
                *p = HIDDEN.into();
            }
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn where_a_secret_goes() {
        assert!(same_host("https://a.example/x", "https://A.example:443/y"));
        assert!(same_host("http://a.example/x", "https://a.example/x"));
        for b in ["https://b.example/x", "http://a.example/x", "https://a.example:8443/x", ""] {
            assert!(!same_host("https://a.example/x", b), "{b}");
        }
    }
}
