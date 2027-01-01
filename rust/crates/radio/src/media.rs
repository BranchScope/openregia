//! The music of the stations: the files, what is written about them, the playlists that are tied to folders.

use crate::artists::{credit_tags, first_tag, split_artists, with_guests};
use crate::energy::NEEDS_ENERGY;
use crate::queue::{cues, is_voice};
use crate::{App, Error, Noted, Result, base_name, clean, clip, ext, hash_token, lower, one_line, refuse, said, song_id, token};
use data::{BroadcastConfig, CustomField, Media, MediaBeats, Playlist, PlaylistFolder, PlaylistMedia, StorageLocation, Time, UnprocessableMedia};
use rand::Rng;
use std::collections::{HashMap, HashSet};
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex};
use store::Drive;
use tokio::sync::mpsc;
use tokio::task::JoinSet;

/// A file written less than this ago may still be on its way.
const STILL: i64 = 8;

/// What a look at the files found.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct Synced {
    pub found: usize,
    pub added: usize,
    pub updated: usize,
    pub moved: usize,
    pub removed: usize,
    pub failed: usize,
    /// Just written: left to the next round.
    pub fresh: usize,
    /// Not found, but so many that it must be the disk.
    pub kept: usize,
}

/// Work on the tracks that can wait: loudness, silences, tempo and key.
pub struct Jobs {
    analyze: mpsc::Sender<i64>,
    measure: mpsc::Sender<i64>,
    todo: Mutex<Option<(mpsc::Receiver<i64>, mpsc::Receiver<i64>)>>,
    /// Who listens to a track from the beginning to the end, for its tempo or to recognize it: one at a time, nobody is in a hurry.
    pub(crate) measuring: tokio::sync::Mutex<()>,
}

/// What changes place in a storage, and how many times. While something moves, for a moment the file is already in the new place and the
/// library still says the old one: whoever looked just then would take the tracks away, with their playlists.
#[derive(Default)]
pub(crate) struct Motion(Mutex<HashMap<i64, Arc<tokio::sync::Mutex<u64>>>>);

impl Motion {
    pub fn of(&self, storage: i64) -> Arc<tokio::sync::Mutex<u64>> {
        self.0.lock().unwrap().entry(storage).or_default().clone()
    }
}

/// The date of a file that we moved: on S3 it gets a new one, which does not mean that it has changed.
const UNDATED: i64 = -1;

impl Default for Jobs {
    fn default() -> Jobs {
        let ((analyze, a), (measure, m)) = (mpsc::channel(10_000), mpsc::channel(10_000));
        Jobs { analyze, measure, todo: Mutex::new(Some((a, m))), measuring: Default::default() }
    }
}

fn waiting(q: &mpsc::Sender<i64>) -> usize {
    q.max_capacity() - q.capacity()
}

impl Jobs {
    pub fn pending(&self) -> usize {
        waiting(&self.analyze)
    }

    /// Looks at a track again, when its turn comes.
    pub fn analyze(&self, id: i64) {
        let _ = self.analyze.try_send(id); // when there are too many, the periodic check takes care of it
    }
}

/// How many things at a time, on this computer.
pub(crate) fn hands(share: usize) -> usize {
    (std::thread::available_parallelism().map_or(1, |n| n.get()) / share).clamp(1, 4)
}

/// What is known about a track in the playlists: only this counts when folders are looked at.
type Place = (i64, String);

impl App {
    /// A storage. When it has a second copy, that one steps in while the first does not respond.
    pub async fn driver(&self, storage: i64) -> Result<Drive> {
        let l = self.db.get::<StorageLocation>(storage).await?.ok_or_else(|| said!("storage_not_found"))?;
        let d = self.store.get(&l)?;
        if l.mirror_id == 0 {
            return Ok(d);
        }
        let Some(m) = self.db.get::<StorageLocation>(l.mirror_id).await? else { return Ok(d) };
        Ok(match self.store.get(&m) {
            Ok(second) => self.store.mirrored(l.id, d, second),
            Err(_) => d,
        })
    }

    /// A track on this computer.
    pub async fn file_of(&self, m: &Media) -> Result<PathBuf> {
        Ok(self.driver(m.storage_id).await?.local(&m.path).await?)
    }

    pub fn path(&self, parts: &str) -> PathBuf {
        self.cfg.data.join(parts)
    }

    /// A file that nobody uses yet.
    pub fn tmp(&self, name: &str) -> PathBuf {
        self.path("tmp").join(format!("{}{name}", token(8)))
    }

    pub fn media_art(&self, unique: &str) -> PathBuf {
        self.path("art/media").join(format!("{unique}.jpg"))
    }

    pub(crate) fn waveform_path(&self, unique: &str) -> PathBuf {
        self.path("waveforms").join(format!("{unique}.json"))
    }

