<p align="center"><img src="docs/img/logo.svg" width="96" alt=""></p>
<h1 align="center">OpenRegia</h1>
<p align="center"><b>Your own web radio, on your own server.</b><br>
Upload music, build the schedule, go live from the browser and see what people actually listen to.</p>

<p align="center">
<a href="https://github.com/BranchScope/openregia/actions/workflows/ci.yml"><img src="https://github.com/BranchScope/openregia/actions/workflows/ci.yml/badge.svg" alt="Checks"></a>
<a href="https://github.com/BranchScope/openregia/releases/latest"><img src="https://img.shields.io/github/v/release/BranchScope/openregia" alt="Latest release"></a>
<a href="https://t.me/openregia"><img src="https://img.shields.io/badge/Telegram-news-26A5E4?logo=telegram&logoColor=white" alt="News on Telegram"></a>
<a href="LICENSE"><img src="https://img.shields.io/github/license/BranchScope/openregia" alt="License: AGPL-3.0"></a>
</p>

<p align="center"><b>English</b> | <a href="README.it.md">Italiano</a></p>

<a href="https://cdn.jsdelivr.net/gh/BranchScope/openregia@showcase/en-wide.mp4"><picture>
  <source media="(prefers-reduced-motion: reduce)" srcset="https://raw.githubusercontent.com/BranchScope/openregia/showcase/en-wide.webp">
  <source media="(max-width: 700px)" type="image/avif" srcset="https://raw.githubusercontent.com/BranchScope/openregia/showcase/en-tall.avif">
  <source type="image/avif" srcset="https://raw.githubusercontent.com/BranchScope/openregia/showcase/en-wide.avif">
  <img src="https://raw.githubusercontent.com/BranchScope/openregia/showcase/en-wide.webp" width="100%" alt="A tour of OpenRegia in about seven minutes: installing it, the music, files checked one by one, the energy of the day, the sound set by ear, the live studio, jingles made by themselves, talking up to the vocals, guests, voice messages, votes, live video with cameras, remote control, themes, shows, short videos, encrypted keys and statistics">
</picture></a>

<p align="center">Watch it with sound: <a href="https://cdn.jsdelivr.net/gh/BranchScope/openregia@showcase/en-wide.mp4">wide</a> or <a href="https://cdn.jsdelivr.net/gh/BranchScope/openregia@showcase/en-tall.mp4">for the phone</a></p>

OpenRegia is a free, self-hosted web radio management suite. One command installs everything a station needs: the AutoDJ, the streaming server, the live studio, public pages and statistics. One server can run several stations.

