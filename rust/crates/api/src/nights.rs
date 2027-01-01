//! Events: what the station sets up, and what the public sees of it.

use crate::crud::{Resource, Then, register};
use crate::stations::Entry;
use crate::themes::safe_link;
use crate::{Answer, Ctx, Fault, Table, bad, images, missing, slow};
use data::{Event, PushSub, Station, Streamer, Time, Tx};
use http::header::CONTENT_DISPOSITION;
use radio::{App, can_station, either, nights, slug};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use std::time::Duration;

/// An event as the public sees it.
#[derive(Serialize)]
struct Page {
    id: i64,
    title: String,
    text: String,
    starts_at: Time,
    ends_at: Time,
    place: String,
    address: String,
    tickets: String,
    on_air: bool,
    canceled: bool,
    over: bool,
    art: String,
    /// False: the art is the one of the station.
    picture: bool,
    counted: bool,
    going: i64,
    /// Minutes before the start, while there is time to ask. 0: no reminder.
    remind: i64,
}

pub fn routes(r: &mut Table) {
    register::<Event>(r);
    r.on("POST", "/api/stations/{station}/agenda/{id}/art", "station:podcasts", "upload_the_picture_of_an_event", upload);
    r.public("GET", "/agenda", "the_events_that_are_coming", false, |c| async move {
        let sql = "WHERE station_id = $1 AND is_enabled AND ends_at > now() ORDER BY starts_at, id LIMIT 100";
        let l = c.app.db.all(sql, &[&c.st.id]).await?;
        c.json(&pages(&c, l).await?)
    });
    // One that is over keeps its page, which says so: its address may have been shared.
    r.public("GET", "/agenda/{id}", "an_event", false, |c| async move {
        let v = open(&c).await?;
        c.json(&pages(&c, vec![v]).await?[0])
    });
    r.public("GET", "/agenda/{id}/art.jpg", "picture_of_an_event", true, picture);
    r.public("GET", "/agenda/{id}/event.ics", "an_event_for_the_calendar", false, |c| async move {
        let v = open(&c).await?;
        let name = format!("inline; filename=\"{}.ics\"", either(&slug(&v.title), "event"));
        c.set(CONTENT_DISPOSITION, &name);
        c.text("text/calendar; charset=utf-8", nights::calendar(&c.st, &v, &c.app.url(&address(&c.st, v.id))))
    });
    r.public("POST", "/agenda/{id}/going", "say_that_you_will_be_there_or_not", false, going);
}

fn art(st: &Station, v: &Event) -> String {
    format!("/api/public/{}/agenda/{}/art.jpg?v={}", st.short_name, v.id, v.art_at)
}

fn address(st: &Station, id: i64) -> String {
    format!("/{}/event/{id}", st.short_name)
}

async fn pages(c: &Ctx, mut l: Vec<Event>) -> Result<Vec<Page>, Fault> {
    c.app.count_going(&mut l).await?;
    let now = Time::now();
    let page = |v: Event| Page {
        id: v.id,
        art: art(&c.st, &v),
        over: v.ends_at <= now,
        picture: v.art_at > 0,
        going: if v.counted { v.going } else { 0 },
        remind: if v.can_remind(now) { v.remind } else { 0 },
        title: v.title,
        text: v.text,
        starts_at: v.starts_at,
        ends_at: v.ends_at,
        place: v.place,
        address: v.address,
        tickets: v.tickets,
        on_air: v.on_air,
        canceled: v.canceled,
        counted: v.counted,
    };
    Ok(l.into_iter().map(page).collect())
}

impl Resource for Event {
    const PATH: &'static str = "agenda";
    const PERM: &'static str = "podcasts";
    const CLASS: &'static str = "event";

    fn name(&self) -> String {
        self.title.clone()
    }

    async fn defaults(_: &Ctx, v: &mut Self) -> Result<(), Fault> {
        (v.is_enabled, v.created_at) = (true, Time::now());
        Ok(())
    }

    async fn check(c: &Ctx, old: Option<&Self>, v: &mut Self) -> Result<(), Fault> {
        if let Some(o) = old {
            (v.art_at, v.reminded_at, v.went) = (o.art_at, o.reminded_at, o.went);
        }
        nights::check(v)?;
        v.tickets = v.tickets.trim().into();
        if !safe_link(&v.tickets) {
            return Err(bad("a_link_must_start_with_https"));
        }
        let Some(dj) = v.streamer_id else { return Ok(()) };
        let same = old.is_some_and(|o| o.streamer_id == Some(dj) && o.starts_at == v.starts_at && o.ends_at == v.ends_at);
        if !same && !can_station(c.me(), c.st.id, "streamers") {
            return Err(bad("only_who_manages_the_djs_gives_them_a_time")); // it lets them go live at that time
        }
        if c.app.db.count::<Streamer>("WHERE station_id = $1 AND id = $2", &[&c.st.id, &dj]).await? == 0 {
            return Err(bad("the_dj_is_not_there_any_more"));
        }
        Ok(())
    }

    async fn saved(c: &Ctx, tx: &Tx, _: Option<&Self>, v: &mut Self) -> Result<(), Fault> {
        Ok(nights::give_slot(tx, v, &c.zone()).await?)
    }

    async fn leaving(c: &Ctx, v: &Self) -> Then {
        let _ = c.app.db.run("DELETE FROM schedule_items WHERE event_id = $1", &[&v.id]).await;
        None
    }

