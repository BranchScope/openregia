//! The same recording, in the library more than once: with another name, in another format, louder. Whoever asks for it has every track
//! listened to, once, in the background. From then on a track is compared with the others when it arrives.

use crate::keep::{Keep, take_places};
use crate::queue::cues;
use crate::{App, Noted, Result, base_name, lower, refuse, said, song_id};
use base::note;
use data::{BroadcastConfig, Media, MediaPair, MediaSound, Time};
use files::twin::{self, Match, Sound};
use regex::Regex;
use serde::Serialize;
use std::cmp::Ordering;
use std::collections::{BTreeMap, BTreeSet, HashMap, HashSet};
use std::io::ErrorKind;
use std::path::PathBuf;
use std::sync::{LazyLock, Mutex};
use std::time::Instant;
use store::Fail;

/// The tracks there are now.
pub const ONCE: &str = "once";
/// And those that will arrive.
pub const ALWAYS: &str = "always";

pub(crate) const HUNTABLE: &str = "storage_id = $1 AND length > 0 AND path NOT LIKE 'Voice clips/%' AND path NOT LIKE 'Voci/%'";

/// How the search is going.
#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct Hunt {
    pub mode: String,
    pub done: i64,
    pub total: i64,
    /// Seconds. 0: nobody knows yet.
    pub left: f64,
}

/// The searches that are going on, by storage: when they began to listen, and how many tracks were done already. And who is merging copies.
#[derive(Default)]
pub(crate) struct Hunts {
    now: Mutex<HashMap<i64, Option<(Instant, i64)>>>,
    merging: tokio::sync::Mutex<()>,
}

/// A track, as far as its sound goes.
struct Heard {
    id: i64,
    print: PathBuf,
    sound: Sound,
    marks: Vec<u32>,
    compared: bool,
}

/// What `media` says about a sound, and the fingerprint.
fn sound_of(length: f64, cue: (Option<f64>, Option<f64>), print: Vec<u32>) -> Sound {
    let m = Media { length, auto_cue_in: cue.0, auto_cue_out: cue.1, ..Default::default() };
    let (from, to) = cues(&m, &BroadcastConfig { auto_cue: true, ..Default::default() });
    Sound { print, from, to, long: length }
}

impl App {
    pub(crate) fn print_path(&self, unique: &str) -> PathBuf {
        self.path("prints").join(format!("{unique}.fp"))
    }

    pub async fn hunt_of(&self, storage: i64) -> Result<Hunt> {
        let many = async |more: &str| self.db.value::<i64>(&format!("SELECT count(*) FROM media WHERE {HUNTABLE}{more}"), &[&storage]).await;
        let mode = self.doubles_of(storage).await?;
        let mut h = Hunt { mode, total: many("").await?, done: many(" AND id IN (SELECT media_id FROM media_sounds)").await?, left: 0.0 };
        if let Some(Some((since, done))) = self.hunts.now.lock().unwrap().get(&storage)
            && h.done > *done
        {
            h.left = since.elapsed().as_secs_f64() / (h.done - done) as f64 * (h.total - h.done) as f64;
        }
        Ok(h)
    }

    async fn doubles_of(&self, storage: i64) -> Result<String> {
        Ok(self.db.value("SELECT doubles FROM storage_locations WHERE id = $1", &[&storage]).await?)
    }

    /// Turns the search on or off. It returns at once.
    pub async fn look_for_doubles(&self, storage: i64, mode: &str) -> Result<()> {
        self.db.run("UPDATE storage_locations SET doubles = $2 WHERE id = $1", &[&storage, &mode]).await?;
        if !mode.is_empty() {
            let me = self.arc();
            tokio::spawn(async move { me.find_doubles(storage).await });
        }
        Ok(())
    }

    /// Goes on where the searches were left, and takes care of the tracks that have arrived since.
    pub(crate) async fn resume_doubles(&self) -> Result<()> {
        for id in self.db.list::<i64>("SELECT id FROM storage_locations WHERE doubles <> '' ORDER BY id", &[]).await? {
            self.find_doubles(id).await;
        }
        Ok(())
    }

    async fn find_doubles(&self, storage: i64) {
        {
            let mut now = self.hunts.now.lock().unwrap();
            if now.contains_key(&storage) {
                return;
            }
            now.insert(storage, None);
        }
        let r = self.hunt(storage).await;
        self.hunts.now.lock().unwrap().remove(&storage);
        r.noted("the search for doubles");
    }

