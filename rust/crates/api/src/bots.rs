//! The calls of Telegram and Discord: what the control panel uses, and what the program of the bots uses.

use crate::crud::{Resource, register};
use crate::outputs::HIDDEN;
use crate::{Answer, Ctx, Fault, Response, Table, bad, denied, empty, missing, send};
use bytes::Bytes;
use data::{BotAccount, BotCall};
use http::HeaderValue;
use http::header::{CACHE_CONTROL, CONTENT_TYPE};
use http_body_util::{BodyExt, StreamBody};
use hyper::body::Frame;
use radio::{BotReport, BotStep, Noted, check_bot_account, check_bot_call};
use serde::Deserialize;
use serde_json::json;
use std::collections::HashMap;
use std::time::Duration;
use tokio::io::AsyncReadExt;
use wire::Tap;

pub fn routes(r: &mut Table) {
    register::<BotAccount>(r);
    register::<BotCall>(r);
    let s = "/api/stations/{station}";
    r.on("GET", &format!("{s}/bots-status"), "station:view", "whether_the_bots_are_running", |c| async move { c.json(&json!({"running": c.app.bots_on()})) });
    r.on("POST", &format!("{s}/bots/{{id}}/login"), "station:webhooks", "sign_in_on_telegram", login);
    r.on("DELETE", &format!("{s}/bots/{{id}}/login"), "station:webhooks", "sign_out_of_telegram", logout);
    let mine = "for_the_program_of_the_bots";
    r.on("POST", "/api/bots/sync", "public", mine, sync);
    r.on("POST", "/api/bots/speech/{id}", "public", mine, spoke);
    r.on("POST", "/api/bots/command", "public", mine, command);
    r.on("GET", "/api/bots/voice/{token}/{file}", "public", mine, voice);
    r.on("GET", "/api/bots/video/{token}/{station_id}/{file}", "public", mine, video);
    r.on("GET", "/api/bots/sound/{token}/{station_id}", "public", mine, |c| sound(c, Tap::Samples));
    r.on("GET", "/api/bots/opus/{token}/{station_id}", "public", mine, |c| sound(c, Tap::Calls));
}

impl Resource for BotAccount {
    const PATH: &'static str = "bots";
    const PERM: &'static str = "webhooks";
    const CLASS: &'static str = "bot";

    fn name(&self) -> String {
        self.kind.clone()
    }

    async fn defaults(_: &Ctx, b: &mut Self) -> Result<(), Fault> {
        b.is_enabled = true;
        Ok(())
    }

    async fn check(_: &Ctx, old: Option<&Self>, b: &mut Self) -> Result<(), Fault> {
        if let Some(old) = old {
            b.kind.clone_from(&old.kind);
            if b.token == HIDDEN {
                b.token.clone_from(&old.token);
            }
            if b.api_hash == HIDDEN {
                b.api_hash.clone_from(&old.api_hash);
            }
            if b.api_id != old.api_id || b.api_hash != old.api_hash {
                b.session.clear(); // a session belongs to the application that opened it
            }
        }
        Ok(check_bot_account(b)?)
    }

    async fn after(c: &Ctx, old: Option<&Self>, new: Option<&Self>) {
        if let (Some(old), None) = (old, new) {
            c.app.db.run("DELETE FROM bot_calls WHERE account_id = $1", &[&old.id]).await.noted("the calls of a bot");
            c.engine().sync_video().await;
        }
    }

    async fn show(c: &Ctx, l: &mut [Self]) -> Result<(), Fault> {
        for b in l {
            c.app.show_bot(b);
            for s in [&mut b.token, &mut b.api_hash] {
                if !s.is_empty() {
                    *s = HIDDEN.into();
                }
            }
        }
        Ok(())
    }
}

impl Resource for BotCall {
    const PATH: &'static str = "calls";
    const PERM: &'static str = "webhooks";
    const CLASS: &'static str = "call";

    fn name(&self) -> String {
        self.title.clone()
    }

    async fn defaults(_: &Ctx, x: &mut Self) -> Result<(), Fault> {
        (x.is_enabled, x.volume, x.quality) = (true, 100, "1080".into());
        Ok(())
    }

