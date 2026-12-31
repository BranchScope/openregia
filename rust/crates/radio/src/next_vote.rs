//! The listeners choose the next track among a few, from the public page and from the comments of the live videos.

use crate::engine::{Engine, OnAir};
use crate::now::Cover;
use crate::plan::artist_key;
use crate::{Noted, Result, said, token};
use base::note;
use data::{Media, NextVote, QueueItem, Time};
use regex::Regex;
use serde::Serialize;
use std::collections::{HashMap, HashSet};
use std::sync::{Arc, LazyLock};

/// One of the tracks people can vote for.
#[derive(Clone, Debug, Default, Serialize)]
pub struct Choice {
    #[serde(skip)]
    pub media_id: i64,
    pub title: String,
    pub artist: String,
    pub art: String,
    pub votes: i64,
}

/// A vote, open or just closed.
#[derive(Clone, Debug, Default, Serialize)]
pub struct Ballot {
    pub id: String,
    pub choices: Vec<Choice>,
    pub ends: Time,
    pub total: i64,
    /// -1 while people are voting, or when nobody did.
    pub winner: i64,
    pub open: bool,
}

#[derive(Default)]
pub(crate) struct Voting {
    now: Option<Ballot>,
    voters: HashMap<String, usize>, // who voted, and for which one: a second vote changes the first
    song: i64,                      // the last track counted
    songs: i64,                     // tracks since the last vote
    told: Time,                     // when people last saw the votes change
    stale: bool,                    // and whether they changed again since
    drawn: Time,                    // the same for the video, which costs more
    redraw: bool,
    shown: Time, // until when the result stays
}

impl Voting {
    /// Everybody has to know at once.
    fn changed(&mut self) {
        (self.stale, self.redraw, self.told, self.drawn) = (true, true, Time::default(), Time::default());
    }
}

/// Before the end of the track: the winner has to be ready.
const CLOSES: f64 = 22.0;
/// At least.
const LASTS: f64 = 25.0;
const RESULTS: f64 = 18.0;

/// Puts the settings in order.
pub fn check_next_vote(c: &mut NextVote) {
    (c.every, c.choices) = (c.every.clamp(1, 50), if c.choices == 0 { 3 } else { c.choices.clamp(2, 4) });
}

/// The number written in a comment, when it is a vote.
pub(crate) fn chat_vote(text: &str) -> Option<usize> {
    static VOTE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"^[#!]?\s*([1-4])\x{fe0f}?\x{20e3}?[.!]*$").unwrap());
    VOTE.captures(text.trim())?[1].parse().ok()
}

impl Engine {
    /// The vote people see now.
    pub fn next_vote(&self) -> Option<Ballot> {
        self.voting.lock().unwrap().now.clone()
    }

    /// Takes the vote of somebody. A second one replaces the first.
    pub fn vote(&self, id: &str, who: &str, choice: usize) -> Result<Ballot> {
        let mut v = self.voting.lock().unwrap();
        let v = &mut *v;
        let b = v.now.as_mut().filter(|b| b.open && (id.is_empty() || id == b.id)).ok_or_else(|| said!("this_vote_is_over"))?;
        if choice >= b.choices.len() {
            return Err(said!("choose_one_of_the_tracks"));
        }
        match v.voters.insert(who.into(), choice) {
            Some(old) if old == choice => return Ok(b.clone()),
            Some(old) => b.choices[old].votes -= 1,
            None => b.total += 1,
        }
        b.choices[choice].votes += 1;
        (v.stale, v.redraw) = (true, true);
        Ok(b.clone())
    }

    /// Tells whether a comment was a vote.
    pub(crate) fn vote_from_chat(&self, platform: &str, author: &str, text: &str) -> bool {
        self.st().next_vote.chat && chat_vote(text).is_some_and(|n| self.vote("", &format!("{platform} {author}"), n - 1).is_ok())
    }

