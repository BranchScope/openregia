//! The page of a sponsor. What they send waits here for a yes: it is not in the music, and nothing that plays knows about it.

use crate::month_post::new_key;
use crate::text::song_id;
use crate::transfer::Passing;
use crate::{App, Noted, Result, either, hash_token, refuse, safe_name};
use base::i18n;
use data::{Campaign, Media, SponsorAsk, SponsorDoor, Time, ToSql};
use std::path::{Path, PathBuf};
use std::time::Duration;

pub const BYTES: u64 = 60 << 20;
/// Seconds.
pub const MOST: f64 = 300.0;
const LEAST: f64 = 2.0;
/// Of one sponsor.
pub const WAITING: i64 = 10;
/// Days an answer stays.
pub const KEPT: i64 = 180;
/// dBFS: below this nobody hears anything.
const SILENCE: f64 = -50.0;

/// How long a recording is, if it can go on air.
fn check(loud: &[f64]) -> Result<f64> {
    let length = (loud.len() as f64 / files::LOOKS * 10.0).round() / 10.0;
    let top = loud.iter().copied().fold(0.0, f64::max);
    if length > MOST + 1.0 {
        refuse!("a_recording_lasts_n_minutes_at_most", "n" = (MOST / 60.0) as i64);
    }
    if length < LEAST {
        refuse!("the_recording_is_too_short");
    }
    if 20.0 * (top / 32768.0 + 1e-9).log10() < SILENCE {
        refuse!("there_is_no_sound_in_the_recording");
    }
    Ok(length)
}

/// How the pieces of a sponsor's file are called until they are all here.
pub fn part_name(campaign: i64) -> String {
    format!("sponsor{campaign}")
}

impl App {
    /// The recording of a request, while it waits. It is always a copy made here, never the file that arrived.
    pub fn ask_path(&self, id: i64) -> PathBuf {
        self.path("sponsors").join(format!("{id}.mp3"))
    }

    /// The page of a sponsor, or a new one that is still closed.
    pub async fn sponsor_door(&self, c: &Campaign) -> Result<SponsorDoor> {
        if let Some(d) = self.db.one("WHERE campaign_id = $1", &[&c.id]).await? {
            return Ok(d);
        }
        let mail = self.month_sponsor(c).await?.mail;
        Ok(SponsorDoor { campaign_id: c.id, station_id: c.station_id, mail, ..Default::default() })
    }

    /// Gives the page a new address, or none. The one before stops working.
    pub async fn open_sponsor_door(&self, d: &mut SponsorDoor, on: bool) -> Result<()> {
        ((d.key, d.hash), d.seen_at) = (new_key(on), None);
        self.drop_ad_parts(d.campaign_id, 0).await;
        Ok(self.db.save(d).await?)
    }

    /// Whose page an address is.
    pub async fn door_of(&self, station: i64, key: &str) -> Result<Option<(SponsorDoor, Campaign)>> {
        if key.is_empty() {
            return Ok(None);
        }
        let Some(d) = self.db.one::<SponsorDoor>("WHERE station_id = $1 AND hash = $2", &[&station, &hash_token(key)]).await? else { return Ok(None) };
        Ok(self.db.get::<Campaign>(d.campaign_id).await?.map(|c| (d, c)))
    }

    /// The address of the page, or nothing when it is closed.
    pub fn door_url(&self, d: &SponsorDoor) -> String {
        if d.key.is_empty() { String::new() } else { self.url(&format!("/{}/sponsor/{}", self.engine(d.station_id).st().short_name, d.key)) }
    }

    /// Deletes the files that did not arrive whole, except the newest ones. Those nobody finishes go after a day, with those of the music.
    pub async fn drop_ad_parts(&self, campaign: i64, leave: usize) {
        let (dir, head) = (self.path("uploads"), format!("{}-", part_name(campaign)));
        let Ok(mut r) = tokio::fs::read_dir(&dir).await else { return };
        let mut l = vec![];
        while let Ok(Some(f)) = r.next_entry().await {
            if f.file_name().to_string_lossy().starts_with(&head) {
                l.push((f.metadata().await.and_then(|m| m.modified()).ok(), f.path()));
            }
        }
        l.sort();
        for (_, p) in l.iter().rev().skip(leave) {
            let _ = tokio::fs::remove_file(p).await;
        }
    }

