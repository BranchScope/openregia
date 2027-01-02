# OpenRegia and AzuraCast

[AzuraCast](https://www.azuracast.com) showed that anyone can run a radio on their own server, and OpenRegia is inspired by it. The idea is the same: one installation, several stations, everything from the browser. The engine is new, written in Go and React, and contains none of AzuraCast's code, text or artwork.

This page compares OpenRegia 1.19.0 with AzuraCast 0.24.5, both as they were in January 2027. If something is wrong or has changed, [tell us](https://github.com/BranchScope/openregia/issues).

## What OpenRegia adds

| | OpenRegia | AzuraCast |
|---|---|---|
| [Live video](live-video.md) on YouTube, Twitch, Telegram, Instagram and others | Yes, drawn by OpenRegia, with lyrics and the videos of your tracks | With a separate project |
| Live video on the public page | Yes, drawn by the device of whoever watches | No |
| [The live video made by your own computer](live-video.md#made-by-your-computer) | A small program uses its graphics card, and the server takes over if it goes off | No |
| [Calls on Telegram and Discord](calls.md) | A bot plays the station there | No |
| How many people follow you on other platforms | Telegram, YouTube, Twitch, Kick, Discord | No |
| [Guests of a live show](shows.md#guests-of-a-live-show) | From their browser, with a link, or from a phone number (beta) | No |
| [A studio for two](going-live.md#two-hosts-with-the-same-desk) | Two hosts in two places with the same desk | No |
| [Going live from OBS](going-live.md#from-obs-and-other-video-programs) | Sound on the radio and pictures in the live video, with RTMP, SRT or WHIP | Sound only, from programs that send to Icecast or Shoutcast |
| [Going live from the phone](going-live.md#from-your-phone-on-a-line-that-comes-and-goes) | The recording has no gaps if the line drops | From the page of the DJs |
| [Titles, pictures and your screen](going-live.md#titles-pictures-and-your-screen-in-the-video) in the live video | Yes, put together by your browser | No |
| [Rundown and prompter](going-live.md#the-rundown-and-the-prompter) | Yes, with the prompter on the phone | No |
| [Cameras](shows.md#cameras) of the host and the guests in the video | Yes, where you want them | No |
| [Shows](shows.md) | A page for each one, past episodes, alerts on the phone | Schedule on the public page |
| [Sponsors](between-the-songs.md#sponsors) | So many times a day, competitors kept apart, report to hand over | With playlists you set up yourself |
| [Clock of the radio](clock.md#the-clock) | A typical hour drawn on a wheel | Playlists at a given minute of each hour |
| [A week in ten minutes](clock.md#a-week-in-ten-minutes) | A few questions, and playlists, hours and clocks are ready, made from your music | No |
| [If the host isn't there](studio.md#if-the-host-isnt-there) | A playlist, a rerun or a show in pieces, after the minutes you say | The usual music goes on |
| [Dress rehearsal](clock.md#the-dress-rehearsal) | What would go on air on another day, with what to fix | The tracks in the queue |
| [The rotation of a big station](clock.md#the-rotation-of-a-big-station) | New music plays often, then less and less, and ages by itself | Playlists with a weight and a schedule |
| [The energy of the day](clock.md#the-energy-of-the-day) | A curve drawn hour by hour, and the music follows it | No |
| [Transitions, heard in advance](clock.md#the-transitions-heard-in-advance) | Those of tomorrow, in a few minutes, and you fix the one you don't like | No |
| [An ad for each area](between-the-songs.md#an-ad-for-each-area) | Who listens from Milan hears one sponsor, who listens from Naples another | No |
| [Announcements](between-the-songs.md#announcements) | A natural voice says the time, the weather or your text, with foreign names in their language | No |
| [Jingle factory](between-the-songs.md#jingle-factory) | A line, a voice, the music and an effect; all made again if the tagline changes | No |
| [Voice between two songs](between-the-songs.md#your-voice-between-two-songs), recorded in advance | Yes, hearing the end of one and the start of the other | No |
| [Short videos](shows.md#short-videos-for-social-media) from the recordings, with the words written | Yes, all on your server | No |
| [Editing a recording from its words](shows.md#editing-a-recording-from-its-words) | Delete a sentence, and it leaves the sound too | No |
| [An editing desk](desk.md#the-editing-desk) | Voice, music and effects on up to 12 tracks, in the browser | No |
| [Recordings that sound good by themselves](going-live.md#recordings-that-sound-good-by-themselves) | Noise away, voices as loud as each other, music lower under who speaks | No |
| [Shows in common](shows.md#shows-in-common-with-other-radios) between two stations | One link: your station moves over when the show really begins, and comes back when it ends | A playlist that plays the address of a stream at fixed times |
| [Posters](shows.md#posters) before each show | Yes, sent by themselves | No |
| [One place to publish](posts.md) | An episode or a short video on YouTube, Telegram and Mastodon together, after your yes | Messages about what is on air |
| [Remote control](remote-control.md) on Telegram | Yes | No |
| [Studio in the browser](studio.md) | Two decks, microphone, jingle buttons, sounds for your voice, voice messages from listeners | Two decks and a microphone |
| [Talk up to the vocals](studio.md#talk-up-to-the-vocals) | The seconds left before the singing starts, for you and for the automatic host | No |
| [Playlists that fill themselves](playlists.md) | From rules on genre, year, plays, votes and more | From folders |
| [The same recording twice](playlists.md#the-same-recording-twice) | Recognized from its sound; the copy you keep takes the place of the others | Recognized from title and artist |
| [Files with something wrong](playlists.md#files-with-something-wrong) | False 320 kbit/s, cut, distorted, with a silent channel | Files that it cannot read |
| [Details that are missing](playlists.md#details-that-are-missing) | Year, genre, cover and codes from an open encyclopedia, for you to accept | The cover, from MusicBrainz or Last.fm |
| [Find music](find-music.md) you don't have yet | From a search or the link of a playlist, if you turn it on | No |
| [Mail from the artists](artists.md) | They send their tracks from a page of yours and state that they own the rights, and you say yes or no | No |
| [Mix on the beat](playlists.md#mixing-like-a-dj) | Yes, with tracks that go well together | Crossfades by volume |
| [Automatic host](between-the-songs.md#automatic-host) and [news](between-the-songs.md#news) | Yes | No |
| [The newsroom](between-the-songs.md#the-newsroom) | Your news on one page, each with an end, read on air at its time | No |
| [Automations](automations.md) | When something happens, do something in the station too | Webhooks to other services |
| Votes of the listeners | They can bring a track back sooner, or [choose the next one](between-the-songs.md#listeners-choose-the-next-track) | No |
| [Goals and thanks](goals.md) for those who support the station | A bar and the names, on the page and in the video | No |
| [Quizzes, dedications and a weekly chart](listeners.md) | On the page, in the comments of the lives and on air | No |
| [Listening test](listeners.md#listening-test) | Listeners hear ten seconds of a new track and say if they like it | No |
| [My tracks](listeners.md#my-tracks) | A heart, a list that stays without signing up, and [what you learn from it](statistics.md#hearts) | No |
| [A chat next to the player](listeners.md#the-listeners-room) | Every message waits for your yes, or you choose who keeps order | No |
| [Events](shows.md#events) | With "I'll be there", the calendar and a reminder | No |
| [Practice studio](studio.md#the-practice-studio) | The real desk without an audience, and a report at the end | No |
| [The team's board](studio.md#the-teams-board) | Things to do, a word for the next shift, notes on tracks and episodes | No |
| [Search what was said](shows.md#searching-what-was-said) | In every recording and podcast, and it plays from there | No |
| [Chapters of a podcast](shows.md#chapters-of-an-episode) | By hand, or proposed from the words | No |
| [Consent of the guests](shows.md#what-may-be-done-with-the-recording) | Asked before they come in, and kept in writing | No |
| [A page for each sponsor](between-the-songs.md#a-page-of-their-own) | They send the ad and read their results | No |
| [The director's headset](studio.md#the-directors-headset) | Somebody of the team talks in the ears of the host, and it does not go on air | No |
| [Your own buttons](studio.md#your-buttons) | Keys, a pedal, a pad or a MIDI keyboard command the desk | No |
| [Changing hosts](studio.md#change-hosts-without-a-gap) | The next one is ready at their own desk, and the line passes without a gap | One disconnects, and the other connects |
| [The audience in the room](studio.md#the-audience-in-the-room) | They vote, applaud and write from their phones, on the screen of the venue | No |
| [A full mixer](studio.md#the-full-mixer-and-your-headphones), loops and tracks at the same beat | In the browser, also with a MIDI controller | Two decks with a volume |
| [Play that again](studio.md#play-that-again) | The last thirty seconds back on air with a key | No |
| [The key that saves you](going-live.md#the-key-that-saves-you) | Throws away what was said before anybody hears it | No |
| [A show recorded in pieces](going-live.md#a-show-recorded-in-pieces) | You record only when you talk, and each track counts as a play | No |
| [Microphones that balance themselves](shows.md#microphones-that-balance-themselves) | With two guests or more | No |
| [Several cameras](cameras.md) | Up to six phones, and the video shows who is speaking | No |
| [Live sports](live-sports.md) | Score, clock and scorers in the video and on the page | No |
| [Two networks at once](two-networks.md) | One drops, and nobody hears it | No |
| [The show in other languages](languages.md) | An interpreter, at an address of its own | No |
| [Listen together](listeners.md#listen-together) | Several devices play the same instant, without an echo | No |
| [Stations that sleep](sound.md#a-station-that-sleeps) | They turn off when nobody listens, and wake up in less than a second | No |
| [A recording of everything that goes on air](reports.md#a-recording-of-everything-that-goes-on-air) | Private, to go back to any minute | No |
| [Test channel](clock.md#the-test-channel) | A hidden address to hear what is not on air yet | No |
| [Special periods](clock.md#special-periods) | The programming of Christmas, prepared in advance: it begins on its day and then everything is as it was | Dates on each playlist |
| [Updates by itself, at night](upkeep.md#by-itself-at-night) | In the hour with the fewest listeners, and back if a station is not heard | No |
| [Updates while you are on air](upkeep.md#who-is-listening-does-not-notice) | Listeners, live videos and calls go on, and pages wait a few seconds | The container is replaced, and who listens has to connect again |
| [HTTP/3](upkeep.md#whoever-changes-network-goes-on-listening) | Who goes from Wi-Fi to 5G does not hear a gap | No |
| [An eye from outside](notifications.md#an-eye-from-outside) | A computer on another line tells you when the server is gone | No |
| [Notifications on the phone](notifications.md#on-your-phone-without-an-app-and-without-telegram), without an app | Yes, and each person chooses which | No |
| [The settings in a file](backups.md#the-settings-in-a-file) | One text that people can read, to compare or copy to another station | No |
| [Which sites can have your station](listeners.md#on-the-sites-of-others) | You choose, and on the others people hear an invitation to yours | No |
| ["What song was that?"](listeners.md#what-song-was-that) | A page for each day, that you can search | The last tracks |
| [A shop, a bar, a waiting room](speakers.md#a-shop-a-bar-a-waiting-room) | A page for their tablet, announcements heard only there, and a notice if it goes silent | No |
| [Get found](listeners.md#get-found) | What each directory of stations asks, ready to copy, and the file for the radios in cars | No |
| [Speakers and TVs](speakers.md) | Chromecast and AirPlay from the public page, and a skill for Alexa | No |
| [Going back](listeners.md#going-back) while listening | Yes, if the station turns it on | No |
| [Look of the public page](themes.md) | Six themes and an editor with blocks to drag | Pictures and your own CSS and JavaScript |
| [Statistics that give advice](statistics.md) | What makes people leave or stay, and what to do about it | The tracks that gain and lose the most listeners |
| [The month on one page](statistics.md#the-month-on-one-page) | For you and for your sponsors, sent by itself if you want | No |
| [The story of the year](statistics.md#the-story-of-the-year) | For you, and one for each person who listens | No |
| [The memory of the station](memory.md) | Who was a guest and what you talked about, show by show, and what was on air a year ago | No |
| [Old recordings](memory.md#old-recordings) | Digitized tapes are mended, written down, dated and divided, for you to confirm | No |
| [Open archive](memory.md#open-archive) | The pieces of the past that you choose, for everybody, without the music | No |
| [An address of their own for supporters](goals.md#an-address-of-their-own-for-supporters) | Without ads, or with a quality only for them | No |
| [Your numbers on one page, for sponsors](sponsors.md#the-page-for-new-sponsors) | Always up to date, behind a private link | No |
| [Ad breaks to sell](sponsors.md#ad-breaks-to-sell) | The free ones, your prices, and quotes in PDF | No |
| [A weekly letter](shows.md#the-weekly-letter) | Writes itself, and leaves with your yes | No |
| [In a WordPress site](listeners.md#in-your-wordpress-site) | A plugin: eight pieces picked from a menu | A code to copy |
| [How many will listen](statistics.md#how-many-on-saturday-night) | For every hour of the next seven days, and a notice when far fewer do | No |
| [Minute by minute](statistics.md#the-curve-of-a-show-and-of-an-episode) | Who comes and who leaves, next to the tracks and the words | The change in listeners for each track |
| [Experiments](statistics.md#does-it-keep-more-people) | Two clocks, playlists or jingles on alternate days | No |
| [Listens of the podcasts](statistics.md#podcasts-counted-properly) | Each person once, without robots, with the rules of advertisers | No |
| [Privacy](privacy.md) | The notice writes itself, and the data of a person are found and deleted | Statistics without addresses |
| Stations that recommend each other | Yes, at the times you choose | List of the stations |
| [Undo](undo.md) | Every change goes back with a button, for 30 days | A log of the changes |
| [Two on the same page](control-panel.md#two-on-the-same-page) | What one does reaches the other, and nobody erases anything | No |
| [Your control panel](control-panel.md#your-control-panel) | Each person chooses what they see, and one box finds everything and does it too | The same for everybody |
| [The guide of every page](control-panel.md#the-guide-next-to-you), inside the program | Also without internet, and you ask in your own words | On its website |
| [Templates](backups.md#templates) | A show, a clock or a theme goes to another station | A whole station can be cloned |
| [Backups that test themselves](backups.md#does-it-really-open) | Once a week the last one is opened for real | No |
| [Going back to a given minute](backups.md#going-back) | Yes, with the continuous backup | To the time of a backup |
| [Standby server](standby-server.md) | Goes on air by itself if the first one stops | No |
| [Second copy of the music](storage.md) | Steps in if the first storage stops answering | No |
| [Keys and passwords](encryption.md) of the other services | Encrypted in the database and in the backups, with a recovery code | Written as they are |
| [Sound encoded only while somebody listens](sound.md#encoded-only-while-somebody-listens) | If you want, address by address | Always encoded |
| [The sound set by ear](sound.md#the-sound-of-the-station-set-by-ear) | Before and after while you move it, and [a different one for each address](sound.md#a-different-sound-for-each-address) | master_me or Stereo Tool, the same for every address |
| [How it sounds to them](sound.md#how-it-sounds-to-them) | As from a phone, a car or the ceiling of a shop, and what is lost in words | No |
| [What the server is doing](upkeep.md#what-the-server-is-doing) | Now and in the last seven days, with warnings, and for Prometheus | Now, and for Prometheus |
| [How many listeners it can take](upkeep.md#how-many-listeners-it-can-take) | Tried with pretend ones, with what gives in first | No |
| [What goes out right now](sound.md), measured | Levels, bitrates and videos in a window | Logs |
| [A page that says how the station is doing](upkeep.md#a-page-that-says-how-the-station-is-doing) | What works, what stopped in 90 days and planned works, for everybody | No |
| [Permissions with an end](upkeep.md#permissions-with-an-end) | Somebody comes in only for the weekend, and dangerous things can need two people | No |
| [Check-up](upkeep.md#check-up) | One button tries sound, domain, ports, platforms and server | State of the services, and logs |
| Restarting a station | Nobody is disconnected | Listeners are disconnected |
| [Updating to a new version](upkeep.md#who-is-listening-does-not-notice) | The music goes on, nobody is disconnected | Listeners are disconnected |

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

| | OpenRegia 1.19.0 | AzuraCast 0.24.5 |
| --- | --- | --- |
| Processor, nobody listening | 2.5% | 7.2% |
| Processor, 500 listeners | 13.2% | 17.0% |
| Memory, nobody listening | 260 MB | 847 MB |
| Memory, 500 listeners | 288 MB | 902 MB |
| From the start to the first song | 3.4 s | 11.1 s |
| To download, everything included | 590 MB | 861 MB |

Measured on January 2, 2027. The time to the first song is the middle one of three starts.

"Processor" is the share of one core, counting every container. "Memory" does not count the files that the system keeps at hand and gives back when it needs room. On another computer the numbers change, but the proportion should stay close.

This comparison was useful to us too. In the first round 500 listeners cost OpenRegia 50% of a core, much more than AzuraCast: the sound left in too many tiny pieces. We fixed it.

Most of the difference comes from how they are made. AzuraCast puts about ten services in one container: PHP, MariaDB, a cache, Icecast, nginx, an SFTP server and others. In OpenRegia one Go program does the work of most of them: it keeps the queue and is itself the streaming server.

### Try it yourself

Numbers from the people who wrote one of the two programs deserve a check. On your server, `docker stats` shows processor and memory of every container while a station is on air.
