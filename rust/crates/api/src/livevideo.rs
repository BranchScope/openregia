//! The live videos: where they go, how they look, and how they are going.

use crate::crud::{Resource, register};
use crate::ctx::{diff, patch_value, to_map};
use crate::outputs::{HIDDEN, same_host};
use crate::{Answer, Ctx, Fault, Table, bad};
use data::LiveVideo;
use film::{Size, layout};
use http::header::CACHE_CONTROL;
use radio::platforms::{self, clean_frames, explain_video, page_quality, usual_quality};
use serde_json::{Map, json};

pub fn routes(r: &mut Table) {
    register::<LiveVideo>(r);
    let s = "/api/stations/{station}/video";
    r.on("GET", s, "station:view", "live_video_settings_and_state", video);
    r.on("PUT", s, "station:webhooks", "change_the_live_video", change);
    r.on("GET", &format!("{s}/layouts"), "station:view", "where_the_pieces_of_the_live_video_are", |c| async move {
        let usual: Map<_, _> = layout::ARRANGEMENTS.iter().map(|n| (n.to_string(), json!(layout::usual(n)))).collect();
        c.json(&json!({"usual": usual, "mine": c.st.video.layouts}))
    });
    r.on("GET", &format!("{s}/preview"), "station:view", "preview_of_the_live_video", preview);
}

impl Resource for LiveVideo {
    const PATH: &'static str = "lives";
    const PERM: &'static str = "webhooks";
    const CLASS: &'static str = "live_video";

    fn name(&self) -> String {
        self.name.clone()
    }

    async fn defaults(_: &Ctx, l: &mut Self) -> Result<(), Fault> {
        l.is_enabled = true;
        Ok(())
    }

    async fn check(c: &Ctx, old: Option<&Self>, l: &mut Self) -> Result<(), Fault> {
        if let Some(old) = old {
            if l.key == HIDDEN && vault::locked(&old.key) || l.app_secret == HIDDEN && vault::locked(&old.app_secret) {
                return Err(bad("a_key_is_locked"));
            }
            if l.key == HIDDEN {
                // It would go to whoever is at the new address.
                if l.platform != old.platform || !same_host(&old.address, &l.address) {
                    return Err(bad("type_the_secret_again"));
                }
                l.key.clone_from(&old.key);
            }
            if l.app_secret == HIDDEN {
                l.app_secret.clone_from(&old.app_secret);
            }
        }
        platforms::check_live_video(l)?;
        c.engine().check_tv_live(l).await?;
        if c.st.limits.no_lives && l.is_enabled {
            return Err(bad("this_station_cant_make_live_videos"));
        }
        if !l.address.is_empty() {
            c.app.check_address(&l.address).await?;
        }
        Ok(())
    }

    async fn after(c: &Ctx, _: Option<&Self>, _: Option<&Self>) {
        c.engine().sync_video().await;
    }

    /// Secret keys never go back to the browser.
    async fn show(c: &Ctx, l: &mut [Self]) -> Result<(), Fault> {
        let mut states = c.engine().video_states();
        for l in l {
            for s in [&mut l.key, &mut l.app_secret] {
                if !s.is_empty() {
                    *s = HIDDEN.into();
                }
            }
            if vault::locked(&l.address) {
                l.address.clear();
            }
            usual_quality(l);
            l.status = "off".into();
            if let Some(s) = states.remove(&l.id.to_string()).filter(|_| l.is_enabled) {
                (l.status, l.since, l.instead) = (s.status.name().into(), Some(s.since), s.instead.into());
                l.error = explain_video(&s.error).map(|m| m.pack()).unwrap_or_default();
                (l.viewers, l.uncounted) = c.app.watching("live", l.id);
            }
        }
        Ok(())
    }
}

async fn video(c: Ctx) -> Answer {
    let e = c.engine();
    let lives = c.app.db.all::<LiveVideo>("WHERE station_id = $1 ORDER BY id", &[&c.st.id]).await?;
    let page = e.video_states().remove("page").map(|s| json!(s));
    c.json(&json!({"shared": platforms::shared_videos(&lives), "settings": c.st.video, "platforms": &*platforms::PLATFORMS, "qualities": platforms::QUALITIES,
        "page": page.unwrap_or_else(|| json!({"status": "", "since": base::Time::ZERO})), "late": e.video_late(), "tv": e.tv_is_on()}))
}

async fn change(c: Ctx) -> Answer {
    let mut st = (*c.st).clone();
    let before = to_map(&st);
    patch_value(&mut st.video, c.change().await?)?;
    let v = &mut st.video;
    v.layouts = layout::clean(std::mem::take(&mut v.layouts));
    for (q, frames) in [(&mut v.page_quality, &mut v.page_frames), (&mut v.show_quality, &mut v.show_frames)] {
        if !page_quality(q) {
            *q = "720".into();
        }
        *frames = clean_frames(frames).into();
    }
    c.app.db.update(&mut st, &["video"]).await?;
    c.audit("update", "station", st.id, &st.name, diff(&before, &to_map(&st))).await;
    let e = c.engine();
    e.reload().await?;
    e.sync_video().await;
    e.refresh_video();
    c.json(&st.video)
}

async fn preview(c: Ctx) -> Answer {
    let size = if c.q("shape") == "vertical" { Size::new(720, 1280) } else { Size::new(1280, 720) };
    let (look, card, _) = c.engine().video_scene().await;
    let b = tokio::task::spawn_blocking(move || film::preview(size, &look, &card).jpeg(88)).await.map_err(|_| bad("something_went_wrong"))?;
    c.set(CACHE_CONTROL, "no-store");
    c.text("image/jpeg", b)
}
