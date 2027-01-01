# What 2.0 does of what 1.x does

One line for each function: whether it is there, and what proves it. The measure is the newest release of 1.x, 1.13.4.

State: **yes** (there, and proved), **written** (there, not proved against the real thing yet), **no**.

Proofs called t1 to t130 are the live tests of 1.x in [`backend/livetest`](../backend/livetest): `rust/livetest/run.sh` runs them, unmodified,
against this server. The others are the tests of the crate they name (`rust/test.sh`), or `rust/livetest/migrate` for the move from 1.x.

## Foundations

| Function | State | Proof |
|---|---|---|
| The addresses of the API, their permissions and descriptions | yes | `livetest/same/run.sh`: 1,097 questions to 1.13.0 and to this server, on copies of the same radio. The same addresses, answers, refusals and headers |
| Levels, rates, Fourier, FLV | yes | `base` |
| Texts in every language, plurals, times | yes | `base::i18n`, t15, `scripts/locales.mjs` reads the Rust code too |
| Weekly schedule, across midnight and daylight saving | yes | `base::schedule` |
| The tables of 1.10, read and written | yes | `data::schema`, `data/tests/database.rs` |
| A database of any version is brought up to date | yes | `livetest/migrate/run.sh`, from 1.0.0 on |
| A backup before the first start on a radio of 1.x | yes | the same |
| Back to the version of before | yes | the same: directly from 1.8 on, with that backup before |
| The update with `openregia.sh` and with the button | yes | `livetest/migrate/script.sh` |
| Secrets sealed with the key of 1.x, recovery code, password | yes | `vault`, t49, `livetest/migrate/run.sh` |
| Encrypted backups (age, post-quantum) | yes | `vault`, t49 |
| Storage: this disk, S3, SFTP, second copy, local copies | yes | `store`, `store/tests/real.rs` with OpenSSH and SeaweedFS, t7, t8, t9, t17 |
| Trial mode: nothing leaves, a remote storage is only read | yes | `store::tests::a_trial_never_writes_far_away`, `radio` |
| The log, on a disk that stops | yes | `openregia::log`, `livetest/stall.sh` |

## Sound engine

| Function | State | Proof |
|---|---|---|
| Crossfade: normal, smart, none; lengths of a single track | yes | `sound/tests/station.rs`, to the sample |
| Cue points, gain, fades, jingles, words over the music, beat mixing | yes | the same, t39, t47 |
| Live shows: they interrupt, and the track goes on or not | yes | the same, t9, t44 |
| Skip, empty station, tracks that cannot be played | yes | the same |
| Compression, limiter, silence detection | yes | `sound::dynamics`, `sound::silence`, t23 |
| Loudness measured and evened out | yes | `sound::level`, t23 |
| Stereo Tool | written | needs a license to be tried |
| MP3, AAC, Ogg Vorbis, Opus, FLAC | yes | `sound/tests/encoders.rs`: encoded, decoded, compared with the original |
| Liquidsoap code of the radio | no | it does not run: the text stays, and the station says so |
| The sound next to the one of Liquidsoap, same schedule | yes | `livetest/compare/run.sh`: same volume, same crossfade. "Soft" and "radio" come out evener, because 1.x applied the volume of a track twice, and "voice" can be heard: in 1.x it left the station silent |

## On air

| Function | State | Proof |
|---|---|---|
| A station of its own process, which goes on when the control process stops, dies or hangs | yes | `livetest/own.sh` |
| Listening: ICY, Icecast and Shoutcast addresses, the first second, one person on two connections | yes | `station`, t7, t9, t68 |
| HLS, AAC only while somebody listens, automatic quality, pieces in bits | yes | t50, t63 |
| Going back while listening | yes | t54 |
| How soon a command is heard | yes | t14 |
| Queue, AutoDJ, reasons for each choice, rules on repetition | yes | t1, t2, t3, t24, `radio::plan` |
| Playlists: weights, times, once per hour, interrupting, from a folder, with rules | yes | t3, t9, t47 |
| Clock of the radio, dress rehearsal, rundown and prompter | yes | t60 |
| Jingle buttons, shifts, alarms, automations, next song voted | yes | t47 |
| Sponsors, announcements, automatic host, news, natural voices | yes | t25, t48, t69 |
| Links recorded between one track and the next | yes | t39 |
| Relays towards other servers, music from another radio | yes | t7 |
| Requests, votes, messages, dedications, listening on demand | yes | t12, t55 |
| Weekly chart, quizzes, goals, gifts, page of each day | yes | t55, t67 |
| Shows: page, alerts on the phone, episodes, shared with another radio | yes | t27, t56 |
| Podcasts and their feeds | yes | t7, t27 |

## Live