    async fn check(c: &Ctx, old: Option<&Self>, x: &mut Self) -> Result<(), Fault> {
        account(c, x.account_id).await?;
        x.asked = old.is_some_and(|o| o.asked) && !x.is_enabled; // turning it on is the yes
        if c.app.db.count::<BotCall>("WHERE account_id = $1 AND place = $2 AND id <> $3", &[&x.account_id, &x.place, &x.id]).await? > 0 {
            return Err(bad("this_call_is_already_in_the_list"));
        }
        Ok(check_bot_call(x)?)
    }

    async fn after(c: &Ctx, _: Option<&Self>, _: Option<&Self>) {
        c.engine().sync_video().await;
    }

    async fn show(c: &Ctx, l: &mut [Self]) -> Result<(), Fault> {
        l.iter_mut().for_each(|x| c.app.show_call(x));
        Ok(())
    }
}

/// An account of this station.
async fn account(c: &Ctx, id: i64) -> Result<BotAccount, Fault> {
    c.app.db.one::<BotAccount>("WHERE station_id = $1 AND id = $2", &[&c.st.id, &id]).await?.ok_or_else(missing)
}

async fn login(c: Ctx) -> Answer {
    let mut s: BotStep = c.json_in().await?;
    let b = account(&c, c.id("id")).await?;
    let clean = |s: &str| s.replace([' ', '-', '(', ')', '.'], "");
    (s.phone, s.code) = (clean(&s.phone), clean(&s.code));
    if s.phone.is_empty() && s.code.is_empty() && s.password.is_empty() {
        return Err(bad("write_something_first"));
    }
    c.app.bots.login(b.id, s);
    c.ok()
}

async fn logout(c: Ctx) -> Answer {
    let mut b = account(&c, c.id("id")).await?;
    b.session.clear();
    c.app.db.update(&mut b, &["session"]).await?;
    c.ok()
}

// ---------------------------------------------------------------- the program of the bots

fn theirs(c: &Ctx) -> Result<(), Fault> {
    if c.app.bots.allowed(c.header("x-bots-token")) { Ok(()) } else { Err(denied()) }
}

async fn sync(c: Ctx) -> Answer {
    theirs(&c)?;
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        accounts: HashMap<String, Option<BotReport>>,
        /// Seconds it can stay here, if nobody needs the voice.
        wait: f64,
    }
    let i: In = serde_json::from_slice(&c.bytes(crate::ctx::LONGEST).await?).map_err(|_| bad("invalid_data"))?;
    if i.wait > 0.0 {
        c.app.await_speech(Duration::from_secs_f64(i.wait.min(5.0))).await;
    }
    let l = i.accounts.into_iter().filter_map(|(k, r)| Some((k.parse().ok()?, r?))).collect();
    c.json(&json!({"accounts": c.app.sync_bots(l).await?, "speech": c.app.speech_work(), "natural": c.app.natural_soon().await}))
}

async fn spoke(c: Ctx) -> Answer {
    theirs(&c)?;
    let sound = send::reader(c.take_body().unwrap_or_else(empty));
    c.app.spoken(c.id("id") as u64, sound, &c.q("error")).await.noted("synthetic voice");
    c.ok()
}

async fn command(c: Ctx) -> Answer {
    theirs(&c)?;
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        account: i64,
        command: String,
        place: String,
        title: String,
    }
    let i: In = c.json_in().await?;
    c.json(&json!({"text": c.app.bot_command(i.account, &i.command, &i.place, &i.title).await?}))
}

/// The addresses with the secret inside look like nothing to whoever does not have it.
fn inside(c: &Ctx) -> Result<(), Fault> {
    if c.app.bots.allowed(c.piece("token")) { Ok(()) } else { Err(missing()) }
}

async fn voice(c: Ctx) -> Answer {
    inside(&c)?;
    let p = c.app.voice_file(c.piece("file")).ok_or_else(missing)?;
    send::file(&c.head.headers, &p, "application/octet-stream").await
}

/// What a WAV file without an end starts with.
fn endless_wav() -> Vec<u8> {
    let mut b = b"RIFF\xff\xff\xff\xffWAVEfmt ".to_vec();
    for v in [16u32, 1 | 2 << 16, 44100, 44100 * 4, 4 | 16 << 16] {
        b.extend(v.to_le_bytes());
    }
    b.extend(b"data\xff\xff\xff\xff");
    b
}

