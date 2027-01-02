# Remote control on Telegram

You write to a bot in private and your phone becomes the control panel: skip a track, turn a live video on, read what the listeners wrote, send your voice on air. Nothing to install, and it works from anywhere.

This bot is not the one of the [Telegram calls](calls.md). It lives inside OpenRegia and does not need the extra container.

## Setting it up

One bot is enough for the whole server. An administrator chooses it once:

1. On Telegram, write `/newbot` to [@BotFather](https://t.me/BotFather) and copy the token it gives you.
2. In OpenRegia open **My profile** and paste it under **Remote control on Telegram**.

Then each person who works at a station opens **My profile** and presses **Connect my Telegram**. Telegram opens with the bot ready: press **Start**. The link works once and lasts 15 minutes.

## What you can do

- See what is on air, how many people are listening and how many are watching elsewhere. The last menu keeps itself up to date, in silence, for twelve hours after you touch it: at once when the track changes, within a minute when listeners come and go.
- Skip the track, start or stop the station. Before stopping, the bot asks.
- Turn the [live videos](live-video.md) on and off.
- Read the messages of the listeners.
- **Send a voice message**, and choose: on air after this track, or kept among the music.
- Move from one station to another, if you work at more than one.

With **Alerts** on, the bot writes to you when a listener leaves a message, written or spoken, when the station goes silent and when the sound comes back. If the station chose so, [the page of the month](statistics.md#the-month-on-one-page) arrives here too, for those who can see the statistics.

## Who can do what

Everybody can do on Telegram what their account may do in OpenRegia, and nothing more. Take a permission away and the button goes away too. To disconnect a phone, open **My profile** and press the bin next to its name.

The bot answers only in private and only to connected people. The token stays on your server and is never shown again.
