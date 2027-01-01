//! The music of a station.

use crate::ctx::{diff, patch, to_map};
use crate::{Answer, Ctx, Fault, Table, bad, denied, library, missing, upload};
use base::{Time, note};
use data::{Filter, Media, MediaXray, PlaylistRef, StorageLocation, UnprocessableMedia};
use http::header::{CACHE_CONTROL, HeaderValue};
use radio::media::free_name;
use radio::{Error, base_name, can_station, clean_credit, credit, dir_of, either, ext, like, safe_name, said, song_id};
use serde::Deserialize;
use serde_json::json;
use std::collections::HashMap;
use std::hash::{DefaultHasher, Hash, Hasher};
use std::io::{BufRead, BufReader};
use std::path::Path;
use store::{Drive, clean};

/// By name.
static SAVING: [tokio::sync::Mutex<()>; 64] = [const { tokio::sync::Mutex::const_new(()) }; 64];

fn saving(storage: i64, to: &str) -> &'static tokio::sync::Mutex<()> {
    let mut h = DefaultHasher::new();
    (storage, to.to_lowercase()).hash(&mut h);
    &SAVING[h.finish() as usize % SAVING.len()]
}

pub fn routes(r: &mut Table) {
    const BASE: &str = "/api/stations/{station}/media";
    let at = |s: &str| format!("{BASE}{s}");
    r.on("GET", BASE, "station:view", "browse_or_search_the_music", browse);
    r.on("GET", &at("/folders"), "station:view", "all_folders", |c| async move { c.json(&library::folders(&c).await?) });
    r.on("GET", &at("/errors"), "station:view", "unreadable_files", |c| async move {
        c.json(&c.app.db.all::<UnprocessableMedia>("WHERE storage_id = $1 ORDER BY path", &[&c.st.media_storage_id]).await?)
    });
    r.on("POST", &at("/upload"), "station:media", "upload_a_track_in_parts_id", send);
    r.on("POST", &at("/folders"), "station:media", "new_folder", library::new_folder);
    r.on("POST", &at("/rename"), "station:media", "rename_a_file_or_folder", rename);
    r.on("POST", &at("/batch"), "station:media", "work_on_several_tracks_or_folders", library::batch);
    r.on("POST", &at("/rescan"), "station:media", "rescan_the_library", |c| async move {
        let r = c.app.sync_storage(c.st.media_storage_id, false).await.map_err(|why| Fault { code: 400, why, tag: "".into() })?;
        if r.kept > 0 {
            return Err(said!("almost_all_the_tracks_are_missing", "n" = r.kept).into());
        }
        c.json(&json!({"found": r.found, "added": r.added, "updated": r.updated, "moved": r.moved, "removed": r.removed, "failed": r.failed}))
    });
    r.on("GET", &at("/export"), "station:media", "export_track_details_as_csv", library::export);
    r.on("POST", &at("/import"), "station:media", "import_track_details_from_csv", library::import);
    r.on("GET", &at("/{id}"), "station:view", "track_details", get);
    r.on("PUT", &at("/{id}"), "station:media", "edit_the_track_details", edit);
    r.on("POST", &at("/{id}/art"), "station:media", "upload_the_cover", cover);
    r.on("DELETE", &at("/{id}/art"), "station:media", "remove_the_cover", |c| async move {
        let mut m = c.media().await?;
        c.app.discard_local(&c.app.media_art(&m.unique_id)).await; // an undo finds it again
        m.art_at = 0;
        c.app.db.update(&mut m, &["art_at"]).await?;
        c.new_picture("track", m.id, either(&m.title, &m.path), false).await;
        let warning = c.write_tags(&mut m, true).await;
        c.json(&json!({"ok": true, "warning": warning}))
    });
    r.on("GET", &at("/{id}/waveform"), "station:view", "waveform", |c| async move {
        let b = c.app.waveform(&c.media().await?).await.map_err(|_| bad("cant_draw_the_waveform"))?;
        c.set(CACHE_CONTROL, "private, max-age=3600");
        c.text("application/json", b)
    });
    r.on("GET", &at("/{id}/audio"), "station:view", "listen_to_or_download_the_file", |c| async move {
        let (m, save) = (c.media().await?, c.q("download") == "1");
        if save && !can_station(c.me(), c.st.id, "media") {
            return Err(denied());
        }
        let mut r = c.give(&c.storage().await?, &m.path, base_name(&m.path), files::mime(&m.path), save).await?;
        r.headers_mut().insert(CACHE_CONTROL, HeaderValue::from_static("private, max-age=600"));
        Ok(r)
    });
    r.on("POST", &at("/{id}/queue"), "station:broadcast", "add_to_the_queue_when_now", |c| async move {
        let m = c.media().await?;
        c.engine().queue_media(&m, &c.q("when")).await?;
        c.audit("action", "queue", m.id, &format!("{} - {}", m.artist, m.title), Default::default()).await;
        c.ok()
    });
}