| Function | State | Proof |
|---|---|---|
| DJs with their programs (Icecast, Shoutcast) and from the browser | yes | t4, t9 |
| A line that drops, two hosts, the place kept | yes | t62, t65 |
| Guests, their voices one by one, the messages | yes | t29 |
| The phone number of the station | yes | t66 |
| Recordings; they wait when the storage does not answer; a recording edited after | yes | t71, t42 |
| A slow disk does not stop the sound | yes | `livetest/stall.sh`: the disk does not answer for 8 seconds in the middle of a track, where two meet and during a recorded live, and nobody hears it |
| OBS and the like: RTMP, SRT, WHIP | yes | t61 |

## Video

| Function | State | Proof |
|---|---|---|
| Live video on the platforms and on the page | yes | t19, t28, t51, t59 |
| Its arrangement, the lyrics, the comments | yes | t21, t40, t41 |
| Cameras: studio, voice over a track, two hosts, the stage | yes | t43, t44, t45 |
| Films of the tracks, the video of a show | yes | t19, t47 |
| An update does not interrupt the lives | yes | t53 |
| The computer of the radio makes the video | yes | t59, t61, t70 |
| Short videos with the words | yes | t42 |
| Posters | yes | t38 |
| Viewers elsewhere | yes | t26 |

## The house

| Function | State | Proof |
|---|---|---|
| The control panel and the public page, as they were | yes | in a browser against this server: 57 pages, no error in the console, no request refused; the player plays |
| Accounts, roles, keys of the API, two steps, passkeys | yes | t6, t46 |
| Library: upload, details, folders, CSV, duplicates, artists | yes | t2, t10, t24 |
| SFTP of the station | yes | t7 |
| Music from outside, and for other OpenRegia | yes | t58 |
| Statistics, reports, the lists of the collecting societies, credits, advice | yes | t13, t26, t36, t57 |
| Check-up, what the server is doing, Prometheus | yes | t37, t52 |
| Backups, and the continuous one | yes | t11, t49, t64 |
| Standby server | yes | t18 |
| Moving from AzuraCast | yes | t35 |
| Remote control on Telegram | yes | t34 |
| Certificates by themselves (ACME) | yes | `livetest/outside.sh`, with the authority that Let's Encrypt gives out for tests |
| Mail | yes | `livetest/outside.sh`, with a real server, encrypted |
| The database stops, wrong requests, hostile files | yes | t30, t33, t46 |
| Bots: calls of Telegram and Discord, voices | written | t20, with the Python program of 1.x |
| Bots in Rust: voices, simple and natural | yes | t48, t69, `crates/bots` |
| Bots in Rust: calls of Discord | written | `discord::tests`, with a make-believe Discord and the real library of the voice; not with a real account yet |
| Bots in Rust: calls of Telegram, sound and video | written | `telegram::tests`, with a make-believe Telegram that speaks its language and a call that receives the packets; not with a real account yet |

## New in 1.11

| Function | State | Proof |
|---|---|---|
| An update from 1.11 while people listen, with live videos and a DJ | yes | `rust/livetest/onto.sh` |
| The fixes of 1.11.1 and 1.11.2 | yes | t82, t83, t87, t89, t91 |
| The fixes from 1.11.3 to 1.11.10 | yes | t84 to t86, t88, t90, t92 to t96, t101 to t103; `radio::real` with a real database, `store`, `radio::rescue`, `radio::line`, `talk::hall`, `video::live` |
| Long answers that travel packed, a recording that becomes an episode without a show, the recordings of a deleted DJ | yes | t97, t99 |
| Undo, and the bin | yes | t80; `radio::undo`, `radio::bin` |
| Backups that test themselves | yes | t74, `radio::trial` |
| Pretend listeners, to know how many the server can take | yes | t75, `radio::crowd` |
| Doubles found by their sound | yes | t76, `files::twin`, `radio::doubles` |
| Recordings with a better sound | yes | t77, `clean`, `radio::cleaned` |
| Ads per area | yes | t81, also without crossfade and with the processing “radio”; `station::ads`, `sound::ad`, `base::area`, `radio::geo` |
| Month page, and its mail | yes | t78; `radio::month`, `radio::month_post`, `radio::mail` |
| HEVC and AV1 | yes | t73; `video::newer`, `base::flv`, `radio::platforms` |
| Alexa, and listeners from speakers and TVs | yes | t79; `radio::alexa`, `radio::alexa_pack`, `film::icon` |
| Updates without a pause: who listens hears the same music while the program is replaced, by stream, by pieces and in the live videos | yes | t72 (every way), t73, `sound` and `porter` tests |

| The fixes from 1.11.11 to 1.11.14 | yes | t97 to t104, t117, t118 (a live show in MP3, AAC, Ogg, Opus, FLAC, from the browser and from OBS, when the process of the station dies) |

## New in 1.12

