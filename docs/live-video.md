# Live video

Your station can also be a live video, on YouTube, Twitch, Instagram, Facebook, Telegram, Kick, TikTok and any service that accepts RTMP. OpenRegia draws the picture by itself: the track on air with its cover, the artist, the progress, what comes next, and bars that move with the music. There is nothing to install and no computer to leave on. If you have one with a graphics card, though, [it can do the heavy work](#made-by-your-computer) in place of the server.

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

Every platform can have its own shape and quality, and you can change both at any time. The sound is taken [before any address compresses it](sound.md).

If the station has a [TV](tv.md), a platform can get that in place of the radio.

### The best each platform takes

You can choose any quality from 360p up to the best the platform accepts. OpenRegia sends as much as it takes for that size:

| Picture | 2160p | 1440p | 1080p | 720p | 480p | 360p |
|---|---|---|---|---|---|---|
| YouTube | 42 Mbit/s | 21 Mbit/s | 14 Mbit/s | 8 Mbit/s | 4 Mbit/s | 4 Mbit/s |
| Twitch | not accepted | not accepted | 6 Mbit/s | 4.5 Mbit/s | 2.5 Mbit/s | 1.2 Mbit/s |
| Instagram | not accepted | not accepted | 6 Mbit/s | 6 Mbit/s | 3 Mbit/s | 2.25 Mbit/s |
| Facebook | not accepted | not accepted | 6 Mbit/s | 4 Mbit/s | 2 Mbit/s | 1 Mbit/s |
| Telegram | not accepted | not accepted | not accepted | 3.7 Mbit/s | 2 Mbit/s | 1 Mbit/s |
| Kick | not accepted | not accepted | 8 Mbit/s | 6 Mbit/s | 3 Mbit/s | 1.5 Mbit/s |
| TikTok | not accepted | not accepted | 4 Mbit/s | 4 Mbit/s | 2 Mbit/s | 1 Mbit/s |
| Another address | 25 Mbit/s | 12 Mbit/s | 6 Mbit/s | 4 Mbit/s | 2 Mbit/s | 1 Mbit/s |

The sound goes out in stereo at up to 320 kbit/s, or 256 on Instagram and Facebook, which stop there, and on Kick and TikTok. The picture has 30 frames a second, or [50 or 60](#50-or-60-frames-per-second) if you want.

- **YouTube, Instagram and Facebook** publish these numbers. YouTube gets less than that while the picture hardly moves.
- **Twitch, Instagram, Facebook and Kick** always get the same weight, second after second, because that is what they work best with.
- **TikTok** publishes no limits, so OpenRegia stays on the safe side.
- **Telegram** shows every live at 1280x720, whatever it receives, and stretches the vertical ones. Its apps read only the first 512 KB of every second, and what does not fit is lost, sound included: the music seems to slow down. That is why OpenRegia always stays under that size.

Almost every platform compresses the live again for whoever watches. What you send is the best they can start from, not what arrives on a phone.

### 50 or 60 frames per second

From version 1.9.0, in the window of each live there is **Frames per second**: 30, 50, 60 or **Automatic**. With more frames the bars, the lyrics that scroll and the videos of the tracks move more smoothly. A cover that stays still looks the same.

| Picture at 50 or 60 | 2160p | 1440p | 1080p | 720p | 480p | 360p |
|---|---|---|---|---|---|---|
| YouTube | 50 Mbit/s | 34 Mbit/s | 17 Mbit/s | 8 Mbit/s | 30 only | 30 only |
| Twitch | not accepted | not accepted | 6 Mbit/s | 6 Mbit/s | 30 only | 30 only |
| Instagram | not accepted | not accepted | 30 only | 6 Mbit/s | 30 only | 30 only |
| Facebook | not accepted | not accepted | 9 Mbit/s | 6 Mbit/s | 3 Mbit/s | 1.5 Mbit/s |
| Kick | not accepted | not accepted | 8 Mbit/s | 8 Mbit/s | 30 only | 30 only |
| Another address | 35 Mbit/s | 18 Mbit/s | 9 Mbit/s | 6 Mbit/s | 3 Mbit/s | 1.5 Mbit/s |

- **Telegram and TikTok** do not say that they take more than 30, so there the choice is missing.
- **50** is for whoever works with cameras and videos made in Europe, which often have 25 or 50. For everything else choose 60.
- **Automatic** decides when the video starts: 60 if the processor has been less than half busy in the last minutes, 30 otherwise. If it cannot keep up it goes back to 30 by itself.
- **With one video for several platforms**, the frames are those that all of them accept.
- The [calls](calls.md) on Telegram, the video that your server makes for the public page and the video of a whole show have the same choice. When the device of whoever watches draws the video, it already follows its own screen: 60 on most phones, 120 on some.

### One video for several platforms

From version 1.8.0. Each platform normally gets a video made for its own limits, and the server encodes one for each. With **Send the same video to every platform**, in **Integrations > Live video**, it encodes a single one and sends it to all of them: YouTube, Twitch, Facebook and Kick together weigh on the processor as one live.

- **The quality** is the highest that all of them accept, and never higher than the lowest you chose. With YouTube, Twitch, Facebook and Kick at 1080p it is 1080p at 6 Mbit/s. YouTube alone would take 14: leave it apart if that matters to you.
- **Who takes part** is up to you: every live has a switch in its window. Telegram stays apart unless you turn it on, because it takes at most 720p at 3.7 Mbit/s and the others would go down to that.
- **Horizontal and vertical** lives do not mix: they are two different pictures.
- The lives that are off count too. This way turning one on or off never interrupts the others.

The bandwidth stays the same: every platform still gets its own copy.

### Updates do not interrupt the lives

From version 1.8.0 the connections with the platforms are held by a small program of its own, the **carrier**, installed next to OpenRegia. There is nothing to turn on.

- While OpenRegia is updated, restarted or repairing itself, the platforms keep receiving the live: a card in the colors of your station says **We'll be right back**, or your own words from **Settings > Appearance**. There is no sound in the meantime. Then the live goes on, on the same connection and with the same clock, so the players of the people watching have nothing to start again.
- The card stays for ten minutes at most. If OpenRegia is not back by then, the live ends properly.
- An update leaves the carrier alone. It is replaced only when the carrier itself changes: the news of that version say so, and that time the lives start again.
- The stream keys reach the carrier when a live starts, and stay in its memory. It writes nothing on the disk, and nobody can reach it from the network.
- `./openregia.sh stop`, turning the computer off, turning a live off and changing its quality still end the live, or start it again.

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

## The look

**Change the look: move the pieces** opens the editor. Drag cover, title, bars, lyrics and the rest where you want them, and pull the white dot to make a piece larger or smaller. The switch next to each piece takes it out of the video or puts it back, and the pencil opens its settings. You can also add the logo, a tagline or a text of yours, and write them right there.

There are four videos: horizontal and vertical, with and without lyrics. With **Change all the videos together**, on at the beginning, what you add, take out or align changes in all of them, and each one keeps its own places. Turn it off to change only the one on screen. If they show different things, **Make them all like this one** puts them in step.

**Back to the usual places** undoes everything. The lives that are on, the Telegram calls and whoever is watching on your page take the new look as soon as you save.

## Comments of the lives

During a live the **Studio** shows the comments of every platform in one list. Press **Show in the video** on the ones you like: they stay in the picture for twelve seconds, everywhere at once.

| Platform | What it needs |
|---|---|
| Twitch | The name of the channel, in the live |
| YouTube | The channel, or the link of the live, and the API key used to [count who is watching](#who-is-watching) |
| Kick | The app used to count who is watching. In its settings turn on the webhooks and write `https://your-domain/api/kick` |
| Telegram | The linked account, as for [counting](#who-is-watching) |
| Facebook, Instagram, TikTok, others | They keep their comments to themselves |

If a platform sends no comments, the Studio says which one and what is missing.

**YouTube shows only the public lives of a channel.** If yours is unlisted, write its link in place of the name of the channel: edit the live and paste it under **Channel**. A private live cannot be read, neither for the comments nor for the viewers.

Comments stay in memory while the live is on, and are not saved. The free key of YouTube allows only so many questions a day, so OpenRegia asks it only while somebody has the Studio open.

## Cameras

During a show the video can show whoever hosts it and the guests. In the **Studio** you choose where they go, large, in place of the cover, in a corner or where you drag them, and see it before you go live. How it works is in [Shows, alerts and guests](shows.md#cameras).

## The video of a whole show

From version 1.7.0, **Integrations > Live video > Keep the video of each live show** keeps what people saw: cameras, covers, comments, from the first to the last minute. When the show ends you find it under **DJs and recordings**, next to the recording, to watch or download.

- If the show is already going live on a platform, the same video is written to a file too, at its quality, with no more work for the server. Otherwise the server makes one at the quality you choose, as for [any live](#what-the-server-needs).
- The page says how much an hour takes on the disk. Under 3 GB free OpenRegia stops keeping videos, so there is room for the music.
- Deleting the recording deletes its video too. It is off to begin with, and only those who manage the station can watch it.

## On your own page

**Let people watch the station** adds a Watch button to the public page. You choose who makes the video:

- **The device of whoever watches**, the usual choice. The server sends only the cover, the lyrics and how the bars move, less than a kilobyte a second, and the phone or computer draws the rest. While the page is hidden, nothing. The picture is as sharp as the screen, it is in time with the radio because the sound is the radio itself, and a thousand people cost your server almost nothing more than a thousand listeners. You don't need a CDN. While a [camera](shows.md#cameras) is on, that travels too.
- **Your server**, if people should also see the video of the tracks that have one. Every person who watches takes bandwidth: 100 people at 720p are about 330 Mbit/s. This video runs a few seconds behind the radio. On YouTube or Twitch, one copy leaves your server no matter how many people watch.

## Who is watching

**Statistics > Platforms** shows how many people follow you on each platform, during the live and over time, next to the listeners of your own page. OpenRegia asks each platform once a minute. Only some of them answer:

| Platform | What it needs |
|---|---|
| Telegram | An account that belongs to the channel, linked under [Calls](calls.md) |
| Kick, Twitch | A free app of yours on that platform: the window of the live says where to create it |
| YouTube | A free API key |
| Facebook, Instagram, TikTok, others | Nothing works: they do not tell other programs |

The keys go in the live itself, under **Count who's watching**. Without them the live works just the same. The numbers say how many people are there, not who: that is why they do not count among the different people.

## The address in the picture

The address of the station is in the top corner, so people know where to find you. To take it away turn off **Show the address of the station at the top**.

## Made by your computer

_From version 1.10.0._ Drawing and encoding the video is the heaviest work your server does. A computer of yours with a graphics card can do it instead, and the server is left with the sound. It is under **Integrations > Live video > Make the videos on your computer**.

1. Press **Add a computer** and give it a name. If you know how much its line can send, write it: what does not fit is made by the server.
2. The window asks which computer it is and gives you its program, for Windows, Mac or Linux. Open it there. As soon as it connects the page says so, and which card it encodes with.
3. That's all. The lives that are on move to that computer by themselves, without a break.

**If the computer goes off or loses its line, the server takes over** within a second or two: whoever watches sees no jump, and the platforms notice nothing. When the computer comes back it takes the video again.

| Two lives, 1080p at 60 and 720p at 30, and the page | Made by the server | Made by the computer |
|---|---|---|
| Processor of the server | 64% of a core | 24% of a core |
| Memory of the server | 766 MB | 342 MB |
| Processor of the computer | none | 32% of a core |
| Its video encoder | none | 30% |
| From the server to the computer | none | 0.3 Mbit/s |

The computer had an NVIDIA RTX 5070 Ti. From there to the server go the finished videos, so its line needs in upload what the platforms receive: the page says how much, for what is on. The server then sends each one to its platform, as always.

**What it uses.** NVIDIA, Intel and AMD cards, and the encoder of Macs. Without any of them it uses the processor. The pictures are the same that the server would make: same look, comments, lyrics, cameras, and the videos of the tracks, which it reads from the server while they play.

**On Windows** the first time it stops with a blue window, because Windows does not know this program yet: press "More info", then "Run anyway". It also downloads [FFmpeg](https://ffmpeg.org), which encodes the videos, from its project on GitHub, about 200 MB, and checks that it is the right file. **On Mac and Linux** you install FFmpeg yourself: the window gives you the command.

**Good to know**

- Leave its window open. The first time it asks whether to start by itself when you turn on the computer.
- When the server is updated, the program updates itself from the server.
- The program has a key in it: whoever has that file can take the place of your computer. If it ends up in the wrong hands, **Give it a new key** closes the old one. The key does not open the control panel, and the program never receives your stream keys.
- You can add up to five computers. One works at a time, and another takes its place when it leaves.
- With a computer connected, **Automatic** frames per second means 60.
- It makes every live video of the station: the ones for the platforms, for the public page, for the Telegram calls, and the one you [keep of a whole show](#the-video-of-a-whole-show).

So far it has been tried with an NVIDIA card, with the program for Linux. The one for Windows has been run under Wine, which stands in for Windows on Linux: it gets FFmpeg, makes the video, starts with the computer and updates itself. It has not been tried on real Windows yet. The one for Mac comes from the same code and has been built, but not run. If you try them, [tell us how it went](https://github.com/BranchScope/openregia/issues).

## What the server needs

On a recent processor, one live at 720p takes about 8% of a core, 1080p 13%, 1440p 20% and 2160p 39%, with the cover and the bars. At [60 frames per second](#50-or-60-frames-per-second) it is 15%, 25%, 40% and 78%, and at 50 a little less. Before version 1.7.1 it was about half as much again. A camera or the video of a track asks for more while it is on: a film that fills the picture in 2160p at 60 keeps almost four cores busy. Each platform gets a video made for its own limits, so count each one, unless they [share one](#one-video-for-several-platforms). The calls and the video the server makes for the public page share the same picture when they have the same quality and the same frames.

| Quality | Public page and calls |
|---|---|
| 2160p | 9.3 Mbit/s |
| 1440p | 6.3 Mbit/s |
| 1080p | 4.3 Mbit/s |
| 720p | 3.3 Mbit/s |
| 480p | 1.6 Mbit/s |
| 360p | 0.9 Mbit/s |

At 50 or 60 frames these numbers grow by a quarter.

If the processor cannot keep up, the page tells you. On a virtual server, check that it sees the real processor: with a generic one, often called "QEMU Virtual CPU", the same video costs about six times as much. Where the provider lets you choose, set the type of the processor to `host`.

## Music rights

The licenses of a web radio usually do not cover these platforms. They recognize music by themselves and can mute, block or take down a live that contains tracks you do not own the rights to, and repeated reports can cost you the account. Check your agreements, or use music you have the rights to.
