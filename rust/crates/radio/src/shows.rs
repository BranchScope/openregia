//! A show gathers what people know as one thing: the playlists and the DJs it is made of, with their times, its hosts, its recordings, the
//! podcast these become, the poster before each start, and the alerts for whoever does not want to miss it.

use crate::engine::Engine;
use crate::live::dj_name;
use crate::nights::{FOLLOWS_NOTHING, Follows};
use crate::podcast::episode_path;
use crate::webhooks::ShowSoon;
use crate::{App, Noted, Result, either, ext, refuse, safe_name, said, token};
use base::{i18n, schedule};
use data::{Episode, LiveSession, Podcast, ScheduleItem, Show, Station, Streamer, Time};
use jiff::ZonedDateTime;
use std::collections::HashMap;
use std::path::PathBuf;
use std::sync::{Arc, Mutex};

/// Minutes before the start.
const USUAL_NOTICE: i64 = 30;
const LATE: f64 = 180.0;

/// The pictures already drawn: the page of a show asks for them again and again.
#[derive(Default)]
pub(crate) struct Posters(Mutex<HashMap<String, Arc<Vec<u8>>>>);

const PLAYLISTS: &str = "playlist_id IN (SELECT id FROM playlists WHERE station_id = $1 AND id = ANY ($2) AND is_enabled)";

/// How many seconds before the start a show is announced. Zero means never.
pub fn notice(sh: &Show) -> f64 {
    60.0 * match sh.announce {
        n if n < 0 => 0,
        0 => USUAL_NOTICE,
        n => n,
    } as f64
}

/// Writes a moment of the coming days as people say it: "Today, 9:00 PM", "Friday, 9:00 PM".
pub fn when_it_is(lang: &str, t: &ZonedDateTime, now: &ZonedDateTime) -> String {
    const DAYS: [&str; 7] = ["monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"];
    let id = if t.date() == now.date() {
        "today"
    } else if now.date().tomorrow().is_ok_and(|d| d == t.date()) {
        "tomorrow"
    } else {
        DAYS[t.date().weekday().to_monday_zero_offset() as usize]
    };
    let word = i18n::t(lang, id, &[]);
    let mut c = word.chars();
    let first: String = c.next().map(|c| c.to_uppercase().collect()).unwrap_or_default();
    format!("{first}{}, {}", c.as_str(), i18n::show(lang, &i18n::clock(&t.strftime("%H:%M").to_string())))
}

impl App {
    /// The times of the playlists and of the DJs of a show, together.
    pub async fn show_times(&self, sh: &Show) -> Result<Vec<ScheduleItem>> {
        let sql = format!(
            "WHERE {PLAYLISTS} OR event_id IS NULL AND streamer_id IN (SELECT id FROM streamers WHERE station_id = $1 AND id = ANY ($3) AND is_active) ORDER BY id"
        );
        Ok(self.db.all(&sql, &[&sh.station_id, &sh.playlists, &sh.streamers]).await?)
    }

    async fn playlist_times(&self, sh: &Show) -> Result<Vec<ScheduleItem>> {
        if sh.playlists.is_empty() {
            return Ok(vec![]);
        }
        Ok(self.db.all(&format!("WHERE {PLAYLISTS}"), &[&sh.station_id, &sh.playlists]).await?)
    }

    /// The first start of a show after a moment, within a week.
    pub async fn next_start(&self, sh: &Show, now: Time) -> Result<Option<Time>> {
        let (times, zone) = (self.show_times(sh).await?, self.engine(sh.station_id).zone());
        let l = schedule::between(&times, &now.at(&zone), &now.days(7).at(&zone));
        Ok(l.into_iter().find(|(_, o)| !o.point && o.start > now).map(|(_, o)| o.start))
    }

