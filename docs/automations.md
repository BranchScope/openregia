# Automations

When something happens, OpenRegia does something else, with nobody at the computer and no code to write. From version 1.7.0, under **Integrations > Automations**.

Press **New automation**, give it a name, choose when it starts and add what to do, up to ten things in order.

## When

- A DJ goes live, or a live show ends.
- The recording of a show is ready.
- A show is about to start.
- There are at least so many listeners.
- [Far fewer people than usual](statistics.md#how-many-on-saturday-night) are listening, from version 1.16.0.
- At a time of the day, on the days you choose.
- The station goes silent, or the sound comes back.
- The station turns on or off.
- A listener requests a track, or writes to the studio.

**At most once every** keeps it from starting too often: useful for the number of listeners, which goes up and down.

## What it can do

- Write to the team on Telegram, through the [remote control](remote-control.md), or send one of your [integrations](notifications.md), with another text if you want.
- Publish the recording in a podcast.
- Put a track or an [announcement](between-the-songs.md#announcements) on air, now or after the track that is playing.
- Start or stop a [live video](live-video.md).
- Turn a playlist on or off.
- Wait, before the next thing.

## Some that are useful

| When | What to do |
|---|---|
| The recording of a show is ready | Publish it in a podcast, then tell the team |
| A DJ goes live | Start the live video on YouTube |
| At 23:00, on Friday and Saturday | Turn on the playlist of the night, turn off the one of the day |
| There are at least 100 listeners | Write to the team on Telegram |

**Try it now**, in the menu, runs one at once and for real: a track goes on air, a live starts. If a step does not work the others go on, and the page says what went wrong. An automation does not copy itself when you clone a station.

Before publishing recordings by themselves, check that the music inside may be heard again: that usually needs a license a web radio does not have.
