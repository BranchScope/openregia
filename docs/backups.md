# Backups, and going back to a moment

There are two, both under **System > Backups**. They work well together.

| | Scheduled backup | Continuous backup |
|---|---|---|
| How often | Once a day, at the time you choose | Within half a minute of every change |
| Where | On this server or in a [storage](storage.md) | In a storage of the kind **Backup** |
| What is in it | Settings, playlists, schedule, statistics, pictures, the emergency track and the sound at the beginning of each stream. The music too, if you ask for it | The same, never the music |
| What you lose if the server breaks | Up to a day | The last half minute |
| Going back | To one of the days you keep | To any minute |

## Continuous backup

_From version 1.10.0._ Whoever deletes a playlist by mistake at 9:43 can go back to 9:42.

1. Under **System > Storage** make sure there is a storage of the kind **Backup**. Better if it isn't on this computer: if the disk breaks, everything is still there. A [Hetzner Storage Box](storage.md#step-by-step-a-hetzner-storage-box), a NAS or an S3 bucket will do.
2. Under **System > Backups > Continuous backup** turn on **Send every change right away**.
3. Choose **How many days back** you want to be able to go: from 1 to 90, 7 to begin with.

A whole copy leaves once a day, and after it only what changes, in small files. The page says up to when everything is safe. If the storage doesn't answer, the changes wait on this server and leave when it comes back. If you [encrypt the backups](encryption.md#encrypt-the-whole-backup), these are encrypted too.

**It does not contain** the music and the recordings: for those there is the [second copy](storage.md), in **Storage**. The rows on how the computer is doing and who is signed in are only in the daily copy.

It is off to begin with. When it is off the database takes note of nothing, and it costs nothing.

## Going back

**System > Backups > Go back to a moment > Choose the moment.** Write the day and the time.

- **Go back** puts settings, playlists, schedule and statistics of every station as they were then. The radio is silent for about half a minute. The music stays where it is.
- **Only make a backup file of that moment, without changing anything** is for looking first: the file joins the available copies.
- You can change your mind and go forward again: what was there before you went back is kept as a moment too.

If the server doesn't start, or you prefer the terminal:

```
./openregia.sh restore "2026-12-31 09:42"
```

## Does it really open?

_From version 1.11.0._ A backup nobody has ever opened may turn out to be damaged on the very day you need it. Once a week, right after a backup, OpenRegia takes the last one **from where it was sent** and restores it into a separate database, which it then deletes. The radio is not touched.

It checks that the file is whole, that every part of the database comes back with all its rows, that the pictures are there and that keys and passwords open. If the backup contains the music, it checks that the files are there, with the right size. If the continuous backup is on, it also checks that the last changes apply, up to the last minute sent.

- The result is under **System > Backups > Test of the backups**, with the last ten. **Test it now** does one right away.
- If something is wrong, it says what to do. The warning is also in **System > Server status**, in the check-up, and in the [Telegram remote control](remote-control.md) if you use it.
- It is on to begin with. To turn it off: **Test the last backup every week**. Without backups there is nothing to test, and it does nothing.

It works slowly, leaves the processor to everything else, and never runs during a live show: if one begins, it stops. On our computer a database of 1.3 GB took about a minute with two processor cores and two minutes with one, and the sound had no longer gaps than usual. A small radio takes a few seconds.

What to know:

