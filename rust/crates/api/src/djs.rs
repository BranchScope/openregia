//! Who goes live, their past shows, and who sends music by SFTP.

use crate::crud::{Resource, Then, check_schedule, register, save_schedule};
use crate::{Answer, Ctx, Fault, Table, bad, missing};
use data::{LiveSession, SftpUser, Streamer, Time, Tx};
use radio::{either, hash_password};
use regex::Regex;
use serde_json::json;
use std::collections::HashMap;
use std::sync::LazyLock;

static NAME: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"^[A-Za-z0-9][A-Za-z0-9._-]{1,40}$").unwrap());

pub fn routes(r: &mut Table) {
    register::<Streamer>(r);
    let mut on = |method: &'static str, sub: &str, who: &str, summary: &str, h: fn(Ctx) -> futures_util::future::BoxFuture<'static, Answer>| {
        r.on(method, &format!("/api/stations/{{station}}/{sub}"), &format!("station:{who}"), summary, h)
    };
    on("POST", "streamers/{id}/art", "streamers", "upload_the_djs_photo", |c| Box::pin(photo(c)));
    on("GET", "broadcasts", "reports", "past_live_shows", |c| Box::pin(past(c)));
    on("GET", "broadcasts/{id}/audio", "streamers", "listen_to_or_download_the_recording", |c| Box::pin(sound(c)));
    on("GET", "broadcasts/{id}/video", "streamers", "watch_or_download_the_video_of_a_live_show", |c| {
        Box::pin(async move {
            let l = c.live_session().await?;
            let save = c.q("download") == "1";
            c.kept(&l.video_path, "video/mp4", save).await
        })
    });
    on("GET", "broadcasts/{id}/voices", "streamers", "download_each_voice_of_a_live_show", |c| {
        Box::pin(async move {
            let l = c.live_session().await?;
            c.kept(&l.voices_path, "application/zip", true).await
        })
    });
    on("DELETE", "broadcasts/{id}/video", "streamers", "delete_the_video_of_a_live_show", |c| {
        Box::pin(async move {
            let mut l = c.live_session().await?;
            c.app.delete_show_video(&c.st, &mut l).await?;
            c.audit("delete", "recording", l.id, &c.show_name(&l), Default::default()).await;
            c.ok()
        })
    });
    on("DELETE", "broadcasts/{id}", "streamers", "delete_the_live_show", |c| {
        Box::pin(async move {
            let mut l = c.live_session().await?;
            c.app.delete_recording(&c.st, &mut l).await?;
            c.app.db.delete::<LiveSession>(l.id).await?;
            c.audit("delete", "recording", l.id, &c.show_name(&l), Default::default()).await;
            c.ok()
        })
    });
    on("GET", "connection", "view", "details_to_connect_a_dj_program", |c| {
        Box::pin(async move {
            let g = c.cfg();
            c.json(&json!({"stream_port": g.public_stream, "shoutcast_port": g.public_shoutcast, "sftp_port": g.public_sftp, "mount": format!("/{}", c.st.short_name),
                "base_url": c.app.settings().base_url}))
        })
    });
    register::<SftpUser>(r);
}

impl Ctx {
    /// The live show asked for, with its DJ.
    pub async fn live_session(&self) -> Result<LiveSession, Fault> {
        let mut l: LiveSession = self.own().await?;
        l.streamer = self.app.db.get(l.streamer_id).await?;
        Ok(l)
    }

    /// One of the files of a live show.
    async fn kept(&self, path: &str, kind: &str, save: bool) -> Answer {
        if path.is_empty() {
            return Err(missing());
        }
        let d = self.app.driver(self.st.recordings_storage_id).await?;
        self.give(&d, path, &path.replace('/', "_"), kind, save).await
    }
}

impl Resource for Streamer {
    const PATH: &'static str = "streamers";
    const PERM: &'static str = "streamers";
    const CLASS: &'static str = "dj";

    fn name(&self) -> String {
        either(&self.display_name, &self.username).into()
    }

    async fn defaults(_: &Ctx, d: &mut Self) -> Result<(), Fault> {
        (d.is_active, d.remind_minutes) = (true, 60);
        Ok(())
    }

    async fn fill(c: &Ctx, l: &mut [Self]) -> Result<(), Fault> {
        c.app.with_hours(l).await?;
        l.iter_mut().for_each(|d| d.schedule.retain(|s| s.event_id.is_none())); // those of the events change with the event
        Ok(())
    }

    async fn check(c: &Ctx, old: Option<&Self>, d: &mut Self) -> Result<(), Fault> {
        d.username = d.username.trim().into();
        if !NAME.is_match(&d.username) || d.username.eq_ignore_ascii_case("source") {
            return Err(bad("the_username_can_contain_letters_numbers_dots"));
        }
        if !d.password.is_empty() {
            if d.password.contains([':', ',']) || d.password.len() < 6 {
                return Err(bad("the_password_needs_at_least_6"));
            }
            d.password_hash = hash_password(&d.password).await;
        } else if old.is_none() {
            return Err(bad("choose_a_password_for_the_dj"));
        }
        d.password.clear();
        d.remind_minutes = d.remind_minutes.clamp(0, 24 * 60);
        if d.is_active && old.is_some_and(|o| !o.is_active) {
            d.blocked_until = None;
        }
        let sql = "WHERE station_id = $1 AND lower(username) = lower($2) AND id <> $3";
        if c.app.db.count::<Streamer>(sql, &[&c.st.id, &d.username, &d.id]).await? > 0 {
            return Err(bad("a_dj_with_this_username_already"));
        }
        check_schedule(&d.schedule)
    }