    /// Every minute: the shows made of playlists start by the clock.
    pub(crate) async fn alert_shows(&self) -> Result<()> {
        for e in self.running() {
            let now = Time::now();
            for sh in self.db.all::<Show>("WHERE station_id = $1 AND is_enabled AND alerts AND playlists <> '[]'", &[&e.id]).await? {
                let (items, zone) = (self.playlist_times(&sh).await?, e.zone());
                let new = |o: &schedule::Occurrence| !o.point && o.start <= now && now.since(o.start) < LATE && sh.alerted_at.is_none_or(|a| a < o.start);
                if schedule::between(&items, &now.plus(-LATE).at(&zone), &now.plus(1.0).at(&zone)).iter().any(|(_, o)| new(o)) {
                    self.show_starts(&e, &sh).await?;
                }
            }
        }
        Ok(())
    }

    /// Tells who follows the show of a DJ that the DJ is on air. Coming back after a drop is not a new start.
    pub(crate) async fn alert_live(&self, station: i64, streamer: i64) {
        let l = self.db.all::<Show>("WHERE station_id = $1 AND is_enabled AND alerts AND streamers @> to_jsonb($2::int8)", &[&station, &streamer]).await;
        for sh in l.noted("the shows of a DJ").unwrap_or_default() {
            if sh.alerted_at.is_none_or(|t| t.ago() > 3.0 * 3600.0) {
                self.show_starts(&self.engine(station), &sh).await.noted("the alerts of a show");
            }
        }
    }

    async fn show_starts(&self, e: &Engine, sh: &Show) -> Result<()> {
        // Only one of two that arrive together.
        let sql = "UPDATE shows SET alerted_at = now() WHERE id = $1 AND alerted_at IS NOT DISTINCT FROM $2";
        if self.db.run(sql, &[&sh.id, &sh.alerted_at]).await? > 0 && e.st().enable_public_page {
            let (me, st, sh) = (self.arc(), e.st(), sh.clone());
            tokio::spawn(async move { me.alert(&st, &sh).await.noted("the alerts of a show") });
        }
        Ok(())
    }

    pub fn show_art(&self, id: i64) -> PathBuf {
        self.path("art/show").join(format!("{id}.jpg"))
    }

    /// Turns the recording of a live show into an episode of the podcast of its show, which begins with it if there is none.
    pub async fn show_episode(&self, sh: &mut Show, l: &mut LiveSession) -> Result<Episode> {
        let st = self.engine(sh.station_id).st();
        if l.recording_path.is_empty() {
            refuse!("this_show_was_not_recorded");
        }
        let mut p = match sh.podcast_id {
            Some(id) => self.db.one::<Podcast>("WHERE station_id = $1 AND id = $2", &[&sh.station_id, &id]).await?,
            None => None,
        };
        let hosts = sh.hosts.join(", ");
        if p.is_none() {
            let n = Podcast { title: sh.name.clone(), description: sh.text.clone(), author: hosts.clone(), ..Default::default() };
            let mut n = self.new_podcast(&st, n).await?;
            if let Ok(b) = tokio::fs::read(self.show_art(sh.id)).await
                && self.save_image(&b, &self.path("art/podcast").join(format!("{}.jpg", n.id)), 3000).await.is_ok()
            {
                n.art_at = base::time::unix();
                self.db.update(&mut n, &["art_at"]).await?;
            }
            sh.podcast_id = Some(n.id);
            self.db.update(sh, &["podcast_id"]).await?;
            p = Some(n);
        }
        self.recording_episode(&st, &p.unwrap_or_default(), l, &sh.name, &hosts).await
    }

    async fn new_podcast(&self, st: &Station, p: Podcast) -> Result<Podcast> {
        let mut p = Podcast {
            station_id: st.id,
            storage_id: st.podcasts_storage_id,
            guid: token(16),
            language: self.settings().locale.clone(),
            author: either(&p.author, &st.name).into(),
            is_enabled: true,
            source: "manual".into(),
            created_at: Time::now(),
            ..p
        };
        self.db.insert(&mut p).await?;
        Ok(p)
    }

