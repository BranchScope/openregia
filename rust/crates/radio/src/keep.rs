//! Keeping one copy of a recording: it takes the places that the others had, everywhere, and only then their files go away.

use crate::{Error, Result, base_name};
use data::{Automation, Campaign, ChartWeek, Db, Media, Rundown, Tx};

pub(crate) struct Keep<'a> {
    pub stations: &'a [i64],
    pub kept: &'a mut Media,
    pub others: &'a [Media],
}

/// What a track takes from the other ones.
const TAKEN: [&str; 21] = [
    "song_id",
    "title",
    "artist",
    "artists",
    "album",
    "genre",
    "year",
    "label",
    "composer",
    "isrc",
    "lyrics",
    "custom",
    "art_at",
    "uploaded_at",
    "amplify",
    "cue_in",
    "cue_out",
    "start_next",
    "vocals",
    "fade_in",
    "fade_out",
];

/// Writes the kept track where the others were: all of it, or nothing.
pub(crate) async fn take_places(db: &Db, k: Keep<'_>) -> Result<()> {
    let tx = db.begin().await?;
    let gone: Vec<i64> = k.others.iter().map(|o| o.id).collect();
    let m = k.kept;
    let old = tx.one::<Media>("WHERE id = $1 FOR UPDATE", &[&m.id]).await?.ok_or(Error::Gone)?;
    let mut songs: Vec<&str> = [&old].into_iter().chain(k.others).map(|o| &*o.song_id).filter(|s| *s != m.song_id && !s.is_empty()).collect();
    songs.sort_unstable();
    songs.dedup();
    tx.update(m, &TAKEN).await?;
    places(&tx, &old, m, &gone, k.stations, &songs).await?;
    lists(&tx, m, &gone, k.stations).await?;
    Ok(tx.commit().await?)
}

async fn places(tx: &Tx, old: &Media, m: &Media, gone: &[i64], stations: &[i64], songs: &[&str]) -> Result<()> {
    let (keep, song) = (&m.id, &m.song_id);
    // In a playlist it takes the first place that one of them had. If it was there already, it stays where it is.
    let sql =
        "UPDATE playlist_media SET media_id = $1, from_folder = false WHERE id IN (SELECT DISTINCT ON (playlist_id) id FROM playlist_media x WHERE media_id = ANY($2)
        AND NOT EXISTS (SELECT 1 FROM playlist_media k WHERE k.playlist_id = x.playlist_id AND k.media_id = $1) ORDER BY playlist_id, position, id)";
    tx.run(sql, &[keep, &gone]).await?;
    tx.run("DELETE FROM playlist_media WHERE media_id = ANY($1)", &[&gone]).await?;
    // Twice in the queue, one after the other, it would sound like a mistake: only what a person put there is played again.
    let sql = "DELETE FROM queue_items q WHERE media_id = ANY($2) AND NOT sent AND NOT manual AND request_id IS NULL
        AND EXISTS (SELECT 1 FROM queue_items k WHERE k.station_id = q.station_id AND k.media_id = $1)";
    tx.run(sql, &[keep, &gone]).await?;
    let sql = "UPDATE queue_items SET media_id = $1, song_id = $3, title = $4, artist = $5, album = $6 WHERE media_id = ANY($2)";
    tx.run(sql, &[keep, &gone, song, &m.title, &m.artist, &m.album]).await?;
    let sql =
        "UPDATE song_histories SET media_id = $1, song_id = $3, title = $4, artist = $5, album = $6 WHERE media_id = ANY($2) OR media_id = $1 AND song_id = ANY($7)";
    tx.run(sql, &[keep, &gone, song, &m.title, &m.artist, &m.album, &songs]).await?;
    for table in ["song_requests", "pads", "fetches", "auditions"] {
        tx.run(&format!("UPDATE {table} SET media_id = $1 WHERE media_id = ANY($2)"), &[keep, &gone]).await?;
    }
    tx.run("UPDATE jingles SET bed_id = $1 WHERE bed_id = ANY($2)", &[keep, &gone]).await?;
    let sql = "UPDATE episodes SET media_id = $1, media_name = $3, mime = $4, size = $5, length = $6::float8 WHERE media_id = ANY($2)";
    tx.run(sql, &[keep, &gone, &base_name(&m.path), &files::mime(&m.path), &old.size, &m.length]).await?;
    let sql = "UPDATE track_lyrics SET media_id = $1, song_id = $3 WHERE media_id = (SELECT media_id FROM track_lyrics WHERE media_id = ANY($2) AND text <> '' ORDER BY media_id LIMIT 1)
        AND NOT EXISTS (SELECT 1 FROM track_lyrics WHERE media_id = $1)";
    tx.run(sql, &[keep, &gone, song]).await?;
    tx.run("DELETE FROM track_lyrics WHERE media_id = ANY($1)", &[&gone]).await?;
    // The votes go by title and artist: they follow, unless another track has the same name. Nobody votes twice.
    let alone = "NOT EXISTS (SELECT 1 FROM media o WHERE o.song_id = v.song_id AND o.id <> ALL($2) AND o.id <> $1 AND o.storage_id = (SELECT storage_id FROM media WHERE id = $1))";
    let voted = "EXISTS (SELECT 1 FROM song_votes k WHERE k.station_id = v.station_id AND k.song_id = $5 AND k.ip_hash = v.ip_hash)";
    let sql = format!(
        "UPDATE song_votes v SET song_id = $5, title = $6, artist = $7 WHERE station_id = ANY($3) AND song_id = ANY($4) AND {alone} AND NOT {voted}
        AND v.id = (SELECT max(w.id) FROM song_votes w WHERE w.station_id = v.station_id AND w.ip_hash = v.ip_hash AND w.song_id = ANY($4))"
    );
    tx.run(&sql, &[keep, &gone, &stations, &songs, song, &m.title, &m.artist]).await?;
    let sql = format!("DELETE FROM song_votes v WHERE station_id = ANY($3) AND song_id = ANY($4) AND {voted} AND {alone}");
    tx.run(&sql, &[keep, &gone, &stations, &songs, song]).await?;
    // The hearts do the same: a track is in a list once.
    let kept = "EXISTS (SELECT 1 FROM hearts k WHERE k.list_id = v.list_id AND k.song_id = $5)";
    let sql = format!(
        "UPDATE hearts v SET song_id = $5, title = $6, artist = $7 WHERE station_id = ANY($3) AND song_id = ANY($4) AND {alone} AND NOT {kept}
        AND v.song_id = (SELECT max(w.song_id) FROM hearts w WHERE w.list_id = v.list_id AND w.song_id = ANY($4))"
    );
    tx.run(&sql, &[keep, &gone, &stations, &songs, song, &m.title, &m.artist]).await?;
    let sql = format!("DELETE FROM hearts v WHERE station_id = ANY($3) AND song_id = ANY($4) AND {kept} AND {alone}");
    tx.run(&sql, &[keep, &gone, &stations, &songs, song]).await?;
    Ok(())
}

