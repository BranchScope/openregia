# Undo

_From version 1.11.0._ Every change made in the control panel can be put back, also the day after. The reason is simple: on a station with several people, somebody sooner or later deletes the wrong playlist.

## At once

After a change a message appears at the bottom with **Undo**. Press it, or Ctrl+Z while it is there, and everything is as it was: the playlist with its tracks and its hours, the track with its file, the settings with their values.

If you undo by mistake, undo that too.

## Later

Open the **Log** of the station, then **Activity log**. It lists who changed what and when, with how it was and how it became. What can still go back has **Put back**.

Administrators also have it for the whole server, in **System > Activity log**.

- If somebody changed the same thing afterwards, OpenRegia says what and asks before going on.
- Inside a page of settings only what that change touched goes back. What others changed later stays.
- _From version 1.20.1._ Putting a change back gives nobody a permission that you could not give by hand today. In that case **Put back** is not there.
- Changes can be put back for 30 days. Beyond that they stay in the list, as a memory.

## What is deleted waits in a bin

Tracks, episodes and recordings are not deleted at once: they wait in a bin inside their own storage, so they can come back. In **System > Settings** choose how long with **Keep what is deleted**: 7 days at first, 0 to delete at once.

- The bin takes up room. In **System > Storage** you see how much, and **Empty the bin** frees it.
- When the disk is about to be full the bin empties itself, from the oldest file.
- A station that was deleted comes back with its music and programs, but without its statistics and the list of what it played.

## What used the thing you deleted

_From version 1.11.14._ Whatever pointed at it goes on working without it:

| You delete | What happens to who used it |
| --- | --- |
| A track | It leaves the playlists and the **Studio** buttons. Its podcast episode is no longer published. The royalty report still says who wrote it |
| A playlist | Its podcast keeps the episodes, and new ones are added by hand. Its minutes of the [clock](clock.md) go back to the usual rotation. The vote for the next track stops |
| A DJ | The recordings stay, if you say so, with the name of who made them |
| A podcast, a show, an announcement | The show, the rundown or the clock that used it stays, without it |

When something is left with nothing to do, the **Overview** says so: a sponsor whose recordings are all gone, an automation that uses something deleted.

## What does not go back

- What has already happened: a song that went on air, a message that was sent, a live on a platform.
- Passwords and keys: for safety they are never written in the log.
- Everything at once, as it was at a certain time: for that there is the [continuous backup](backups.md#continuous-backup).