    /// Publishes a recording in a podcast, which is created if it is a new one.
    pub async fn publish_recording(&self, st: &Station, l: &mut LiveSession, p: Podcast, title: &str) -> Result<Episode> {
        if l.recording_path.is_empty() {
            refuse!("this_show_was_not_recorded");
        }
        let p = if p.id == 0 { self.new_podcast(st, p).await? } else { p };
        self.episode(st, &p, l, title, "").await
    }

    /// Copies a recording into a podcast, with its day next to the title.
    pub(crate) async fn recording_episode(&self, st: &Station, p: &Podcast, l: &mut LiveSession, title: &str, about: &str) -> Result<Episode> {
        let day = l.started_at.at(&self.engine(st.id).zone()).date();
        self.episode(st, p, l, &format!("{title}, {day}"), about).await
    }

    async fn episode(&self, st: &Station, p: &Podcast, l: &mut LiveSession, title: &str, about: &str) -> Result<Episode> {
        let mut e = Episode {
            podcast_id: p.id,
            guid: token(12),
            title: title.into(),
            description: about.into(),
            publish_at: Some(Time::now()),
            created_at: Time::now(),
            ..Default::default()
        };
        self.db.insert(&mut e).await?;
        if let Err(err) = self.fill_episode(st, p, l, &mut e).await {
            self.db.delete::<Episode>(e.id).await?;
            return Err(err);
        }
        l.episode_id = Some(e.id);
        self.db.update(l, &["episode_id"]).await?;
        Ok(e)
    }

    /// Puts the edited copy of a recording in the episode already made from it.
    pub async fn replace_episode(&self, st: &Station, l: &LiveSession) -> Result<()> {
        let mut e: Episode = self.db.get(l.episode_id.unwrap_or(0)).await?.ok_or(crate::Error::Missing)?;
        let p: Podcast = self.db.get(e.podcast_id).await?.ok_or(crate::Error::Missing)?;
        // One of the library stays there.
        let old = if e.media_id.is_some() { String::new() } else { e.media_path.clone() };
        self.fill_episode(st, &p, l, &mut e).await?;
        if !old.is_empty() && old != e.media_path {
            let _ = self.discard(p.storage_id, &self.driver(p.storage_id).await?, &old).await;
        }
        Ok(())
    }

    /// Fills an episode with a recording, or with its edited copy if there is one.
    async fn fill_episode(&self, st: &Station, p: &Podcast, l: &LiveSession, e: &mut Episode) -> Result<()> {
        let (from, to) = (self.driver(st.recordings_storage_id).await?, self.driver(p.storage_id).await?);
        let file = either(&l.edited_path, l.sound());
        let end = ext(file).to_lowercase();
        let tmp = crate::outside::Part(self.tmp(&end));
        let mut sound = from.open(file, 0, None).await.map_err(|_| said!("the_recording_is_no_longer_there"))?;
        let mut out = tokio::fs::File::create(&tmp.0).await?;
        let size = tokio::io::copy(&mut sound, &mut out).await? as i64;
        tokio::io::AsyncWriteExt::flush(&mut out).await?;
        let info = files::probe(&tmp.0).await.map_err(|_| said!("the_file_isnt_valid_audio"))?;
        let path = episode_path(p.id, e.id, file);
        to.put(&path, &tmp.0).await?;
        let name = safe_name(&e.title) + &end;
        (e.mime, e.media_path, e.media_name) = (files::mime(&name).into(), path, name);
        (e.size, e.length, e.media_id) = (size, info.duration, None);
        let cuts = if l.edited_path.is_empty() { vec![] } else { l.cuts.clone() };
        if e.recording_id == Some(l.id) {
            e.chapters = crate::chapters::moved(&e.chapters, &e.cuts, &cuts);
        }
        (e.recording_id, e.cuts) = (Some(l.id), cuts);
        self.save_sound(p, e).await
    }

