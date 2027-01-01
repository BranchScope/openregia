//! What an open encyclopedia knows about the tracks, and their files do not say.

use crate::images::image;
use crate::{Answer, Ctx, Fault, Table, apart, bad, bad_with, missing};
use base::err;
use data::{Media, MediaDetail};
use radio::{Agreed, Error, is_search, lacks, why_not};
use serde::Deserialize;
use serde_json::json;

#[derive(Default, Deserialize)]
#[serde(default)]
struct Ids {
    mode: Option<String>,
    ids: Vec<i64>,
    back: bool,
}

fn some(ids: &[i64]) -> Result<(), Fault> {
    if ids.is_empty() || ids.len() > 1000 { Err(bad("invalid_data")) } else { Ok(()) }
}

pub fn routes(r: &mut Table) {
    let at = |s: &str| format!("/api/stations/{{station}}/media/{s}");
    r.on("GET", &at("details"), "station:media", "the_details_found_for_the_tracks", |c| async move {
        let (sid, state) = (c.st.media_storage_id, c.q("state"));
        let state = if state.is_empty() { "open" } else { &state };
        let (l, total) = c.app.detailed(sid, state, c.q_int("offset", 0, 1 << 30), c.q_int("limit", 25, 100)).await?;
        c.json(&json!({"search": c.app.details_of(sid).await?, "counts": c.app.detail_counts(sid).await?, "tracks": l, "total": total}))
    });
    r.on("POST", &at("details/search"), "station:media", "look_for_the_missing_details", |c| async move {
        let (sid, i) = (c.st.media_storage_id, c.json_in::<Ids>().await?);
        let Some(mode) = i.mode else {
            some(&i.ids)?;
            return c.json(&json!({"done": c.app.ask_details(sid, &i.ids).await?}));
        };
        if !is_search(&mode) {
            return Err(bad("invalid_data"));
        }
        c.app.set_details(sid, &mode).await?;
        c.ok()
    });
    r.on("PUT", &at("details/key"), "station:media", "the_key_to_recognize_tracks_by_their_sound", key);
    r.on("POST", &at("details/accept"), "station:media", "accept_the_details_found", |c| async move {
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct In {
            sure: bool,
            tracks: Vec<Agreed>,
        }
        let i: In = c.json_in().await?;
        if !i.sure && i.tracks.is_empty() || i.tracks.len() > 1000 {
            return Err(bad("invalid_data"));
        }
        c.json(&json!({"done": c.app.accept_details(c.st.media_storage_id, i.tracks, i.sure, c.st.broadcast.write_tags).await?}))
    });
    r.on("POST", &at("details/refuse"), "station:media", "refuse_the_details_found", |c| async move {
        let i: Ids = c.json_in().await?;
        some(&i.ids)?;
        c.json(&json!({"done": c.app.refuse_details(c.st.media_storage_id, &i.ids, !i.back).await?}))
    });
    r.on("GET", &at("{id}/details"), "station:media", "the_details_found_for_a_track", |c| async move {
        let m = c.media().await?;
        found(&c, &m).await
    });
    r.on("POST", &at("{id}/details"), "station:media", "look_for_the_missing_details_of_a_track", |c| async move {
        let (m, app) = (c.media().await?, c.app.clone());
        let track = m.clone();
        apart(async move { app.find_details(&track).await }).await.map_err(|e| bad_with(err("the_encyclopedia_does_not_answer", &[("error", &why_not(e))])))?;
        found(&c, &m).await
    });
    r.on("GET", &at("{id}/details/cover"), "station:media", "the_cover_found_for_a_track", |c| async move {
        let m = c.media().await?;
        image(&c, &c.app.proposed_art(&m.unique_id)).await.ok_or_else(missing)
    });
}

async fn found(c: &Ctx, m: &Media) -> Answer {
    let d = c.app.db.one::<MediaDetail>("WHERE media_id = $1", &[&m.id]).await?;
    c.json(&json!({"details": d, "lacks": lacks(m)}))
}

async fn key(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        key: String,
    }
    let i: In = c.json_in().await?;
    let key = i.key.trim();
    if key.len() > 100 || key.contains([' ', '\t', '\r', '\n']) {
        return Err(bad("acoustid_refuses_the_key"));
    }
    match c.app.set_acoustid(c.st.media_storage_id, key).await {
        Ok(()) => c.ok(),
        Err(Error::Said(m)) if m.id == "acoustid_refuses_the_key" => Err(bad("acoustid_refuses_the_key")),
        Err(e) => Err(bad_with(err("the_key_was_not_checked", &[("error", &why_not(e))]))),
    }
}