    /// Brings the database in line with the files.
    ///
    /// Two precautions: if the storage does not respond nothing is deleted, and a file just written (upload still in progress) is left to
    /// the next round, unless whoever asks knows that the files are complete.
    pub async fn sync_storage(&self, id: i64, complete: bool) -> Result<Synced> {
        if !self.syncing.lock().unwrap().insert(id) {
            refuse!("a_scan_is_already_running");
        }
        let r = self.look_at_storage(id, complete).await;
        self.syncing.lock().unwrap().remove(&id);
        r
    }

    async fn look_at_storage(&self, id: i64, complete: bool) -> Result<Synced> {
        let (db, d, motion) = (&self.db, self.driver(id).await?, self.motion.of(id));
        // How many moves there have been, when nothing is moving right now.
        let still = || motion.try_lock().map(|n| *n).map_err(|_| said!("a_scan_is_already_running"));
        let before = still()?;
        let all = d.walk().await.map_err(|e| said!("the_storage_cant_be_read_nothing", "error" = Error::from(e).pack()))?;
        let used: i64 = all.iter().filter(|i| !i.dir).map(|i| i.size).sum();
        let files: HashMap<String, store::Info> = all.into_iter().filter(|i| !i.dir && files::is_audio(&i.path)).map(|i| (i.path.clone(), i)).collect();
        db.run("UPDATE storage_locations SET used_bytes = $2 WHERE id = $1", &[&id, &used]).await?;
        let mut out = Synced { found: files.len(), ..Default::default() };
        let known = db.rows("SELECT id, path, mtime, size FROM media WHERE storage_id = $1", &[&id]).await?;
        if still()? != before {
            refuse!("a_scan_is_already_running"); // what was read is half old and half new: the next round will tell
        }

        let mut bad = HashMap::new();
        for b in db.all::<UnprocessableMedia>("WHERE storage_id = $1", &[&id]).await? {
            if files.contains_key(&b.path) {
                bad.insert(b.path, b.mtime);
            } else {
                db.delete::<UnprocessableMedia>(b.id).await?;
            }
        }
        let (mut jobs, mut seen, mut gone, mut by_sign) = (vec![], HashSet::new(), HashSet::new(), HashMap::<(i64, i64), Vec<i64>>::new());
        for r in &known {
            let (media, path, mtime, size): (i64, String, i64, i64) = (r.get(0), r.get(1), r.get(2), r.get(3));
            match files.get(&path) {
                None => {
                    gone.insert(media);
                    by_sign.entry((size, mtime)).or_default().push(media);
                }
                Some(f) => {
                    if mtime == UNDATED && f.size == size {
                        db.run("UPDATE media SET mtime = $2 WHERE id = $1", &[&media, &f.mtime]).await?;
                    } else if (f.mtime, f.size) != (mtime, size) && (f.mtime == 0 || bad.get(&path) != Some(&f.mtime)) {
                        // Not those that are damaged, and have been looked at already.
                        jobs.push(path.clone());
                        out.updated += 1;
                    }
                    seen.insert(path);
                }
            }
        }
        let now = Time::now().unix();
        for (p, f) in &files {
            if seen.contains(p) || f.mtime != 0 && bad.get(p) == Some(&f.mtime) {
                continue;
            }
            if !complete && d.is_local() && now - f.mtime < STILL {
                out.fresh += 1;
                continue;
            }
            // A file moved from outside the management area: same size and same date. Its details are kept, with playlists, history and cue
            // points, instead of being created from scratch.
            if let Some([one]) = by_sign.get(&(f.size, f.mtime)).map(|l| l.as_slice())
                && gone.remove(one)
            {
                db.run("UPDATE media SET path = $2 WHERE id = $1", &[one, p]).await?;
                self.relink_folders(id, &[(*one, p.clone())]).await?;
                out.moved += 1;
                continue;
            }
            jobs.push(p.clone());
            out.added += 1;
        }
        // Almost nothing is left of the library: a disk that is not connected, most likely. Without the tracks, their places in the
        // playlists, their points and everything written by hand would be lost for good.
        if files.len() * 10 < known.len() {
            out.kept = std::mem::take(&mut gone).len();
        }
        let (mut set, most) = (JoinSet::new(), hands(2));
        for p in jobs {
            while set.len() >= most {
                out.failed += set.join_next().await.is_some_and(|r| !r.unwrap_or(false)) as usize;
            }
            let me = self.arc();
            set.spawn(async move {
                let done = me.import(id, &p).await;
                if let Err(e) = &done {
                    tracing::warn!(file = p, err = %e, "a file is not read");
                }
                done.is_ok()
            });
        }
        while let Some(r) = set.join_next().await {
            out.failed += !r.unwrap_or(false) as usize;
        }
        let gone: Vec<i64> = gone.into_iter().collect();
        for part in gone.chunks(100) {
            // A few at a time: whoever wants to move something waits.
            let _still = motion.lock().await;
            // Meanwhile a file may have been moved from the management area: they are looked at again.
            let now = db.rows("SELECT id, path FROM media WHERE id = ANY($1)", &[&part]).await?;
            let (lost, answers) = lost(&d, now.iter().map(|r| (r.get(0), r.get(1)))).await;
            self.remove_media(&lost).await?;
            out.removed += lost.len();
            if !answers {
                break;
            }
        }
        if out.added + out.updated + out.moved + out.removed > 0 {
            self.storage_changed(id).await;
        }
        Ok(out)
    }