/// Looks for every word in title, artist, album and path. Each one goes through the whole library: beyond ten, nobody is looking for a
/// track.
pub fn search(f: &mut Filter, text: &str) {
    for w in text.split_whitespace().take(10) {
        let what = "(title || ' ' || artist || ' ' || coalesce(artists::text, '') || ' ' || album || ' ' || genre || ' ' || path) ILIKE ?";
        f.with(what, format!("%{}%", like(w)));
    }
}

impl Ctx {
    pub async fn media(&self) -> Result<Media, Fault> {
        let l = self.app.db.one::<Media>("WHERE storage_id = $1 AND id = $2", &[&self.st.media_storage_id, &self.id("id")]).await?;
        l.ok_or_else(missing)
    }

    pub async fn storage(&self) -> Result<Drive, Fault> {
        Ok(self.app.driver(self.st.media_storage_id).await?)
    }

    pub async fn with_playlists(&self, l: &mut [Media]) -> Result<(), Fault> {
        let at: HashMap<i64, usize> = l.iter().enumerate().map(|(i, m)| (m.id, i)).collect();
        let ids: Vec<i64> = at.keys().copied().collect();
        let sql = "SELECT pm.media_id, p.id, p.name FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id
            WHERE p.station_id = $1 AND pm.media_id = ANY($2) ORDER BY p.name";
        for r in self.app.db.rows(sql, &[&self.st.id, &ids]).await? {
            l[at[&r.get::<_, i64>(0)]].playlists.push(PlaylistRef { id: r.get(1), name: r.get(2) });
        }
        Ok(())
    }

    /// Says what is wrong in each file, as far as it was looked at.
    pub async fn with_faults(&self, l: &mut [Media]) -> Result<(), Fault> {
        let ids: Vec<i64> = l.iter().map(|m| m.id).collect();
        for x in self.app.db.all::<MediaXray>("WHERE media_id = ANY($1) AND worst > 0 AND NOT as_is", &[&ids]).await? {
            if let Some(m) = l.iter_mut().find(|m| m.id == x.media_id) {
                m.faults = x.faults.into_iter().map(|f| f.kind).collect();
            }
        }
        Ok(())
    }

    /// Updates the file. If that fails the details stay good, and the person is told.
    pub async fn write_tags(&self, m: &mut Media, art: bool) -> String {
        if self.st.broadcast.write_tags && self.app.save_tags(m, art).await.is_err() { note("the_details_are_saved", &[]) } else { String::new() }
    }
}

async fn browse(c: Ctx) -> Answer {
    let (db, sid) = (&c.app.db, c.st.media_storage_id);
    let (dir, text, filter) = (clean(&c.q("dir")), c.q("q").trim().to_string(), c.q("filter"));
    let playlist = c.q_int("playlist", 0, 1 << 30);
    let flat = !text.is_empty() || !filter.is_empty() || playlist > 0 || c.q("flat") == "1";
    let mut f = Filter::default();
    f.with("storage_id = ?", sid);
    if !dir.is_empty() {
        f.with("starts_with(path, ?)", format!("{dir}/"));
    }
    if !flat {
        let from = dir.chars().count() + usize::from(!dir.is_empty()) + 1;
        f.and(&format!("position('/' in substr(path, {from})) = 0"));
    }
    search(&mut f, &text);
    if playlist > 0 {
        let here = c.st.id;
        f.with(
            &format!("id IN (SELECT pm.media_id FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id AND p.station_id = {here} WHERE p.id = ?)"),
            playlist,
        );
    }
    match &*filter {
        "no-playlist" => {
            f.with("NOT EXISTS (SELECT 1 FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE pm.media_id = media.id AND p.station_id = ?)", c.st.id)
        }
        "duplicates" => f.with("song_id IN (SELECT song_id FROM media WHERE storage_id = ? GROUP BY song_id HAVING count(*) > 1)", sid),
        "never-played" => f.with("NOT EXISTS (SELECT 1 FROM song_histories h WHERE h.media_id = media.id AND h.station_id = ?)", c.st.id),
        "no-cover" => f.and("art_at = 0"),
        "no-artist" => f.and("artist = ''"),
        "faulty" => f.and("EXISTS (SELECT 1 FROM media_xrays x WHERE x.media_id = media.id AND x.worst > 0 AND NOT x.as_is)"),
        _ => {}
    }
    let r = db.rows(&format!("SELECT count(*), coalesce(sum(length), 0)::float8 FROM media {}", f.text()), &f.args()).await?;
    let (total, length): (i64, f64) = r.first().map_or((0, 0.0), |r| (r.get(0), r.get(1)));
    let mut sort = match &*c.q("sort") {
        "title" => "lower(title)",
        "artist" => "lower(artist)",
        "album" => "lower(album)",
        "genre" => "lower(genre)",
        "length" => "length",
        "uploaded_at" => "uploaded_at",
        "year" => "year",
        "size" => "size",
        "path" => "path",
        _ if filter == "duplicates" => "song_id",
        _ => "path",
    }
    .to_string();
    if c.q("desc") == "1" {
        sort += " DESC";
    }
    let (limit, from) = (c.q_int("limit", 100, 500), c.q_int("offset", 0, 1 << 30));
    let mut l = db.all::<Media>(&format!("{} ORDER BY {sort}, id LIMIT {limit} OFFSET {from}", f.text()), &f.args()).await?;
    l.iter_mut().for_each(|m| m.lyrics.clear()); // long, and not shown here
    c.with_playlists(&mut l).await?;
    c.with_faults(&mut l).await?;
    let dirs = if flat { vec![] } else { library::dirs(&c, &dir).await? };
    let s = db.get::<StorageLocation>(sid).await?.unwrap_or_default();
    c.json(
        &json!({"dir": dir, "files": l, "total": total, "length": length, "dirs": dirs, "pending": c.app.jobs.pending(), "used": s.used_bytes, "quota": s.quota_bytes}),
    )
}

