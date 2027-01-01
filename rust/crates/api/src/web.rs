//! The files of the interface; any other address opens the application.

use crate::rules::{ANY_SCRIPT, page_rules};
use crate::{Answer, Ctx, Response, Server, auth, host, plain, public, send};
use data::Show;
use http::HeaderMap;
use http::header::*;
use http::request::Parts;
use radio::html;
use regex::Regex;
use serde_json::{Map, Value, json};
use std::sync::LazyLock;

/// Takes out of an address everything that would lead outside the folder of the pages.
fn clean(p: &str) -> String {
    let mut out: Vec<&str> = vec![];
    let p = p.replace('\\', "/");
    for x in p.split('/') {
        match x {
            "" | "." => {}
            ".." => drop(out.pop()),
            x => out.push(x),
        }
    }
    format!("/{}", out.join("/"))
}

/// Whether a browser can open a kind of compression.
pub(crate) fn accepts(h: &HeaderMap, name: &str) -> bool {
    let all = h.get(ACCEPT_ENCODING).and_then(|v| v.to_str().ok()).unwrap_or_default();
    all.split(',')
        .map(|x| x.trim().split_once(';').unwrap_or((x.trim(), "")))
        .find(|(k, _)| k.trim() == name)
        .is_some_and(|(_, q)| q.is_empty() || !q.trim_matches([' ', 'q', '=', '0', '.']).is_empty())
}

/// JSON that can be put inside a page: nothing in it can close the tag it is in.
pub fn inside(v: &Value) -> String {
    v.to_string().replace('<', "\\u003c").replace('>', "\\u003e").replace('&', "\\u0026").replace('\u{2028}', "\\u2028").replace('\u{2029}', "\\u2029")
}

impl Server {
    pub(crate) async fn web(self: &std::sync::Arc<Self>, h: &Parts, path: &str, secure: bool) -> Response {
        static TITLE: LazyLock<Regex> = LazyLock::new(|| Regex::new("<title>.*?</title>").unwrap());
        let p = clean(&percent_encoding::percent_decode_str(path).decode_utf8_lossy());
        if p != "/" {
            if let Some(r) = self.web_file(h, &p).await {
                return r;
            }
            if p.starts_with("/assets/") && !radio::ext(&p).is_empty() {
                return send::not_found();
            }
        }
        if self.page.is_empty() {
            return plain(500, "The interface is not installed");
        }
        let app = &self.app;
        let seg: Vec<&str> = p.trim_matches('/').split('/').collect();
        if let [station, "podcast", id, "feed"] = seg[..] {
            return self.feed(h, station, id, secure).await;
        }
        // A private link says nothing of what it opens, and no search engine keeps it.
        let private = matches!(seg[..], [_, "month" | "sponsor", _]);
        let st = match seg[0] {
            "" => app.station_at(host(h)).or_else(|| self.main_station().filter(|_| app.settings().main_home)),
            name => self.station_by_name(name),
        };
        // The studio can be installed on a phone, as the page of the station can.
        let desk = seg.len() == 2 && seg[1] == "dj";
        let mut rules = None;
        let mut page = self.page.clone();
        let put = |page: &mut String, before: &str, what: String| {
            if let Some(i) = page.find(before) {
                page.insert_str(i, &what);
            }
        };
        if let Some(st) = st.filter(|s| !private && (s.enable_public_page || desk)) {
            // Shown when the link is shared.
            let base = format!("/api/public/{}", st.short_name);
            let mut text = if st.description.is_empty() { app.t("listen_to_station_online", &[("station", st.name.clone())]) } else { st.description.clone() };
            let (mut name, mut image, mut manifest) = (st.name.clone(), app.url(&format!("{base}/art/default")), format!("{base}/manifest.webmanifest"));
            if desk {
                name = app.t("studio_of_name", &[("name", st.name.clone())]);
                text = app.t("broadcast_from_your_browser_without_installing", &[]);
                manifest += "?dj=1";
            }
            if let [_, "show", n] = seg[..]
                && let Ok(id) = n.parse::<u32>()
                && let Ok(Some(s)) = app.db.one::<Show>("WHERE station_id = $1 AND is_enabled AND id = $2", &[&st.id, &(id as i64)]).await
            {
                name = format!("{}, {}", s.name, st.name);
                text = radio::either(&s.text, &text).into();
                image = app.url(&format!("{base}/shows/{id}/poster.jpg?shape=wide"));
                manifest += &format!("?show={id}");
            }
            let mut about = None;
            if let [_, "event", n] = seg[..]
                && st.enable_public_page
                && let Ok(id) = n.parse::<u32>()
                && let Ok(Some(v)) = crate::nights::public_event(app, st.id, id as i64).await
            {
                let what;
                (name, text, image, what) = crate::nights::preview(app, &st, &v);
                about = Some(format!("<script type=\"application/ld+json\">{}</script>", inside(&what)));
            }
            let (name, text, image, manifest) = (html(&name), html(&text), html(&image), html(&manifest));
            let tags = format!(
                "<title>{name}</title><meta name=\"description\" content=\"{text}\"><meta property=\"og:title\" content=\"{name}\"><meta property=\"og:description\" content=\"{text}\">\
                 <meta property=\"og:type\" content=\"music.radio_station\"><meta property=\"og:image\" content=\"{image}\"><link rel=\"manifest\" href=\"{manifest}\">{}",
                about.unwrap_or_default()
            );
            page = TITLE.replace(&page, regex::NoExpand(&tags)).into_owned();
            if !st.branding.public_js.is_empty() {
                // The administrator's own code runs in this page and in no other: see useExtras.
                rules = Some(page_rules(ANY_SCRIPT, secure, p.contains("/embed")));
                put(&mut page, "</head>", "<meta name=\"openregia-own-code\" content=\"yes\">".into());
            }
            if st.enable_public_page && st.is_enabled && !desk {
                // What the page would ask first: see first.ts. It comes before the script of index.html, which reads it.
                let mut first = Map::new();
                first.insert("/status".into(), auth::about(self, host(h)));
                first.insert(format!("/public/{}", st.short_name), public::station_page(self, &st).await.unwrap_or_default());
                page = page.replacen("<head>", &format!("<head><script type=\"application/json\" id=\"openregia-first\">{}</script>", inside(&Value::Object(first))), 1);
            }
        } else {
            page = TITLE.replace(&page, regex::NoExpand(&format!("<title>{}</title>", html(&app.settings().instance_name)))).into_owned();
        }
        put(&mut page, "</head>", format!("<meta name=\"openregia-build\" content=\"{}\">", html(&self.build)));
        let mut r = send::content(&h.headers, page, "text/html; charset=utf-8", None);
        r.headers_mut().insert(CACHE_CONTROL, HeaderValue::from_static("no-cache"));
        if private {
            r.headers_mut().insert("x-robots-tag", HeaderValue::from_static("noindex"));
        }
        if let Some(v) = rules.and_then(|r| HeaderValue::from_str(&r).ok()) {
            r.headers_mut().insert(CONTENT_SECURITY_POLICY, v);
        }
        r
    }