    pub async fn storage_stations(&self, id: i64) -> Vec<i64> {
        self.db.list("SELECT id FROM stations WHERE media_storage_id = $1", &[&id]).await.noted("the stations of a storage").unwrap_or_default()
    }

    pub async fn storage_changed(&self, id: i64) {
        for s in self.storage_stations(id).await {
            self.engine(s).mark_dirty().await;
            self.bus.tell(s, "media", &(), false);
        }
        self.smart_later();
    }

    /// Takes the tracks of a storage out of the library, with what was kept for them.
    pub async fn forget_tracks(&self, storage: i64) -> Result<()> {
        let ids: Vec<i64> = self.db.list("SELECT id FROM media WHERE storage_id = $1", &[&storage]).await?;
        for some in ids.chunks(1000) {
            self.remove_media(some).await?;
        }
        Ok(())
    }

    pub(crate) async fn remove_media(&self, ids: &[i64]) -> Result<()> {
        // The report for the collecting societies is made later: who wrote a track that was played must still be there.
        let sql = "INSERT INTO past_credits (media_id, composer, label, isrc) SELECT id, composer, label, isrc FROM media m
			WHERE id = ANY($1) AND (composer <> '' OR label <> '' OR isrc <> '') AND EXISTS (SELECT 1 FROM song_histories h WHERE h.media_id = m.id)
			ON CONFLICT (media_id) DO UPDATE SET composer = excluded.composer, label = excluded.label, isrc = excluded.isrc";
        self.db.run(sql, &[&ids]).await?;
        // Without sound they are not published.
        self.db.run("UPDATE episodes SET media_id = NULL, media_name = '', size = 0, length = 0 WHERE media_id = ANY($1)", &[&ids]).await?;
        let gone: Vec<String> = self.db.list("DELETE FROM media WHERE id = ANY($1) RETURNING unique_id", &[&ids]).await?;
        for u in gone {
            self.discard_local(&self.media_art(&u)).await;
            self.discard_local(&self.proposed_art(&u)).await;
            let _ = tokio::fs::remove_file(self.waveform_path(&u)).await;
            let _ = tokio::fs::remove_file(self.print_path(&u)).await;
        }
        Ok(())
    }

    /// Reads a file and creates or updates its details. Cue points, fades, playlists and volume chosen by people are never overwritten.
    pub async fn import(&self, storage: i64, p: &str) -> Result<Media> {
        let d = self.driver(storage).await?;
        let info = d.stat(p).await?;
        let local = d.local(p).await?;
        let read = match files::probe(&local).await {
            Ok(r) => r,
            Err(e) => {
                let e = Error::from(e);
                let sql = "INSERT INTO unprocessable_media (storage_id, path, mtime, error, created_at) VALUES ($1, $2, $3, $4, now())
					ON CONFLICT (storage_id, path) DO UPDATE SET mtime = excluded.mtime, error = excluded.error";
                self.db.run(sql, &[&storage, &p, &info.mtime, &e.pack()]).await?;
                return Err(e);
            }
        };
        let old = self.db.one::<Media>("WHERE storage_id = $1 AND path = $2", &[&storage, &p]).await?;
        let new = old.is_none();
        let mut m = old.unwrap_or_else(|| Media {
            storage_id: storage,
            path: p.into(),
            unique_id: hash_token(&token(16))[..24].into(),
            uploaded_at: Time::now(),
            ..Default::default()
        });
        let t: HashMap<String, String> = read.tags.iter().map(|(k, v)| (k.clone(), one_line(&v.trim_matches(['\0', ' ']).replace('\0', "; ")))).collect();
        let tag = |names: &[&str]| first_tag(&t, names).to_string();
        let title = tag(&["title"]);
        credit_tags(&t, &title, &mut m);
        (m.title, m.album, m.genre) = (title, tag(&["album"]), tag(&["genre"]));
        (m.isrc, m.year) = (tag(&["isrc", "tsrc"]), clip(&tag(&["date", "year", "tyer"]), 4).into());
        (m.label, m.composer) = (tag(&["publisher", "label", "organization", "tpub"]), tag(&["composer", "tcom"]));
        if let Some((_, l)) = read.tags.iter().find(|(k, _)| files::is_words(k)) {
            m.lyrics = clean(l);
        }
        if m.title.is_empty() {
            // Without tags the name of the file is used, trying "Artist - Title".
            let name = base_name(p).strip_suffix(ext(p)).unwrap_or(p);
            match name.split_once(" - ").filter(|_| m.artist.is_empty()) {
                Some((a, t)) => {
                    (m.artist, m.title) = (a.trim().into(), t.trim().into());
                    m.artists = split_artists(&m.artist);
                }
                None => m.title = name.replace('_', " "),
            }
            m.artists = with_guests(std::mem::take(&mut m.artists), &m.title);
        }
        for f in self.db.all::<CustomField>("WHERE auto_tag <> ''", &[]).await? {
            let v = tag(&[&lower(&f.auto_tag)]);
            if !v.is_empty() {
                m.custom.insert(f.short_name, v);
            }
        }
        // Today's news are as long as yesterday's.
        if (m.size, m.mtime) != (info.size, info.mtime) || m.length != read.duration {
            (m.analyzed, m.measured, m.bpm, m.key, m.beats) = (false, false, 0.0, String::new(), MediaBeats::default());
            let _ = tokio::fs::remove_file(self.waveform_path(&m.unique_id)).await;
            if !new {
                self.forget_sound(&m).await?;
            }
        }
        (m.length, m.size, m.mtime, m.song_id, m.has_video) = (read.duration, info.size, info.mtime, song_id(&m.artist, &m.title), read.has_video);
        // A broken cover must not prevent the track from playing.
        if (read.has_art || read.has_video && m.art_at == 0) && files::extract_art(&local, &self.media_art(&m.unique_id), &read).await.is_ok() {
            m.art_at = Time::now().unix();
        }
        self.db.save(&mut m).await?;
        self.db.run("DELETE FROM unprocessable_media WHERE storage_id = $1 AND path = $2", &[&storage, &p]).await?;
        if new {
            self.relink_folders(storage, &[(m.id, m.path.clone())]).await?;
        }
        if !m.analyzed {
            self.jobs.analyze(m.id);
        }
        Ok(m)
    }

