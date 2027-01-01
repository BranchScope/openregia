//! Files on their way out: whole, a piece at a time, or not at all when the browser has them already.

use crate::{Body, Fault, Response, empty, full, plain};
use base::Time;
use bytes::Bytes;
use futures_util::TryStreamExt;
use http::header::*;
use http::{HeaderMap, StatusCode};
use http_body::Frame;
use http_body_util::{BodyExt, StreamBody};
use std::path::Path;
use store::Drive;
use tokio::io::{AsyncRead, AsyncReadExt, AsyncSeekExt};
use tokio_util::io::ReaderStream;

#[derive(Debug, PartialEq)]
enum Part {
    Whole,
    From(u64, u64), // the first byte, and how many
    Known,
    Wrong,
}

/// The same file has the same mark.
pub fn has_tag(h: &HeaderMap, tag: &str) -> bool {
    h.get(IF_NONE_MATCH).and_then(|v| v.to_str().ok()).is_some_and(|v| v.split(',').any(|t| t.trim().trim_start_matches("W/") == tag || t.trim() == "*"))
}

fn wanted(h: &HeaderMap, size: u64, at: Option<Time>, tag: Option<&str>) -> Part {
    let get = |n: HeaderName| h.get(n).and_then(|v| v.to_str().ok());
    let day = |s: &str| Time::from_http(s).map(|t| t.unix());
    let at = at.map(|t| t.unix());
    if tag.is_some_and(|t| has_tag(h, t)) {
        return Part::Known;
    }
    if let (Some(at), Some(have)) = (at, get(IF_MODIFIED_SINCE).and_then(day))
        && at <= have
    {
        return Part::Known;
    }
    let Some(r) = get(RANGE).and_then(|r| r.strip_prefix("bytes=")).filter(|r| !r.contains(',')) else { return Part::Whole };
    if let Some(s) = get(IF_RANGE)
        && tag != Some(s)
        && (at.is_none() || day(s) != at)
    {
        return Part::Whole;
    }
    let Some((a, b)) = r.trim().split_once('-') else { return Part::Wrong };
    let (a, b) = (a.trim(), b.trim());
    let part = if a.is_empty() {
        b.parse::<u64>().ok().map(|n| (size - n.min(size), n.min(size)))
    } else {
        let a = a.parse::<u64>().ok().filter(|a| *a < size);
        let b = if b.is_empty() { Some(size.saturating_sub(1)) } else { b.parse::<u64>().ok().map(|b| b.min(size.saturating_sub(1))) };
        a.zip(b).filter(|(a, b)| a <= b).map(|(a, b)| (a, b - a + 1))
    };
    part.filter(|p| p.1 > 0).map_or(Part::Wrong, |(a, n)| Part::From(a, n))
}

/// The headers of an answer, and the piece to put in it: from where, and how many bytes.
fn describe(h: &HeaderMap, size: u64, at: Option<Time>, kind: &str) -> (Response, Option<(u64, u64)>) {
    answer(h, size, at, None, kind)
}

fn answer(h: &HeaderMap, size: u64, at: Option<Time>, tag: Option<&str>, kind: &str) -> (Response, Option<(u64, u64)>) {
    let mut r = Response::new(empty());
    let part = wanted(h, size, at, tag);
    let out = r.headers_mut();
    if let Some(t) = tag.and_then(|t| t.parse().ok()) {
        out.insert(ETAG, t);
    }
    out.insert(ACCEPT_RANGES, HeaderValue::from_static("bytes"));
    if let Some(t) = at.filter(|t| !t.is_zero()) {
        out.insert(LAST_MODIFIED, HeaderValue::from_str(&t.http()).unwrap());
    }
    let piece = match part {
        Part::Known => {
            *r.status_mut() = StatusCode::NOT_MODIFIED;
            return (r, None);
        }
        Part::Wrong => {
            out.insert(CONTENT_RANGE, HeaderValue::from_str(&format!("bytes */{size}")).unwrap());
            *r.status_mut() = StatusCode::RANGE_NOT_SATISFIABLE;
            return (r, None);
        }
        Part::Whole => (0, size),
        Part::From(a, n) => {
            out.insert(CONTENT_RANGE, HeaderValue::from_str(&format!("bytes {a}-{}/{size}", a + n - 1)).unwrap());
            *r.status_mut() = StatusCode::PARTIAL_CONTENT;
            (a, n)
        }
    };
    let out = r.headers_mut();
    out.insert(CONTENT_TYPE, HeaderValue::from_str(kind).unwrap_or(HeaderValue::from_static("application/octet-stream")));
    out.insert(CONTENT_LENGTH, piece.1.into());
    (r, Some(piece))
}

