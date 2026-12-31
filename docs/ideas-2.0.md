# After 1.10.0: 1.11.0 and 2.0.0

Ideas, not promises: none of this exists yet. 1.11.0 is an ordinary version and can come right after 1.10.0. 2.0.0 changes the foundations, so it takes more time and more tests.

## 1.11.0: sturdier, and easier every day

1. 🔁 **Updates that listeners do not notice**: since 1.8.0 the live videos stay connected during an update. Now it is the turn of who listens: the music goes on, nobody is dropped.
2. ↩️ **Undo for everything**: every change in the control panel can be taken back, even the day after. You see who changed what, how it was before, and put it back with a click.
3. 🧪 **Backups that test themselves**: once a week OpenRegia opens the last backup in a corner, checks that everything is there and tells you. A backup never tried is only a hope.
4. 📊 **How much can your server take?**: a button pretends to be a hundred, five hundred, a thousand listeners and tells you where it stops: processor, network or disk.
5. 🧬 **A library without doubles**: it recognizes the same track from its sound, even under different names. You keep the best copy, and the playlists follow.
6. 🎚️ **Recordings that sound good by themselves**: hiss and echo go away, every voice is as loud as the others, the music goes down under who speaks. The server does it when it has time to spare, and the original stays.
7. 📍 **An ad for each area**: who listens from Milan hears the sponsor from Milan, who listens from Naples hears another. The pieces are prepared once and joined on the fly, without encoding again.
8. 📡 **HEVC and AV1 to YouTube**: the same quality with about half the bandwidth (an estimate). The graphics card of your PC encodes them, so they come after the PC program of 1.10.0.
9. 📬 **The month on one page**: listeners, tracks, best moments and what to try next month. It reaches you and your sponsors by itself.
10. 🔊 **Speakers and TVs**: Chromecast and AirPlay from your page, and a skill to publish for Alexa with the name of the station.

## 2.0.0: new foundations

1. ⚙️ **A sound engine of our own**: it takes the place of Liquidsoap. No more "a restart is needed", changes precise to the single sample, and a whole day simulated in a few seconds. For one version both run, side by side.
2. 🧱 **Every station inside its own fence**: one process each, with a limit on processor, memory and bandwidth. If one breaks the others do not notice, and the control panel restarts without stopping anybody.
3. 🧩 **Extensions**: small programs written by anybody, in Go, Rust or TypeScript. Each sees only what you grant, and a mistake can neither stop the station nor read the keys.
4. 📺 **OpenRegia TV**: a channel made of your videos, with schedule, jingles and ads, day and night. Every video is prepared once, then being on air costs very little.
5. 🔑 **Sign-in and API made to measure**: people can enter with Google, Keycloak or Authentik too. API keys have permissions and an expiry date, so a program can read the tracks and nothing else.
6. 👥 **Host your friends**: give a station to whoever you like, with limits on space, listeners and quality, and its own address.
7. 🌍 **Several servers, one station**: a second server in another country shares the listeners and takes over if the first one goes off. It needs another server, even a small one.
8. 🚗 **The app of your station**: with your name and your icon, for Android and iPhone, with Android Auto and CarPlay. For iPhone it needs Apple's developer subscription, which is paid.
9. 🧰 **A shop of the community**: themes, video layouts, free jingles and automations made by others, installed with a click.
10. 🎒 **A radio in a backpack**: OpenRegia on a Raspberry Pi 5, for a party or a square. It broadcasts nearby even without the internet, and when the network is back it sends everything to the server.

## Our advice

1.11.0 first. Points 1, 3 and 4 are needed by 2.0.0 anyway: updates without interruptions, safe backups and measured limits are the safety net for changing the engine. In 2.0.0 we would start from points 1 and 2, because the TV, the extensions and the stations of friends stand on them.