    async fn hunt(&self, storage: i64) -> Result<()> {
        let mut last = 0i64;
        let sql = format!("WHERE {HUNTABLE} AND id > $2 AND analyzed AND NOT EXISTS (SELECT 1 FROM media_sounds s WHERE s.media_id = media.id) ORDER BY id LIMIT 500");
        let mode = loop {
            let mode = self.doubles_of(storage).await?;
            if mode.is_empty() {
                return Ok(());
            }
            let ms = self.db.all::<Media>(&sql, &[&storage, &last]).await?;
            if !ms.is_empty() {
                let done = self.hunt_of(storage).await?.done;
                self.hunts.now.lock().unwrap().entry(storage).or_default().get_or_insert((Instant::now(), done));
            }
            for (i, m) in ms.iter().enumerate() {
                last = m.id;
                if i % 10 == 9 && self.doubles_of(storage).await?.is_empty() {
                    return Ok(());
                }
                self.study(m).await?; // when the storage does not answer, it is for another time
            }
            self.pair_up(storage).await?;
            if ms.is_empty() {
                break mode;
            }
        };
        if mode != ONCE {
            return Ok(());
        }
        // Some may wait for their volume to be measured: it tells where the sound begins.
        let waiting: i64 = self.db.value(&format!("SELECT count(*) FROM media WHERE {HUNTABLE} AND NOT analyzed"), &[&storage]).await?;
        if waiting == 0 {
            self.db.run("UPDATE storage_locations SET doubles = '' WHERE id = $1 AND doubles = $2", &[&storage, &ONCE]).await?;
        }
        Ok(())
    }

    /// Writes down what a track sounds like. One that cannot be read is not tried again until it changes.
    async fn study(&self, m: &Media) -> Result<()> {
        let _one = self.jobs.measuring.lock().await; // at a time, in the whole server, together with the tempo
        let d = self.driver(m.storage_id).await?;
        let start = Instant::now();
        let p = match d.local(&m.path).await {
            Ok(p) => p,
            Err(_) if matches!(d.stat(&m.path).await, Err(Fail::Missing)) => return Ok(()), // the next scan of the library finds out
            Err(e) => return Err(e.into()),
        };
        if self.wants_xray(m).await? && self.calm() {
            self.examine(&mut m.clone(), &p, false).await?; // everything in one pass
        } else {
            match twin::print(&p).await {
                Err(e) => {
                    tracing::info!(file = m.path, why = %e, "no fingerprint");
                    self.db.put(&mut MediaSound { media_id: m.id, compared: true, ..Default::default() }).await?;
                }
                Ok(raw) => {
                    let f = files::format_of(&p).await.ok();
                    self.keep_sound(m, &raw, f.as_ref(), twin::top(&p, m.length).await.unwrap_or(0.0)).await?;
                }
            }
        }
        if !d.is_local() {
            tokio::time::sleep(start.elapsed() / 2).await;
        }
        Ok(())
    }

    /// Writes down what a track sounds like.
    pub(crate) async fn keep_sound(&self, m: &Media, raw: &[u8], f: Option<&files::Format>, top: f64) -> Result<()> {
        let mut s = MediaSound { media_id: m.id, compared: true, top, ..Default::default() };
        if let Some(f) = f {
            (s.codec, s.kbps, s.rate, s.channels, s.bits, s.lossless) = (f.codec.clone(), f.kbps, f.rate, f.channels, f.bits, f.lossless);
        }
        let marks = sound_of(m.length, (m.auto_cue_in, m.auto_cue_out), twin::unpack(raw)).marks();
        if let Some(k) = marks.filter(|_| m.length < twin::LISTENED) {
            (s.marks, s.compared) = (twin::pack(&k), false);
            tokio::fs::write(self.print_path(&m.unique_id), raw).await?;
        }
        Ok(self.db.put(&mut s).await?)
    }

    /// Takes the fingerprint of a track from the disk.
    async fn read_sound(&self, m: &Media) -> Option<Sound> {
        match tokio::fs::read(self.print_path(&m.unique_id)).await {
            Ok(b) => Some(sound_of(m.length, (m.auto_cue_in, m.auto_cue_out), twin::unpack(&b))),
            Err(e) => {
                if e.kind() == ErrorKind::NotFound {
                    self.listen_again(&[m.id]).await;
                }
                None
            }
        }
    }