It is inspired by [AzuraCast](https://www.azuracast.com), which showed how friendly a self-hosted radio can be. OpenRegia starts from the same idea with a new engine, written in Go and React, and takes it further: [what is different](docs/azuracast.md).

The interface speaks **17 languages** and follows the browser of each person: Chinese, Dutch, English, French, German, Italian, Japanese, Polish, Portuguese, Romanian, Russian, Spanish, Turkish, Ukrainian, and even Barese, Neapolitan and Venetian. Every translation is [a single, readable file](CONTRIBUTING.md#translations), so adding or correcting yours is easy.

## Install

You need a computer or server that can run [Docker](https://docs.docker.com/get-docker/): Linux, macOS or Windows, on Intel/AMD or ARM. 2 GB of RAM is a comfortable start, and [1 GB can do](docs/upkeep.md#a-server-with-1-gb-of-memory). [Where to install it](docs/hosting.md) says what to click at the most common providers, and on the router at home.

**Linux and macOS**

```sh
mkdir openregia && cd openregia
curl -fsSL https://raw.githubusercontent.com/BranchScope/openregia/main/openregia.sh -o openregia.sh
bash openregia.sh install
```

Before it touches anything, the script [looks at the computer](docs/hosting.md#the-check-before-installing) and says what is wrong and how to fix it. If Docker is missing on Linux, it offers to install it.

**Windows**, from PowerShell, with Docker Desktop running:

```powershell
mkdir openregia; cd openregia
irm https://raw.githubusercontent.com/BranchScope/openregia/main/openregia.ps1 -OutFile openregia.ps1
powershell -ExecutionPolicy Bypass -File openregia.ps1 install
```

At the end you get a link to create your administrator account. It contains a one-time code, so nobody else can take over a fresh server. You can start with a demo station that is already on air, or with an empty one.

### Your domain and HTTPS

Point your domain to the server with a DNS record of type A, then either install with `--domain radio.example.com` or type it later under **System > Settings**. The Let's Encrypt certificate arrives and renews by itself. Until then the radio works on the server's IP address.

Browsers only allow the microphone on secure pages, so going live from the browser needs HTTPS (or `localhost`).

With **Always send visitors to HTTPS**, in **System > Settings**, whoever came once over HTTPS goes there directly from then on. An old radio receiver may not know today's encryption: give it the address with the port, like `http://radio.example.com:8000/listen/…`. From version 1.8.1 that port answers over HTTPS too.

### Ports

| Port | Used for |
|---|---|
| 80, 443 | Management, public pages and listening |
| 8000 | Direct listening, DJs with BUTT, Mixxx and other Icecast software, [OBS](docs/going-live.md#from-obs-and-other-video-programs) |
| 8000 UDP | OBS with SRT. Better sound and pictures for guests and phone calls on a bad line |
| 8001 | DJs with Shoutcast v1 software |
| 2022 | SFTP, to upload a lot of music at once |

Listeners only need 80 and 443. Until version 1.9 port 8000 was only TCP: if you have a firewall, open it for UDP too when you need it. To change a port, edit `.env` and run `./openregia.sh start`.

## Day to day

| Command | What it does |
|---|---|
| `./openregia.sh update` | Backs up your data and moves to the latest version |
| `./openregia.sh backup --media` | Saves everything in `./backups`; without `--media`, everything except the music |
| `./openregia.sh restore FILE` | Puts everything back as it was in that backup |
| `./openregia.sh recovery-code` | Makes the code that opens keys and passwords if this server gets lost |
| `./openregia.sh reset-password you@example.com` | Lets you back in when you forget the password |
| `./openregia.sh logs` | Shows what is happening. To ask somebody for help there is [a file without names and keys](docs/upkeep.md#ask-for-help) |
| `./openregia.sh uninstall` | Stops everything, and asks before deleting any data |

On Windows the commands are the same, with `openregia.ps1`.

## What it does

![The statistics page: a ranking of the most listened playlists](docs/img/playlists.webp)

**For the station**

- **AutoDJ**: playlists that shuffle, play in order, or run every few songs, every few minutes or at an exact minute; blocks, jingles, remote streams, and a weekly calendar. Every song in the queue tells you why it was picked.
- **[Playlists that fill themselves](docs/playlists.md)** from the rules you write, and a mix that joins the tracks on the beat, like a DJ.
- **[The clock of the radio](docs/clock.md)**: draw a typical hour once and the station does it by itself, on time. A dress rehearsal shows what would go on air tonight, with the gaps and the repeats to fix.
- **[Special periods](docs/clock.md#special-periods)**: the programming of Christmas or of a festival, prepared now. It begins on its day and, once it is over, everything is as it was before.
- **[A week in ten minutes](docs/clock.md#a-week-in-ten-minutes)**: answer a few questions, and playlists, hours and clocks are ready, made from your music. You correct them, and only then they go on air.
- **[Rotation and energy of the day](docs/clock.md#the-rotation-of-a-big-station)**: new music plays often, then less and less, and a curve says when it has to be calm and when loud. You hear [the transitions of tomorrow](docs/clock.md#the-transitions-heard-in-advance) in advance, and fix the ones you don't like.
- **Music library**: drag and drop or SFTP, folders linked to playlists, tag editing, start and end points on the waveform, M3U and CSV import and export. [The same recording twice](docs/playlists.md#the-same-recording-twice) is recognized from its sound, even under another name. Files that are [cut, distorted or only look good](docs/playlists.md#files-with-something-wrong) are found, and the [year, cover and codes that are missing](docs/playlists.md#details-that-are-missing) are looked up for you to accept. Loudness is leveled to EBU R128 and silence is trimmed without touching your files.
- **[Find music](docs/find-music.md)**: look for the songs you are missing, one by one or from the link of a Spotify playlist, and put them in the library. You choose the sources, and until you do OpenRegia asks nothing of anybody.
- **[Mail from the artists](docs/artists.md)**: who makes music sends you their tracks from a page of yours, and states that they own the rights. You hear them in a row and say yes or no.
- **Live**: a studio in the browser with two decks and a microphone, or BUTT, Mixxx and Shoutcast software. DJ accounts with their own hours, and one recording per session. With a few seconds of safety, [a key throws away](docs/going-live.md#the-key-that-saves-you) what should not have been said. Or [record a show in pieces](docs/going-live.md#a-show-recorded-in-pieces), only when you talk.
- **[The studio](docs/studio.md)**: jingle buttons for mouse, keyboard and MIDI, a radio voice without the noise of the room, voice messages from listeners, and shifts the DJs can swap. It counts [the seconds before the singing starts](docs/studio.md#talk-up-to-the-vocals), and a new DJ can [practice on it](docs/studio.md#the-practice-studio) without being heard. Behind a button there are [a full mixer](docs/studio.md#the-full-mixer-and-your-headphones), loops and two tracks at the same beat.
- **[The director's headset](docs/studio.md#the-directors-headset)**: somebody of the team follows the show from far away and talks in the ears of the host. With [real buttons](docs/studio.md#your-buttons) for the desk, and [hosts who change](docs/studio.md#change-hosts-without-a-gap) without a second of silence.
- **[If the host isn't there](docs/studio.md#if-the-host-isnt-there)**: after the minutes you say, something you chose goes on air. And at the end of each show [a sheet is already written](docs/studio.md#the-log-of-the-shift) for who comes next.
- **[Going live from anywhere](docs/going-live.md)**: from OBS with your own scenes, from a phone on a line that drops, or two hosts in two cities with the same desk. With a rundown minute by minute, a prompter on the phone, titles and your screen in the video, and phone calls from listeners (beta).
- **[Guests](docs/shows.md#guests-of-a-live-show)**: whoever you invite joins the show from their own browser, with a link and nothing to install, whatever network they are on. Their microphones can [balance themselves](docs/shows.md#microphones-that-balance-themselves), and with [several cameras](docs/cameras.md) the video follows who is speaking.
- **[Shows](docs/shows.md)**: a page for each one with hosts, times and past episodes, an alert on the phone when it starts, and a poster that goes out by itself before.
- **[Seasons and breaks](docs/shows.md#seasons-and-breaks)**: numbered episodes, a summer break with the day of the return, and a notification for who follows the show.
- **[Short videos](docs/shows.md#short-videos-for-social-media)**: the best moments of a recorded show, with the words written on them, ready for social media. The words are recognized on your server.
- **[Recordings that sound good by themselves](docs/going-live.md#recordings-that-sound-good-by-themselves)**: after a show the server takes the noise away, makes every voice as loud as the others and lowers the music under who speaks. The original stays.
- **[An editing desk](docs/desk.md)**: voices, music and effects on several tracks, in the browser. With [music beds](docs/desk.md#music-beds) that end when you stop talking, and [44 effects](docs/desk.md#the-box-of-effects) free of rights.
- **[The newsroom](docs/between-the-songs.md#the-newsroom)**: your news on one page, each with an end, read on air at its time by a voice or by one of you from the phone.
- **[In installments](docs/playlists.md#in-installments)**: an audiobook or a long concert goes on air a part a day, from where it was.
- **[Your voice between two songs](docs/between-the-songs.md#your-voice-between-two-songs)**, recorded from the computer or the phone, hearing how one ends and the other starts.
- **[Sponsors and announcements](docs/between-the-songs.md)**: recordings spread over the day with a report to hand over, and a synthetic voice that says the time, the weather, the news or what you write. It can also introduce the tracks when nobody is there. [Who listens from Milan](docs/between-the-songs.md#an-ad-for-each-area) can hear the sponsor from Milan. The [jingle factory](docs/between-the-songs.md#jingle-factory) puts a line, a voice, the music and an effect together. Each sponsor can have [a page of their own](docs/between-the-songs.md#a-page-of-their-own).
- **Listeners**: a public page with player, [song requests](docs/listeners.md#song-requests) that wait for your yes, votes, [a choice of the next track](docs/between-the-songs.md#listeners-choose-the-next-track), an [alarm clock](docs/shows.md#alarm-clock), messages to the studio, a list of tracks to play again (off until you turn it on), podcasts with RSS, and players to embed in your site.
- **[Speakers, TVs and Alexa](docs/speakers.md)**: from your page to a Chromecast or to an AirPlay speaker, and a skill of your own, so people can ask Alexa for your station by name.
- **[A shop, a bar, a waiting room](docs/speakers.md#a-shop-a-bar-a-waiting-room)**: a page for the tablet on the shelf, with announcements heard only there, and a notice when it goes silent.
- **[Get found](docs/listeners.md#get-found)**: what the directories of stations ask, ready to copy, and a look at what the one many apps read has about you.
- **[Quizzes, dedications and a weekly chart](docs/listeners.md)**: questions with a prize, answered from the page or in the comments of your lives; a few words with a request, shown to everybody after your yes; and the tracks people liked most, broadcast as a show if you want. A [listening test](docs/listeners.md#listening-test) asks what they think of a track before it joins the rotation. Whoever heard a song yesterday around three finds out what it was.
- **[Listen together](docs/listeners.md#listen-together)**: several devices play the same instant, without an echo, in the same house or far apart.
- **[Hearts and a chat](docs/listeners.md#my-tracks)**: people keep the tracks they like without signing up, and talk to each other in [a room next to the player](docs/listeners.md#the-listeners-room), where every message waits for your yes.
- **[Goals and thanks](docs/goals.md)**: what you need money for, how far you are, and a thank-you by name to those who give on Ko-fi, PayPal, Stripe or Buy Me a Coffee. The money never passes from here. In return they can have [an address of their own](docs/goals.md#an-address-of-their-own-for-supporters), without ads or with the best quality.
- **[Finding sponsors](docs/sponsors.md)**: a page with your numbers to send with a private link, the ad breaks you still have to sell, and quotes in PDF.
- **[A weekly letter](docs/shows.md#the-weekly-letter)** to those who ask for it, with the chart and what is coming, and [a plugin for WordPress](docs/listeners.md#in-your-wordpress-site) that puts the station in your site.
- **[Shows in common](docs/shows.md#shows-in-common-with-other-radios)**: two stations with OpenRegia broadcast the same show. At the right time yours moves over to the other, then goes back to its music without a hole.
- **[Editing from the words](docs/shows.md#editing-a-recording-from-its-words)**: take a sentence out of the text of a recording, and it disappears from the sound.
- **[Search the words](docs/shows.md#searching-what-was-said)**: find the minute where you talked about something, in every recording and podcast. From the words come [the chapters of an episode](docs/shows.md#chapters-of-an-episode) too.
- **[Live sports](docs/live-sports.md)**: score, clock and scorers in the video and on the page, kept from a phone at the field. And [the show in other languages](docs/languages.md), with an interpreter.
- **[Posters and posts](docs/posts.md)**: a picture for every show, event and episode in the colors of your station, and one place to publish on YouTube, Telegram and Mastodon. Nothing leaves before your yes.
- **[The past of your station](docs/memory.md)**: what was on air a year ago, ready to play again, and who was a guest, show by show.
- **[Old recordings](docs/memory.md#old-recordings)**: the tapes of thirty years ago, mended, written down and dated. The pieces you choose go in [an archive open to everybody](docs/memory.md#open-archive), without the music.
- **[Events](docs/shows.md#events)**: nights, concerts and special shows on your page, with "I'll be there", the calendar and a reminder on the phone.
- **[The audience in the room](docs/studio.md#the-audience-in-the-room)**: a code on the screen of the venue, and who is there votes, applauds and writes from their phone.
- **[Themes](docs/themes.md)**: six ready-made looks for the public page, and an editor to make your own by dragging blocks around, with your texts, pictures and buttons.
- **Statistics**: which songs and playlists people really listen to, when they tune in, what makes them leave, [what to change](docs/statistics.md), where they are and on which device, and how many follow you on Telegram, YouTube, Twitch and Kick. Every chart has its table of numbers, and the rankings download as CSV.
- **[What the numbers say](docs/statistics.md#how-many-on-saturday-night)**: how many people will listen on Saturday night, the minute they left, which of two clocks keeps more of them, and podcasts [counted as advertisers want](docs/statistics.md#podcasts-counted-properly).
- **[The story of the year](docs/statistics.md#the-story-of-the-year)**: the hours, the tracks and the sleepless nights of your station, with a picture to share, and [their own](docs/listeners.md#their-year) for each person who listens.
- **[The month on one page](docs/statistics.md#the-month-on-one-page)**: listeners, tracks, best moments and what to try next, for you and for your sponsors, sent by itself if you want.
- **Your stations together**: pick a main one for the front page, and let each station recommend the others, at the times and in the form you choose.
- **[Reports for collecting societies](docs/reports.md)**, with the missing composers and codes looked up for you, and [a recording of everything that goes on air](docs/reports.md#a-recording-of-everything-that-goes-on-air) if you want one.
- **Light and dark, big or small**: every page follows your system or the theme you pick, and the control panel grows with your screen or to the size you like.
- **[Your control panel](docs/control-panel.md)**: each person chooses what they see and in which order, one box finds everything and does it too, the guide of every page opens beside it, and two people work on the same playlist without erasing each other.

![Six themes for the public page: Classic, Tuning dial, Poster, Cassette, Sky and Album cover](docs/img/themes.webp)

**For the server**

![The live video: cover, title, scrolling lyrics and bars that move with the music](docs/img/live-video.webp)

- **[Live video](docs/live-video.md)**: the station goes live on YouTube, Twitch, Instagram, Facebook, Telegram and more, horizontal or vertical. OpenRegia draws the picture by itself and uses about an eighth of a processor core, or [a computer of yours](docs/live-video.md#made-by-your-computer) with a graphics card does it for the server, or [the graphics card of the server](docs/live-video.md#made-by-the-graphics-card-of-the-server) itself; on your own page the devices of whoever watches draw it, so the server has almost nothing to do. Tracks can have their own video, or lyrics that scroll in time with the music. During a show it can show the host and the guests, and the comments of every platform, and you can keep the whole show as a video. You place each piece where you want it.
- **[The sound as it is in your files](docs/sound.md)**: nothing is compressed on the way except once, at the end, by each address. A window shows administrators what is going out right now, measured: levels, bitrates, listeners, every video and the server. If you want to change it, you [set it by ear](docs/sound.md#the-sound-of-the-station-set-by-ear), also [address by address](docs/sound.md#a-different-sound-for-each-address). If your music is at 48 kHz, [the whole chain can be too](docs/sound.md#441-or-48-khz).
- **[How it sounds to them](docs/sound.md#how-it-sounds-to-them)**: hear your station from a phone, a car or the ceiling of a shop, and read what is lost.
- **[Listening in a tunnel](docs/sound.md#listening-in-a-tunnel)**: on a phone the page keeps a minute of the station aside, and the music goes on where there is no line.
- **[Remote control on Telegram](docs/remote-control.md)**: skip a track, turn a live on, read the messages or go on air with a voice message, from your phone.
- **[Telegram and Discord calls](docs/calls.md)**: a bot plays the station in the voice chat of your group or in a voice channel, with a command. On Telegram with the video too.
- **[Music on external storage](docs/storage.md)**: a storage box, a NAS or an S3 bucket holds the files, and the server only does the streaming. Moving a library happens while the station plays, and a second copy steps in if the first one stops answering.
- **[Standby server](docs/standby-server.md)**: a second machine copies everything and goes on air by itself if the first one stops, domain included. And with [a spare domain](docs/standby-server.md#a-spare-domain) the players go to another address when the first does not answer.
- MP3, AAC, AAC+, Ogg Vorbis, Opus, FLAC and HLS, crossfades, sound processing, relays to other servers.
- Users and roles, two-factor authentication, passkeys, API keys, audit log, and [a board](docs/studio.md#the-teams-board) for what the team has to do.
- **[Notifications](docs/notifications.md)** on your phone, by email, on Telegram, Discord, Slack, Mastodon, Bluesky, or to any address of yours: a new track, a DJ going live, a silence that lasts too long. And [an eye from outside](docs/notifications.md#an-eye-from-outside) tells you when the whole server is gone.
- **[The "on air" light](docs/smart-home.md)**: a lamp of your smart home turns red when the microphone opens, and the keys of a Stream Deck open it, play a jingle or skip a track.
- **[Automations](docs/automations.md)**: when something happens, do something. When a recording is ready, publish it and tell the team; at eleven at night, change playlist.
- **[Check-up and updates](docs/upkeep.md)**: one button tries everything and says what to fix, another moves to the new version and goes back by itself if it does not start. [Nobody notices](docs/upkeep.md#who-is-listening-does-not-notice): music, live videos and calls go on, and a page waits a few seconds.
- **[A page that says how the station is doing](docs/upkeep.md#a-page-that-says-how-the-station-is-doing)**: what works, what stopped and when it comes back.
- **[Stations that sleep](docs/sound.md#a-station-that-sleeps)** while nobody listens, and wake up in less than a second for the first who arrives.
- **[How many listeners it can take](docs/upkeep.md#how-many-listeners-it-can-take)**: the server tries with pretend ones, and tells you what gives in first. A [fire drill](docs/upkeep.md#fire-drill) breaks a copy of the station, and tells you what people would have heard.
- **[A database that looks after itself](docs/upkeep.md#the-database)**: it gets its share of the memory and is cleaned at night, and the statistics of a whole year open at once.
- **[Moving from AzuraCast](docs/azuracast.md#moving-your-stations-here)** with its backup file: stations, music, playlists, schedule and DJs. And [playlists and times from Mixxx, RadioBOSS and SAM Broadcaster](docs/playlists.md#bringing-them-from-another-program).
- **[Encrypted keys and passwords](docs/encryption.md)**, in the database and in the backups, with a recovery code that opens them again if the server gets lost. Every version is signed, and an update refuses one that is not.
- **[Permissions with an end](docs/upkeep.md#permissions-with-an-end)**: somebody comes in only for the weekend, then the door closes by itself. Dangerous things can need two people.
- **[Privacy](docs/privacy.md)**: the notice writes itself from what you turn on, and the data of anyone who asks for them are found and deleted with a button.
- **[Undo](docs/undo.md)** for every change, also the day after: who changed what, how it was, and a button that puts it back.
- **[Templates](docs/backups.md#templates)**: a show, a clock, a playlist or a theme that works goes to another station, or stays ready for the next one.
- **[Backups](docs/backups.md)** every day or at every change, on the server or elsewhere, encrypted if you like: you can go back to how it was yesterday at 9:42. Once a week the last one is [opened for real](docs/backups.md#does-it-really-open), to be sure that it works.
- Restarting a station or changing its settings does not disconnect listeners.
- A documented REST API, under **My account > API docs**.

| | |
|---|---|
| ![Weekly calendar](docs/img/schedule.webp) | ![Live studio in the browser](docs/img/studio.webp) |
| ![Listening trend](docs/img/statistics.webp) | ![Public page of a station](docs/img/station.webp) |

*The songs, artists and numbers in these pictures are made up.*

## Connect a DJ

Create the account under **DJs and recordings**: the page shows the details to copy into the program. In short:

| | Icecast (BUTT, Mixxx…) | Shoutcast v1 |
|---|---|---|
| Address | your server | your server |
| Port | 8000 | 8001 |
| Mount | `/station-name` | not needed |
| Username | the DJ's | not needed |
| Password | the DJ's | `station-name:username:password` |

## What is inside

One Go process keeps the queue, the listeners and the DJs, and is itself the streaming server. [Liquidsoap](https://www.liquidsoap.info) handles the audio, one process per station, and asks Go for the next song. [PostgreSQL](https://www.postgresql.org) stores the data, [nginx](https://nginx.org) sits in front, and the interface is React with Tailwind CSS. It all runs in three Docker containers.

What changed in every version: [CHANGELOG.md](CHANGELOG.md). What the public bug reports of AzuraCast taught us: [docs/avoided-bugs.md](docs/avoided-bugs.md). Ideas for the future: [docs/ideas.md](docs/ideas.md).

## Good to know

- If you use Cloudflare with the orange cloud ("Proxied"), only ports 80 and 443 go through it: DJ software and SFTP need a second DNS record set to "DNS only".
- On Docker Desktop (Windows and macOS) all listeners seem to come from the same internal address, so maps and countries are only reliable on a Linux server.
- Broadcasting other people's music requires the licenses of your country. OpenRegia prepares the reports, not the licenses.
- Listener locations use [DB-IP Lite](https://db-ip.com), CC BY 4.0.

## Help and contributing

Found a bug or missing something? [Open an issue](https://github.com/BranchScope/openregia/issues). To work on the code, start from [CONTRIBUTING.md](CONTRIBUTING.md). For security problems, please follow [SECURITY.md](SECURITY.md) instead of opening a public issue.

## License

OpenRegia is free software under the [GNU AGPL v3](LICENSE) or later. You can use it, change it and make money with your radio. If you offer a modified version to others over a network, you must share your changes under the same license.

The ready-made images also contain programs by other people, each with its own license: Liquidsoap, FFmpeg, PostgreSQL, nginx, whisper.cpp and the AAC encoder of Fraunhofer (its [license](https://github.com/mstorsjo/fdk-aac/blob/v2.0.3/NOTICE) is in `/opt/aac` too).
