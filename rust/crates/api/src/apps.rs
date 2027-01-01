//! The phone app of a station: its look, its files, and where people get it.

use crate::{Answer, Ctx, Fault, Response, Table, bad, full, missing};
use data::StationApp;
use http::header::{CACHE_CONTROL, CONTENT_DISPOSITION, CONTENT_TYPE, HeaderValue};
use radio::{App, clip};
use serde_json::{Map, Value, json};

const BASE: &str = "/api/stations/{station}/app";

pub fn routes(r: &mut Table) {
    let at = |s: &str| format!("{BASE}{s}");
    r.on("GET", BASE, "station:profile", "the_app_of_the_station", |c| async move { overview(&c).await });
    r.on("PUT", BASE, "station:profile", "make_or_change_the_app", change);
    r.on("DELETE", BASE, "station:profile", "delete_the_app_and_its_key", delete);
    r.on("GET", &at("/icon"), "station:profile", "the_icon_of_the_app", |c| async move {
        let a = c.app.station_app(&c.st).await?.unwrap_or_else(|| c.app.usual_app(&c.st));
        icon(&c, &a).await
    });
    r.on("GET", &at("/android.aab"), "station:profile", "the_app_for_google_play", |c| async move { built(&c, "aab", "application/octet-stream", "aab").await });
    r.on("GET", &at("/iphone.zip"), "station:profile", "the_project_of_the_iphone_app", |c| async move { built(&c, "ios", "application/zip", "zip").await });
    r.public("GET", "/app", "where_to_get_the_app", false, |c| async move {
        let a = public(&c).await?;
        let size = tokio::fs::metadata(c.app.apk(&c.st, &a).await?).await?.len();
        c.json(&json!({"name": a.name, "version": a.version, "code": a.code, "size": size, "play_url": a.play_url, "apple_url": a.apple_url}))
    });
    r.public("GET", "/app/icon", "the_icon_of_the_app", false, |c| async move { icon(&c, &public(&c).await?).await });
    r.public("GET", "/app/android.apk", "the_app_for_android", false, |c| async move {
        let a = public(&c).await?;
        let r = crate::send::file(&c.head.headers, &c.app.apk(&c.st, &a).await?, "application/vnd.android.package-archive").await?;
        Ok(named(&c, r, "apk"))
    });
}

async fn public(c: &Ctx) -> Result<StationApp, Fault> {
    c.app.station_app(&c.st).await?.filter(|a| a.is_enabled).ok_or_else(missing)
}

fn named(c: &Ctx, mut r: Response, ext: &str) -> Response {
    let name = format!("attachment; filename=\"{}.{ext}\"", c.st.short_name);
    r.headers_mut().insert(CONTENT_DISPOSITION, HeaderValue::from_str(&name).unwrap_or(HeaderValue::from_static("attachment")));
    r
}

async fn built(c: &Ctx, kind: &'static str, mime: &'static str, ext: &str) -> Answer {
    let a = c.app.station_app(&c.st).await?.ok_or_else(missing)?;
    let mut r = Response::new(full(c.app.make_app(&c.st, &a, kind).await?));
    r.headers_mut().insert(CONTENT_TYPE, HeaderValue::from_static(mime));
    r.headers_mut().insert(CACHE_CONTROL, HeaderValue::from_static("no-store"));
    Ok(named(c, r, ext))
}

async fn icon(c: &Ctx, a: &StationApp) -> Answer {
    let mut r = Response::new(full(c.app.app_icons(&c.st, a).await?.whole));
    r.headers_mut().insert(CONTENT_TYPE, HeaderValue::from_static("image/png"));
    r.headers_mut().insert(CACHE_CONTROL, HeaderValue::from_static(if c.q("v").is_empty() { "no-store" } else { "public, max-age=2592000" }));
    Ok(r)
}

async fn overview(c: &Ctx) -> Answer {
    let a = c.app.station_app(&c.st).await?;
    let there = a.is_some();
    let a = a.unwrap_or_else(|| c.app.usual_app(&c.st));
    let address = c.app.app_address(&c.st);
    c.json(&json!({"app": a, "there": there, "address": address, "safe": address.starts_with("https://"),
        "page": format!("{address}/{}/app", c.st.short_name), "fingerprint": if there { c.app.app_fingerprint(&a) } else { String::new() }}))
}

async fn change(c: Ctx) -> Answer {
    let was = c.app.station_app(&c.st).await?;
    let new = was.is_none();
    let was = was.unwrap_or_else(|| c.app.usual_app(&c.st));
    let mut all = serde_json::to_value(&was)?;
    all.as_object_mut().expect("a struct").extend(c.change().await?);
    let mut a: StationApp = data::loose(all).map_err(|_| bad("invalid_data"))?;
    (a.id, a.station_id, a.version, a.code) = (was.id, c.st.id, was.version, was.code);
    (a.made, a.private_key, a.certificate) = (was.made, was.private_key, was.certificate);
    a.name = clip(a.name.trim(), 30).into();
    a.package = a.package.trim().into();
    App::good_app(&a)?;
    if c.app.app_address(&c.st).is_empty() {
        return Err(bad("first_write_the_public_address_for_the_app"));
    }
    if !a.color.is_empty() && !crate::rules::is_color(&a.color) {
        return Err(bad("the_color_must"));
    }
    for u in [&mut a.play_url, &mut a.apple_url] {
        *u = u.trim().into();
        if !u.is_empty() && !u.starts_with("https://") {
            return Err(bad("this_address_must_start_with_https"));
        }
    }
    if a.package != was.package {
        (a.private_key, a.certificate) = Default::default(); // another app, with its own key
    }
    c.app.app_key(&mut a).await?;
    c.app.db.save(&mut a).await?;
    c.audit(if new { "create" } else { "edit" }, "app", a.id, &a.name, Map::new()).await;
    overview(&c).await
}

async fn delete(c: Ctx) -> Answer {
    let a = c.app.station_app(&c.st).await?.ok_or_else(missing)?;
    c.app.db.delete::<StationApp>(a.id).await?;
    c.audit("delete", "app", a.id, &a.name, Map::<String, Value>::new()).await;
    c.ok()
}