    async fn saved(_: &Ctx, tx: &Tx, _: Option<&Self>, d: &mut Self) -> Result<(), Fault> {
        save_schedule(tx, None, Some(d.id), &mut d.schedule).await
    }

    /// The recordings of a DJ stay under their name, unless who deletes the DJ wants them gone too.
    async fn parting(c: &Ctx, d: &Self) -> Result<(), Fault> {
        if c.q("recordings") == "delete" {
            for mut l in c.app.db.all::<LiveSession>("WHERE streamer_id = $1 AND ended_at IS NOT NULL", &[&d.id]).await? {
                c.app.delete_recording(&c.st, &mut l).await?;
                c.app.db.delete::<LiveSession>(l.id).await?;
            }
        }
        c.app.db.run("UPDATE live_sessions SET streamer_id = NULL, host = $2 WHERE streamer_id = $1", &[&d.id, &d.name()]).await?;
        Ok(())
    }

    async fn leaving(c: &Ctx, d: &Self) -> Then {
        for sql in [
            "DELETE FROM shifts WHERE streamer_id = $1 OR taken_by = $1",
            "DELETE FROM dj_chats WHERE streamer_id = $1",
            "DELETE FROM feeds WHERE streamer_id = $1",
            "DELETE FROM schedule_items WHERE streamer_id = $1",
            "UPDATE events SET streamer_id = NULL WHERE streamer_id = $1",
        ] {
            let _ = c.app.db.run(sql, &[&d.id]).await;
        }
        None
    }

    async fn after(c: &Ctx, old: Option<&Self>, d: Option<&Self>) {
        let Some(old) = old else { return };
        // Who may not go live anymore does not stay live either.
        if d.is_none_or(|d| old.is_active && !d.is_active) && c.engine().live().is_some_and(|l| l.streamer == old.id) {
            c.engine().kick_live(0).await;
        }
    }
}

async fn photo(c: Ctx) -> Answer {
    let mut d: Streamer = c.own().await?;
    let to = c.app.path("art/streamer").join(format!("{}.jpg", d.id));
    c.app.save_image(&c.picture_in().await?, &to, 1000).await?;
    d.art_at = Time::now().unix();
    c.app.db.update(&mut d, &["art_at"]).await?;
    c.new_picture("dj", d.id, either(&d.display_name, &d.username), true).await;
    c.ok()
}

async fn past(c: Ctx) -> Answer {
    let (who, limit, offset) = (c.q_int("streamer", 0, 1 << 30), c.q_int("limit", 50, 200), c.q_int("offset", 0, 1 << 30));
    const SOME: &str = "WHERE station_id = $1 AND ($2::bigint = 0 OR streamer_id = $2)";
    let all = format!(
        "SELECT count(*), count(*) FILTER (WHERE recording_path <> '' OR video_path <> ''),
        coalesce(sum(coalesce(recording_size, 0) + coalesce(edited_size, 0) + coalesce(clean_size, 0) + coalesce(video_size, 0) + coalesce(voices_size, 0)), 0)::int8
        FROM live_sessions {SOME}"
    );
    let all = c.app.db.rows(&all, &[&c.st.id, &who]).await?;
    let all = |i: usize| all.first().map_or(0, |r| r.get::<_, i64>(i));
    let sql = format!("{SOME} ORDER BY started_at DESC LIMIT $3 OFFSET $4");
    let mut l = c.app.db.all::<LiveSession>(&sql, &[&c.st.id, &who, &limit, &offset]).await?;
    let djs = c.app.db.all::<Streamer>("WHERE station_id = $1", &[&c.st.id]).await?;
    for s in &mut l {
        s.streamer = djs.iter().find(|d| d.id == s.streamer_id).cloned();
    }
    // In which podcast each recording is. An episode that was deleted no longer counts.
    let ids: Vec<i64> = l.iter().filter_map(|s| s.episode_id).collect();
    if !ids.is_empty() {
        let rows = c.app.db.rows("SELECT id, podcast_id FROM episodes WHERE id = ANY($1)", &[&ids]).await?;
        let of: HashMap<i64, i64> = rows.iter().map(|r| (r.get(0), r.get(1))).collect();
        for s in &mut l {
            match s.episode_id.and_then(|e| of.get(&e)) {
                Some(p) => s.podcast_id = *p,
                None => s.episode_id = None,
            }
        }
    }
    c.json(&json!({"total": all(0), "kept": all(1), "size": all(2), "rows": l}))
}

async fn sound(c: Ctx) -> Answer {
    let l = c.live_session().await?;
    let file = match (&*c.q("edited"), &*c.q("clean")) {
        ("1", _) => &l.edited_path,
        (_, "1") => &l.clean_path,
        _ => &l.recording_path,
    };
    let save = c.q("download") == "1";
    c.kept(file, files::mime(file), save).await
}

impl Resource for SftpUser {
    const PATH: &'static str = "sftp-users";
    const PERM: &'static str = "media";
    const CLASS: &'static str = "sftp_user";

    fn name(&self) -> String {
        self.username.clone()
    }

    async fn check(_: &Ctx, old: Option<&Self>, u: &mut Self) -> Result<(), Fault> {
        if !NAME.is_match(&u.username) {
            return Err(bad("the_username_can_contain_letters_numbers"));
        }
        if !u.password.is_empty() {
            radio::valid_password(&u.password)?;
            u.password_hash = hash_password(&u.password).await;
        }
        for l in u.public_keys.lines().map(str::trim).filter(|l| !l.is_empty()) {
            if store::public_key(l).is_none() {
                return Err(bad("one_of_the_public_keys_isnt"));
            }
        }
        if old.is_none() && u.password_hash.is_empty() && u.public_keys.is_empty() {
            return Err(bad("a_password_or_a_public_key"));
        }
        u.password.clear();
        Ok(())
    }
}
