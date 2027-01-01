//! What listeners do from the public page: requests, votes, messages.

use crate::{Answer, Ctx, Fault, Table, bad, missing, slow};
use data::{Media, SongHistory, SongRequest, StudioMessage, Time};
use radio::now::REPLAYABLE;
use radio::{Kept, REQUESTABLE, clip, ext, safe_name, song_text};
use serde::Deserialize;
use serde_json::{Value, json};
use std::collections::HashMap;
use std::sync::{Arc, Mutex};
use std::time::Duration;

pub fn routes(r: &mut Table) {
    r.public("GET", "/requests", "tracks_that_can_be_requested", false, |c| async move {
        if !c.st.enable_requests {
            return Err(bad("requests_are_closed"));
        }
        songs(c, REQUESTABLE).await
    });
    r.public("POST", "/requests", "request_a_track", false, request);
    r.public("POST", "/vote", "vote_for_the_track_on_air_value", false, vote);
    r.public("POST", "/messages", "write_to_the_studio", false, message);
    r.public("POST", "/voice-message", "record_a_message_for_the_studio", false, voice);
    r.public("POST", "/next-vote", "vote_for_the_next_track", false, vote_next);
    r.public("GET", "/ondemand", "tracks_to_listen_to_on_demand", false, |c| async move {
        if !c.st.enable_on_demand {
            return Err(missing());
        }
        songs(c, REPLAYABLE).await
    });
    r.public("GET", "/ondemand/{id}/audio", "audio_of_an_on_demand_track", false, audio);
}

const MINUTE: Duration = Duration::from_secs(60);
const HOUR: Duration = Duration::from_secs(3600);

/// What the page shows before anybody searches.
const FIRST: i64 = 100;

