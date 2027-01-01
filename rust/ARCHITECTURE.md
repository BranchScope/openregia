# OpenRegia 2.0: how it is made

OpenRegia 2.0 is the same program as 1.x, written again in Rust, with a sound engine of its own in place of Liquidsoap.
From outside nothing changes: same addresses, same ports, same files, same database, same pages. This page says how the
inside is made and why. What is ported and what is not is in [PARITY.md](PARITY.md).

## Rules that shape everything

1. **The sound comes first.** Nothing that can wait, fail or freeze (database, network, disk, pages) may stand between the
   engine and the listeners.
2. **One process per station.** A station that breaks takes nobody with it, and has limits of its own.
3. **The control process can go away.** It holds the pages, the database and the decisions. When it restarts, the
   stations go on playing and the listeners stay connected.
4. **What is off costs nothing.** No thread, no timer, no encoder for a function nobody uses.
5. **The engine does not know what time it is.** It turns events and files into samples, and somebody else gives it the
   pace. So a day is simulated in seconds, and every test is exact to the sample.
6. **The same database as 1.x.** 2.0 adds columns and tables, never removes or changes the meaning of what 1.x reads.
   This is what makes going back possible.

## Processes

```
                 openregia serve                     tiny: holds the ports, never touches the rest
                 (supervisor)
                       |
     control process --+------- station process, one for each station that is turned on
     pages, API,       |        sound engine, encoders, listeners, HLS, relays
     database, DJs,    |
     schedule, SFTP    +------- video process, one for each station with a live video or a public picture
                                scene, ffmpeg, platforms (through the carrier)
```

All of them are the same executable, `openregia`, started with a different first word (`control`, `station`, `video`). They
share the pages of its code in memory.

- **Supervisor.** Opens the listening sockets (web, streaming, Shoutcast, SFTP) and gives them to the control process as open files.
  If the control process ends, it starts another one with the same sockets: a connection that arrives in between waits in
  the queue of the kernel, it is not refused. It also buries the processes that nobody waits for anymore. It has no database, no TLS, no
  HTTP: there is very little in it that can break.
- **Control.** Everything that decides. It starts a process for each station that is turned on, and talks to it over a Unix socket in
  the folder of the station. When it starts again it finds the sockets of the stations that are already playing, and each of them
  says at once everything that is going on. "Start" and "Stop" in the pages put on air and take off air a process that is there anyway.
- **Station.** Mixes, encodes, and serves the listeners itself. It asks the control process for the next track a whole track ahead. If
  nobody answers for ten seconds it plays the emergency list, as 1.x does.
- **Video.** The scene is drawn in Rust and encoded by ffmpeg, as in 1.x. It takes the sound from the station process.

### How a listener reaches the station

The control process accepts the connection, reads the request, decides (blocks, limits, countries, which address), and then **gives the
open connection itself** to the station process (`SCM_RIGHTS`). From there on the control process is not involved: no copy, no
second hop, and its restart does not touch who listens. When a connection cannot be given away (HTTPS handled here, or a
second request on the same connection), one end of a socket pair is given instead and the control process carries the bytes. To the
station both are a file to write to.

### The listeners

One thread for all the listeners of a station, with `epoll`. Each address keeps the last seconds of sound in a ring of
shared pieces; a listener is a **position in that ring**, not a queue: about 200 bytes. Every quarter of a second the same bytes
are written to everybody. Whoever cannot keep up is woken by the kernel when there is room, and leaves only when the ring
has gone past their position. No memory grows with slow listeners.

### Limits of a station

Inside the container there are no control groups to create (the container has no privileges, and it stays so). What is used
instead, and works without privileges: a memory limit (`RLIMIT_DATA`), a limit on open files, the priority of the threads
(sound first, encoders after, everything else last), a fixed number of threads, a limit on the bandwidth in the writer of the
listeners. A panic ends the process of that station alone, and the control process starts it again.

## Crates

