//! What the video of a station shows right now: the look, the card of the track, and over the picture one thing at a time, a comment
//! chosen by whoever is live, thanks to who gave something, the question of a quiz, the words of who asked for the track.

use crate::engine::Engine;
use crate::now::NowPlaying;
use crate::viewers::escape;
use crate::{App, Noted, Result};
use data::{Media, Station, Time, TrackLyrics};
use film::{Card, Comment, Line, Look, Picture, Poll, PollRow, read_lrc};
use regex::Regex;
use serde::Deserialize;
use std::collections::{HashMap, HashSet};
use std::path::PathBuf;
use std::sync::atomic::Ordering;
use std::sync::{Arc, LazyLock, Mutex};
use std::time::{Duration, SystemTime};
use tokio::time::sleep;
use video::Clip;

/// Seconds that the words of who asked for a track stay there.
const DEDICATION: f64 = 25.0;
/// Seconds before the archive of the lyrics is asked again: people keep adding songs to it.
const TRY_AGAIN: f64 = 30.0 * 86400.0;

/// The pictures of the last scene, already open.
#[derive(Default)]
pub(crate) struct Album(Mutex<HashMap<PathBuf, (Option<SystemTime>, Picture)>>);

impl Album {
    /// Opens these pictures, in the same order. The others are forgotten.
    async fn open(&self, want: Vec<Option<PathBuf>>) -> Vec<Option<Picture>> {
        let known = self.0.lock().unwrap().clone();
        let work = move || {
            let mut new = HashMap::new();
            let out = want.into_iter().map(|p| {
                let p = p?;
                let at = std::fs::metadata(&p).ok()?.modified().ok();
                let pic = known.get(&p).filter(|k| k.0 == at).map(|k| k.1.clone()).or_else(|| film::open(&p))?;
                new.insert(p, (at, pic.clone()));
                Some(pic)
            });
            let out: Vec<_> = out.collect();
            (out, new)
        };
        let Some((out, new)) = tokio::task::spawn_blocking(work).await.noted("the pictures of the video") else { return vec![] };
        *self.0.lock().unwrap() = new;
        out
    }
}

impl Engine {
    /// What the video is showing over the picture, if anything.
    pub async fn comment(&self) -> Option<Comment> {
        let now = Time::now();
        if let Some(c) = self.chosen().or_else(|| self.thanks_card(now)) {
            return Some(c);
        }
        if let Some(c) = self.quiz_card(now).await {
            return Some(c);
        }
        let d = self.deck.lock().await.now.as_ref().filter(|o| o.started_at.ago() < DEDICATION)?.dedication.clone()?;
        let author = if d.from.is_empty() { self.app.t("a_dedication", &[]) } else { self.app.t("a_dedication_from_name", &[("name", d.from)]) };
        Some(Comment { author, text: d.text })
    }

    /// The vote for the next track, as the video shows it.
    pub fn poll_card(&self) -> Option<Poll> {
        let c = &self.st().next_vote;
        let b = self.next_vote().filter(|_| c.video)?;
        let label = match b.winner {
            0.. => self.app.t("you_chose_the_next_track", &[]),
            _ if c.chat => self.app.t("choose_the_next_track_comment", &[("n", b.choices.len().to_string())]),
            _ => self.app.t("choose_the_next_track", &[]),
        };
        let share = |votes: i64| if b.total > 0 { votes as f64 / b.total as f64 } else { 0.0 };
        let row = |x: &crate::next_vote::Choice| PollRow { title: x.title.clone(), artist: x.artist.clone(), share: share(x.votes), votes: x.votes };
        Some(Poll { label, rows: b.choices.iter().map(row).collect(), winner: b.winner as i32 })
    }

