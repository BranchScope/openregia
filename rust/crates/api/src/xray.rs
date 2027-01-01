//! The files with something wrong in them.

use crate::ctx::{diff, to_map};
use crate::{Answer, Ctx, Table, apart, bad, missing};
use data::{Media, MediaXray};
use radio::longest;
use serde::Deserialize;
use serde_json::{Map, json};

pub fn routes(r: &mut Table) {
    let at = |s: &str| format!("/api/stations/{{station}}/media/{s}");
    r.on("GET", &at("xray"), "station:media", "the_files_with_something_wrong", list);
    r.on("POST", &at("xray/search"), "station:media", "look_for_the_files_with_something_wrong", |c| async move {
        let mode = c.mode_in().await?;
        c.app.set_xrays(c.st.media_storage_id, &mode).await?;
        c.ok()
    });
    r.on("POST", &at("xray/leave"), "station:media", "leave_some_files_as_they_are", |c| async move {
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct In {
            ids: Vec<i64>,
            as_is: bool,
        }
        let i: In = c.json_in().await?;
        if i.ids.is_empty() || i.ids.len() > 1000 {
            return Err(bad("invalid_data"));
        }
        let n = c.app.leave_as_is(c.st.media_storage_id, &i.ids, i.as_is).await?;
        c.json(&json!({"done": n}))
    });
    r.on("GET", &at("{id}/xray"), "station:media", "the_xray_of_a_track", |c| async move {
        let m = c.media().await?;
        found(&c, &m).await
    });
    r.on("POST", &at("{id}/xray"), "station:media", "take_the_xray_of_a_track", |c| async move {
        let (m, app) = (c.media().await?, c.app.clone());
        let track = m.clone();
        // It is not a change to put back.
        if !apart(async move { app.xray_now(&track).await }).await? {
            return Err(missing());
        }
        found(&c, &m).await
    });
    r.on("POST", &at("{id}/replace"), "station:media", "put_another_file_in_the_place_of_a_track", replace);
    r.on("POST", &at("{id}/mend"), "station:media", "put_right_what_can_be_without_touching_the_file", mend);
}

async fn list(c: Ctx) -> Answer {
    let sid = c.st.media_storage_id;
    let (mut l, total) = c.app.rayed(sid, &c.q("kind"), c.q("as_is") == "1", c.q_int("offset", 0, 1 << 30), c.q_int("limit", 25, 100)).await?;
    let mut ms: Vec<Media> = l.iter().map(|x| Media { id: x.media.id, ..Default::default() }).collect();
    c.with_playlists(&mut ms).await?;
    l.iter_mut().zip(ms).for_each(|(x, m)| x.media.playlists = m.playlists);
    c.json(&json!({"search": c.app.xrays_of(sid).await?, "counts": c.app.ray_counts(sid).await?, "tracks": l, "total": total}))
}

async fn found(c: &Ctx, m: &Media) -> Answer {
    let x = c.app.db.one::<MediaXray>("WHERE media_id = $1", &[&m.id]).await?;
    let play = x.as_ref().and_then(|x| longest(m, &x.faults));
    c.json(&json!({"xray": x, "play": play}))
}

async fn mend(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        kind: String,
    }
    let (mut m, i) = (c.media().await?, c.json_in::<In>().await?);
    let before = to_map(&m);
    c.app.mend(&mut m, &i.kind).await?;
    c.audit("update", "track", m.id, &m.path, diff(&before, &to_map(&m))).await;
    c.app.storage_changed(m.storage_id).await;
    c.json(&json!({"media": m}))
}

async fn replace(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        with: i64,
    }
    let (o, i) = (c.media().await?, c.json_in::<In>().await?);
    let (mut m, mut failed) = c.app.replace(o.storage_id, o.id, i.with).await?;
    c.audit("delete", "track", o.id, &o.path, Map::from_iter([("kept".into(), json!(m.path))])).await;
    let art = m.art_at > 0;
    let w = c.write_tags(&mut m, art).await;
    if !w.is_empty() {
        failed.push(w);
    }
    c.json(&json!({"media": m, "failed": failed}))
}