| Function | State | Proof |
|---|---|---|
| The sound of the station set by ear: equalizer and compressor, before and after, heard by one person | yes | t105; `sound::studio` |
| A sound of its own for each address, made only while somebody listens if one wants so | yes | t106, t118, `livetest/onto.sh` |
| The joints between the tracks, heard before | yes | t113; `radio::passages` |
| The rotation of a big station, and the dress rehearsal that follows it | yes | t111; `radio::rotation`, `radio::draft` |
| The energy of the day | yes | t112; `files::energy`, `radio::energy` |
| Listening test | yes | t114; `radio::auditions` |
| X-ray of the files | yes | t108; `files::xray` |
| Missing details, from MusicBrainz and from the sound of a track | yes | t109, t110; `radio::details`, `radio::encyclopedia` |
| Jingle factory | yes | t115; `files::effects`, `radio::jingles` |
| Talk up to the vocals | yes | t116; `files::singing` |
| The fixes of 1.12.1: the choices of the AutoDJ, what is written in the files, the emergency track, names in other alphabets | yes | t128, t129, t130; `radio::plan`, `files::tags` |

## New in 1.13

| Function | State | Proof |
|---|---|---|
| My tracks: hearts, the private link, the most loved | yes | t119 |
| The listeners' room | yes | t120; `radio::room` |
| Events: page, calendar, reminders, the DJ in the schedule | yes | t121; `radio::nights` |
| Practice studio | yes | t122; `radio::practice` |
| The team's board | yes | t123; `radio::board` |
| A page for each sponsor | yes | t124; `radio::sponsor` |
| Search the words | yes | t125; `radio::words` |
| Podcasts with chapters | yes | t126; `radio::chapters`, `files::chapters` |
| The consent of the guests | yes | t127; `radio::consent` |
| The fixes of 1.13.1 | yes | t121, t16; `radio::text` |
| One connection cannot stop the others (1.13.3) | yes | t61; `ingest::rtmp`, `base::guard`. `noise` spoils the samples of RTMP, FLV, MPEG-TS, SRT, SIP, SDP, RTP, STUN, DNS, MP3, AAC, feeds and lists of tracks, at every `rust/test.sh` |
| After a show of a second the music comes back; telephone numbers, prices and words written short are read well (1.13.4) | yes | t61; `bots::text` |
| A bitrate that the format does not have becomes the closest one, and the other fixes of 1.13.2 | yes | t16, t113; `base::bitrate`. The others were faults of Liquidsoap, which is not here |

## Done in another way

`livetest/known.txt` lists the checks of the live tests of 1.x that 2.0 does not pass on purpose. They all say the same thing: in 1.x a new sound, a new
address and a new emergency track wait until the station starts again, and the control panel asks for it. In 2.0 they are on air at once, so it
never asks.

## Only in 2.0

| Function | State | Proof |
|---|---|---|
| API keys with chosen permissions, chosen stations and an end | yes | `livetest/new.py keys`, `radio::auth` |
| Signing in with Google, Keycloak, Authentik and whatever speaks OpenID Connect | yes | `livetest/new.py ways`, with a make-believe service; not with a real account of Google yet |
| A fence around each station: processors, memory, bandwidth, space, quality, addresses, live videos | yes | `livetest/new.py fence`, `station::limits` |
| A station given to somebody, with a domain of its own | yes | the same. Its certificate: `livetest/outside.sh` |
| Extensions: small programs in WebAssembly, with permissions, servers, settings and a memory of their own | yes | `livetest/new.py extensions` with the three of `samples/extensions`, `extension` (never ending, too much memory, no files), `radio::extensions` |
| Shop of the community: themes, looks of the video, jingles, automations and extensions, each with its fingerprint | yes | `livetest/new.py shop` with a copy of `shop/`, `radio::shop`, `scripts/shop.mjs --check` |
| The standby server shares the listeners while it waits, and keeps them when it takes over and gives back | yes | `livetest/share.sh` with two servers, `radio::hub` |
| TV: videos prepared once, lists with hours, jingles, ads, the public page, the platforms | yes | `livetest/new.py tv` with real videos, a player that watches for a minute and a receiver in place of a platform, `radio::tv`, `files::ladder`. Not with a real key of a platform yet |
| App of the station: Android made and signed by the server, project for the iPhone | written | The server makes and signs it: `livetest/new.py app`, `apps/android/check.sh` with the tools of Android. iPhone: `apps/ios/test/phone.sh` in the simulator. **Android does not pass `apps/android/test/phone.py` yet**: emulated phones with Android 8, 14 and 16 install it, what is on air and the episodes play at first, and after a few plays every new connection ends at once, so it stays at "loading". The computer was not busy, and the same requests made without the phone are answered well: the cause is not known yet. Never on a real phone, in a real car or on Google Play |
| Radio in a backpack: it leaves, plays by itself, goes on air on the main server too, tells it what happened | yes | `livetest/backpack.sh` with two servers: power cut in the middle, network that goes for six seconds, each thing once. The Wi-Fi with the real tools of NetworkManager. Not on a real Raspberry Pi |