| Crate | What is in it | From (Go) |
|---|---|---|
| `base` | levels, rates, Fourier, schedule, texts (i18n), FLV, time, JSON as Go writes it | `level` `rate` `fourier` `schedule` `i18n` `flv` |
| `sound` | the engine: decks, crossfades, live, processing, decoders, encoders, simulation | `liq`, Liquidsoap, `sound/aac.c`, part of `audio` |
| `measure` | length, loudness, cue points, tempo, key, waveforms, tags | `audio` |
| `wire` | the messages between control, stations and video, with open files attached | new |
| `station` | the station process: engine at the right pace, ring, listeners, HLS, past, relays | `stream` |
| `data`, `record` | tables, migrations, pool; the macro that writes the dull part | `model` |
| `vault` | the key, the seal of the secrets, encrypted backups | `vault` |
| `store` | local disk, SFTP, S3, cache, limits of the trial mode | `storage` |
| `carry` | carrier protocol, client and server | `carry`, `cmd/carrier` |
| `video` | scene, text, cameras, encoder, sender | `video` |
| `find` | find music | `find` |
| `radio` | the logic of the stations and of the installation | `core` |
| `api` | HTTP: control panel, public pages, API, files | `api` |
| `openregia` | the executable: supervisor, commands | `cmd/openregia` |
| `bots` | calls on Telegram and Discord, remote control, voices (last) | `bots/` (Python) |

`frontend/`, `locales/`, `nginx/`, `updater/` are shared with 1.x and are not copied.

## Data flow of a track

```
control: schedule -> queue (database) -> "next": file, start, end, gain, fades, mix
station: decoder thread -> decoded ahead (ten seconds) -> mixer (blocks of 1,024 samples) -> processing -> master
master:  -> ring of samples (16 bit) -> encoder of an address (only while somebody listens) -> ring -> listeners
                                     -> HLS segments (the same)
                                     -> video, calls, recordings (raw samples, on a socket)
station: "on air: item 123, at this sample" -> control: history, now playing, webhooks
```

The mixer runs on one thread per station. It never waits: decoders and encoders have threads of their own, and what
goes between them is a ring without locks. If a decoder is late the mixer goes on with what it has (silence in the worst case, counted
and reported), never the other way around.

## The sound engine

44,100 Hz, stereo, 32-bit floats inside, blocks of 1,024 samples cut where an event falls, so every change is exact to the sample.

| In 1.x (Liquidsoap) | In 2.0 |
|---|---|
| `request.dynamic` + `cross` | two decks. The end of a track is known in advance because it is decoded ahead: the overlap starts exactly `D` seconds before |
| `fade.in/out`, `sin`, `exp` | the same curves, computed per sample |
| crossfade "smart" | the same rule on the loudness of the two tails, measured on the samples that overlap |
| beat mixing, words over the beginning of a track | the same data from the control process (`mix`, `mix_after`, `talk`) |
| `input.harbor` | the connection of the DJ is given to the station process, decoded there |
| `fallback` with transitions | a list of sources by priority: live, hold, shared, relayed, tracks, emergency, courtesy, silence |
| `normalize`, `compress`, `limit` | written again with the same parameters, compared by ear and by numbers with Liquidsoap |
| Stereo Tool | the same library, loaded at run time |
| `blank.detect` | the same thresholds |
| `output.icecast` to ourselves | no longer there: the sound is already in the process |
| `output.icecast`, `output.shoutcast` to others | a client of ours |
| `output.file.hls` | segments made in memory |
| "a restart is needed" | gone: a new configuration is applied to the station while it plays |
| a station's own Liquidsoap code | **not run.** The text stays in the database and in the page, the station goes on air without it and says so. Whoever goes back to 1.x finds it as it was |

## Libraries

All checked on crates.io on December 31, 2026: maintained in the last year unless noted, licenses that fit AGPL-3.0.

