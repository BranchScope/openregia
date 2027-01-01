//! The studio where nobody hears you. None of these can reach what is on air.

use crate::{Answer, Ctx, Fault, Table, bad, missing, send, upload};
use data::{Practice, PracticeTrack, Time};
use http::header::CACHE_CONTROL;
use radio::{can_station, clean, clip, either, practice};
use serde::Deserialize;
use serde_json::json;
use std::path::PathBuf;

const SIZE: u64 = 300 << 20;

pub fn routes(r: &mut Table) {
    let at = |p: &str| format!("/api/stations/{{station}}/practice{p}");
    r.on("GET", &at(""), "station:practice", "practices_in_the_studio", list);
    r.on("POST", &at(""), "station:practice", "hand_in_a_practice", add);
    r.on("POST", &at("/upload"), "station:practice", "upload_the_recording_of_a_practice", |c| async move {
        if c.q("total").parse::<u64>().is_ok_and(|n| n > SIZE) {
            return Err(bad("upload_interrupted_or_file_too_large"));
        }
        let p = upload::part(&c).await?;
        c.json(&json!({"done": p.is_some(), "file": c.q("id")}))
    });
    r.on("GET", &at("/{id}"), "station:practice", "what_was_found_in_a_practice", |c| async move { c.json(&one(&c).await?) });
    r.on("GET", &at("/{id}/audio"), "station:practice", "hear_a_practice_again", |c| async move {
        let p = one(&c).await?;
        c.set(CACHE_CONTROL, "private, no-store");
        send::file(&c.head.headers, &c.app.practice_path(p.id), "audio/mpeg").await.map_err(|_| missing())
    });
    r.on("PUT", &at("/{id}"), "station:streamers", "write_a_note_on_a_practice", note);
    r.on("DELETE", &at("/{id}"), "station:practice", "delete_a_practice", |c| async move {
        let p = one(&c).await?;
        c.app.drop_practice(p.id).await?;
        c.audit("delete", "practice", p.id, &p.name, Default::default()).await;
        c.ok()
    });
}

/// Who manages the DJs hears the practices of the others.
fn teaches(c: &Ctx) -> bool {
    can_station(c.me(), c.st.id, "streamers")
}

/// One that this person may hear. For anybody else it does not exist.
async fn one(c: &Ctx) -> Result<Practice, Fault> {
    let p: Option<Practice> = c.app.db.one("WHERE station_id = $1 AND id = $2", &[&c.st.id, &c.id("id")]).await?;
    p.filter(|p| p.user_id == c.me().id || teaches(c)).ok_or_else(missing)
}

async fn list(c: Ctx) -> Answer {
    let all = teaches(&c);
    let sql = "WHERE station_id = $1 AND ($2 OR user_id = $3) ORDER BY id DESC LIMIT 300";
    let mut rows: Vec<serde_json::Value> = vec![];
    for p in c.app.db.all::<Practice>(sql, &[&c.st.id, &all, &c.me().id]).await? {
        let mut v = serde_json::to_value(p)?;
        // The pictures and the tracks come with each one.
        v["tracks"] = json!(null);
        if v["report"].is_object() {
            (v["report"]["voices"], v["report"]["music"]) = (json!(null), json!(null));
        }
        rows.push(v);
    }
    c.json(&json!({"rows": rows, "teaches": all, "days": practice::DAYS}))
}

/// The files that were uploaded: they go away in any case.
struct Sent(PathBuf, PathBuf);

impl Drop for Sent {
    fn drop(&mut self) {
        let _ = std::fs::remove_file(&self.0);
        let _ = std::fs::remove_file(&self.1);
    }
}

async fn add(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        sound: String,
        voice: String,
        tracks: Vec<PracticeTrack>,
    }
    let i: In = c.json_in().await?;
    if !upload::good_id(&i.sound) || !upload::good_id(&i.voice) || i.sound == i.voice || i.tracks.len() > 1000 {
        return Err(bad("invalid_upload"));
    }
    let (me, at) = (c.me(), c.app.path("uploads"));
    let sent = Sent(at.join(format!("{}-{}", me.id, i.sound)), at.join(format!("{}-{}", me.id, i.voice)));
    if c.app.db.count::<Practice>("WHERE station_id = $1 AND user_id = $2", &[&c.st.id, &me.id]).await? >= practice::KEPT {
        return Err(radio::said!("you_have_n_practices_delete_some", "n" = practice::KEPT).into());
    }
    let mut tracks = i.tracks;
    tracks.retain(|t| t.from >= 0.0 && t.to > t.from && t.at >= 0.0);
    for t in &mut tracks {
        (t.title, t.artist) = (clip(&t.title, 200).into(), clip(&t.artist, 200).into());
    }
    let name = either(&me.name, &me.email).into();
    let mut p = Practice { station_id: c.st.id, user_id: me.id, name, tracks, created_at: Time::now(), ..Default::default() };
    c.app.add_practice(&mut p, &sent.0, &sent.1).await?;
    c.json(&p)
}

async fn note(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        note: String,
    }
    let mut p = one(&c).await?;
    let i: In = c.json_in().await?;
    p.note = clip(&clean(i.note.trim()), 2000).into();
    p.note_by = if p.note.is_empty() { String::new() } else { c.me().name.clone() };
    c.app.db.update(&mut p, &["note", "note_by"]).await?;
    c.app.bus.tell(c.st.id, "practice", &json!({"id": p.id}), false);
    c.json(&p)
}
