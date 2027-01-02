# Playlists that fill themselves, and mixes

Two things a playlist can do from version 1.7.0. Both are in its window: **Playlists**, then **New playlist** or **Edit**.

## It fills by itself

Choose **It fills by itself** and write the rules, such as "genre contains jazz", "year at least 1990", "last time on air at least 7 days ago". The tracks that follow them come in, and leave when they no longer do. The window says how many there are while you write.

- A rule can look at title, artist, album, genre, record label, folder and file name, year, length, speed of the beat, how many days ago the track was added or last played, plays in the last 30 days, likes minus dislikes, [hearts](statistics.md#hearts), and whether it has a video.
- Choose whether a track has to follow **All the rules** or **At least one**.
- **How many tracks at most** keeps only the first ones, in the order you choose: the newest, the oldest, the most liked, the most or the least played.
- The tracks you add by hand stay, whatever the rules say.

The list is brought up to date a few seconds after you add or change music, and every ten minutes for the rules that look at plays and votes. A new track goes on air as soon as it follows them.

## Mixing like a DJ

With **Mix the tracks like a DJ** on, OpenRegia finds the speed and the key of each track of that playlist. Then it chooses the next one among those that go well with the one on air, and starts it on the beat. The queue says why: speed in BPM, and key.

- It works for music with a steady beat, such as house, techno, disco and much pop. Where the beat changes, or the speeds are too far apart, the tracks cross as usual.
- **No track is sped up or slowed down**: the sound stays the one of your files. For this reason the two tracks play together for a few seconds, and not for a minute.
- The limits on repeated songs and artists stay the same. The more music there is in the playlist, the better the choice.
- With few artists, the time before one of them comes back gets shorter. The same artist never plays twice in a row, as long as somebody else in the playlist has not just played _(since version 1.12.1)_.
- Each track is measured once, one at a time and with the lowest priority: a few seconds each.
- If crossfades are off, in the **Audio** page, there is no mix.

## Tracks with more than one artist

_Since version 1.9.1 the guests in the title count too._ OpenRegia keeps the artists of a track one by one. Each of them counts in the charts of **Statistics**, is found by the searches, and is seen by the limit on repeated artists.

They come from the file. If it already lists its artists one by one, that list counts. Otherwise OpenRegia looks at how they are written:

- in the artist: `Mina, Celentano`, `Mina; Celentano`, `Mina feat. Celentano`;
- in the title: `Acqua (feat. Mina, Celentano & Battisti)`, `Acqua ft. Mina`, `Acqua (with Mina)`.

A comma separates two artists, except in well-known names such as *Tyler, The Creator* and *Earth, Wind & Fire*. An "&" in the artist doesn't, because it's often part of the name of a band. What people read on air doesn't change.

If one is wrong, open the track in **Music** and fix its **Artists**: what you write there stays.

## The same recording twice

_Since version 1.11.0._ A library that has grown for years holds the same song more than once, under different names. **Station > Music > Tidy up > Duplicates** recognizes them by listening to them.

1. Press **Look for duplicates**. OpenRegia listens to each track once, one at a time and with the lowest priority: about half a second per track, so a library of 50,000 takes around eight hours. You can close the page, and a restart doesn't lose the work.
2. Under **Same recording** you find the groups. One copy is already chosen, and the page says why the others are worse: a lower quality, seconds of music missing, or a file made from a worse one. Listen to them, and choose another if you like.
3. Press **Keep the chosen one, delete the other**. The copy that stays takes the place of the others in playlists, queue, requests, votes, charts and history, and gets the details and the cue points it didn't have. **The other files are deleted.**

**Same title and artist** shows the tracks with the same name instead, without listening to them: they can also be two versions of a song.

Nothing is deleted until you press that button. If two tracks are not the same, press **They are not the same**: they aren't proposed again.

With **Listen to the new tracks too**, whatever arrives later is compared within ten minutes. It is off to begin with.

**Good to know**

- The volume, the format, a cut beginning or a few seconds of silence don't matter. A live version, a remix, a cover or a radio edit is not the same recording: at most it shows up under **Similar, not the same**, only to listen to.
- It was tried on music made for the tests, with 1,028 pairs of copies and 655,774 pairs of different songs, without a mistake. Your library is another matter: a cover played note for note like the original may look the same, so listen before you delete.
- Tracks longer than three hours or shorter than about five seconds are left out.
- Stations that share the same storage share its files too: what you keep or delete here changes for all of them.

## Files with something wrong

_Since version 1.12.0._ A file can look fine and sound bad: saved at 320 kbit/s from a smaller one, cut halfway, distorted, with one channel silent. **Station > Music > Tidy up > X-ray of your files** finds them and says what to do with each.

1. Press **Check the files**. OpenRegia listens to each file once, one at a time and with the lowest priority: less than a second for a four-minute track on the computer where it was tried. It stops while the server has more urgent things to do. You can close the page, and a restart doesn't lose the work.
2. Read the list, the worst first. Each track says what is wrong, why it matters, and whether to replace it, listen to it or leave it. **Listen at** starts a few seconds before the point.
3. Choose:
   - **Replace it with a better copy**: choose the file from your device. It is checked too, and you are asked again if its length is different or something is wrong in it. Then it takes the place of the old one in playlists, requests and statistics, and keeps the details you wrote. The old file goes to the [bin](undo.md#what-is-deleted-waits-in-a-bin).
   - **Play it only from … to …**, for a long silence in the middle, and **Make it fade out**, for a track that ends all at once. They move the cue points: the file doesn't change.
   - **Leave it as it is**: it goes away from the list, and you find it under **Left as they are**.

| What it finds | What it means |
|---|---|
| Can't be read | There is no sound in the file |
| Cut | The file says it lasts longer than it does: a copy or a download was interrupted |
| Damaged | Some pieces can't be read, and may sound like clicks or gaps |
| Silent channel | Only the left or the right side can be heard, for the whole track or from a certain point |
| Distorted | Recorded too loud, with the peaks cut off |
| Less quality than it says | It is saved as 320 kbit/s or FLAC, but the sound comes from a file of about 128, 160 or 192 |
| Opposite channels | The two sides cancel each other where there is a single speaker |
| Long silence | Ten seconds or more with no sound, in the middle |
| Ends all at once | The music stops at full volume: the end may be missing |

In **Station > Music**, the filter **With something wrong in the file** shows the same tracks, and each has its **X-ray of the file** in its details, where you can also check a single one. With **Check the new files too**, whatever arrives later is checked within ten minutes. It is off to begin with.

**Good to know**

- It was tried on music made for the tests, not on real records: 17 pieces, from a quiet piano to loud rock, saved in 42 ways with the most common programs. None of those 714 good files was called false. Your library is another matter: listen before you replace.
- It prefers to miss a false one than to accuse a good one. Of the files saved again from an MP3 or an AAC of 128 to 192 kbit/s it finds a bit more than half. It misses nearly all of those that come from Opus or WMA, those saved again at a variable rate, and quiet music with few high notes.
- A recording from an FM radio, from a digital tape at 32 kHz or from an old sampler stops at the same point as a small file, so it looks false even when it is the original. Leave it as it is.
- Music distorted on purpose, and sounds made by a computer with square waves, can be called distorted.
- It can't see everything: a good copy of a bad recording is still a bad recording.

## Details that are missing

_Since version 1.12.0._ **Station > Music > Tidy up > Missing details** looks for the year, genre, cover, album, label, composer and ISRC code that your tracks don't have. It asks [MusicBrainz](https://musicbrainz.org), an open encyclopedia of music written by its users, and its [Cover Art Archive](https://coverartarchive.org).

1. Press **Look for what is missing**. The encyclopedia answers one question per second, so a track takes a few seconds, and 1,000 tracks about two hours. You can close the page. For a few tracks only, select them in **Station > Music** and press **Find the missing details**, or press it in the details of one.
2. What is found waits under **To decide**. **No doubt** means that the names and the length agree. **Check it** means that something doesn't: it may be a live version, or another song.
3. Take away the tick from what you don't want, then **Accept** or **No, thanks**. **Accept the … without doubts** takes all the sure ones at once, and **Undo** puts everything back.

Nothing changes until you accept, and only the empty boxes are filled: what you wrote stays. If the station writes the details in the files, the files get them too.

**Recognize the tracks by their sound.** Without it, a track is looked for by its ISRC code, or by its title and artist: with a wrong name it isn't found. [AcoustID](https://acoustid.org) recognizes the sound itself. It wants a key, which is free for non-commercial use only: register an application on its site, and paste the key at **Missing details > Recognize the tracks by their sound**. A track without an artist then gets its name too.

**Good to know**

- MusicBrainz receives the title, the artist and the ISRC code. AcoustID receives a fingerprint of the first two minutes and the length. Both see the internet address of your server and the name of the program, as any site does, and nothing else about the station.
- The year is the one of the first time that recording came out. When the encyclopedia knows it only from a collection of old songs, no year, album or cover is proposed.
- The encyclopedia is often too busy to answer. OpenRegia waits and asks again. After five failures in a row the search stops, the page says so, and it starts again by itself within ten minutes.
- Genres are in English. If your library already uses one of those found, that one is proposed, written your way.
- The encyclopedia is written by people: it can be wrong, and knows little of small or local artists. A recording can have several ISRC codes: the first is proposed, so check it before a [report](reports.md) where it matters.
- Covers are protected by copyright, like the music. The archive doesn't give a license for them.
- With **Look for the details of the new tracks too**, tracks that arrive later are looked for as well. It is off to begin with.

## In installments

_From version 1.18.0._ An audiobook, a play or a long concert goes on air a part at a time, always at the same hour. **Programming > In installments**.

1. Put the whole recording in **Station > Music**, as one file.
2. Press **Choose a recording**, then **Divide it**. It is cut in the longest pauses, or between two chapters if the file has them. Ten hours of audio take a few minutes, and you can leave the page.
3. Look at **The parts**: the triangle plays how each one starts. With the pencil you give a title and move the cut to another pause. The menu splits a part in two, or joins it with the following one. To have longer or shorter parts, press **Divide it again** in the menu at the top.
4. Press **Turn on**, and choose the time, the days and the first day.

**It goes on from where it was.** If a part is interrupted, by a live show or because somebody skips it, the next time it goes on from the pause before that point. If the radio was off at that hour, the same part goes on air the next time. To go back or ahead, open the menu of a part and press **Go on from this part**.

**A voice before each part.** It says the title, the number of the part and what happened before. You write what happens in a part with its pencil, and it is read before the next one. **Propose it from what is said** listens to the part and takes the sentences that matter most: read them before you use them. It needs [speech recognition](shows.md#searching-what-was-said).

**Good to know**

- At its time the part cuts the track on air. In the schedule and on the public page it is there like any other playlist, with its title.
- The next part is prepared as soon as one is over. If it cannot be, the page says why, who looks after the playlists receives a message on Telegram, and OpenRegia tries again every ten minutes. Until then nothing goes on air in its place.
- The part on air is a file in the **Installments** folder of your music, replaced each time. The whole recording is never changed.
- Audiobooks, plays and concerts have rights of their own, which the usual license of a radio often doesn't cover. Ask before you broadcast them.

## Bringing them from another program

_From version 1.14.0._ If you come from another program for the radio, your playlists do not have to be made again. **Programming > Playlists**, button **From another program**.

1. Upload your music first, in the same folders it had. These files only say where the music was: OpenRegia finds each track by its name and its folder, or by artist and title.
2. Choose the files of the program, all together.
3. Look at what was found: how many tracks are in your library and which ones are missing, each playlist with its times, what cannot come over.
4. Leave the ticks on what you want and press **Bring it here**. It is one change, and **Undo** takes it all back.

The playlists arrive turned off, so nothing goes on air before you have looked at it. If you prefer, tick **Turn on right away the ones that were on there**.

| From | The files | What comes over |
|---|---|---|
| Mixxx | `mixxxdb.sqlite`. On Windows it is in `%LOCALAPPDATA%\Mixxx`, on Linux in `~/.mixxx`. Close Mixxx before you copy it | Playlists and crates. Where a track begins and ends, and where the next one comes in: from the intro and outro cues, or from the first and last sound that Mixxx found. Mixxx has no times |
| RadioBOSS | The `.sdl` file of the scheduler and the `.m3u8` playlists it plays | Playlists, and the events that play a playlist or a file: at a time, or at some minutes of every hour, on their days. Cue points are not in these files |
| SAM Broadcaster | The tables `songlist`, `category` and `categorylist`, as SQL from MySQL or Firebird, as CSV or as XML | Categories, jingles, where the singing starts and where the next track comes in |
| Another one | `.m3u`, `.m3u8` or `.pls` playlists | Playlists |

For AzuraCast there is a way that brings the music too: see [Moving your stations here](azuracast.md#moving-your-stations-here).

What to know:

- RadioBOSS and SAM do not publish how their files are made. We follow what people who read them have found out, and tried it on files made by us, not on those of a real station. If something does not look right, press **Undo** and tell us.
- The events of RadioBOSS that are commands, such as changing the volume, and those that come back once a year stay out. An event at some minutes of the hour plays one track each time, not the whole list.
- The times and the PAL scripts of SAM stay out, and so do its other points. The database of Firebird itself (`.fdb`) cannot be read: export it as SQL first.
- Cue points are not put on a track that lasts two seconds more or less than the one there: it would be another version. Nor where you have already put some, unless you ask for it.
- At most 500 files and 1 GB at a time. The server reads them, forgets them right away, and runs nothing of what is in them.
