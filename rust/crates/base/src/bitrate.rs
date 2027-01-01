//! The bitrates that a format can have. An encoder refuses the others, and then that address has no sound: so a bitrate always becomes one
//! that is there.

/// The only ones that an MP3 at 44,100 Hz can have.
const MP3: [i64; 14] = [32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320];

/// The closest one that a format can have, for a stereo sound. Halfway between two, the higher.
pub fn closest(format: &str, kbps: i64) -> i64 {
    let kbps = kbps.clamp(16, 320);
    match format {
        "mp3" => MP3.into_iter().rev().min_by_key(|r| (r - kbps).abs()).unwrap_or(kbps),
        "ogg" => kbps.max(48),
        "aacplus" => kbps.min(128),
        _ => kbps,
    }
}

#[cfg(test)]
mod tests {
    use super::closest;

    #[test]
    fn a_bitrate_is_one_that_the_format_has() {
        for (format, asked, given) in [
            ("mp3", 128, 128),
            ("mp3", 16, 32),
            ("mp3", 100, 96),
            ("mp3", 144, 160), // halfway
            ("mp3", 999, 320),
            ("ogg", 32, 48),
            ("ogg", 128, 128),
            ("aacplus", 320, 128),
            ("aacplus", 8, 16),
            ("aac", 100, 100),
            ("opus", 24, 24),
        ] {
            assert_eq!(closest(format, asked), given, "{format} {asked}");
        }
    }
}
