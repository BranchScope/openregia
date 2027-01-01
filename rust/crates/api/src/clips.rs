//! What is said in the recordings: short videos for social media, and copies without some pieces.

use crate::{Answer, Ctx, Table, bad, missing};
use data::{Clip, Episode, LiveSession, Podcast};
use http::header::{CACHE_CONTROL, CONTENT_DISPOSITION, HeaderValue};
use serde::Deserialize;
use serde_json::{Map, json};

pub fn routes(r: &mut Table) {
    let p = "station:podcasts";
    let one = |rest: &str| format!("/api/stations/{{station}}/broadcasts/{{id}}/{rest}");
    r.on("GET", &one("transcript"), p, "what_is_said_in_a_recording", words);
    r.on("POST", &one("transcript"), p, "write_down_what_is_said_in_a_recording", listen);
    r.on("GET", &one("edit"), p, "the_edited_copy_of_a_recording", edited);
    r.on("PUT", &one("edit"), p, "take_pieces_out_of_a_recording", edit);
    r.on("DELETE", &one("edit"), p, "delete_the_edited_copy_of_a_recording", forget);
    r.on("POST", &one("edit/episode"), p, "put_the_edited_copy_in_the_episode", publish);
    r.on("POST", &one("episode"), p, "publish_a_recording_as_an_episode", episode);
    r.on("POST", &one("clips"), p, "make_a_short_video", create);
    let base = "/api/stations/{station}/clips";
    r.on("GET", base, p, "the_short_videos", list);
    r.on("GET", &format!("{base}/{{id}}/video"), p, "watch_or_download_a_short_video", video);
    r.on("DELETE", &format!("{base}/{{id}}"), p, "delete_a_short_video", delete);
}

fn over(l: &LiveSession) -> Result<(), crate::Fault> {
    if l.ended_at.is_none() { Err(bad("wait_for_the_end_of_the_show")) } else { Ok(()) }
}

async fn words(c: Ctx) -> Answer {
    let l = c.live_session().await?;
    let (t, now) = c.app.transcript_of(l.id).await;
    let h = c.app.hears();
    let host = l.streamer.as_ref().map_or(&*l.host, |s| radio::live::dj_name(s));
    c.json(&json!({
        "state": now, "transcript": t, "able": h.able, "fast": h.fast, "precise": h.precise, "prefer_precise": radio::clips::precise_suits(),
        "recording": {"id": l.id, "start": l.started_at, "end": l.ended_at, "host": host, "here": !l.recording_path.is_empty(), "clean": l.sound() != l.recording_path},
    }))
}

async fn listen(c: Ctx) -> Answer {
    let l = c.live_session().await?;
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct Ask {
        precise: bool,
    }
    let q: Ask = c.json_in().await?;
    over(&l)?;
    c.app.listen_to(&l, q.precise)?;
    c.ok()
}

async fn edited(c: Ctx) -> Answer {
    let l = c.live_session().await?;
    c.json(&json!({
        "state": c.app.edit_of(l.id), "cuts": l.cuts, "ready": !l.edited_path.is_empty(), "size": l.edited_size, "length": l.edited_length, "episode": l.episode_id,
        "clean": l.sound() != l.recording_path,
    }))
}

async fn edit(c: Ctx) -> Answer {
    let l = c.live_session().await?;
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct Ask {
        cuts: Vec<files::Cut>,
    }
    let q: Ask = c.json_in().await?;
    let cuts = files::tidy(&q.cuts, 86400.0);
    if cuts.is_empty() || cuts.len() > 20_000 {
        return Err(bad("choose_what_to_take_out"));
    }
    over(&l)?;
    c.app.edit(&l, cuts)?;
    c.audit("edit", "recording", l.id, &l.recording_path, Map::new()).await;
    c.ok()
}

async fn forget(c: Ctx) -> Answer {
    let mut l = c.live_session().await?;
    if c.app.edit_of(l.id).busy() {
        return Err(bad("wait_until_the_file_is_ready"));
    }
    c.app.forget_edit(&c.st, &mut l).await?;
    c.audit("delete", "recording", l.id, &l.recording_path, Map::new()).await;
    c.ok()
}

