//! The automatic host: a synthetic voice that says what has just played and what comes next.

use super::*;
use crate::{one_line, short};
use base::note;
use data::{HostConfig, Time};
use regex::Regex;
use std::sync::atomic::Ordering;

/// The pieces of a title nobody says aloud: "(feat. X)", "[Official Video]", "- 2011 Remaster".
static EXTRAS: LazyLock<Regex> = LazyLock::new(|| {
    Regex::new(
        r"(?i)\s*[(\[][^)\]]*\b(feat|ft|with|official|video|audio|lyrics?|remaster(ed)?|version|edit|mix|live|mono|stereo|bonus)\b[^)\]]*[)\]]|\s+-\s+[^-]*\b(remaster(ed)?|version|edit|mono|stereo)\b[^-]*$",
    )
    .unwrap()
});

pub fn sayable(s: &str) -> String {
    let short = EXTRAS.replace_all(s, "");
    let s = if short.trim().is_empty() { s } else { short.trim() };
    one_line(s).replace('_', " ").replace('"', "").replace("  ", " ").trim().into()
}

/// How many ways there are to say each thing, so that it does not always sound the same.
fn ways(kind: &str) -> &'static [&'static str] {
    match kind {
        "before" => &["host_before_1", "host_before_2", "host_before_3"],
        "after" => &["host_after_1", "host_after_2", "host_after_3"],
        "both" => &["host_both_1", "host_both_2"],
        "station" => &["host_station_1", "host_station_2", "host_station_3"],
        _ => &["host_request_1", "host_request_2"],
    }
}

#[derive(Clone, Default)]
pub(crate) struct Song {
    title: String,
    artist: String,
    asked: String,
}

impl Song {
    fn whole(&self) -> bool {
        !self.title.is_empty() && !self.artist.is_empty()
    }
}

impl Engine {
    /// Makes up what to say. The turn picks a different way each time.
    fn host_words(&self, h: &HostConfig, turn: usize, was: Option<&Song>, next: Option<&Song>, at: Time) -> String {
        let lang = voice_lang(&h.voice);
        let way = |kind: &str, args: &[(&str, String)]| {
            let w = ways(kind);
            base::i18n::t(&lang, w[(turn % 3 + turn / 3 + kind.len()) % w.len()], args) // each pair of sentences comes round after a long while
        };
        let name = self.st().name.clone();
        let at = at.at(&self.zone());
        let say = |s: &str| named(&h.voice, &sayable(s), false);
        let stress = |s: &str| named(&h.voice, &sayable(s), true);
        let mut out = vec![];
        let before = was.filter(|s| h.before && s.whole());
        let after = next.filter(|s| h.after && s.whole());
        let both = before.is_some() && after.is_some() && turn % 3 == 2;
        if let Some(s) = before.filter(|_| !both) {
            out.push(way("before", &[("title", say(&s.title)), ("artist", say(&s.artist))]));
        }
        // One thing more, never the same twice in a row.
        let mut more: Vec<String> =
            h.lines.iter().map(|l| l.trim()).filter(|l| !l.is_empty()).map(|l| l.replace("{station}", &name).replace("{time}", &spoken_time(&lang, &at))).collect();
        if h.station {
            more.push(way("station", &[("station", name.clone())]));
        }
        if h.clock {
            more.push(spoken_time(&lang, &at));
        }
        if !more.is_empty() {
            out.push(more.swap_remove(turn % more.len()));
        }
        if let Some(n) = next.filter(|n| h.requests && !n.asked.is_empty()) {
            out.push(way("request", &[("name", sayable(&n.asked))]));
        }
        match (before, after) {
            (Some(b), Some(a)) if both => {
                let args = [("title", say(&b.title)), ("artist", say(&b.artist)), ("next_title", stress(&a.title)), ("next_artist", say(&a.artist))];
                out.insert(0, way("both", &args));
            }
            (_, Some(a)) => out.push(way("after", &[("title", stress(&a.title)), ("artist", say(&a.artist))])),
            _ => {}
        }
        out.join(" ")
    }

