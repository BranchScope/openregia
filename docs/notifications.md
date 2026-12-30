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

A change of track (always, or only during live shows), a listener who connects or leaves, a DJ who starts or ends, the station that starts or stops, a long silence and the return of sound, a track request, a message for the studio, a show about to start, with [its poster](shows.md#posters).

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

## Not the same as

- [Automations](automations.md), which do something when something happens: start a live, turn a playlist on, publish a recording.
- [Live video](live-video.md), which sends the station itself to YouTube, Twitch and the others.
- [Calls](calls.md), which play the station inside Telegram and Discord.
