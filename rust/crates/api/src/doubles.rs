//! The same recording in the library more than once.

use crate::media::tags_changed;
use crate::{Answer, Ctx, Table, bad};
use data::Media;
use radio::ONCE;
use serde::Deserialize;
use serde_json::{Map, json};
use std::collections::HashMap;

pub fn routes(r: &mut Table) {
    let at = |s: &str| format!("/api/stations/{{station}}/media/doubles{s}");
    r.on("GET", &at(""), "station:media", "the_same_recordings_in_the_library", list);
    r.on("POST", &at("/search"), "station:media", "look_for_the_same_recordings", |c| async move {
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct In {
            mode: String,
        }
        let i: In = c.json_in().await?;
        if !matches!(&*i.mode, "" | ONCE | radio::ALWAYS) {
            return Err(bad("invalid_data"));
        }
        c.app.look_for_doubles(c.st.media_storage_id, &i.mode).await?;
        c.ok()
    });
    r.on("POST", &at("/keep"), "station:media", "keep_one_copy_of_a_recording", keep);
    r.on("POST", &at("/apart"), "station:media", "say_that_two_tracks_are_not_the_same", |c| async move {
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct In {
            one: i64,
            others: Vec<i64>,
            apart: bool,
        }
        let i: In = c.json_in().await?;
        if i.others.is_empty() || i.others.len() > 200 {
            return Err(bad("invalid_data"));
        }
        c.app.set_apart(c.st.media_storage_id, i.one, &i.others, i.apart).await?;
        c.ok()
    });
}

async fn list(c: Ctx) -> Answer {
    let sid = c.st.media_storage_id;
    let mut g = c.app.double_groups(sid, &c.q("kind"), c.q_int("offset", 0, 1 << 30) as usize, c.q_int("limit", 20, 50) as usize).await?;
    let mut ms: Vec<Media> = g.groups.iter().flat_map(|g| g.copies.iter().map(|x| Media { id: x.media.id, ..Default::default() })).collect();
    c.with_playlists(&mut ms).await?;
    let ids: Vec<i64> = ms.iter().map(|m| m.id).collect();
    let sql = "SELECT media_id, count(*) FROM song_histories WHERE station_id = $1 AND media_id = ANY($2) GROUP BY media_id";
    let plays: HashMap<i64, i64> = c.app.db.rows(sql, &[&c.st.id, &ids]).await?.iter().map(|r| (r.get(0), r.get(1))).collect();
    for (x, m) in g.groups.iter_mut().flat_map(|g| &mut g.copies).zip(ms) {
        (x.media.playlists, x.plays) = (m.playlists, plays.get(&m.id).copied().unwrap_or(0));
    }
    c.json(&json!({"search": c.app.hunt_of(sid).await?, "groups": g.groups, "total": g.total, "spare": g.spare}))
}

async fn keep(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct Choice {
        keep: i64,
        drop: Vec<i64>,
    }
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        groups: Vec<Choice>,
    }
    let i: In = c.json_in().await?;
    if i.groups.is_empty() || i.groups.len() > 50 {
        return Err(bad("invalid_data"));
    }
    let sid = c.st.media_storage_id;
    let (mut done, mut failed) = (0, vec![]);
    for g in &i.groups {
        let all: Vec<i64> = g.drop.iter().copied().chain([g.keep]).collect();
        let before = c.app.db.all::<Media>("WHERE storage_id = $1 AND id = ANY($2)", &[&sid, &all]).await?;
        let (mut m, wrong) = match c.app.keep_copy(sid, g.keep, &g.drop).await {
            Ok(r) => r,
            Err(e) if i.groups.len() == 1 => return Err(e.into()),
            Err(e) => {
                failed.push(e.pack());
                continue;
            }
        };
        done += 1;
        failed.extend(wrong);
        for b in &before {
            if b.id != m.id {
                c.audit("delete", "track", b.id, &b.path, Map::from_iter([("kept".into(), json!(m.path))])).await;
            } else if tags_changed(b, &m) || m.art_at != b.art_at {
                let new = m.art_at != b.art_at;
                let w = c.write_tags(&mut m, new).await;
                if !w.is_empty() {
                    failed.push(w);
                }
            }
        }
    }
    c.json(&json!({"done": done, "failed": failed}))
}