    /// Every second: opens a vote when its time has come, keeps everybody up to date, and closes it.
    pub(crate) async fn poll(self: &Arc<Self>) {
        let st = self.st();
        let c = &st.next_vote;
        if !c.enabled && self.voting.lock().unwrap().now.is_none() {
            return;
        }
        let (now, end) = {
            let d = self.deck.lock().await;
            (d.now.clone(), d.current_end().plus(-self.overlap()))
        };
        let left = -end.ago();
        let quiet = now.as_ref().is_none_or(|n| n.is_live) || self.is_live();
        let jingle = now.as_ref().is_some_and(|n| n.is_jingle);
        let mut open = None;
        {
            let mut v = self.voting.lock().unwrap();
            let v = &mut *v;
            if let Some(n) = now.as_ref().filter(|n| !n.is_jingle && !n.is_live && n.history_id != v.song) {
                v.song = n.history_id;
                v.songs += 1;
            }
            match &mut v.now {
                None => {
                    if !c.enabled || quiet || jingle || v.songs < c.every.max(1) || left < CLOSES + LASTS {
                        return;
                    }
                    v.songs = 0; // also when there is nothing to choose from: it tries again later
                    open = now;
                }
                Some(b) if !c.enabled || b.open && quiet => {
                    v.now = None;
                    v.changed();
                }
                Some(b) if b.open => {
                    let closes = end.plus(-CLOSES);
                    if closes.since(b.ends).abs() > 2.0 {
                        // The track was changed or skipped.
                        (b.ends, v.stale) = (closes, true);
                    }
                    if left <= CLOSES {
                        b.open = false;
                        let most = b.choices.iter().map(|x| x.votes).max().unwrap_or(0);
                        v.shown = Time::now();
                        if most > 0 {
                            let i = b.choices.iter().position(|x| x.votes == most).unwrap_or(0);
                            (b.winner, v.shown) = (i as i64, v.shown.plus(RESULTS));
                            let (me, w) = (self.clone(), b.choices[i].clone());
                            tokio::spawn(async move { me.play_voted(w).await.noted("the track that the listeners chose") });
                        }
                        v.changed();
                    }
                }
                Some(_) if Time::now() > v.shown => {
                    v.now = None;
                    v.changed();
                }
                Some(_) => {}
            }
        }
        if let Some(now) = open {
            let l = self.candidates(c, &now).await.noted("the tracks to vote for").unwrap_or_default();
            if l.len() < 2 {
                return;
            }
            let mut v = self.voting.lock().unwrap();
            v.now = Some(Ballot { id: token(8), choices: l, ends: end.plus(-CLOSES), winner: -1, open: true, total: 0 });
            v.voters.clear();
            v.changed();
        }
        let (tell, draw) = {
            let mut v = self.voting.lock().unwrap();
            let (tell, draw) = (v.stale && v.told.ago() > 2.0, v.redraw && v.drawn.ago() > 8.0);
            if tell {
                (v.stale, v.told) = (false, Time::now());
            }
            if draw {
                (v.redraw, v.drawn) = (false, Time::now());
            }
            (tell, draw)
        };
        if tell {
            self.app.bus.tell(self.id, "next-vote", &self.next_vote(), true);
        }
        if draw && c.video {
            self.refresh_video();
        }
    }

    async fn play_voted(&self, c: Choice) -> Result<()> {
        if let Some(m) = self.app.db.get::<Media>(c.media_id).await? {
            let log = vec![note("chosen_by_the_listeners_with_n_votes", &[("n", &c.votes)])];
            self.play_first(vec![QueueItem { log, ..self.item_for(&m, None) }], false).await?;
        }
        Ok(())
    }

    /// Draws the tracks to choose from: different artists, and nothing heard a short while ago.
    async fn candidates(&self, c: &NextVote, now: &OnAir) -> Result<Vec<Choice>> {
        let st = self.st();
        let of = if c.playlist_id > 0 { "p.id = $2" } else { "p.in_requests AND $2::bigint = 0" };
        let sql = format!(
            "WHERE id IN (SELECT m.id FROM media m JOIN playlist_media pm ON pm.media_id = m.id JOIN playlists p ON p.id = pm.playlist_id
			WHERE p.station_id = $1 AND p.is_enabled AND NOT p.is_jingle AND p.source = 'songs' AND m.length > 30 AND m.title <> '' AND {of}) ORDER BY random() LIMIT 60"
        );
        let tracks: Vec<Media> = self.app.db.all(&sql, &[&self.id, &c.playlist_id.max(0)]).await?;
        let gap = (60.0 * st.broadcast.duplicate_window as f64).max(3600.0);
        let recent = self.recent(&[]).await;
        let heard: HashSet<&str> = recent.iter().filter(|h| h.at.ago() < gap).map(|h| &*h.song).collect();
        let mut artists = HashSet::from([artist_key(&now.artist)]);
        let n = c.choices.clamp(2, 4) as usize;
        let mut out: Vec<Choice> = vec![];
        // A small library repeats rather than have nothing to offer.
        for strict in [true, false] {
            for m in &tracks {
                let key = artist_key(&m.artist);
                if out.len() == n
                    || m.song_id == now.song_id
                    || out.iter().any(|x| x.media_id == m.id)
                    || strict && (heard.contains(&*m.song_id) || artists.contains(&key))
                {
                    continue;
                }
                artists.insert(key);
                let art = self.app.art_url(&st, Some(&Cover::from(m)));
                out.push(Choice { media_id: m.id, title: m.title.clone(), artist: m.artist.clone(), art, votes: 0 });
            }
        }
        Ok(out)
    }
}

#[cfg(test)]
mod tests {
    use super::chat_vote;

    #[test]
    fn comments_that_vote() {
        for (s, n) in [("1", Some(1)), (" #2 ", Some(2)), ("!3", Some(3)), ("4️⃣", Some(4)), ("2!!", Some(2)), ("5", None), ("12", None), ("1 love", None), ("", None)]
        {
            assert_eq!(chat_vote(s), n, "{s}");
        }
    }
}
