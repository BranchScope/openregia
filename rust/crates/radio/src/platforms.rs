//! The places where a live video can go, what each of them takes, and the one video that several can share.

use crate::viewers::clean_channel;
use crate::{Result, refuse};
use base::flv::Codec;
use base::note;
use data::LiveVideo;
use film::{Quality, Size};
use serde::Serialize;
use std::sync::LazyLock;

/// A service that receives live video. All of them speak RTMP: an address and a secret key.
#[derive(Clone, Debug, Default, Serialize)]
pub struct Platform {
    #[serde(rename = "type")]
    pub kind: &'static str,
    pub name: &'static str,
    /// Empty: the platform gives a different one to everybody.
    pub address: &'static str,
    /// The one people expect there.
    pub shape: &'static str,
    /// The one to start with.
    pub quality: &'static str,
    pub qualities: Vec<Takes>,
    /// Where to find the key, step by step.
    pub help: Vec<String>,
    pub link: &'static str,
    /// The key changes at every live.
    pub new_key: bool,
    /// It cuts the video in seconds: see `Quality`.
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    pub seconds: bool,
    /// It wants the same weight all the time.
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    pub steady: bool,
    /// Of the sound, 48000 when missing.
    #[serde(skip_serializing_if = "is_zero")]
    pub rate: u32,
    /// Besides H.264: only where the platform writes that it takes them.
    #[serde(skip_serializing_if = "<[_]>::is_empty")]
    pub codecs: &'static [Codec],
    /// A vertical video would arrive stretched.
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    pub wide: bool,
    /// What it wants to tell how many people watch: account (of Telegram), app (id and secret), key. Empty: it does not tell.
    #[serde(skip_serializing_if = "str::is_empty")]
    pub counts: &'static str,
    /// Where to get them.
    #[serde(skip_serializing_if = "str::is_empty")]
    pub keys: &'static str,
}

fn is_zero(n: &u32) -> bool {
    *n == 0
}

/// A quality that a platform takes, with the most it accepts for that size.
#[derive(Clone, Copy, Debug, Serialize)]
pub struct Takes {
    /// Lines of the picture, one of `QUALITIES`.
    pub id: &'static str,
    /// kbps, at 30 pictures a second.
    pub video: u32,
    pub audio: u32,
    /// kbps, at 50 and 60. 0: it does not say that it takes them.
    #[serde(skip_serializing_if = "is_zero")]
    pub quick: u32,
}