    /// Describes what the video of the station shows right now.
    pub async fn video_scene(self: &Arc<Self>) -> (Look, Card, Option<Clip>) {
        let (st, a) = (self.st(), &self.app);
        let (b, v) = (&st.branding, &st.video);
        let brand = |has: &str, kind: &str| (!has.is_empty()).then(|| a.brand_path(&st, kind));
        let mut look = Look {
            station: st.name.clone(),
            tagline: b.tagline.clone(),
            address: if v.hide_address { String::new() } else { a.address_of(&st) },
            accent: film::color(&b.accent),
            bars: !v.still,
            layouts: v.layouts.clone(),
            ..Default::default()
        };
        let logo = brand(&b.logo, "logo").filter(|_| !v.layouts.is_empty());
        let mut want = vec![brand(&b.background, "background"), logo];
        let np = self.now_playing().await;
        let Some(now) = np.now.as_ref().filter(|_| np.online) else {
            let mut pics = self.screen.pictures.open(want).await.into_iter();
            (look.photo, look.logo) = (pics.next().flatten(), pics.next().flatten());
            return (look, self.pause_card(&st), None);
        };
        let mut c = Card {
            label: a.t("on_air_now", &[]),
            title: now.title.clone(),
            artist: now.artist.clone(),
            started: now.started_at.unwrap_or_default(),
            length: now.duration,
            poll: self.poll_card(),
            ..Default::default()
        };
        let mut covers = vec![]; // the first one that is there
        if np.live.active {
            c.label = a.t("live_with_name", &[("name", np.live.streamer.clone())]);
            if let Some(l) = self.live().filter(|l| l.art_at > 0) {
                covers.push(a.path("art/streamer").join(format!("{}.jpg", l.streamer)));
            }
        } else if let Some(n) = np.next.as_ref().filter(|_| !v.hide_next && c.poll.is_none()) {
            c.next = a.t("next_track_name", &[("name", n.text.clone())]);
        }
        let mut clip = None;
        let m = match now.media_id {
            Some(id) => a.db.get::<Media>(id).await.ok().flatten(),
            None => None,
        };
        if let Some(m) = m {
            if m.art_at > 0 {
                covers.push(a.media_art(&m.unique_id));
            }
            let filmed = m.has_video && !v.no_clips && !np.live.active;
            if v.lyrics && !filmed && !np.live.active {
                c.lyrics = self.lyrics_of(&m, v.lyrics_online, true).await;
                self.prepare_lyrics(&np, &st).await;
            }
            if (filmed || !c.lyrics.is_empty())
                && let Ok(d) = a.driver(m.storage_id).await
                && let Ok(p) = d.local(&m.path).await
            {
                let start = m.cue_in.or(m.auto_cue_in).unwrap_or(0.0);
                clip = Some(Clip { path: p.to_string_lossy().into_owned(), started: c.started, length: c.length, start, sound: !filmed });
            }
        }
        covers.extend(brand(&b.default_art, "default_art"));
        want.extend(covers.into_iter().map(Some));
        let mut pics = self.screen.pictures.open(want).await.into_iter();
        (look.photo, look.logo) = (pics.next().flatten(), pics.next().flatten());
        c.cover = pics.flatten().next();
        (c.comment, c.goal) = (self.comment().await, self.goal_bar(Time::now()).await);
        (look, c, clip)
    }

    fn pause_card(&self, st: &Station) -> Card {
        let say = &st.branding.offline_message;
        Card { title: if say.is_empty() { self.app.t("well_be_right_back", &[]) } else { say.clone() }, ..Default::default() }
    }

    /// Updates the picture. The wait makes up for the sound the video keeps in reserve.
    pub(crate) fn show_video(&self, wait: Duration) {
        let Some(v) = self.video() else { return };
        let me = self.app.engine(self.id);
        let turn = self.screen.scenes.fetch_add(1, Ordering::Relaxed) + 1;
        tokio::spawn(async move {
            let (look, card, clip) = me.video_scene().await;
            sleep(wait).await;
            if me.screen.shown.fetch_max(turn, Ordering::Relaxed) > turn {
                return; // a newer one is there already
            }
            v.show(look, card, clip);
            v.pause(me.pause_card(&me.st()));
        });
    }

    /// Draws the picture again after a change to the settings.
    pub fn refresh_video(&self) {
        self.show_video(Duration::ZERO);
    }

    // ------------------------------------------------------------ the lyrics that scroll

    /// The lyrics of a track, from the track itself when it has them with their times, or from LRCLIB, a free archive that learns artist
    /// and title. If they must be looked for, that happens aside, and then the picture is drawn again.
    async fn lyrics_of(self: &Arc<Self>, m: &Media, online: bool, now: bool) -> Vec<Line> {
        let l = read_lrc(&m.lyrics);
        if !l.is_empty() || !online || m.title.is_empty() || m.artist.is_empty() {
            return l;
        }
        let db = &self.app.db;
        let Ok(known) = db.one::<TrackLyrics>("WHERE media_id = $1", &[&m.id]).await else { return vec![] };
        if let Some(k) = known.filter(|k| k.song_id == m.song_id && (!k.text.is_empty() || k.checked_at.ago() < TRY_AGAIN)) {
            return read_lrc(&k.text);
        }
        if !self.app.lyrics.busy.lock().unwrap().insert(m.id) {
            return vec![];
        }
        let (me, m) = (self.clone(), m.clone());
        tokio::spawn(async move {
            let d = &me.app.lyrics;
            {
                let _turn = d.one.lock().await;
                match me.app.find_lyrics(&m.artist, &m.title, m.length).await {
                    Ok(text) => {
                        let mut k = TrackLyrics { media_id: m.id, song_id: m.song_id.clone(), text, checked_at: Time::now() };
                        if me.app.db.put(&mut k).await.noted("the lyrics of a track").is_some() && !k.text.is_empty() && now {
                            me.refresh_video();
                        }
                    }
                    Err(e) => {
                        tracing::info!(err = %e, "lyrics not available now");
                        sleep(Duration::from_secs(20)).await; // no insisting
                    }
                }
            }
            d.busy.lock().unwrap().remove(&m.id);
        });
        vec![]
    }

