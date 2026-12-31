//! The studio in the browser: going live from it, what listeners write and say, and the clips recorded in it.

use crate::ws::{self, Ear, Mouth, Said};
use crate::{Answer, Ctx, Fault, Table, bad, denied, send};
use base::{Time, i18n, note};
use data::{SongRequest, Streamer, StudioMessage};
use radio::media::free_name;
use radio::{Coming, Engine, Error, Live, VOICES, can_station, safe_name, song_id};
use serde::Deserialize;
use serde_json::{Map, json};
use std::sync::Arc;
use std::time::Duration;
use tokio::io::AsyncWriteExt;

/// What the page of the studio says.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Hello {
    #[serde(rename = "type")]
    pub what: String,
    pub user: String,
    pub password: String,
    artist: String,
    title: String,
    /// What follows the live show: resume or next. Empty: as the station prefers.
    after: String,
    /// The connection dropped: this one takes its place.
    again: bool,
    /// The show has numbered pieces, and does not end with the connection: see `radio::ShakyLine`.
    line: String,
    held: f64,
    /// Only what is missing from the recording.
    late: bool,
    /// With stop: how many pieces the show is made of.
    total: i64,
}

pub fn routes(t: &mut Table) {
    let s = "/api/stations/{station}";
    let p = "/api/public/{station}";
    t.on("GET", &format!("{s}/studio/live"), "station:studio", "live_from_the_browser_websocket", |c| async { ws::open(c, 4 << 20, |c, e, m| live(c, e, m, false)) });
    t.on("GET", &format!("{p}/studio/live"), "public", "live_from_the_browser_with_dj", |c| async { ws::open(c, 4 << 20, |c, e, m| live(c, e, m, true)) });
    t.on("GET", &format!("{s}/messages"), "station:studio", "messages_from_listeners", messages);
    t.on("POST", &format!("{s}/messages/read"), "station:studio", "mark_as_read", read);
    t.on("DELETE", &format!("{s}/messages/{{id}}"), "station:studio", "delete_a_message", delete);
    t.on("GET", &format!("{s}/messages/{{id}}/audio"), "station:studio", "hear_a_voice_message", audio);
    t.on("POST", &format!("{s}/messages/{{id}}/air"), "station:broadcast", "put_a_voice_message_on_air", air);
    t.on("POST", &format!("{s}/voice"), "station:media", "save_a_voice_clip_recorded", save_clip);
}

// ---------------------------------------------------------------- what listeners send

async fn messages(c: Ctx) -> Answer {
    let db = &c.app.db;
    let rows = db.all::<StudioMessage>("WHERE station_id = $1 ORDER BY id DESC LIMIT 200", &[&c.st.id]).await?;
    let unread = db.count::<StudioMessage>("WHERE station_id = $1 AND NOT is_read", &[&c.st.id]).await?;
    let asked = db.count::<SongRequest>("WHERE station_id = $1 AND NOT accepted AND played_at IS NULL", &[&c.st.id]).await?;
    c.json(&json!({"rows": rows, "unread": unread, "asked": asked}))
}

async fn read(c: Ctx) -> Answer {
    c.app.db.run("UPDATE studio_messages SET is_read = true WHERE station_id = $1 AND NOT is_read", &[&c.st.id]).await?;
    c.ok()
}

async fn delete(c: Ctx) -> Answer {
    if let Ok(m) = c.own::<StudioMessage>().await {
        c.app.drop_message(&m).await?;
    }
    c.ok()
}

async fn voice(c: &Ctx) -> Result<StudioMessage, Fault> {
    c.own::<StudioMessage>().await.and_then(|m| if m.length > 0.0 { Ok(m) } else { Err(crate::missing()) })
}

async fn audio(c: Ctx) -> Answer {
    let m = voice(&c).await?;
    c.set(http::header::CACHE_CONTROL, "private, max-age=3600");
    send::file(&c.head.headers, &c.app.message_path(m.id), "audio/mpeg").await
}

async fn air(c: Ctx) -> Answer {
    let mut m = voice(&c).await?;
    match &*c.q("when") {
        "live" => c.app.aired(&mut m).await?, // who is live played it from the studio
        w => c.engine().air_message(&mut m, w != "next").await.map_err(Fault::told)?,
    }
    c.audit("action", "message", m.id, if m.name.is_empty() { "?" } else { &m.name }, Map::new()).await;
    c.ok()
}

// ---------------------------------------------------------------- voice clips

async fn save_clip(c: Ctx) -> Answer {
    let tmp = c.save_body(500 << 20).await?;
    let out = c.app.tmp(".mp3");
    let made = clip(&c, &tmp, &out).await;
    let _ = tokio::fs::remove_file(&tmp).await;
    let _ = tokio::fs::remove_file(&out).await;
    made
}