/// The numbers come from what each platform publishes (the links are next to them). Where it says nothing, from what it told OBS; where not
/// even that, they stay on the safe side.
pub static PLATFORMS: LazyLock<Vec<Platform>> = LazyLock::new(|| {
    let takes = |l: &[(&'static str, u32, u32, u32)]| l.iter().map(|&(id, video, audio, quick)| Takes { id, video, audio, quick }).collect();
    let help = |l: &[&str]| l.iter().map(|id| note(id, &[])).collect();
    vec![
        // https://support.google.com/youtube/answer/2853702
        Platform {
            kind: "youtube",
            name: "YouTube",
            address: "rtmps://a.rtmps.youtube.com:443/live2",
            shape: "horizontal",
            quality: "1080",
            rate: 44100,
            codecs: &Codec::NEWER,
            counts: "key",
            keys: "https://console.cloud.google.com/apis/library/youtube.googleapis.com",
            link: "https://studio.youtube.com/channel/UC/livestreaming",
            qualities: takes(&[
                ("2160", 42000, 320, 50000),
                ("1440", 21000, 320, 34000),
                ("1080", 14000, 320, 17000),
                ("720", 8000, 320, 8000),
                ("480", 4000, 320, 0),
                ("360", 4000, 320, 0),
            ]),
            help: help(&["open_youtube_studio_and_choose_create", "in_the_stream_settings_copy_the_key"]),
            ..Default::default()
        },
        // https://github.com/obsproject/obs-studio/blob/master/plugins/rtmp-services/data/services.json
        Platform {
            kind: "twitch",
            name: "Twitch",
            address: "rtmps://ingest.global-contribute.live-video.net:443/app",
            shape: "horizontal",
            quality: "720",
            steady: true,
            counts: "app",
            keys: "https://dev.twitch.tv/console/apps/create",
            link: "https://dashboard.twitch.tv/settings/stream",
            qualities: takes(&[("1080", 6000, 320, 6000), ("720", 4500, 320, 6000), ("480", 2500, 192, 0), ("360", 1200, 128, 0)]),
            help: help(&["open_the_twitch_dashboard_settings_stream", "copy_the_main_stream_key"]),
            ..Default::default()
        },
        // https://about.instagram.com/blog/tips-and-tricks/instagram-live-producer/
        Platform {
            kind: "instagram",
            name: "Instagram",
            shape: "vertical",
            quality: "720",
            steady: true,
            rate: 44100,
            new_key: true,
            link: "https://www.instagram.com/",
            qualities: takes(&[("1080", 6000, 256, 0), ("720", 6000, 256, 6000), ("480", 3000, 256, 0), ("360", 2250, 256, 0)]),
            help: help(&[
                "from_a_computer_open_instagram_and_choose_live",
                "copy_the_address_and_the_key_from_instagram",
                "when_the_preview_appears_press_go_live_there",
            ]),
            ..Default::default()
        },
        // https://developers.facebook.com/docs/live-video-api/reference
        Platform {
            kind: "facebook",
            name: "Facebook",
            address: "rtmps://live-api-s.facebook.com:443/rtmp",
            shape: "horizontal",
            quality: "720",
            steady: true,
            link: "https://www.facebook.com/live/producer",
            qualities: takes(&[("1080", 6000, 256, 9000), ("720", 4000, 256, 6000), ("480", 2000, 256, 3000), ("360", 1000, 192, 1500)]),
            help: help(&["open_facebook_live_producer_streaming_software", "turn_on_the_persistent_key_and_copy_it"]),
            ..Default::default()
        },
        // Whatever it receives, Telegram shows a live at 1280x720: a bigger picture only gets blurred on its servers. Its apps read 512 KB of
        // every second, so picture and sound together stay under 4194 kbps.
        Platform {
            kind: "telegram",
            name: "Telegram",
            shape: "horizontal",
            quality: "720",
            seconds: true,
            wide: true,
            counts: "account",
            link: "https://telegram.org/blog/live-streams-forwarding-next-channel",
            qualities: takes(&[("720", 3700, 320, 0), ("480", 2000, 320, 0), ("360", 1000, 192, 0)]),
            help: help(&["in_your_channel_or_group_start_a_live_stream", "choose_stream_with_and_copy_address_and_key"]),
            ..Default::default()
        },
        // https://help.kick.com/en/articles/7066931-how-to-stream-on-kick-com
        Platform {
            kind: "kick",
            name: "Kick",
            shape: "horizontal",
            quality: "720",
            steady: true,
            counts: "app",
            keys: "https://kick.com/settings/developer",
            link: "https://dashboard.kick.com/channel/stream",
            qualities: takes(&[("1080", 8000, 256, 8000), ("720", 6000, 256, 8000), ("480", 3000, 192, 0), ("360", 1500, 128, 0)]),
            help: help(&["open_the_kick_dashboard_and_copy_both"]),
            ..Default::default()
        },
        Platform {
            kind: "tiktok",
            name: "TikTok",
            shape: "vertical",
            quality: "720",
            new_key: true,
            link: "https://www.tiktok.com/",
            qualities: takes(&[("1080", 4000, 256, 0), ("720", 4000, 256, 0), ("480", 2000, 192, 0), ("360", 1000, 128, 0)]),
            help: help(&["tiktok_gives_a_key_only_to_some_accounts"]),
            ..Default::default()
        },
        Platform {
            kind: "custom",
            name: "RTMP",
            shape: "horizontal",
            quality: "720",
            codecs: &Codec::NEWER,
            qualities: takes(&[
                ("2160", 25000, 320, 35000),
                ("1440", 12000, 320, 18000),
                ("1080", 6000, 320, 9000),
                ("720", 4000, 256, 6000),
                ("480", 2000, 192, 3000),
                ("360", 1000, 128, 1500),
            ]),
            help: help(&["any_service_that_gives_you_an_rtmp_address"]),
            ..Default::default()
        },
    ]
});

pub fn platform(kind: &str) -> Option<&'static Platform> {
    PLATFORMS.iter().find(|p| p.kind == kind)
}

/// A resolution people can choose.
#[derive(Clone, Copy, Debug, Serialize)]
pub struct VideoQuality {
    /// Lines of the picture.
    pub id: &'static str,
    /// kbps
    pub video: u32,
    /// kbps, where the video goes straight to whoever watches: in the calls and on the public page.
    pub light: u32,
    pub audio: u32,
    #[serde(skip)]
    pub w: i32,
    #[serde(skip)]
    pub h: i32,
}

pub const QUALITIES: [VideoQuality; 6] = [
    VideoQuality { id: "2160", video: 20000, light: 9000, audio: 320, w: 3840, h: 2160 },
    VideoQuality { id: "1440", video: 10000, light: 6000, audio: 320, w: 2560, h: 1440 },
    VideoQuality { id: "1080", video: 6000, light: 4000, audio: 320, w: 1920, h: 1080 },
    VideoQuality { id: "720", video: 3500, light: 3000, audio: 256, w: 1280, h: 720 },
    VideoQuality { id: "480", video: 1500, light: 1400, audio: 192, w: 854, h: 480 },
    VideoQuality { id: "360", video: 800, light: 800, audio: 128, w: 640, h: 360 },
];

pub fn quality(id: &str) -> Option<&'static VideoQuality> {
    QUALITIES.iter().find(|q| q.id == id)
}

