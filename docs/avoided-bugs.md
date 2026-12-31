# What the reports of AzuraCast taught us

The starting point is the list of public reports on [github.com/AzuraCast/AzuraCast](https://github.com/AzuraCast/AzuraCast/issues), read in December 2026. Some may already be fixed in the most recent versions. OpenRegia does not patch that code: it is a different program, designed not to fall into the same problems.

## Tested on a running instance

Each one has an automatic test in `backend/livetest` or among the backend tests.

| Report | Problem | In OpenRegia | Test |
|---|---|---|---|
| [8747](https://github.com/AzuraCast/AzuraCast/issues/8747), [8774](https://github.com/AzuraCast/AzuraCast/issues/8774) | The queue on screen and the audio drift apart after skips, "play now" and restarts | There is a single queue, kept by the server; the sound engine is given one track at a time | t2, t5 |
| [7554](https://github.com/AzuraCast/AzuraCast/issues/7554), [7928](https://github.com/AzuraCast/AzuraCast/issues/7928) | Playlists that must interrupt start late or go back to the old track | The break goes to the top of the queue and the track fades: on air about 3 seconds after the set time | t9 |
| [8054](https://github.com/AzuraCast/AzuraCast/issues/8054) | The DJ still looks live after disconnecting | The status is that of the actual connection | t3, t9 |
| [7599](https://github.com/AzuraCast/AzuraCast/issues/7599) | Two back-to-back DJs end up in the same recording | Every connection has its own session and its own file | t3 |
| [6499](https://github.com/AzuraCast/AzuraCast/issues/6499) | Different tracks with non-Latin titles treated as the same one | The identity of a track takes every alphabet into account | t4 |
| [8724](https://github.com/AzuraCast/AzuraCast/issues/8724) | Renaming `Rock` also touches `Rock Classics` | Folders are compared in full | t4 |
| [8716](https://github.com/AzuraCast/AzuraCast/issues/8716) | Files not found when the path contains `%` | Paths with any character | t4 |
| [8586](https://github.com/AzuraCast/AzuraCast/issues/8586) | Saving the details deletes the other tags of the file | Only the edited fields are written, on a copy that replaces the original once the work is done | t4 |
| [8594](https://github.com/AzuraCast/AzuraCast/issues/8594) | The podcast feed declares the wrong size | Size in bytes, compared with the actual download | t7 |
| [8209](https://github.com/AzuraCast/AzuraCast/issues/8209) | Some tracks of a shuffled playlist never play | The deck is shuffled and used up before starting over | scheduler tests |
| [8746](https://github.com/AzuraCast/AzuraCast/issues/8746), [8771](https://github.com/AzuraCast/AzuraCast/issues/8771) | Other tracks slip in between the blocks of a lineup | The lineup enters the queue all together | scheduler tests |
| [8778](https://github.com/AzuraCast/AzuraCast/issues/8778) | Jingles play only once | Tracks are counted again at every choice | scheduler tests |
| [8792](https://github.com/AzuraCast/AzuraCast/issues/8792) | A new station stays silent for minutes | It plays a few seconds after the first upload | t10 |
| [8767](https://github.com/AzuraCast/AzuraCast/issues/8767) | Failed uploads leave orphan files behind | The file enters the storage only after the checks | t4 |
| [8649](https://github.com/AzuraCast/AzuraCast/issues/8649) | It does not start with a different system user | The image runs without root and without privileges | installation |
| [8713](https://github.com/AzuraCast/AzuraCast/issues/8713), [8727](https://github.com/AzuraCast/AzuraCast/issues/8727) | Icecast hangs or crashes | There is no Icecast: the streaming server is part of OpenRegia, and listeners stay connected during restarts | t5, t9 |

## Covered by the design, without a dedicated test

The code takes them into account, but I have not reproduced the exact case of the report: [6565](https://github.com/AzuraCast/AzuraCast/issues/6565) (wrong tracks after a remote stream), [6223](https://github.com/AzuraCast/AzuraCast/issues/6223) and [8721](https://github.com/AzuraCast/AzuraCast/issues/8721) (AutoDJ and live shows), [867](https://github.com/AzuraCast/AzuraCast/issues/867) (empty title when a DJ connects), [8569](https://github.com/AzuraCast/AzuraCast/issues/8569) (forgotten HLS files), [8582](https://github.com/AzuraCast/AzuraCast/issues/8582) (shifted report periods), [8650](https://github.com/AzuraCast/AzuraCast/issues/8650) (damaged covers), [4898](https://github.com/AzuraCast/AzuraCast/issues/4898) (processes left behind after deleting a station), [2525](https://github.com/AzuraCast/AzuraCast/issues/2525) (username of external servers), [6893](https://github.com/AzuraCast/AzuraCast/issues/6893) (passkeys).

## Found and fixed in OpenRegia during the tests

- A scheduled break could stop the whole server; now an error in one station does not touch the others.
- An unreachable S3 storage blocked the pages; now the radio goes on with the tracks it has already downloaded.
- People who managed users without being administrators could give themselves more permissions.
- Files uploaded over SFTP only showed up at the next scan.
