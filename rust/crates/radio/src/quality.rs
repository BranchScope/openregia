//! Ready-made choices: the bitrate of the main address and the three steps of the automatic quality, from the lowest to the highest.

use crate::Result;
use data::{HlsStream, Mount, Tx};

pub struct Quality {
    pub name: &'static str,
    pub main: i64,
    pub steps: [i64; 3],
}

/// The same sets that the Audio page offers. New stations start with the first one.
pub const QUALITIES: [Quality; 3] = [
    Quality { name: "best", main: 320, steps: [64, 128, 320] },
    Quality { name: "balanced", main: 192, steps: [48, 96, 192] },
    Quality { name: "light", main: 128, steps: [32, 64, 128] },
];

/// A name such as "MP3 192 kbps": it was written by us, so it follows the quality.
fn plain(name: &str) -> bool {
    let words: Vec<&str> = name.split(' ').collect();
    let of = |k: &[&str]| matches!(k, ["MP3" | "AAC" | "AAC+" | "Opus"] | ["Ogg", "Vorbis"]);
    matches!(&words[..], [k @ .., n, "kbps"] if of(k) && !n.is_empty() && n.bytes().all(|b| b.is_ascii_digit()))
}

/// Sets the main address and the automatic quality. The address, its intro and its other options do not change, and neither do the other
/// addresses.
pub async fn apply_quality(tx: &Tx, station: i64, q: &Quality) -> Result<()> {
    let found = tx.one::<Mount>("WHERE station_id = $1 ORDER BY is_default DESC, id", &[&station]).await?;
    let mut m = found.unwrap_or_else(|| Mount { station_id: station, name: "radio.mp3".into(), is_visible: true, ..Default::default() });
    if m.format.is_empty() || m.format == "flac" && m.name.ends_with(".mp3") {
        m.format = "mp3".into();
    }
    if m.display_name.is_empty() || plain(&m.display_name) {
        m.display_name = if m.format == "mp3" { format!("MP3 {} kbps", q.main) } else { String::new() };
    }
    (m.is_default, m.bitrate) = (true, q.main);
    tx.save(&mut m).await?;
    tx.run("DELETE FROM hls_streams WHERE station_id = $1", &[&station]).await?;
    for (name, bitrate) in ["aac_low", "aac_medium", "aac_high"].into_iter().zip(q.steps) {
        tx.insert(&mut HlsStream { station_id: station, name: name.into(), format: "aac".into(), bitrate, ..Default::default() }).await?;
    }
    Ok(())
}

#[test]
fn names_written_by_us() {
    for (n, is) in [("MP3 320 kbps", true), ("Ogg Vorbis 96 kbps", true), ("AAC+ 64 kbps", true), ("MP3 kbps", false), ("Best 320 kbps", false), ("", false)] {
        assert_eq!(plain(n), is, "{n}");
    }
}
