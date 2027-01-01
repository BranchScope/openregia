//! Checks a station and explains in plain words what is wrong and where to fix it.

use crate::{Engine, Result};
use base::i18n::clock;
use base::{note, schedule};
use data::{Automation, Playlist, StorageLocation, Time, kind};
use jiff::ToSpan;
use serde::Serialize;

#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct Check {
    /// error, warning, info, ok
    pub level: &'static str,
    pub title: String,
    pub detail: String,
    /// The section of the management area where it gets fixed.
    pub link: String,
    pub link_text: String,
}

impl Check {
    pub fn new(level: &'static str, title: String, detail: String, link: &str, text: &str) -> Check {
        Check { level, title, detail, link: link.into(), link_text: if text.is_empty() { String::new() } else { note(text, &[]) } }
    }

    pub(crate) fn ok(title: String) -> Check {
        Check::new("ok", title, String::new(), "", "")
    }
}

const DAYS: [&str; 7] = ["monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"];

impl Engine {
    pub async fn health(&self) -> Result<Vec<Check>> {
        let (st, db) = (self.st(), &self.app.db);
        let mut out = vec![];
        let mut add = |level, title: String, detail: String, link: &str, text: &str| out.push(Check::new(level, title, detail, link, text));
        let n = |id: &str| note(id, &[]);
        let is = self.status();
        if !st.is_enabled {
            add("error", n("the_station_is_disabled"), n("as_long_as_it_stays_like"), "settings", "open_the_settings");
        } else if !is.running {
            add("error", n("the_station_is_off"), if is.last_error.is_empty() { n("press_go_on_air_to_start") } else { is.last_error.clone() }, "", "");
        } else if is.restarts > 2 {
            add("warning", n("the_audio_engine_restarted_several_times"), is.last_error.clone(), "logs", "see_the_logs");
        } else if !is.last_error.is_empty() {
            add("warning", is.last_error.clone(), String::new(), "audio", "open_the_qualities"); // it plays, but not as somebody wanted
        }
        let sql = "SELECT count(DISTINCT pm.media_id) FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id
			WHERE p.station_id = $1 AND p.is_enabled AND p.type = 'default' AND NOT p.is_jingle";
        let songs: i64 = db.value(sql, &[&st.id]).await?;
        let media: i64 = db.value("SELECT count(*) FROM media WHERE storage_id = $1", &[&st.media_storage_id]).await?;
        let pls = self.read_playlists().await?;
        // The playlists with something in them.
        let sql = "SELECT DISTINCT pm.playlist_id FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE p.station_id = $1 AND p.is_enabled";
        let filled: Vec<i64> = db.list(sql, &[&st.id]).await?;
        let remote = pls.iter().any(|p| p.source == kind::REMOTE);
        let always = pls.iter().any(|p| p.schedule.is_empty() && p.r#type == kind::DEFAULT && (filled.contains(&p.id) || p.source != kind::SONGS));
        if media == 0 && !remote {
            add("error", n("theres_no_music"), n("upload_some_tracks_to_get"), "music", "upload_music");
        } else if songs == 0 && !remote {
            add("error", n("the_playlists_are_empty"), n("the_tracks_are_there"), "music", "assign_the_tracks");
        } else if songs > 0 && songs < 15 {
            add("info", note("only_n_tracks_in_rotation", &[("n", &songs)]), n("with_few_tracks_repeats_are_unavoidable"), "music", "add_music");
        }
        if (songs > 0 || remote)
            && !always
            && let Some(gap) = self.schedule_gap(&pls)
        {
            let at = gap.at(&self.zone());
            let day = n(DAYS[at.weekday().to_monday_zero_offset() as usize]);
            let what = note("nothing_is_planned_from_time", &[("time", &clock(&at.strftime("%H:%M").to_string())), ("day", &day)]);
            add("warning", n("theres_a_gap_in_the_schedule"), what, "schedule", "open_the_schedule");
        }
        for p in pls.iter().filter(|p| p.source == kind::SONGS && !p.schedule.is_empty() && !filled.contains(&p.id)) {
            add("warning", note("the_playlist_name_is_scheduled", &[("name", &p.name)]), n("the_playlists_in_rotation_will_play"), "playlists", "open_the_playlists");
        }
        let today = Time::now().at(&self.zone()).strftime("%Y-%m-%d").to_string();
        let sql = "SELECT c.name FROM campaigns c WHERE c.station_id = $1 AND c.is_enabled AND (c.start_date = '' OR c.start_date <= $2) AND (c.end_date = '' OR c.end_date >= $2)
			AND NOT EXISTS (SELECT 1 FROM media m WHERE m.storage_id = $3 AND coalesce(c.spots, '[]')::jsonb @> to_jsonb(m.id)) ORDER BY c.id";
        for name in db.list::<String>(sql, &[&st.id, &today, &st.media_storage_id]).await? {
            add("warning", note("the_sponsor_name_has_nothing_to_play", &[("name", &name)]), n("its_recordings_are_no_longer_in_music"), "sponsors", "open_the_sponsors");
        }
        for mut a in db.all::<Automation>("WHERE station_id = $1 AND is_enabled ORDER BY id", &[&st.id]).await? {
            if self.app.check_automation(&mut a).await.is_err() {
                let what = note("the_automation_name_uses_something_deleted", &[("name", &a.name)]);
                add("warning", what, n("open_it_and_choose_again"), "integrations/automations", "open_the_automations");
            }
        }
        let mounts = self.mounts();
        if mounts.is_empty() {
            add("error", n("no_address_to_listen_on"), n("at_least_one_quality"), "audio", "add_a_quality");
        } else if !mounts.iter().any(|m| m.is_visible) {
            add("warning", n("no_quality_is_visible"), n("the_public_page_has_nothing"), "audio", "open_the_qualities");
        }
        let bad: i64 = db.value("SELECT count(*) FROM unprocessable_media WHERE storage_id = $1", &[&st.media_storage_id]).await?;
        if bad > 0 {
            add("warning", note("unreadable_files_n", &[("n", &bad)]), n("theyre_damaged_or_in_an_unsupported"), "music?filter=errors", "see_the_files");
        }
        let sql = "SELECT count(*) FROM media m WHERE m.storage_id = $1 AND NOT EXISTS
			(SELECT 1 FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE pm.media_id = m.id AND p.station_id = $2)";
        let outside: i64 = db.value(sql, &[&st.media_storage_id, &st.id]).await?;
        if outside > 0 && songs > 0 {
            add("info", note("tracks_outside_any_playlist_n", &[("n", &outside)]), n("they_will_never_go_on_air"), "music?filter=no-playlist", "see_the_tracks");
        }
        let hooks: i64 = db.value("SELECT count(*) FROM webhooks WHERE station_id = $1 AND is_enabled AND last_error <> ''", &[&st.id]).await?;
        if hooks > 0 {
            add("warning", note("integrations_that_arent_working_n", &[("n", &hooks)]), n("the_last_delivery_failed"), "integrations", "see_the_integrations");
        }
        if let Some(l) = db.get::<StorageLocation>(st.media_storage_id).await? {
            if l.adapter != "local" {
                let d = self.app.driver(l.id).await;
                let here = note("name_isnt_responding_the_station_goes", &[("name", &l.name)]);
                let gone = note("meanwhile_the_tracks_already_downloaded_keep", &[("name", &l.name)]);
                match d {
                    Ok(d) if d.on_mirror() => add("warning", n("music_comes_from_the_second_copy"), here, "/system/storage", "see_the_storage"),
                    Ok(d) if !d.down() => {}
                    _ => add("error", n("the_music_storage_isnt_responding"), gone, "/system/storage", "see_the_storage"),
                }
            }
            if l.quota_bytes > 0 && l.used_bytes > l.quota_bytes / 10 * 9 {
                let used = note("percent_percent_used", &[("percent", &(l.used_bytes * 100 / l.quota_bytes))]);
                add("warning", n("space_for_music_is_almost_full"), used, "music", "free_up_space");
            }
        }
        if let Some(l) = self.live().filter(|l| l.deaf.load(std::sync::atomic::Ordering::Relaxed)) {
            add("error", note("nobody_hears_the_live_of_name", &[("name", &l.name)]), n("the_audio_engine_cannot_read_their_sound"), "logs", "see_the_logs");
        }
        if is.running && self.deck.lock().await.silent {
            add("error", n("silence_on_air"), n("no_audio_has_come_out"), "queue", "check_the_queue");
        }
        if self.app.settings().base_url.is_empty() {
            add("info", n("the_public_address_is_missing"), n("its_needed_for_shared_links_podcasts"), "/system", "set_it");
        }
        Ok(out)
    }

    /// Looks for a moment with nothing planned in the coming week.
    fn schedule_gap(&self, pls: &[Playlist]) -> Option<Time> {
        let now = Time::from_unix(Time::now().unix() / 60 * 60);
        let from = now.at(&self.zone());
        let to = from.checked_add(7.days()).ok()?;
        let end = Time::from_unix(to.timestamp().as_second());
        let slots: Vec<_> = pls.iter().filter(|p| p.r#type == kind::DEFAULT).flat_map(|p| schedule::between(&p.schedule, &from, &to)).map(|s| s.1).collect();
        let mut at = now;
        while at < end {
            match slots.iter().filter(|s| s.start <= at && s.end > at).map(|s| s.end).max() {
                Some(e) => at = e,
                None => return Some(at),
            }
        }
        None
    }
}