    /// Publishes a new recording by itself, for the shows that want so.
    pub(crate) async fn publish_live(&self, l: &LiveSession) {
        let sql = "WHERE station_id = $1 AND is_enabled AND auto_publish AND streamers @> to_jsonb($2::int8) ORDER BY id";
        let sh = self.db.one::<Show>(sql, &[&l.station_id, &l.streamer_id]).await.noted("the show of a DJ").flatten();
        if let Some(mut sh) = sh {
            let no = match self.against(l.station_id, l.id, "podcast").await {
                Ok(n) => n,
                Err(e) => return tracing::warn!(station = l.station_id, recording = l.id, err = %e, "recording not published by itself"),
            };
            if no > 0 {
                return tracing::info!(station = l.station_id, recording = l.id, guests = no, "recording not published by itself: not every guest agrees");
            }
            self.show_episode(&mut sh, &mut l.clone()).await.noted("a recording was not published");
        }
    }

    /// Removes what a show leaves behind. Its podcast stays.
    pub async fn drop_show(&self, sh: &Show) -> Result<()> {
        self.discard_local(&self.show_art(sh.id)).await;
        let sql = "UPDATE push_subs SET shows = coalesce((SELECT jsonb_agg(x) FROM jsonb_array_elements(shows) x WHERE x <> to_jsonb($2::int8)), '[]')
            WHERE station_id = $1 AND shows @> to_jsonb($2::int8)";
        self.db.run(sql, &[&sh.station_id, &sh.id]).await?;
        self.db.run(&format!("DELETE FROM push_subs WHERE station_id = $1 AND {FOLLOWS_NOTHING}"), &[&sh.station_id]).await?;
        Ok(())
    }

    /// Draws the poster of a show, for its next start.
    pub async fn show_poster(&self, sh: &Show, shape: &str, lang: &str) -> Result<Arc<Vec<u8>>> {
        let e = self.engine(sh.station_id);
        let (st, now) = (e.st(), Time::now());
        let when = match self.next_start(sh, now).await? {
            Some(t) => when_it_is(lang, &t.at(&e.zone()), &now.at(&e.zone())),
            None => st.name.clone(),
        };
        let (address, accent) = (self.address_of(&st), film::color(&st.branding.accent));
        let key = format!("{:?}", (sh.id, shape, &when, &sh.name, &sh.hosts, sh.art_at, &st.name, accent, &address));
        if let Some(b) = self.posters.0.lock().unwrap().get(&key) {
            return Ok(b.clone());
        }
        let (art, size) = (self.show_art(sh.id), film::poster_size(shape).unwrap_or(film::Size::new(1080, 1080)));
        let mut p = film::Poster { when, name: sh.name.clone(), hosts: sh.hosts.join(", "), station: st.name.clone(), address, accent, picture: None };
        let draw = move || {
            p.picture = film::open(&art);
            p.jpeg(size)
        };
        let b = Arc::new(tokio::task::spawn_blocking(draw).await.map_err(crate::other)?);
        let mut done = self.posters.0.lock().unwrap();
        if done.len() > 60 {
            done.clear();
        }
        done.insert(key, b.clone());
        Ok(b)
    }

    pub(crate) async fn show_soon(&self, sh: &Show, starts: Time) -> Result<ShowSoon> {
        let (e, lang) = (self.engine(sh.station_id), self.settings().locale.clone());
        let (st, page) = (e.st(), sh.is_enabled && e.st().enable_public_page);
        let picture = self.show_poster(sh, "square", &lang).await?.to_vec();
        Ok(ShowSoon {
            id: sh.id,
            name: sh.name.clone(),
            hosts: sh.hosts.clone(),
            starts,
            when: when_it_is(&lang, &starts.at(&e.zone()), &Time::now().at(&e.zone())),
            url: self.url(&if page { format!("/{}/show/{}", st.short_name, sh.id) } else { format!("/{}", st.short_name) }),
            poster: self.url(&format!("/api/public/{}/shows/{}/poster.jpg", st.short_name, sh.id)),
            picture,
        })
    }