    /// Looks for the lyrics of the next track ahead of time, so they are there from the first second.
    async fn prepare_lyrics(self: &Arc<Self>, np: &NowPlaying, st: &Station) {
        if let Some(id) = np.next.as_ref().and_then(|n| n.media_id).filter(|_| st.video.lyrics && st.video.lyrics_online)
            && let Ok(Some(m)) = self.app.db.get::<Media>(id).await
        {
            self.lyrics_of(&m, true, false).await;
        }
    }
}

/// The tracks whose lyrics are being looked for.
#[derive(Default)]
pub(crate) struct Lyrics {
    busy: Mutex<HashSet<i64>>,
    /// LRCLIB asks for one request at a time.
    one: tokio::sync::Mutex<()>,
}

static EXTRAS: LazyLock<Regex> = LazyLock::new(|| {
    let words = r"remaster|version|edit|live|mix|feat|ft\.|bonus|mono|stereo";
    Regex::new(&format!(r"(?i)\s*[(\[][^)\]]*({words})[^)\]]*[)\]]|\s+-\s+.*(remaster|version|edit|mix).*$|\s+(feat|ft)\.?\s.*$")).unwrap()
});

/// The title as an archive has it, without "(Remastered 2011)".
fn plain_title(s: &str) -> String {
    EXTRAS.replace_all(s, "").trim().into()
}

impl App {
    /// Looks for lyrics with times, for a recording as long as ours: with another length they would drift.
    async fn find_lyrics(&self, artist: &str, title: &str, length: f64) -> Result<String> {
        let short = plain_title(title);
        let text = self.ask_lyrics(artist, title, length).await?;
        if !text.is_empty() || short.is_empty() || short == title {
            return Ok(text);
        }
        self.ask_lyrics(artist, &short, length).await
    }

    async fn ask_lyrics(&self, artist: &str, title: &str, length: f64) -> Result<String> {
        #[derive(Deserialize)]
        struct Song {
            #[serde(default)]
            duration: Option<f64>,
            #[serde(default, rename = "syncedLyrics")]
            synced: Option<String>,
        }
        let at = format!("{}/api/search?artist_name={}&track_name={}", crate::env("LRCLIB_URL", "https://lrclib.net"), escape(artist), escape(title));
        let list: Vec<Song> = serde_json::from_value(self.get_json(&at, Duration::from_secs(20)).await?)?;
        let (mut best, mut off) = (String::new(), 3.0);
        for s in list {
            let (d, text) = ((s.duration.unwrap_or(0.0) - length).abs(), s.synced.unwrap_or_default());
            if d < off && !read_lrc(&text).is_empty() {
                (best, off) = (text, d);
            }
        }
        Ok(best)
    }

    /// What people type to find a station.
    pub(crate) fn address_of(&self, st: &Station) -> String {
        let s = self.settings();
        let Some(host) = url::Url::parse(&s.base_url).ok().and_then(|u| u.host_str().map(str::to_string)).filter(|h| h != "localhost") else {
            return String::new();
        };
        if s.main_station_id == st.id { host } else { format!("{host}/{}", st.short_name) }
    }
}

#[cfg(test)]
mod tests {
    use super::plain_title;

    #[test]
    fn titles_for_an_archive() {
        for (s, want) in [
            ("Blue Sky (Remastered 2011)", "Blue Sky"),
            ("Blue Sky - 2009 Remaster", "Blue Sky"),
            ("Blue Sky feat. Anna", "Blue Sky"),
            ("Blue Sky [Live at Home] (Part 2)", "Blue Sky (Part 2)"),
            ("Blue - Sky", "Blue - Sky"),
            ("Live", "Live"),
        ] {
            assert_eq!(plain_title(s), want);
        }
    }
}
