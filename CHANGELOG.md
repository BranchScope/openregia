# Changelog

Every version of OpenRegia, newest first. The same news is on [t.me/openregia](https://t.me/openregia) and in the [releases](https://github.com/BranchScope/openregia/releases).

## 1.4.4

**Live video at the most every platform takes**

- 🎚 Every platform now offers all its qualities, from 360p up to the best it accepts: 2160p on YouTube and on any other address, 1080p on Twitch, Instagram, Facebook, Kick and TikTok
- 📈 Every quality goes out at the most the platform accepts for that size. Instagram gets up to 6 Mbit/s of picture and 256 kbit/s of sound
- 📏 Twitch, Instagram, Facebook and Kick get a constant weight, the way they work best
- 📺 Telegram gets 720p, the size it shows every live at: 1080p ones were shrunk and blurred on its servers
- 📖 [The guide](docs/live-video.md) has a table with the limits of every platform

## 1.4.3

- 👋 Live video: a stream is now closed properly when you turn it off, change it or update the server. Platforms such as Telegram kept waiting for the old one, and the next could show an empty picture
- ⏳ After a broken connection OpenRegia waits until the platform has let the old stream go
- 📶 A network that stops for a few seconds no longer restarts the live

## 1.4.2

- 🔊 Live video: the sound on Telegram no longer plays in slow motion. Every platform now receives the exact format of the sound from the very first byte of the live

## 1.4.1

- 🔊 The sound of the Telegram live no longer slows down or drifts away from the picture
- 📞 Telegram calls in stereo at 510 kbit/s, with 1080p video

## 1.4.0

**The public page, your way**

- 🎨 Six [themes](docs/themes.md) for the public page: Classic, Tuning dial, Poster, Cassette, Sky and Album cover
- ✏️ An editor to make your own theme by dragging blocks, from a computer or a phone
- 🖼 The images of the public page are kept when the address of a station changes, and copied with a duplicated station
- 🤝 The live video and the radio never play together on the public page
- 🔗 The install scripts show the domain as the address once it works

![Six themes for the public page](docs/releases/1.4.0/themes.jpg)
![The theme editor](docs/releases/1.4.0/theme-editor.jpg)

## 1.3.0

**The radio becomes a video**

- 🎥 [Live video](docs/live-video.md) on YouTube, Twitch, Instagram and others, with a switchable quality. OpenRegia draws the picture by itself
- 🎤 Scrolling lyrics in the live video
- 📞 The station in the [calls](docs/calls.md) of Telegram and Discord
- 🌍 Turkish, simplified Chinese and Japanese: 17 languages
- 📖 Every guide in Italian too

![The live video with scrolling lyrics](docs/releases/1.3.0/live-video.jpg)

## 1.2.0

**A radio that does not stop**

- 🛟 [Standby server](docs/standby-server.md): a second installation copies everything and goes on air by itself when the first one stops, moving the domain through Cloudflare
- 💾 [External storage](docs/storage.md): move a library to an SFTP server or an S3 bucket while the station plays, and keep a second copy that steps in by itself
- 📻 A main station for the front page, and recommendations between stations with their own times, place and form
- 🎛 Qualities, addresses, sound and delay together in one page, with ready-made sets
- 🌍 14 languages, with Neapolitan, Barese and Venetian among them

## 1.1.1

- ⚡️ Pages open at once on phones, long forms no longer freeze Safari, and every page fits the screen
- 🌙 A sun and moon button switches between light and dark
- ⏯ The play button next to the recent tracks and the download buttons are off until you turn them on: playing or downloading a chosen track usually needs a different license

## 1.1.0

- 🌍 The interface can be translated: every text is in one file per language
- 🌙 Light, dark and system themes everywhere, public pages included
- ⏱ Listeners hear a skip after about 2 seconds and a live voice after about 3. The delay can be adjusted for each station
- 🎧 New stations start at MP3 320 kbps, with an automatic quality at 64, 128 and 320 kbps

![The control panel in the dark theme](docs/releases/1.1.0/dark.jpg)

## 1.0.1

- 🔒 HTTPS: the server notices by itself when the domain arrives, and gets the certificate

## 1.0.0

**Your own web radio, on your own server**

- 🎶 AutoDJ with playlists, jingles and a weekly calendar. Every track in the queue tells you why it was picked
- 🎙 Live shows from the browser, with two decks and a microphone, or from BUTT, Mixxx and Shoutcast software
- 🌐 A public page with player, requests, votes and messages, podcasts, statistics and airplay reports
- ❤️ Free and open source, installed with one command

![The control panel](docs/releases/1.0.0/overview.jpg)
![The studio in the browser](docs/releases/1.0.0/studio.jpg)
