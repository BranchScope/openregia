# Sound quality

What happens to a track between your file and the people who listen, how to keep it as good as it can be, and where to see it while it happens.

## From the file to the listener

1. **The file is opened.** An MP3 becomes plain sound again, the same way a player on your computer does it. If the file has a different sample rate, it is brought to 44.1 kHz.
2. **The volume is evened out.** If **Bring all tracks to the same volume** is on, each track is turned up or down once, by the same amount from start to end. Nothing is squeezed: quiet and loud passages keep their distance.
3. **The tracks are joined**: crossfades, jingles, live shows.
4. **The processing you chose**, if any. With **No processing**, the sound stays as it is. **Light**, **FM radio** and **Speech** change it on purpose.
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
- **Every video**: size, planned and measured bitrate, the heaviest second, connections opened again, skipped pictures.
- **The server**: processor, memory and network.

On a computer it can stay in a window of its own while you do something else.

## Live shows

A DJ on a program such as BUTT or Mixxx sends its own compressed stream: choose 320 kbit/s there too. The studio in the browser sends Opus at 256 kbit/s.

Live video, Telegram and Discord take the sound of the station before any address compresses it, so they compress it only once.

## AAC, for HLS and live video

HLS and the video platforms want AAC. From version 1.7.1 OpenRegia makes it with the encoder that Fraunhofer wrote for Android, in a small program of its own. At the same bitrate the noise it leaves is further below the music: by 2 dB at 320 kbit/s, by 5 dB at 128 kbit/s. It also takes about a seventh of the processor that the usual encoder of FFmpeg takes.