async fn clip(c: &Ctx, tmp: &std::path::Path, out: &std::path::Path) -> Answer {
    let (app, e) = (&c.app, c.engine());
    let mut title = c.q("title").trim().to_string();
    if title.is_empty() {
        title = c.t("voice_clip_date", &[("date", Time::now().at(&c.zone()).strftime("%Y-%m-%d %H.%M").to_string())]);
    }
    files::convert(tmp, out, "mp3", 192).await.map_err(|_| bad("the_recording_cant_be_read"))?;
    let to = free_name(&c.storage().await?, &store::clean(&format!("{VOICES}/{}.mp3", safe_name(&title)))).await;
    let mut m = app.store_upload(c.st.media_storage_id, &to, out).await?;
    let who = &c.me().name;
    (m.title, m.artist) = (title, if who.is_empty() { c.st.name.clone() } else { who.clone() });
    (m.artists, m.song_id) = (vec![m.artist.clone()], song_id(&m.artist, &m.title));
    app.db.update(&mut m, &["title", "artist", "artists", "song_id"]).await?;
    c.write_tags(&mut m, false).await;
    // A link between two tracks: its last seconds go over the beginning of the next one.
    let over = c.q_int("over", 0, 20) as f64;
    if over > 0.0 && m.length > over + 1.0 {
        // Without the silence at the end.
        let end = files::analyze(out, m.length).await.map_or(m.length, |a| if a.cue_out > over + 1.0 { a.cue_out } else { m.length });
        m.start_next = Some(end - over);
        app.db.update(&mut m, &["start_next"]).await?;
    }
    let may = |what: &str| can_station(c.me(), c.st.id, what);
    let (after, list, when) = (c.q_int("after", 0, i64::MAX), c.q_int("playlist", 0, i64::MAX), c.q("when"));
    if after > 0 {
        if !may("broadcast") {
            return Err(denied());
        }
        e.queue_after(&m, after).await?;
    } else if list > 0 {
        if !may("playlists") {
            return Err(denied());
        }
        app.link_after(&c.playlist(list).await?, m.id, c.q_int("song", 0, i64::MAX)).await?;
        e.mark_dirty().await;
    } else if !when.is_empty() && may("broadcast") {
        e.queue_media(&m, &when).await?;
    }
    c.json(&m)
}

// ---------------------------------------------------------------- live from the browser

impl Ctx {
    /// Who people with an account broadcast as: a DJ profile created just for them.
    pub async fn studio_dj(&self) -> Result<Streamer, Fault> {
        let name = format!("studio-{}", self.me().id);
        if let Some(d) = self.app.db.one::<Streamer>("WHERE station_id = $1 AND username = $2", &[&self.st.id, &name]).await? {
            return Ok(d);
        }
        let mut d = Streamer {
            station_id: self.st.id,
            username: name,
            display_name: if self.me().name.is_empty() { "Studio".into() } else { self.me().name.clone() },
            comments: "Created by the browser studio".into(),
            password_hash: radio::hash_password(&radio::token(24)).await,
            is_active: true,
            ..Default::default()
        };
        self.app.db.insert(&mut d).await?;
        Ok(d)
    }

    /// Something that went wrong, in the language of the page.
    pub fn say(&self, e: &Error) -> String {
        i18n::show(&self.lang, &e.pack())
    }
}

/// Tells them why they cannot come in.
pub async fn refuse(c: &Ctx, to: &Mouth, e: &Error) {
    to.tell(&json!({"type": "error", "message": c.say(e)})).await;
    to.close(true).await;
}

/// Hears who is there. None when they cannot come in.
async fn door(c: &Ctx, from: &mut Ear, to: &Mouth, with_password: bool) -> Option<(Streamer, Hello)> {
    let hi = from.first::<Hello>().await.filter(|h| h.what == "hello")?;
    let who = if with_password { c.dj(&hi.user, &hi.password, true).await } else { c.studio_dj().await };
    match who {
        Ok(d) => Some((d, hi)),
        Err(f) => {
            refuse(c, to, &f.why).await;
            None
        }
    }
}

/// What the host asks during the show.
async fn from_desk(e: &Arc<Engine>, to: &Mouth, dj: i64, m: Hello) {
    let Some(l) = e.live().filter(|l| l.streamer == dj) else { return };
    match &*m.what {
        "title" => {
            let t = m.title.trim();
            let t = if m.artist.is_empty() || t.is_empty() { t.to_string() } else { format!("{} - {t}", m.artist) };
            e.set_live_title(&l, &t).await;
        }
        "after" => {
            let back = e.after_live(&l, m.after != "next").await;
            to.tell(&json!({"type": "after", "back": back})).await;
        }
        _ => {}
    }
}

