# Backups, and going back to a moment

There are two, both under **System > Backups**. They work well together.

| | Scheduled backup | Continuous backup |
|---|---|---|
| How often | Once a day, at the time you choose | Within half a minute of every change |
| Where | On this server or in a [storage](storage.md) | In a storage of the kind **Backup** |
| What is in it | Settings, playlists, schedule, statistics, pictures. The music too, if you ask for it | The same, never the music |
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

## Before the versions

`./openregia.sh update` makes a backup of its own before every update, whatever you have turned on here. See [Check-up and updates](upkeep.md).
