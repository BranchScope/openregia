# What 2.0 does of what 1.x does

One line for each function: whether it is there, and what proves it. The measure is the newest release of 1.x, and `backend/livetest/`
runs unmodified against this server.

State: **yes** (there, and proved), **written** (there, not proved against the real thing yet), **no**.

## Foundations

| Function | State | Proof |
|---|---|---|
| Levels, rates, Fourier, FLV | yes | `base` unit tests, the ones of 1.x |
| Texts in every language, plurals, times | yes | `base::i18n` |
| Weekly schedule, across midnight and daylight saving | yes | `base::schedule`, the ones of 1.x |
| The tables of 1.10, read and written | yes | `data::schema`: every column of a database made by 1.10 has its field; `data/tests/database.rs` |
| An older database is brought up to date | written | `data/tests/database.rs` on a made-up old one. The real ones from 1.0 on: not tried yet |
| Secrets sealed with the key of 1.x, recovery code, password | written | `vault/tests/vault.rs`. A key made by 1.x: not tried yet |
| Encrypted backups (age, post-quantum) | written | the same |
| Storage: this disk, S3, SFTP, second copy, local copies | yes | `store` unit tests, `store/tests/real.rs` with OpenSSH and SeaweedFS |
| Trial mode: a remote storage is only read | yes | `store::tests::a_trial_never_writes_far_away` |

## Sound engine

| Function | State | Proof |
|---|---|---|
| Crossfade: normal, smart, none; lengths of a single track | yes | `sound/tests/station.rs`, to the sample |
| Cue points, gain, fades, jingles, words over the music, beat mixing | yes | the same |
| Live shows: they interrupt, and the track goes on or not | yes | the same |
| Skip, empty station, tracks that cannot be played | yes | the same |
| Compression, limiter, silence detection | yes | `sound::dynamics`, `sound::silence` |
| Stereo Tool | no | |
| MP3, AAC, Ogg Vorbis, Opus, FLAC | yes | `sound/tests/encoders.rs`: encoded, decoded, compared with the original |
| The sound next to the one of Liquidsoap, same schedule | no | |

## Everything else

| Function | State | Proof |
|---|---|---|
| Station process: addresses, listeners, HLS, past, relays | written | unit tests of `station`; the process has not been tried as a whole |
| Control process: stations, queue, schedule, live, media | no | |
| API and pages | no | |
| Video, clips, find music | no | |
| Bots | no | the Python ones of 1.x |
