//! Where music, recordings, podcasts and backups are kept.

use crate::ctx::patch;
use crate::{Answer, Ctx, Fault, Table, bad, bad_with, missing};
use base::{err, note};
use data::{STORE_BACKUP, STORE_MEDIA, STORE_PODCASTS, STORE_RECORDINGS, StorageLocation};
use radio::{Back, Error, is_backup, slug, token};
use serde::Deserialize;
use serde_json::{Map, json};
use store::{Drive, Fail, clean, under};

pub fn routes(r: &mut Table) {
    r.on("GET", "/api/storage", "global:storage", "list_of_storage_locations", list);
    r.on("POST", "/api/storage", "global:storage", "create_a_storage_location", |c| async move {
        let mut l = StorageLocation { adapter: "local".into(), ..Default::default() };
        save(&c, &mut l).await?;
        c.audit("create", "storage", l.id, &l.name, Map::new()).await;
        c.json(&l)
    });
    r.on("PUT", "/api/storage/{id}", "global:storage", "edit_a_storage_location", |c| async move {
        let mut l = c.place(c.id("id")).await?;
        save(&c, &mut l).await?;
        c.audit("update", "storage", l.id, &l.name, Map::new()).await;
        c.json(&l)
    });
    r.on("POST", "/api/storage/{id}/move", "global:storage", "copy_everything_to_another_storage", move_to);
    r.on("DELETE", "/api/storage/{id}/move", "global:storage", "stop_moving_a_storage", |c| async move {
        c.app.cancel_move(c.id("id")).await?;
        c.ok()
    });
    r.on("POST", "/api/storage/{id}/mirror", "global:storage", "keep_a_second_copy_on_another", mirror);
    r.on("DELETE", "/api/storage/{id}", "global:storage", "delete_a_storage_location_the_files", delete);
    r.on("GET", "/api/backups", "global:backups", "list_of_backups", |c| async move { c.json(&c.app.backups().await?) });
    r.on("POST", "/api/backups", "global:backups", "create_a_backup", backup);
    r.on("GET", "/api/backups/download", "super", "download_a_backup", |c| async move {
        let (d, p) = chosen(&c).await?; // it contains the password hashes: administrators only
        c.give(&d, &p, p.rsplit('/').next().unwrap_or(&p), files::mime(&p), true).await
    });
    r.on("GET", "/api/backups/continuous", "global:backups", "how_the_continuous_backup_is_doing", |c| async move {
        c.json(&json!({"state": c.app.moments_state(), "work": c.app.moments_work()}))
    });
    r.on("GET", "/api/backups/moments", "super", "moments_one_can_go_back_to", |c| async move {
        match c.app.timelines(c.q_int("storage", 0, 1 << 30)).await {
            Ok(l) => c.json(&l),
            Err(e) => Err(unreachable(&e)),
        }
    });
    r.on("POST", "/api/backups/moments", "super", "go_back_to_a_moment", |c| async move {
        let w: Back = c.json_in().await?;
        c.app.go_back(w, c.user.clone())?;
        c.json(&c.app.moments_work())
    });
    r.on("GET", "/api/backups/test", "global:backups", "how_the_tests_of_the_backups_went", |c| async move {
        c.json(&json!({"work": c.app.trial_work(), "tests": c.app.trials().await?}))
    });
    r.on("POST", "/api/backups/test", "global:backups", "test_the_last_backup", |c| async move {
        c.app.start_trial()?;
        c.audit("action", "backup", "", &note("tested", &[]), Default::default()).await;
        c.json(&c.app.trial_work())
    });
    r.on("DELETE", "/api/backups/test", "global:backups", "stop_the_test_of_the_backup", |c| async move {
        c.app.stop_test("trial").await;
        c.json(&c.app.trial_work())
    });
    r.on("DELETE", "/api/backups", "global:backups", "delete_a_backup", |c| async move {
        let (d, p) = chosen(&c).await?;
        d.delete(&p).await?;
        c.audit("delete", "backup", "", &p, Map::new()).await;
        c.ok()
    });
}

fn unreachable(e: &Error) -> Fault {
    bad_with(err("the_storage_cant_be_reached_error", &[("error", &e.pack())]))
}

impl Ctx {
    async fn place(&self, id: i64) -> Result<StorageLocation, Fault> {
        self.app.db.get(id).await?.ok_or_else(missing)
    }
}

async fn list(c: Ctx) -> Answer {
    let mut l = c.app.db.all::<StorageLocation>("ORDER BY type, id", &[]).await?;
    let bin = c.app.bin_size().await?;
    for x in &mut l {
        x.bin_bytes = bin.get(&x.id).copied().unwrap_or_default();
        let sql = "WHERE media_storage_id = $1 OR recordings_storage_id = $1 OR podcasts_storage_id = $1";
        x.stations = c.app.db.count::<data::Station>(sql, &[&x.id]).await?;
        x.transfer = c.app.transfer(x.id).and_then(|t| serde_json::to_value(t).ok());
    }
    c.json(&l)
}

