# Check-up and updates

How to know that everything works, and how to move to a new version without surprises.

## Check-up

Press **Check-up** at the top of any page of a station; on a phone it is in the **Overview**. In a few seconds OpenRegia:

- listens to every address of the station and measures its volume;
- comes in from the outside, through your domain, and looks at the HTTPS certificate and at the ports;
- knocks on the platforms of your [live videos](live-video.md);
- writes and reads a file in every storage;
- looks at disk, memory, processor, database, clock and backups, and whether you have a [recovery code](encryption.md).

What needs attention comes first, and says in plain words what to do. The check-up changes nothing and nobody hears it, so you can run it during a show.

Some home routers do not let a computer reach itself through its public address. In that case a port can look closed while it is open: try from a phone on mobile data too.

Whether a stream key is right can only be seen by going live. The check-up tells you that the platform answers, not that it will take the key.

## Find a setting

_From version 1.15.0._ There are hundreds of settings. Instead of going through the pages, write what you are looking for in **Search**, at the top of the menu (**Find a setting** up to version 1.18.0). On a computer, Ctrl+K opens it from any page, and so does `/` when you are not writing.

1. Write a word or two: `volume`, `logo`, `password`. Small typing mistakes are fine, and so is the English name.
2. Under each result there is the way to get there, for example **Station > Settings > Who can listen**.
3. Press it: the page opens, with the window or the section the setting is in, and the setting lights up for two seconds.

It finds the pages too, and only what your account can open. From a station it also looks in the settings of the server: the way begins with **System**.

- Some settings show up only after another one is on. In that case the one to turn on lights up, and a line says so.
- What belongs to one thing only, such as a playlist or an episode, is inside that thing: the list it is in lights up.
- The address of the page leads to that setting. Copy it to show somebody where it is.

## What the server is doing

**System > Server status**, from version 1.8.0, shows more than how full the server is:

- **Who is using the processor**: mixing the programming, live video, sound encoded for listeners, jobs that can wait, and everything else on the machine.
- **How the server did** in the last day or in the last seven: processor, memory, lost frames of the live video and holes in the sound. A hole is counted when the sound of a station stops for a second or more.
- **Taken by the provider**: on a rented server the processor is often shared with other customers. When they need it, yours waits, and the sound or a live can stop for a moment even if your server looks almost idle.

When something is about to be heard, a warning appears at the top of the page and reaches the [Telegram remote control](remote-control.md), if you use it: processor above 90% for five minutes, memory above 93%, more than ten seconds of video lost in five minutes, three holes in the sound in ten minutes, more than 10% of the processor taken by the provider, disk almost full, a storage of the recordings that has not answered for five minutes. When the sound stops, from version 1.10.3 the warning also says why, if the server knows: the disk did not answer, or the processor had too much to do. Each warning arrives once, and again only if the problem comes back after a quarter of an hour of calm.

OpenRegia looks every ten seconds and writes one row every five minutes. It keeps them for seven days.

### How many listeners it can take

_From version 1.11.0._ **System > Server status > How many listeners it can take > Try it.** OpenRegia pretends to be 100 listeners, then 250, 500, 1,000 and so on up to 4,000 (2,000 with the automatic quality). They come in from where the real ones do and get the same sound at the same pace, first with one connection each and then, if it is on, with the automatic quality. In two to four minutes it tells you something like "About 2,300 people at 128 kbit/s. What gives in first is the network", with the numbers for each quality.

- **The pretend ones are not people.** They are not in the statistics, in the count of who is listening, in the limits or in the automations. Nobody else can pass for one of them.
- **Who is really listening comes first.** It stops climbing when the processor gets to 75%, when the memory is about to run out or when the sound is late for anybody. It does not begin during a live show, and if one begins it stops. The **Stop** button sends everybody away at once.
- **The network is worked out, not tried**: inside the server the line to the internet is not used. Write the **Upload speed of the server**, in Mbit/s. For a rented server it is on the page of the plan, where 1 Gbit/s is 1000; at home it is the upload in a speed test. There is no button to measure it, because it would take somebody else's server. OpenRegia counts on 90% of it, takes away what already leaves for something else, and adds 6% to the sound for the packets that carry it.
- **The disk** does not read again for each listener: everybody gets the same sound from memory. It is measured anyway, and the page says so if it is not true for you.