    // ------------------------------------------------------------ playlists tied to folders

    /// Updates the playlists tied to folders when some files arrive or move.
    pub(crate) async fn relink_folders(&self, storage: i64, tracks: &[Place]) -> Result<()> {
        let sql = "WHERE playlist_id IN (SELECT p.id FROM playlists p JOIN stations s ON s.id = p.station_id WHERE s.media_storage_id = $1) ORDER BY id";
        let folders: Vec<PlaylistFolder> = self.db.all(sql, &[&storage]).await?;
        let belongs = |path: &str, folder: &str| store::under(path, folder) && (!folder.is_empty() || !is_voice(path));
        for part in tracks.chunks(1000) {
            let paths: HashMap<i64, &str> = part.iter().map(|(id, p)| (*id, &**p)).collect();
            let ids: Vec<i64> = part.iter().map(|t| t.0).collect();
            let links: Vec<PlaylistMedia> = self.db.all("WHERE media_id = ANY($1)", &[&ids]).await?;
            // Already there: with the music of all the stations it is almost everything.
            let there: HashSet<(i64, i64)> = links.iter().map(|l| (l.playlist_id, l.media_id)).collect();
            let right = |l: &PlaylistMedia| folders.iter().any(|f| f.playlist_id == l.playlist_id && belongs(paths[&l.media_id], &f.path));
            let wrong: Vec<i64> = links.iter().filter(|l| l.from_folder && !right(l)).map(|l| l.id).collect();
            if !wrong.is_empty() {
                self.db.run("DELETE FROM playlist_media WHERE id = ANY($1)", &[&wrong]).await?;
            }
            for f in &folders {
                let come: Vec<i64> = part.iter().filter(|(id, p)| belongs(p, &f.path) && !there.contains(&(f.playlist_id, *id))).map(|t| t.0).collect();
                self.add_to_playlist(f.playlist_id, &come, true).await?;
            }
        }
        self.leave_out_jingles(&folders).await
    }

