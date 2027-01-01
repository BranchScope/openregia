//! What people did, and how to put it back.

use crate::{Answer, Ctx, Fault, Table, bad, denied, missing};
use base::{Time, note};
use data::{AuditLog, Map, change};
use radio::{can_global, can_station, is_super};
use serde::Deserialize;
use serde_json::json;
use std::collections::HashSet;

pub fn routes(r: &mut Table) {
    r.on("GET", "/api/audit", "global:logs", "activity_log", activity);
    r.on("GET", "/api/stations/{station}/activity", "station:logs", "activity_log", activity);
    r.on("POST", "/api/changes/{change}/undo", "user", "put_a_change_back", put_back);
    r.on("POST", "/api/storage/{id}/bin/empty", "global:storage", "empty_the_bin", |c| async move {
        // Zero would be all of them.
        let id = Some(c.id("id")).filter(|id| *id > 0).ok_or_else(missing)?;
        c.json(&json!({"deleted": c.app.empty_bin(id, Time::now()).await?}))
    });
}

/// What people did: everywhere, or in a station.
async fn activity(c: Ctx) -> Answer {
    let (q, db) = (c.q("q"), &c.app.db);
    let like = format!("%{}%", radio::like(&q.to_lowercase()));
    let which = "WHERE ($1::bigint = 0 OR station_id = $1) AND ($2 = '' OR lower(user_name) LIKE $3 OR lower(target) LIKE $3 OR lower(class) LIKE $3)";
    let total = db.count::<AuditLog>(which, &[&c.st.id, &q, &like]).await?;
    let (limit, from) = (c.q_int("limit", 50, 200), c.q_int("offset", 0, 1 << 30));
    let mut l = db.all::<AuditLog>(&format!("{which} ORDER BY id DESC LIMIT $4 OFFSET $5"), &[&c.st.id, &q, &like, &limit, &from]).await?;
    let ids: Vec<i64> = l.iter().filter(|a| a.change > 0 && a.undone_at.is_none()).map(|a| a.change).collect();
    let kept: HashSet<i64> = db.list("SELECT DISTINCT change FROM openregia_undo WHERE change = ANY($1)", &[&ids]).await?.into_iter().collect();
    let old = note("broadcast", &[]);
    for a in &mut l {
        if a.class == old {
            a.target = note(&a.target, &[]); // up to 1.4 these were written without a mark
        }
        a.can_undo = a.undone_at.is_none() && kept.contains(&a.change) && may_undo(&c, a);
    }
    c.json(&json!({"total": total, "rows": l}))
}

/// Whether somebody could make that change today: to put it back takes the same permission. The changes of others take that of seeing
/// them too.
fn may_undo(c: &Ctx, a: &AuditLog) -> bool {
    let (kind, action) = a.access.split_once(':').unwrap_or((&a.access, ""));
    let (me, mine) = (c.me(), a.user_id == c.me().id);
    let can = match kind {
        "user" => mine,
        "global" => can_global(me, action),
        "station" => can_station(me, a.station_id, action),
        "super" => is_super(me),
        _ => false,
    };
    can && (mine || can_global(me, "logs") || a.station_id > 0 && can_station(me, a.station_id, "logs"))
}

async fn put_back(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        force: bool,
    }
    let i: In = c.json_in().await?;
    let id: i64 = c.piece("change").parse().ok().filter(|n| *n > 0).ok_or_else(missing)?;
    let l = c.app.db.all::<AuditLog>("WHERE change = $1 ORDER BY id", &[&id]).await?;
    let first = l.first().ok_or_else(missing)?;
    if !l.iter().all(|a| may_undo(&c, a)) {
        return Err(denied());
    }
    let here = change::now().ok_or_else(|| bad("this_change_can_no_longer_be"))?;
    here.takes(&first.access); // to go back again takes the same
    let r = c.app.undo(id, i.force).await?;
    if r.changed.is_empty() {
        let what = Map::from_iter([("undone".to_string(), first.id.into())]);
        c.app.audit(c.user.as_ref(), "undo", "", &first.target_id, &first.target, first.station_id, what).await;
        c.app.db.run("UPDATE audit_logs SET class = $2 WHERE change = $1", &[&here.id, &first.class]).await?;
    }
    c.json(&r)
}

/// Tells the page that what it asked for can be put back.
pub(crate) async fn mark(app: &radio::App, c: &change::Change, r: &mut Result<crate::Response, Fault>) {
    if let Ok(r) = r
        && app.kept(c).await
    {
        r.headers_mut().insert("x-change", c.id.into());
        let about = percent_encoding::utf8_percent_encode(&radio::short(&c.about.lock().unwrap(), 60), percent_encoding::NON_ALPHANUMERIC).to_string();
        if let Ok(v) = about.parse() {
            r.headers_mut().insert("x-change-of", v);
        }
    }
}