It is an estimate. Beyond the number it tried, it takes for granted that each listener costs as much as the ones before, and it never says more than ten times that number. A live video, a heavier program, or the line of the provider on a busy evening can lower it, so stay well below. If the server is doing other things meanwhile, the page says that the number of the processor is less certain: try again when it is quiet. The last result stays there with its date.

### Fire drill

_From version 1.17.0._ **System > Server status > Fire drill > Start the drill.** You find out what your listeners would hear if something broke, before it does. OpenRegia makes a small copy of a station, with pieces of eight of its tracks, and three pretend listeners. There it breaks four things, one at a time:

| What breaks | How |
| --- | --- |
| The audio engine | it is closed without a word, as when it crashes |
| The database | it does not answer for a minute |
| The disk | for a minute not one byte can be written, and the database stops with it |
| The storage of the music | the line drops for almost two minutes, with only three tracks [kept ready](storage.md) on the server. Only if the music is on an [external storage](storage.md) |

For each one the page says how many seconds of silence were heard, how many were disconnected, how long it took to be well again, whether any track is missing from the history, and what to do if it happens for real.

**Your station goes on as always.** The copy has a database of its own with a user who can see nothing else, a folder of its own, and addresses that exist only inside the server. Nobody tells it where the real ones are. The real disk is not filled, and the real database is not stopped: only the programs of the copy are kept from writing and from reaching theirs. If the server turns off halfway, the copy goes away at the next start.

- It takes five or six minutes, 600 MB of free memory and a little more than 1 GB of disk. It stops by itself when a live show starts, and you can stop it whenever you want.
- **It is not the whole truth.** The tracks of the copy are pieces of 20 seconds, so in a minute three or four of them begin: with yours, a break has to last much longer to do the same. The page says how much.
- It does not try the server turning off, or its line to the internet going down: for those there is the [standby server](standby-server.md).

### When the disk stops

The disk of a rented server is often shared too, and sometimes it does not answer for a few seconds. From version 1.10.1 the station goes on by itself: the pieces of the automatic quality and of the video are kept in memory, each track is read before its turn, and a recording waits without stopping the DJ.

If the server has little memory, the pieces that do not fit stay on the disk, as before.

### When the database stops

The music goes on. OpenRegia always knows the next hour of each station, chosen by the AutoDJ as it would do anyway, and plays it from memory. If the database stays away for longer, the same tracks go around again, from the one heard the longest ago.

- The tracks that play meanwhile, the listeners who come and go, the live shows and their recordings are written down as soon as the database is back, each with its own time.
- A DJ can go live with their own program, with the username and the password they had before.
- The public page shows what is on air. Who asks for a track, votes or signs in reads that the database does not answer, and to try again in a moment.
- Requests that were already in the queue, and a playlist that interrupts the others at a time of the day, may have to wait.

Do not restart OpenRegia while the database is away: it cannot start without it, and what was still to be written is lost.

### Prometheus and Grafana

If you already use them, the same numbers are at `/api/metrics`. Create an API key under **My account > API keys**, with a user who may see the server, and add this to `prometheus.yml`:

```yaml
scrape_configs:
  - job_name: openregia
    scheme: https
    metrics_path: /api/metrics
    authorization: { credentials: "your API key" }
    static_configs:
      - targets: ["radio.example.com"]
```

Every name starts with `openregia_`: for example `openregia_station_listeners`, `openregia_sound_holes_total`, `openregia_video_frames_late_total` and `openregia_machine_cpu_stolen_seconds_total`.

## A page that says how the station is doing

_From version 1.20.0._