    /// Checks what a sponsor sent and makes our own copy of it.
    pub async fn take_ad(&self, x: &mut SponsorAsk, sent: &Path) -> Result<()> {
        // One at a time: whoever sends them is not the one who pays for the processor.
        static READING: tokio::sync::Mutex<()> = tokio::sync::Mutex::const_new(());
        let _one = READING.lock().await;
        let Ok(i) = files::probe(sent).await else { refuse!("the_recording_cant_be_read") };
        if i.duration > MOST + 1.0 {
            refuse!("a_recording_lasts_n_minutes_at_most", "n" = (MOST / 60.0) as i64);
        }
        // What a file says about itself is not always true: this one reads it all.
        let Ok(Ok(loud)) = tokio::time::timeout(Duration::from_secs(60), files::loud(sent)).await else { refuse!("the_recording_cant_be_read") };
        x.length = check(&loud)?;
        tokio::fs::create_dir_all(self.path("sponsors")).await?;
        let out = Passing(self.tmp(".mp3"));
        if files::convert_bare(sent, &out.0, "mp3", 256).await.is_err() {
            refuse!("the_recording_cant_be_read"); // without what the file says of who made it
        }
        self.db.insert(x).await?;
        if let Err(e) = tokio::fs::rename(&out.0, self.ask_path(x.id)).await {
            self.db.delete::<SponsorAsk>(x.id).await?;
            return Err(e.into());
        }
        Ok(())
    }

    /// Takes a request away with its recording.
    pub async fn drop_ask(&self, id: i64) -> Result<()> {
        let _ = tokio::fs::remove_file(self.ask_path(id)).await;
        self.db.delete::<SponsorAsk>(id).await?;
        Ok(())
    }

    /// Does it with many of them. What is asked goes away with who asked: nothing of it is kept in the bin.
    pub async fn drop_asks(&self, which: &str, args: &[&(dyn ToSql + Sync)]) -> Result<()> {
        for id in self.db.list::<i64>(&format!("SELECT id FROM sponsor_asks WHERE {which}"), args).await? {
            self.drop_ask(id).await?;
        }
        Ok(())
    }

    /// Deletes what was uploaded and never sent, and the answers of long ago.
    pub(crate) async fn tend_asks(&self) -> Result<()> {
        let now = Time::now();
        self.drop_asks("state = 'draft' AND created_at < $1 OR answered_at < $2", &[&now.days(-1), &now.days(-KEPT)]).await
    }

    /// Puts a recording that got its yes among the music, in the folder of the sponsors.
    pub async fn keep_ad(&self, x: &SponsorAsk, c: &Campaign, lang: &str) -> Result<Media> {
        let storage = self.engine(x.station_id).st().media_storage_id;
        let dir = safe_name(&i18n::t(lang, "sponsors", &[]));
        let to = store::clean(&format!("{dir}/{}.mp3", safe_name(&format!("{} {}", c.name, x.name))));
        let to = crate::media::free_name(&self.driver(storage).await?, &to).await?;
        let tmp = Passing(self.tmp(".mp3")); // a copy: if something goes wrong the request is still whole
        if tokio::fs::copy(self.ask_path(x.id), &tmp.0).await.is_err() {
            refuse!("the_recording_is_gone");
        }
        let mut m = self.store_upload(storage, &to, &tmp.0).await?;
        (m.title, m.artist, m.artists) = (x.name.clone(), c.name.clone(), vec![c.name.clone()]);
        m.song_id = song_id(&m.artist, &m.title);
        let _ = self.save_tags(&mut m, false).await;
        self.db.update(&mut m, &["title", "artist", "artists", "song_id"]).await?;
        Ok(m)
    }

    /// Sends the answer, when there is an address to send it to. It is on their page anyway.
    pub fn tell_sponsor(&self, d: SponsorDoor, x: SponsorAsk) {
        if d.mail.is_empty() || d.key.is_empty() || !self.settings().mail_ready() {
            return;
        }
        let (e, lang) = (self.engine(d.station_id), either(&d.locale, &self.settings().locale).to_string());
        let what = match &x.plan {
            Some(_) => i18n::t(&lang, "the_days_and_hours_you_asked_for", &[]),
            None => i18n::t(&lang, "the_recording_name", &[("name", x.name.clone())]),
        };
        let mut lines = vec![what];
        if !x.answer.trim().is_empty() {
            lines.push(x.answer.trim().into());
        }
        let (link, name) = (self.door_url(&d), e.st().name.clone());
        tokio::spawn(async move {
            let say = |id: &str| i18n::t(&lang, id, &[("station", name.clone())]);
            let title = say(if x.state == "no" { "station_said_no" } else { "station_said_yes" });
            let (open, why) = (say("open_your_page"), say("why_this_mail_answer"));
            e.mail_month(&d.mail, &lang, &title, &lines, &open, &link, &why).await.noted("the answer to a sponsor did not leave");
        });
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn what_can_go_on_air() {
        let made = |seconds: f64, level: f64| check(&vec![level; (seconds * files::LOOKS) as usize]).map_err(|e| e.pack());
        assert_eq!(made(12.34, 3000.0).unwrap(), 12.3);
        assert!(made(300.5, 3000.0).is_ok());
        for (seconds, level, why) in [(302.0, 3000.0, "a_recording_lasts"), (1.0, 3000.0, "too_short"), (10.0, 0.0, "no_sound"), (10.0, 50.0, "no_sound")] {
            let e = made(seconds, level).unwrap_err();
            assert!(e.contains(why), "{e}");
        }
    }
}
