# Sponsors, announcements and votes

What plays between the songs, who talks between them, and which songs come back sooner.

## Sponsors

Under **Sponsors** add whoever supports the station: the recordings to play, the first and the last day, and how many times a day. OpenRegia spreads them over the hours you choose, always at the end of a song.

- With more than one recording, they take turns.
- **Sector** keeps competitors apart: two restaurants never play close to each other. You choose the distance in the **Settings** of the station.
- **Report** shows every time a sponsor was on air and how many people were listening. It opens on paper or downloads as CSV, ready to hand over.

Sponsors do not appear among the tracks on the public page. Only the people who manage the station see them in the queue and in the history.

## Announcements

Under **Announcements** a synthetic voice says the time, the weather or whatever you write, at its minute of the hour. Write the text and add the pieces that change with the buttons: the time, the day, the name of the station, the city, the temperature and the sky. **Hear how it sounds** plays it for you before it goes on air.

- **Right now it would say** shows, in the list, the words that would go out at this moment, with the real time and weather in their place.
- **Play it now** puts an announcement on air at once, without waiting for its minute: the song fades away. **After this track**, in the menu, waits for the end of the song.
- **Cities for the weather** is a list of up to five. The sentences with the city, the temperature or the sky are said once for each one, in that order. The pencil changes a city, the bin takes it out.

At its minute, an announcement waits for the end of the song, so it can start a few minutes later. The voice is prepared at that moment: the time it says is always right.

The voice works in the extra container, the same one of the [Telegram and Discord calls](calls.md). On the server, in the OpenRegia folder:

```bash
./openregia.sh bots on
```

If [the button for the updates](upkeep.md#with-a-button) is on, the **Announcements** page and the window of a new announcement have a **Turn it on from here** button too. The command is still the better way: there you see what is going on.

The text never leaves your server. The first time, each voice downloads about 60 MB.

- The voices are those of [Piper](https://github.com/OHF-Voice/piper1-gpl), with the license written next to each one. OpenRegia offers only voices whose license allows a station to use them.
- The weather comes from [MET Norway](https://api.met.no), CC BY 4.0, and covers the whole world.
- If the forecast is missing, the sentences about the weather are left out and the rest is said.
- The cities come from [OpenStreetMap](https://www.openstreetmap.org/copyright), ODbL. OpenRegia asks only when you look for a city.

## Your voice between two songs

A DJ who cannot be there can still talk between one track and the next. In the **Queue**, or in a playlist played in order, press the microphone between two tracks: **Record a link**.

- **Hear how it ends** and **Hear how it starts** play the last seconds of the track before and the first of the one after, so you know what you are talking over.
- **Talk over the start of the next track** makes the music come in softly under your last words and rise while you finish.
- It works from the phone too.

In the queue your voice goes on air once, at that point. If that track has already played by the time you finish, the recording is not lost: you find it in **Music**. In a playlist it stays, and goes on air every time those two tracks play. It only fits in playlists played in order: in the others nobody knows what comes before.

## Votes that count

Listeners can vote for the song on air, if you turn on the votes in the settings of the public page. **How much the votes count**, in the settings of the station, decides what happens next: with "Not at all" they are only a number, and with "A lot" the songs people like come back clearly sooner.

No song ever disappears, and none takes over: the limits on repeated songs and artists stay the same. The votes of the last six months count, and a couple of votes move very little, so one person alone cannot choose the music. The queue tells you when a song is there because people like it.