When the radio stops, a hundred people write to ask whether it is their phone. **Station > Status page** gives them a page that answers for you. It is off until you turn on **The page is open to everybody**, and its address is the one of your station with `/status` at the end, for example `https://radio.example.com/demo/status`. It opens even if the public page of the station is off. If that is on, it has a link to this one at the bottom: **Does everything work?**

On the page people find:

- **Whether everything works now**, in one line, and since when it does not.
- **A line from you**, with its date. It stays until you take it away.
- **Planned maintenance**: press **Plan a maintenance**, choose when it begins and ends and what may stop. What stops in that time is not counted as a fault.
- **The last 90 days**: a bar for each day, for the station on air, the sound, the live video and the page.
- **What stopped**, from when to when, and why if OpenRegia knows it: an update, a server that was turned off and on again. Of each stop you can press **Write why**, and people read it there.
- **A feed** in the Atom format, for who wants to be told by their news reader.

Where it comes from:

- **On air**: whether the program that plays your station is running. If you turn the station off, it is by choice: the page says so, and it is not counted as a fault. A station that sleeps because nobody is listening is on air.
- **Sound**: from the silence alarm of the station, in **Station > Settings**. If the alarm is off, the page does not speak of the sound.
- **Live video**: the one that you send to the platforms. If even one of them is not working, it counts. The page does not say which.
- **The page**: whether OpenRegia was there to answer. If you have a computer that listens from outside, what it sees counts too.

Under **What the page speaks of** you can take away the sound and the live video.

Good to know:

- It counts from when you turn it on, and never makes up what it did not see. The days in which nobody was looking have only a line at the bottom. This is true after you restore a backup too: the time in between is not known.
- What lasts less than 20 seconds is not counted, for example a restart to change a setting.
- During an update, who is listening goes on hearing the radio: only the page is away, and only that is counted. If nobody is listening, the station stops with the program, and that is counted too.
- When the server falls without closing, for example because the electricity goes away, the beginning is known to within 30 seconds.
- **This page is on the same server as the radio.** If the whole server is off, this page is off too, and the page says so at the bottom. When the server is back, the time it was away is counted. The only remedy is a [standby server](standby-server.md): with one that is ready, the page says that another server is ready to take the place of this one.
- No address of a server, name of a machine or version is ever on it.
- While it is on, OpenRegia looks every 5 seconds at what it knows already, and writes to the database every 30 seconds. While it is off, it does nothing.

## Ask for help

_From version 1.17.0._ **System > Ask for help > Make the file.** One text file with what somebody needs to understand your server:

- the versions, the system, the processor, the memory and the disk;
- the measures of the last two days;
- the settings: switches and numbers as they are, and of each text only whether it is there;
- the warnings, the checks of each station, and how the last test of the backups and the last fire drill went;
- what went wrong in the logs, and their last lines.

**What is not in it**: passwords and keys, names of people, of stations and of playlists, emails, internet and IP addresses, titles of tracks. Where there was one, it says `[hidden]`. OpenRegia does not look for what to take out: it keeps only the words it uses itself and those of common errors, and takes out all the others. So now and then a harmless word goes too.

You read the whole file on the page before you download it, and you can delete what you want: you download exactly what you see. OpenRegia sends it to nobody. You find it only if you are an administrator. It is in English, for who helps you.

## Permissions with an end

_From version 1.20.0._

