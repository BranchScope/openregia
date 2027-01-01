//! The copy of a recording with a better sound.

use crate::{Answer, Ctx, Table, bad};
use serde::Deserialize;
use serde_json::{Map, json};

pub fn routes(r: &mut Table) {
    let (at, p) = ("/api/stations/{station}/broadcasts/{id}/clean", "station:streamers");
    r.on("GET", at, p, "the_cleaned_copy_of_a_recording", get);
    r.on("POST", at, p, "make_the_cleaned_copy_of_a_recording", make);
    r.on("PUT", at, p, "choose_between_a_recording_and_its_cleaned_copy", choose);
    r.on("DELETE", at, p, "delete_the_cleaned_copy_of_a_recording", forget);
}

async fn get(c: Ctx) -> Answer {
    let l = c.live_session().await?;
    c.json(&json!({
        "state": c.app.cleaning_of(&l), "ready": !l.clean_path.is_empty(), "way": l.clean_way, "size": l.clean_size, "used": l.clean_used,
        "voices": !l.voices_path.is_empty(), "episode": l.episode_id,
    }))
}

async fn make(c: Ctx) -> Answer {
    let l = c.live_session().await?;
    if l.ended_at.is_none() {
        return Err(bad("wait_for_the_end_of_the_show"));
    }
    c.app.clean_recording(&l).await?;
    c.audit("create", "recording", l.id, &l.recording_path, Map::new()).await;
    c.ok()
}

async fn choose(c: Ctx) -> Answer {
    let mut l = c.live_session().await?;
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct Ask {
        used: bool,
    }
    let q: Ask = c.json_in().await?;
    c.app.use_clean(&mut l, q.used).await?;
    c.audit("edit", "recording", l.id, &l.recording_path, Map::from_iter([("clean_used".into(), q.used.into())])).await;
    c.ok()
}

async fn forget(c: Ctx) -> Answer {
    let mut l = c.live_session().await?;
    if l.clean_used && c.app.edit_of(l.id).busy() {
        return Err(bad("wait_until_the_file_is_ready")); // it is being used to make the edited one
    }
    let was = l.clean_path.clone();
    c.app.forget_clean(&c.st, &mut l).await?;
    c.audit("delete", "recording", l.id, &was, Map::new()).await;
    c.ok()
}