    /// The data came from a backup, which leaves the fingerprints out: they are made again.
    async fn listen_again(&self, ids: &[i64]) {
        self.db.run("DELETE FROM media_sounds WHERE media_id = ANY($1)", &[&ids]).await.noted("a sound to listen to again");
    }

    /// For a file that is no longer the one that was listened to. What people said about it stays.
    pub(crate) async fn forget_sound(&self, m: &Media) -> Result<()> {
        let _ = tokio::fs::remove_file(self.print_path(&m.unique_id)).await;
        for table in ["media_xrays", "media_energies", "media_singings"] {
            self.db.run(&format!("DELETE FROM {table} WHERE media_id = $1"), &[&m.id]).await?;
        }
        if self.db.run("DELETE FROM media_sounds WHERE media_id = $1", &[&m.id]).await? > 0 {
            self.db.run("DELETE FROM media_pairs WHERE (a_id = $1 OR b_id = $1) AND NOT apart", &[&m.id]).await?;
        }
        Ok(())
    }

    /// Compares the tracks that were just listened to with all the others.
    async fn pair_up(&self, storage: i64) -> Result<()> {
        let fresh = "SELECT count(*) FROM media_sounds s JOIN media m ON m.id = s.media_id WHERE m.storage_id = $1 AND NOT s.compared";
        if self.db.value::<i64>(fresh, &[&storage]).await? == 0 {
            return Ok(());
        }
        let sql = "SELECT m.id, m.unique_id, m.length::float8, m.auto_cue_in::float8, m.auto_cue_out::float8, s.marks, s.compared
            FROM media_sounds s JOIN media m ON m.id = s.media_id WHERE m.storage_id = $1 AND length(s.marks) > 0 ORDER BY m.id";
        let rows = self.db.rows(sql, &[&storage]).await?;
        let all: Vec<Heard> = rows
            .iter()
            .map(|r| Heard {
                id: r.get(0),
                print: self.print_path(r.get(1)),
                sound: sound_of(r.get(2), (r.get(3), r.get(4)), vec![]),
                marks: twin::unpack(r.get(5)),
                compared: r.get(6),
            })
            .collect();
        drop(rows);
        let done: Vec<i64> = all.iter().filter(|h| !h.compared).map(|h| h.id).collect();
        let (found, lost) = tokio::task::spawn_blocking(move || compare_all(all)).await.map_err(crate::other)?;
        self.listen_again(&lost).await;
        let col = |f: fn(&MediaPair) -> f64| found.iter().map(f).collect::<Vec<f64>>();
        if !found.is_empty() {
            let sql = "INSERT INTO media_pairs (a_id, b_id, same, apart, lacks, more, odd)
                SELECT a, b, s, false, l, m, o FROM unnest($1::bigint[], $2::bigint[], $3::boolean[], $4::float8[], $5::float8[], $6::float8[]) AS x(a, b, s, l, m, o)
                WHERE EXISTS (SELECT 1 FROM media WHERE id = a) AND EXISTS (SELECT 1 FROM media WHERE id = b)
                ON CONFLICT (a_id, b_id) DO UPDATE SET same = excluded.same, lacks = excluded.lacks, more = excluded.more, odd = excluded.odd";
            let (a, b): (Vec<i64>, Vec<i64>) = found.iter().map(|p| (p.a_id, p.b_id)).unzip();
            let same: Vec<bool> = found.iter().map(|p| p.same).collect();
            self.db.run(sql, &[&a, &b, &same, &col(|p| p.lacks), &col(|p| p.more), &col(|p| p.odd)]).await?;
        }
        self.db.run("UPDATE media_sounds SET compared = true WHERE media_id = ANY($1)", &[&done]).await?;
        if !found.is_empty() {
            for s in self.storage_stations(storage).await {
                self.bus.tell(s, "media", &(), false);
            }
        }
        Ok(())
    }
}