async fn send(c: Ctx) -> Answer {
    let name = c.sound_name()?;
    let Some(tmp) = upload::part(&c).await? else { return c.not_done() };
    let done = async {
        let d = c.storage().await?;
        let mut to = clean(&format!("{}/{name}", c.q("dir")));
        // Two files with the same name that arrive together: the second looks for a free one when the first is in its place.
        let _mine = saving(c.st.media_storage_id, &to).lock().await;
        // The same name but a different file: both are kept, nothing is silently replaced.
        if c.q("overwrite") != "1" && !same_file(&d, &to, &tmp).await {
            to = free_name(&d, &to).await?;
        }
        let m = c.app.store_upload(c.st.media_storage_id, &to, &tmp).await?;
        let id = c.q_int("playlist", 0, 1 << 30);
        if id > 0
            && let Ok(p) = c.playlist(id).await
            && p.source == data::kind::SONGS
        {
            c.app.add_to_playlist(p.id, &[m.id], false).await?;
            c.engine().mark_dirty().await;
        }
        c.audit("create", "track", m.id, &m.path, Default::default()).await;
        c.json(&json!({"done": true, "media": m}))
    }
    .await;
    let _ = tokio::fs::remove_file(&tmp).await;
    done
}

/// Whether a storage already has this very file under that name. The same length is not enough: a spot made again in the same program often
/// has exactly the one of before.
async fn same_file(d: &Drive, p: &str, file: &Path) -> bool {
    let same = async {
        let old = d.stat(p).await.ok().filter(|o| !o.dir)?;
        let new = tokio::fs::metadata(file).await.ok()?;
        if new.len() as i64 != old.size {
            return None;
        }
        let (a, b) = (d.local(p).await.ok()?, file.to_path_buf());
        tokio::task::spawn_blocking(move || alike(&a, &b)).await.ok()?.ok()
    };
    same.await.unwrap_or(false)
}

/// Whether two files of the same length have the same content.
fn alike(a: &Path, b: &Path) -> std::io::Result<bool> {
    let open = |p: &Path| std::fs::File::open(p).map(|f| BufReader::with_capacity(1 << 16, f));
    let (mut a, mut b) = (open(a)?, open(b)?);
    loop {
        let (x, y) = (a.fill_buf()?, b.fill_buf()?);
        let n = x.len().min(y.len());
        if x[..n] != y[..n] || x.is_empty() != y.is_empty() {
            return Ok(false);
        }
        if n == 0 {
            return Ok(true);
        }
        a.consume(n);
        b.consume(n);
    }
}

async fn rename(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        from: String,
        name: String,
    }
    let i: In = c.json_in().await?;
    let (from, mut name) = (clean(&i.from), safe_name(&i.name));
    if name.is_empty() {
        return Err(bad("write_the_new_name"));
    }
    if files::is_audio(&from) && !ext(&name).eq_ignore_ascii_case(ext(&from)) {
        name += ext(&from);
    }
    let to = clean(&format!("{}/{name}", dir_of(&from)));
    c.app.move_path(c.st.media_storage_id, &from, &to).await?;
    c.audit("update", "track", "", &format!("{from} → {to}"), Default::default()).await;
    c.json(&json!({"path": to}))
}