/// Publishes a recording in a podcast that is there, or in a new one.
async fn episode(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct Ask {
        podcast: i64,
        /// Of the new one.
        name: String,
        title: String,
    }
    let mut l = c.live_session().await?;
    let q: Ask = c.json_in().await?;
    over(&l)?;
    if let Some(e) = l.episode_id
        && c.app.db.get::<Episode>(e).await?.is_some()
    {
        return Err(bad("this_recording_is_already_an_episode"));
    }
    let (title, name) = (q.title.trim(), q.name.trim());
    if title.is_empty() {
        return Err(bad("give_the_episode_a_title"));
    }
    let p = if q.podcast != 0 {
        c.app.db.one("WHERE station_id = $1 AND source = 'manual' AND id = $2", &[&c.st.id, &q.podcast]).await?.ok_or_else(missing)?
    } else if name.is_empty() {
        return Err(bad("give_the_podcast_a_title"));
    } else {
        Podcast { title: name.into(), ..Default::default() }
    };
    let e = c.app.publish_recording(&c.st, &mut l, p, title).await?;
    c.audit("create", "episode", e.id, &e.title, Map::new()).await;
    c.json(&json!({"podcast": e.podcast_id, "episode": e.id}))
}

async fn publish(c: Ctx) -> Answer {
    let l = c.live_session().await?;
    let Some(e) = l.episode_id.filter(|_| !l.recording_path.is_empty()) else { return Err(missing()) };
    c.app.replace_episode(&c.st, &l).await?;
    c.audit("edit", "episode", e, if l.edited_path.is_empty() { l.sound() } else { &l.edited_path }, Map::new()).await;
    c.ok()
}

async fn create(c: Ctx) -> Answer {
    let l = c.live_session().await?;
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct Ask {
        title: String,
        from: f64,
        to: f64,
        shape: String,
    }
    let q: Ask = c.json_in().await?;
    if l.recording_path.is_empty() || c.app.transcript_of(l.id).await.0.is_none() {
        return Err(bad("the_recording_is_no_longer_there"));
    }
    if q.from < 0.0 || !(2.0..=180.0).contains(&(q.to - q.from)) {
        return Err(bad("a_clip_lasts_between_2_seconds_and_3_minutes"));
    }
    let mut m = Clip {
        station_id: c.st.id,
        session_id: l.id,
        title: radio::clip(q.title.trim(), 120).into(),
        from: q.from,
        to: q.to,
        shape: if q.shape == "wide" { "wide" } else { "tall" }.into(),
        status: "waiting".into(),
        created_at: data::Time::now(),
        ..Default::default()
    };
    c.app.db.insert(&mut m).await?;
    c.app.make_clip(m.clone());
    c.audit("create", "clip", m.id, &m.title, Map::new()).await;
    c.json(&m)
}

async fn list(c: Ctx) -> Answer {
    let of = c.q_int("recording", 0, 1 << 30);
    c.json(&c.app.db.all::<Clip>("WHERE station_id = $1 AND ($2::bigint = 0 OR session_id = $2) ORDER BY id DESC LIMIT 200", &[&c.st.id, &of]).await?)
}

async fn video(c: Ctx) -> Answer {
    let m: Clip = c.own().await?;
    if m.status != "ready" {
        return Err(missing());
    }
    let mut r = crate::send::file(&c.head.headers, &c.app.clip_path(m.id), "video/mp4").await?;
    r.headers_mut().insert(CACHE_CONTROL, HeaderValue::from_static("private, max-age=86400"));
    if c.q("download") == "1" {
        let name: String = m.title.chars().filter(|c| c.is_alphanumeric() || matches!(c, ' ' | '-')).collect();
        let name = if name.trim().is_empty() { "clip" } else { name.trim() };
        let how = HeaderValue::from_str(&crate::send::save_as(&format!("{name}.mp4")));
        r.headers_mut().insert(CONTENT_DISPOSITION, how.unwrap_or(HeaderValue::from_static("attachment")));
    }
    Ok(r)
}

async fn delete(c: Ctx) -> Answer {
    let m: Clip = c.own().await?;
    if matches!(&*m.status, "waiting" | "working") {
        return Err(bad("wait_until_the_video_is_ready"));
    }
    c.app.delete_clip(&m).await?;
    c.audit("delete", "clip", m.id, &m.title, Map::new()).await;
    c.ok()
}