/// Whether a quality can be used on the public page. More than 1080p would weigh too much, once for every person who watches.
pub fn page_quality(id: &str) -> bool {
    quality(id).is_some_and(|q| q.h <= 1080)
}

/// For what goes straight to whoever watches: the public page and the calls. `frames` is 0 for the usual 30 pictures a second.
pub(crate) fn light(id: &str, frames: u32) -> Quality {
    let q = quality(id).unwrap_or(&QUALITIES[3]);
    let video = if frames > 0 { q.light + q.light / 4 } else { q.light };
    Quality { size: q.size("horizontal"), video, audio: q.audio, seconds: true, frames, ..Default::default() }
}

impl VideoQuality {
    fn size(&self, shape: &str) -> Size {
        if shape == "vertical" { Size::new(self.h, self.w) } else { Size::new(self.w, self.h) }
    }
}

impl Platform {
    /// The quality with this name. None: the platform does not accept it.
    pub fn takes(&self, id: &str) -> Option<&Takes> {
        self.qualities.iter().find(|q| q.id == id)
    }

    /// What to send there. `frames` is 0 for the usual 30 pictures a second.
    pub fn send(&self, id: &str, shape: &str, frames: u32) -> Quality {
        let q = self.takes(id).or_else(|| self.takes(self.quality)).unwrap();
        let shape = if self.wide { "horizontal" } else { shape };
        let mut x = Quality {
            size: quality(q.id).unwrap().size(shape),
            video: q.video,
            audio: q.audio,
            seconds: self.seconds,
            steady: self.steady,
            rate: self.rate,
            ..Default::default()
        };
        if frames > 0 && q.quick > 0 {
            (x.video, x.frames) = (q.quick, frames);
        }
        x
    }
}

/// The same video in a newer codec. Half the weight looks almost the same, and stays between the least and the best that YouTube writes for
/// them. When no computer makes it H.264 goes out with this weight too: a line that carries one carries the other.
pub(crate) fn in_codec(q: Quality, codec: Codec) -> Quality {
    if codec == Codec::H264 { q } else { Quality { codec, video: q.video / 2, ..q } }
}

