//! What a station may take when it is not alone on the server, or belongs to somebody else: processor, memory, bandwidth and space. And
//! its own address.

use crate::{App, Engine, Result, refuse};
use data::Station;
use serde::Serialize;
use std::sync::Arc;

const GB: f64 = (1u64 << 30) as f64;

/// What a station is taking right now.
#[derive(Debug, Default, Serialize)]
pub struct Taken {
    /// Bytes of its files.
    pub space: i64,
    pub listeners: i64,
    /// kbit/s to its listeners.
    pub flow: i64,
    /// Addresses and steps of the automatic quality.
    pub mounts: i64,
    /// MB of its process.
    pub memory: i64,
}

/// A domain as a browser asks for it: without the port.
pub fn bare(host: &str) -> &str {
    if host.starts_with('[') { host } else { host.split(':').next().unwrap_or_default() }
}

impl App {
    /// The bytes that the files of a station take: music, recordings and podcasts.
    pub async fn space_of(&self, st: &Station) -> Result<i64> {
        let sql = "SELECT ((SELECT coalesce(sum(size), 0) FROM media WHERE storage_id = $2)
            + (SELECT coalesce(sum(CASE WHEN recording_path <> '' THEN coalesce(recording_size, 0) ELSE 0 END + CASE WHEN edited_path <> '' THEN coalesce(edited_size, 0) ELSE 0 END
                + CASE WHEN video_path <> '' THEN coalesce(video_size, 0) ELSE 0 END + CASE WHEN voices_path <> '' THEN coalesce(voices_size, 0) ELSE 0 END
                + CASE WHEN clean_path <> '' THEN coalesce(clean_size, 0) ELSE 0 END), 0) FROM live_sessions WHERE station_id = $1)
            + (SELECT coalesce(sum(e.size), 0) FROM episodes e JOIN podcasts p ON p.id = e.podcast_id WHERE p.station_id = $1 AND e.media_id IS NULL)
            + (SELECT coalesce(sum(size), 0) FROM tv_videos WHERE station_id = $1))::bigint";
        Ok(self.db.value(sql, &[&st.id, &st.media_storage_id]).await?)
    }

    /// Whether so many bytes more fit in what a station may take.
    pub async fn fits(&self, st: &Station, more: i64) -> bool {
        let most = st.limits.space_gb;
        most <= 0.0 || self.space_of(st).await.is_ok_and(|n| (n + more) as f64 <= most * GB)
    }

    /// The same, for a file of the library: every station that plays from there counts it.
    pub(crate) async fn fits_in_library(&self, storage: i64, more: i64) -> Result<()> {
        for e in self.engines() {
            let st = e.st();
            if st.media_storage_id == storage && !self.fits(&st, more).await {
                refuse!("no_space_left_the_station_has");
            }
        }
        Ok(())
    }

    /// The station that lives at a domain of its own.
    pub fn station_at(&self, host: &str) -> Option<Arc<Station>> {
        let name = bare(host);
        if name.is_empty() {
            return None;
        }
        self.engines().iter().map(|e| e.st()).find(|s| s.domain.eq_ignore_ascii_case(name) && s.is_enabled && s.enable_public_page)
    }

    /// Where the public page of a station is.
    pub fn page_of(&self, st: &Station) -> String {
        if st.domain.is_empty() {
            return self.url(&format!("/{}", st.short_name));
        }
        // Without HTTPS here it is somebody else's work, and the public address says whether they do it.
        let safe = self.domain_ready(&st.domain) || self.settings().https_domain.is_empty() && self.settings().base_url.starts_with("https://");
        format!("http{}://{}/", if safe { "s" } else { "" }, st.domain)
    }
}

impl Engine {
    /// kbit/s that leave for the listeners, as their addresses say, and how many somebody else may take.
    fn streams(&self) -> (i64, i64) {
        let (all, mounts) = (self.app.hub.per_mount(self.id), self.mounts());
        let of = |m: &data::Mount| if m.format == "flac" { 900 } else { self.most(m.bitrate) };
        let most = mounts.iter().map(of).max().unwrap_or(128);
        // The steps of the automatic quality have names of their own.
        (all.iter().map(|(name, n)| n.total * mounts.iter().find(|m| m.name == *name).map_or(most, of)).sum(), most)
    }

    pub fn flow(&self) -> i64 {
        self.streams().0
    }

    /// The highest quality that this station may have.
    pub(crate) fn most(&self, kbps: i64) -> i64 {
        let most = self.st().limits.bitrate;
        if most > 0 { kbps.min(most) } else { kbps }
    }

    /// Whether there is bandwidth for somebody else.
    pub(crate) fn has_bandwidth(&self) -> bool {
        let most = self.st().limits.bandwidth * 1000;
        most <= 0 || {
            let (now, more) = self.streams();
            now == 0 || now + more <= most
        }
    }

    pub async fn taken(&self) -> Result<Taken> {
        let st = self.st();
        let steps: i64 = self.app.db.value("SELECT count(*) FROM hls_streams WHERE station_id = $1", &[&self.id]).await?;
        Ok(Taken {
            space: self.app.space_of(&st).await?,
            listeners: self.app.crowd(self.id).total,
            flow: self.flow(),
            mounts: self.mounts().len() as i64 + if st.enable_hls { steps } else { 0 },
            memory: self.process().map_or(0, |p| p.memory(st.limits.memory > 0)),
        })
    }

    /// The processors that this station may use. Each station gets others, as far as there are.
    pub(crate) fn cores(&self) -> Option<station::limits::Cores> {
        station::limits::Cores::some(self.st().limits.cores.max(0) as usize, self.id as usize)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn domains() {
        assert_eq!((bare("radio.example.com:8080"), bare("radio.example.com"), bare("[::1]:80"), bare("")), ("radio.example.com", "radio.example.com", "[::1]:80", ""));
    }
}
