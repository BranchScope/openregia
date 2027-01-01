# What 2.0 asks of a computer, next to 1.x

Only numbers that were measured, with how. **The first table is provisional**: the computer was doing other work meanwhile, so it has to be
measured again on a computer that does nothing else before any of it is quoted elsewhere.

## The whole installation

`AZURA=1 IMAGE=omega-image rust/livetest/bench.sh 1.13.0` on January 1, 2027: a PC with 16 threads, Docker with 15 GB. One station, one
address (MP3, 192 kbit/s), 8 tracks, a normal crossfade, no HLS. Each program with all that it installs: nginx, database, carrier. Two minutes
for each number, one run. 100% is one core.

| | 1.13.0 | 2.0 | AzuraCast (stable of December 30, 2026) |
|---|---|---|---|
| Nobody listening | 3.4%, 232 MB | 2.0%, 174 MB | 7.7%, 866 MB |
| 500 listeners | 13.3%, 290 MB | 12.3%, 209 MB | 22.6%, 899 MB |
| 2,000 listeners | 41.4%, 427 MB | 42.5%, 340 MB | 61.4%, 982 MB |
| Work of the other containers meanwhile, mean: nobody, 500, 2,000 | 56%, 17%, 50% | 38%, 51%, 112% | 221%, 200%, 158% |

Nobody was cut off, and everybody received 189 to 195 kbit/s, with all three.

What it says, and what it does not:

- 2.0 takes less memory than 1.13.0 in all three rows, by 58 to 87 MB.
- **With 2,000 listeners 2.0 is not lighter on the processor than 1.13.0.** OpenRegia itself takes less (18.7% against 23.2%), nginx takes more
  (23.5% against 18.0%), and the sum is the same within what one run can tell. Why nginx takes more has not been found out. Sending the sound in
  longer pieces is a guess that was not proved, and it was not kept.
- AzuraCast had more noise around it than the other two in every row, from 1.4 to 12 times as much. Its column is here for completeness, not
  for a comparison.
- The time from the start to the first track was measured too and thrown away: what it measured was how long Docker takes to say that a name does
  not exist. The script no longer does that, but it has not been run again.

## The process of a station alone

Release build, one MP3 address at 128 kbit/s, on the same PC.

| Listeners | Processor | Memory |
|---|---|---|
| 0 | 0.90% | 10.3 MB |
| 500 | 1.90% | 10.8 MB |
| 2,000 | 3.90% | 11.7 MB |

## Pictures of the videos

One frame, 2.0 next to the same work in Go.

| | 2.0 | Go |
|---|---|---|
| 1280×720 | 21.8 µs | 31.4 µs |
| 1920×1080 | 36.1 µs | 66.4 µs |
| Words of the song, 1280×720 | 134.6 µs | 182.8 µs |
| Words of the song, 1920×1080 | 286.7 µs | 444.2 µs |

## An update from 1.13.0 while people listen

`rust/livetest/onto.sh 1.13.0 plain`, with a debug build and the PC in use: nobody was disconnected and no track was lost. OpenRegia was away for
5.6 s. The listener who came closest to silence still had 1.0 s of sound aside.

## Still to be measured

The first table and the time to the first track on a computer that does nothing else; what the TV on air and "sound by ear" cost; how fast the
words of the recordings are searched; how much there is to download.
