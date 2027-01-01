//! Playlists, and what is in them.

use crate::crud::{Resource, Then, check_schedule, register, save_schedule};
use crate::library::PALETTE;
use crate::themes::color;
use crate::{Answer, Ctx, Fault, Response, Table, bad, full, missing};
use data::kind;
use data::{Clock, ClockSlot, GroupMember, Playlist, PlaylistFolder, ScheduleItem, SmartRules, Tx};
use http::header::{CONTENT_DISPOSITION, CONTENT_TYPE, HeaderValue};
use radio::{App, Noted, base_name, check_smart, said, song_id, song_text};
use regex::Regex;
use serde::{Deserialize, Serialize};
use serde_json::json;
use std::collections::HashMap;
use std::sync::{Arc, LazyLock};
use store::{clean, under};

pub fn routes(r: &mut Table) {
    register::<Playlist>(r);
    r.on("POST", "/api/stations/{station}/playlists/rules", "station:playlists", "how_many_tracks_follow_some_rules", |c| async move {
        let mut i: SmartRules = c.json_in().await?;
        i.enabled = true;
        check_smart(&mut i)?;
        let (count, some) = c.app.smart_count(&c.st, &i).await?;
        c.json(&json!({"count": count, "some": some}))
    });
    fn on<F, R>(r: &mut Table, method: &'static str, sub: &str, who: &str, summary: &str, f: F)
    where
        F: Fn(Ctx, Playlist) -> R + Send + Sync + 'static,
        R: Future<Output = Answer> + Send + 'static,
    {
        let f = Arc::new(f);
        r.on(method, &format!("/api/stations/{{station}}/playlists/{{id}}{sub}"), &format!("station:{who}"), summary, move |c| {
            let f = f.clone();
            async move {
                let p = c.playlist(c.id("id")).await?;
                f(c, p).await
            }
        });
    }
    on(r, "GET", "/songs", "view", "tracks_in_the_playlist", songs);
    on(r, "POST", "/songs", "playlists", "add_tracks", add);
    on(r, "POST", "/songs/remove", "playlists", "remove_tracks", remove);
    on(r, "PUT", "/order", "playlists", "reorder_the_tracks", put_in_order);
    on(r, "POST", "/restart", "playlists", "start_the_round_again", |c, p| async move {
        c.app.reset_playlist(&p).await;
        c.ok()
    });
    on(r, "POST", "/folders", "playlists", "link_a_folder", link);
    on(r, "DELETE", "/folders/{folder}", "playlists", "unlink_a_folder", unlink);
    on(r, "POST", "/clone", "playlists", "duplicate_the_playlist", copy);
    on(r, "GET", "/export", "view", "export_as_m3u_or_pls", export);
    on(r, "POST", "/import", "playlists", "import_from_m3u_or_pls", import);
}

impl Ctx {
    /// The clocks go back to the usual rotation at the minutes of something that is not there any more.
    pub async fn clocks_without(&self, gone: impl Fn(&ClockSlot) -> bool) {
        for mut k in self.app.db.all::<Clock>("WHERE station_id = $1", &[&self.st.id]).await.noted("the clocks").unwrap_or_default() {
            let mut changed = false;
            for x in k.slots.iter_mut().filter(|x| gone(x)) {
                *x = ClockSlot { at: x.at, r#do: radio::plan::ROTATION.into(), ..Default::default() };
                changed = true;
            }
            if changed {
                self.app.db.update(&mut k, &["slots"]).await.noted("a clock that used something deleted");
            }
        }
    }

    /// A playlist of this station, with its hours and its folders.
    pub async fn playlist(&self, id: i64) -> Result<Playlist, Fault> {
        let mut l = self.app.db.all::<Playlist>("WHERE station_id = $1 AND id = $2", &[&self.st.id, &id]).await?;
        self.app.with_schedule(&mut l).await?;
        l.pop().ok_or_else(missing)
    }

    /// The playlist chosen for something, if it is one of this station.
    pub async fn has_playlist(&self, id: i64) -> Result<bool, Fault> {
        Ok(self.app.db.count::<Playlist>("WHERE station_id = $1 AND id = $2", &[&self.st.id, &id]).await? > 0)
    }

    async fn playlists_changed(&self) {
        let _ = self.app.drop_jingles(self.st.id).await;
        self.engine().mark_dirty().await;
    }
}

/// Takes note of the tracks of a playlist of jingles: when they leave it they become normal tracks again, and go back by themselves to the
/// playlists tied to their folder.
async fn jingles(app: &Arc<App>, p: &Playlist) -> Then {
    if !p.is_jingle {
        return None;
    }
    let ids = app.db.list::<i64>("SELECT media_id FROM playlist_media WHERE playlist_id = $1", &[&p.id]).await.unwrap_or_default();
    let app = app.clone();
    Some(Box::pin(async move { drop(app.relink(&ids).await) }))
}

impl Resource for Playlist {
    const PATH: &'static str = "playlists";
    const PERM: &'static str = "playlists";
    const CLASS: &'static str = "playlist";

    fn name(&self) -> String {
        self.name.clone()
    }

    fn hide(&mut self) {
        self.remote_url = crate::auth::bare(&self.remote_url);
    }

    async fn defaults(c: &Ctx, p: &mut Self) -> Result<(), Fault> {
        let n = c.app.db.count::<Playlist>("WHERE station_id = $1", &[&c.st.id]).await? as usize;
        *p = Playlist {
            is_enabled: true,
            r#type: kind::DEFAULT.into(),
            source: kind::SONGS.into(),
            order: kind::SHUFFLE.into(),
            weight: 3,
            avoid_duplicates: true,
            in_requests: true,
            in_on_demand: true,
            per_songs: 5,
            per_minutes: 30,
            remote_type: "stream".into(),
            remote_buffer: 10.0,
            color: PALETTE[n % PALETTE.len()].into(),
            ..Default::default()
        };
        Ok(())
    }

    async fn fill(c: &Ctx, l: &mut [Self]) -> Result<(), Fault> {
        Ok(c.app.with_schedule(l).await?)
    }

    async fn check(c: &Ctx, _: Option<&Self>, p: &mut Self) -> Result<(), Fault> {
        p.name = p.name.trim().into();
        if p.name.is_empty() {
            return Err(bad("give_the_playlist_a_name"));
        }
        let kinds = [kind::DEFAULT, kind::PER_SONGS, kind::PER_MINUTES, kind::PER_HOUR, kind::ADVANCED];
        if !kinds.contains(&&*p.r#type)
            || ![kind::SONGS, kind::REMOTE, kind::GROUP].contains(&&*p.source)
            || ![kind::SHUFFLE, kind::RANDOM, kind::SEQUENTIAL].contains(&&*p.order)
        {
            return Err(bad("invalid_playlist_type"));
        }
        (p.weight, p.per_songs) = (p.weight.clamp(1, 25), p.per_songs.clamp(1, 1000));
        (p.per_minutes, p.per_hour_minute) = (p.per_minutes.clamp(1, 1440), p.per_hour_minute.clamp(0, 59));
        if !p.color.is_empty() && !color(&p.color) {
            return Err(bad("the_color_must"));
        }
        if p.source == kind::REMOTE {
            crate::auth::valid_url(&p.remote_url).map_err(|_| bad("write_the_address_of_the_remote"))?;
            if !matches!(&*p.remote_type, "stream" | "playlist") {
                return Err(bad("invalid_remote_stream_type"));
            }
            c.app.check_address(&p.remote_url).await?;
            p.remote_buffer = p.remote_buffer.clamp(1.0, 60.0);
        }
        if p.source == kind::GROUP {
            if p.members.is_empty() {
                return Err(bad("add_at_least_one_block"));
            }
            for (i, m) in p.members.iter_mut().enumerate() {
                if !c.playlist(m.playlist_id).await.is_ok_and(|q| q.source == kind::SONGS) {
                    return Err(said!("block_n_of_the_lineup_doesnt", "n" = i + 1).into());
                }
                m.count = m.count.clamp(1, 50);
            }
        }
        if p.source != kind::SONGS || p.is_jingle {
            (p.smart.enabled, p.mix) = (false, false);
        }
        if p.order == kind::SEQUENTIAL {
            p.mix = false;
        }
        check_smart(&mut p.smart)?;
        check_schedule(&p.schedule)
    }

    async fn saved(_: &Ctx, tx: &Tx, _: Option<&Self>, p: &mut Self) -> Result<(), Fault> {
        save_schedule(tx, Some(p.id), None, &mut p.schedule).await
    }

    async fn leaving(c: &Ctx, p: &Self) -> Then {
        jingles(&c.app, p).await
    }

    async fn after(c: &Ctx, old: Option<&Self>, p: Option<&Self>) {
        if let (Some(old), Some(p)) = (old, p)
            && old.is_jingle
            && !p.is_jingle
            && let Some(then) = jingles(&c.app, old).await
        {
            then.await;
        }
        let _ = c.app.drop_jingles(c.st.id).await;
        if let Some(p) = p {
            let _ = c.app.sync_smart(p).await;
            let app = c.app.clone();
            tokio::spawn(async move { app.measure_missing().await });
            if old.is_some_and(|o| o.order != p.order) {
                c.app.reset_playlist(p).await;
            }
        } else if let Some(old) = old {
            // The lineups that used it must not be left with an empty block.
            for mut g in c.app.db.all::<Playlist>("WHERE station_id = $1 AND source = 'group'", &[&c.st.id]).await.unwrap_or_default() {
                let keep: Vec<GroupMember> = g.members.iter().filter(|m| m.playlist_id != old.id).cloned().collect();
                if keep.len() != g.members.len() {
                    g.members = keep;
                    let _ = c.app.db.update(&mut g, &["members"]).await;
                }
            }
            c.clocks_without(|x| x.r#do == radio::plan::PLAYLIST && x.playlist_id == old.id).await;
            // Its podcasts keep the episodes they have: from now on they are added by hand.
            let sql = "UPDATE podcasts SET source = 'manual', playlist_id = NULL WHERE station_id = $1 AND playlist_id = $2";
            c.app.db.run(sql, &[&c.st.id, &old.id]).await.noted("the podcasts of a playlist that is gone");
            if c.st.next_vote.playlist_id == old.id {
                let mut st = (*c.st).clone();
                (st.next_vote.enabled, st.next_vote.playlist_id) = (false, 0); // nothing to choose from
                c.app.db.update(&mut st, &["next_vote"]).await.noted("the vote for the next track");
            }
        }
        let _ = c.engine().reload().await;
        c.engine().mark_dirty().await;
    }

    async fn show(c: &Ctx, l: &mut [Self]) -> Result<(), Fault> {
        let sql = "SELECT pm.playlist_id, count(*), coalesce(sum(m.length), 0)::float8 FROM playlist_media pm JOIN media m ON m.id = pm.media_id
            JOIN playlists p ON p.id = pm.playlist_id WHERE p.station_id = $1 GROUP BY 1";
        for r in c.app.db.rows(sql, &[&c.st.id]).await? {
            for p in l.iter_mut().filter(|p| p.id == r.get::<_, i64>(0)) {
                (p.num_songs, p.total_length) = (r.get(1), r.get(2));
            }
        }
        Ok(())
    }
}

async fn songs(c: Ctx, p: Playlist) -> Answer {
    #[derive(Serialize)]
    struct Row {
        id: i64,
        media_id: i64,
        unique_id: String,
        title: String,
        artist: String,
        album: String,
        path: String,
        length: f64,
        art_updated_at: i64,
        pending: bool,
        from_folder: bool,
        from_rules: bool,
        bpm: f64,
        key: String,
        position: i64,
    }
    // The second one: the real order of the shuffle in progress.
    let round = c.q("view") == "round" && p.order == kind::SHUFFLE;
    let by = if round { "NOT pm.pending, pm.shuffle_pos, pm.id" } else { "pm.position, pm.id" };
    let sql = format!(
        "SELECT pm.id, pm.media_id, m.unique_id, m.title, m.artist, m.album, m.path, m.length::float8, m.art_at, pm.pending, pm.from_folder, pm.from_rules,
            m.bpm::float8, m.music_key, pm.position::int8 FROM playlist_media pm JOIN media m ON m.id = pm.media_id WHERE pm.playlist_id = $1 ORDER BY {by}"
    );
    let l: Vec<Row> = c
        .app
        .db
        .rows(&sql, &[&p.id])
        .await?
        .iter()
        .map(|r| Row {
            id: r.get(0),
            media_id: r.get(1),
            unique_id: r.get(2),
            title: r.get(3),
            artist: r.get(4),
            album: r.get(5),
            path: r.get(6),
            length: r.get(7),
            art_updated_at: r.get(8),
            pending: r.get(9),
            from_folder: r.get(10),
            from_rules: r.get(11),
            bpm: r.get(12),
            key: r.get(13),
            position: r.get(14),
        })
        .collect();
    c.json(&l)
}

fn has_songs(p: &Playlist) -> Result<(), Fault> {
    if p.source == kind::SONGS { Ok(()) } else { Err(bad("this_playlist_has_no_tracks")) }
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Which {
    ids: Vec<i64>,
    all: bool,
}

async fn add(c: Ctx, p: Playlist) -> Answer {
    let i: Which = c.json_in().await?;
    has_songs(&p)?;
    let sql = "SELECT id FROM media WHERE storage_id = $1 AND id = ANY($2) ORDER BY array_position($2, id)";
    let ids = c.app.db.list::<i64>(sql, &[&c.st.media_storage_id, &i.ids]).await?;
    let n = c.app.add_to_playlist(p.id, &ids, false).await?;
    c.playlists_changed().await;
    c.json(&json!({"added": n}))
}

async fn remove(c: Ctx, p: Playlist) -> Answer {
    let i: Which = c.json_in().await?;
    let then = jingles(&c.app, &p).await;
    let n = c.app.db.run("DELETE FROM playlist_media WHERE playlist_id = $1 AND ($2 OR id = ANY($3))", &[&p.id, &i.all, &i.ids]).await?;
    if let Some(then) = then {
        then.await;
    }
    c.playlists_changed().await;
    c.json(&json!({"removed": n}))
}

async fn put_in_order(c: Ctx, p: Playlist) -> Answer {
    let ids: Vec<i64> = c.json_in().await?;
    let sql = "UPDATE playlist_media x SET position = o.n FROM unnest($2::int8[]) WITH ORDINALITY AS o(id, n) WHERE x.playlist_id = $1 AND x.id = o.id";
    c.app.db.run(sql, &[&p.id, &ids]).await?;
    c.playlists_changed().await;
    c.ok()
}

async fn link(c: Ctx, p: Playlist) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        path: String,
    }
    let i: In = c.json_in().await?;
    has_songs(&p)?;
    let dir = clean(&i.path);
    if p.folders.iter().any(|f| f.path == dir) {
        return Err(bad("this_folder_is_already_linked"));
    }
    c.app.db.insert(&mut PlaylistFolder { playlist_id: p.id, path: dir.clone(), ..Default::default() }).await?;
    let n = c.app.sync_folder(c.st.media_storage_id, p.id, &dir).await?;
    c.playlists_changed().await;
    c.json(&json!({"added": n}))
}

async fn unlink(c: Ctx, p: Playlist) -> Answer {
    let id = c.id("folder");
    if !p.folders.iter().any(|f| f.id == id) {
        return Err(missing());
    }
    c.app.db.delete::<PlaylistFolder>(id).await?;
    // The tracks added by hand, or that are in another folder of the playlist, stay.
    let sql = "SELECT pm.id, m.path FROM playlist_media pm JOIN media m ON m.id = pm.media_id WHERE pm.playlist_id = $1 AND pm.from_folder";
    let rows = c.app.db.rows(sql, &[&p.id]).await?;
    let gone: Vec<i64> = rows.iter().filter(|r| !p.folders.iter().any(|o| o.id != id && under(r.get::<_, &str>(1), &o.path))).map(|r| r.get(0)).collect();
    if !gone.is_empty() {
        let then = jingles(&c.app, &p).await;
        c.app.db.run("DELETE FROM playlist_media WHERE id = ANY($1)", &[&gone]).await?;
        if let Some(then) = then {
            then.await;
        }
    }
    c.playlists_changed().await;
    c.json(&json!({"removed": gone.len()}))
}

async fn copy(c: Ctx, p: Playlist) -> Answer {
    // It gets turned on when it is ready.
    let mut n = Playlist { id: 0, name: c.t("name_copy", &[("name", p.name.clone())]), is_enabled: false, created_at: Default::default(), ..p.clone() };
    (n.folders, n.schedule) = Default::default();
    let mut hours: Vec<ScheduleItem> = if c.q("schedule") == "0" { vec![] } else { p.schedule };
    let tx = c.app.db.begin().await?;
    tx.insert(&mut n).await?;
    save_schedule(&tx, Some(n.id), None, &mut hours).await?;
    tx.run("INSERT INTO playlist_folders (playlist_id, path) SELECT $1, path FROM playlist_folders WHERE playlist_id = $2", &[&n.id, &p.id]).await?;
    let sql = "INSERT INTO playlist_media (playlist_id, media_id, position, shuffle_pos, pending, from_folder, from_rules)
        SELECT $1, media_id, position, floor(random() * 2000000000)::int, true, from_folder, from_rules FROM playlist_media WHERE playlist_id = $2";
    tx.run(sql, &[&n.id, &p.id]).await?;
    tx.commit().await?;
    c.audit("create", "playlist", n.id, &n.name, Default::default()).await;
    c.json(&n)
}

async fn export(c: Ctx, p: Playlist) -> Answer {
    let sql = "SELECT m.artist, m.title, m.path, m.length::float8 FROM media m JOIN playlist_media pm ON pm.media_id = m.id WHERE pm.playlist_id = $1 ORDER BY pm.position, pm.id";
    let rows = c.app.db.rows(sql, &[&p.id]).await?;
    let l = rows.iter().map(|r| (song_text(r.get(0), r.get(1)), r.get::<_, &str>(2), (r.get::<_, f64>(3) + 0.5) as i64));
    let (mut b, mut end) = (String::from("#EXTM3U\r\n"), "m3u8");
    if c.q("format") == "pls" {
        (b, end) = ("[playlist]\r\n".into(), "pls");
        for (i, (song, path, s)) in l.enumerate() {
            let n = i + 1;
            b += &format!("File{n}={path}\r\nTitle{n}={song}\r\nLength{n}={s}\r\n");
        }
        b += &format!("NumberOfEntries={}\r\nVersion=2\r\n", rows.len());
    } else {
        for (song, path, s) in l {
            b += &format!("#EXTINF:{s},{song}\r\n{path}\r\n");
        }
    }
    let mut r = Response::new(full(b));
    r.headers_mut().insert(CONTENT_TYPE, HeaderValue::from_static("audio/x-mpegurl; charset=utf-8"));
    let save = crate::send::save_as(&format!("{}.{end}", radio::safe_name(&p.name)));
    r.headers_mut().insert(CONTENT_DISPOSITION, HeaderValue::from_str(&save).map_err(|_| bad("invalid_data"))?);
    Ok(r)
}

/// The lines of an M3U or PLS file: where the file is, and what its title is, if it says so.
fn read_list(text: &str) -> Vec<(String, String)> {
    static FILE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"(?i)^File\d+=(.+)$").unwrap());
    static OTHER: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"(?i)^(Title|Length|NumberOfEntries|Version)\d*=").unwrap());
    let (mut out, mut title) = (vec![], String::new());
    for l in text.trim_start_matches('\u{feff}').lines() {
        let mut l = l.trim();
        if let Some(m) = FILE.captures(l) {
            l = m.get(1).map_or("", |m| m.as_str());
        } else if let Some(m) = l.strip_prefix("#EXTINF:") {
            title = m.split_once(',').map_or("", |m| m.1).to_string();
            continue;
        } else if l.is_empty() || l.starts_with(['#', '[']) || OTHER.is_match(l) {
            continue;
        }
        out.push((l.to_string(), std::mem::take(&mut title)));
    }
    out
}

