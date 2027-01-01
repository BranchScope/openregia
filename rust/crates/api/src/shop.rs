//! The shop of the community, for the pages.

use crate::{Table, bad};
use bytes::Bytes;
use http::header::CACHE_CONTROL;
use radio::{Error, is_super};
use serde_json::json;

pub fn routes(r: &mut Table) {
    r.on("GET", "/api/shop", "user", "what_is_in_the_shop_of_the", |c| async move {
        let l = c.app.shop(c.q("again") == "1").await?;
        // Extensions are for administrators: for the others they are not there.
        let all = is_super(c.me());
        c.json(&l.iter().filter(|x| all || x.kind != "extension").collect::<Vec<_>>())
    });
    r.on("GET", "/api/shop/{kind}/{name}", "user", "a_theme_a_layout_or_an_automation", |c| async move {
        let x = c.app.shop_item(&format!("{}/{}", c.piece("kind"), c.piece("name"))).await?;
        c.json(&c.app.shop_paper(&x).await?)
    });
    r.on("GET", "/api/shop/{kind}/{name}/preview", "user", "preview_of_something_in_the_shop", |c| async move {
        let x = c.app.shop_item(&format!("{}/{}", c.piece("kind"), c.piece("name"))).await?;
        // A jingle is its own preview.
        let f = x.preview.or_else(|| (x.kind == "jingle").then_some(x.file)).filter(|f| f.size <= 4 << 20).ok_or(Error::Missing)?;
        let kind = match f.path.rsplit_once('.').map(|(_, e)| e) {
            Some("webp") => "image/webp",
            Some("png") => "image/png",
            Some("jpg") => "image/jpeg",
            Some("mp3") => "audio/mpeg",
            Some("ogg") => "audio/ogg",
            Some("flac") => "audio/flac",
            _ => return Err(Error::Missing.into()),
        };
        let got = c.app.shop_file(&f).await?;
        c.set(CACHE_CONTROL, "private, max-age=86400");
        c.text(kind, Bytes::from(tokio::fs::read(&got.0).await?))
    });
    r.on("POST", "/api/stations/{station}/shop/jingle/{name}", "station:media", "put_a_jingle_of_the_shop_among", |c| async move {
        let x = c.app.shop_item(&format!("jingle/{}", c.piece("name"))).await?;
        let m = c.app.shop_jingle(c.st.media_storage_id, &x).await?;
        c.audit("create", "track", m.id, &m.path, Default::default()).await;
        c.created(&m)
    });
    r.on("POST", "/api/shop/extension/{name}", "super", "install_an_extension_of_the_shop", |c| async move {
        let x = c.app.shop_item(&format!("extension/{}", c.piece("name"))).await?;
        if x.kind != "extension" {
            return Err(bad("this_is_not_an_extension"));
        }
        let f = c.app.shop_file(&x.file).await?;
        let x = c.app.install_extension(&f.0, c.me().id).await?;
        c.audit("create", "extension", x.id, &format!("{} {}", x.about.name, x.about.version), Default::default()).await;
        c.created(&json!({"id": x.id}))
    });
}