/// The codec that a live asked for.
pub(crate) fn codec_of(l: &LiveVideo) -> Codec {
    Codec::newer(&l.codec).unwrap_or_default()
}

// A video has 30 pictures a second. Whoever makes the radio can ask for 50 or 60 where the place takes them, or leave it on automatic: 60
// while the processor has room for them or a computer makes the video, 30 otherwise.
pub(crate) const AUTOMATIC: &str = "auto";
pub(crate) const QUICKEST: u32 = 60;

/// Puts right what people chose.
pub fn clean_frames(choice: &str) -> &str {
    if ["50", "60", AUTOMATIC].contains(&choice) { choice } else { "" }
}

/// The one video that several platforms get, encoded once: the largest size that all of them take, no larger than the smallest that was
/// chosen, with the weight of the strictest.
#[derive(Clone, Debug, Default, Serialize)]
pub struct SharedVideo {
    pub quality: &'static str,
    pub shape: &'static str,
    /// Empty: H.264.
    pub codec: &'static str,
    /// kbps
    pub video: u32,
    pub audio: u32,
    pub lives: Vec<i64>,
    pub frames: &'static str,
    #[serde(skip)]
    pub(crate) encoded: Quality,
    /// With more pictures, if all of them take them and want them.
    #[serde(skip)]
    pub(crate) quick: Quality,
}

/// Whether a live gets the shared video. Telegram stays apart unless it is asked: it takes so little that the others would lose too much.
pub(crate) fn joins(l: &LiveVideo, p: &Platform) -> bool {
    l.source.is_empty() && (l.together == "yes" || l.together.is_empty() && !p.seconds)
}

/// The videos that more than one live gets, one for each shape and codec. They count also the lives that are off: turning one on must not change,
/// and so interrupt, the others.
pub fn shared_videos(lives: &[LiveVideo]) -> Vec<SharedVideo> {
    let mut out = vec![];
    for (codec, shape) in [Codec::H264, Codec::Hevc, Codec::Av1].into_iter().flat_map(|c| [(c, "horizontal"), (c, "vertical")]) {
        let mut x = SharedVideo { shape, codec: if codec == Codec::H264 { "" } else { codec.id() }, frames: AUTOMATIC, ..Default::default() };
        let mut ps = vec![];
        let mut most = i32::MAX;
        for l in lives {
            let Some(p) = platform(&l.platform).filter(|p| joins(l, p) && (l.shape == "vertical" && !p.wide) == (shape == "vertical")) else { continue };
            let mut l = l.clone();
            usual_quality(&mut l);
            if codec_of(&l) != codec {
                continue;
            }
            most = most.min(quality(&l.quality).unwrap().h);
            ps.push(p);
            x.lives.push(l.id);
            x.frames = fewest(x.frames, &l.frames);
        }
        if ps.len() < 2 {
            continue;
        }
        // From the largest.
        let Some(q) = QUALITIES.iter().find(|q| q.h <= most && ps.iter().all(|p| p.takes(q.id).is_some())) else { continue };
        x.quality = q.id;
        x.encoded = in_codec(strictest(&ps, q.id, shape, 0), codec);
        if ps.iter().any(|p| p.takes(q.id).unwrap().quick == 0) {
            x.frames = "";
        }
        (x.video, x.audio) = (x.encoded.video, x.encoded.audio);
        if !x.frames.is_empty() {
            x.quick = in_codec(strictest(&ps, q.id, shape, QUICKEST), codec);
            x.video = x.quick.video;
        }
        out.push(x);
    }
    out
}

/// A video that all of those platforms take.
fn strictest(ps: &[&Platform], id: &str, shape: &str, frames: u32) -> Quality {
    let each = ps.iter().map(|p| p.send(id, shape, frames));
    each.reduce(|x, o| Quality {
        video: x.video.min(o.video),
        audio: x.audio.min(o.audio),
        seconds: x.seconds || o.seconds,
        steady: x.steady || o.steady,
        rate: x.rate.max(o.rate), // where one wants a rate, the others take it too
        ..x
    })
    .unwrap_or_default()
}

