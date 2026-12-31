# Version 2.0.0

2.0.0 changes the foundations, so it takes more time and more tests, and other versions come first: [1.10.0](ideas.md) and [1.11.0](ideas-1.11.md) stay as they are. Below are two separate lists: what is already part of 2.0.0, and what waits for a yes.

## Decided

1. 🦀 **OpenRegia written again in Rust**: the whole server, with the same pages and the same addresses as today. Less processor, less memory, and no pauses while it is on air. Whoever has a 1.x moves to 2.0.0 with an ordinary update: stations, music and settings stay, and it is possible to go back.
2. ⚙️ **A sound engine of our own**: it takes the place of Liquidsoap. No more "a restart is needed", changes precise to the single sample, and a whole day simulated in a few seconds.
3. 🧱 **Every station inside its own fence**: one process each, with a limit on processor, memory and bandwidth. If one breaks the others do not notice, and the control panel restarts without stopping anybody.
4. 🧩 **Extensions**: small programs written by anybody, in Go, Rust or TypeScript. Each sees only what you grant, and a mistake can neither stop the station nor read the keys.
5. 📺 **OpenRegia TV**: a channel made of your videos, with schedule, jingles and ads, day and night. Every video is prepared once, then being on air costs very little.
6. 🔑 **Sign-in and API made to measure**: people can enter with Google, Keycloak or Authentik too. API keys have permissions and an expiry date, so a program can read the tracks and nothing else.
7. 👥 **Host your friends**: give a station to whoever you like, with limits on space, listeners and quality, and its own address.
8. 🌍 **Several servers, one station**: a second server in another country shares the listeners and takes over if the first one goes off. It needs another server, even a small one.
9. 🚗 **The app of your station**: with your name and your icon, for Android and iPhone, with Android Auto and CarPlay. For iPhone it needs Apple's developer subscription, which is paid.
10. 🧰 **A shop of the community**: themes, video layouts, free jingles and automations made by others, installed with a click.
11. 🎒 **A radio in a backpack**: OpenRegia on a Raspberry Pi 5, for a party or a square. It broadcasts nearby even without the internet, and when the network is back it sends everything to the server.

## Waiting for a yes

New ideas: none of them enters 2.0.0 without a yes. Each has a letter, so an answer can be as short as "A, C and F".

- 📦 **A. A single file, without Docker**: one program for Windows, macOS and Linux, installed with a double click. Whoever uses Docker goes on as now.
- ⚡ **B. Listening less than a second behind**: in 1.10.0 the delay goes down to about 3 seconds. Here it almost disappears, for quizzes, phone calls and live events. It costs more processor for every listener, so it is on only when needed.
- 🔍 **C. A black box**: the last 15 minutes of sound, queue, decisions and network are always kept aside. If something jams, a button shows where and why. It always takes the same space, a few hundred MB (estimate).
- 🎛️ **D. Your own effects on air**: compressors, equalizers and voices from music software (CLAP and VST3 plugins), inside the sound chain. If an effect freezes, the sound goes on without it.
- 🤖 **E. Running the station with words**: "more 80s on Friday night". An assistant such as Claude connects to the control panel with the permissions you give it, and asks before changing anything.
- 🐘 **F. A network of stations**: people follow stations from Mastodon and the like, with a common directory made by the stations themselves. No company in between.
- 📡 **G. Radio over the air**: a small computer next to the transmitter receives the station, sends title and artist to the displays of car radios, and plays by itself when the internet is missing. It needs the transmitter and the licenses.
- 💬 **H. Live subtitles and translation**: the words of whoever talks, on the page and in the video, in another language too. The graphics card of your computer works them out, not the server.
- 🎤 **I. Voice and music apart**: the voice and the music come out of every track, to fade without two voices together, talk over the music or do a karaoke. It is worked out once, on your computer.
- 🧪 **J. The next version, next to today's**: a button starts it with a copy of your data. You try it at your own pace, and move with a click once it convinces you.
