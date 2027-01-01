//! An ad for each area. Everybody's recording goes on air as always, between two short silences. The ones of the areas are made ready once,
//! with the character of the station and in all its qualities, and the station puts them in its place for who listens from there. The places
//! come from the addresses of the listeners, on this server.

use crate::engine::Engine;
use crate::handover::gain;
use crate::queue::cues;
use crate::together::THERE;
use crate::{App, Noted, Result, hash_token, other, said};
use base::area::area_of;
use data::{Campaign, Media, Mount, QueueItem, SongHistory};
use sound::ad::{self, Job};
use sound::dynamics::Processing;
use sound::ear::Tone;
use sound::encode::Codec;
use sound::{RATE, frames};
use std::collections::BTreeMap;
use std::path::{Path, PathBuf};
use std::process::Stdio;
use std::sync::Arc;
use std::time::{Duration, SystemTime};
use tokio::io::AsyncWriteExt;
use wire::Order;

const LEAD: f64 = 0.55; // seconds of silence before everybody's recording
const PAUSE: f64 = 0.4; // and after it
const CROSS: f64 = 0.05; // how long it stays over what comes next
const MOST: f64 = 180.0;
/// How long somebody may wait for the versions of an ad: who saves it, and the station when it is time.
const EASY: Duration = Duration::from_secs(300);
const NOW: Duration = Duration::from_secs(20);

/// How the sounds have to be.
struct How {
    /// By name: "mp3-128". Who has a sound of its own is there too.
    qualities: BTreeMap<String, (wire::Mount, Processing)>,
}

/// A recording of an ad.
struct Spot {
    media: Media,
    file: PathBuf,
    gain: f64,
    /// Another one when the file changes, or how it has to sound.
    key: String,
}

/// Whether who listens to an address can hear something else than the others.
pub fn can_differ(m: &Mount) -> bool {
    m.relay_url.is_empty() && matches!(&*m.format, "mp3" | "aac" | "aacplus")
}

/// A file that somebody still uses.
async fn used(p: &Path) -> bool {
    let p = p.to_path_buf();
    let touch = move || std::fs::File::options().append(true).open(p).and_then(|f| f.set_modified(SystemTime::now())).is_ok();
    tokio::task::spawn_blocking(touch).await.unwrap_or(false)
}

impl App {
    /// Writes down whether a station has ads that change with the place, and prepares them before it is time.
    pub async fn sync_local(self: &Arc<Self>, station: i64) -> Result<()> {
        let sql = "UPDATE stations SET local_ads = EXISTS (SELECT 1 FROM campaigns WHERE station_id = stations.id AND is_enabled
            AND jsonb_typeof(versions) = 'array' AND jsonb_array_length(versions) > 0) WHERE id = $1";
        self.db.run(sql, &[&station]).await?;
        let e = self.engine(station);
        e.reload().await?;
        tokio::spawn(async move { e.safely(e.ready_ads()).await });
        Ok(())
    }

    /// Throws away the sounds that nobody has used for a month, and those that went on air.
    pub(crate) async fn tend_local(&self) -> Result<()> {
        let mut l = tokio::fs::read_dir(self.path("ads")).await?;
        while let Some(f) = l.next_entry().await? {
            let most = if f.file_name().to_string_lossy().starts_with("air-") { 3 } else { 30 * 24 };
            let old = f.metadata().await.ok().and_then(|m| m.modified().ok()?.elapsed().ok());
            if old.is_some_and(|o| o > Duration::from_secs(most * 3600)) {
                let _ = tokio::fs::remove_file(f.path()).await;
            }
        }
        Ok(())
    }
}

impl Engine {
    pub(crate) async fn ready_ads(&self) {
        if !self.st().local_ads {
            return;
        }
        let sql = "WHERE station_id = $1 AND is_enabled ORDER BY id";
        for c in self.app.db.all::<Campaign>(sql, &[&self.id]).await.noted("the sponsors").unwrap_or_default() {
            for spot in c.spots.iter().enumerate().filter(|_| !c.versions.is_empty()).map(|(i, _)| i) {
                if let Err(e) = tokio::time::timeout(EASY, self.ad_sounds(&c, spot)).await.unwrap_or_else(|_| Err(said!("it_took_too_long"))) {
                    tracing::warn!(sponsor = c.id, err = %e, "the versions of an ad could not be prepared");
                }
            }
        }
    }