fn ready(l: &Live) -> serde_json::Value {
    json!({"type": "ready", "after": if l.resumes() { "resume" } else { "next" }})
}

/// Receives the sound of microphone and decks from the browser.
async fn live(c: Ctx, mut from: Ear, to: Mouth, with_password: bool) {
    let Some((d, hi)) = door(&c, &mut from, &to, with_password).await else { return };
    let done = if hi.line.is_empty() { straight(&c, from, &to, &d, hi).await } else { over_line(&c, from, &to, &d, hi).await };
    if let Err(e) = done {
        refuse(&c, &to, &e).await;
    }
}

async fn straight(c: &Ctx, mut from: Ear, to: &Mouth, d: &Streamer, hi: Hello) -> Result<(), Error> {
    let e = c.engine();
    if hi.again {
        e.leave_live(d.id);
    }
    let (ours, theirs) = std::os::unix::net::UnixStream::pair()?;
    ours.set_nonblocking(true)?;
    let mut ours = tokio::net::UnixStream::from_std(ours)?;
    let show = Coming {
        kind: "audio/webm".into(),
        client: note("browser_studio", &[]),
        after: hi.after,
        socket: theirs.into(),
        head: vec![],
        hello: vec![],
        held: 0.0,
        session: None,
        recorded_elsewhere: false,
    };
    let l = e.go_live(d, show).await?;
    c.s.rooms.on_air(d.id);
    to.tell(&ready(&l)).await;
    let hear = async {
        while let Some(m) = from.next().await {
            match m {
                Said::Sound(b) => {
                    if ours.write_all(&b).await.is_err() {
                        break;
                    }
                }
                Said::Text(b) => {
                    let Ok(m) = serde_json::from_slice::<Hello>(&b) else { continue };
                    if m.what == "stop" {
                        break;
                    }
                    from_desk(&e, to, d.id, m).await;
                }
            }
        }
        let _ = ours.shutdown().await;
    };
    // The music comes back when the sound ends, and not before: what is still on its way is heard.
    let over = l.ended();
    tokio::pin!(over);
    tokio::select! {
        _ = &mut over => {}
        _ = hear => over.await,
    }
    c.s.rooms.off_air(d.id);
    to.tell(&json!({"type": "ended", "again": l.can_return()})).await;
    to.close(false).await;
    Ok(())
}

/// The same for a line that drops: see `radio::ShakyLine`. A binary message is a piece: its number, whether a new recording begins with it,
/// and the sound.
async fn over_line(c: &Ctx, mut from: Ear, to: &Mouth, d: &Streamer, hi: Hello) -> Result<(), Error> {
    let e = c.engine();
    let Some(l) = e.line(d, &hi.line, hi.held, hi.late).await? else {
        to.tell(&json!({"type": "gone"})).await;
        to.close(false).await;
        return Ok(());
    };
    let (conn, have, fresh) = l.join(&hi.after);
    if !to.tell(&json!({"type": "go", "have": have, "fresh": fresh && !hi.late})).await {
        l.leave_conn(conn);
        return Ok(());
    }
    if !hi.late {
        // It goes on after this connection: the next one finds it on air.
        let (s, l, to, dj) = (c.s.clone(), l.clone(), to.clone(), d.id);
        tokio::spawn(async move {
            let s2 = s.clone();
            l.air(move |x| {
                s2.rooms.on_air(dj);
                let (to, m) = (to.clone(), ready(x));
                tokio::spawn(async move { to.tell(&m).await });
            })
            .await;
            s.rooms.off_air(dj);
        });
    }
    let state = async {
        loop {
            tokio::time::sleep(Duration::from_millis(700)).await;
            let x = l.state();
            if let Some(why) = x.error.as_ref().filter(|_| !hi.late) {
                return Err(Error::Other(why.clone()));
            }
            let mut m = json!(x);
            m["type"] = "state".into();
            if !to.tell(&m).await {
                return Ok(());
            }
        }
    };
    let hear = async {
        while let Some(m) = from.next().await {
            match m {
                Said::Sound(b) if b.len() >= 6 => {
                    let n = u32::from_be_bytes([b[0], b[1], b[2], b[3]]) as i64;
                    let got = l.take(conn, n, b[4] & 1 != 0, b[5..].to_vec()).await?;
                    if got.again && !hi.late {
                        to.tell(&json!({"type": "fresh"})).await;
                    }
                }
                Said::Sound(_) => {}
                Said::Text(b) => match serde_json::from_slice::<Hello>(&b) {
                    Ok(m) if m.what == "stop" => l.over(m.total),
                    Ok(m) => from_desk(&e, to, d.id, m).await,
                    Err(_) => {}
                },
            }
        }
        Ok(())
    };
    let done = tokio::select! {
        r = state => r,
        r = hear => r,
    };
    l.leave_conn(conn);
    done
}
