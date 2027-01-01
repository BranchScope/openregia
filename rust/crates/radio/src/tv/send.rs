//! The TV on the platforms: they receive the same pieces as everybody else, so it costs no encoding.

use super::{Aired, LEAD, folder, pieces};
use crate::engine::Engine;
use crate::platforms::{self, Platform, address, platform};
use crate::{Result, refuse};
use data::{LiveVideo, Time};
use film::{Quality, Size};
use std::collections::HashMap;
use std::path::PathBuf;
use std::sync::{Arc, Mutex, Weak};
use video::{Output, Piece, Push, Reel, Source, State, To};

/// What `LiveVideo::source` says for the TV.
pub const TV: &str = "tv";

/// The connections, by the number of their live.
#[derive(Default)]
pub(super) struct Sent {
    on: Mutex<HashMap<String, Arc<Push>>>,
    leaving: Mutex<HashMap<String, Arc<Push>>>,
}

struct Channel(Weak<Engine>);

impl Reel for Channel {
    fn next(&self, after: Option<i64>) -> Option<Piece> {
        let e = self.0.upgrade()?;
        let air = e.tv.air.lock().unwrap();
        next(air.as_deref()?, after, Time::now(), folder(&e.app, e.id))
    }
}

fn next(air: &[Aired], after: Option<i64>, now: Time, dir: PathBuf) -> Option<Piece> {
    let l = pieces(air, now.plus(LEAD));
    let p = l.into_iter().find(|p| after.map_or(p.at.plus(p.seconds) > now, |n| p.number > n))?;
    let f = &air[p.i].film;
    let at = f.at[0].get(p.k..p.k + 2)?;
    Some(Piece { n: p.number, at: p.at, kind: f.look.clone(), file: dir.join(&f.key).join(files::COPIES[0]), from: at[0], len: at[1] - at[0] })
}

/// What a video of the TV weighs.
fn quality(lines: i64, frames: i64) -> Quality {
    let (video, audio) = (files::weight(lines) as u32, files::SOUND as u32);
    Quality { size: Size::new((lines * 16 / 9) as i32, lines as i32), video, audio, frames: frames as u32, seconds: true, ..Default::default() }
}

/// Whether a platform takes the TV as it is.
fn takes(p: &Platform, lines: i64) -> bool {
    p.takes(&lines.to_string()).is_some_and(|q| q.video as i64 >= files::weight(lines))
}

impl Engine {
    /// Puts in order a live that receives the TV.
    pub async fn check_tv_live(&self, l: &mut LiveVideo) -> Result<()> {
        if l.source != TV {
            l.source.clear();
            return Ok(());
        }
        let lines = self.tv_shelf().await.map_or(720, |s| s.set.quality);
        let Some(p) = platform(&l.platform) else { refuse!("unknown_platform") };
        if !takes(p, lines) {
            refuse!("this_platform_takes_less_than_the_tv", "name" = p.name);
        }
        (l.quality, l.shape) = (lines.to_string(), "horizontal".into());
        l.frames.clear();
        l.codec.clear(); // the pieces are in H.264
        l.together.clear();
        platforms::usual_quality(l);
        Ok(())
    }

    /// Starts and stops the connections, as the channel and the settings want.
    pub(crate) async fn send_tv(self: &Arc<Self>) {
        let want = self.tv_outputs().await;
        let (mut on, mut leaving) = (self.tv.sent.on.lock().unwrap(), self.tv.sent.leaving.lock().unwrap());
        leaving.retain(|_, p| !p.left());
        let gone: Vec<String> = on.iter().filter(|(_, p)| !want.contains(&p.out)).map(|(id, _)| id.clone()).collect();
        for id in gone {
            let p = on.remove(&id).expect("it was there");
            p.close();
            leaving.insert(id, p);
        }
        for o in want {
            if !on.contains_key(&o.id) {
                let (id, before) = (o.id.clone(), leaving.get(&o.id).cloned());
                on.insert(id, Push::new(o, Source::Ready(Arc::new(Channel(Arc::downgrade(self)))), before, video::LONGEST));
            }
        }
    }

    async fn tv_outputs(&self) -> Vec<Output> {
        let now = Time::now();
        let showing = || self.tv.air.lock().unwrap().as_deref().and_then(|a| next(a, None, now, PathBuf::new())).is_some();
        if self.app.may_leave().is_err() || self.st().limits.no_lives || !showing() {
            return vec![];
        }
        let Some(s) = self.tv_shelf().await else { return vec![] };
        let q = quality(s.set.quality, s.set.frames);
        let all = self.lives().await.into_iter().filter(|l| l.source == TV);
        all.filter_map(|l| {
            let p = platform(&l.platform)?;
            Some(Output { id: l.id.to_string(), quality: q, to: To::Platform(address(p, &l)), secret: l.key })
        })
        .collect()
    }

    /// Ends them all, and waits until the platforms have heard it.
    pub(crate) async fn stop_tv(&self) {
        let l: Vec<Arc<Push>> = self.tv.sent.on.lock().unwrap().drain().map(|(_, p)| p).collect();
        if l.is_empty() {
            return;
        }
        l.iter().for_each(|p| p.close());
        let _ = tokio::task::spawn_blocking(move || l.iter().for_each(|p| p.gone())).await;
    }

    pub(crate) fn tv_states(&self) -> HashMap<String, State> {
        self.tv.sent.on.lock().unwrap().iter().map(|(id, p)| (id.clone(), p.state())).collect()
    }

    pub(crate) fn tv_flows(&self) -> HashMap<String, video::Flow> {
        self.tv.sent.on.lock().unwrap().iter().map(|(id, p)| (id.clone(), p.flow())).collect()
    }
}
