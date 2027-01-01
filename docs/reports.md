# Reports for collecting societies

Whoever broadcasts music usually has to hand in the list of what they played. OpenRegia prepares it from the history of the station, laid out the way each kind of society asks for it.

Open **Statistics** and press **Royalty report**, then choose the period.

## Which one to choose

| Who you hand it to | Some of them | What it holds |
|---|---|---|
| Those who protect authors | SIAE, SACEM, GEMA, SGAE, PRS, SPA, ZAiKS, BUMA | Title, composers, artist, how many times and for how long |
| Those who protect performers and record companies | SCF, Nuovo IMAIE, PPL, GVL, SCPP, AGEDI, SENA | Title, artist, album, label, ISRC, how many times and for how long |
| SoundExchange | United States | The text file it asks for |

There are also a plain list of tracks and a list of every single play. They open in Excel, LibreOffice and Google Sheets.

Every society has its own rules, and some want the list only through their own site or program. Check with yours the first time: if a column is missing, [tell us](https://github.com/BranchScope/openregia/issues).

## Filling in what is missing

Composers, labels and ISRC codes are often missing from music files. The page shows the tracks that lack something, the most played first, and you can write what you know.

**Look for what is missing** asks [MusicBrainz](https://musicbrainz.org), an open encyclopedia of music written by its users. It receives only title and artist, one track a second as its rules ask. OpenRegia fills in only the empty boxes, and leaves a track alone when it is not sure which one it is.

Look over the result before you hand it in. MusicBrainz is reliable but not complete, and the signature on the report is yours.

## What counts as played

Everything that went on air during the period, with the time it really played: a track skipped halfway counts only for the minutes people heard. Jingles, sponsors and announcements stay out. What a DJ plays live is there only if their program sends the title.

## A recording of everything that goes on air

From version 1.14.0 the station can keep what it sends out, day and night: for a listener who complains, a sponsor who wants to hear their ad, a live show somebody forgot to record. It is in **Audience > 24-hour recording**, and it is off until you turn it on.

1. Turn on **Record everything that goes on air**, and choose the format, the quality, for how many days to keep it and in which storage. Before you save, the page says how much room it takes and how much there is. At 48 kbit/s it is about half a gigabyte a day.
2. To find a moment pick the day, then click a point of the bar or write the time and press **Listen from here**. It goes on by itself from one hour to the next.
3. To take a piece away write also the time in **To** and press **Download the piece**. It is an MP3, up to three hours long.

- **What is in it.** What the station sends out before it is compressed: music, live shows, calls, ads, with the sound processing. Each hour is a file, in the storage you chose, in the folder `on-air`. Until the storage has taken it, it waits on the server.
- **What is missing is written.** In the recording each sound is at the time when it went on air. Where there was none there is silence, and the page lists those times, to the second. When you update OpenRegia the recording goes on with the sound that listeners hear meanwhile. If the server or the station restarts on its own, the seconds without sound are missing.
- **The disk.** When less than 2 GB are free the recording stops, and the overview says so. It starts again by itself when there is room.
- **Who can hear it.** Only who has the permission **Hear the 24-hour recording**, in **Users and roles > Roles**. To change how it is recorded one also needs the permission to edit the station. It never goes on the public page, in podcasts or in feeds, and each piece somebody downloads is in the activity log.

**What to know.** The hours older than you chose are deleted for good, and they are not in the backups: if you need them for longer, choose more days or a storage that has its own copies. A standby server copies them too when they are on this server. A station that is recorded never [sleeps](sound.md#a-station-that-sleeps). How long a recording like this can be kept, and what you have to tell the people who talk in it, depends on your country: ask who follows you.