| Today | In Rust | Why |
|---|---|---|
| Go runtime, `net/http` | `tokio`, `hyper`, `axum` | the most used, the fastest among the complete ones |
| `crypto/tls`, `autocert` | `rustls` (`aws-lc-rs`), `instant-acme` | no OpenSSL in the image |
| `gorm`, `pgx` | `tokio-postgres`, `deadpool-postgres`, and a small layer of ours | SQL written by hand, prepared, no reflection. `sqlx` wants a database while compiling, or gives up its main advantage |
| Liquidsoap | `sound` | the reason of 2.0 |
| ffmpeg to decode music | `symphonia` (MPL-2.0): MP3, AAC, FLAC, Vorbis, ALAC, WAV, AIFF, CAF, MKV | pure Rust, seeks to the sample. Opus goes through `opus`; AAC with SBR and anything else through ffmpeg |
| `libmp3lame` | `mp3lame-sys` (LGPL) | nothing in pure Rust gets close to its quality |
| `fdk-aac` | the same program apart (`sound/aac.c`) | its license does not go together with the AGPL in one program, so samples go in through a pipe and frames come out, as in 1.x |
| `libopus`, `libvorbis`, `libFLAC` | `opus`, `vorbis_rs`, `flacenc` | the first two are the reference encoders, the third is pure Rust |
| `libsamplerate` | code of ours (`sound::resample`) | windowed sine, and its ratio can change while it runs: this is how a live line stays in step |
| ffmpeg `ebur128`, `silencedetect` | `ebur128`, code of ours | no process for each file |
| ffmpeg for video | ffmpeg | `libx264` has no equal in Rust, and the hardware encoders go through it |
| `x/image`, `opentype` | `ab_glyph`, `image`, `fast_image_resize` | the scene stays the same, drawn by the same rules |
| `pkg/sftp`, `x/crypto/ssh` | `russh`, `russh-sftp` | client and server in the same library |
| `minio-go` | `rusty-s3` with `reqwest` | only signs the requests: ten calls are all we need |
| `filippo.io/age` | `age` | the same format, backups open on both sides |
| `chacha20poly1305`, `argon2`, `hkdf` | RustCrypto crates of the same name | same formats as 1.x |
| `go-webauthn` | code of ours over `aws-lc-rs` and `ciborium` | the known library needs OpenSSL; what we check is one signature and a few fields |
| `pquerna/otp` | `totp-rs` | |
| `maxminddb-golang` | `maxminddb` | |
| `mileusna/useragent` | code of ours | the names in the statistics must stay the same |
| `coder/websocket` | `tokio-tungstenite`, through `axum` | |
| `gopsutil` | `/proc` read directly | five files; `sysinfo` does much more than that |
| `klauspost/compress` | `zstd`, `flate2` with `zlib-rs` | |
| `x/text` | `unicode-normalization`, `encoding_rs` | |
| `time`, `tzdata` | `jiff` | it reads the time zones of the system, as Go does |
| WebRTC, SRT, RTMP (1.10) | `str0m`, code of ours for RTMP, `srt-tokio` | without a runtime of their own; decided when 1.10 is ported |
| Telethon, PyTgCalls, discord.py (bots) | `grammers-client` and `str0m` for the calls; `songbird` and a small client for Discord | the sound leaves as the station makes it, nothing is encoded again; to be tried with real accounts |

## Going from 1.x and back

- 2.0 looks at the version written in the database. The first time it finds a 1.x, before touching anything it writes a
  backup next to the usual ones, and says its name in the log.
- The tables are brought up to date as 1.x does: what is missing is added. The columns 2.0 adds have a default, so 1.x can still write its rows.
- Going back is `OPENREGIA_VERSION=1.10 ./openregia.sh update`: 1.x finds its tables, its keys and its files. The live test of the
  migration does this both ways.

## How it is tested

- Unit tests next to the code, with the ones of the Go code that carry knowledge.
- The engine: offline, on made-up sounds, compared to the sample.
- `backend/livetest/t*.py`, unmodified, against the Rust server: `rust/livetest/`.
- The same schedule on both engines, and the two recordings compared.
- Measurements next to 1.x, on the same computer: `PERFORMANCE.md`, only with numbers that were measured.