    /// A file of the interface, if there is one at that address. The big ones are there already compressed (see frontend/packed.ts), so
    /// that nobody has to do it again at every visit.
    async fn web_file(&self, h: &Parts, p: &str) -> Option<Response> {
        let f = self.app.cfg.web.join(p.trim_start_matches('/'));
        tokio::fs::metadata(&f).await.ok().filter(|m| m.is_file())?;
        let kind = send::kind_of(p);
        let (mut from, mut packed) = (f.clone(), None);
        if kind.is_some() && !h.headers.contains_key(RANGE) {
            for (name, end) in [("br", ".br"), ("gzip", ".gz")] {
                let mut x = f.clone().into_os_string();
                x.push(end);
                if accepts(&h.headers, name) && tokio::fs::metadata(&x).await.is_ok() {
                    (from, packed) = (x.into(), Some(name));
                    break;
                }
            }
        }
        let mut r = send::file(&h.headers, &from, kind.unwrap_or("application/octet-stream")).await.ok()?;
        let out = r.headers_mut();
        if let Some(n) = packed {
            out.insert(CONTENT_ENCODING, HeaderValue::from_static(n));
            out.append(VARY, HeaderValue::from_static("Accept-Encoding"));
        }
        if p.starts_with("/assets/") {
            out.insert(CACHE_CONTROL, HeaderValue::from_static("public, max-age=31536000, immutable"));
        }
        Some(r)
    }
}

pub fn openapi(c: &Ctx) -> Answer {
    static PIECE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"\{([a-z_]+)(\.\.\.)?\}").unwrap());
    let mut paths = Map::new();
    // Those without a description are for our own programs, and for platforms.
    for r in c.s.table.routes.iter().filter(|r| !r.summary.is_empty()) {
        let pieces = PIECE.captures_iter(&r.path).map(|m| json!({"name": &m[1], "in": "path", "required": true, "schema": {"type": "string"}}));
        let mut op = json!({"summary": r.summary, "tags": [r.group], "parameters": pieces.collect::<Vec<_>>(), "description": format!("Access: {}", r.access),
            "responses": {"200": {"description": "OK"}, "default": {"description": "Error", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}}});
        if r.access != "public" {
            op["security"] = json!([{"apiKey": []}]);
        }
        if matches!(r.method, "POST" | "PUT") {
            op["requestBody"] = json!({"content": {"application/json": {"schema": {"type": "object"}}}});
        }
        let at = paths.entry(r.path.replace("...", "")).or_insert_with(|| json!({}));
        at[r.method.to_lowercase()] = op;
    }
    c.set(ACCESS_CONTROL_ALLOW_ORIGIN, "*");
    let s = c.app.settings();
    c.json(
        &json!({"openapi": "3.1.0", "info": {"title": "OpenRegia API", "version": radio::VERSION}, "servers": [{"url": radio::either(&s.base_url, "/")}], "paths": paths,
        "components": {"securitySchemes": {"apiKey": {"type": "apiKey", "in": "header", "name": "X-API-Key"}},
            "schemas": {"Error": {"type": "object", "properties": {"error": {"type": "string"}, "code": {"type": "string"}}}}}}),
    )
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn addresses_stay_inside() {
        for (p, want) in [("/", "/"), ("", "/"), ("/a/../../etc/passwd", "/etc/passwd"), ("/a\\..\\..\\b", "/b"), ("//x//y/.", "/x/y")] {
            assert_eq!(clean(p), want, "{p}");
        }
    }

    #[test]
    fn compression() {
        for (s, want) in [("gzip, br", true), ("br;q=1.0", true), ("br;q=0", false), ("br;q=0.0", false), ("br;q=0.5", true), ("gzip", false), ("", false)] {
            let h: HeaderMap = [(ACCEPT_ENCODING, s.parse().unwrap())].into_iter().collect();
            assert_eq!(accepts(&h, "br"), want, "{s}");
        }
    }

    #[test]
    fn nothing_closes_the_tag() {
        assert_eq!(inside(&json!({"a": "</script>&"})), r#"{"a":"\u003c/script\u003e\u0026"}"#);
    }
}
