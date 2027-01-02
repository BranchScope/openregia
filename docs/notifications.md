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

## On your phone, without an app and without Telegram

_From version 1.19.0._ Who manages a station can be told what happens on their phone or computer, like the messages of any app, even with OpenRegia closed. Each account chooses what, in **My account > Notifications**.

1. Open the page on the phone and press **Turn them on here**. The browser asks for the permission: say yes.
2. Press **Send me one now**, to see how it looks.
3. Choose **What you want to know**, and with more than one station also at which ones. It is the same on all your devices.

On iPhone and iPad they arrive only when OpenRegia is on the Home Screen, from iOS 16.4: the page shows how to put it there, in three steps with a picture. Then sign in from there, and turn them on.

| What | When |
|---|---|
| **The station on air** | It stops and is not back within 20 seconds, or there is a long silence. And when it is back |
| **A guest who waits** | Somebody opens the [link of a guest](shows.md#guests-of-a-live-show), and nobody is in the studio |
| **Requests and dedications** | A listener asks for a track, and it waits for your yes |
| **Messages to the studio** | What the listeners write or say |
| **Other things to approve** | A track [from an artist](artists.md), what a [sponsor](sponsors.md) sends |
| **Automations and news of the station** | What your [automations](automations.md) write, the [letter of the week](shows.md#the-weekly-letter) that waits for your yes |
| **Shifts and notes of the team** | A turn that changes, a note on the [board](studio.md#the-teams-board) for you |
| **Numbers** | An experiment that has ended, a forecast that does not hold |
| **The server** | The disk that fills up, an update |

You see only the lines of what you are allowed to manage, and if somebody takes a permission away from you those messages stop at once. A touch opens the page where you decide.

### What you should know

- They need an address with https.
- When many things of the same kind arrive close together, like the requests, you get one message with the last one and how many more there are, not thirty.
- The messages go through the service of your browser (Google, Apple, Mozilla or Microsoft), encrypted: it carries them without being able to read them. On a locked phone anybody who looks at the screen can read them, unless you turn that off in the settings of the phone.
- They stop on a device when you sign out from there, when you sign it out from **Sign-in and security**, and everywhere else when you change your password. When you sign in again on that device, they begin again.
- You can have 10 devices. One that no longer receives them is removed by itself.
- A phone that is off receives what is not older than 4 hours.
- With the server off nobody can write to you: for that there is the eye from outside, here below.
- They are for who has an account in the panel. A DJ without one uses [the chat with the bot](remote-control.md).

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
- If that computer is off, nobody listens. The page says when it was last seen. From version 1.19.1, if nothing is heard from it for a day, a message arrives, once.
- Silence is recognized in MP3 streams when it is complete. With FFmpeg on that computer also the hiss of an open line, and in the other formats too. A server that listens to a friend always has FFmpeg.
- It uses about 180 MB a day with a stream at 128 kbit/s, and it is not counted among your listeners. A radio that is not made with OpenRegia counts it.

## Not the same as

- [Automations](automations.md), which do something when something happens: start a live, turn a playlist on, publish a recording.
- [Live video](live-video.md), which sends the station itself to YouTube, Twitch and the others.
- [Calls](calls.md), which play the station inside Telegram and Discord.
