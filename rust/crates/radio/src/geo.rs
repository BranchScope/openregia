//! Where the listeners are, from their addresses. The database is on this server: nothing is asked outside.

use crate::{App, Result, other, refuse};
use async_compression::tokio::bufread::GzipDecoder;
use base::Time;
use base::area::Spot;
use futures_util::TryStreamExt;
use maxminddb::{Mmap, Reader, geoip2};
use serde_json::{Value, json};
use std::path::PathBuf;
use std::pin::pin;
use std::sync::RwLock;
use tokio::io::{AsyncRead, AsyncReadExt};
use tokio_util::io::StreamReader;

#[derive(Clone, Debug, Default, PartialEq)]
pub struct Place {
    pub country: String,
    pub region: String,
    pub city: String,
    pub lat: f64,
    pub lon: f64,
}

impl Place {
    pub fn spot(self) -> Spot {
        Spot { country: self.country, lat: self.lat, lon: self.lon }
    }
}

/// Reads an MMDB database (DB-IP Lite or GeoLite2). The file stays on disk: reading all of it would take 120 MB of memory.
pub struct Geo {
    pub path: PathBuf,
    db: RwLock<Option<Reader<Mmap>>>,
}

impl Geo {
    pub fn new(folder: PathBuf) -> Geo {
        let g = Geo { path: folder.join("city.mmdb"), db: RwLock::default() };
        let _ = g.load();
        g
    }

    pub fn load(&self) -> Result<(), maxminddb::MaxMindDbError> {
        // The file takes the place of another by being renamed, never by being written over.
        #[allow(unsafe_code)]
        let new = unsafe { Reader::open_mmap(&self.path) }?;
        *self.db.write().unwrap() = Some(new);
        Ok(())
    }

    fn forget(&self) {
        *self.db.write().unwrap() = None;
    }

    pub fn info(&self) -> Value {
        match &*self.db.read().unwrap() {
            Some(d) => json!({"installed": true, "type": d.metadata.database_type, "built_at": base::Time::from_unix(d.metadata.build_epoch as i64)}),
            None => json!({"installed": false}),
        }
    }

    pub fn look(&self, ip: &str) -> Place {
        let db = self.db.read().unwrap();
        let (Some(d), Ok(ip)) = (&*db, ip.parse::<std::net::IpAddr>()) else { return Place::default() };
        let Ok(Some(c)) = d.lookup(ip.to_canonical()).and_then(|r| r.decode::<geoip2::City>()) else { return Place::default() };
        let name = |n: &geoip2::Names| n.english.unwrap_or_default().to_string();
        Place {
            country: c.country.iso_code.unwrap_or_default().into(),
            region: c.subdivisions.first().map(|s| name(&s.names)).unwrap_or_default(),
            city: name(&c.city.names),
            lat: c.location.latitude.unwrap_or(0.0),
            lon: c.location.longitude.unwrap_or(0.0),
        }
    }
}

impl App {
    /// Downloads the free DB-IP City Lite database (CC BY 4.0 license).
    pub async fn download_geo(&self) -> Result<()> {
        let mut last = Ok(());
        for back in [0, 20] {
            // In the first days of the month only the previous one may exist.
            let month = Time::now().days(-back).utc().strftime("%Y-%m").to_string();
            last = async {
                let r = self.http.patient.get(format!("https://download.db-ip.com/free/dbip-city-lite-{month}.mmdb.gz")).send().await?;
                if !r.status().is_success() {
                    refuse!("db_ip_answered_with_status_code", "code" = r.status().as_u16());
                }
                let packed = r.bytes_stream().map_err(std::io::Error::other);
                self.install_geo(GzipDecoder::new(StreamReader::new(packed))).await
            }
            .await;
            if last.is_ok() {
                break;
            }
        }
        last
    }

    pub async fn install_geo(&self, from: impl AsyncRead) -> Result<()> {
        let new = self.geo.path.with_extension("new");
        let done = async {
            let mut f = tokio::fs::File::create(&new).await?;
            let mut from = pin!(from.take(2 << 30));
            tokio::io::copy(&mut from, &mut f).await?;
            f.sync_all().await?;
            let at = new.clone();
            // Is it one? Only then does it take the place of the other.
            #[allow(unsafe_code)]
            let good = tokio::task::spawn_blocking(move || unsafe { Reader::open_mmap(at) }.is_ok()).await.unwrap_or(false);
            if !good {
                refuse!("the_file_isnt_a_valid_mmdb");
            }
            tokio::fs::rename(&new, &self.geo.path).await?;
            self.geo.load().map_err(other)
        }
        .await;
        let _ = tokio::fs::remove_file(&new).await;
        done
    }

    pub async fn remove_geo(&self) {
        let _ = tokio::fs::remove_file(&self.geo.path).await;
        self.geo.forget();
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// A value as the format wants it. `loose`: whole numbers all have the same type, as some programs write them.
    fn value(v: &Value, loose: bool) -> Vec<u8> {
        let head = |kind: u8, size: usize| if kind < 8 { vec![kind << 5 | size as u8] } else { vec![size as u8, kind - 7] };
        match v {
            Value::String(s) => [head(2, s.len()), s.clone().into_bytes()].concat(),
            Value::Number(n) if n.is_f64() => [head(3, 8), n.as_f64().unwrap().to_be_bytes().to_vec()].concat(),
            Value::Number(n) => {
                let b: Vec<u8> = n.as_u64().unwrap().to_be_bytes().into_iter().skip_while(|b| *b == 0).collect();
                let kind = if loose || n.as_u64() > Some(65535) { 6 } else { 5 };
                [head(kind, b.len()), b].concat()
            }
            Value::Array(l) => [head(11, l.len()), l.iter().flat_map(|x| value(x, loose)).collect()].concat(),
            Value::Object(m) => [head(7, m.len()), m.iter().flat_map(|(k, x)| [value(&json!(k), loose), value(x, loose)].concat()).collect()].concat(),
            _ => unreachable!(),
        }
    }

    /// A database where every address of version 4 is in the same place.
    fn database(loose: bool) -> Vec<u8> {
        let place = json!({"country": {"iso_code": "IT"}, "city": {"names": {"en": "Milan"}}, "location": {"latitude": 45.4643, "longitude": 9.1895}});
        let about = json!({"node_count": 1, "record_size": 24, "ip_version": 4, "database_type": "Test", "languages": ["en"],
            "binary_format_major_version": 2, "binary_format_minor_version": 0, "build_epoch": 1_767_225_600, "description": {"en": "test"}});
        [&[0, 0, 17, 0, 0, 17], &[0; 16][..], &value(&place, loose), b"\xab\xcd\xefMaxMind.com", &value(&about, loose)].concat()
    }

    #[test]
    fn finds_where_an_address_is() {
        let dir = std::env::temp_dir().join(format!("geo-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        for loose in [false, true] {
            std::fs::write(dir.join("city.mmdb"), database(loose)).unwrap();
            let g = Geo::new(dir.clone());
            g.load().unwrap_or_else(|e| panic!("loose {loose}: {e}"));
            let p = g.look("203.0.113.7");
            assert_eq!((&*p.country, &*p.city, p.lat), ("IT", "Milan", 45.4643));
            assert_eq!(g.look("::ffff:203.0.113.7").city, "Milan");
        }
        std::fs::remove_dir_all(dir).unwrap();
    }
}
