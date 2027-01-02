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

The bots take the sound of the station [before any address compresses it](sound.md). OpenRegia compresses it once for all the calls, at the most that the format allows. On Telegram it goes out in stereo at 510 kbit/s, the most its calls allow. The bot passes it on as it is. With the video on, the picture and its sound are passed on as they are too. On Discord the server decides the quality, and the bot adapts the sound to it: up to 96 kbit/s, or 384 with the highest boost level. Each call takes about the bandwidth of one listener. With the video on, the server also has to draw it: see [live video](live-video.md#what-the-server-needs).

A [standby server](standby-server.md) does not start the Telegram account when it takes over: the same account signed in from two places gets signed out by Telegram.

## During an update

_From version 1.15.0._ **The calls go on while OpenRegia is updated or restarted, and also if it crashes.** The bot and the account stay in, and the sound does not stop. The video of an update is made in advance, so it goes on too. After a crash, or if somebody is live during the update, the last picture stays for a few seconds, then the video goes on from where the station is.

- A command written in those seconds gets no answer: write it again a moment later.
- Changing the volume of a call, or turning its video on or off, no longer makes it leave and come back.
- The bots themselves are replaced only when something in their program changes, which is rare. That time the calls leave and come back by themselves, once. It also happens when you go from an older version to 1.15.0.
- `./openregia.sh restart` leaves the bots alone. To start them again, use `bots off` and then `bots on`.

## Music rights

A group call can count as a broadcast to the public. The license of your web radio may not cover it: ask whoever gave it to you.