- It needs free space: twice the size of the database, plus 1 GB. If there is not enough, it says so and does not begin.
- It downloads the backup from the storage. If the storage makes you pay for what you download, keep it in mind. Above 5 GB, the weekly test does not read the music: **Test it now** does.
- It cannot try your [recovery code](encryption.md#do-this-first): only you have it. Make sure you know where it is.
- If you use a PostgreSQL of your own, its user must be allowed to create databases and roles. The one installed with OpenRegia already is.

## On another server

If the server is lost, install OpenRegia on a new one, add the same storage of the kind **Backup** and open **Choose the moment**: under **Moments of** there is also **Another server**. It asks for the [recovery code](encryption.md#do-this-first), or the backup password, of the server that is gone. The code is what opens your keys and passwords, so make it before you need it.

## The settings in a file

_From version 1.14.0._ A backup is for putting back everything. To look at the settings, compare them or copy them, each station can write them all in one text that people can read: streams, playlists with their hours, DJs, clocks, announcements, shows, sponsors, automations, the look of the page, the sound.

**Station > Settings**, button **In a file**:

- **Download the settings** gives you `your-station.yaml`. The order is always the same, so two files of two days only differ where something changed.
- **Choose the file** compares a file with the station as it is now, and shows one by one what would change. Nothing is touched until you press the button **Put 3 changes in place**. Everything arrives as one change: **Undo** puts it all back.
- **Or from another station of yours** does the same without downloading anything.

You can also write in the file by hand, or keep only a piece of it. This is a whole file:

```yaml
openregia: 1
playlists:
  - name: Morning music
    weight: 5
    schedule:
      - start_time: "07:00"
        end_time: "10:00"
        days: [mon, tue, wed, thu, fri]
```

What the file does not say stays as it is. To take away the playlists, the DJs and the rest that are not in the file, tick **Also take away what the file does not have**. Podcasts, sponsors and goals always stay, because their history would go away with them.

What to know:

- **Never in the file**: keys, passwords, access codes, the accounts of the integrations, blocked IP addresses, notes about a DJ or a sponsor, Liquidsoap code. An address that could open something, such as `http://user:password@…`, says that it was left out. In another station you write those again by hand, and the list tells you which ones.
- Music, jingles, recordings, pictures, episodes and the tracks chosen by hand for a playlist are not settings: [the backup](#backups-and-going-back-to-a-moment) has them. Linked folders and the rules of a playlist are in the file.
- In another station, things find each other by name. If a name is not there, the list says it.
- You can change only what your role allows.

To keep it in Git, a program can download it with an [API key](upkeep.md) of who takes care of the station:

```sh
curl -fsS -H "Authorization: Bearer YOUR-KEY" https://radio.example.com/api/stations/your-station/file > your-station.yaml
```

## Templates

_From version 1.19.0._ A show, a clock, a playlist, a theme or a [special period](clock.md#special-periods) that works can go to another station in a moment, or be kept ready for the next one you open.

Open its menu (the three dots next to a playlist, a show, a special period or a theme of yours; for a clock the button at the bottom of its page) and choose **Use it elsewhere**. Then choose where:

- **Another station of yours.** First you see what would arrive, what is there already and what to look at. Nothing happens until you press **Copy it there**.
- **Keep it ready for the next station.** It goes in **Station > Templates**, which is the same list in every station. There, **Use it here** brings it to the station you are in. What is kept stays as it was that day, even if the original changes or its station is deleted.

Each thing brings what it is made of: a clock its playlists and its announcements, a lineup its playlists, a show its playlists and its picture, a theme its pictures.

- **It arrives turned off**, unless you choose **Turn it on right away**. Nothing changes on air, or on the public page, until you turn it on.
- **What is there stays as it is.** If the clock needs the playlist "Jingles" and the other station already has one with that name, that one is used. If there is already a clock with the same name, the new one is called "Morning (2)".
- It all arrives as one change: **Undo** takes it away.

What to know:

- **Tracks** arrive when the two stations share the music, or when the same song is in the library of the other one. Audio files are not copied: the window tells how many tracks of how many were found.
- **People don't travel**: a show goes without its DJs, unless the other station has a DJ with the same username. Podcasts stay where they are too.
- You can take from a station, and bring to another, only the things your role lets you change there. A template is seen by who keeps it and by who takes care of those things in the station it comes from. Only who keeps it, or an administrator, can rename it or delete it.
- To copy a whole station, duplicate it from **My stations**; to compare two of them, use [the settings in a file](#the-settings-in-a-file).

## Before the versions

`./openregia.sh update` makes a backup of its own before every update, whatever you have turned on here. See [Check-up and updates](upkeep.md).
