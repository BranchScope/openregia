//! What the planner needs to know about the age and the energy of the music, and what people see and choose about them.

use crate::energy::{CHOOSABLE, Listened, Mood, check_energy};
use crate::plan::{Aged, Aging, Planner, group_at, weeks};
use crate::queue::{TRACK, aged_track};
use crate::{Engine, Noted, Result, clip, one_line, refuse};
use data::{Media, Rotation, RotationDate, RotationGroup, Time};
use serde::Serialize;
use std::collections::{HashMap, HashSet};
use std::sync::LazyLock;

/// The day a track counts from: the one somebody gave it, or the day it came into the library. A song of some years ago is a classic from the
/// start, and so is what was there before the day the station chose. Its value is the year 1970.
pub(crate) const ARRIVED: &str = "coalesce(rd.since, CASE WHEN m.uploaded_at < $FROM OR (m.year ~ '^(19|20)[0-9][0-9]' AND left(m.year, 4)::int < extract(year FROM m.uploaded_at) - 1) THEN to_timestamp(0) ELSE m.uploaded_at END)";

/// What the age and the energy of a track need. Nobody asks for it where both are off.
#[derive(Clone, Copy, Debug)]
pub struct Tuned {
    pub station: i64,
    pub from: Option<Time>,
}

/// The day a track counts from, when the day the station chose is this argument of the query.
pub(crate) fn arrived(from: &str) -> String {
    ARRIVED.replace("$FROM", from)
}

/// Two more columns, and the tables they come from.
pub(crate) fn tuned(station: &str, from: &str) -> (String, String) {
    (
        format!(", {}, coalesce(me.energy, -1)::float8", arrived(from)),
        format!("LEFT JOIN rotation_dates rd ON rd.media_id = m.id AND rd.station_id = {station} LEFT JOIN media_energies me ON me.media_id = m.id"),
    )
}

/// The ready ones, from the quietest.
pub static STYLES: LazyLock<Vec<Rotation>> = LazyLock::new(|| {
    let of = |style: &str, groups: &[(i64, i64)]| Rotation {
        style: style.into(),
        groups: groups.iter().map(|(weeks, per_day)| RotationGroup { weeks: *weeks, per_day: *per_day, ..Default::default() }).collect(),
        ..Default::default()
    };
    vec![of("calm", &[(4, 3), (8, 1)]), of("big", &[(4, 5), (8, 2)]), of("hits", &[(3, 8), (6, 3), (12, 1)])]
});

/// Puts the numbers inside their limits.
pub fn check_rotation(r: &mut Rotation) -> Result<()> {
    if r.enabled && r.groups.is_empty() {
        refuse!("the_rotation_needs_a_group");
    }
    if r.groups.len() > 6 {
        refuse!("at_most_n_groups", "n" = 6);
    }
    for g in &mut r.groups {
        g.name = clip(&one_line(&g.name), 60).into();
        if !(1..=104).contains(&g.weeks) || !(1..=24).contains(&g.per_day) {
            refuse!("from_1_to_104_weeks_and_from_1_to_24_plays");
        }
    }
    let numbers = |r: &Rotation| r.groups.iter().map(|g| (g.weeks, g.per_day)).collect::<Vec<_>>();
    r.style = STYLES.iter().find(|s| numbers(s) == numbers(r)).map(|s| s.style.clone()).unwrap_or_default();
    Ok(())
}

/// Where the music is now.
#[derive(Clone, Debug, Default, Serialize)]
pub struct RotationReport {
    pub groups: Vec<GroupReport>,
    pub classics: i64,
    pub total: i64,
    /// How many times less than asked each track plays, because there are too many. 1: it all fits.
    pub slower: f64,
    pub tracks: Vec<AgingTrack>,
    pub measured: Listened,
}

#[derive(Clone, Debug, Default, Serialize)]
pub struct GroupReport {
    pub tracks: i64,
    /// Times each one, on average, in the last day.
    pub played: f64,
}