/// What comes out of a reader, as it comes.
pub fn flow(r: impl AsyncRead + Send + 'static) -> Body {
    StreamBody::new(ReaderStream::with_capacity(r, 64 << 10).map_ok(Frame::data).map_err(|e| e.into())).boxed_unsync()
}

/// What somebody sends, to be read as a file.
pub fn reader(b: Body) -> impl AsyncRead + Send {
    tokio_util::io::StreamReader::new(b.into_data_stream().map_err(std::io::Error::other))
}

/// Something that is in memory.
pub fn content(h: &HeaderMap, b: impl Into<Bytes>, kind: &str, at: Option<Time>) -> Response {
    let b = b.into();
    let (mut r, piece) = describe(h, b.len() as u64, at, kind);
    if let Some((a, n)) = piece {
        *r.body_mut() = full(b.slice(a as usize..(a + n) as usize));
    }
    r
}

/// A file of this computer.
pub async fn file(h: &HeaderMap, path: &Path, kind: &str) -> Result<Response, Fault> {
    let mut f = tokio::fs::File::open(path).await?;
    let m = f.metadata().await?;
    if !m.is_file() {
        return Err(crate::missing());
    }
    let (mut r, piece) = describe(h, m.len(), m.modified().ok().map(Time::from), kind);
    if let Some((a, n)) = piece {
        if a > 0 {
            f.seek(std::io::SeekFrom::Start(a)).await?;
        }
        *r.body_mut() = flow(f.take(n));
    }
    Ok(r)
}

/// A file of a storage, wherever it is.
pub async fn stored(h: &HeaderMap, d: &Drive, path: &str, kind: &str) -> Result<Response, Fault> {
    if let Some(p) = d.ready(path).await {
        return file(h, &p, kind).await;
    }
    let i = d.stat(path).await?;
    let (mut r, piece) = describe(h, i.size as u64, Some(Time::from_unix(i.mtime)), kind);
    if let Some((a, n)) = piece {
        *r.body_mut() = flow(d.open(path, a, Some(n)).await?);
    }
    Ok(r)
}

/// A file of a storage with something else in place of its first `skip` bytes. `tag` changes when that does: who goes on with half a download
/// must not put two different files together.
pub async fn fronted(h: &HeaderMap, d: &Drive, path: &str, size: u64, front: (Vec<u8>, u64), tag: &str, kind: &str) -> Result<Response, Fault> {
    let (head, skip) = (Bytes::from(front.0), front.1);
    let first = head.len() as u64;
    let (mut r, piece) = answer(h, first + size - skip, None, Some(tag), kind);
    if let Some((a, n)) = piece {
        let ours = head.slice(a.min(first) as usize..(a + n).min(first) as usize);
        let rest = n - ours.len() as u64;
        *r.body_mut() = if rest == 0 { full(ours) } else { flow(std::io::Cursor::new(ours).chain(d.open(path, a.max(first) - first + skip, Some(rest)).await?)) };
    }
    Ok(r)
}

pub fn not_found() -> Response {
    plain(404, "404 page not found")
}