    async fn after(c: &Ctx, old: Option<&Self>, v: Option<&Self>) {
        match (old, v) {
            (Some(o), None) => _ = c.app.drop_event(o.id).await,
            (Some(o), Some(v)) if v.canceled && !o.canceled => c.app.event_canceled(v.clone()),
            (Some(o), Some(v)) if o.canceled || o.starts_at != v.starts_at || o.place != v.place => c.app.event_moved(v.clone()),
            _ => {}
        }
        c.app.events_changed();
    }

    async fn show(c: &Ctx, l: &mut [Self]) -> Result<(), Fault> {
        c.app.count_going(l).await?;
        let now = Time::now();
        for v in l {
            v.art = art(&c.st, v);
            if v.remind > 0 && v.ends_at > now {
                v.followers = c.app.db.count::<PushSub>("WHERE station_id = $1 AND events @> to_jsonb($2::int8)", &[&c.st.id, &v.id]).await?;
            }
        }
        Ok(())
    }
}

async fn upload(c: Ctx) -> Answer {
    let mut v: Event = c.own().await?;
    c.app.save_image(&c.picture_in().await?, &c.app.event_art(v.id), 1600).await?;
    v.art_at = Time::now().unix();
    c.app.db.update(&mut v, &["art_at"]).await?;
    c.ok()
}

/// The events on air, for the schedule.
pub async fn entries(c: &Ctx, from: Time, to: Time, all: bool) -> Result<Vec<Entry>, Fault> {
    let only = if all { "" } else { "AND is_enabled" };
    let sql = format!("WHERE station_id = $1 AND on_air AND NOT canceled AND ends_at > $2 AND starts_at < $3 {only} ORDER BY starts_at");
    let (zone, l) = (c.zone(), c.app.db.all::<Event>(&sql, &[&c.st.id, &from, &to]).await?);
    let wall = |t| base::time::OnWall(t, zone.clone());
    let entry = |v: Event| Entry { kind: "event", id: v.id, title: v.title, start: wall(v.starts_at), end: wall(v.ends_at), enabled: v.is_enabled, ..Default::default() };
    Ok(l.into_iter().map(entry).collect())
}

// ---------------------------------------------------------------- public page

pub async fn public_event(app: &App, station: i64, id: i64) -> Result<Option<Event>, Fault> {
    Ok(app.db.one("WHERE station_id = $1 AND is_enabled AND id = $2", &[&station, &id]).await?)
}

async fn open(c: &Ctx) -> Result<Event, Fault> {
    public_event(&c.app, c.st.id, c.id("id")).await?.ok_or_else(missing)
}

async fn picture(c: Ctx) -> Answer {
    if let Ok(v) = open(&c).await
        && v.art_at > 0
        && let Some(r) = images::image(&c, &c.app.event_art(v.id)).await
    {
        return Ok(r);
    }
    images::default(&c).await
}

/// A browser that says yes gets a key, which is how it can take it back. Nothing else is known about who it is.
async fn going(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        key: String,
        on: bool,
    }
    let i: In = c.json_in().await?;
    let may = |what: &str, most, minutes: u64| c.s.limit.allow(&format!("{what}|{}", c.net()), most, Duration::from_secs(minutes * 60));
    if !may("going", 60, 10) || i.on && i.key.is_empty() && !may("going-new", 30, 60) {
        return Err(slow());
    }
    let mut v = open(&c).await?;
    if !v.counted {
        return Err(missing());
    }
    if i.on && (v.canceled || v.ends_at <= Time::now()) {
        return Err(bad("this_event_is_over"));
    }
    let key = c.app.goes(&v, &i.key, i.on).await?;
    c.app.count_going(std::slice::from_mut(&mut v)).await?;
    c.json(&json!({"key": key, "on": i.on, "going": v.going}))
}

/// What the page of an event says when its link is shared: name, text, picture, and the description for the search engines.
pub fn preview(app: &App, st: &Station, v: &Event) -> (String, String, String, Value) {
    let zone = app.engine(st.id).zone();
    let mut text = nights::line(v, &app.settings().locale, &zone, None);
    if !v.text.is_empty() {
        text += &format!(". {}", v.text);
    }
    (format!("{}, {}", v.title, st.name), text, app.url(&art(st, v)), about(app, st, v))
}

/// Describes an event to the search engines, in the words of schema.org.
fn about(app: &App, st: &Station, v: &Event) -> Value {
    let (zone, home) = (app.engine(st.id).zone(), app.url(&format!("/{}", st.short_name)));
    let wall = |t| base::time::OnWall(t, zone.clone());
    let mut m = json!({"@context": "https://schema.org", "@type": "Event", "name": v.title, "url": app.url(&address(st, v.id)),
        "startDate": wall(v.starts_at), "endDate": wall(v.ends_at), "image": [app.url(&art(st, v))],
        "eventStatus": if v.canceled { "https://schema.org/EventCancelled" } else { "https://schema.org/EventScheduled" },
        "organizer": {"@type": "Organization", "name": st.name, "url": home}});
    if !v.text.is_empty() {
        m["description"] = v.text.clone().into();
    }
    let here = json!({"@type": "VirtualLocation", "url": home});
    let there = json!({"@type": "Place", "name": either(&v.place, &v.address), "address": either(&v.address, &v.place)});
    let (at, how) = match (!v.place.is_empty() || !v.address.is_empty(), v.on_air) {
        (true, true) => (json!([there, here]), "Mixed"),
        (true, false) => (there, "Offline"),
        (false, true) => (here, "Online"),
        _ => (Value::Null, ""),
    };
    if !how.is_empty() {
        m["location"] = at;
        m["eventAttendanceMode"] = format!("https://schema.org/{how}EventAttendanceMode").into();
    }
    if v.tickets.starts_with("http") {
        m["offers"] = json!({"@type": "Offer", "url": v.tickets});
    }
    m
}
