//! List, detail, create, update and delete for the things of a station, with permissions, checks and activity log.

use crate::ctx::{Answer, Ctx, diff, patch, to_map};
use crate::{Fault, Table};
use base::note;
use data::{Record, ScheduleItem, Tx};
use futures_util::future::BoxFuture;
use radio::{Error, can_station};
use serde::Serialize;

/// What somebody does after something was deleted.
pub type Then = Option<BoxFuture<'static, ()>>;

pub trait Resource: Record + Serialize + Clone + Default + 'static {
    const PATH: &'static str;
    /// Who may change it. Whoever sees the station sees it too.
    const PERM: &'static str;
    const CLASS: &'static str;

    fn name(&self) -> String;

    fn defaults(_c: &Ctx, _v: &mut Self) -> impl Future<Output = Result<(), Fault>> + Send {
        async { Ok(()) }
    }

    /// Checks what somebody wrote.
    fn check(_c: &Ctx, _old: Option<&Self>, _v: &mut Self) -> impl Future<Output = Result<(), Fault>> + Send {
        async { Ok(()) }
    }

    /// Together with the change: all or nothing.
    fn saved(_c: &Ctx, _tx: &Tx, _old: Option<&Self>, _v: &mut Self) -> impl Future<Output = Result<(), Fault>> + Send {
        async { Ok(()) }
    }

    /// Without an old one it was created, without a new one it was deleted.
    fn after(_c: &Ctx, _old: Option<&Self>, _v: Option<&Self>) -> impl Future<Output = ()> + Send {
        async {}
    }

    /// Before deleting: an error leaves everything as it is.
    fn parting(_c: &Ctx, _v: &Self) -> impl Future<Output = Result<(), Fault>> + Send {
        async { Ok(()) }
    }

    /// Before deleting. It gives back what to do afterwards.
    fn leaving(_c: &Ctx, _v: &Self) -> impl Future<Output = Then> + Send {
        async { None }
    }

    /// Adds what is worked out each time.
    fn show(_c: &Ctx, _l: &mut [Self]) -> impl Future<Output = Result<(), Fault>> + Send {
        async { Ok(()) }
    }

    /// Takes away what people who may not change it must not read.
    fn hide(&mut self) {}

    /// Reads what goes with it and is kept elsewhere, before it is changed.
    fn fill(_c: &Ctx, _l: &mut [Self]) -> impl Future<Output = Result<(), Fault>> + Send {
        async { Ok(()) }
    }
}

pub fn register<T: Resource>(r: &mut Table) {
    let (base, item) = (format!("/api/stations/{{station}}/{}", T::PATH), note(T::CLASS, &[]));
    let (one, change) = (format!("{base}/{{id}}"), format!("station:{}", T::PERM));
    let what = |id: &str| note(id, &[("item", &item)]);
    r.on("GET", &base, "station:view", &what("list_item"), list::<T>);
    r.on("GET", &one, "station:view", &what("details_item"), get::<T>);
    r.on("POST", &base, &change, &what("create_item"), create::<T>);
    r.on("PUT", &one, &change, &what("edit_item"), edit::<T>);
    r.on("DELETE", &one, &change, &what("delete_item"), remove::<T>);
}

pub async fn find<T: Resource>(c: &Ctx) -> Result<T, Fault> {
    let mut l = c.app.db.all::<T>("WHERE station_id = $1 AND id = $2", &[&c.st.id, &c.id("id")]).await?;
    T::fill(c, &mut l).await?;
    Ok(l.pop().ok_or(Error::Missing)?)
}

async fn list<T: Resource>(c: Ctx) -> Answer {
    let mut l = c.app.db.all::<T>("WHERE station_id = $1 ORDER BY id", &[&c.st.id]).await?;
    T::fill(&c, &mut l).await?;
    ready(&c, &mut l).await?;
    c.json(&l)
}

