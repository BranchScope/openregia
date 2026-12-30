# Live video

Your station can also be a live video, on YouTube, Twitch, Instagram, Facebook, Telegram, Kick, TikTok and any service that accepts RTMP. OpenRegia draws the picture by itself: the track on air with its cover, the artist, the progress, what comes next, and bars that move with the music. There is nothing to install and no computer to leave on.

Everything here is under **Integrations > Live video**.

## Going live on a platform

1. Press **Add a platform** and choose it.
2. Follow the steps in the window: they say where that platform keeps its stream key.
3. Paste the key, choose the quality, and press **Go live**.

From then on the live starts and stops with the station. If the platform hangs up, OpenRegia says why and tries again by itself. If the connection breaks it waits 12 seconds first: the platform has to notice that the old stream is gone, or people would see an empty picture. The key stays hidden: nobody can read it back from the control panel.

| Platform | Shape | Good to know |
|---|---|---|
| YouTube | Horizontal | The first time, YouTube can take up to 24 hours to turn on live streams |
| Twitch | Horizontal | The key stays the same |
| Facebook | Horizontal | Turn on the persistent key, or it changes at every live |
| Telegram | Horizontal | Works in channels and groups, from the live stream menu |
| Kick | Horizontal | Copy both the address and the key |
| Instagram | Vertical | From a computer, with a professional account. The key changes at every live |
| TikTok | Vertical | Only some accounts get a key, and it changes at every live |

Every platform can have its own shape and quality, and you can change both at any time. The sound comes from the best address of your station: with one at 320 kbit/s, the live has it too.

### The best each platform takes

You can choose any quality from 360p up to the best the platform accepts. OpenRegia sends as much as it takes for that size, in Mbit/s:

| Picture | 2160p | 1440p | 1080p | 720p | 480p | 360p |
|---|---|---|---|---|---|---|
| YouTube | 42 | 21 | 14 | 8 | 4 | 4 |
| Twitch |  |  | 6 | 4.5 | 2.5 | 1.2 |
| Instagram |  |  | 6 | 6 | 3 | 2.25 |
| Facebook |  |  | 6 | 4 | 2 | 1 |
| Telegram |  |  |  | 3.7 | 2 | 1 |
| Kick |  |  | 8 | 6 | 3 | 1.5 |
| TikTok |  |  | 4 | 4 | 2 | 1 |
| Another address | 25 | 12 | 6 | 4 | 2 | 1 |

The sound goes out in stereo at up to 320 kbit/s, or 256 on Instagram and Facebook, which stop there, and on Kick and TikTok. The picture has 30 frames a second everywhere.

- **YouTube, Instagram and Facebook** publish these numbers. YouTube gets less than that while the picture hardly moves.
- **Twitch, Instagram, Facebook and Kick** always get the same weight, second after second, because that is what they work best with.
- **TikTok** publishes no limits, so OpenRegia stays on the safe side.
- **Telegram** shows every live at 1280x720, whatever it receives, and stretches the vertical ones. Its apps read only the first 512 KB of every second, and what does not fit is lost, sound included: the music seems to slow down. That is why OpenRegia always stays under that size.

Almost every platform compresses the live again for whoever watches. What you send is the best they can start from, not what arrives on a phone.

## Tracks with a video

Upload an MP4, MKV, MOV or WebM file with your music. The radio plays its sound like any other track, and the live video shows its picture, in time with the music, with the title in a strip at the bottom. Videos can also stay on an [external storage](storage.md).

## Scrolling lyrics

Turn on **Scrolling lyrics** and the words follow the music, line by line, next to the cover. OpenRegia finds the exact point of the track by comparing the sound, so they stay in time even after a crossfade or a trimmed start.

![The live video: the lyrics scroll next to the cover, and the line being sung is darker](img/live-video.webp)

The words come from two places:

- **The track itself.** Paste lyrics with their times (the LRC format, lines like `[01:23.45]The words`) under **Lyrics** in the details of the track. The ones already inside the file are read too.
- **[LRCLIB](https://lrclib.net)**, a free archive written by its users, if you turn on **Look for the missing ones online**. It receives only the artist and the title. OpenRegia takes only lyrics written for a recording of the same length, and keeps them, so it looks for each track once.

A track without times shows the usual picture, and so do live DJs and tracks with their own video.

Lyrics are protected by copyright. LRCLIB does not ask for money, but it does not give a license to show them in public either, which is why both options are off at first. The big apps buy that license from companies like Musixmatch, with contracts made for businesses. If you have such an agreement, paste the lyrics they give you here.

## On your own page

**Let people watch the station** adds a Watch button to the public page. It is off at first, because every person who watches takes bandwidth from your server: 100 people at 720p are about 290 Mbit/s. On YouTube or Twitch, one copy leaves your server no matter how many people watch.

## What the server needs

On a recent processor, one live at 720p takes about a fifth of a core, 1080p a third, 1440p two thirds and 2160p a core and a half. Each platform gets a video made for its own limits, so count each one. The public page and the calls share the same picture when they have the same quality.

| Quality | Public page and calls |
|---|---|
| 1080p | 3.5 Mbit/s |
| 720p | 2.9 Mbit/s |
| 480p | 1.6 Mbit/s |
| 360p | 0.9 Mbit/s |

If the processor cannot keep up, the page tells you. On a virtual server, check that it sees the real processor: with a generic one, often called "QEMU Virtual CPU", the same video costs about six times as much. Where the provider lets you choose, set the type of the processor to `host`.

## Music rights

The licenses of a web radio usually do not cover these platforms. They recognize music by themselves and can mute, block or take down a live that contains tracks you do not own the rights to, and repeated reports can cost you the account. Check your agreements, or use music you have the rights to.