/// The places that are inside something else.
async fn lists(tx: &Tx, m: &Media, gone: &[i64], stations: &[i64]) -> Result<()> {
    let is = |id: i64| gone.contains(&id);
    let swap = |id: &mut i64| {
        let it = is(*id);
        if it {
            *id = m.id;
        }
        it
    };
    for mut c in tx.all::<Campaign>("WHERE station_id = ANY($1)", &[&stations]).await? {
        let all = c.spots.iter_mut().chain(c.versions.iter_mut().flat_map(|v| &mut v.spots));
        if all.map(swap).fold(false, |a, b| a | b) {
            tx.update(&mut c, &["spots", "versions"]).await?;
        }
    }
    let has = |what: &str| format!("WHERE station_id = ANY($1) AND EXISTS (SELECT 1 FROM unnest($2::bigint[]) AS g WHERE {what})");
    for mut c in tx.all::<ChartWeek>(&has("rows @> jsonb_build_array(jsonb_build_object('media_id', g))"), &[&stations, &gone]).await? {
        // Two places of a chart that was aired stay two.
        if c.rows.iter().any(|r| !is(r.media_id) && (r.media_id == m.id || r.song_id == m.song_id)) {
            continue;
        }
        if let Some(r) = c.rows.iter_mut().find(|r| is(r.media_id)) {
            (r.media_id, r.song_id) = (m.id, m.song_id.clone());
            tx.update(&mut c, &["rows"]).await?;
        }
    }
    for mut r in tx.all::<Rundown>(&has("items @> jsonb_build_array(jsonb_build_object('media_id', g))"), &[&stations, &gone]).await? {
        r.items.iter_mut().for_each(|i| _ = swap(&mut i.media_id));
        tx.update(&mut r, &["items"]).await?;
    }
    for mut x in tx.all::<Automation>(&has(r#""then" @> jsonb_build_array(jsonb_build_object('id', g))"#), &[&stations, &gone]).await? {
        x.then.iter_mut().filter(|s| s.r#do == "track").for_each(|s| _ = swap(&mut s.id));
        tx.update(&mut x, &["then"]).await?;
    }
    Ok(())
}