/// The choice that asks for less, between two.
fn fewest(a: &str, b: &str) -> &'static str {
    ["", "50", "60"].into_iter().find(|x| a == *x || b == *x).unwrap_or(AUTOMATIC)
}

/// Puts right what the platform no longer takes.
pub fn usual_quality(v: &mut LiveVideo) {
    let Some(p) = platform(&v.platform) else { return };
    if p.takes(&v.quality).is_none() {
        v.quality = p.quality.into();
    }
    v.frames = if p.takes(&v.quality).unwrap().quick == 0 { String::new() } else { clean_frames(&v.frames).into() };
    if !p.codecs.contains(&codec_of(v)) {
        v.codec.clear();
    }
}

/// Puts the data of a live video in order.
pub fn check_live_video(v: &mut LiveVideo) -> Result<()> {
    let Some(p) = platform(&v.platform) else { refuse!("unknown_platform") };
    let bad = |s: &str, more: &[char]| s.contains([' ', '\t', '\r', '\n', '"', '\'', '<', '>']) || s.contains(more);
    (v.key, v.address) = (v.key.trim().into(), v.address.trim().trim_end_matches('/').into());
    if !p.address.is_empty() {
        v.address.clear();
    } else if !url::Url::parse(&v.address).is_ok_and(|u| matches!(u.scheme(), "rtmp" | "rtmps") && u.has_host()) {
        refuse!("the_address_must_start_with_rtmp");
    }
    if v.key.is_empty() && p.kind != "custom" {
        refuse!("paste_the_key_of_the_live");
    }
    if bad(&v.key, &[]) || bad(&v.address, &[]) {
        refuse!("the_key_contains_characters_that_cannot_be_there");
    }
    (v.channel, v.app_id, v.app_secret) = (clean_channel(p.kind, &v.channel), v.app_id.trim().into(), v.app_secret.trim().into());
    match p.counts {
        "app" => {}
        "key" => v.app_id.clear(),
        _ => (v.channel, v.app_id, v.app_secret) = Default::default(),
    }
    if [&v.channel, &v.app_id, &v.app_secret].into_iter().any(|s| bad(s, &['/'])) {
        refuse!("the_key_contains_characters_that_cannot_be_there");
    }
    if !["yes", "no"].contains(&&*v.together) {
        v.together.clear();
    }
    if v.shape != "vertical" || p.wide {
        v.shape = "horizontal".into();
    }
    usual_quality(v);
    v.name = v.name.trim().into();
    if v.name.is_empty() {
        v.name = p.name.into();
    }
    Ok(())
}

/// Keeps the tests away from the real platforms: LIVE_ADDRESSES="twitch=rtmp://localhost:1951/live …"
pub(crate) fn address(p: &Platform, l: &LiveVideo) -> String {
    let test = std::env::var("LIVE_ADDRESSES").unwrap_or_default();
    let test = test.split_whitespace().filter_map(|x| x.split_once('=')).find(|(k, _)| *k == p.kind).map(|(_, u)| u);
    let to = test.unwrap_or(if p.address.is_empty() { &l.address } else { p.address });
    if l.key.is_empty() { to.into() } else { format!("{to}/{}", l.key) }
}