/// How many pieces two paths have in common, from the end.
fn common_tail(a: &str, b: &str) -> usize {
    let (a, b) = (a.to_lowercase(), b.to_lowercase());
    a.rsplit('/').zip(b.rsplit('/')).take_while(|(a, b)| a == b).count()
}

/// Puts in a playlist the tracks of a list that are already here. First the path counts, then the name of the file, and at the end "artist -
/// title". An ambiguous name is reported and not guessed.
async fn import(c: Ctx, p: Playlist) -> Answer {
    let b = c.bytes(crate::ctx::LONGEST).await?;
    has_songs(&p)?;
    let rows = c.app.db.rows("SELECT id, path, song_id FROM media WHERE storage_id = $1", &[&c.st.media_storage_id]).await?;
    let (mut by_name, mut by_song): (HashMap<String, Vec<(i64, &str)>>, HashMap<&str, i64>) = Default::default();
    for r in &rows {
        let (id, path): (i64, &str) = (r.get(0), r.get(1));
        by_name.entry(base_name(path).to_lowercase()).or_default().push((id, path));
        by_song.insert(r.get(2), id);
    }
    let (mut ids, mut lost) = (vec![], vec![]);
    for (l, title) in read_list(&String::from_utf8_lossy(&b)) {
        let raw = l.trim_start_matches("file://").replace('\\', "/");
        let (mut best, mut score, mut tie) = (0, 0, false);
        let mut names = vec![raw.clone()]; // there may be a real "%" in the path, or it may be written that way
        if let Ok(u) = percent_encoding::percent_decode_str(&raw).decode_utf8()
            && u != raw
        {
            names.push(u.into_owned());
        }
        for name in &names {
            for (id, path) in by_name.get(&base_name(name).to_lowercase()).into_iter().flatten() {
                let n = common_tail(name, path);
                if n > score {
                    (best, score, tie) = (*id, n, false);
                } else if n == score && *id != best {
                    tie = true;
                }
            }
        }
        if best == 0 && !title.is_empty() {
            let (artist, title) = title.split_once(" - ").unwrap_or(("", &title));
            best = by_song.get(&*song_id(artist.trim(), title.trim())).copied().unwrap_or(0);
        }
        if best == 0 || tie { lost.push(l) } else { ids.push(best) }
    }
    let n = c.app.add_to_playlist(p.id, &ids, false).await?;
    c.engine().mark_dirty().await;
    c.json(&json!({"found": ids.len(), "added": n, "missing": lost}))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn no_list_that_arrives_breaks_it() {
        let (a, b) = (
            "\u{feff}#EXTM3U\r\n#EXTINF:215,Artist - Título\r\nC:\\Music\\a.mp3\r\n\r\nb=c.mp3\n",
            "[playlist]\nFile1=/x/y.flac\nTitle1=Something\nLength1=12\nNumberOfEntries=1\nVersion=2\n",
        );
        noise::spoil(&[a.as_bytes(), b.as_bytes()], 20_000, |b| {
            read_list(&String::from_utf8_lossy(b)).iter().for_each(|(p, _)| _ = common_tail(p, "/Mùsica/a.mp3"));
        });
    }

    #[test]
    fn lists_made_by_others() {
        let l = read_list(
            "\u{feff}#EXTM3U\r\n#EXTINF:215,Artist - Title\r\nC:\\Music\\a.mp3\r\n\r\nb=c.mp3\n[playlist]\nFile1=/x/y.flac\nTitle1=Something\nLength1=12\nNumberOfEntries=1\nVersion=2\n",
        );
        let want = [("C:\\Music\\a.mp3", "Artist - Title"), ("b=c.mp3", ""), ("/x/y.flac", "")];
        assert_eq!(l, want.map(|(a, b)| (a.to_string(), b.to_string())));
        assert_eq!(common_tail("/home/me/Rock/Artist/a.mp3", "rock/artist/A.mp3"), 3);
        assert_eq!(common_tail("a.mp3", "b.mp3"), 0);
    }
}
