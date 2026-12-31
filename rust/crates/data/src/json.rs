//! JSON as people and the database of 1.x write it: what is missing or null is empty, and what is not mentioned stays as it was.

use crate::{Error, Vault};
use serde::Serialize;
use serde::de::DeserializeOwned;
use serde_json::Value;
use tokio_postgres::Row;

/// Takes away everything that is null: it reads like something that is not there.
fn without_nulls(v: &mut Value) {
    match v {
        Value::Object(m) => {
            m.retain(|_, v| !v.is_null());
            m.values_mut().for_each(without_nulls);
        }
        Value::Array(l) => l.iter_mut().for_each(without_nulls),
        _ => {}
    }
}

/// Reads a value where null may stand for "nothing".
pub fn loose<T: DeserializeOwned + Default>(mut v: Value) -> Result<T, serde_json::Error> {
    if v.is_null() {
        return Ok(T::default());
    }
    without_nulls(&mut v);
    serde_json::from_value(v)
}

/// Puts a change over what there is: what has fields field by field, everything else as a whole, maps included.
pub fn merge<T: Serialize + DeserializeOwned + Default>(into: &mut T, change: Value) -> Result<(), serde_json::Error> {
    let mut all = serde_json::to_value(&*into)?;
    over(&mut all, change, &serde_json::to_value(T::default())?);
    *into = loose(all)?;
    Ok(())
}

/// An empty one tells what has fields: a map has none.
fn over(old: &mut Value, new: Value, empty: &Value) {
    match (old, new) {
        (Value::Object(old), Value::Object(new)) if empty.as_object().is_some_and(|e| !e.is_empty()) => {
            for (k, v) in new {
                match old.get_mut(&k) {
                    Some(o) => over(o, v, &empty[&k]),
                    None => drop(old.insert(k, v)),
                }
            }
        }
        (old, new) => *old = new,
    }
}

pub fn bad(field: &str, e: serde_json::Error) -> String {
    format!("{field}: {e}")
}

pub fn read_json<T: DeserializeOwned + Default>(row: &Row, at: usize) -> Result<T, Error> {
    loose(row.try_get::<_, Option<Value>>(at)?.unwrap_or_default()).map_err(|e| Error::Other(format!("{}: {e}", row.columns()[at].name())))
}

/// Where a map that is still locked keeps its sealed text, so that saving it changes nothing.
pub const LOCKED: &str = "enc1";

/// Something that is not a text, sealed: in the database it is a text inside the JSON.
pub fn read_sealed<T: DeserializeOwned + Default>(row: &Row, at: usize, place: &str, vault: &Vault) -> Result<T, Error> {
    let v = match row.try_get::<_, Option<Value>>(at)?.unwrap_or_default() {
        Value::String(s) => {
            let s = vault.read(place, &s);
            if vault::locked(&s) { serde_json::json!({ LOCKED: s }) } else { serde_json::from_str(&s).unwrap_or_default() }
        }
        v => v,
    };
    loose(v).map_err(|e| Error::Other(format!("{place}: {e}")))
}

pub fn write_sealed<T: Serialize>(v: &T, place: &str, vault: &Vault) -> Value {
    let v = serde_json::to_value(v).unwrap_or_default();
    if v.is_null() || v.as_object().is_some_and(|m| m.is_empty()) || v.as_array().is_some_and(|l| l.is_empty()) {
        return v;
    }
    if let Some(s) = v.get(LOCKED).and_then(|s| s.as_str()).filter(|s| vault::locked(s)) {
        return Value::String(s.to_string());
    }
    Value::String(vault.seal(place, &v.to_string()))
}

#[cfg(test)]
mod tests {

    use crate::model::*;
    use serde_json::json;

    #[test]
    fn what_is_not_mentioned_stays() {
        let mut s = Station { name: "A".into(), broadcast: BroadcastConfig::standard(), ..Default::default() };
        s.branding.themes = vec![Theme { id: "x".into(), ..Default::default() }];
        let body = json!({"id": 7, "description": "new", "name": null, "broadcast": {"crossfade_seconds": 5}, "branding": {"accent": "#fff"}, "pronunciations": null, "nothing": 1});
        crate::Record::merge(&mut s, &mut body.as_object().unwrap().clone()).unwrap();
        assert_eq!((s.name.as_str(), s.description.as_str(), s.broadcast.crossfade_seconds, s.broadcast.queue_length), ("", "new", 5.0, 4));
        assert_eq!((s.branding.accent.as_str(), s.branding.themes.len()), ("#fff", 1));
        // A map has no fields: what is not in the new one goes away.
        let place = json!([{"id": "song", "x": 1, "y": 1, "w": 50, "h": 50}]);
        for (change, want) in [(json!({"wide": place, "tall": place}), 2), (json!({"tall": place}), 1), (json!({}), 0)] {
            let mut body = json!({"video": {"layouts": change}}).as_object().unwrap().clone();
            s.video.hide_next = true;
            crate::Record::merge(&mut s, &mut body).unwrap();
            assert_eq!((s.video.layouts.len(), s.video.hide_next), (want, true));
        }
        let mut body = json!({"name": 5}).as_object().unwrap().clone();
        assert!(crate::Record::merge(&mut s, &mut body).unwrap_err().starts_with("name:"));
    }
}