A role, a DJ and an API key can have a beginning and an end: for a guest of this weekend, somebody who fills in for a week, a program you are only trying. Choose it under each role in **System > Users and roles**, in the form of the [DJ](control-panel.md#djs), or in **My account > API keys**: **Only today**, **This weekend**, until Sunday evening, **For a week**, or the two dates you want. The times are those of the device you choose them from.

- When the time is over the door closes at once, on every device: who has nothing left is signed out, and who has other roles keeps those.
- **A live show is never cut.** Who is on air finishes the show, with what it takes to run it and nothing else, and then the door closes. If the line drops after the end, there are 20 seconds to come back.
- The day before, a message tells the person and who looks after the accounts: on their devices, on Telegram, and by email if the server can send it.
- **Who comes in now, and until when**, at the bottom of the same page, lists people, DJs and keys, first those who are about to leave. **Everybody** also shows who has no end.

Who comes in for a time can't give anybody what lasts longer than their own access, and can't make what opens a door by itself, like a user for the file transfer, a key for a keypad or a computer for the videos. What they set up while they were there, like playlists and shows, stays. An administrator without an end must always remain. And an administrator for a few days is still an administrator: while they are in, they can read the backups and change the settings of the server, so for a guest choose a smaller role.

### Two yeses

_From version 1.20.0._

Some things can't be taken back with a click. In **System > Two yeses** you choose which ones are done only after **a second person** has said yes too, within a day. At first everything is off.

- **Delete a station**, **Delete many tracks** (you choose from how many, and it counts also a few at a time within an hour), **Delete a backup, or keep fewer of them**, **Take the whole server back to a moment**, **Change who is an administrator**.
- As soon as you choose one, the last one is on too: otherwise somebody could make the second person, or take them away. It also covers the email, the password and the two-step verification of an administrator changed by somebody else, and the mail server, where the links for a new password go.
- A station can ask for it on its own, for itself and for its tracks, in **Station > Two yeses**.

Who asks goes on working: the others get a message, and whoever has the same permission, or is an administrator, says yes or no in the same page. With a yes it is done right away, by who asked. Who asked can withdraw it. After a day without an answer it is closed and nothing happens. Everything is written in the [activity log](undo.md#later).

It holds for the API and for Telegram too, and a program with an API key can never say the second yes: it takes a person who signed in. An account that the person who asks made or changed in the last 7 days doesn't count either.

Nobody gets locked out: if there is no second person, one yes is enough, and the log says so. To turn one of these off takes two yeses too, and the second one has to come from somebody who could say yes to the very thing you turn off.

_From version 1.20.1._ Whoever takes the permission away from the only other person who could say yes can't go on alone at once: for 7 days these things are refused, and the answer says why. This doesn't apply if the other person left by themselves, or if a second yes agreed to it. A request that was already answered can't be opened again.

If the second person can't answer any more, or you can't wait those 7 days, whoever has the terminal of the server runs `./openregia.sh one-yes`. That also tells you the limits: it protects from a mistake and from a stolen account, not from who has the terminal. Tracks deleted over the file transfer or directly in the storage don't pass from here, and neither does what the [standby server](standby-server.md) does by itself. And who prepares a second account more than 7 days before can answer themselves: look at **Who comes in now, and until when** every now and then.

## Updates

**System > Updates** says whether there is a new version and what changes in it. Once a day OpenRegia reads the public list on GitHub, and tells it nothing about your radio. You can turn this off on the same page.

### With a command

On the server, in the OpenRegia folder:

```bash
./openregia.sh update
```

It saves a backup, downloads the new version and starts it. It checks [who signed it](encryption.md#signed-versions), and if the new version does not start, everything goes back as it was, data included. [Whoever is listening does not notice](#who-is-listening-does-not-notice), and the [live videos](live-video.md#updates-do-not-interrupt-the-lives) stay on air.

[The control panel and the public page](#who-has-a-page-open) wait for the new version by themselves. Then they load again: the public ones when nobody is listening or typing, the control panel when you move to another page or come back to its tab.

### Who is listening does not notice

_For the updates after 1.11.0._ While OpenRegia is replaced, the music goes on. There is nothing to turn on.

1. Just before leaving, OpenRegia prepares the next minutes of each station that somebody is listening to: the rest of the track, and those that follow in the queue, with the same volumes. In those minutes one track follows the other without a crossfade. It takes a few seconds, with the station on air.
2. It leaves them to the **carrier**, the small container next to it that already holds the live videos. The carrier goes on from that exact point, without disconnecting anybody.
3. The new version starts, takes the listeners back between two tracks, and goes on with the queue. What played meanwhile is in the history, and the listening time of each person is not cut.

It lasts from 4 to 12 minutes, much more than an update needs. It is the same when you restart the server's program with `./openregia.sh restart`, and when a new version does not start and OpenRegia goes back to the one before.

Good to know:

- The update **to** 1.11.0 is the last one that stops the sound: the carrier and nginx have to change too.
- The update **to** 1.15.0 is the last one that disturbs: it replaces the carrier, so this once listeners, live videos and calls stop for a few seconds and then connect again. The pages do not answer for about ten seconds. Do it when nobody is live.
- It can happen again only if the carrier itself has to change, which is rare. From 1.15.0 on, the command and the button tell you before they start. If somebody is live, the command also asks whether to go on.
- If a DJ is live at that moment, listeners hear the [waiting music](#the-waiting-music) until the DJ's program connects again, by itself, when the new version is there. From version 1.20.1 a show that begins in those moments [waits instead of being refused](going-live.md#if-the-server-restarts-while-you-go-live). Better to update when nobody is live.
- Listeners stay connected on all the addresses of port 8000, on HTTPS and on the public page. Those on the Shoutcast port and on relays of other stations connect again, as before.
- If the program crashes, nothing could be prepared. Listeners are disconnected for a moment, and their player connects again by itself. From version 1.15.0 it finds somebody at once: the [waiting music](#the-waiting-music) plays until the station is back, on the same connection. The automatic quality (HLS) is not covered: it stops for those seconds.
- What was prepared stays in the memory of the carrier, and goes a few seconds after everybody is back. All the stations together have 160 MB, or a third of the memory that is free if that is less: if it does not fit, fewer minutes are prepared, but never less than one. With the waiting music and the lives the carrier stays under 400 MB; most of the time it takes a few tens.
- It does not help if the whole machine restarts, or the power goes: for that there is the [standby server](standby-server.md).

### Who has a page open

_From version 1.15.0._ Whoever opens a page, presses a button or saves something while OpenRegia is being replaced is not refused: the carrier keeps the request and hands it to the new version. Usually it takes two to six seconds.

- What takes long, such as preparing the database, is done before, while the old version is still on air.
- If it takes longer than eight seconds, whoever opens a page reads "We are updating the radio, back in a moment", in their own language, with a button to listen meanwhile. The page comes back by itself.
- Whoever has the control panel open reads a line a few seconds before, and another one when OpenRegia is back. What they were typing stays there.
- A request that cannot wait any longer gets the answer 503, with "try again in a moment".

### The waiting music

_From version 1.15.0._ It is what people hear when OpenRegia is away and the program cannot go on: after a crash, when a DJ was live, or if an update takes longer than the minutes that were prepared. OpenRegia brings its own, a minute and a half of quiet music that starts again from the beginning, and it is already on.

To choose another one: **Audio > Live shows and delay > Waiting music**. It can be a track, a playlist, the emergency track, or nothing. It lasts four minutes at most, then it starts again. In the same place you can write your own words for the waiting page.

It is prepared in advance and stays in the memory of the carrier, at most 16 MB for each station. It is made again only when you change something.

### With a button

To update from the control panel, run this once on the server:

```bash
./openregia.sh updates on
```

From then on the page has a button that does the same things, and shows them step by step. On Windows the command is `.\openregia.ps1 updates on`.

The button needs a small extra container that is allowed to use Docker, which on a server means being allowed to do everything. For this reason it is off until you ask for it, nobody can reach it from the network, and OpenRegia can only ask it for two things: to install a version that is on GitHub, and to turn two containers on or off, that of the [voice](between-the-songs.md#announcements) and of the [calls](calls.md), and that of [HTTP/3](#whoever-changes-network-goes-on-listening). To remove it: `./openregia.sh updates off`.

### By itself, at night

_From version 1.14.0._ **System > Updates > By itself, at night.** It is off until you turn it on, and it needs the [button](#with-a-button). Choose one of the two:

- **Only the fixes**: from 1.14.0 to 1.14.1, but not to 1.15.0.
- **Fixes and new versions**: to 1.15.0 too. A version 2 is always up to you.

Then choose the hours when it may, for example not before 2 and not after 6. The hours follow the clock of the server. Among them OpenRegia picks the one with the fewest listeners in the last four weeks, all the stations together, and the page tells you which.

What it does:

1. It saves a backup in the `backups` folder, then downloads the new version, checks its signature and starts it.
2. The new version listens to every station that was on air. It waits for the end of the track that people are hearing, so it can take a quarter of an hour.
3. If one is not heard within three minutes, or if the new version does not start, it goes back to the version and the data of before.
4. It tells you how it went on the [Telegram remote control](remote-control.md) and by email, to the administrators, if you use them.

It leaves everything as it is when a DJ is live, when a station is rebroadcasting another stream, or when one of the two is planned within an hour and a half. Then it tries the next hour, or the next night, and the page says what it waited for.

Good to know:

- A version that did not work here is not tried again by itself: OpenRegia waits for the next one. If instead it could not be downloaded, it tries for three nights.
- When the new version does not start, the music set aside goes on while OpenRegia goes back. When it starts but a station is silent, who is listening stays connected and hears nothing for about four minutes: three to be sure, and one to go back. What happened in those few minutes, such as tracks played and messages, is lost with the data of the new version.
- A station that rebroadcasts another stream all day long never leaves a good moment. In that case update with the button.
- It checks that there is sound, not that everything else works as before.

## A server with 1 GB of memory

_From version 1.17.0._ The smallest and cheapest servers have 1 GB of memory. OpenRegia fits in them, if it knows: when you install it on a server with less than 1.5 GB it asks whether to use the settings for small servers. To turn them on or off later:

```bash
./openregia.sh small on
```

What changes:

- **The heavy jobs are done one at a time**: new tracks are [measured](control-panel.md#music) one after the other, and the words of a recording, the cleaning of its sound, the search for duplicates and the trial of the backups wait for their turn.
- **The database keeps to about 30 MB**, and OpenRegia gives memory back sooner.
- **The features that weigh say what they take before you turn them on**: the live video, the automatic quality, the words and the natural voices. The whole list is in **System > Server status > What each feature costs**.

The sound does not change, and nothing is taken away: what you turn on works, if there is room for it.

| | Memory | Processor |
|---|---|---|
| OpenRegia with one station on the air | 240 MB | 8% of a core |
| One more station | 100 MB | 5% |
| One more MP3 address | 12 MB | 1% |
| One more AAC address | 48 MB | 1% |
| The automatic quality (HLS) | 30 MB | 2% |
| A hundred listeners | 10 MB | 6% |
| A live video at 720p | 90 MB | 12% |
| A live video at 1080p | 210 MB | 22% |
| The words of a recording, while it listens | 220 MB | one core, and it gives way to everything else |
| The natural voices, while they read | 1 GB | one or two cores |

The memory was measured with these settings on, the processor on a recent one: an older one works more.

**We tried it** with all of OpenRegia held inside 700 MB of memory and no swap, which is what the system and Docker leave free on a server with 1 GB, and two cores: two stations, 50 listeners, 200 tracks uploaded and measured, a live of ten minutes with a video at 720p, a backup in the middle of it. In twenty minutes nothing was stopped for lack of memory.

**Good to know**

- Add [some swap](hosting.md#little-memory): it helps when something needs more memory for a moment. `./openregia.sh small on` tells you how, if there is none.
- With 1 GB, one live video at 720p is fine and two are too many. The [natural voices](between-the-songs.md) want about 1 GB for themselves: they need a bigger server.
- It suits one or two stations. Each one more takes about 100 MB.

## The database

_From version 1.17.0._ OpenRegia keeps everything except the music in a PostgreSQL database, which until now was left with the settings it comes with. In **System > Server status > Database** there is a switch, **The database looks after itself**. It is on in new installations, and off in those made before: turn it on when you like.

- **It gets its share of the memory of the server**, at each start of OpenRegia, and never more than what it holds can use. What you have set yourself, in its file, on its command line or with `ALTER SYSTEM`, stays as it is: **Show its settings** tells which ones are yours. Two or three of them count from the next start of the database, and the page says so.
- **Every night it is cleaned**, in the hour between midnight and seven with the fewest listeners, and never near a live: the rows that are no longer needed give their place back, and the indexes that weigh more than twice what they should are made again. It all happens while the tables are in use, so nobody has to stop. **Look after it now** does it at once.
- Turned off, it takes back the settings it had written, and only those.

**The statistics of a long period open at once.** Each day that is over is put together once, and the pages add up the days instead of reading every listen: with 11.5 million listens in a year, and 1 GB of memory for the database, the page of the whole year opens in one or two seconds. Before, it took minutes. The numbers are the same, except on the map, which no longer counts the robots: the other pages already left them out. The days are put together by themselves, the first time in the background after the update. This one is always on.

### Moving to the next PostgreSQL

A new PostgreSQL comes out every year, and each one is looked after for five. The one in OpenRegia is version 17, which has corrections until November 2029: there is no hurry. When you want to move to 18:

```bash
./openregia.sh database          # which one you have
./openregia.sh database update   # move to the next one
```

It saves a backup, copies the database into a new one next to the old one, and then compares the two: rows of every table, indexes, constraints and sequences. Only if they are the same does OpenRegia start with the new one. If something goes wrong, or you press Ctrl+C, everything stays as it was. If the server loses power halfway, run `./openregia.sh start`: OpenRegia starts with the database it had, and the next try offers to delete the half copy.

A small database takes about a minute, a large one much longer: it tells you about how long before it starts. Meanwhile the control panel and the public pages do not open. Who is listening [goes on hearing the radio](#who-is-listening-does-not-notice) for the first minutes, as in an update: with a large database choose a quiet hour. The disk needs room for two databases, and if there is not enough it says so before it begins.

**The old one is not deleted.** If you change your mind, `./openregia.sh database back` returns to it, as it was on the day of the move, after saving a backup of today. When you are sure, `./openregia.sh database forget` deletes it and frees the disk.

On Windows the commands are `.\openregia.ps1 small on` and `.\openregia.ps1 database update`. They have not been tried on a real Windows server yet.

## Whoever changes network goes on listening

_From version 1.14.0._ **System > Settings > Whoever changes network goes on listening (HTTP/3).** It is off until you turn it on.

With HTTP/3 a phone that leaves the house, and goes from Wi-Fi to 5G, keeps the connection it had with the radio instead of making a new one. It needs a [domain with HTTPS](../README.md#your-domain-and-https).

1. Open UDP port 443 in the firewall of the server, and in the router if there is one. It is another door than TCP port 443, which is open already: `sudo ufw allow 443/udp`.
2. Turn the switch on. If you update [with the button](#with-a-button) that is all. Otherwise run this once on the server, in the folder of OpenRegia:

```bash
./openregia.sh http3 on
```

The page says whether the port is open, and so does the [check-up](#check-up). Browsers are told about HTTP/3 only while it is: until then, and for whoever has a network that blocks it, everything goes on with HTTP/2. To take it away, turn the switch off and run `./openregia.sh http3 off`.

What we measured, with Chromium:

| | HTTP/2 | HTTP/3 |
|---|---|---|
| The address of the listener changes, and nobody says so: seconds without sound | about 20 | 0 |
| The page opens, on a good line (40 ms there and back) | 0.44 s | 0.40 s |
| The same, 80 ms there and back and 1% of the packets lost | 0.88 s | 0.85 s |
| The same, with 3% lost | 1.1 s | 1.1 to 1.7 s |

Good to know:

- It helps who moves. Where the line loses a lot, the page does not open sooner.
- We changed the address in a trial network, not with a phone in the street. What an iPhone does is not tried.
- Some routers do not let a server at home reach itself from outside. There OpenRegia cannot tell that the port is open, and browsers stay on HTTP/2.
- With another proxy in front, such as Cloudflare, it is that one that talks with the browsers: turn HTTP/3 on there.
- If another program owns the UDP port, often a VPN, only this part does not start. Write another number in `.env`, such as `HTTP3_PORT=444`, and open that one. Keep it below 1024: Chrome ignores the higher ones.