/// Hands the sound of a station to the calls. Discord gets it before anything compresses it, as an endless WAV file, because every channel
/// has a quality of its own; the calls that can send it as it is get it already encoded.
async fn sound(c: Ctx, what: Tap) -> Answer {
    inside(&c)?;
    let wav = what == Tap::Samples;
    let from = c.app.engine(c.id("station_id")).tap(what, if wav { 2.0 } else { 0.0 }).ok_or_else(missing)?;
    let head = if wav { endless_wav() } else { vec![] };
    let all = futures_util::stream::unfold((from, head), |(mut from, head)| async move {
        if !head.is_empty() {
            return Some((Ok::<_, crate::Broken>(Frame::data(Bytes::from(head))), (from, vec![])));
        }
        let mut b = vec![0; 16384];
        let n = from.read(&mut b).await.ok().filter(|n| *n > 0)?;
        b.truncate(n);
        Some((Ok(Frame::data(b.into())), (from, vec![])))
    });
    let mut r = Response::new(BodyExt::boxed_unsync(StreamBody::new(all)));
    let h = r.headers_mut();
    h.insert(CONTENT_TYPE, HeaderValue::from_static(if wav { "audio/wav" } else { "audio/ogg" }));
    h.insert(CACHE_CONTROL, HeaderValue::from_static("no-store"));
    Ok(r)
}

/// The video for the calls, in pieces.
async fn video(c: Ctx) -> Answer {
    inside(&c)?;
    let file = c.piece("file");
    let kind = match radio::ext(file) {
        ".m3u8" => "application/vnd.apple.mpegurl",
        ".mp4" => "video/mp4",
        ".m4s" => "video/iso.segment",
        ".ts" => "video/mp2t",
        ".aac" => "audio/aac",
        _ => return Err(missing()),
    };
    if file.starts_with('.') || !file.bytes().all(|b| b.is_ascii_alphanumeric() || b"_.-".contains(&b)) {
        return Err(missing());
    }
    let p = c.app.engine(c.id("station_id")).calls_folder().join(file);
    let Some(from) = c.q("from").parse::<i64>().ok().filter(|_| file.ends_with(".m3u8")) else {
        return send::file(&c.head.headers, &p, kind).await.map_err(|_| missing());
    };
    // A call reads sound and picture on their own: this way both start from the same piece.
    let list = tokio::fs::read_to_string(p).await.map_err(|_| missing())?;
    c.set(CACHE_CONTROL, "no-cache");
    c.text(kind, list_from(&list, from))
}

/// Drops the pieces of a playlist that come before a number.
fn list_from(list: &str, from: i64) -> String {
    const FIRST: &str = "#EXT-X-MEDIA-SEQUENCE:";
    let Some((head, rest)) = list.split_once("#EXTINF:") else { return list.into() };
    let Some(first) = head.split_once(FIRST).and_then(|(_, n)| n.lines().next()?.trim().parse::<i64>().ok()) else { return list.into() };
    let pieces: Vec<&str> = rest.split("#EXTINF:").collect();
    let drop = (from - first).clamp(0, pieces.len() as i64 - 1);
    let head = head.replacen(&format!("{FIRST}{first}"), &format!("{FIRST}{}", first + drop), 1);
    format!("{head}#EXTINF:{}", pieces[drop as usize..].join("#EXTINF:"))
}

#[cfg(test)]
mod tests {
    use super::list_from;

    #[test]
    fn a_playlist_from_a_piece() {
        let list = "#EXTM3U\n#EXT-X-MEDIA-SEQUENCE:7\n#EXTINF:2,\na7.ts\n#EXTINF:2,\na8.ts\n#EXTINF:2,\na9.ts\n";
        let of = |n: i64, rest: &str| format!("#EXTM3U\n#EXT-X-MEDIA-SEQUENCE:{n}\n{rest}");
        assert_eq!(list_from(list, 3), list);
        assert_eq!(list_from(list, 8), of(8, "#EXTINF:2,\na8.ts\n#EXTINF:2,\na9.ts\n"));
        assert_eq!(list_from(list, 50), of(9, "#EXTINF:2,\na9.ts\n"), "one is always left");
        assert_eq!(list_from("#EXTM3U\n", 3), "#EXTM3U\n");
    }
}
