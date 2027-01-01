//! My tracks. The key of a list travels in the body of the request and after the # of its link: it never ends up in the log of a server on
//! the way.

use crate::ctx::Cell;
use crate::{Answer, Ctx, Fault, Table, missing, slow};
use serde::Deserialize;
use serde_json::json;
use std::time::Duration;

const HOUR: Duration = Duration::from_secs(3600);

pub fn routes(r: &mut Table) {
    r.public("POST", "/hearts", "keep_a_track_among_ones_own", false, leave);
    r.public("POST", "/hearts/list", "the_tracks_of_a_list", false, |c| async move {
        let k = key(&c, "hearts", 600).await?;
        c.json(&c.app.hearts(&c.st, &k).await?.ok_or_else(missing)?)
    });
    r.public("POST", "/hearts/link", "the_private_link_of_a_list", false, |c| async move {
        let k = key(&c, "heart", 300).await?;
        // Only of one that exists: this is not a place where anybody can have any drawing.
        if !c.app.has_hearts(c.st.id, &k).await? {
            return Err(missing());
        }
        let url = c.app.url(&format!("/{}/my-tracks#{k}", c.st.short_name));
        c.json(&json!({"url": url, "image": crate::account::draw(&url, 6)}))
    });
    r.public("POST", "/hearts/join", "put_two_lists_together", false, |c| async move {
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct In {
            from: String,
            into: String,
        }
        let i: In = c.json_in().await?;
        often(&c, "heart", 300)?;
        c.app.join_hearts(c.st.id, &i.from, &i.into).await?;
        c.ok()
    });
    r.public("POST", "/hearts/delete", "delete_a_list_of_tracks", false, |c| async move {
        let k = key(&c, "heart", 300).await?;
        c.app.drop_hearts(c.st.id, &k).await?;
        c.ok()
    });
    r.on("GET", "/api/stations/{station}/reports/hearts", "station:reports", "the_tracks_in_peoples_hearts", report);
}

/// Behind one address there can be all the phones of a telephone company.
fn often(c: &Ctx, what: &str, most: usize) -> Result<(), Fault> {
    if c.s.limit.allow(&format!("{what}|{}", c.net()), most, HOUR) { Ok(()) } else { Err(slow()) }
}

async fn key(c: &Ctx, what: &str, most: usize) -> Result<String, Fault> {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        key: String,
    }
    let i: In = c.json_in().await?;
    often(c, what, most)?;
    Ok(i.key)
}

async fn leave(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        key: String,
        song_id: String,
        on: bool,
    }
    let i: In = c.json_in().await?;
    if i.on && !c.st.enable_hearts {
        return Err(missing());
    }
    often(&c, "heart", 300)?;
    if i.on && i.key.is_empty() {
        often(&c, "heart-list", 60)?;
    }
    c.json(&json!({"key": c.app.heart(c.st.id, &i.key, &i.song_id, i.on).await?}))
}

async fn report(c: Ctx) -> Answer {
    let (from, to) = c.range(30);
    let rows = c.app.loved(&c.st, &c.q("by"), from, to).await?;
    if c.q("format") == "csv" {
        let head = ["title", "artist", "hearts", "hearts_in_the_period", "plays", "times_heard", "hearts_expected"];
        let lines = rows
            .into_iter()
            .map(|r| vec![r.title.into(), r.artist.into(), r.hearts.into(), r.fresh.into(), r.plays.into(), (r.heard.round() as i64).into(), Cell::from(r.expected)]);
        return c.csv(&format!("hearts-{}.csv", c.st.short_name), &head, lines.collect());
    }
    let sql = "SELECT count(DISTINCT list_id), count(*), count(*) FILTER (WHERE created_at >= $2 AND created_at < $3) FROM hearts WHERE station_id = $1";
    let t = c.app.db.rows(sql, &[&c.st.id, &from, &to]).await?;
    let n = |i: usize| t[0].get::<_, i64>(i);
    c.json(&json!({"enabled": c.st.enable_hearts, "total": {"people": n(0), "hearts": n(1), "fresh": n(2)}, "rows": rows}))
}