/// The pairs that have something in common, and who has lost its fingerprint.
fn compare_all(mut all: Vec<Heard>) -> (Vec<MediaPair>, Vec<i64>) {
    let marks: Vec<Vec<u32>> = all.iter_mut().map(|h| std::mem::take(&mut h.marks)).collect();
    let (mut found, mut lost, mut left) = (vec![], vec![], None::<(usize, Option<Sound>)>);
    let mut read = |h: &Heard| match std::fs::read(&h.print) {
        Ok(b) => Some(Sound { print: twin::unpack(&b), ..h.sound }),
        Err(e) => {
            if e.kind() == ErrorKind::NotFound {
                lost.push(h.id);
            }
            None
        }
    };
    twin::pairs(
        &marks,
        |i| !all[i].compared,
        |i, j| {
            if left.as_ref().is_none_or(|l| l.0 != i) {
                left = Some((i, read(&all[i])));
            }
            let Some((_, Some(x))) = &left else { return };
            let Some(y) = read(&all[j]) else { return };
            let (a, b) = (all[i].id, all[j].id);
            let (m, a_id, b_id) = if a < b { (twin::compare(x, &y), a, b) } else { (twin::compare(&y, x), b, a) };
            if m.same || m.alike {
                found.push(MediaPair { a_id, b_id, same: m.same, lacks: m.lacks, more: m.more, odd: m.odd, apart: false });
            }
        },
    );
    (found, lost)
}

// ---------------------------------------------------------------- the groups

/// One of the files of the same recording.
#[derive(Clone, Debug, Default, Serialize)]
pub struct Copy {
    #[serde(flatten)]
    pub media: Media,
    pub codec: String,
    pub kbps: i64,
    pub rate: i64,
    pub channels: i64,
    pub bits: i64,
    pub lossless: bool,
    pub top: f64,
    /// kbit/s it was once saved at, when it pretends to be better than that.
    pub was: i64,
    /// Seconds of music that another copy has.
    pub lacks: f64,
    /// Where it begins to differ from the first one of the group.
    pub odd: f64,
    /// If this one is kept: whose title and artist are used.
    pub names: i64,
    /// live, remix…: what the name says about the version.
    pub words: Vec<String>,
    pub plays: i64,
    /// How good it is.
    #[serde(skip)]
    sound: f64,
}

/// The files of a recording, the best one first.
#[derive(Clone, Debug, Default, Serialize)]
pub struct Group {
    pub copies: Vec<Copy>,
    /// The names talk about different versions.
    pub doubt: bool,
    /// Bytes that the others take.
    pub spare: i64,
}

/// What a page of groups shows.
#[derive(Clone, Debug, Default)]
pub struct Groups {
    pub groups: Vec<Group>,
    pub total: usize,
    pub spare: i64,
}

/// What a name says when two recordings that sound alike are not the same thing. Each in the languages of whoever names files.
pub(crate) static VERSIONS: LazyLock<Regex> = LazyLock::new(|| {
    Regex::new(
        r"(?i)\b(live|dal vivo|remix|rmx|edit|extended|acoustic|acustic[ao]|unplugged|instrumental|strumentale|karaoke|clean|explicit|remaster(?:ed|izzato)?|demo|cover|bootleg|mashup|dub|reprise)\b",
    )
    .unwrap()
});

pub(crate) fn words_of(m: &Media) -> Vec<String> {
    let all = format!("{} {}", m.title, base_name(&m.path).replace(['_', '-'], " "));
    VERSIONS.find_iter(&all).map(|w| lower(w.as_str())).collect::<BTreeSet<_>>().into_iter().collect()
}

/// Tells whether somebody wrote who sings what: a title alone is usually the name of the file.
pub(crate) fn credited(m: &Media) -> bool {
    !m.artist.is_empty() && !m.title.is_empty()
}

