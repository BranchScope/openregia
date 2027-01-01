//! The jingles and effects on the buttons of the studio.

use crate::crud::{Resource, register};
use crate::shifts::Ask;
use crate::{Answer, Ctx, Fault, Table, bad, bad_with, missing};
use base::err;
use data::{Media, Pad, Station, Time};
use hmac::{Hmac, KeyInit, Mac};
use http::header::{CACHE_CONTROL, HeaderValue};
use radio::{clip, either, same, song_text};
use serde::Serialize;
use sha2::Sha256;
use std::collections::HashMap;

const MOST: i64 = 64;

pub fn routes(r: &mut Table) {
    let at = |p: &str| format!("/api/stations/{{station}}/{p}");
    r.on("PUT", &at("pads/order"), "station:studio", "reorder_the_buttons", order);
    register::<Pad>(r);
    r.on("GET", &at("studio/pads"), "station:practice", "jingles_ready_to_play", |c| async move { c.json(&c.pads(false).await?) });
    r.on("POST", "/api/public/{station}/studio/pads", "public", "jingles_ready_to_play_with_dj", |c| async move {
        let q: Ask = c.json_in().await?;
        c.dj(&q.user, &q.password, true).await?;
        c.json(&c.pads(true).await?)
    });
    r.on("GET", "/api/public/{station}/studio/pads/{id}/{until}/{sign}", "public", "sound_of_a_jingle_button", sound);
}

/// A button with what the desk needs to play it.
#[derive(Serialize)]
pub struct Button {
    #[serde(flatten)]
    pad: Pad,
    title: String,
    artist: String,
    length: f64,
    audio: String,
}

impl Ctx {
    /// The buttons in their order, each one with the address of its sound. With signed addresses people who go live without an account can
    /// take it too, for a day.
    pub async fn pads(&self, signed: bool) -> Result<Vec<Button>, Fault> {
        let (db, st) = (&self.app.db, &self.st);
        let l = db.all::<Pad>("WHERE station_id = $1 ORDER BY position, id", &[&st.id]).await?;
        let ids: Vec<i64> = l.iter().map(|p| p.media_id).collect();
        let media = db.all::<Media>("WHERE id = ANY ($1) AND storage_id = $2", &[&ids, &st.media_storage_id]).await?;
        let media: HashMap<i64, Media> = media.into_iter().map(|m| (m.id, m)).collect();
        let until = Time::now().days(1).unix().to_string();
        let view = |pad: Pad| {
            let m = media.get(&pad.media_id)?;
            let audio = if signed {
                format!("/api/public/{}/studio/pads/{}/{until}/{}", st.short_name, pad.id, sign(st, pad.id, &until))
            } else {
                format!("/api/stations/{}/media/{}/audio", st.id, m.id)
            };
            let line = song_text(&m.artist, &m.title);
            Some(Button { title: either(&m.title, &line).into(), artist: m.artist.clone(), length: m.length, audio, pad })
        };
        Ok(l.into_iter().filter_map(view).collect())
    }
}

fn sign(st: &Station, id: i64, until: &str) -> String {
    let mut h = Hmac::<Sha256>::new_from_slice(st.api_secret.as_bytes()).expect("any length will do");
    h.update(format!("pad {id} {until}").as_bytes());
    hex::encode(h.finalize().into_bytes())
}

impl Resource for Pad {
    const PATH: &'static str = "pads";
    const PERM: &'static str = "studio";
    const CLASS: &'static str = "jingle_button";

    fn name(&self) -> String {
        self.label.clone()
    }

    async fn defaults(c: &Ctx, p: &mut Self) -> Result<(), Fault> {
        (p.volume, p.mode, p.color) = (1.0, "once".into(), crate::library::PALETTE[0].into());
        p.position = c.app.db.value("SELECT (coalesce(max(position), 0) + 1)::bigint FROM pads WHERE station_id = $1", &[&c.st.id]).await?;
        Ok(())
    }

    async fn check(c: &Ctx, old: Option<&Self>, p: &mut Self) -> Result<(), Fault> {
        let db = &c.app.db;
        if db.count::<Media>("WHERE storage_id = $1 AND id = $2", &[&c.st.media_storage_id, &p.media_id]).await? == 0 {
            return Err(bad("choose_a_track_from_your_music"));
        }
        if old.is_none() && db.count::<Pad>("WHERE station_id = $1", &[&c.st.id]).await? >= MOST {
            return Err(bad_with(err("there_are_already_n_buttons", &[("n", &MOST)])));
        }
        if !["once", "loop", "hold"].contains(&&*p.mode) {
            p.mode = "once".into();
        }
        if !crate::rules::is_color(&p.color) {
            return Err(bad("the_color_must"));
        }
        (p.label, p.volume, p.midi) = (clip(&p.label, 40).into(), p.volume.clamp(0.0, 2.0), p.midi.clamp(0, 256));
        if p.midi > 0 {
            // A key of the controller moves to the last button that asked for it.
            db.run("UPDATE pads SET midi = 0 WHERE station_id = $1 AND midi = $2 AND id <> $3", &[&c.st.id, &p.midi, &p.id]).await?;
        }
        Ok(())
    }
}

async fn order(c: Ctx) -> Answer {
    let mut ids: Vec<i64> = c.json_in().await?;
    ids.truncate(MOST as usize);
    let sql = "UPDATE pads SET position = n FROM unnest($2::bigint[]) WITH ORDINALITY AS x(i, n) WHERE station_id = $1 AND id = i";
    c.app.db.run(sql, &[&c.st.id, &ids]).await?;
    c.ok()
}

async fn sound(c: Ctx) -> Answer {
    let (st, id, until) = (&c.st, c.id("id"), c.piece("until").to_string());
    if until.parse::<i64>().unwrap_or(0) < Time::now().unix() || !same(c.piece("sign"), &sign(st, id, &until)) {
        return Err(missing());
    }
    let p: Pad = c.app.db.one("WHERE station_id = $1 AND id = $2", &[&st.id, &id]).await?.ok_or_else(missing)?;
    let m: Media = c.app.db.one("WHERE storage_id = $1 AND id = $2", &[&st.media_storage_id, &p.media_id]).await?.ok_or_else(missing)?;
    let mut r = c.give(&c.app.driver(m.storage_id).await?, &m.path, &song_text(&m.artist, &m.title), files::mime(&m.path), false).await?;
    r.headers_mut().insert(CACHE_CONTROL, HeaderValue::from_static("private, max-age=86400"));
    Ok(r)
}
