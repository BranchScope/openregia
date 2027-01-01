//! Where the singing starts in a track, for whoever talks over its beginning.

use crate::ctx::{diff, to_map};
use crate::media::check_cues;
use crate::{Answer, Ctx, Fault, Table, apart, missing};
use data::Media;
use radio::{Singing, either};
use serde::{Deserialize, Serialize};
use serde_json::json;

pub fn routes(r: &mut Table) {
    let at = |s: &str| format!("/api/stations/{{station}}/media/{s}");
    r.on("GET", &at("singing"), "station:view", "where_the_singing_starts_in_the_library", list);
    r.on("POST", &at("singing/search"), "station:media", "listen_for_where_the_singing_starts", |c| async move {
        let mode = c.mode_in().await?;
        c.app.look_for_singing(c.st.media_storage_id, &mode).await?;
        c.ok()
    });
    r.on("GET", &at("{id}/singing"), "station:view", "where_the_singing_starts_in_a_track", |c| async move {
        let m = c.media().await?;
        c.json(&c.run_up(&m).await?)
    });
    // It listens to the sound, whatever the lyrics say: it also answers with what was heard.
    r.on("POST", &at("{id}/singing"), "station:media", "listen_to_a_track_now", |c| async move {
        let (m, app) = (c.media().await?, c.app.clone());
        let track = m.clone();
        let at = apart(async move { app.hear(&track).await }).await?.ok_or_else(missing)?;
        c.json(&json!({"at": at, "known": c.run_up(&m).await?}))
    });
    r.on("PUT", &at("{id}/singing"), "station:media", "say_where_the_singing_starts", |c| async move {
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct In {
            vocals: Option<f64>,
        }
        let (mut m, i) = (c.media().await?, c.json_in::<In>().await?);
        let was = to_map(&m);
        m.vocals = i.vocals;
        check_cues(&mut m)?;
        c.app.db.update(&mut m, &["vocals"]).await?;
        c.audit("update", "track", m.id, either(&m.title, &m.path), diff(&was, &to_map(&m))).await;
        c.app.storage_changed(m.storage_id).await;
        c.json(&c.run_up(&m).await?)
    });
}

/// What the desk needs to count: the point, and from where the track plays on air.
#[derive(Serialize)]
struct RunUp {
    #[serde(flatten)]
    singing: Singing,
    start: f64,
}

impl Ctx {
    async fn run_up(&self, m: &Media) -> Result<RunUp, Fault> {
        Ok(RunUp { singing: self.app.singing_of(m).await?, start: radio::queue::cues(m, &self.st.broadcast).0 })
    }
}

/// The tracks of one kind: heard (to be checked), nobody (none was heard), hand, and lyrics.
async fn list(c: Ctx) -> Answer {
    #[derive(Serialize)]
    struct Row {
        #[serde(flatten)]
        media: Media,
        singing: RunUp,
    }
    let (sid, kind) = (c.st.media_storage_id, c.q("kind"));
    let kind = if kind.is_empty() { "heard" } else { &kind };
    let (ms, total) = c.app.tracks_by_singing(sid, kind, c.q_int("offset", 0, 1 << 30), c.q_int("limit", 30, 100)).await?;
    let all = c.app.singing_of_all(&ms).await?;
    let row = |(media, singing): (Media, Singing)| Row { singing: RunUp { singing, start: radio::queue::cues(&media, &c.st.broadcast).0 }, media };
    let rows: Vec<Row> = ms.into_iter().zip(all).map(row).collect();
    c.json(&json!({"search": c.app.listening_of(sid).await?, "rows": rows, "total": total}))
}