/// Gives each copy its mark and puts the best one first: the whole song, then the sound, then what is written about it.
fn judge(l: &mut [Copy]) {
    let top = l.iter().map(|c| c.top).fold(0.0, f64::max);
    for c in l.iter_mut() {
        let worth = match &*c.codec {
            "aac" | "vorbis" => 1.3,
            "opus" => 1.6,
            _ => 1.0,
        };
        c.sound = c.kbps as f64 * worth * 2.0 / c.channels.clamp(1, 2) as f64;
        if c.lossless {
            c.sound = 1000.0 + c.bits.min(24) as f64 + c.rate.min(96000) as f64 / 4000.0;
        }
        // Another copy has the high notes that this one lost.
        if c.top > 0.0 && top - c.top >= 1.0 {
            for (khz, kbps) in [(16.3, 96), (17.9, 128), (19.8, 192)] {
                if c.top < khz && c.sound > kbps as f64 * 1.35 {
                    (c.sound, c.was) = (kbps as f64, kbps);
                }
            }
        }
    }
    let details = |c: &Copy| {
        let m = &c.media;
        [&m.artist, &m.album, &m.genre, &m.year, &m.label, &m.composer, &m.isrc].iter().filter(|s| !s.is_empty()).count() + usize::from(m.art_at > 0)
    };
    let order = |x: &Copy, y: &Copy| {
        if (x.lacks - y.lacks).abs() > 2.0 {
            return x.lacks.total_cmp(&y.lacks);
        }
        let more = |a: &Copy, b: &Copy| a.sound.total_cmp(&b.sound).then(a.channels.cmp(&b.channels)).then(details(a).cmp(&details(b))).then(a.plays.cmp(&b.plays));
        more(y, x).then(x.media.id.cmp(&y.media.id))
    };
    // One by one: two seconds more or less are the same, so there may be no order that is good for all, and `sort` does not stand that.
    for i in 1..l.len() {
        let mut j = i;
        while j > 0 && order(&l[j], &l[j - 1]) == Ordering::Less {
            l.swap(j, j - 1);
            j -= 1;
        }
    }
    let first = l.iter().find(|c| credited(&c.media)).map(|c| c.media.id);
    for c in l.iter_mut() {
        c.names = first.filter(|_| !credited(&c.media)).unwrap_or(c.media.id);
    }
}

/// Makes groups out of pairs: if a is b and b is c, they are three copies. Two that somebody set apart never end up together, even when a
/// third one is like both.
fn connected(same: &[MediaPair], apart: &[MediaPair]) -> Vec<Vec<i64>> {
    let (mut of, mut all) = (HashMap::<i64, i64>::new(), BTreeMap::<i64, Vec<i64>>::new());
    let no: HashSet<(i64, i64)> = apart.iter().flat_map(|p| [(p.a_id, p.b_id), (p.b_id, p.a_id)]).collect();
    for p in same {
        for x in [p.a_id, p.b_id] {
            of.entry(x).or_insert_with(|| {
                all.insert(x, vec![x]);
                x
            });
        }
        let (x, y) = (of[&p.a_id], of[&p.b_id]);
        if x == y || all[&x].iter().any(|i| all[&y].iter().any(|j| no.contains(&(*i, *j)))) {
            continue;
        }
        let more = all.remove(&y).unwrap_or_default();
        more.iter().for_each(|j| _ = of.insert(*j, x));
        all.entry(x).or_default().extend(more);
    }
    all.into_values().filter(|l| l.len() > 1).collect()
}

impl App {
    async fn copies(&self, ids: &[i64]) -> Result<HashMap<i64, Copy>> {
        let sounds = self.db.all::<MediaSound>("WHERE media_id = ANY($1)", &[&ids]).await?;
        let mut sounds: HashMap<i64, MediaSound> = sounds.into_iter().map(|s| (s.media_id, s)).collect();
        let make = |media: Media| {
            let s = sounds.remove(&media.id).unwrap_or_default();
            let (codec, kbps, rate, channels) = (s.codec, s.kbps, s.rate, s.channels);
            (media.id, Copy { codec, kbps, rate, channels, bits: s.bits, lossless: s.lossless, top: s.top, media, ..Default::default() })
        };
        Ok(self.db.all::<Media>("WHERE id = ANY($1)", &[&ids]).await?.into_iter().map(make).collect())
    }

    async fn pairs_of(&self, storage: i64, which: &str) -> Result<Vec<MediaPair>> {
        let sql = format!("WHERE {which} AND a_id IN (SELECT id FROM media WHERE storage_id = $1) ORDER BY a_id, b_id");
        Ok(self.db.all(&sql, &[&storage]).await?)
    }