    /// Prepares a recording of a sponsor: everybody's, as samples, and the versions of the areas.
    async fn ad_sounds(&self, c: &Campaign, spot: usize) -> Result<(wire::Ad, PathBuf)> {
        let _one = self.ads.lock().await; // each one is made once
        let config = self.config().await?;
        let mounts = config.mounts.iter().filter(|m| m.from.is_none() && !m.codec.is_ogg()).cloned();
        let auto = |h: &wire::Hls, kbps| wire::Mount { name: String::new(), codec: Codec::Aac, kbps, sleeps: true, from: None, own: wire::AUTO.into(), tone: h.tone };
        let hls = config.hls.iter().flat_map(|h| h.qualities.iter().map(move |q| auto(h, q.1)));
        let name = |mut m: wire::Mount| {
            if m.tone == Tone::Station {
                m.own.clear();
            }
            let processing = m.tone.processing(&config.sound.processing);
            (format!("{:?}-{}-{}", m.codec, m.kbps, m.own), (m, processing))
        };
        let how = How { qualities: mounts.chain(hls).map(name).collect() };
        let (all, long) = self.trimmed(&self.spot(c.spots[spot]).await?).await?;
        let mut versions = vec![];
        for (v, area) in c.versions.iter().zip(c.areas()) {
            let sounds = if v.spots.is_empty() { vec![] } else { self.version(v.spots[spot % v.spots.len()], long, &how).await? };
            versions.push(wire::Version { area, sounds });
        }
        Ok((wire::Ad { id: 0, long: long as i64, versions }, all))
    }

    async fn spot(&self, id: i64) -> Result<Spot> {
        let media: Media = self.app.db.get(id).await?.ok_or(crate::Error::Missing)?;
        let file = self.app.driver(media.storage_id).await?.local(&media.path).await?;
        let st = self.st();
        let (b, gain) = (&st.broadcast, gain(&media, &st.broadcast));
        let what = (2, media.storage_id, &media.path, media.size, media.mtime, cues(&media, b), gain);
        let key = hash_token(&serde_json::to_string(&what)?)[..24].to_string();
        Ok(Spot { media, file, gain, key })
    }

    /// The samples of a recording without the silence around it, and how many they are.
    async fn trimmed(&self, s: &Spot) -> Result<(PathBuf, usize)> {
        const CUT: &str = "silenceremove=start_periods=1:start_threshold=-50dB:detection=peak";
        let kept = self.app.path("ads").join(format!("{}.pcm", s.key));
        if !used(&kept).await {
            let (from, to) = cues(&s.media, &self.st().broadcast);
            let tmp = kept.with_extension("tmp");
            let (from, long) = (format!("{from:.3}"), format!("{:.3}", (to - from).min(MOST)));
            let filter = format!("aresample=44100,{CUT},areverse,{CUT},areverse");
            let mut a: Vec<String> = ["-v", "error", "-y", "-ss", &from, "-t", &long].map(String::from).into();
            a.extend(files::input(&s.file));
            a.extend(["-vn", "-map", "0:a:0", "-af", &filter, "-f", "s16le", "-ar", "44100", "-ac", "2"].map(String::from));
            a.push(tmp.to_string_lossy().into_owned());
            files::run("ffmpeg", EASY, &a).await?;
            tokio::fs::rename(&tmp, &kept).await?;
        }
        let long = tokio::fs::metadata(&kept).await?.len() as usize / 4;
        if long < RATE / 2 {
            return Err(other("there is no sound in the recording"));
        }
        Ok((kept, long))
    }

    /// The sounds of a version in every quality, as long as everybody's recording at most.
    async fn version(&self, id: i64, long: usize, how: &How) -> Result<Vec<(Codec, u32, String, String)>> {
        let s = self.spot(id).await?;
        let (mut all, mut wanted) = (vec![], BTreeMap::<String, (Processing, Vec<(Codec, u32, PathBuf)>)>::new());
        for (m, processing) in how.qualities.values() {
            let sound = hash_token(&serde_json::to_string(processing)?)[..12].to_string();
            let file = self.app.path("ads").join(format!("{}-{long}-{:?}-{}-{sound}", s.key, m.codec, m.kbps).to_lowercase());
            if !used(&file).await {
                let l = &mut wanted.entry(sound).or_insert_with(|| (processing.clone(), vec![])).1;
                if !l.iter().any(|x| x.2 == file) {
                    l.push((m.codec, m.kbps, file.clone()));
                }
            }
            all.push((m.codec, m.kbps, m.own.clone(), file.to_string_lossy().into_owned()));
        }
        for (processing, missing) in wanted.into_values() {
            let from = self.trimmed(&s).await?.0.to_string_lossy().into_owned();
            let to = missing.iter().map(|(c, k, f)| (*c, *k, format!("{}.tmp", f.display()))).collect();
            prepare(&Job { from, most: long, gain: s.gain, processing, to }).await?;
            for (.., f) in missing {
                tokio::fs::rename(format!("{}.tmp", f.display()), &f).await?;
            }
        }
        Ok(all)
    }