/// Folders of OpenRegia: a storage cannot be in one of them.
const RESERVED: [&str; 21] = [
    "stations",
    "art",
    "keys",
    "tmp",
    "uploads",
    "geo",
    "waveforms",
    "prints",
    "bin",
    "cache",
    "branding",
    "voices",
    "speech",
    "transcripts",
    "clips",
    "messages",
    "continuous",
    "waiting",
    "lines",
    "openregia.log",
    "standby.json",
];

async fn save(c: &Ctx, l: &mut StorageLocation) -> Result<(), Fault> {
    let old = l.clone();
    patch(l, c.change().await?)?;
    (l.move_to, l.mirror_id, l.mirror_at, l.mirror_error, l.used_bytes) = (old.move_to, old.mirror_id, old.mirror_at, old.mirror_error.clone(), old.used_bytes);
    if l.id != 0 {
        l.r#type.clone_from(&old.r#type);
    }
    if ![STORE_MEDIA, STORE_RECORDINGS, STORE_PODCASTS, STORE_BACKUP].contains(&&*l.r#type) || !["local", "s3", "sftp"].contains(&&*l.adapter) {
        return Err(bad("invalid_storage_type"));
    }
    if !l.secret_key.is_empty() {
        l.s3_secret_key = std::mem::take(&mut l.secret_key);
    }
    let moved = !old.sftp_host.is_empty() && !l.sftp_host.eq_ignore_ascii_case(&old.sftp_host);
    if l.id != 0 && l.adapter == "sftp" && moved && l.password.is_empty() {
        return Err(bad("type_the_secret_again")); // it would go to whoever is at the new address
    }
    if !l.password.is_empty() {
        let typed = std::mem::take(&mut l.password);
        (l.sftp_key, l.sftp_password) = if typed.contains("PRIVATE KEY") { (typed, String::new()) } else { (String::new(), typed) };
    }
    if l.adapter == "local" {
        let root = c.cfg().data.to_string_lossy().trim_end_matches('/').to_string();
        if l.path.is_empty() {
            let name = Some(slug(&l.name)).filter(|s| !s.is_empty()).unwrap_or_else(|| token(6).to_lowercase());
            l.path = format!("{root}/{}/{name}", l.r#type);
        }
        l.path = format!("/{}", clean(&l.path));
        if !under(&l.path, &root) || l.path == root {
            return Err(bad_with(err("the_path_must_be_inside_folder", &[("folder", &root)])));
        }
        if RESERVED.iter().any(|d| under(&l.path, &format!("{root}/{d}"))) {
            return Err(bad("this_folder_is_reserved_for_openregia"));
        }
    }
    if l.name.trim().is_empty() {
        l.name = format!("{} {}", l.adapter, l.path);
    }
    let d = c.app.store.build(l).map_err(|e| unreachable(&e.into()))?;
    // A real test: writes, reads back and deletes a file.
    const TEST: &str = "openregia-test.txt";
    let tmp = c.app.tmp("");
    tokio::fs::write(&tmp, "openregia").await?;
    let put = d.put(TEST, &tmp).await;
    let _ = tokio::fs::remove_file(&tmp).await;
    match put {
        Ok(()) => {}
        Err(e @ Fail::HostKey { .. }) => {
            let Fail::HostKey { fingerprint, .. } = &e else { return Err(missing()) };
            let tag = format!("host_key:{fingerprint}").into();
            return Err(Fault { code: 409, why: Error::from(e), tag });
        }
        Err(e) => return Err(bad_with(err("cant_write_to_the_storage_error", &[("error", &Error::from(e).pack())]))),
    }
    if let Err(e) = d.stat(TEST).await {
        return Err(bad_with(err("cant_read_back_from_the_storage", &[("error", &Error::from(e).pack())])));
    }
    let _ = d.delete(TEST).await;
    c.app.db.save(l).await?;
    Ok(())
}

/// Whether nothing uses it.
async fn free(c: &Ctx, id: i64) -> Result<(), Fault> {
    let sql = "SELECT (SELECT count(*) FROM stations WHERE media_storage_id = $1 OR recordings_storage_id = $1 OR podcasts_storage_id = $1)
        + (SELECT count(*) FROM podcasts WHERE storage_id = $1)";
    if c.app.db.value::<i64>(sql, &[&id]).await? > 0 {
        return Err(bad("the_storage_is_used"));
    }
    if c.app.db.count::<StorageLocation>("WHERE mirror_id = $1 OR move_to = $1 OR id = $1 AND move_to > 0", &[&id]).await? > 0 {
        return Err(bad("another_storage_is_using"));
    }
    let s = c.app.settings();
    if s.backup_enabled && s.backup_storage_id == id || s.backup_continuous && s.backup_continuous_storage == id {
        return Err(bad("the_backups_go_to_this_storage"));
    }
    Ok(())
}

/// The storage, and the one that receives a copy: it must have room, and be another one for real.
async fn pair(c: &Ctx) -> Result<(StorageLocation, Option<StorageLocation>), Fault> {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        to: i64,
    }
    let i: In = c.json_in().await?;
    let l = c.place(c.id("id")).await?;
    if i.to == 0 {
        return Ok((l, None));
    }
    let to = c.app.db.one::<StorageLocation>("WHERE type = $1 AND id = $2", &[&l.r#type, &i.to]).await?;
    let to = to.filter(|t| t.id != l.id && l.r#type != STORE_BACKUP).ok_or_else(|| bad("choose_another_storage_with_the_same"))?;
    if to.quota_bytes > 0 && l.used_bytes > to.quota_bytes {
        return Err(bad_with(err("there_isnt_enough_space_in_name", &[("name", &to.name)])));
    }
    let place = |x: &StorageLocation| (x.adapter.clone(), x.path.clone(), x.s3_bucket.clone(), x.s3_endpoint.clone(), x.sftp_host.clone());
    if place(&l) == place(&to) {
        return Err(bad("the_two_storages_are_the_same"));
    }
    Ok((l, Some(to)))
}

async fn forget_mirror(c: &Ctx, id: i64, new: i64) -> Result<(), Fault> {
    c.app.db.run("UPDATE storage_locations SET mirror_id = $2, mirror_at = NULL, mirror_error = '' WHERE id = $1", &[&id, &new]).await?;
    Ok(())
}

async fn move_to(c: Ctx) -> Answer {
    let (l, to) = pair(&c).await?;
    let to = to.ok_or_else(|| bad("choose_another_storage_with_the_same"))?;
    if to.id == l.mirror_id {
        forget_mirror(&c, l.id, 0).await?; // the second copy becomes the main one
    } else if to.mirror_id != 0 {
        return Err(bad("another_storage_is_using"));
    }
    free(&c, to.id).await?;
    c.app.move_storage(l.id, to.id).await?;
    c.audit("update", "storage", l.id, &l.name, Map::from_iter([("move_to".to_string(), json!(["", to.name]))])).await;
    c.ok()
}

async fn mirror(c: Ctx) -> Answer {
    let (l, to) = pair(&c).await?;
    let mut name = String::new();
    let new = match &to {
        None => {
            c.app.cancel_move(l.id).await?;
            forget_mirror(&c, l.id, 0).await?;
            true
        }
        Some(to) if to.id != l.mirror_id => {
            free(&c, to.id).await?;
            if to.mirror_id != 0 {
                return Err(bad("another_storage_is_using"));
            }
            forget_mirror(&c, l.id, to.id).await?;
            name.clone_from(&to.name);
            true
        }
        Some(_) => false,
    };
    if new {
        c.audit("update", "storage", l.id, &l.name, Map::from_iter([("mirror".to_string(), json!(["", name]))])).await;
    }
    if to.is_some() {
        let app = c.app.clone();
        tokio::spawn(async move { app.mirror(l.id).await });
    }
    c.ok()
}

async fn delete(c: Ctx) -> Answer {
    let id = c.id("id");
    free(&c, id).await?;
    if c.q("files") == "true" {
        let l = c.place(id).await?;
        if l.adapter != "local" {
            return Err(bad("only_files_on_this_server_can"));
        }
        let others = c.app.db.all::<StorageLocation>("WHERE id <> $1 AND adapter = 'local'", &[&id]).await?;
        if let Some(o) = others.iter().find(|o| under(&o.path, &l.path) || under(&l.path, &o.path)) {
            return Err(bad_with(err("the_folder_is_shared_with_name", &[("name", &o.name)])));
        }
        let d = c.app.store.build(&l)?;
        for f in d.list("").await? {
            d.delete(&f.path).await?;
        }
    }
    c.app.forget_tracks(id).await?;
    c.app.db.delete::<StorageLocation>(id).await?;
    c.app.store.forget(id);
    c.audit("delete", "storage", id, "", Map::new()).await;
    c.ok()
}

async fn backup(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        storage_id: i64,
        media: bool,
    }
    let i: In = c.json_in().await?;
    let name = c.app.backup(i.storage_id, i.media).await.map_err(Fault::told)?;
    c.audit("create", "backup", "", &name, Map::new()).await;
    c.json(&json!({"path": name}))
}

async fn chosen(c: &Ctx) -> Result<(Drive, String), Fault> {
    let l = c.app.db.one::<StorageLocation>("WHERE type = $1 AND id = $2", &[&STORE_BACKUP, &c.q_int("storage", 0, 1 << 30)]).await?;
    let (l, p) = (l.ok_or_else(missing)?, clean(&c.q("path")));
    if !is_backup(&p) {
        return Err(missing());
    }
    Ok((c.app.store.get(&l)?, p))
}
