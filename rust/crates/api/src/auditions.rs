//! The listening test: ten seconds of some tracks on the public page, one vote each, and the station decides.

use crate::crud::{Resource, find, register, shown};
use crate::ctx::{diff, to_map};
use crate::{Answer, Ctx, Fault, Table, bad, bad_with, missing, send, slow};
use base::{Time, err};
use data::{Audition, AuditionTrack, Media, kind};
use http::header::CACHE_CONTROL;
use radio::auditions::{MOST, SECONDS};
use radio::queue::is_voice;
use radio::{Noted, either, token};
use serde::Deserialize;
use std::time::Duration;

const HOUR: Duration = Duration::from_secs(3600);

pub fn routes(r: &mut Table) {
    register::<Audition>(r);
    let at = |p: &str| format!("/api/stations/{{station}}/auditions/{{id}}/{p}");
    r.on("POST", &at("decide"), "station:playlists", "decide_about_a_track_of_the_listening_test", decide);
    r.on("GET", &at("clip"), "station:view", "the_passage_of_a_listening_test", |c| async move {
        let x = find::<Audition>(&c).await?;
        passage(&c, &x).await
    });
    // What people can hear and do. The passages have names that nobody can guess, and there is nothing but them.
    r.public("GET", "/auditions/{clip}", "ten_seconds_of_a_track_of_the_listening_test", false, |c| async move {
        let x = c.app.db.one::<Audition>("WHERE station_id = $1 AND open AND clip = $2", &[&c.st.id, &c.piece("clip")]).await?;
        let x = x.filter(|_| c.st.audition.enabled).ok_or_else(missing)?;
        if !c.s.limit.allow(&format!("passage|{}", c.net()), 300, HOUR) {
            return Err(slow());
        }
        passage(&c, &x).await
    });
    r.public("POST", "/auditions/{id}/vote", "say_whether_you_like_a_track_of_the_listening_test", false, |c| async move {
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct In {
            likes: Option<bool>,
        }
        let likes = c.json_in::<In>().await?.likes.ok_or_else(|| bad("invalid_data"))?;
        if !c.s.limit.allow(&format!("audition|{}", c.net()), 60, HOUR) {
            return Err(slow());
        }
        c.engine().vote_audition(c.id("id"), &c.ip_hash(), likes).await?;
        c.ok()
    });
}

async fn passage(c: &Ctx, x: &Audition) -> Answer {
    let file = c.app.audition_clip(x).await?;
    c.set(CACHE_CONTROL, "private, max-age=3600");
    send::file(&c.head.headers, &file, "audio/mpeg").await
}

impl Resource for Audition {
    const PATH: &'static str = "auditions";
    const PERM: &'static str = "playlists";
    const CLASS: &'static str = "listening_test";

    fn name(&self) -> String {
        self.track.as_ref().map(|t| t.title.clone()).unwrap_or_default()
    }

    async fn defaults(_c: &Ctx, x: &mut Audition) -> Result<(), Fault> {
        (x.open, x.created_at, x.start) = (true, Time::now(), -1.0);
        Ok(())
    }