    /// Puts together the files of each recording. `kind` is same, or similar: two by two, versions of a song; or apart, those that somebody
    /// said are not the same.
    pub async fn double_groups(&self, storage: i64, kind: &str, offset: usize, limit: usize) -> Result<Groups> {
        let two = match kind {
            "similar" => Some("NOT same AND NOT apart"),
            "apart" => Some("apart"),
            _ => None,
        };
        let ps = self.pairs_of(storage, two.unwrap_or("same AND NOT apart")).await?;
        let mut sets = match two {
            Some(_) => ps.iter().map(|p| vec![p.a_id, p.b_id]).collect(),
            None => connected(&ps, &self.pairs_of(storage, "apart").await?),
        };
        let mut out = Groups { total: sets.len(), ..Default::default() };
        if two.is_some() {
            sets = sets.into_iter().skip(offset).take(limit).collect(); // only what the page shows
        }
        let known = self.copies(&sets.concat()).await?;
        let (mut lacks, mut odd) = (HashMap::<i64, f64>::new(), HashMap::new());
        for p in &ps {
            for (id, n) in [(p.a_id, p.lacks), (p.b_id, p.more)] {
                let l = lacks.entry(id).or_default();
                *l = l.max(n);
            }
            odd.insert((p.a_id, p.b_id), p.odd);
        }
        for ids in &sets {
            let mut g = Group::default();
            for c in ids.iter().filter_map(|id| known.get(id)) {
                let mut c = Copy { lacks: lacks.get(&c.media.id).copied().unwrap_or(0.0), words: words_of(&c.media), ..c.clone() };
                c.media.lyrics.clear();
                g.copies.push(c);
            }
            if g.copies.len() < 2 {
                continue;
            }
            judge(&mut g.copies);
            let first = g.copies[0].words.clone();
            g.doubt = g.copies.iter().any(|c| c.words != first);
            g.spare = g.copies[1..].iter().map(|c| c.media.size).sum();
            if two.is_some() {
                let at = odd.get(&(ids[0], ids[1])).copied().unwrap_or(0.0);
                g.copies.iter_mut().for_each(|c| c.odd = at);
            }
            out.spare += g.spare;
            out.groups.push(g);
        }
        if two.is_none() {
            out.total = out.groups.len();
            out.groups.sort_by_key(|g| std::cmp::Reverse(g.spare)); // where there is more to gain
            out.groups = out.groups.into_iter().skip(offset).take(limit).collect();
        }
        Ok(out)
    }

    /// Remembers that some tracks are not the same recording as another, or that they are after all.
    pub async fn set_apart(&self, storage: i64, one: i64, others: &[i64], apart: bool) -> Result<()> {
        let all: Vec<i64> = others.iter().copied().chain([one]).collect();
        let there: i64 = self.db.value("SELECT count(*) FROM media WHERE storage_id = $1 AND id = ANY($2)", &[&storage, &all]).await?;
        if there as usize != all.len() {
            refuse!("these_tracks_changed_reload");
        }
        // New only when a third one put them together.
        let sql =
            "INSERT INTO media_pairs (a_id, b_id, same, apart, lacks, more, odd) SELECT least($1, x), greatest($1, x), true, $3, 0, 0, 0 FROM unnest($2::bigint[]) AS x
            ON CONFLICT (a_id, b_id) DO UPDATE SET apart = excluded.apart";
        self.db.run(sql, &[&one, &others, &apart]).await?;
        Ok(())
    }

    /// Keeps a track instead of some others that are the same recording. What could not be deleted is in the second answer: it is still in
    /// the library, without a place in the playlists.
    pub async fn keep_copy(&self, storage: i64, keep: i64, drop: &[i64]) -> Result<(Media, Vec<String>)> {
        let _one = self.hunts.merging.lock().await;
        let changed = || said!("these_tracks_changed_reload");
        let drop: BTreeSet<i64> = drop.iter().copied().collect();
        if drop.is_empty() || drop.contains(&keep) {
            return Err(changed());
        }
        let all: Vec<i64> = [keep].into_iter().chain(drop).collect();
        let groups = connected(&self.pairs_of(storage, "same AND NOT apart").await?, &self.pairs_of(storage, "apart").await?);
        // Somebody else was here, or a file is no longer the one they listened to.
        if !groups.iter().any(|g| all.iter().all(|id| g.contains(id))) {
            return Err(changed());
        }
        let mut ms: Vec<Copy> = self.copies(&all).await?.into_values().filter(|c| c.media.storage_id == storage).collect();
        if ms.len() != all.len() {
            return Err(changed());
        }
        ms.sort_by_key(|c| c.media.id);
        judge(&mut ms); // the best one is the first to give what is missing
        let at = ms.iter().position(|c| c.media.id == keep).ok_or_else(changed)?;
        let mut m = ms.remove(at).media;
        let others: Vec<Media> = ms.into_iter().map(|c| c.media).collect();
        let failed = self.in_place_of(storage, &mut m, &others).await?;
        Ok((m, failed))
    }

