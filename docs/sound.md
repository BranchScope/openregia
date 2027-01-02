# Sound quality

What happens to a track between your file and the people who listen, how to keep it as good as it can be, and where to see it while it happens.

## From the file to the listener

1. **The file is opened.** An MP3 becomes plain sound again, the same way a player on your computer does it. If the file has a different sample rate, it is brought to 44.1 kHz, or to 48 [if you choose so](#441-or-48-khz).
2. **The volume is evened out.** If **Bring all tracks to the same volume** is on, each track is turned up or down once, by the same amount from start to end. Nothing is squeezed: quiet and loud passages keep their distance.
3. **The tracks are joined**: crossfades, jingles, live shows.
4. **The processing you chose**, if any. With **No processing**, the sound stays as it is. **Light**, **FM radio**, **Speech** and **Set by ear** change it on purpose. An address can have a [sound of its own](#a-different-sound-for-each-address).
5. **Each address compresses it once**, in its own format and bitrate.

Up to step 4 nothing is lost. We compared what leaves the station with the original file: the difference is 70 dB below the music, which is the rounding of 16-bit sound.

### Why the last step can't be skipped

The station is one continuous stream. To fade one track into the next, add a jingle or let a DJ in, the sound has to be mixed, and a mix has to be compressed again. An MP3 at 320 kbit/s that goes out at 320 kbit/s is therefore compressed twice, and the second time weighs very little: in our test the distance from the original goes from 22.5 to 21.7 dB, where a single pass at 192 kbit/s already takes it far lower.

To lose nothing at all, add a **FLAC** address in **Audio > Quality**. It takes about 1 Mbit/s for each listener.

### If it still sounds different

- **It sounds quieter than the file.** That is the volume being evened out: modern records are often around -8 LUFS, and the usual target of a web radio is -16. Compared at the same volume, they are the same. You can raise the target up to -14, or turn it off, in **Audio > Sound**.
- **It depends on the track.** The station can't give back what a file at 128 kbit/s has already lost. The window below shows what is on air.
- **The listener chose the automatic quality**, which goes down when the connection is slow.

## What is going out right now

Administrators find a button with a sound wave at the top of every page of the station. It opens **Live transmission data**:

- **The track on air**: format, bitrate, sample rate, loudness and highest peak of the file, and by how much its volume is changed.
- **The station**: levels and loudness of the sound as it goes out, and whether something changes it on the way.
- **Every address**: the bitrate really measured, the listeners, the bandwidth they use.
- **Every video**: size, planned and measured bitrate, the heaviest second, connections opened again, skipped pictures. From version 1.20.1, for the Telegram calls, also the sound that really goes into each one.
- **The server**: processor, memory and network.

On a computer it can stay in a window of its own while you do something else.

## Live shows

A DJ on a program such as BUTT or Mixxx sends its own compressed stream: choose 320 kbit/s there too. The studio in the browser sends Opus at 256 kbit/s.

Live video, Telegram and Discord take the sound of the station before any address compresses it. Live video and Telegram compress it only once (a call with a [lighter sound](calls.md#the-sound-of-a-telegram-call) once more), and Discord once more, to the quality of each channel.

## The sound of the station, set by ear

In **Audio > By ear** you move the sound of your station while you listen to it. Nobody else hears what you try: it goes on air when you save.

1. Press **Listen**. Your own tracks play in the browser, away from the air. **Another track** moves on to the next.
2. Choose **Where to start**: **Clear voice**, **Warm**, **Like FM** or **Soft**. **From zero** changes nothing yet.
3. Go from **Before** to **After** as often as you like. Before is how the station sounds today, at the same moment of the same track.
4. If you want to do more, open **Equalizer**, **Compressor** and **Volume** and move the sliders. What you move is heard after about a third of a second.
5. Save. The first time the station has to restart, and who is listening hears a few seconds of silence. After that, when you move this sound again and save, it changes on air at once and nobody is interrupted.

A louder sound always seems better, even when it is not. For this reason **Compare them at the same volume** is on: the louder of the two is brought down while you compare, and the page tells you how many dB there are between them.

What you hear is made by the same program, with the same steps, as the sound on air. In our test the two differed by 0.2 dB at most on low, middle and high tones.

Good to know:

- The sound you try travels to your browser without compression: about 3 Mbit/s. On a slow connection the page tells you and stops.
- Three people on a server can try a sound at the same time, each for half an hour. It works at low priority, and ends when you leave the page.
- It replaces the choice made in **Audio > Sound**: a station has one or the other.

## How it sounds to them

_From version 1.20.0._

You make the radio with good headphones. Most people hear it from a phone on a table, in a car, or from the ceiling of a shop. At the bottom of **Audio > By ear**, **How it sounds to them** lets you hear it as they do.

1. Choose **What is on air now** or **A track** of your library, and press **Listen**.
2. Press one of the eight ways: **As it is**, **The speaker of a phone**, **A laptop**, **A kitchen radio**, **A car on the highway**, **Cheap earbuds**, **The ceiling of a shop**, **In mono**. The sound changes at once, without starting again.
3. After 8 seconds, **What is lost** says it in words. The longer you listen, the more it knows.

What it tells you:

- **In mono**: by how many dB the voice and the bass go down when the two sides become one. It happens with a cable whose wires are swapped, or with an effect that makes a voice wide. Phones, kitchen radios and shops are in mono, so those people lose it for real.
- **On a phone**: how much of what you hear is bass, which a phone does not have. A jingle made only of bass does not exist there.
- **In a car**: for how much of the time the road covers the sound, because the quiet parts are too far below the loud ones.
- **In cheap earbuds**: whether the sound is already sharp between 2 and 5 kHz, where they add more.

Good to know:

- Only you hear it, and nothing changes on air. It works in your browser: the server does nothing more than send you the sound, and nothing is downloaded.
- Listen with headphones or good speakers. From the speaker of a phone, everything sounds like a phone.
- They are typical devices, drawn with filters, and not a model that you can buy. They show what goes away, and not exactly how each one sounds.
- A track is heard as it is in the library, without the sound of the station. To judge both together, choose **What is on air now**.
- The numbers are measured on what you listened to, and only on that: a talk show and a song give different answers.

## 44.1 or 48 kHz

The sample rate says how many times a second the sound is measured. CDs and most MP3s use 44.1 kHz, video and most recordings made on a computer or a phone use 48. OpenRegia works at 44.1. In **Audio > Sound**, under **Sample rate**, you can bring the whole chain to 48: mixing, live shows, every address, HLS, Opus, video, calls and recordings. It counts from the next start of the station.

What changes, measured with a tone that climbs from 20 Hz to the top, on the FLAC address and on Opus at 192 kbit/s:

| | At 44.1 kHz | At 48 kHz |
|---|---|---|
| File at 44.1, in FLAC | the same up to 21 kHz | 0.5 dB less at 20 kHz, 2 dB at 21 |
| File at 48, in FLAC | 1.2 dB less at 20 kHz, 4 dB at 21 | the same up to 23 kHz |
| File at 48, in Opus | 22 dB less at 20 kHz | 0.8 dB less at 20 kHz |
| Noise and false tones, for music up to 20 kHz | 88 dB below or better | 90 dB below or better |

So:

- Choose 48 if your music is at 48 or 96 kHz, or if most people listen in Opus or watch the video: there is one conversion less.
- Leave 44.1 if your music comes from CDs and MP3s. At 48 each of those tracks is converted once, and nobody gains anything.
- Few adults hear anything above 17 kHz. Do not expect a difference like the one between two bitrates.

What it costs: nothing we could measure in processor use, with MP3, AAC, Opus and HLS always encoded, with and without processing. A FLAC address takes up to 9% more traffic; the others keep the bitrate you chose.

When you change it, the station restarts: whoever is listening hears a few seconds of silence, and some players outside your page need play pressed again. A hardware radio that only knows 44.1 kHz may not play the MP3 and AAC addresses at 48: try yours before you leave it on.

## A different sound for each address

An address does not have to sound like the station: compact for who is in the car, soft for the night, untouched in FLAC. In **Audio > By ear** choose the address under **Which sound**, then one of three:

- **As the station**: what it does until you change it.
- **Untouched**: nothing changes the music. Tracks are still brought to the same volume, if you have that on.
- **Its own sound**: the one you set on that page, as you would for the whole station.

You can also get there from **Audio > Quality**, in the menu of an address, with **Change how it sounds**. The automatic quality (HLS) can have its own too. Going from one of the three to another takes effect when the station restarts. Moving the sliders of a sound that is already on air does not need it.

What it costs and what it does not do:

- Each extra sound took about 5% of a core of a desktop processor in our test. A smaller server needs more. **Untouched** costs almost nothing.
- With **Only while somebody listens** on, the sound of an MP3, AAC or HLS address is made only while somebody is listening to it. The first person who arrives hears the sound of the station for about three seconds, then the one of the address, without a jump in the music.
- Opus, Ogg Vorbis and FLAC addresses are always encoded, so their sound is always made.
- When you update OpenRegia, each address goes on with its own sound. Before it stops, the program prepares some minutes of every sound that somebody is listening to, so the update takes a little longer. If the server is too slow for all of them or has little memory left, some addresses go over to the sound of the station little by little, and take their own back when the update is over.
- The live video, the calls, the recordings and the addresses that rebroadcast another stream do not have a sound of their own.
- Liquidsoap code of yours placed just before the output works on the sound of the station, not on those of the addresses.

## Encoded only while somebody listens

From version 1.8.0 a quality can rest when nobody is listening to it. The switch is in **Audio > Quality**, under **When the sound is encoded**. It is off until you turn it on, and it takes effect when the station restarts.

- MP3, AAC and the automatic quality (HLS) rest after two minutes without listeners. The first person who arrives wakes them up. Opus, Ogg Vorbis and FLAC are always encoded.
- **Nobody hears the difference.** OpenRegia always keeps the last seconds of the station as it mixes them, before any compression. Whoever arrives gets those seconds encoded at once, then the live sound. The first piece of an MP3 arrives after about 50 ms, and an AAC one after about 5 ms. The distance from the live moment stays the same.
- If an encoder stops by itself it starts again from the exact point it had reached, so there is no hole.
- The live video, the calls and the recordings do not depend on this: they take the sound before it is compressed.

How much it saves depends on how many qualities you have. On a desktop processor each MP3 takes between 0.4% and 0.9% of a core, and each AAC between 0.2% and 0.4%. With one station it is little. With twenty stations of four qualities each, mostly with nobody listening, it is about half a core.

## A station that sleeps

From version 1.14.0 a whole station can turn itself off while nobody listens, and start again with the first who arrives. It is for servers with many stations and few listeners. The switch is **The whole station sleeps**, in **Audio > Quality and addresses**, under **When nobody listens**. It is off until you turn it on. You choose after how many minutes without listeners it falls asleep: 10 to begin with.

- **The schedule goes on.** While the station sleeps OpenRegia keeps the time of each track, so the title, the page, the queue and the history are those of a station that is on. Whoever arrives hears the track that would be on air, at the point it would have got to.
- **Whoever arrives waits, and gets no error.** It wakes up for a player, the page, the automatic quality, a call on Telegram or Discord, an external relay. MP3, AAC and the automatic quality start in less than a second, because OpenRegia plays the first seconds by itself while the station gets ready. Opus, Ogg Vorbis and FLAC wait for the station, a few seconds.
- **What keeps it awake.** It never falls asleep during a live show, a live video, a call or a show of another radio, while an external server gets its sound, while a standby server copies it, while it records everything that goes on air, and on the days when a sponsor still has plays to get. The same panel tells you what is keeping it awake now.

Measured on a desktop processor, ten stations of one MP3 and the automatic quality: awake with nobody listening they take about 750 MB of memory and 13% of a core, asleep about 1% of a core and no memory to speak of. The first listener of each heard it after 0.1 to 0.7 seconds.

**What to know.**

- The first seconds after it wakes up do not have the sound processing of the station: the volume is right, the color comes with the rest.
- Nobody can go back to before it woke up, because nothing was recorded.
- The tracks played while it slept stay in the history with zero listeners, and count in the reports of what was played.
- A program that keeps checking the address by listening to it counts as a listener, and keeps the station awake.

## How soon it starts, and how far behind it is

**From the tap to the first sound.** Whoever connects receives the last seconds of the station at once, as a reserve for the small hiccups of the line, and then the live sound. You choose how many under **Audio > Live shows and delay > Reserve for listeners**: 2 to begin with. From version 1.10.0 nobody gets less than 40 KB, because many browsers wait for that much before they make a sound, and Apple devices get at least five seconds, because Safari wants them.

Before 1.10.0 up to half of the starts of an MP3 in Chrome took more than four seconds. The first piece could begin in the middle of a frame, and then the browser waited for 256 KB before it trusted the stream. Now it always begins with a whole frame:

| From the request to the first sound, MP3 at 320 kbit/s, 24 starts | Before | From 1.10.0 |
|---|---|---|
| Half of the starts within | 4347 ms | 28 ms |
| The slowest | 4705 ms | 69 ms |
| Half of the starts within, on a simulated 4G line | not measured | 250 ms |

**About three seconds behind.** The automatic quality (HLS) is usually heard 12 to 16 seconds after the live moment, because it travels in pieces of several seconds. From version 1.10.0, with **Audio > Live shows and delay > About three seconds behind**, it travels in pieces of three quarters of a second, and quizzes, votes and comments arrive in time.

- The public page uses it by itself when the listener chooses the automatic quality. Programs that don't know the short pieces, such as VLC, play the same address as before, with the usual delay.
- Each listener makes two small requests every 0.74 seconds, so it asks a little more of the server, and more of weak networks. Whoever has a bad line falls back a little by themselves.
- iPhones and iPads need HTTPS with HTTP/2, which OpenRegia turns on with [your domain](../README.md#your-domain-and-https). Without it they stay at the usual delay. This part follows Apple's rules, but it hasn't been tried on a real iPhone yet.
- MP3 and the other direct addresses are behind by their reserve, usually 2 to 5 seconds, and don't need any of this.

It is off to begin with, and only shows when the automatic quality is on.

### Listening in a tunnel

From version 1.17.0 the page can keep a minute of the station aside. Turn on **Audio > Live shows and delay > On phones, keep a minute aside**, which shows when the automatic quality is on. It is off to begin with, and it counts at once, without starting the station again.

Who opens the public page from a phone or a tablet then hears the station one minute after the live moment, and the page already has that minute. In a tunnel the music goes on, and the page says for how long. On the way out it takes what it missed, and the minute is whole again. Titles and covers follow what is heard. On a computer nothing changes, but anybody can choose **Automatic, with a minute aside for tunnels** among the qualities, or another quality on the phone: the page remembers it.

We cut the line by losing every packet, and measured how long the page stayed silent:

| The line is down for | MP3 | Automatic quality | With a minute aside |
|---|---|---|---|
| 30 s, Chromium | 30 s, and 14 s of music lost | 24 s, and 20 s lost | not needed: see 50 s |
| 50 s, Chromium and WebKit | – | – | 0 s, nothing lost |
| 85 s, Chromium | – | – | 33 s, nothing lost |
| 85 s, WebKit | – | – | 26 s, nothing lost |

- **After a tunnel longer than a minute** the music stops, and then goes on from the note where it was. Whoever is more than a minute behind plays 2% faster until it is right again, as an old radio did with its turntables: half a minute is made up in about 25 minutes.
- **What arrives late.** Quizzes, votes for the next track, match scores and phone calls are live, so these listeners are a minute late for them.
- **Right after the station starts**, or after this is turned on, there is no minute to give yet: it fills up in a minute.
- **iPhones and iPads** play HLS with the player of Apple. It starts a minute behind, and decides by itself how much to keep. We have not tried it on a real one.
- Other programs and apps play as before. Those that know HLS can have the minute too, with `?aside=1` at the end of the address of the automatic quality.
- The server keeps about 20 MB more in memory for each station, and the same traffic.

## AAC, for HLS and live video

HLS and the video platforms want AAC. From version 1.7.1 OpenRegia makes it with the encoder that Fraunhofer wrote for Android, in a small program of its own. At the same bitrate the noise it leaves is further below the music: by 2 dB at 320 kbit/s, by 5 dB at 128 kbit/s. It also takes about a seventh of the processor that the usual encoder of FFmpeg takes.