async fn get(c: Ctx) -> Answer {
    let mut l = [c.media().await?];
    c.with_playlists(&mut l).await?;
    let mut v = to_map(&l[0]);
    let r = c.app.db.rows("SELECT count(*), max(started_at) FROM song_histories WHERE station_id = $1 AND media_id = $2", &[&c.st.id, &l[0].id]).await?;
    let (plays, last): (i64, Option<Time>) = r.first().map_or((0, None), |r| (r.get(0), r.get(1)));
    let b = &c.st.broadcast;
    for (k, x) in [("plays", json!(plays)), ("last_played", json!(last)), ("loudness_target", json!(b.loudness_target)), ("loudness_enabled", json!(b.loudness_enabled))]
    {
        v.insert(k.into(), x);
    }
    c.json(&v)
}

/// What comes from the file cannot be written by hand.
fn keep_file(old: &Media, m: &mut Media) {
    let o = old.clone();
    (m.path, m.song_id, m.length, m.size, m.mtime, m.art_at) = (o.path, o.song_id, o.length, o.size, o.mtime, o.art_at);
    (m.loudness, m.true_peak, m.auto_cue_in, m.auto_cue_out, m.analyzed, m.uploaded_at) =
        (o.loudness, o.true_peak, o.auto_cue_in, o.auto_cue_out, o.analyzed, o.uploaded_at);
}

async fn edit(c: Ctx) -> Answer {
    let mut m = c.media().await?;
    let (old, before) = (m.clone(), to_map(&m));
    let change = c.change().await?;
    let sent = |k: &str| change.contains_key(k);
    let both = sent("artist") && sent("artists");
    patch(&mut m, change)?;
    keep_file(&old, &mut m);
    clean_credit(&mut m);
    // The last one: the guests of a new title.
    if !both || m.artist.is_empty() || m.artists.is_empty() || m.title != old.title && m.artists == old.artists {
        credit(&old, &mut m);
    }
    check_cues(&mut m)?;
    m.song_id = song_id(&m.artist, &m.title);
    c.app.db.save(&mut m).await?;
    let warning = if tags_changed(&old, &m) { c.write_tags(&mut m, false).await } else { String::new() };
    c.audit("update", "track", m.id, either(&m.title, &m.path), diff(&before, &to_map(&m))).await;
    c.app.storage_changed(m.storage_id).await;
    c.json(&json!({"media": m, "warning": warning}))
}

async fn cover(c: Ctx) -> Answer {
    let mut m = c.media().await?;
    c.app.save_image(&c.picture_in().await?, &c.app.media_art(&m.unique_id), 1200).await?;
    m.art_at = base::time::unix();
    c.app.db.update(&mut m, &["art_at"]).await?;
    c.new_picture("track", m.id, either(&m.title, &m.path), true).await;
    let warning = c.write_tags(&mut m, true).await;
    c.json(&json!({"art_updated_at": m.art_at, "warning": warning}))
}

pub fn check_cues(m: &mut Media) -> Result<(), Error> {
    if [m.cue_in, m.cue_out, m.start_next].iter().flatten().any(|v| !(0.0..=m.length + 0.5).contains(v)) || m.vocals.is_some_and(|v| v.is_nan() || v > m.length + 0.5) {
        return Err(said!("cue_points_must_be_within"));
    }
    m.vocals = m.vocals.map(|v| if v < 0.0 { -1.0 } else { v }); // nobody sings
    if let (Some(a), Some(b)) = (m.cue_in, m.cue_out)
        && b - a < 1.0
    {
        return Err(said!("at_least_one_second_must_remain"));
    }
    if [m.fade_in, m.fade_out].iter().flatten().any(|v| !(0.0..=30.0).contains(v)) {
        return Err(said!("fades_go_from_0_to_30"));
    }
    if m.amplify.is_some_and(|a| a.abs() > 40.0) {
        return Err(said!("volume_goes_from_40_to_plus"));
    }
    Ok(())
}

pub fn tags_changed(a: &Media, b: &Media) -> bool {
    let all = |m: &Media| [&m.title, &m.artist, &m.album, &m.genre, &m.year, &m.isrc, &m.lyrics, &m.label, &m.composer].map(|s| s.clone());
    a.artists != b.artists || all(a) != all(b)
}
