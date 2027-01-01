# The studio: jingles, your voice and the messages

Everything a live show needs beside the music. All of this is in the **Studio**, and arrives with version 1.7.0.

## Jingle buttons

A board of colored buttons that play over the music: jingles, applause, themes, effects. **Load the jingles of the station** fills it with the ones you already have, and **Add** takes any track from your music.

![The jingle buttons: eight colored buttons, each one with its name, its key and how long it lasts](img/pads.webp)

- Press a button with the mouse, with a finger, or with the key written on it. **Esc** stops them all.
- **Edit** opens them for changes: press one to give it a name, a color and a volume, and to choose what happens when you press it. It plays from the beginning, it repeats until you press it again, or it plays only while you hold it down. The arrows change the order.
- **Lower the music while it plays** brings the music down for as long as the sound lasts.
- **With a MIDI controller**: plug it in, press the MIDI button, then in the window of a button press **Assign a MIDI key** and touch a key of the controller. It works in Chrome, Edge and Firefox. Safari has no MIDI.

Before you go live only you hear them, in your headphones. Live, they go on air. The DJs with the page of the studio find the same buttons, ready to play: only those who manage the station change them.

## How your voice sounds

Under **Microphone**, **How your voice sounds** has five choices: as it is, natural, warm, bright and big radio. They take away rumble, even out loud and soft words and bring your voice closer. **Remove the background noise** takes away fans, traffic and hum.

**Hear how I sound** records five seconds and plays them back, so you compare the choices before anybody else hears you. The work is done by your browser: it costs the server nothing. The browser remembers your choice.

If your microphone or your mixer already has its own effects, leave it **As it is**.

## Talk up to the vocals

From version 1.12.0 OpenRegia knows where the singing starts in a track, so you can talk over its beginning and stop in time. In the **Studio**, each deck shows in big numbers the seconds left before somebody sings. They turn red in the last five.

Where that point comes from, in this order:

1. **From you.** Open a track in **Music** with **Edit**: in **Start, end and volume**, **Where the singing starts** has a handle on the waveform. Move it, write the seconds, or play the track and press **The singing starts here** at the right moment. What you save is never changed again.
2. **From the lyrics**, when they have their times.
3. **From the sound.** In **Music**, in the menu with three dots, **Where the singing starts** opens the page that listens to your music. Press **Listen to the library** once, and hear the points it found one after the other: **It's right** confirms one, **Correct it** opens the track. **Listen to the new tracks too** does the same with what you add later.

How often the sound is right: we measured it on 600 songs made by a program, 516 of them with a synthetic voice. In 82 out of 100 of those the point was within one second of the true one. In 11 it came too early, and in 7 too late. Of the songs where nobody sings, it recognized 75 out of 100. Violins and other instruments that slide from a note to the next like a voice are what confuses it most. Real records were not part of that measure, so hear each point before you trust it. The page also tells you how often the sound agrees with your lyrics and with the points you put by hand.

It listens to one track at a time, with the lowest priority, and waits while the processor is busy. The [automatic host](between-the-songs.md#automatic-host) can use the same point.

## Voice messages from listeners

People can leave a message of up to a minute from the public page, next to the written ones. Turn it on under **Settings > What listeners can do**: **Write to the studio**, then **Voice messages too**. It is off to begin with.

Whoever records hears the message before sending it. It arrives in the **Studio** and under **Messages and requests**, where you listen to it and choose **Play it now** or **After this track**. Nothing goes on air by itself.

- **Write down what they say** adds the words under each message, so you know what it says before you play it. Your server recognizes them, with the program of the [short videos](shows.md#short-videos-for-social-media): it has to be downloaded once, from the page of the short videos.
- All the messages come out at the same volume. With the [remote control](remote-control.md) alerts on, Telegram tells you about them.
- One person can send six in ten minutes. A message is deleted after 30 days, or when you delete it. Backups do not contain them.

## The shifts of the DJs

If a DJ has hours in **DJs and recordings**, OpenRegia knows when it is their turn. In the page of the studio, `your-domain/station/dj`, they write username and password and press **My shifts**:

- **I can't make it** asks the others, with a note if they want. Whoever is free presses **I take it**. Until then the shift stays theirs. Whoever takes it can go live in those hours, even if their account allows only its own.
- **Remind me on Telegram** connects the DJ to the bot of the [remote control](remote-control.md). It writes before each shift, and when somebody looks for a replacement. The station chooses how long before, in the window of the DJ.
- **Subscribe to the calendar** puts the shifts in the calendar of the phone or the computer, where they follow every change. The address works without a password, so it is better not to share it. A new password changes it.

Whoever manages the station sees everybody's shifts under **DJs and recordings > Next shifts**, and can give one that nobody took to anyone.