    async fn check(c: &Ctx, old: Option<&Audition>, x: &mut Audition) -> Result<(), Fault> {
        if let Some(o) = old {
            // Only the passage changes, and whether people can vote.
            *x = Audition { start: x.start, open: x.open, ..o.clone() };
        } else {
            (x.open, x.yes, x.no, x.closed_at) = (true, 0, 0, None);
            x.choice.clear();
        }
        let m = c.app.db.one::<Media>("WHERE storage_id = $1 AND id = $2", &[&c.st.media_storage_id, &x.media_id]).await?;
        let m = m.filter(|m| !is_voice(&m.path)).ok_or_else(|| bad("choose_a_track_from_your_music"))?;
        if m.length < SECONDS + 5.0 {
            return Err(bad("this_track_is_too_short_for_the_test"));
        }
        if x.start.is_nan() || x.start < 0.0 && old.is_none() {
            x.start = c.app.passage_of(&m).await?;
        }
        x.start = x.start.clamp(0.0, m.length - SECONDS);
        if x.open && old.is_none_or(|o| !o.open) {
            let others: Vec<i64> = c.app.db.list("SELECT media_id FROM auditions WHERE station_id = $1 AND open AND id <> $2", &[&c.st.id, &x.id]).await?;
            if others.contains(&x.media_id) {
                return Err(bad("this_track_is_in_the_test_already"));
            }
            if others.len() >= MOST {
                return Err(bad_with(err("the_test_has_n_tracks_already", &[("n", &MOST)])));
            }
            x.choice.clear();
            (x.yes, x.no, x.closed_at) = (0, 0, None); // counted again from the single votes, if they are still there
        }
        if old.is_some_and(|o| o.open) && !x.open {
            x.open = true; // they are counted while it is open
            c.app.count_auditions(std::slice::from_mut(x)).await?;
            (x.open, x.closed_at) = (false, Some(Time::now()));
        }
        if old.is_none_or(|o| o.start != x.start) {
            x.clip = token(12);
            c.app.audition_clip(x).await?;
        }
        x.track = Some(AuditionTrack { title: either(&m.title, &m.path).into(), ..Default::default() }); // for its name in the activity log
        Ok(())
    }

    async fn after(c: &Ctx, old: Option<&Audition>, x: Option<&Audition>) {
        // As long as it is here it plays only where the station puts it: see `leave_out_jingles`.
        match (old, x) {
            (Some(o), None) => c.app.relink(&[o.media_id]).await.noted("the folders of a track"),
            (None, _) => c.app.drop_jingles(c.st.id).await.noted("the folders of a track"),
            _ => None,
        };
        c.engine().mark_dirty().await;
    }

    /// Its name, before it is changed or deleted.
    async fn fill(c: &Ctx, l: &mut [Audition]) -> Result<(), Fault> {
        let ids: Vec<i64> = l.iter().map(|x| x.media_id).collect();
        let ms: Vec<Media> = c.app.db.all("WHERE id = ANY($1)", &[&ids]).await?;
        for x in l {
            x.track = ms.iter().find(|m| m.id == x.media_id).map(|m| AuditionTrack {
                title: either(&m.title, &m.path).into(),
                artist: m.artist.clone(),
                length: m.length,
                unique_id: m.unique_id.clone(),
                art_at: m.art_at,
                ..Default::default()
            });
        }
        Ok(())
    }

    async fn show(c: &Ctx, l: &mut [Audition]) -> Result<(), Fault> {
        c.app.count_auditions(l).await?;
        Audition::fill(c, l).await?;
        let mut lists = c.playlists_of(&l.iter().map(|x| x.media_id).collect::<Vec<_>>()).await?;
        for x in l {
            if let Some(t) = &mut x.track {
                t.playlists = lists.remove(&x.media_id).unwrap_or_default();
            }
        }
        Ok(())
    }
}

/// Ends the test of a track: into a playlist, or out.
async fn decide(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        r#in: bool,
        playlist_id: i64,
    }
    let mut x = find::<Audition>(&c).await?;
    let (i, was) = (c.json_in::<In>().await?, to_map(&x));
    if i.r#in {
        let p = c.playlist(i.playlist_id).await.map_err(|_| bad("choose_a_playlist"))?;
        if p.source != kind::SONGS || p.smart.enabled {
            return Err(bad("choose_a_playlist_with_songs"));
        }
        c.app.add_to_playlist(p.id, &[x.media_id], false).await?;
        c.engine().mark_dirty().await;
    }
    c.app.close_audition(&mut x, if i.r#in { "in" } else { "out" }).await?;
    c.audit("update", Audition::CLASS, x.id, &x.name(), diff(&was, &to_map(&x))).await;
    c.json(&shown(&c, x).await?)
}
