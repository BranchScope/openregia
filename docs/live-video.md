# Live video

Your station can also be a live video, on YouTube, Twitch, Instagram, Facebook, Telegram, Kick, TikTok and any service that accepts RTMP. OpenRegia draws the picture by itself: the track on air with its cover, the artist, the progress, what comes next, and bars that move with the music. There is nothing to install and no computer to leave on.

Everything here is under **Integrations > Live video**.

## Going live on a platform

1. Press **Add a platform** and choose it.
2. Follow the steps in the window: they say where that platform keeps its stream key.
3. Paste the key, choose the quality, and press **Go live**.

From then on the live starts and stops with the station. If the platform hangs up, OpenRegia says why and tries again by itself. The key stays hidden: nobody can read it back from the control panel.

| Platform | Shape | Good to know |
|---|---|---|
| YouTube | Horizontal | The first time, YouTube can take up to 24 hours to turn on live streams |
| Twitch | Horizontal | The key stays the same |
| Facebook | Horizontal | Turn on the persistent key, or it changes at every live |
| Telegram | Horizontal | Works in channels and groups, from the live stream menu |
| Kick | Horizontal | Copy both the address and the key |
| Instagram | Vertical | From a computer, with a professional account. The key changes at every live |
| TikTok | Vertical | Only some accounts get a key, and it changes at every live |

Every platform can have its own shape and quality, and you can change both at any time.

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

**Let people watch the station** adds a Watch button to the public page. It is off at first, because every person who watches takes bandwidth from your server: 100 people at 480p are about 130 Mbit/s. On YouTube or Twitch, one copy leaves your server no matter how many people watch.

## What the server needs

One quality at 720p takes about 10% of a processor core, and 1080p about 14%. Platforms with the same shape and quality share the same picture, so adding another one costs almost nothing but bandwidth.

| Quality | Upload for each platform |
|---|---|
| 1080p | 4.7 Mbit/s |
| 720p | 2.7 Mbit/s |
| 480p | 1.3 Mbit/s |
| 360p | 0.8 Mbit/s |

If the processor cannot keep up, the page tells you.

## Music rights

The licenses of a web radio usually do not cover these platforms. They recognize music by themselves and can mute, block or take down a live that contains tracks you do not own the rights to, and repeated reports can cost you the account. Check your agreements, or use music you have the rights to.