/// Turns the messages of the encoder into something that helps. None: there is nothing to say.
pub fn explain_video(s: &str) -> Option<base::Message> {
    let l = s.to_lowercase();
    let has = |xs: &[&str]| xs.iter().any(|x| l.contains(x));
    Some(match s {
        "" => return None,
        "too slow" => base::err("the_connection_of_this_server_is_too_slow", &[]),
        _ if has(&["name or service not known", "failed to resolve", "failed to lookup", "no address associated"]) => {
            base::err("the_address_of_the_platform_does_not_exist", &[])
        }
        _ if has(&["connection refused", "timed out", "no route", "unreachable"]) => base::err("the_platform_cannot_be_reached", &[]),
        _ if has(&["input/output error", "broken pipe", "connection reset", "end of file", "publish", "denied", "unauthorized", "closed", "invalid"]) => {
            base::err("the_platform_closed_the_connection", &[])
        }
        _ => base::err("the_live_stopped_error", &[("error", &s.rsplit('\n').next().unwrap_or(s))]),
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    /// A newer codec has its own shared video, with half the weight, and only where the platform takes it.
    #[test]
    fn newer_codecs() {
        let live = |id, platform: &str, codec: &str| LiveVideo {
            id,
            platform: platform.into(),
            quality: "720".into(),
            shape: "horizontal".into(),
            codec: codec.into(),
            ..Default::default()
        };
        let l = [live(1, "youtube", ""), live(2, "youtube", "hevc"), live(3, "custom", "hevc"), live(4, "twitch", "hevc"), live(5, "youtube", "av1")];
        let s = shared_videos(&l);
        assert_eq!(s.iter().map(|x| (x.codec, &x.lives[..])).collect::<Vec<_>>(), [("", &[1, 4][..]), ("hevc", &[2, 3][..])]);
        let (plain, hevc) = (&s[0].encoded, &s[1].encoded);
        assert_eq!((plain.codec, hevc.codec, hevc.video * 2, s[1].video * 2), (Codec::H264, Codec::Hevc, 4000, 4000));
        let mut odd = live(1, "youtube", "vp9");
        usual_quality(&mut odd);
        assert_eq!(odd.codec, "");
    }

    #[test]
    fn what_each_platform_takes() {
        for p in PLATFORMS.iter() {
            assert!(p.takes(p.quality).is_some(), "{} starts with a quality it does not take", p.kind);
            for (i, q) in p.qualities.iter().enumerate() {
                assert!(quality(q.id).is_some() && (q.quick == 0 || q.quick >= q.video), "{} {}", p.kind, q.id);
                assert!(i == 0 || q.video <= p.qualities[i - 1].video, "{}: {} weighs more than the one above", p.kind, q.id);
            }
        }
        let insta = platform("instagram").unwrap();
        let full = Quality { size: Size::new(1080, 1920), video: 6000, audio: 256, rate: 44100, steady: true, ..Default::default() };
        assert_eq!(insta.send("1080", "vertical", 0), full);
        assert_eq!(insta.send("2160", "vertical", 0), Quality { size: Size::new(720, 1280), ..full }); // more than it takes: the usual one
    }

    #[test]
    fn one_video_for_several() {
        let live =
            |id, platform: &str, quality: &str| LiveVideo { id, platform: platform.into(), quality: quality.into(), shape: "horizontal".into(), ..Default::default() };
        assert!(shared_videos(&[live(1, "youtube", "1080")]).is_empty());
        let mut l = vec![live(1, "youtube", "1080"), live(2, "twitch", "720"), live(3, "telegram", "720")];
        let s = shared_videos(&l);
        assert_eq!((s.len(), s[0].quality, &s[0].lives[..], s[0].video, s[0].audio), (1, "720", &[1, 2][..], 4500, 320));
        assert!(s[0].encoded.steady && s[0].encoded.rate == 44100 && !s[0].encoded.seconds);
        l[2].together = "yes".into();
        let s = shared_videos(&l);
        assert_eq!((s[0].lives.len(), s[0].video, s[0].encoded.seconds), (3, 3700, true));
        l[0].frames = "60".into();
        l[1].frames = AUTOMATIC.into();
        l.pop();
        let s = shared_videos(&l);
        assert_eq!((s[0].frames, s[0].video), ("60", 6000));
    }

    #[test]
    fn messages_that_help() {
        let say = |s: &str| explain_video(s).map(|e| e.say("en"));
        assert_eq!(say(""), None);
        assert_ne!(say("Connection refused"), say("too slow"));
        assert!(explain_video("one\nsomething odd").unwrap().pack().contains("something odd"));
    }
}
