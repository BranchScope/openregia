//! Covers, logos and photos.

use crate::themes::{color, picture_id};
use crate::web::escape;
use crate::{Answer, Ctx, Response, full, missing};
use data::Media;
use http::header::{CACHE_CONTROL, CONTENT_SECURITY_POLICY, CONTENT_TYPE, HeaderValue};
use radio::BRANDS;
use std::path::Path;

/// A picture, if there is one. Those with a version in their address never change.
pub async fn image(c: &Ctx, p: &Path) -> Option<Response> {
    let kind = crate::send::kind_of(&p.to_string_lossy()).unwrap_or("image/jpeg");
    let mut r = crate::send::file(&c.head.headers, p, kind).await.ok()?;
    let long = if c.q("v").is_empty() { "public, max-age=60" } else { "public, max-age=2592000" };
    r.headers_mut().insert(CACHE_CONTROL, HeaderValue::from_static(long));
    Some(r)
}

pub async fn song(c: Ctx) -> Answer {
    let id = c.piece("id").trim_end_matches(".jpg").to_string();
    if id != "default" {
        let m = c.app.db.one::<Media>("WHERE storage_id = $1 AND unique_id = $2", &[&c.st.media_storage_id, &id]).await?;
        if m.is_some_and(|m| m.art_at > 0)
            && let Some(r) = image(&c, &c.app.media_art(&id)).await
        {
            return Ok(r);
        }
    }
    default(&c).await
}

pub async fn brand(c: Ctx) -> Answer {
    let k = c.piece("kind");
    if BRANDS.contains(&k)
        && let Some(r) = image(&c, &c.app.brand_path(&c.st, k)).await
    {
        return Ok(r);
    }
    if k == "logo" { default(&c).await } else { Err(missing()) }
}

pub async fn picture(c: Ctx) -> Answer {
    let id = c.piece("id");
    let r = if picture_id(id) { image(&c, &c.app.picture_path(c.st.id, id)).await } else { None };
    r.ok_or_else(missing)
}

pub async fn streamer(c: Ctx) -> Answer {
    let id: Option<i64> = c.app.db.value("SELECT id FROM streamers WHERE station_id = $1 AND id = $2", &[&c.st.id, &c.id("id")]).await?;
    if let Some(id) = id
        && let Some(r) = image(&c, &c.app.path("art/streamer").join(format!("{id}.jpg"))).await
    {
        return Ok(r);
    }
    default(&c).await
}

/// The cover of the station, or one drawn in its color.
pub async fn default(c: &Ctx) -> Answer {
    let b = &c.st.branding;
    if !b.default_art.is_empty()
        && let Some(r) = image(c, &c.app.brand_path(&c.st, "default_art")).await
    {
        return Ok(r);
    }
    let letters: String = c.st.name.split_whitespace().filter_map(|w| w.chars().next()).filter(|l| l.is_alphanumeric()).flat_map(char::to_uppercase).take(2).collect();
    let fill = if color(&b.accent) { &b.accent } else { "#e4572e" };
    let svg = format!(
        r##"<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 600 600"><rect width="600" height="600" fill="{fill}"/><g fill="none" stroke="#fff" stroke-opacity=".22" stroke-width="26"><circle cx="0" cy="600" r="180"/><circle cx="0" cy="600" r="290"/><circle cx="0" cy="600" r="400"/><circle cx="0" cy="600" r="510"/></g><text x="548" y="236" text-anchor="end" font-family="system-ui,Segoe UI,Helvetica,Arial,sans-serif" font-size="210" font-weight="800" letter-spacing="-8" fill="#fff">{}</text></svg>"##,
        escape(&letters)
    );
    let mut r = Response::new(full(svg));
    for (k, v) in [(CONTENT_TYPE, "image/svg+xml"), (CACHE_CONTROL, "public, max-age=300"), (CONTENT_SECURITY_POLICY, "default-src 'none'; style-src 'unsafe-inline'")] {
        r.headers_mut().insert(k, HeaderValue::from_static(v));
    }
    Ok(r)
}