/// What a file is, by its name.
pub fn kind_of(name: &str) -> Option<&'static str> {
    Some(match radio::ext(name).trim_start_matches('.').to_lowercase().as_str() {
        "html" | "htm" => "text/html; charset=utf-8",
        "js" | "mjs" => "text/javascript; charset=utf-8",
        "css" => "text/css; charset=utf-8",
        "json" | "map" => "application/json",
        "webmanifest" => "application/manifest+json",
        "svg" => "image/svg+xml",
        "png" => "image/png",
        "jpg" | "jpeg" => "image/jpeg",
        "webp" => "image/webp",
        "avif" => "image/avif",
        "gif" => "image/gif",
        "ico" => "image/vnd.microsoft.icon",
        "woff" => "font/woff",
        "woff2" => "font/woff2",
        "ttf" => "font/ttf",
        "txt" => "text/plain; charset=utf-8",
        "xml" => "text/xml; charset=utf-8",
        "wasm" => "application/wasm",
        "mp4" | "m4s" => "video/mp4",
        "webm" => "video/webm",
        "pdf" => "application/pdf",
        "zip" => "application/zip",
        _ => return None,
    })
}

/// How a browser is told to save a file, with its name in every alphabet.
pub fn save_as(name: &str) -> String {
    let ascii: String = name.chars().map(|c| if !(' '..='~').contains(&c) || c == '"' || c == '\\' { '_' } else { c }).collect();
    const PLAIN: percent_encoding::AsciiSet = percent_encoding::NON_ALPHANUMERIC
        .remove(b'-')
        .remove(b'_')
        .remove(b'.')
        .remove(b'~')
        .remove(b'$')
        .remove(b'&')
        .remove(b'+')
        .remove(b':')
        .remove(b'=')
        .remove(b'@');
    format!("attachment; filename=\"{ascii}\"; filename*=UTF-8''{}", percent_encoding::utf8_percent_encode(name, &PLAIN))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn pieces() {
        let at = Time::from_unix(1_750_000_000);
        let (now, old) = (at.http(), at.plus(-5.0).http());
        for (l, want) in [
            (&[][..], Part::Whole),
            (&[("range", "bytes=0-1")], Part::From(0, 2)),
            (&[("range", "bytes=10-")], Part::From(10, 90)),
            (&[("range", "bytes=90-500")], Part::From(90, 10)),
            (&[("range", "bytes=-7")], Part::From(93, 7)),
            (&[("range", "bytes=-700")], Part::From(0, 100)),
            (&[("range", "bytes=100-")], Part::Wrong),
            (&[("range", "bytes=x-")], Part::Wrong),
            (&[("range", "bytes=0-1,5-6")], Part::Whole),
            (&[("range", "bytes=0-1"), ("if-range", &*now)], Part::From(0, 2)),
            (&[("range", "bytes=0-1"), ("if-range", &*old)], Part::Whole),
            (&[("if-modified-since", &*now)], Part::Known),
            (&[("if-modified-since", &*old)], Part::Whole),
        ] {
            let h: HeaderMap = l.iter().map(|(k, v)| (HeaderName::from_static(k), v.parse().unwrap())).collect();
            assert_eq!(wanted(&h, 100, Some(at), None), want, "{l:?}");
        }
        assert_eq!(wanted(&[(RANGE, "bytes=0-".parse().unwrap())].into_iter().collect(), 0, None, None), Part::Wrong);
        for (l, want) in [
            (&[("if-none-match", "\"a\"")][..], Part::Known),
            (&[("if-none-match", "\"b\", W/\"a\"")], Part::Known),
            (&[("if-none-match", "\"b\"")], Part::Whole),
            (&[("range", "bytes=5-"), ("if-range", "\"a\"")], Part::From(5, 95)),
            (&[("range", "bytes=5-"), ("if-range", "\"b\"")], Part::Whole),
        ] {
            let h: HeaderMap = l.iter().map(|(k, v)| (HeaderName::from_static(k), v.parse().unwrap())).collect();
            assert_eq!(wanted(&h, 100, None, Some("\"a\"")), want, "{l:?}");
        }
    }

    #[test]
    fn names_to_save() {
        assert_eq!(save_as("Però \"x\".mp3"), "attachment; filename=\"Per_ _x_.mp3\"; filename*=UTF-8''Per%C3%B2%20%22x%22.mp3");
    }
}