/// The beginning of each list, kept for a moment: everybody who opens the page asks for it, and it goes through the whole library.
pub(crate) type Lists = Mutex<HashMap<(i64, &'static str), Arc<Kept<(i64, Vec<Value>)>>>>;

async fn songs(c: Ctx, which: &'static str) -> Answer {
    let (q, from, n) = (c.q("q"), c.q_int("offset", 0, 1 << 30), c.q_int("limit", 50, FIRST));
    let (total, rows) = if !q.is_empty() || from > 0 {
        if !c.s.limit.allow(&format!("songs:{}", c.net()), 200, Duration::from_secs(600)) {
            return Err(slow());
        }
        list(&c, which, &q, from, n).await?
    } else {
        let kept = c.s.lists.lock().unwrap().entry((c.st.id, which)).or_default().clone();
        let (total, mut rows) = kept.get(Duration::from_secs(5), || list(&c, which, "", 0, FIRST)).await;
        rows.truncate(n as usize);
        (total, rows)
    };
    c.json(&json!({"total": total, "rows": rows}))
}

async fn list(c: &Ctx, which: &str, text: &str, from: i64, n: i64) -> radio::Result<(i64, Vec<Value>)> {
    let mut f = data::Filter::default();
    f.with("storage_id = ?", c.st.media_storage_id);
    f.with(&which.replace("$1", "?"), c.st.id);
    crate::media::search(&mut f, text);
    let (rest, args) = (f.text(), f.args());
    let total = c.app.db.count::<Media>(rest, &args).await?;
    let page = format!("{rest} ORDER BY lower(artist), lower(title), id LIMIT {n} OFFSET {from}");
    let view = |m: Media| {
        let art = format!("/api/public/{}/art/{}?v={}", c.st.short_name, m.unique_id, m.art_at);
        json!({"id": m.unique_id, "title": m.title, "artist": m.artist, "album": m.album, "length": m.length, "art": art})
    };
    Ok((total, c.app.db.all::<Media>(&page, &args).await?.into_iter().map(view).collect()))
}

async fn audio(c: Ctx) -> Answer {
    let keep = c.q("download") == "1";
    if !c.st.enable_on_demand || keep && !c.st.enable_on_demand_download {
        return Err(missing());
    }
    let sql = format!("WHERE unique_id = $2 AND storage_id = $3 AND {REPLAYABLE}");
    let m: Media = c.app.db.one(&sql, &[&c.st.id, &c.piece("id"), &c.st.media_storage_id]).await?.ok_or_else(missing)?;
    let name = safe_name(&song_text(&m.artist, &m.title)) + ext(&m.path);
    c.give(&c.app.driver(m.storage_id).await?, &m.path, &name, files::mime(&m.path), keep).await
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Asked {
    id: String,
    name: String,
    message: String,
}

async fn request(c: Ctx) -> Answer {
    let i: Asked = c.json_in().await?;
    let (st, db, now) = (&c.st, &c.app.db, Time::now());
    if !st.enable_requests {
        return Err(bad("requests_are_closed"));
    }
    let sql = format!("WHERE unique_id = $2 AND storage_id = $3 AND {REQUESTABLE}");
    let m: Media = db.one(&sql, &[&st.id, &i.id, &st.media_storage_id]).await?.ok_or_else(|| bad("this_track_cant_be_requested"))?;
    // One that nobody answered for a day does not stand in the way of the others.
    let old = now.days(-1);
    let sql = "WHERE station_id = $1 AND played_at IS NULL AND (accepted OR created_at > $2) AND media_id = $3";
    if db.count::<SongRequest>(sql, &[&st.id, &old, &m.id]).await? > 0 {
        return Err(bad("this_track_is_already_requested"));
    }
    let sql = "WHERE station_id = $1 AND ip_hash = $2 AND (played_at IS NULL AND (accepted OR created_at > $3) OR created_at > $4)";
    if db.count::<SongRequest>(sql, &[&st.id, &c.ip_hash(), &old, &now.plus(-300.0)]).await? > 0 {
        return Err(bad("you_already_have_a_pending_request"));
    }
    if st.request_threshold > 0 {
        let since = now.plus(-60.0 * st.request_threshold as f64);
        if db.count::<SongHistory>("WHERE station_id = $1 AND song_id = $2 AND started_at > $3 AND away IS NOT TRUE", &[&st.id, &m.song_id, &since]).await? > 0 {
            return Err(bad("this_track_aired_recently_try_again"));
        }
    }
    if !c.s.limit.allow(&format!("req:{}", c.net()), 6, HOUR) {
        return Err(slow());
    }
    c.engine().request(&m, &c.ip_hash(), clip(i.name.trim(), 60).into(), clip(i.message.trim(), 280).into()).await?;
    c.ok()
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Voted {
    song_id: String,
    value: i64,
}

async fn vote(c: Ctx) -> Answer {
    let i: Voted = c.json_in().await?;
    if !c.st.enable_votes {
        return Err(bad("voting_is_off"));
    }
    if !c.s.limit.allow(&format!("vote:{}", c.net()), 60, HOUR) {
        return Err(slow());
    }
    let (db, who) = (&c.app.db, c.ip_hash());
    // Only what aired recently can be voted.
    let sql = "WHERE station_id = $1 AND song_id = $2 AND song_id <> '' AND started_at > $3 ORDER BY id DESC";
    let h: SongHistory = db.one(sql, &[&c.st.id, &i.song_id, &Time::now().plus(-3.0 * 3600.0)]).await?.ok_or_else(|| bad("this_track_is_no_longer"))?;
    if i.value == 0 {
        db.run("DELETE FROM song_votes WHERE station_id = $1 AND song_id = $2 AND ip_hash = $3", &[&c.st.id, &i.song_id, &who]).await?;
    } else {
        // In one step: whoever counts them meanwhile always finds it.
        let sql = "INSERT INTO song_votes (station_id, song_id, ip_hash, value, title, artist, created_at) VALUES ($1, $2, $3, $4, $5, $6, now())
            ON CONFLICT (station_id, song_id, ip_hash) DO UPDATE SET value = excluded.value, created_at = excluded.created_at";
        db.run(sql, &[&c.st.id, &i.song_id, &who, &i.value.signum(), &h.title, &h.artist]).await?;
    }
    let sum: i64 = db.value("SELECT coalesce(sum(value), 0)::bigint FROM song_votes WHERE station_id = $1 AND song_id = $2", &[&c.st.id, &i.song_id]).await?;
    c.json(&json!({"votes": sum}))
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Chosen {
    id: String,
    choice: i64,
}

async fn vote_next(c: Ctx) -> Answer {
    let i: Chosen = c.json_in().await?;
    if i.id.is_empty() || !c.s.limit.allow(&format!("next:{}", c.net()), 60, 10 * MINUTE) {
        return Err(slow());
    }
    c.json(&c.engine().vote(&i.id, &format!("page {}", c.ip_hash()), usize::try_from(i.choice).unwrap_or(usize::MAX)).map_err(Fault::told)?)
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Written {
    name: String,
    text: String,
}

async fn message(c: Ctx) -> Answer {
    let i: Written = c.json_in().await?;
    if !c.st.enable_messages {
        return Err(bad("messages_are_off"));
    }
    let text = clip(i.text.trim(), 500);
    if text.is_empty() {
        return Err(bad("write_a_message"));
    }
    if !c.s.limit.allow(&format!("msg:{}", c.net()), 5, 10 * MINUTE) {
        return Err(slow());
    }
    let mut m = from(&c, &i.name);
    m.text = text.into();
    c.app.db.insert(&mut m).await?;
    c.app.new_message(&m).await;
    c.ok()
}

fn from(c: &Ctx, name: &str) -> StudioMessage {
    StudioMessage { station_id: c.st.id, name: clip(name.trim(), 60).into(), ip_hash: c.ip_hash(), created_at: Time::now(), ..Default::default() }
}

async fn voice(c: Ctx) -> Answer {
    if !c.st.enable_voice_messages || !c.st.enable_messages {
        return Err(bad("voice_messages_are_off"));
    }
    if !c.s.limit.allow(&format!("voice:{}", c.net()), 6, 10 * MINUTE) || !c.s.limit.allow(&format!("voices:{}", c.st.id), 60, HOUR) {
        return Err(slow());
    }
    if c.app.voices_waiting(c.st.id).await? >= 1000 {
        return Err(bad("the_studio_has_too_many_messages_to_listen_to")); // whoever wants to fill the disk finds it closed
    }
    let f = c.save_body(6 << 20).await?;
    let mut m = from(&c, &c.q("name"));
    let done = c.app.voice_message(&mut m, &f).await;
    let _ = tokio::fs::remove_file(&f).await;
    done.map_err(Fault::told)?;
    c.app.new_message(&m).await;
    c.ok()
}
