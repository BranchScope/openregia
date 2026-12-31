# OpenRegia and AzuraCast

[AzuraCast](https://www.azuracast.com) showed that anyone can run a radio on their own server, and OpenRegia is inspired by it. The idea is the same: one installation, several stations, everything from the browser. The engine is new, written in Go and React, and contains none of AzuraCast's code, text or artwork.

This page compares OpenRegia 1.9.0 with AzuraCast 0.24.5, both as they were in December 2026. If something is wrong or has changed, [tell us](https://github.com/BranchScope/openregia/issues).

## What OpenRegia adds

| | OpenRegia | AzuraCast |
|---|---|---|
| [Live video](live-video.md) on YouTube, Twitch, Telegram, Instagram and others | Yes, drawn by OpenRegia, with lyrics and the videos of your tracks | With a separate project |
| Live video on the public page | Yes, drawn by the device of whoever watches | No |
| [Calls on Telegram and Discord](calls.md) | A bot plays the station there | No |
| How many people follow you on other platforms | Telegram, YouTube, Twitch, Kick, Discord | No |
| [Guests of a live show](shows.md#guests-of-a-live-show) | From their browser, with a link | No |
| [Cameras](shows.md#cameras) of the host and the guests in the video | Yes, where you want them | No |
| [Shows](shows.md) | A page for each one, past episodes, alerts on the phone | Schedule on the public page |
| [Sponsors](between-the-songs.md#sponsors) | So many times a day, competitors kept apart, report to hand over | With playlists you set up yourself |
| [Announcements](between-the-songs.md#announcements) | A voice says the time, the weather or your text | No |
| [Voice between two songs](between-the-songs.md#your-voice-between-two-songs), recorded in advance | Yes, hearing the end of one and the start of the other | No |
| [Short videos](shows.md#short-videos-for-social-media) from the recordings, with the words written | Yes, all on your server | No |
| [Editing a recording from its words](shows.md#editing-a-recording-from-its-words) | Delete a sentence, and it leaves the sound too | No |
| [Shows in common](shows.md#shows-in-common-with-other-radios) between two stations | One link: your station moves over when the show really begins, and comes back when it ends | A playlist that plays the address of a stream at fixed times |
| [Posters](shows.md#posters) before each show | Yes, sent by themselves | No |
| [Remote control](remote-control.md) on Telegram | Yes | No |
| [Studio in the browser](studio.md) | Two decks, microphone, jingle buttons, sounds for your voice, voice messages from listeners | Two decks and a microphone |
| [Playlists that fill themselves](playlists.md) | From rules on genre, year, plays, votes and more | From folders |
| [Find music](find-music.md) you don't have yet | From a search or the link of a playlist, if you turn it on | No |
| [Mix on the beat](playlists.md#mixing-like-a-dj) | Yes, with tracks that go well together | Crossfades by volume |
| [Automatic host](between-the-songs.md#automatic-host) and [news](between-the-songs.md#news) | Yes | No |
| [Automations](automations.md) | When something happens, do something in the station too | Webhooks to other services |
| Votes of the listeners | They can bring a track back sooner, or [choose the next one](between-the-songs.md#listeners-choose-the-next-track) | No |
| [Quizzes, dedications and a weekly chart](listeners.md) | On the page, in the comments of the lives and on air | No |
| ["What song was that?"](listeners.md#what-song-was-that) | A page for each day, that you can search | The last tracks |
| [Going back](listeners.md#going-back) while listening | Yes, if the station turns it on | No |
| [Look of the public page](themes.md) | Six themes and an editor with blocks to drag | Pictures and your own CSS and JavaScript |
| [Statistics that give advice](statistics.md) | What makes people leave or stay, and what to do about it | The tracks that gain and lose the most listeners |
| Stations that recommend each other | Yes, at the times you choose | List of the stations |
| [Standby server](standby-server.md) | Goes on air by itself if the first one stops | No |
| [Second copy of the music](storage.md) | Steps in if the first storage stops answering | No |
| [Keys and passwords](encryption.md) of the other services | Encrypted in the database and in the backups, with a recovery code | Written as they are |
| [Sound encoded only while somebody listens](sound.md#encoded-only-while-somebody-listens) | If you want, address by address | Always encoded |
| [What the server is doing](upkeep.md#what-the-server-is-doing) | Now and in the last seven days, with warnings, and for Prometheus | Now, and for Prometheus |
| [What goes out right now](sound.md), measured | Levels, bitrates and videos in a window | Logs |
| [Check-up](upkeep.md#check-up) | One button tries sound, domain, ports, platforms and server | State of the services, and logs |
| Restarting a station | Nobody is disconnected | Listeners are disconnected |

## Moving your stations here

Stations, music, playlists, schedule, sound qualities and DJs come over from a backup. DJs keep their passwords, and listeners the names of the streams.

1. In AzuraCast open **Administration > Backups** and run a manual backup, without excluding the music. Download the file.
2. In OpenRegia open **Stations** and press **Move from AzuraCast**.
3. Choose the file and wait. It takes as long as uploading the music: keep the page open.

At the end OpenRegia tells you what it moved and what needs a look. The stations you already have here stay as they are.

What does not come over: the people who sign in to the control panel, integrations, podcasts, recordings and past statistics. Your own Liquidsoap code is not moved either, because the two programs use it in different points: copy into **Audio** the parts you still need. Playlists made of other playlists arrive empty and off.

Before pointing your domain here, let the two servers play together for a day. When you are ready, change the address of the domain: the listeners follow.

## What AzuraCast has and OpenRegia does not

- Plugins. (Your own code inside the Liquidsoap configuration works in both.)
- Music on Dropbox, and podcasts that follow a playlist.
- Icecast and Shoutcast as separate servers, for those who need them.
- Many more years on the air, and a much larger community.

## How much they ask of the server

We measured both on the same computer, side by side, with the same work: one station, the same eight tracks, one MP3 address at 192 kbit/s, two seconds of crossfade, HLS off. The listeners were real connections, through the public address of each one.

| | OpenRegia 1.9.0 | AzuraCast 0.24.5 |
| --- | --- | --- |
| Processor, nobody listening | 2.7% | 6.8% |
| Processor, 500 listeners | 12.8% | 16.6% |
| Memory, nobody listening | 199 MB | 850 MB |
| Memory, 500 listeners | 245 MB | 896 MB |
| From the start to the first song | 6.1 s | 11.4 s |
| To download, everything included | 542 MB | 861 MB |

Measured on December 31, 2026. The time to the first song is the middle one of three starts.

"Processor" is the share of one core, counting every container. "Memory" does not count the files that the system keeps at hand and gives back when it needs room. On another computer the numbers change, but the proportion should stay close.

This comparison was useful to us too. In the first round 500 listeners cost OpenRegia 50% of a core, much more than AzuraCast: the sound left in too many tiny pieces. We fixed it.

Most of the difference comes from how they are made. AzuraCast puts about ten services in one container: PHP, MariaDB, a cache, Icecast, nginx, an SFTP server and others. In OpenRegia one Go program does the work of most of them: it keeps the queue and is itself the streaming server.

### Try it yourself

Numbers from the people who wrote one of the two programs deserve a check. On your server, `docker stats` shows processor and memory of every container while a station is on air.