#[derive(Clone, Debug, Serialize)]
pub struct AgingTrack {
    pub media_id: i64,
    pub title: String,
    pub artist: String,
    pub group: usize,
    /// When it goes to the next one.
    pub until: Time,
    /// In the last day.
    pub played: i64,
    pub by_hand: bool,
}

impl Engine {
    /// Gives the planner the age and the energy of the music, when the station uses them.
    pub(crate) async fn tune(&self, p: &mut Planner) -> Result<()> {
        let st = self.st();
        if !st.rotation.enabled && !st.energy.enabled {
            return Ok(());
        }
        let t = Tuned { station: self.id, from: st.rotation.from };
        p.tuned = Some(t);
        if st.energy.enabled && check_energy(&st.energy).is_ok() {
            p.mood = self.mood().await.map(|m| Mood { zone: p.zone.clone(), ..m });
        }
        if st.rotation.enabled && !st.rotation.groups.is_empty() {
            let now = Time::now();
            let mut a = self.aging_of(&st.rotation.groups, t, now).await?;
            let mut played = HashMap::new();
            if a.paces(now).1 > 1.0 {
                // So many that the next turn of each is more than a day away.
                let sql = "SELECT song_id, max(started_at) FROM song_histories WHERE station_id = $1 AND started_at > $2 AND song_id <> '' GROUP BY song_id";
                played = self.app.db.rows(sql, &[&self.id, &now.days(-30)]).await?.iter().map(|r| (r.get(0), r.get(1))).collect();
            }
            a.played = Some(played);
            p.aging = Some(a);
        }
        self.remember_sound(p).await
    }

    async fn aging_of(&self, groups: &[RotationGroup], t: Tuned, now: Time) -> Result<Aging> {
        let mut a = Aging { groups: groups.to_vec(), ..Default::default() };
        let old = a.old(now);
        let ((cols, joins), day) = (tuned("$1", "$2"), arrived("$2"));
        let from = format!(
            "FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id JOIN media m ON m.id = pm.media_id {joins}
			WHERE p.station_id = $1 AND p.is_enabled AND p.source = 'songs' AND NOT p.is_jingle AND p.play_order <> 'sequential' AND m.length > 0"
        );
        let sql = format!("SELECT {TRACK}{cols}, pm.playlist_id {from} AND {day} > $3 ORDER BY {day} DESC, pm.id LIMIT 5000");
        for r in self.app.db.rows(&sql, &[&t.station, &t.from, &old]).await? {
            let item = aged_track(&r);
            a.since.insert(item.song.clone(), item.since);
            a.rows.push(Aged { item, playlist: r.get(11) });
        }
        let sql = format!("SELECT DISTINCT pm.playlist_id {from} AND {day} <= $3");
        a.classic = self.app.db.list::<i64>(&sql, &[&t.station, &t.from, &old]).await?.into_iter().collect();
        Ok(a)
    }

    /// Adds to the latest plays how they sound: two that are alike do not go together.
    async fn remember_sound(&self, p: &mut Planner) -> Result<()> {
        let songs: Vec<String> = p.recent.iter().take(12).filter(|h| !h.jingle && !h.song.is_empty()).map(|h| h.song.clone()).collect();
        let sql = "SELECT m.song_id, m.title, m.bpm::float8, m.music_key, coalesce(x.energy, -1)::float8 FROM media m LEFT JOIN media_energies x ON x.media_id = m.id
			WHERE m.storage_id = $1 AND m.song_id = ANY($2)";
        let rows = self.app.db.rows(sql, &[&self.st().media_storage_id, &songs]).await?;
        for h in p.recent.iter_mut().take(12) {
            h.energy = -1.0;
            if let Some(r) = rows.iter().rfind(|r| r.get::<_, &str>(0) == h.song) {
                (h.title, h.bpm, h.key, h.energy) = (r.get(1), r.get(2), r.get(3), r.get(4));
            }
        }
        Ok(())
    }