async fn get<T: Resource>(c: Ctx) -> Answer {
    let v = find::<T>(&c).await?;
    c.json(&shown(&c, v).await?)
}

/// What somebody is about to read.
async fn ready<T: Resource>(c: &Ctx, l: &mut [T]) -> Result<(), Fault> {
    T::show(c, l).await?;
    if !can_station(c.me(), c.st.id, T::PERM) {
        l.iter_mut().for_each(T::hide);
    }
    Ok(())
}

pub async fn shown<T: Resource>(c: &Ctx, v: T) -> Result<T, Fault> {
    let mut l = [v];
    ready(c, &mut l).await?;
    let [v] = l;
    Ok(v)
}

async fn create<T: Resource>(c: Ctx) -> Answer {
    let mut v = T::default();
    T::defaults(&c, &mut v).await?;
    patch(&mut v, c.change().await?)?;
    v.set_station(c.st.id);
    save(&c, None, &mut v).await?;
    c.audit("create", T::CLASS, v.row_id(), &v.name(), Default::default()).await;
    T::after(&c, None, Some(&v)).await;
    c.created(&shown(&c, v).await?)
}

async fn edit<T: Resource>(c: Ctx) -> Answer {
    let mut v = find::<T>(&c).await?;
    let (old, before) = (v.clone(), to_map(&v));
    patch(&mut v, c.change().await?)?;
    save(&c, Some(&old), &mut v).await?;
    let mut changes = diff(&before, &to_map(&v));
    changes.retain(|k, _| !T::DERIVED.contains(&&**k));
    c.audit("update", T::CLASS, v.row_id(), &v.name(), changes).await;
    T::after(&c, Some(&old), Some(&v)).await;
    c.json(&shown(&c, v).await?)
}

async fn remove<T: Resource>(c: Ctx) -> Answer {
    let v = find::<T>(&c).await?;
    T::parting(&c, &v).await?;
    let then = T::leaving(&c, &v).await;
    c.app.db.delete::<T>(v.row_id()).await?;
    if let Some(f) = then {
        f.await;
    }
    c.audit("delete", T::CLASS, v.row_id(), &v.name(), Default::default()).await;
    T::after(&c, Some(&v), None).await;
    c.ok()
}

/// Checks what somebody wrote, and keeps it all or nothing.
async fn save<T: Resource>(c: &Ctx, old: Option<&T>, v: &mut T) -> Result<(), Fault> {
    T::check(c, old, v).await?;
    let tx = c.app.db.begin().await?;
    tx.save(v).await?;
    T::saved(c, &tx, old, v).await?;
    Ok(tx.commit().await?)
}

/// Replaces the time slots of a playlist or of a DJ. Those of the events stay: they change with the event.
pub async fn save_schedule(tx: &Tx, playlist: Option<i64>, streamer: Option<i64>, items: &mut [ScheduleItem]) -> Result<(), Fault> {
    tx.run("DELETE FROM schedule_items WHERE (playlist_id = $1 OR streamer_id = $2) AND event_id IS NULL", &[&playlist, &streamer]).await?;
    for i in items {
        (i.id, i.playlist_id, i.streamer_id) = (0, playlist, streamer);
        tx.insert(i).await?;
    }
    Ok(())
}

pub fn check_schedule(items: &[ScheduleItem]) -> Result<(), Fault> {
    for (i, s) in items.iter().enumerate() {
        let wrong = |id: &str| Err(crate::bad_with(base::err(id, &[("n", &(i + 1))])));
        if [s.start_time, s.end_time].iter().any(|t| *t < 0 || t / 100 > 23 || t % 100 > 59) {
            return wrong("invalid_time_in_time_slot_n");
        }
        if s.days.iter().any(|d| !(1..=7).contains(d)) {
            return wrong("invalid_day_in_time_slot_n");
        }
        if !s.start_date.is_empty() && !s.end_date.is_empty() && s.end_date < s.start_date {
            return wrong("in_time_slot_n_the_end");
        }
    }
    Ok(())
}
