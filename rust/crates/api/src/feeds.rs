//! Going live from a video program, with its own pictures.

use crate::{Answer, Ctx, Fault, Table, missing};
use data::Streamer;
use http::header::{AUTHORIZATION, CONTENT_TYPE, HeaderValue, LOCATION};
use serde::Deserialize;
use serde_json::{Map, json};
use std::collections::HashMap;
use std::sync::{LazyLock, Mutex};
use tokio_util::sync::CancellationToken;

/// The programs that are sending with WebRTC.
static CALLS: LazyLock<Mutex<HashMap<String, CancellationToken>>> = LazyLock::new(Mutex::default);

pub fn routes(r: &mut Table) {
    let s = "/api/stations/{station}";
    r.on("GET", &format!("{s}/studio/feed"), "station:studio", "key_to_go_live_from_a_video_program", |c| async move {
        answer(&c, &c.studio_dj().await?, Ask::default()).await
    });
    r.on("POST", &format!("{s}/studio/feed"), "station:studio", "change_the_key_of_the_video_program", |c| async move {
        let d = c.studio_dj().await?;
        change(c, d).await
    });
    r.on("GET", &format!("{s}/streamers/{{id}}/feed"), "station:streamers", "key_of_a_dj_for_a_video_program", |c| async move {
        answer(&c, &c.own().await?, Ask::default()).await
    });
    r.on("POST", &format!("{s}/streamers/{{id}}/feed"), "station:streamers", "change_the_key_of_a_dj_for_a_video_program", |c| async move {
        let d = c.own().await?;
        change(c, d).await
    });
    r.on("POST", "/api/public/{station}/studio/feed", "public", "key_of_the_video_program_with_dj", |c| async move {
        let q: Ask = c.json_in().await?;
        let d = c.dj(&q.user, &q.password, false).await?;
        answer(&c, &d, q).await
    });
    r.on("POST", "/api/public/{station}/whip", "public", "go_live_from_a_video_program_with_webrtc", begin);
    r.on("DELETE", "/api/public/{station}/whip/{call}", "public", "end_a_live_show_with_webrtc", |c| async move {
        let leave = CALLS.lock().unwrap().remove(c.piece("call"));
        leave.ok_or_else(missing)?.cancel();
        c.ok()
    });
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Ask {
    user: String,
    password: String,
    bare: Option<bool>,
    renew: bool,
}

async fn change(c: Ctx, d: Streamer) -> Answer {
    let q: Ask = c.json_in().await?;
    if q.renew {
        c.audit("update", "dj", d.id, &d.username, Map::new()).await;
    }
    answer(&c, &d, q).await
}

async fn answer(c: &Ctx, d: &Streamer, q: Ask) -> Answer {
    let mut f = c.app.feed_of(d, q.renew).await?;
    if let Some(b) = q.bare.filter(|b| *b != f.bare) {
        f.bare = b;
        c.app.db.update(&mut f, &["bare"]).await?;
    }
    if q.renew {
        c.app.engine(d.station_id).leave_live(d.id); // who has the old one is out at once
    }
    c.json(&json!({"key": f.key, "bare": f.bare, "port": c.app.cfg.public_stream, "station": c.st.short_name}))
}

async fn begin(c: Ctx) -> Answer {
    let offer = String::from_utf8_lossy(&c.bytes(1 << 18).await?).into_owned();
    let key = c.header(AUTHORIZATION.as_str());
    let key = key.strip_prefix("Bearer ").unwrap_or(key).trim();
    let (answer, leave) = c.app.whip(&c.st.short_name, key, &offer, c.header("host"), &c.ip).await.map_err(|why| Fault { code: 403, why, tag: "".into() })?;
    let id = radio::token(18);
    CALLS.lock().unwrap().insert(id.clone(), leave.clone());
    let mut r = c.text("application/sdp", answer)?;
    *r.status_mut() = http::StatusCode::CREATED;
    let to = format!("/api/public/{}/whip/{id}", c.st.short_name);
    r.headers_mut().insert(CONTENT_TYPE, HeaderValue::from_static("application/sdp"));
    if let Ok(v) = HeaderValue::from_str(&to) {
        r.headers_mut().insert(LOCATION, v);
    }
    tokio::spawn(async move {
        leave.cancelled().await;
        CALLS.lock().unwrap().remove(&id);
    });
    Ok(r)
}