    /// Takes out of the "all the music" playlists (tied to the root of the storage) whatever is a jingle in the same station: otherwise it
    /// would also play as a track.
    async fn leave_out_jingles(&self, folders: &[PlaylistFolder]) -> Result<()> {
        let roots: Vec<i64> = folders.iter().filter(|f| f.path.is_empty()).map(|f| f.playlist_id).collect();
        let sql = "DELETE FROM playlist_media pm USING playlists p WHERE p.id = pm.playlist_id AND p.id = ANY($1) AND NOT p.is_jingle AND pm.from_folder AND EXISTS (
			SELECT 1 FROM playlist_media j JOIN playlists jp ON jp.id = j.playlist_id WHERE j.media_id = pm.media_id AND jp.station_id = p.station_id AND jp.is_jingle)";
        if !roots.is_empty() {
            self.db.run(sql, &[&roots]).await?;
        }
        // A track of the listening test stays out of every folder: the station has yet to decide, or has decided. A jingle made from a
        // sentence is never a song.
        let sql = "DELETE FROM playlist_media pm USING playlists p, auditions x WHERE p.id = pm.playlist_id AND pm.from_folder AND x.media_id = pm.media_id AND x.station_id = p.station_id";
        self.db.run(sql, &[]).await?;
        let sql = "DELETE FROM playlist_media pm USING playlists p, playlist_folders f, jingles g WHERE p.id = pm.playlist_id AND NOT p.is_jingle AND pm.from_folder
			AND f.playlist_id = p.id AND f.path = '' AND g.media_id = pm.media_id";
        self.db.run(sql, &[]).await?;
        Ok(())
    }

    /// Does the same for every playlist of a station.
    pub async fn drop_jingles(&self, station: i64) -> Result<()> {
        let sql = "WHERE path = '' AND playlist_id IN (SELECT id FROM playlists WHERE station_id = $1)";
        let l: Vec<PlaylistFolder> = self.db.all(sql, &[&station]).await?;
        self.leave_out_jingles(&l).await
    }

    /// Looks at the folders again for the tracks that left a playlist.
    pub async fn relink(&self, media: &[i64]) -> Result<()> {
        let mut by_storage = HashMap::<i64, Vec<Place>>::new();
        for r in self.db.rows("SELECT id, path, storage_id FROM media WHERE id = ANY($1) ORDER BY id", &[&media]).await? {
            by_storage.entry(r.get(2)).or_default().push((r.get(0), r.get(1)));
        }
        for (id, l) in by_storage {
            self.relink_folders(id, &l).await?;
        }
        Ok(())
    }

    /// Adds some tracks at the end of a playlist, and tells how many were not there yet.
    pub async fn add_to_playlist(&self, playlist: i64, media: &[i64], folder: bool) -> Result<i64> {
        if media.is_empty() {
            return Ok(0);
        }
        let last: i64 = self.db.value("SELECT coalesce(max(position), 0)::bigint FROM playlist_media WHERE playlist_id = $1", &[&playlist]).await?;
        let places: Vec<i64> = (1..=media.len() as i64).map(|i| last + i).collect();
        let shuffle: Vec<i64> = media.iter().map(|_| rand::rng().random_range(0..2_000_000_000)).collect();
        let sql = "INSERT INTO playlist_media (playlist_id, media_id, position, shuffle_pos, pending, from_folder, from_rules)
			SELECT $1, m, p, s, true, $5, false FROM unnest($2::bigint[], $3::bigint[], $4::bigint[]) AS x(m, p, s) ON CONFLICT DO NOTHING";
        Ok(self.db.run(sql, &[&playlist, &media, &places, &shuffle, &folder]).await? as i64)
    }

    /// Ties to a playlist every track that is already in a folder.
    pub async fn sync_folder(&self, storage: i64, playlist: i64, folder: &str) -> Result<i64> {
        let rows = self.db.rows("SELECT id, path FROM media WHERE storage_id = $1 ORDER BY path", &[&storage]).await?;
        let there = |p: &str| store::under(p, folder) && !(folder.is_empty() && is_voice(p));
        let ids: Vec<i64> = rows.iter().filter(|r| there(r.get(1))).map(|r| r.get(0)).collect();
        self.add_to_playlist(playlist, &ids, true).await
    }

    // ------------------------------------------------------------ files

    /// Moves a file that has arrived completely to the storage.
    pub async fn store_upload(&self, storage: i64, to: &str, tmp: &Path) -> Result<Media> {
        let l = self.db.get::<StorageLocation>(storage).await?.ok_or(Error::Missing)?;
        let size = tokio::fs::metadata(tmp).await?.len() as i64;
        if l.quota_bytes > 0 && l.used_bytes + size > l.quota_bytes {
            refuse!("no_space_left_the_storage_has");
        }
        self.fits_in_library(storage, size).await?;
        let d = self.store.get(&l)?;
        // Checked before saving: a file that is not valid is not left in the storage.
        if files::probe(tmp).await.is_err() {
            refuse!("the_file_isnt_valid_audio_or_its_damaged");
        }
        d.put(to, tmp).await?;
        self.db.run("UPDATE storage_locations SET used_bytes = used_bytes + $2 WHERE id = $1", &[&storage, &size]).await?;
        let m = self.import(storage, to).await?;
        self.storage_changed(storage).await;
        Ok(m)
    }

    /// Writes the details changed in the management area back to the file. With the cover, also when it has just been taken away.
    pub async fn save_tags(&self, m: &mut Media, with_art: bool) -> Result<()> {
        if m.has_video {
            return Ok(()); // writing a video again would be slow, and its picture is not a cover
        }
        let d = self.driver(m.storage_id).await?;
        let src = d.local(&m.path).await?;
        let kind = lower(ext(&m.path));
        let mut tags: Vec<(String, String)> =
            [("title", &m.title), ("artist", &m.artist), ("album", &m.album), ("genre", &m.genre), ("date", &m.year), ("composer", &m.composer), ("publisher", &m.label)]
                .into_iter()
                .map(|(k, v)| (k.to_string(), v.clone()))
                .collect();
        // Also a single one, when it looks like there are more. An old list goes away.
        let list = m.artists.len() > 1 || with_guests(split_artists(&m.artist), &m.title).len() != m.artists.len();
        tags.push(("ARTISTS".into(), if list { m.artists.join(";") } else { String::new() }));
        tags.push((if kind == ".mp3" { "TSRC" } else { "ISRC" }.into(), m.isrc.clone()));
        tags.push(("lyrics".into(), m.lyrics.clone()));
        let (tmp, art) = (self.tmp(&kind), self.media_art(&m.unique_id));
        let art = match with_art {
            true if m.art_at > 0 => files::Cover::New(&art),
            true => files::Cover::Gone,
            false => files::Cover::Keep,
        };
        let done = async {
            files::write_tags(&src, &tmp, &tags, art).await?;
            d.put(&m.path, &tmp).await?;
            Result::<store::Info>::Ok(d.stat(&m.path).await?)
        }
        .await;
        let _ = tokio::fs::remove_file(&tmp).await;
        let i = done?;
        (m.mtime, m.size) = (i.mtime, i.size);
        Ok(self.db.update(m, &["mtime", "size"]).await?)
    }

    /// The shape of a track, as JSON.
    pub async fn waveform(&self, m: &Media) -> Result<Vec<u8>> {
        let p = self.waveform_path(&m.unique_id);
        if let Ok(b) = tokio::fs::read(&p).await {
            return Ok(b);
        }
        let points = files::waveform(&self.file_of(m).await?, crate::xray::POINTS, m.length).await?;
        let b = serde_json::to_vec(&points)?;
        let _ = tokio::fs::write(&p, &b).await;
        Ok(b)
    }

    /// Turns a picture that somebody sent into what the name of `to` says: .jpg, .png or .webp.
    pub async fn save_image(&self, picture: &[u8], to: &Path, most: u32) -> Result<()> {
        use files::Picture::*;
        let (tmp, new) = (self.tmp(".img"), self.tmp(".out"));
        let kind = match to.extension().and_then(|e| e.to_str()) {
            Some("png") => Png,
            Some("webp") => WebP,
            _ => Jpeg,
        };
        let done = async {
            tokio::fs::write(&tmp, picture).await?;
            files::clean_picture(&tmp, &new, most, kind).await.map_err(|_| said!("the_image_cant_be_read_use"))?;
            if let Some(dir) = to.parent() {
                tokio::fs::create_dir_all(dir).await?;
            }
            self.discard_local(to).await;
            Result::<()>::Ok(tokio::fs::rename(&new, to).await?)
        }
        .await;
        let _ = tokio::fs::remove_file(&tmp).await;
        let _ = tokio::fs::remove_file(&new).await;
        done
    }

    /// Renames or moves a file or a folder, and updates in one go the details of the tracks and the folders tied to playlists.
    pub async fn move_path(&self, storage: i64, from: &str, to: &str) -> Result<()> {
        let (from, to) = (store::clean(from), store::clean(to));
        if from.is_empty() || to.is_empty() {
            refuse!("invalid_path");
        }
        if from == to {
            return Ok(());
        }
        if store::under(&to, &from) {
            refuse!("you_cant_move_a_folder_into");
        }
        let d = self.driver(storage).await?;
        if !has(&d, &from).await? {
            refuse!("the_file_or_folder_no_longer");
        }
        if has(&d, &to).await? && lower(&from) != lower(&to) {
            refuse!("an_item_called_name_already_exists", "name" = base_name(&to));
        }
        let motion = self.motion.of(storage);
        let mut moves = motion.lock().await;
        *moves += 1;
        d.rename(&from, &to).await?;
        match self.rename_rows(storage, d.is_local(), &from, &to).await {
            Ok(moved) => {
                self.moved_file(storage, &from, &to).await;
                self.relink_folders(storage, &moved).await?;
                self.storage_changed(storage).await;
                Ok(())
            }
            Err(e) => {
                let _ = d.rename(&to, &from).await;
                Err(e)
            }
        }
    }

    async fn rename_rows(&self, storage: i64, dated: bool, from: &str, to: &str) -> Result<Vec<Place>> {
        let n = from.chars().count() as i32 + 1;
        let tx = self.db.begin().await?;
        let sql = "UPDATE media SET path = $1 || substr(path, $2), mtime = CASE WHEN $5 THEN mtime ELSE $6 END WHERE storage_id = $3 AND (path = $4 OR starts_with(path, $4 || '/')) RETURNING id, path";
        let moved = tx.rows(sql, &[&to, &n, &storage, &from, &dated, &UNDATED]).await?.iter().map(|r| (r.get(0), r.get(1))).collect();
        tx.run("DELETE FROM unprocessable_media WHERE storage_id = $1 AND (path = $2 OR starts_with(path, $2 || '/'))", &[&storage, &from]).await?;
        let sql = "UPDATE playlist_folders f SET path = $1 || substr(f.path, $2) FROM playlists p JOIN stations s ON s.id = p.station_id
			WHERE p.id = f.playlist_id AND s.media_storage_id = $3 AND (f.path = $4 OR starts_with(f.path, $4 || '/'))";
        tx.run(sql, &[&to, &n, &storage, &from]).await?;
        tx.commit().await?;
        Ok(moved)
    }

    /// Deletes a file, or a folder with everything in it.
    pub async fn delete_path(&self, storage: i64, p: &str) -> Result<()> {
        let p = store::clean(p);
        if p.is_empty() {
            refuse!("invalid_path");
        }
        self.discard(storage, &self.driver(storage).await?, &p).await?;
        let rows = self.db.rows("SELECT id, size FROM media WHERE storage_id = $1 AND (path = $2 OR starts_with(path, $2 || '/'))", &[&storage, &p]).await?;
        let (ids, freed): (Vec<i64>, i64) = (rows.iter().map(|r| r.get(0)).collect(), rows.iter().map(|r| r.get::<_, i64>(1)).sum());
        self.remove_media(&ids).await?;
        self.db.run("DELETE FROM unprocessable_media WHERE storage_id = $1 AND (path = $2 OR starts_with(path, $2 || '/'))", &[&storage, &p]).await?;
        let sql = "DELETE FROM playlist_folders f USING playlists p, stations s WHERE p.id = f.playlist_id AND s.id = p.station_id AND s.media_storage_id = $1
			AND (f.path = $2 OR starts_with(f.path, $2 || '/'))";
        self.db.run(sql, &[&storage, &p]).await?;
        self.db.run("UPDATE storage_locations SET used_bytes = GREATEST(used_bytes - $2, 0) WHERE id = $1", &[&storage, &freed]).await?;
        self.storage_changed(storage).await;
        Ok(())
    }

    /// Starts the round of a playlist again, with a new shuffle.
    pub async fn reset_playlist(&self, p: &Playlist) {
        use crate::plan::Shelf;
        crate::queue::Shelves(self.arc(), None).again(p, Time::now()).await;
        self.engine(p.station_id).mark_dirty().await;
    }

    // ------------------------------------------------------------ what can wait

    pub(crate) fn start_jobs(&self) {
        let Some((analyze, measure)) = self.jobs.todo.lock().unwrap().take() else { return };
        let analyze = Arc::new(tokio::sync::Mutex::new(analyze));
        for _ in 0..hands(4) {
            let (me, q) = (self.arc(), analyze.clone());
            tokio::spawn(async move {
                loop {
                    let next = q.lock().await.recv().await;
                    let Some(id) = next else { return };
                    me.analyze_media(id).await.noted("a track is not analyzed");
                }
            });
        }
        // One at a time, whatever the number of processors: nobody is in a hurry.
        let (me, mut q) = (self.arc(), measure);
        tokio::spawn(async move {
            while let Some(id) = q.recv().await {
                me.measure_media(id).await.noted("a track is not measured");
            }
        });
    }

    pub(crate) async fn analyze_media(&self, id: i64) -> Result<()> {
        let Some(mut m) = self.db.get::<Media>(id).await?.filter(|m| !m.analyzed) else { return Ok(()) };
        let p = self.file_of(&m).await?;
        // With an X-ray to take, everything in one pass. When the processor has other things to do, it waits for its moment.
        let (wanted, calm) = (self.wants_xray(&m).await?, self.calm());
        let looked = if wanted && calm { self.examine(&mut m, &p, true).await.noted("an X-ray").and_then(|x| x.analysis) } else { None };
        let heard = match looked {
            Some(a) => Ok(a),
            None => files::analyze(&p, m.length).await,
        };
        match heard {
            Ok(r) => {
                (m.loudness, m.true_peak, m.auto_cue_in, m.auto_cue_out) = (Some(r.loudness), Some(r.true_peak), Some(r.cue_in), Some(r.cue_out));
            }
            Err(e) => {
                tracing::warn!(file = m.path, err = %e, "analysis failed");
            }
        }
        m.analyzed = true;
        self.db.update(&mut m, &["analyzed", "loudness", "true_peak", "auto_cue_in", "auto_cue_out"]).await?;
        let needed: i64 = self.db.value(&format!("SELECT count(*) FROM media m WHERE m.id = $1 AND ({NEEDS_TEMPO} OR {NEEDS_ENERGY})"), &[&id]).await?;
        if needed > 0 {
            let _ = self.jobs.measure.try_send(id);
        }
        if wanted && !calm {
            let me = self.arc();
            tokio::spawn(async move { me.take_xrays(m.storage_id).await });
        }
        Ok(())
    }

    /// Finds the tracks that were left behind.
    pub(crate) async fn requeue(&self) -> Result<()> {
        if self.jobs.pending() == 0 {
            for id in self.db.list::<i64>("SELECT id FROM media WHERE NOT analyzed LIMIT 5000", &[]).await? {
                let _ = self.jobs.analyze.try_send(id);
            }
        }
        Ok(())
    }

    pub async fn measure_missing(&self) -> Result<()> {
        if waiting(&self.jobs.measure) == 0 {
            for id in self.db.list::<i64>(&format!("SELECT m.id FROM media m WHERE ({NEEDS_TEMPO}) OR ({NEEDS_ENERGY}) ORDER BY m.id LIMIT 5000"), &[]).await? {
                let _ = self.jobs.measure.try_send(id);
            }
        }
        Ok(())
    }

    async fn measure_media(&self, id: i64) -> Result<()> {
        self.give_way().await;
        let _one = self.jobs.measuring.lock().await;
        let energy = self.db.value::<bool>(&format!("SELECT EXISTS (SELECT 1 FROM media m WHERE m.id = $1 AND {NEEDS_ENERGY})"), &[&id]).await?;
        let Some(mut m) = self.db.get::<Media>(id).await?.filter(|m| !m.measured || energy) else { return Ok(()) };
        let d = self.driver(m.storage_id).await?;
        let p = d.local(&m.path).await?;
        let start = std::time::Instant::now();
        let (from, to) = cues(&m, &BroadcastConfig { auto_cue: true, ..Default::default() });
        let (charge, tempo) = match files::listen(&p, from, to, !m.measured).await {
            Ok((e, t)) => (e, t.unwrap_or_else(|| Err(files::Fail::Other(String::new())))),
            Err(e) => (-1.0, Err(e)),
        };
        if energy {
            self.keep_energy(id, charge).await?;
            self.pace.store(start.elapsed().as_millis() as u64, std::sync::atomic::Ordering::Relaxed);
        }
        if !m.measured {
            (m.measured, m.bpm, m.key, m.beats) = (true, 0.0, String::new(), MediaBeats::default());
            match tempo {
                Ok(t) => {
                    (m.bpm, m.key) = (t.bpm, t.key);
                    m.beats = MediaBeats { r#in: t.r#in, in_period: t.in_period, out: t.out, out_period: t.out_period, out_end: t.out_end, steady: t.steady };
                }
                Err(e) => tracing::info!(file = m.path, why = %e, "no tempo"),
            }
            self.db.update(&mut m, &["measured", "bpm", "music_key", "beats"]).await?;
        }
        if !d.is_local() {
            tokio::time::sleep(start.elapsed() / 2).await; // the connection breathes too
        }
        Ok(())
    }
}

