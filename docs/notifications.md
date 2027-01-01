# Notifications

OpenRegia can tell other services when something happens on air: a new track, a DJ going live, a request, a silence that lasts too long.

Everything here is under **Integrations > Notifications**: press **New integration**, choose where, choose when, and try it with **Try it now** in the menu.

## Where

| Service | What it does | What you need |
|---|---|---|
| ntfy | A notification on your phone | A topic address, and the free [ntfy](https://ntfy.sh) app |
| Email | A message to one or more people | An email server, under **System > Settings** |
| Telegram | A message in a chat, group or channel | A bot token from @BotFather and the ID of the chat |
| Discord, Slack | A message in a channel | The webhook address of the channel |
| GroupMe | A message in a group | The bot ID |
| Mastodon, Bluesky | A post from your account | An access token, or an app password |
| Generic webhook | What is on air, in JSON, to an address of yours | An address that accepts POST requests |
| TuneIn, radio.de | The track on air in their directories | The keys they gave you |
| Google Analytics 4, Matomo | How many people are listening, every minute | The ID of your property or site |

## When

A change of track (always, or only during live shows), a listener who connects or leaves, a DJ who starts or ends, the station that starts or stops, a long silence and the return of sound, a track request, a message for the studio, a show about to start, with [its poster](shows.md#posters), and [far fewer people than usual](statistics.md#how-many-on-saturday-night) listening.

**Start with this one**: ntfy, or email, on **Long silence on air**. It tells you that your radio is silent before your listeners do.

## The text

You write the message. These words are replaced with what is happening:

| Write | Get |
|---|---|
| `{{now.title}}` `{{now.artist}}` | The track on air |
| `{{station.name}}` | The name of the station |
| `{{live.streamer}}` | Who is live |
| `{{listeners.total}}` | How many people are listening |
| `{{event}}` | What happened, in words |

## An eye from outside

_From version 1.14.0._ When your server is off, it cannot write to you. Something on another line can. It listens to your station as a listener would, and writes to you on Telegram or by email when the sound is gone, and again when it is back.

It is under **Integrations > Notifications**, in the box **An eye from outside**. There are two kinds.

**A computer of yours that stays on**, at home if the server is somewhere else. Only who manages the server can prepare it.

1. Choose who it writes to: **Telegram** reaches the people of the station who are connected to the bot of the [remote control](remote-control.md), **email** needs the email server under **System > Settings**.
2. Press **Use a computer**, then download the program for Windows, Mac or Linux and open it there.
3. It writes to you at once to say that it listens. If that message does not arrive, the page says why.

Leave its window open. The first time it asks whether to start by itself with the computer. It does not make videos and does not need anything else installed.

**The radio of a friend.** Press **Listen to another radio** and write the address of its page, if it is made with OpenRegia, or of its stream, whatever it is made with. This server listens to it. Ask your friend to do the same with yours, and to write your address among the emails.

### When it writes

Every minute it listens for eight seconds and opens the page. If something goes wrong it looks again every 15 seconds, and writes only when it has gone wrong for the minutes you chose, 3 at first. One lost packet or a restart does not wake you up. It can take a minute more than that, because it looks once a minute. It writes when:

- the server does not answer
- the stream opens and no sound arrives, or there is only silence
- the page does not open
- the security certificate is not valid, or is about to end and nobody has renewed it

If its own line is down, or that computer was asleep, it does not count that time. If you stop the station yourself, nobody is told.

### What to know

- To write to you with the server off, that computer keeps the token of the bot and the password of the email server. On Windows they are locked for the person who uses it, on Mac and Linux only that person can read the file. Choose a computer that only people you trust use, and have your station on HTTPS before you connect it.
- The key in the program is good for one computer only, the first that uses it. To move it, choose **Give it a new key** in its menu.
- If you lose the computer, delete it from the page and change the token and the password: what it had already received stays there.
- If that computer is off, nobody listens. The page says when it was last seen.
- Silence is recognized in MP3 streams when it is complete. With FFmpeg on that computer also the hiss of an open line, and in the other formats too. A server that listens to a friend always has FFmpeg.
- It uses about 180 MB a day with a stream at 128 kbit/s, and it is not counted among your listeners. A radio that is not made with OpenRegia counts it.

## Not the same as

- [Automations](automations.md), which do something when something happens: start a live, turn a playlist on, publish a recording.
- [Live video](live-video.md), which sends the station itself to YouTube, Twitch and the others.
- [Calls](calls.md), which play the station inside Telegram and Discord.
