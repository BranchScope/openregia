//! The jingle factory: to save a jingle is to make it.

use crate::crud::{Resource, register};
use crate::{Ctx, Fault, Table, bad, bad_with, send};
use base::{err, i18n};
use data::{Jingle, JingleTrack, Media, PlaylistRef};
use files::effects::{EFFECTS, TONES};
use http::header::CACHE_CONTROL;
use radio::jingles::{PATIENCE, forget_failed, making};
use radio::voice::find_voice;
use radio::{Noted, clip};
use serde_json::json;
use std::collections::HashMap;

const MOST: i64 = 200;

pub fn routes(r: &mut Table) {
    register::<Jingle>(r);
    let at = |p: &str| format!("/api/stations/{{station}}/jingles/{p}");
    r.on("GET", &at("state"), "station:view", "the_tagline_and_the_jingles_being_made", |c| async move {
        let mut m = making(c.st.id);
        m.failed.values_mut().for_each(|why| *why = i18n::show(&c.lang, why));
        c.json(&json!({"tagline": c.st.branding.tagline, "making": m}))
    });
    r.on("POST", &at("listen"), "station:media", "hear_a_jingle_before_saving_it", |c| async move {
        let mut j = Jingle { speed: 1.0, ..Default::default() };
        crate::ctx::patch(&mut j, c.change().await?)?;
        check(&mut j)?;
        let file = tokio::time::timeout(PATIENCE, c.engine().hear_jingle(&j)).await.map_err(|_| bad("the_voice_did_not_answer"))??;
        c.set(CACHE_CONTROL, "no-store");
        send::file(&c.head.headers, &file, "audio/wav").await
    });
    r.on("POST", &at("again"), "station:media", "make_the_jingles_again", |c| async move {
        c.app.remake_jingles(c.st.id, c.me().clone()).await?;
        c.ok()
    });
}

fn check(j: &mut Jingle) -> Result<(), Fault> {
    j.text = j.text.trim().into();
    if j.text.is_empty() {
        return Err(bad("write_what_the_voice_should_say"));
    }
    if j.text.chars().count() > 300 {
        return Err(bad("the_text_is_too_long"));
    }
    if find_voice(&j.voice).is_none() {
        return Err(bad("choose_a_voice"));
    }
    let effect = j.effect.is_empty() || EFFECTS.iter().any(|e| e.name == j.effect);
    if !TONES.contains(&&*j.tone) || !effect || !(0.0..=3600.0).contains(&j.bed_from) {
        return Err(bad("invalid_data"));
    }
    j.speed = j.speed.clamp(0.5, 2.0);
    Ok(())
}

impl Resource for Jingle {
    const PATH: &'static str = "jingles";
    const PERM: &'static str = "media";
    const CLASS: &'static str = "jingle";

    fn name(&self) -> String {
        self.name.clone()
    }

    async fn defaults(_c: &Ctx, j: &mut Jingle) -> Result<(), Fault> {
        j.speed = 1.0;
        Ok(())
    }

    async fn check(c: &Ctx, old: Option<&Jingle>, j: &mut Jingle) -> Result<(), Fault> {
        j.name = clip(j.name.trim(), 80).into();
        if j.name.is_empty() {
            return Err(bad("give_the_jingle_a_name"));
        }
        check(j)?;
        j.media_id = old.and_then(|o| o.media_id); // the track is ours to choose
        if old.is_none() && c.app.db.count::<Jingle>("WHERE station_id = $1", &[&c.st.id]).await? >= MOST {
            return Err(bad_with(err("there_are_already_n_jingles", &[("n", &MOST)])));
        }
        if making(c.st.id).going {
            return Err(bad("the_jingles_are_already_being_made"));
        }
        Ok(tokio::time::timeout(PATIENCE, c.app.make_jingle(j)).await.map_err(|_| bad("the_voice_did_not_answer"))??)
    }

    async fn after(c: &Ctx, old: Option<&Jingle>, j: Option<&Jingle>) {
        let Some(x) = j.or(old) else { return };
        forget_failed(x);
        if let (None, Some(id)) = (j, x.media_id) {
            // The sound goes with it, to the bin.
            let m = c.app.db.one::<Media>("WHERE storage_id = $1 AND id = $2", &[&c.st.media_storage_id, &id]).await.noted("the sound of a jingle").flatten();
            if let Some(m) = m {
                c.app.delete_path(m.storage_id, &m.path).await.noted("the sound of a jingle");
            }
        }
    }

    async fn show(c: &Ctx, l: &mut [Jingle]) -> Result<(), Fault> {
        c.engine().look_at(l);
        let ids: Vec<i64> = l.iter().filter_map(|j| j.media_id).collect();
        let ms: Vec<Media> = c.app.db.all("WHERE id = ANY($1)", &[&ids]).await?;
        let mut lists = c.playlists_of(&ids).await?;
        let pads: Vec<i64> = c.app.db.list("SELECT media_id FROM pads WHERE station_id = $1 AND media_id = ANY($2)", &[&c.st.id, &ids]).await?;
        for j in l {
            let Some(m) = ms.iter().find(|m| Some(m.id) == j.media_id) else { continue };
            let n = pads.iter().filter(|id| **id == m.id).count() as i64;
            j.track = Some(JingleTrack {
                title: m.title.clone(),
                path: m.path.clone(),
                length: m.length,
                mtime: m.mtime,
                playlists: lists.remove(&m.id).unwrap_or_default(),
                pads: n,
            });
        }
        Ok(())
    }
}

impl Ctx {
    /// The playlists of this station that some tracks are in.
    pub(crate) async fn playlists_of(&self, media: &[i64]) -> Result<HashMap<i64, Vec<PlaylistRef>>, Fault> {
        let sql = "SELECT DISTINCT pm.media_id, p.id, p.name FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE pm.media_id = ANY($1) AND p.station_id = $2 ORDER BY p.name";
        let mut out: HashMap<i64, Vec<PlaylistRef>> = HashMap::new();
        for r in self.app.db.rows(sql, &[&media, &self.st.id]).await? {
            out.entry(r.get(0)).or_default().push(PlaylistRef { id: r.get(1), name: r.get(2) });
        }
        Ok(out)
    }
}
