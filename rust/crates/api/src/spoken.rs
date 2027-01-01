//! What was said in the recordings and in the episodes, to look through it.

use crate::{Answer, Ctx, Fault, Table, bad};
use data::{Episode, Podcast, WordsHunt};
use radio::clips::{Listening, Transcript};
use serde::Deserialize;
use serde_json::{Value, json};

pub fn routes(r: &mut Table) {
    let (base, p) = ("/api/stations/{station}/words", "station:podcasts");
    r.on("GET", base, p, "how_many_recordings_have_their_words", work);
    r.on("POST", base, p, "write_down_what_is_said_in_all_the_recordings", write);
    r.on("GET", &format!("{base}/search"), p, "search_what_was_said", search);
}

async fn work(c: Ctx) -> Answer {
    let (w, h) = (c.app.words_work(c.st.id).await?, c.app.hears());
    c.json(&json!({"work": w, "able": h.able, "fast": h.fast, "precise": h.precise, "prefer_precise": radio::clips::precise_suits()}))
}

async fn write(c: Ctx) -> Answer {
    let h: WordsHunt = c.json_in().await?;
    if !["", radio::ONCE, radio::ALWAYS].contains(&&*h.mode) {
        return Err(bad("invalid_data"));
    }
    if !h.mode.is_empty() && !c.app.hears().able {
        return Err(bad("this_installation_cannot_recognize_speech"));
    }
    c.app.write_words(c.st.id, h).await?;
    c.ok()
}

async fn search(c: Ctx) -> Answer {
    let q = c.q("q").trim().to_string();
    if q.len() > 300 {
        return Err(bad("the_text_is_too_long"));
    }
    let r = c.app.find_words(c.st.id, &q, c.q_int("offset", 0, 1 << 30) as usize, c.q_int("limit", 30, 100) as usize).await?;
    c.json(&r)
}

/// What a page needs to show the words of something, or to ask for them.
pub(crate) fn state(c: &Ctx, t: Option<Transcript>, now: Listening, about: Value) -> Answer {
    let h = c.app.hears();
    c.json(&json!({
        "state": now, "transcript": t, "able": h.able, "fast": h.fast, "precise": h.precise, "prefer_precise": radio::clips::precise_suits(), "recording": about,
    }))
}

pub(crate) async fn of_episode(c: &Ctx, e: &Episode) -> Answer {
    let (t, now) = c.app.episode_words(e).await?;
    state(c, t, now, json!({"id": e.id, "start": e.created_at, "host": e.title, "here": !e.media_path.is_empty() || e.media_id.is_some()}))
}

pub(crate) async fn write_episode(c: &Ctx, p: &Podcast, e: &Episode) -> Result<(), Fault> {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct Ask {
        precise: bool,
    }
    let q: Ask = c.json_in().await?;
    Ok(c.app.listen_to_episode(p, e, q.precise).await?)
}