    /// Puts another file in the place of a track, which keeps the details that were written for it.
    pub async fn replace(&self, storage: i64, old: i64, with: i64) -> Result<(Media, Vec<String>)> {
        let _one = self.hunts.merging.lock().await;
        if old == with {
            refuse!("it_is_the_same_file");
        }
        let of = async |id: i64| {
            let m = self.db.one::<Media>("WHERE storage_id = $1 AND id = $2", &[&storage, &id]).await?;
            m.ok_or_else(|| said!("these_tracks_changed_reload"))
        };
        let (o, mut m) = (of(old).await?, of(with).await?);
        if credited(&o) {
            (m.title, m.artist, m.artists) = (o.title.clone(), o.artist.clone(), o.artists.clone());
        }
        for (mine, his) in [
            (&mut m.album, &o.album),
            (&mut m.genre, &o.genre),
            (&mut m.year, &o.year),
            (&mut m.label, &o.label),
            (&mut m.composer, &o.composer),
            (&mut m.isrc, &o.isrc),
            (&mut m.lyrics, &o.lyrics),
        ] {
            if !his.is_empty() {
                mine.clone_from(his);
            }
        }
        if o.art_at > 0 {
            m.art_at = 0; // it takes that one
        }
        if [o.cue_in, o.cue_out, o.start_next].iter().any(Option::is_some) {
            // They move with the music: both have to be known.
            for x in [&o, &m] {
                if !tokio::fs::try_exists(self.print_path(&x.unique_id)).await.unwrap_or(false) {
                    self.study(x).await?;
                }
            }
        }
        let failed = self.in_place_of(storage, &mut m, &[o]).await?;
        Ok((m, failed))
    }

    /// Gives a track the places and the missing details of some others, whose files then go away. Those that could not are in the answer.
    async fn in_place_of(&self, storage: i64, m: &mut Media, others: &[Media]) -> Result<Vec<String>> {
        self.inherit(m, others).await;
        let stations = self.storage_stations(storage).await;
        take_places(&self.db, Keep { stations: &stations, kept: m, others }).await?;
        let mut failed = vec![];
        for o in others {
            if let Err(e) = self.delete_path(storage, &o.path).await {
                tracing::warn!(file = o.path, err = %e, "a double was not deleted");
                failed.push(note("file_error", &[("file", &base_name(&o.path)), ("error", &e.pack())]));
            }
        }
        for s in stations {
            self.engine(s).songs_changed();
        }
        Ok(failed)
    }

    /// Gives a track what the other copies know and it does not.
    async fn inherit(&self, m: &mut Media, others: &[Media]) {
        for o in others {
            if !credited(m) && credited(o) {
                (m.title, m.artist, m.artists) = (o.title.clone(), o.artist.clone(), o.artists.clone());
            }
            for (mine, other) in [
                (&mut m.album, &o.album),
                (&mut m.genre, &o.genre),
                (&mut m.year, &o.year),
                (&mut m.label, &o.label),
                (&mut m.composer, &o.composer),
                (&mut m.isrc, &o.isrc),
                (&mut m.lyrics, &o.lyrics),
            ] {
                if mine.is_empty() {
                    mine.clone_from(other);
                }
            }
            for (k, v) in o.custom.iter().filter(|(_, v)| !v.is_empty()) {
                let mine = m.custom.entry(k.clone()).or_default();
                if mine.is_empty() {
                    mine.clone_from(v);
                }
            }
            if m.art_at == 0 && o.art_at > 0 && tokio::fs::copy(self.media_art(&o.unique_id), self.media_art(&m.unique_id)).await.is_ok() {
                m.art_at = Time::now().unix();
            }
            m.uploaded_at = m.uploaded_at.min(o.uploaded_at); // it is not new music
            if let (None, Some(a), Some(mine), Some(other)) = (m.amplify, o.amplify, m.loudness, o.loudness) {
                m.amplify = Some(((a + other - mine) * 10.0).round() / 10.0); // as loud on air as the other one was
            }
            if [m.cue_in, m.cue_out, m.start_next, m.fade_in, m.fade_out, m.vocals].iter().all(|x| x.is_none()) {
                self.move_cues(m, o).await;
            }
        }
        m.song_id = song_id(&m.artist, &m.title);
    }