    /// Keeps the choice, and has the queue made again with it.
    pub async fn save_rotation(&self, mut r: Rotation) -> Result<()> {
        check_rotation(&mut r)?;
        let (mut st, on) = ((*self.st()).clone(), r.enabled);
        st.rotation = r;
        self.app.db.update(&mut st, &["rotation"]).await?;
        self.reload().await?;
        self.mark_dirty().await;
        if on {
            let a = self.app.clone();
            tokio::spawn(async move { a.measure_missing().await.noted("the energy of the tracks") });
        }
        Ok(())
    }

    /// In which group each track is, and how much it has played. The groups may be others than those in use: this way people see what a
    /// choice would do before they make it.
    pub async fn rotating(&self, r: &Rotation) -> Result<RotationReport> {
        let (now, db) = (Time::now(), &self.app.db);
        let a = self.aging_of(&r.groups, Tuned { station: self.id, from: r.from }, now).await?;
        let mut out = RotationReport { groups: vec![GroupReport::default(); r.groups.len()], slower: a.paces(now).1, ..Default::default() };
        let sql = "SELECT song_id, count(*) FROM song_histories WHERE station_id = $1 AND started_at > $2 AND visible GROUP BY song_id";
        let plays: HashMap<String, i64> = db.rows(sql, &[&self.id, &now.days(-1)]).await?.iter().map(|r| (r.get(0), r.get(1))).collect();
        let moved: HashSet<i64> = db.list::<i64>("SELECT media_id FROM rotation_dates WHERE station_id = $1", &[&self.id]).await?.into_iter().collect();
        let mut seen = HashSet::new();
        for x in a.rows {
            let it = x.item;
            let Some(g) = group_at(&r.groups, it.since, now).filter(|_| seen.insert(it.media)) else { continue };
            let n = plays.get(&it.song).copied().unwrap_or(0);
            out.groups[g].tracks += 1;
            out.groups[g].played += n as f64;
            let until = it.since.days(7 * weeks(&r.groups[..=g]));
            out.tracks.push(AgingTrack { media_id: it.media, title: it.title, artist: it.artist, group: g, until, played: n, by_hand: moved.contains(&it.media) });
        }
        for g in out.groups.iter_mut().filter(|g| g.tracks > 0) {
            g.played /= g.tracks as f64;
        }
        out.tracks.sort_by(|x, y| x.group.cmp(&y.group).then(y.until.cmp(&x.until)));
        out.tracks.truncate(300);
        out.total = db.value(&format!("SELECT count(DISTINCT c.media_id) FROM ({CHOOSABLE}) c"), &[&self.id]).await?;
        out.classics = (out.total - seen.len() as i64).max(0);
        out.measured = self.listened().await?;
        Ok(out)
    }

    /// Puts some tracks in a group: they count as if they had just got there, and from then on they go on by themselves. Past the last group
    /// they are classics; before the first, each goes back to the day it arrived.
    pub async fn move_to_group(&self, media: &[i64], group: i64) -> Result<()> {
        let st = self.st();
        let groups = &st.rotation.groups;
        if groups.is_empty() {
            refuse!("first_turn_the_rotation_on");
        }
        let ids: Vec<i64> = self.app.db.all::<Media>("WHERE storage_id = $1 AND id = ANY($2)", &[&st.media_storage_id, &media]).await?.iter().map(|m| m.id).collect();
        let tx = self.app.db.begin().await?;
        tx.run("DELETE FROM rotation_dates WHERE station_id = $1 AND media_id = ANY($2)", &[&self.id, &ids]).await?;
        if let Ok(g) = usize::try_from(group) {
            let since = if g < groups.len() { Time::now().days(-7 * weeks(&groups[..g])) } else { Time::from_unix(0) };
            for media_id in ids {
                tx.insert(&mut RotationDate { station_id: self.id, media_id, since, ..Default::default() }).await?;
            }
        }
        tx.commit().await?;
        self.mark_dirty().await;
        Ok(())
    }
}
