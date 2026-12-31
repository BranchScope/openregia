# Finding new music

_From version 1.9.0._ In **Music > Find music** you look for songs that your station doesn't have yet, and put them in its library without leaving the control panel.

It is off until the administrator adds a source, in **System > Sources of music**. Until then OpenRegia asks nothing of anybody. Afterwards the administrator finds **Manage sources** at the top of the page too.

> Take only music you have the right to use. A license to broadcast doesn't always cover the copy of a file, and the terms of some services don't allow downloads. Whoever runs the station is responsible for it.

![The search page with a playlist: the songs with their covers, one that is in the library already and one with the question "Is it this one?"](img/find-music.webp)

## Looking for a song

1. Write a title, better with the artist, and press **Search**.
2. Tick the songs you want. The ones you already have say **In your library**. **Next** brings more of them, and what you ticked stays ticked.
3. Choose the folder and, if you like, a playlist. Then press the button at the bottom.

They arrive one at a time, with their title, artists, album and cover. You can close the page: the list is there when you come back.

Changed your mind? The **X** next to a song takes it off the list, also while it is arriving. **Stop and clear** does it for all of them. What is in the library already stays there. If you choose a song that you already have, it isn't taken again: it only goes in the playlist you picked.

## Sorting and filters

_Since version 1.9.1._ Above the songs you choose:

- **Songs per page**: from 5 to 100. Your browser remembers it, and the order too.
- **Sort by**: title, artist, album, length or quality. The arrow next to it turns the order around.
- **Quality**: only from 192, 256 or 320 kbit/s up, or only lossless files. It's there when the source says the quality of its songs. YouTube Music doesn't.
- **Only the ones you don't have**.

Sources give their songs twenty at a time, so the order and the filters work on those found so far. As you turn the pages, more come and take their place. **Take** only takes the ticked songs that pass the filters.

## A whole playlist from Spotify

Paste the link of a playlist, an album or a song. OpenRegia reads the names from the page that Spotify makes for other sites, then looks for each song in your source. Nothing else is taken from Spotify, and you don't need an account.

It compares title, artist and length, so a live version or a cover is not taken for the original. When it is not sure it asks **Is it this one?** and shows the closest ones. Those stay unticked until you choose.

Spotify shows only the first 100 songs of a playlist. For a longer one, split it into smaller ones.

A hundred songs take two or three minutes. OpenRegia asks without haste, because YouTube Music stops answering whoever asks too much in a row. If it happens, the page tells you: wait 15 minutes and press **Continue**, and it starts again from where it was.

The songs can go straight into a new playlist with the same name.

## The sources

| Source | What you get | What it needs |
|---|---|---|
| YouTube Music | Opus, about 130-160 kbit/s | Nothing |
| Jamendo | FLAC | A free key |
| Your own music server | The files as they are | Address, name and password |

**YouTube Music** has almost everything. OpenRegia does the search, and [yt-dlp](https://github.com/yt-dlp/yt-dlp) takes the file. It is a free program that is not part of OpenRegia: it is downloaded from its page when you turn this source on, and kept up to date.

**Jamendo** has music that its authors let people download. Next to each song there is its license: many don't include commercial use or broadcasting. The key is the "client id" of an account on [devportal.jamendo.com](https://devportal.jamendo.com).

**Your own music server** can be Navidrome, Gonic, Nextcloud Music or any other that speaks [OpenSubsonic](https://opensubsonic.netlify.app). You can add as many as you like.

### Why not 320 kbit/s

YouTube Music doesn't have it. Its Opus at 130-160 kbit/s sounds better than an MP3 with the same number, and OpenRegia keeps it as it is. If you need an MP3, for example for an old player, choose **MP3 at 320 kbit/s**: the file gets bigger, but the sound doesn't get better. For the best sound take FLAC files, from Jamendo, from your own server or from the shops where you buy music.

## When YouTube doesn't answer your server

YouTube often refuses the servers people rent. The songs then say **YouTube doesn't answer this server**. The search works all the same: only the files don't arrive.

A computer at home can take them for you, with an OpenRegia of its own:

1. On the server open **System > Sources of music**, edit **YouTube Music** and choose **A computer at home takes them**. An address and a code appear.
2. On the computer at home open **System > Sources of music > Add a source > Help another OpenRegia**, and copy them there.

From then on you choose the songs on the server, and the computer at home takes them and sends them over. It needs no open ports. When it is off the songs wait.

The code only lets that computer receive the list of the songs to take and send them. It gives no access to the control panel. To change it, delete the source and add it again.