    /// Prepares an ad that is about to be handed over, and tells whether it changes with the place. Nothing happens if it is the same
    /// everywhere, or if something goes wrong: then everybody hears the same.
    pub(crate) async fn by_area(&self, q: &mut QueueItem, m: &mut Media, file: &mut String) -> bool {
        let (Some(campaign), Some(media), true) = (q.campaign_id, q.media_id, self.st().local_ads) else { return false };
        let Some(c) = self.app.db.get::<Campaign>(campaign).await.noted("a sponsor").flatten().filter(|c| !c.versions.is_empty()) else { return false };
        let Some(spot) = c.spots.iter().position(|s| *s == media) else { return false };
        let air = self.app.path("ads").join(format!("air-{}-{}.wav", self.id, q.id));
        let make = async {
            let (ad, all) = self.ad_sounds(&c, spot).await?;
            let to = air.clone();
            tokio::task::spawn_blocking(move || ad::surround(&all, &to, frames(LEAD), frames(PAUSE))).await.map_err(other)??;
            Ok(ad)
        };
        match tokio::time::timeout(NOW, make).await.unwrap_or_else(|_| Err(said!("it_took_too_long"))) {
            Ok(ad) => {
                m.length = LEAD + ad.long as f64 / RATE as f64 + PAUSE;
                (m.cue_in, m.cue_out, m.auto_cue_in, m.auto_cue_out) = (None, None, None, None);
                (m.fade_in, m.fade_out, m.start_next) = (Some(0.0), Some(0.0), Some(m.length - CROSS));
                (q.duration, *file) = (m.length, air.to_string_lossy().into_owned());
                self.order(&Order::Ad(wire::Ad { id: q.id, ..ad }))
            }
            Err(e) => {
                self.log(&format!("The versions of {} for each area are not ready: everybody hears the same ({e})", c.name));
                false
            }
        }
    }

    /// Writes down how many are hearing the ad of each area.
    pub(crate) async fn heard_by_area(&self, item: i64) {
        tokio::time::sleep(Duration::from_millis(2500)).await; // who listens by pieces needs a moment to be there
        let Some((history, Some(campaign))) = self.deck.lock().await.now.as_ref().filter(|n| n.item == item).map(|n| (n.history_id, n.campaign_id)) else { return };
        let Some(c) = self.app.db.get::<Campaign>(campaign).await.noted("a sponsor").flatten() else { return };
        let (areas, mounts) = (c.areas(), self.mounts());
        let mut heard = BTreeMap::<String, i64>::new();
        for who in self.app.hub.clients(self.id).iter().filter(|w| w.id & THERE == 0) {
            let differs = who.kind == "hls" || mounts.iter().any(|m| m.name == who.mount && can_differ(m));
            if differs && let Some(i) = area_of(&areas, &self.app.geo.look(&who.ip).spot()).filter(|i| !c.versions[*i].spots.is_empty()) {
                *heard.entry(c.versions[i].name.clone()).or_default() += 1;
            }
        }
        if !heard.is_empty()
            && let Some(mut h) = self.app.db.get::<SongHistory>(history).await.noted("an ad on air").flatten()
        {
            h.areas = Some(heard);
            self.app.db.update(&mut h, &["areas"]).await.noted("who heard an ad");
        }
    }
}

/// Makes the sounds in a program apart, which can be slow without anybody noticing.
async fn prepare(j: &Job) -> Result<()> {
    let program = std::env::current_exe()?;
    let mut c = files::quietly(&program.to_string_lossy());
    let mut c = c.arg("ad").stdin(Stdio::piped()).stdout(Stdio::null()).stderr(Stdio::piped()).spawn()?;
    if let Some(mut to) = c.stdin.take() {
        let _ = to.write_all(&serde_json::to_vec(j)?).await; // if it is gone, it says why
    }
    let out = c.wait_with_output().await?;
    if !out.status.success() {
        let why = String::from_utf8_lossy(&out.stderr);
        return Err(other(why.lines().last().unwrap_or("it ended badly")));
    }
    Ok(())
}
