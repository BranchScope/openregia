# The show in other languages

_From version 1.15.0._ An interpreter listens to your show from a link and talks over it, and whoever follows you in that language hears them with your show softly underneath. It is under **Live shows > Other languages**, for those who can manage the DJs.

## How to set it up

1. Press **Add a language** and write its name the way the people who speak it write it: English, Español, Deutsch.
2. Send the **Link for the interpreter** to the person who will do it. Whoever opens it can talk on your station in that language, so treat it like a key. **Make a new link** closes the old one, also for those who are inside.
3. The interpreter opens it on a phone or a computer, wears headphones, writes their name and presses **Come in**. They hear the show as it leaves your server and talk when they open the microphone.

There is no app to install. The microphone works only if your station is on a secure address (https).

## What the listeners hear

Each language has an address of its own, such as `https://radio.example.com/listen/my-station/english`, for apps, speakers and car radios. On your page, under the player, **Listen in your language** appears while an interpreter is there, and goes away with them.

- **While the interpreter talks** the show goes down by itself a moment before the first word, and comes back up a second after the last one. How far down you decide in the settings of the language.
- **While they are silent, or nobody is interpreting,** that address plays the usual program.
- **If their line drops** people hear the show without them, and the interpreter comes back in by themselves.
- **The two voices stay together.** What the interpreter says goes over exactly what they were hearing while they said it, whatever their connection does. We measured it with a browser that repeats at once everything it hears: 18 thousandths of a second apart, the same after fifteen seconds as after one.

## Limits

- This address is **two seconds behind** the normal one: the time that the interpreter's voice has to arrive. If their line is slower than that some words are lost, and their page says so.
- It is an MP3 between 64 and 192 kbit/s, like your main address. It does not exist in the version for unstable networks (HLS), and there is no going back in time.
- One interpreter at a time for each language. Opening the same link somewhere else takes the place of who was there, which is also how two people take turns.
- The interpreter needs about 0.4 Mbit/s in each direction.
- It is for the sound. The live video keeps the original.
- When you update OpenRegia, those who are listening to a language reconnect.

## What it costs the server

Nothing until somebody listens or interprets. Then each language is one more MP3 to make, however many people listen to it.