    /// Puts the points that somebody chose on a copy at the same place of the music in another one.
    async fn move_cues(&self, m: &mut Media, o: &Media) {
        (m.fade_in, m.fade_out) = (o.fade_in, o.fade_out);
        m.vocals = o.vocals.filter(|v| *v < 0.0); // nobody sings in the other copy either
        let sung = o.vocals.filter(|v| *v >= 0.0);
        if [o.cue_in, o.cue_out, o.start_next, sung].iter().all(|x| x.is_none()) {
            return;
        }
        let (Some(x), Some(y)) = (self.read_sound(o).await, self.read_sound(m).await) else { return };
        let Ok(Match { shift, .. }) = tokio::task::spawn_blocking(move || Some(twin::compare(&x, &y)).filter(|c| c.same || c.alike).unwrap_or(NOWHERE)).await else {
            return;
        };
        let moved = |at: Option<f64>| at.map(|v| ((v + shift) * 100.0).round() / 100.0).filter(|v| *v > 0.0 && *v < m.length);
        (m.cue_in, m.cue_out, m.start_next) = (moved(o.cue_in), moved(o.cue_out), moved(o.start_next));
        m.vocals = m.vocals.or(moved(sung));
    }
}

/// So far that no point falls inside.
const NOWHERE: Match = Match { same: false, alike: false, shift: f64::NEG_INFINITY, far: 0.0, lacks: 0.0, more: 0.0, odd: 0.0 };

#[cfg(test)]
mod tests {
    use super::*;

    fn copy(id: i64, codec: &str, kbps: i64, top: f64, lacks: f64) -> Copy {
        let media = Media { id, title: "x".into(), ..Default::default() };
        Copy { media, codec: codec.into(), kbps, channels: 2, rate: 44100, bits: 16, lossless: codec == "flac", top, lacks, ..Default::default() }
    }

    #[test]
    fn the_best_one_comes_first() {
        for (name, mut l, want) in [
            ("without loss first", vec![copy(1, "mp3", 320, 20.5, 0.0), copy(2, "flac", 900, 22.0, 0.0), copy(3, "mp3", 128, 17.0, 0.0)], vec![2, 1, 3]),
            ("made from a worse one", vec![copy(1, "flac", 900, 17.0, 0.0), copy(2, "mp3", 320, 17.0, 0.0), copy(3, "mp3", 192, 19.1, 0.0)], vec![3, 1, 2]),
            ("an old recording has no high notes anywhere", vec![copy(1, "mp3", 192, 12.0, 0.0), copy(2, "flac", 600, 12.0, 0.0)], vec![2, 1]),
            ("the whole song comes before the sound", vec![copy(1, "flac", 900, 22.0, 6.0), copy(2, "mp3", 192, 19.0, 0.0)], vec![2, 1]),
            ("an encoder that does more with less", vec![copy(1, "mp3", 128, 17.0, 0.0), copy(2, "opus", 96, 17.5, 0.0)], vec![2, 1]),
        ] {
            judge(&mut l);
            assert_eq!(l.iter().map(|c| c.media.id).collect::<Vec<_>>(), want, "{name}");
        }
        let mut l = vec![copy(1, "flac", 900, 17.0, 0.0), copy(2, "mp3", 192, 19.1, 0.0)];
        l[0].media.artist = "y".into();
        judge(&mut l);
        assert!(l[0].names == 1 && l[1].names == 1 && l[1].was == 128 && l[0].was == 0, "names and origin: {l:?}");
    }

    #[test]
    fn groups_out_of_pairs() {
        let p = |a_id, b_id| MediaPair { a_id, b_id, ..Default::default() };
        assert_eq!(connected(&[p(1, 2), p(5, 6), p(2, 3)], &[]), [vec![1, 2, 3], vec![5, 6]]);
        // 1 and 3 were set apart: 2 is like both, and goes with the first.
        assert_eq!(connected(&[p(1, 2), p(2, 3)], &[p(1, 3)]), [vec![1, 2]]);
    }

    #[test]
    fn what_a_name_says() {
        let of = |title: &str, path: &str| words_of(&Media { title: title.into(), path: path.into(), ..Default::default() });
        for (name, want) in
            [("Song (Live)", vec!["live"]), ("Alive", vec![]), ("Song - Radio Edit", vec!["edit"]), ("Canzone (dal vivo)", vec!["dal vivo"]), ("Delivery", vec![])]
        {
            assert_eq!(of(name, "a/01_x.mp3"), want, "{name}");
        }
        assert_eq!(of("Song", "a/song_live-2.mp3"), ["live"]);
    }
}
