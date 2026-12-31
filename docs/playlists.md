# Playlists that fill themselves, and mixes

Two things a playlist can do from version 1.7.0. Both are in its window: **Playlists**, then **New playlist** or **Edit**.

## It fills by itself

Choose **It fills by itself** and write the rules, such as "genre contains jazz", "year at least 1990", "last time on air at least 7 days ago". The tracks that follow them come in, and leave when they no longer do. The window says how many there are while you write.

- A rule can look at title, artist, album, genre, record label, folder and file name, year, length, speed of the beat, how many days ago the track was added or last played, plays in the last 30 days, likes minus dislikes, and whether it has a video.
- Choose whether a track has to follow **All the rules** or **At least one**.
- **How many tracks at most** keeps only the first ones, in the order you choose: the newest, the oldest, the most liked, the most or the least played.
- The tracks you add by hand stay, whatever the rules say.

The list is brought up to date a few seconds after you add or change music, and every ten minutes for the rules that look at plays and votes. A new track goes on air as soon as it follows them.

## Mixing like a DJ

With **Mix the tracks like a DJ** on, OpenRegia finds the speed and the key of each track of that playlist. Then it chooses the next one among those that go well with the one on air, and starts it on the beat. The queue says why: speed in BPM, and key.

- It works for music with a steady beat, such as house, techno, disco and much pop. Where the beat changes, or the speeds are too far apart, the tracks cross as usual.
- **No track is sped up or slowed down**: the sound stays the one of your files. For this reason the two tracks play together for a few seconds, and not for a minute.
- The limits on repeated songs and artists stay the same. The more music there is in the playlist, the better the choice.
- Each track is measured once, one at a time and with the lowest priority: a few seconds each.
- If crossfades are off, in the **Audio** page, there is no mix.

## Tracks with more than one artist

_Since version 1.9.1 the guests in the title count too._ OpenRegia keeps the artists of a track one by one. Each of them counts in the charts of **Statistics**, is found by the searches, and is seen by the limit on repeated artists.

They come from the file. If it already lists its artists one by one, that list counts. Otherwise OpenRegia looks at how they are written:

- in the artist: `Mina, Celentano`, `Mina; Celentano`, `Mina feat. Celentano`;
- in the title: `Acqua (feat. Mina, Celentano & Battisti)`, `Acqua ft. Mina`, `Acqua (with Mina)`.

A comma separates two artists, except in well-known names such as *Tyler, The Creator* and *Earth, Wind & Fire*. An "&" in the artist doesn't, because it's often part of the name of a band. What people read on air doesn't change.

If one is wrong, open the track in **Music** and fix its **Artists**: what you write there stays.
