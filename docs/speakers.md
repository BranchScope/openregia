# Speakers, TVs and Alexa

From version 1.11.0 your radio leaves the phone: whoever opens your page can send it to the speakers and the TV at home, and with a skill of your own people can ask Alexa for it by name.

## Chromecast and AirPlay

There is nothing to turn on. While somebody is listening on your public page, **Play on a speaker or a TV** appears next to the other controls when the browser has found a device to play on. It is in the small players you put on other sites too. Press it, choose the device, and the sound moves there. Press it again to bring it back.

| Where people listen | What they can use |
|---|---|
| Chrome on Android | Chromecast, speakers and TVs with Google Cast |
| Chrome and Edge on a computer | The same devices, while the computer stays on |
| Safari on iPhone, iPad and Mac | AirPlay: Apple TV, HomePod, speakers and TVs that support it |
| Firefox, and the other browsers | Nothing: the button doesn't appear |

OpenRegia uses what the browser already has, and loads no script from Google or Apple: nobody else learns who visits your page.

What to know:

- **Your station needs an MP3 or AAC stream**, under **Audio**. Who is listening to the automatic quality, or to another format, goes to that stream while the sound is on the device, and back to what they had afterwards.
- **With Android the Chromecast opens the stream by itself**: you can lock the phone, or leave. With a computer and with AirPlay the sound usually passes through the device you started from, which has to stay on.
- **The title on the TV**: with AirPlay the page tells the phone the name of the track and the cover, and the phone can pass them on. On a Chromecast the browser has no way to send them without Google's script, so the TV shows only its own player.
- **When you update OpenRegia** or the connection drops, the page starts the sound again on the device, as long as the page is still open. If the phone is locked or the page is closed, it has to be started again by hand.
- **The live video** on your page keeps the controls of the browser. In Safari they have AirPlay in them. Chrome can't send the video.

**In the statistics**, under **Statistics > Audience**, these devices count as TV or smart speaker when they say who they are. A Chromecast that opens the stream by itself does. With AirPlay, or from a computer, you usually see the phone or the computer.

We tried this with simulated devices, not with every speaker and TV. If yours behaves differently, [tell us](https://github.com/BranchScope/openregia/issues).

## Alexa

"Alexa, open radio example", and the live radio starts. This is done with a skill, a small program that lives at Amazon. OpenRegia prepares it, and you publish it with your own account, under the name of your station. It costs nothing.

Everything is under **Integrations > Alexa**, one step after the other:

1. **What people say.** Choose the language and the name. Amazon wants at least two words, without numbers or symbols, and refuses some words, such as "Alexa", "skill" or "open": the page tells you which.
2. **The package.** A zip with the sentences that Alexa has to understand, the icons made from your logo, and the texts.
3. **Create the skill at Amazon.** The page lists every button to press in the Alexa console.
4. **Turn it on here**, with the skill ID that Amazon gave you. **Check that Amazon can reach it** calls your server from outside, and tells you what is wrong if it doesn't answer. When Amazon calls for the first time, the page says so.
5. **Try it and publish it.** Until Amazon approves it, only the devices of your own account can open it.

What people can say, besides opening it:

- "Alexa, ask radio example what is playing", or "what song is this": it says the title and the artist, or who is live.
- "Alexa, stop", "Alexa, pause", "Alexa, resume". After a pause the radio starts from the present, not from where it was.
- "Alexa, next" gets a polite no: it is a live radio.

What it needs:

- **A domain with HTTPS**, on the usual port (443). Amazon doesn't call an address with numbers, or another port. Without it the page says so, and the package can't be downloaded yet.
- **An MP3 or AAC stream, up to 384 kbit/s.** If there is none, Alexa gets the automatic quality, when the station has it.
- **German, English, Spanish, French, Italian, Japanese, Dutch or Portuguese.** Alexa doesn't speak the other languages of OpenRegia. To be in two languages, prepare the package twice and add the second one to the same skill.

What to know:

- The title on the screens of the Echo Show is the name of your station. Alexa has no way to change it during a live.
- The console at Amazon asks some questions about privacy and about your station. You have to answer them: OpenRegia can't do it in your place.
- When you change the name, the logo or the texts, the skill at Amazon stays as it was until you change it there too, and Amazon approves it again.
- The address that Alexa calls answers only to Amazon. Every request has to carry Amazon's signature, be less than two and a half minutes old, and be for your skill. All the others are refused.
- Who listens from an Echo is in the statistics as **Alexa**.

We tried all this with requests signed the way Amazon signs them, not with a skill already in the store.

The folder inside the zip is also laid out for Amazon's command-line tools (ASK CLI), for those who already use them.
