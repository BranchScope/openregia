# Telegram and Discord calls

Your station can play inside the voice chat of a Telegram group and in the voice channels of a Discord server. People listen together, without leaving the chat, and start the music with a command.

Everything here is under **Integrations > Calls**.

| | Telegram | Discord |
|---|---|---|
| Sound | Yes | Yes |
| Live video | Yes, up to 4K | No: Discord does not let bots send video |
| People counted in the statistics | Yes | Yes |
| What you need | A bot and a second Telegram account | A bot |
| Commands | `/play` `/video` `/stop` `/now` | `/play` `/stop` `/now` |

## Turning on the bots

The bots are a separate container, turned off at first. On the server, in the OpenRegia folder:

```bash
./openregia.sh bots on
```

On Windows it is `.\openregia.ps1 bots on`. The first time it downloads about 300 MB. `bots off` removes them and keeps their settings.

## Telegram

1. On [my.telegram.org](https://my.telegram.org) create an application, and copy `api_id` and `api_hash`.
2. Write `/newbot` to [@BotFather](https://t.me/BotFather) and copy the token.
3. In OpenRegia press **Set up** and paste all three.
4. Sign in with the account that joins the calls: phone number, code, and the two-step verification password if there is one. OpenRegia uses the password once and does not store it.
5. Press **Add the bot to a group** and choose the group: Telegram already proposes the two permissions it needs, inviting people and managing voice chats. Then write `/play` there, and the first time say yes in OpenRegia: see [who can bring it where](#who-can-bring-it-where).

Why an account too? Telegram does not let bots join voice chats. **Use a second account, not your personal one**: Telegram can limit accounts that behave like programs, and whoever controls your server controls that account.

Only the admins of the group can give the commands, except `/now`, which is for everybody.

## Discord

1. In the [Discord developer portal](https://discord.com/developers/applications) create an application.
2. Under **Bot** press **Reset Token** and copy the token.
3. In OpenRegia press **Set up** and paste it.
4. Press **Bring the bot to your server** and choose the server.
5. Join a voice channel and use `/play`: the first time, say yes in OpenRegia ([who can bring it where](#who-can-bring-it-where)). In each server the bot plays in one channel at a time: used in another channel, `/play` moves it there.

At first only the people who can manage the server can use `/play` and `/stop`. To let others use them too, open **Server settings > Integrations** on Discord and choose the bot.

OpenRegia only uses official bots here. Automating a personal account is against the rules of Discord and gets it banned.

## From the control panel

**Add a call** does the same as `/play`, without writing in the chat and without asking. Turned on calls start again by themselves after a restart. If somebody closes the call or sends the bot out, the call is turned off: it does not come back uninvited.

## Who can bring it where

Anyone can add a bot to a group or a server of their own, where they are the ones in charge. So a `/play` from a new place (a group, or a voice channel) does not start anything: it shows up in the list as **Waiting for your yes**, and nobody joins, neither the bot nor the account. Turn it on and it goes there at once; from then on `/play` and `/stop` work there without asking. Delete it and it is forgotten. The places you already had keep working.

If you want everybody to take the station wherever they like, turn on **Anyone can bring the station to a group of their own**. With Telegram this means that your second account joins groups chosen by strangers.

## What it costs the server

The bots take the sound of the station [before any address compresses it](sound.md). OpenRegia compresses it once for all the calls, at the most that the format allows. A call of Telegram gets it as it is. The bot compresses it again only for a call where you choose a [lighter sound](#the-sound-of-a-telegram-call), and this takes about 1% of one core of a recent processor. The picture of the video is passed on as it is. On Discord the server decides the quality, and the bot adapts the sound to it: up to 96 kbit/s, or 384 with the highest boost level. Each call takes about the bandwidth of one listener. With the video on, the server also has to draw it: see [live video](live-video.md#what-the-server-needs).

A [standby server](standby-server.md) does not start the Telegram account when it takes over: the same account signed in from two places gets signed out by Telegram.

## The sound of a Telegram call

_From version 1.20.1._ In **Integrations > Calls**, each call has its own **Sound**, next to the quality of the video. Any sound goes with any video, and changing it does not make the account leave the call: the new one takes over at once, without a pause.

| Sound | What goes out | When |
|---|---|---|
| **Best** | 510 kbit/s, stereo | The usual one: the most that a call can carry |
| **Balanced** | 256 kbit/s, stereo | Half the data. In our measures, what is missing stays below what an ear can notice |
| **Light** | 128 kbit/s, left and right together | For weak connections. Dense music and cymbals lose a little |

Up to 1.20.0, a call lost pieces of sound when the processor of the server was busy, for example while many songs were being uploaded. In our tests this no longer happens: the pieces arrive a little late instead, and the apps of Telegram make up for it.

**A call does not sound like your radio, and more kbit/s do not change that.** With **Best**, what goes out is what OpenRegia made, without compressing it again. The rest happens in the app of whoever listens:

- As far as we can read in their code, the apps of Telegram play a call in one channel: you hear left and right together. We did not try it on every device.
- When the connection is uneven, the app speeds the music up or slows it down for an instant to keep up. A heavy video makes it happen more often on connections slower than about 8 Mbit/s: there, choose a lower quality of the **video**.
- Phones treat a call as a voice, and some change its sound.

Whoever wants to listen well opens the page of the station.

## During an update

_From version 1.15.0._ **The calls go on while OpenRegia is updated or restarted, and also if it crashes.** The bot and the account stay in, and the sound does not stop. The video of an update is made in advance, so it goes on too. After a crash, or if somebody is live during the update, the last picture stays for a few seconds, then the video goes on from where the station is.

- A command written in those seconds gets no answer: write it again a moment later.
- Changing the volume or the sound of a call, or turning its video on or off, no longer makes it leave and come back.
- The bots themselves are replaced only when something in their program changes, which is rare. That time the calls leave and come back by themselves, once. It happens when you go from an older version to 1.15.0, and again with the update to 1.20.1.
- `./openregia.sh restart` leaves the bots alone. To start them again, use `bots off` and then `bots on`.

## Music rights

A group call can count as a broadcast to the public. The license of your web radio may not cover it: ask whoever gave it to you.
