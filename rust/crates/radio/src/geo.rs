//! Where the listeners are, from their addresses. The database is on this server: nothing is asked outside.

use maxminddb::{Mmap, Reader, geoip2};
use serde_json::{Value, json};
use std::path::PathBuf;
use std::sync::RwLock;

#[derive(Clone, Debug, Default, PartialEq)]
pub struct Place {
    pub country: String,
    pub region: String,
    pub city: String,
    pub lat: f64,
    pub lon: f64,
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

    pub fn info(&self) -> Value {
        match &*self.db.read().unwrap() {
            Some(d) => json!({"installed": true, "type": d.metadata().database_type, "built_at": base::Time::from_unix(d.metadata().build_epoch as i64)}),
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