    /// Prepares what the automatic host says between the tracks around it. The next one does not change any more: its name has been said.
    pub(super) async fn host_break(&self, q: &QueueItem) -> Result<(PathBuf, Option<i64>)> {
        let (mut was, mut next, mut follows, mut track, mut found) = (None, None, 0, None, false);
        let rows = {
            let d = self.deck.lock().await;
            if let Some(n) = d.now.as_ref().filter(|n| !n.is_jingle && !n.is_live) {
                was = Some(Song { title: n.title.clone(), artist: n.artist.clone(), ..Default::default() });
            }
            self.rows().await
        };
        for r in rows {
            if r.id == q.id {
                found = true;
            } else if r.is_jingle || r.media_id.is_none() {
            } else if !found {
                was = Some(Song { title: r.title, artist: r.artist, ..Default::default() });
            } else {
                let mut s = Song { title: r.title, artist: r.artist, ..Default::default() };
                if let Some(id) = r.request_id {
                    let who: Vec<String> = self.app.db.list("SELECT name FROM song_requests WHERE id = $1", &[&id]).await?;
                    s.asked = who.into_iter().next().unwrap_or_default();
                }
                (next, follows, track) = (Some(s), r.id, r.media_id);
                break;
            }
        }
        let h = self.st().host.clone();
        let turn = self.host_turn.fetch_add(1, Ordering::Relaxed) + 1;
        let text = self.host_words(&h, turn, was.as_ref(), next.as_ref(), q.play_at);
        let file = self.speak(&h.voice, &text, h.speed, SPEAK_IN).await?;
        self.app.db.run("UPDATE queue_items SET manual = true WHERE id = $1 AND station_id = $2", &[&follows, &self.id]).await?;
        Ok((file, track))
    }

    /// What the host could say now, with the tracks of the station.
    pub async fn host_example(&self, h: &HostConfig, turn: usize) -> Result<String> {
        let mut was = self.on_air_now().await.filter(|n| !n.is_jingle && !n.is_live).map(|n| Song { title: n.title, artist: n.artist, ..Default::default() });
        let mut next = None;
        for q in self.queue().await?.into_iter().filter(|q| !q.is_jingle && q.media_id.is_some()) {
            let s = Song { title: q.title, artist: q.artist, ..Default::default() };
            if was.is_none() {
                was = Some(s);
            } else {
                next = Some(s);
                break;
            }
        }
        Ok(self.host_words(h, turn, was.as_ref(), next.as_ref(), Time::now()))
    }

    /// Has the voice ready: the first time it has to be downloaded, and there is no time for it between two tracks.
    pub async fn wake_host(&self) -> Result<()> {
        let st = self.st();
        let h = &st.host;
        if h.enabled || !h.voice.is_empty() {
            let text = format!("{}. {}", st.name, Time::now().at(&self.zone()).strftime("%H:%M"));
            self.app.speak(&h.voice, &text, h.speed, Duration::from_secs(50)).await?;
        }
        Ok(())
    }

    /// Has the host talk after the track on air, out of its turn.
    pub async fn host_now(&self) -> Result<()> {
        if find_voice(&self.st().host.voice).is_none() {
            refuse!("choose_a_voice");
        }
        if !self.app.bots_on() {
            refuse!("the_voice_needs_the_extra_container");
        }
        self.wake_host().await?;
        let title = self.app.t("automatic_host", &[]);
        let log = vec![note("chosen_by_hand_next_track", &[])];
        self.play_first(vec![QueueItem { host: true, title, duration: 7.0, is_jingle: true, log, ..Default::default() }], false).await
    }
}

/// Puts the settings of the automatic host in order.
pub fn check_host(h: &mut HostConfig) -> Result<()> {
    (h.every, h.speed, h.over) = (h.every.clamp(1, 50), h.speed.clamp(0.5, 2.0), h.over.clamp(0.0, 8.0));
    h.lines = h.lines.iter().map(|l| short(&one_line(l), 300).trim().to_string()).filter(|l| !l.is_empty()).take(30).collect();
    if h.enabled {
        if find_voice(&h.voice).is_none() {
            refuse!("choose_a_voice");
        }
        if !h.before && !h.after && !h.station && !h.clock && h.lines.is_empty() {
            refuse!("choose_what_the_host_says");
        }
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    #[test]
    fn what_is_said_of_a_title() {
        for (from, to) in [
            ("Song (feat. Somebody)", "Song"),
            ("Song [Official Video]", "Song"),
            ("Song - 2011 Remaster", "Song"),
            ("Alive", "Alive"),
            ("(I Can't Get No) Satisfaction", "(I Can't Get No) Satisfaction"),
            ("Live Forever", "Live Forever"),
            ("Mix_tape", "Mix tape"),
        ] {
            assert_eq!(super::sayable(from), to);
        }
    }
}