    /// Every minute. Every start is announced once.
    pub(crate) async fn announce_shows(&self) -> Result<()> {
        for e in self.running() {
            let sql = "SELECT EXISTS (SELECT 1 FROM webhooks WHERE station_id = $1 AND is_enabled AND triggers @> '[\"show_soon\"]')
                OR EXISTS (SELECT 1 FROM automations WHERE station_id = $1 AND is_enabled AND trigger = 'show_soon')";
            if !self.db.value::<bool>(sql, &[&e.id]).await? {
                continue;
            }
            let now = Time::now();
            for sh in self.db.all::<Show>("WHERE station_id = $1 AND is_enabled AND announce >= 0", &[&e.id]).await? {
                let Some(t) = self.next_start(&sh, now).await? else { continue };
                if t.since(now) > notice(&sh) || sh.announced_for.is_some_and(|a| t.since(a).abs() < 1800.0) {
                    continue;
                }
                let sql = "UPDATE shows SET announced_for = $3 WHERE id = $1 AND announced_for IS NOT DISTINCT FROM $2";
                if self.db.run(sql, &[&sh.id, &sh.announced_for, &t]).await? == 0 {
                    continue;
                }
                let Some(s) = self.show_soon(&sh, t).await.noted("a poster was not drawn") else { continue };
                let mut np = e.now_playing().await;
                np.show = Some(Box::new(s));
                self.fire(e.id, "show_soon", Some(Arc::new(np))).await;
            }
        }
        Ok(())
    }

    /// Writes to whoever asked to know when a show starts, each in their own language.
    async fn alert(&self, st: &Station, sh: &Show) -> Result<()> {
        let message = |lang: &str| crate::push::PushMessage {
            title: sh.name.clone(),
            body: i18n::t(lang, "on_air_now_on_station", &[("station", st.name.clone())]),
            icon: format!("/api/public/{}/shows/{}/art.jpg", st.short_name, sh.id),
            url: format!("/{}/show/{}", st.short_name, sh.id),
            tag: format!("show-{}", sh.id),
            ..Default::default()
        };
        self.push_to(st.id, Follows::Show, sh.id, message).await
    }

    /// The name of a DJ of a recording.
    pub(crate) async fn host_of(&self, l: &LiveSession) -> Result<Option<String>> {
        Ok(self.db.get::<Streamer>(l.streamer_id).await?.map(|d| dj_name(&d).to_string()))
    }
}

impl Engine {
    /// Whether a show is on air: its DJ is live, or it is the time of one of its playlists.
    pub async fn show_on_air(&self, sh: &Show) -> Result<bool> {
        if !self.running() {
            return Ok(false);
        }
        if let Some(l) = self.live() {
            return Ok(sh.streamers.contains(&l.streamer));
        }
        Ok(schedule::active(&self.app.playlist_times(sh).await?, &Time::now().at(&self.zone())))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn days_as_people_say_them() {
        base::i18n::load(std::path::Path::new("../../../locales"));
        let at = |d, h| jiff::civil::date(2026, 12, d).at(h, 5, 0, 0).in_tz("Europe/Rome").unwrap();
        let now = at(30, 22);
        for (t, day) in [(at(30, 23), "Today"), (at(31, 1), "Tomorrow"), (at(29, 1), "Tuesday")] {
            assert!(when_it_is("en", &t, &now).starts_with(&format!("{day}, ")), "{}", when_it_is("en", &t, &now));
        }
        assert_eq!(when_it_is("it", &at(31, 21), &now), "Domani, 21:05");
    }

    #[test]
    fn how_long_before() {
        let n = |announce| notice(&Show { announce, ..Default::default() });
        assert_eq!([n(-1), n(0), n(10)], [0.0, 1800.0, 600.0]);
    }
}