/// Tempo and key are measured only for the tracks of a playlist that uses them, to mix or in its rules.
const NEEDS_TEMPO: &str = r#"NOT m.measured AND m.analyzed AND m.length > 30 AND (
	EXISTS (SELECT 1 FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE pm.media_id = m.id AND p.mix AND p.is_enabled)
	OR EXISTS (SELECT 1 FROM playlists p JOIN stations s ON s.id = p.station_id WHERE s.media_storage_id = m.storage_id AND p.is_enabled AND p.smart @> '{"enabled":true,"rules":[{"field":"bpm"}]}'))"#;

/// Which files are certainly no longer there. false: the storage stopped answering, and the others stay as they are.
async fn lost(d: &Drive, l: impl Iterator<Item = Place>) -> (Vec<i64>, bool) {
    let mut gone = vec![];
    for (id, p) in l {
        match d.stat(&p).await {
            Err(store::Fail::Missing) => gone.push(id),
            Err(store::Fail::Down(_)) => return (gone, false),
            _ => {}
        }
    }
    (gone, true)
}

/// Whether something is there. When the storage does not say, it is an error: see `Driver::has`.
pub async fn has(d: &Drive, p: &str) -> Result<bool> {
    d.has(p).await.map_err(|e| said!("the_storage_cant_be_reached_error", "error" = Error::from(e).pack()))
}

/// A name that nobody has taken: "track.mp3", then "track (2).mp3". Writing where the storage does not say whether there is something could
/// take away a file that nobody meant to touch.
pub async fn free_name(d: &Drive, p: &str) -> Result<String> {
    let e = ext(p);
    let (base, mut now) = (p.strip_suffix(e).unwrap_or(p), p.to_string());
    for i in 2.. {
        if !has(d, &now).await? {
            break;
        }
        now = format!("{base} ({i}){e}");
    }
    Ok(now)
}
