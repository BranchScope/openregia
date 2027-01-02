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
3. **From the sound.** **Music > Tidy up > Where the singing starts** opens the page that listens to your music. Press **Listen to the library** once, and hear the points it found one after the other: **It's right** confirms one, **Correct it** opens the track. **Listen to the new tracks too** does the same with what you add later.

How often the sound is right: we measured it on 600 songs made by a program, 516 of them with a synthetic voice. In 82 out of 100 of those the point was within one second of the true one. In 11 it came too early, and in 7 too late. Of the songs where nobody sings, it recognized 75 out of 100. Violins and other instruments that slide from a note to the next like a voice are what confuses it most. Real records were not part of that measure, so hear each point before you trust it. The page also tells you how often the sound agrees with your lyrics and with the points you put by hand.

It listens to one track at a time, with the lowest priority, and waits while the processor is busy. The [automatic host](between-the-songs.md#automatic-host) can use the same point.

## The full mixer and your headphones

From version 1.15.0 the desk has bass, mids, treble and a filter for every channel, and lets you hear a track before your listeners do. Everything is where it was: in **Live shows > Studio**, under the decks, there is a new row of closed buttons. Press **Full mixer** to open the first one. The browser remembers what you left open.

Each channel (the two decks, the microphone, the jingles, and the guests all together) has its own strip:

- **Gain**, from −12 to +12 dB, and a meter of how loud the channel is.
- **Bass**, **Mids** and **Treble**, from −24 to +9 dB. **Cut** takes that part of the sound away: the bass drops by about 50 dB at 60 Hz, the treble by 44 dB at 8,000 Hz and the mids by 34 dB at 800 Hz.
- **Filter**: to the left only the deep sounds are left, to the right only the sharp ones. In the middle it does nothing.

A double click on a knob puts it back in the middle, and the round arrow of a strip puts all of them back. With everything in the middle the sound goes through as it did before, and the strip never delays your microphone.

**In my headphones** lets you hear a track while another one is on air. It does not put it on air: the volume of its deck does. If that deck is still, its volume goes down to zero. Press **Play**, look for the right point, then raise the volume: from there your listeners hear it, and its title goes out.

Where you hear it:

- **With one output**, the track you prepare is in your left ear and the show in your right one. It works in every browser.
- **With a second output**, for example a sound card beside the one of the computer, choose it in **Where you hear the track you prepare**. The list appears after you open the microphone once. That output is a few hundredths of a second late, so to match two tracks by ear use one ear each. Safari has no choice of output.

The guests share one strip: each of them still has their own volume. Who sits beside the host of another show does not see these buttons. The [practice studio](#the-practice-studio) has them too.

### With a MIDI controller

Press **MIDI keys** in the same row, then press what you want to do on the page: a button, or the name of a knob. Now press the key, or turn the knob, of the controller. **Done** ends the lesson. The browser remembers the keys, and a controller with two halves can use the same key on each of them. It works where the jingle buttons learn theirs: Chrome, Edge and Firefox.

## Points, loops and two tracks at the same beat

From version 1.15.0 you can mark the chorus and go back to it with a key, repeat four bars, and bring two tracks to the same beat. In **Live shows > Studio**, open **Points and loops** under the decks. Each deck has its own half.

**Points.** A track has up to eight. An empty button puts a point where the track is now, a full one goes there. On the keyboard it is **Shift** with **Q W E R T Y U I** for deck A, and **Shift** with **A S D F G H J K** for deck B, as long as the panel is open. **Edit** gives a point a name, moves it or takes it away.

The points stay with the track in your library, for everybody and on every computer. They survive new details, a new name of the file, undo and backups. A file from your computer keeps its points only in that browser. Whoever goes live can change them: to leave that to those who manage the music, choose it under **Audio > Live shows and delay > Who marks the points of the tracks**. The others still use them.

**Loops.** **1**, **2**, **4** or **8** bars repeat from the beat you are on, until you press again. Then the track goes on from there. We measured four bars for a minute, as they arrive on air: every beat was within a fifth of a thousandth of a second of its place.

**Same beat.** The button brings a deck to the speed of the other one and lines up their beats, without changing the pitch. The two small arrows move it by a hundredth of a second, the two big ones by a whole beat. **Its own speed** takes it back slowly. Between a track at 120 BPM and one at 126, the beats were at most 9 thousandths of a second apart for half a minute.

**Stay on the beat when I mark a point, jump or repeat** is on from the start. Turn it off to be free of the beat.

What to expect:

- The beat is measured the first time you put a track on a deck with the panel open, in a few seconds. If it is not found, **tap the beat eight times** while the track plays.
- A bar is always four beats. A waltz needs the points.
- A track played by people speeds up and slows down: after a while the beats move apart, and you correct them with the arrows.
- Two speeds too far apart are refused, because one track would sound wrong.
- Loops and speed keep the whole track in the memory of the browser, about 10 MB a minute. Over 12 minutes, only the points work.
- With the panel closed none of this happens, and the track plays as it always did.

## Play that again

From version 1.15.0 the goal, the laugh or the joke can go back on air with one key. In **Live shows > Studio**, open **Play that again** under the decks. From then on the last thirty seconds of what goes out are always ready: music, voices, guests and jingles.

- Press the big button, or **Backspace** on the keyboard, and the last **5**, **10**, **20** or **30** seconds go on air once. Press it again to stop them. The decks go on, and their music goes down in the meantime.
- **A jingle before it** introduces them with one of your jingle buttons, up to 15 seconds long.
- **Choose the point on the wave** holds the thirty seconds still. Choose where they begin and end, hear them **Only in my headphones**, then put them on air.
- **Save it among the jingles** gives the piece a name and a button. It goes in your music, in the **Jingles** folder. You need the permission to manage the music.

The seconds are in the memory of the page, about 5 MB, and nowhere else: closing the page, or the panel, throws them away. Nothing is saved unless you save it. Before you open the panel nothing is kept, so open it at the beginning of the show.

In a show with [seconds of safety](going-live.md#the-key-that-saves-you), **Backspace** throws away what was just said, and to play something again you press the button. What you throw away is gone from here too: the seconds start again from there.

## Your buttons

_From version 1.20.0._ Everything you do on the desk with the mouse can have a real button: a key of a MIDI controller, a pedal, a Stream Deck, or any key of the keyboard. In **Live shows > Studio** open **Your buttons** under the decks.

1. Press **Add a button**, then the real button.
2. Choose what it does: turn the microphone on and off, keep it on or off only while you hold the button, start and pause the decks, play the next track, a jingle, a camera, the key that saves you, a call to the control room, or a knob of the mixer.
3. Press it. That's all: there is nothing to turn on before a show.

**A pedal** that types a key is a keyboard for the computer, so it works as it is. If its program lets you choose the key, take one from **F13** to **F24**: no keyboard has them, and they work even while you write in a field.

**A Stream Deck** talks with this page by itself, without its program. Close that program first, or the two of them draw on the same keys. Press **Connect a Stream Deck** and choose it in the window of the browser. Its keys appear on the page: touch one to choose what the real one does, its name and its color. **Fill the free keys for me** puts the microphone, the decks, your jingles and the rest in a good order. A key is dark while what it does is not happening, and bright with a frame while it is: you see from the table whether the microphone is on. It works with the models of 6, 15 and 32 keys, with the **Stream Deck +**, whose dials turn the volumes, and with the **Pedal**.

**Lights.** On a MIDI controller that turns on its lights when it gets back its own note, the lights follow too.

What to expect:

- A Stream Deck and a MIDI controller need Chrome or Edge, on a computer. Firefox has MIDI and not the Stream Deck; Safari has neither. The keyboard and the pedals that type a key work everywhere.
- The keyboard is heard only while this page is in front. A MIDI controller and a Stream Deck are heard even while you look at another window.
- The buttons are kept in this browser, because they are plugged in here. On another computer you choose them again.
- While a window of the page is open, such as the one to choose a track, the buttons do nothing.
- We tried the messages of the Stream Deck with an imitation, and not with a real one of each model.

The keys given out with **MIDI keys**, and those of the single jingles, go on working and are listed here too.

## The director's headset

_From version 1.20.0._ Somebody else of the team can follow your live show from another computer, or from a phone, and talk in your headphones while you are on air. The listeners never hear them.

1. Who directs opens **Live shows > Direct a show** and presses **Put the headset on**. They hear the studio as it is at that moment, before it goes on air: the host, the music, the guests and the phone calls.
2. They hold the big button, or the space bar, and talk. You hear them in your headphones, the show goes down a little while they talk, and the desk says who it is. When they let go, it is over.
3. With **The guests hear me too**, the guests hear them as well. Their page tells them that it is not on air.

**Cues.** With one button they send **Wrap up**, **Thirty seconds**, **Guest on the line** and a few others, or some words of their own. The cue appears large on your desk, and the ones with a countdown show the seconds that are left. You answer with one click: **Got it** or **In a moment**. If you turn on **A short tone when a cue comes**, you also hear two short notes, in the headphones only. Under **Your own cues** the station adds those it uses every day. **Call the control room**, on the desk, tells who directs to look at you. From version 1.20.1, while somebody is on air only they can answer: anybody else with the cues open reads them, and reads who can answer.

**If you go live with another program**, such as BUTT or Mixxx, the cues still reach you, the voice does not. On a phone, or beside your program, open the address of your public page followed by `/cues`: the page of who directs has it ready to copy. It asks for the user name and password of the DJ, or for nothing if you are signed in to the control panel.

**Why it cannot go on air.** The voice of who directs reaches your browser on a line of its own, and is played by a part of the page that has no way to the mixer. So it is not in the show, in its recording, in the separate voices or in the video. Keep your headphones on, though: from the loudspeakers it would go back into your microphone, as anything else you play in the room.

Anybody who may use the Studio of the station can direct, up to four people at the same time. Nothing that is said or sent is kept: when the show ends the cues are gone.

## Change hosts without a gap

_From version 1.20.0._ When one show follows another, who comes next can be ready at their own desk while the first one is still on air. The line passes from one to the other in an instant: listeners hear the last words of one, then the first of the other.

**Who comes next**

1. Open **Live shows > Studio**, or the page of the studio with your own user name. While somebody else is on air there is a panel **Take over from** with their name: press **I come next**.
2. You hear them as they are at that moment, guests and music included, and you see how long their shift still lasts. Put your tracks on the decks and open your microphone: nobody hears you. With **Hear my own voice** you hear yourself in the headphones, to be sure that the microphone works. Never turn it on with loudspeakers: it would whistle.
3. Press **I'm ready**. They see it on their desk. If something is missing, **Wait, not yet** takes it back.
4. When the line is yours the panel at the top turns red, as with any live show. What you say and play is heard from that moment on.

**Who is on air**

A panel says who comes next, whether they are ready, and how long your shift still lasts. Press **Give them the line** when you want to. Or let it go at the time of the schedule: the box **Pass it by itself at**, with the time when your shift ends, makes the line pass at that moment, and only if they said that they are ready too. Your music and your microphone leave in an instant, and your show is over. If you press **End the show** while somebody is ready, the line is theirs as well.

The time comes from your shift, under **Live shows > DJs and recordings**. Without one, it is the moment when the shift of the next DJ begins; with neither there is no time, and the line passes when you give it. A DJ who may go live only during their shifts can take the line up to 15 minutes before.

**They are still two shows.** Each has its own recording, title, statistics and, if the station makes one, video. The track that was interrupted by the first show is still the one that comes back after the second.

**What to know**

- If the first host uses **another program**, they say yes from the page of the cues: the address of your public page followed by `/cues`. Who comes next hears them from the station, a few seconds late. When the program disconnects and somebody is ready, the line is theirs.
- That program has to send MP3, in stereo and with the sample rate of the station. With any other format the change works, but one or two seconds of your usual music are heard between the two.
- Who comes next has to use the Studio in the browser. Their show begins on the steady line, without the seconds of reserve for lines that drop: those cannot be there from the first word.
- If the station goes out some seconds late, the last words of the first host still go out, all of them, and then the new ones.
- If the first host disappears, because their line dropped or somebody disconnected them, nothing passes by itself: they may be about to come back. Who is ready finds the **Go live** button.

## The audience in the room

_From version 1.20.0._ For an evening with people in front of you, in a pub, a theater or a square. They point their phone at a screen of the venue and they are in, with nothing to install: they vote, applaud and write, and everything appears on that screen, and in your **Studio**, as it happens.

**Before they arrive**

1. Open **Live shows > Audience in the room** and press **Begin the evening**.
2. On the computer of the projector press **Open the screen**, then the button at the top right for the full screen. If nobody is signed in on that computer, send it the link that is under the button. That link shows the code, so give it only to who runs the projector. It stops working when the evening ends.
3. The screen shows a large QR code, the address of the page and a code of six letters and numbers, for who prefers to type it.

**During the evening**

- **Votes.** Press **Ask the room**, write a question and from two to six answers. The bars move on the screen while people vote. **Close the vote** leaves the result there, **Take it off the screen** removes it. A long question with many answers takes the place of the messages, which come back after it. A [quiz](listeners.md#quizzes-and-prizes), and the vote for the next track if you use it, appear on the screen and on the phones by themselves.
- **Applause.** Each phone has a large button. The bar grows with how many people are clapping at that moment, not with how fast one of them taps: when everybody claps it is full.
- **Messages.** Each one waits for you: it goes on the screen only when you press **On the screen**. Up to three from the same phone can wait. If somebody overdoes it, the menu next to the message has **No more messages from this phone**. You can turn messages off with **They can write**.

All of this is beside the mixer in **Live shows > Studio** too, for as long as the evening lasts.

**Only who is there.** The code changes every 30 seconds, and each one is good for a minute and a half at most. Whoever has come in stays in until the end, without writing it again. To let people at home take part as well, turn on **From home too**: your public page invites them, and no code is asked.

**One phone, one vote.** The phones of a venue are often all on the same Wi-Fi, so OpenRegia counts each phone and not each connection. Who comes in again from a private window, or with a second phone, counts twice: it is a game for an evening, not an election.

**What is kept.** When you press **End the evening**, the messages, the names, who voted for what and who answered the quizzes are deleted for good. Only the totals stay, under **Past evenings**: how many phones, the most at the same time, the votes, the most people clapping together, the messages, and the result of each question. During the evening all this is in a file of your server, outside the database and the [backups](backups.md). Only the answers to a quiz are in the database, so a backup made in those hours has them. An evening that nobody ends is ended after 12 hours.

**What to know.** The screen and the phones need the internet, and the phones reach your server at its public address: try it from the venue before the evening, with your phone on their network. An evening takes up to 3,000 phones.

## The practice studio

From version 1.13.0 a new DJ can learn on the real desk without an audience. **Live shows > Practice studio** has the decks, your music, the jingle buttons, the microphone with its voices and the seconds before the singing, as in the Studio. What is missing is the way on air: the page has no button that goes live, and the desk refuses to. It is blue instead of red, and it says **Practice: nobody hears you** the whole time.

1. Put some tracks on the decks and press **Start the practice**. Do your show as if it were real, for two hours at most. Stay on that page until the end: leaving it throws the practice away.
2. Press **Finish and listen**. The recording goes to the server, which measures it at the lowest priority.
3. The report opens by itself. You hear the practice again over a picture of your voice and of the music, with a dot wherever something is worth hearing. Press a time and it plays from there.

What the report looks for:

- **You talked over the singing**: from which second, and for how long. It needs the point where the singing starts, so it says how many tracks did not have one. Nobody knows where the singing stops for a while in the middle of a song: there you have to judge. The last 30 seconds of a track are not counted, because they are there to be talked over.
- **Your voice was too low**, or **too loud**, and by how many dB. Between −27 and −12 dB it is fine.
- **The music covered your voice**: it was less than 4 dB under it.
- **Nothing was heard**: more than two and a half seconds of silence between the first sound and the last.
- **You stopped right before the singing**: less than three seconds before. That one is a compliment.

**Who can practice.** Whoever uses the Studio already can. For somebody who must not go live yet, make a role under **Users and roles** with only **Practice in the studio, where nobody hears you**: they see the station and the practice studio, and every door that leads on air stays closed to them. It takes an account: the DJs who come in from the page of the studio, with a user name of their own, have no practice yet.

**Who hears it.** Who made it, and who can **Manage DJs**: they find everybody's practices on the same page and can leave a note under each one. Nobody else, not even who manages the music. Of a practice the server keeps the recording, the name of who made it, the tracks and the report, for 30 days; each person can keep 30. Deleting it, or deleting the account of that person, deletes the recording for good. Backups do not contain the recordings.

If you are on air in another window of the same browser, the practice does not start. If you go on air while you practice, it stops.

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

## If the host isn't there

_From version 1.20.0._ A show is at nine and nobody is live: after the minutes you say, what you chose goes on air by itself. It is off until you choose it, in **DJs and recordings > If the host isn't there**.

Press **Choose what goes on air** and say:

- **How long to wait** after the time of the show. The times are those of the DJs: without times nobody can be late.
- What goes on air. **A playlist** plays until the end of the show, and it can be one that is turned off the rest of the time. **A rerun** is the last recording of the same show, or the one you choose, and it needs your word that your recordings may go on air again. The name of the track says that it is a rerun. **A show in pieces** is one you have [already recorded](going-live.md#a-show-recorded-in-pieces).
- **A message before**, if you want: words that a voice reads, or a recording of yours.
- **Also when a live show is cut off**: if the line drops and the show doesn't come back within the same minutes, with more than ten minutes still to go.

What you choose holds for every show. In **A show different from the others** one of them can have something of its own, or nothing.

When it starts, the host is told on Telegram if they connected it, and so is the team, on their devices and on Telegram. The **Studio** and this page say what is on air, with **Stop it**: the usual music comes back, and for that time nothing else starts. When the host arrives they press **Go live** as always, and take the place of what was there.

- The track that is playing ends first, unless it has more than five minutes left.
- At the end of the time of the show a rerun stops, even if it isn't over.
- A show where anybody is live is never touched, even if it isn't the DJ of that time.
- Who ends the show from the Studio has said goodbye. Other programs don't tell a goodbye from a crash: with them, closing early counts as cut off.
- A recording with a guest who [said no to reruns](shows.md#what-may-be-done-with-the-recording) is never used.
- If OpenRegia restarts in the middle of a rerun, the usual music goes on.


## The team's board

From version 1.13.0, under **The team's board**, right below **Overview**, the people of the station write to each other instead of losing things in a chat. There are three kinds of things:

- **Something to do**, for somebody or for nobody in particular, with a day if there is one.
- **For the next shift**: what whoever comes next has to know. It also shows beside the mixer of **Live shows > Studio**, where **Leave word** writes to the one after you.
- **A note**, which stays until somebody deletes it. If it is about a track, it shows where the track is: in **Programming > Music** (a small yellow sheet beside the title, and the text in the window of the track) and on the deck of the Studio when you load it. Notes on an episode are written in the window of the episode, under **Programming > Podcasts**.

Everybody who can enter the station reads the board, writes on it and ticks what is done. Only who wrote something, or who has the permission for the profile of the station, can change it or delete it. The number beside the menu counts what is waiting for you.

**Who has to act gets a message**, once, and again at 9 in the morning of the day you chose:

- on Telegram, if they connected it in their account (see [Remote control on Telegram](remote-control.md)), or else by email, if the server can send them
- DJs without an account only on Telegram, if they connected it with **Remind me on Telegram**. They find the board in their page, `your-domain/station/dj`, under **My shifts**: what is left for their shift, and **Leave word**
- what is for the next shift and for nobody in particular goes to the DJ of the next turn, if the DJs have hours. Whoever writes never gets their own message. Without hours nobody gets a message, and it waits on the board

While you choose a person, the window says how the message reaches them. If nothing can reach them, it says that too.

What is done stays under **Done** (the last 50 are shown) until somebody deletes it. A note on a track or an episode goes away with it, and comes back if you undo. It is a board, not a project manager: no steps, no files, no comments, and at most 500 open things.

## The log of the shift

_From version 1.20.0._ At the end of a live show a sheet is already written, and whoever comes next reads it before going on air. It is off: turn it on under **The team's board**, with **Write a sheet for each show**.

On the sheet there is:

- who hosted, in which show, from when to when
- what went on air: the tracks whose title reached OpenRegia
- how many messages arrived, and how many of them were recorded; how many calls and how many guests came in from the studio
- what broke: the show cut off and for how long, silence, the audio engine that stopped, what [went on air in its place](#if-the-host-isnt-there)
- how many people were listening at most, and when

**Two lines for who comes next** is for the words that no machine can write: "the second microphone crackles". Who hosted finds the button in **Live shows > Studio** as soon as the show is over. A DJ without an account finds it in their page, `your-domain/station/dj`, under **My shifts**.

Whoever comes next finds the last sheet in the Studio while nobody is live, and in the page of the DJs. All the sheets are under **The team's board**.

**Messages worth keeping** have a star: press it in **Live shows > Studio > Messages from listeners**, and the message is on the sheet. It is not a copy: when the message is deleted, or its 30 days are over, it goes away from the sheet too. The same is true for the names of the guests. Who cannot open the Studio sees how many messages there were, not what they say.

**How long they are kept** is up to you: 7, 30, 90 or 365 days, 30 if you do not choose. Then the sheets are deleted by themselves. **Write no more sheets** turns everything off: what was written is not shown any more, and is deleted after 30 days at most. If you turn it on again before, it is there.

What it cannot know:

- a show shorter than a minute has no sheet, and one that comes back within half an hour goes on with the same sheet
- without titles from the program of who hosts, the list of the tracks is empty
- silence is written only if its alarm is on, under **Station > Audio**
- programs like BUTT close the connection in the same way when the show is over and when they crash: it is written as cut off only if the show comes back
