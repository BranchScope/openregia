# Sponsors, announcements, news and votes

What plays between the songs, who talks between them, and how people choose the music.

## Sponsors

What to show to possible sponsors is in [Finding sponsors](sponsors.md).

Under **Sponsors** add whoever supports the station: the recordings to play, the first and the last day, and how many times a day. OpenRegia spreads them over the hours you choose, always at the end of a song.

- With more than one recording, they take turns.
- **Sector**, in **Sector, areas and notes**, keeps competitors apart: two restaurants never play close to each other. You choose the distance in the **Settings** of the station.
- **Report** shows every time a sponsor was on air and how many people were listening. It opens on paper or downloads as CSV, ready to hand over. Each sponsor can also receive [their own page every month](statistics.md#the-month-on-one-page), by itself.

Sponsors do not appear among the tracks on the public page. Only the people who manage the station see them in the queue and in the history.

### An ad for each area

From version 1.11.0 the same break can say different things in different places: who listens from Milan hears the sponsor of Milan, who listens from Naples hears theirs, and everybody else hears the usual one.

1. Open **Sponsors**, add a sponsor or edit one, and put the recording for everybody in **Recordings to play**.
2. Open **Sector, areas and notes** and, under **A different ad for some areas**, press **Add an area**. Choose one or more cities and how far from them, or some countries.
3. Add what they hear. It can last as long as the recording for everybody, at most one second more. If it is shorter, silence fills the rest.

The ads are prepared once, with the same sound as the station, and are joined to what each person is hearing: nothing is encoded again for each listener, and there is no gap. **Report** says how many people heard each one.

Good to know:

- Places come from the address of who listens, with the map of addresses in **System > Settings**. OpenRegia looks it up on your server and asks nobody. On a phone network the address can belong to another city, the one of the operator. Around a city is usually right, a single neighborhood is not.
- It works on MP3 and AAC addresses and on the automatic quality of the player. On Opus, FLAC and relays everybody hears the recording for everybody, and so does who goes back in time.
- While a sponsor has areas, those addresses are encoded inside OpenRegia, as with [**Only while somebody listens**](sound.md#encoded-only-while-somebody-listens). Without areas nothing changes.

### A page of their own

From version 1.13.0 a sponsor can look after themselves: send the recording, ask for days and hours, and read how it goes. In **Programming > Sponsors**, open the menu of a sponsor and choose **Their own page**, then **Open the page**. Copy the address and give it to them. It needs no account and no password.

On that page the sponsor:

- uploads a recording of up to 5 minutes and 60 MB, in any common sound format. OpenRegia reads it from the beginning to the end and refuses what is not a sound, is too long or is only silence. They hear it again and then press **Send it to the station**. The file travels in pieces of 8 MB, and goes on from where it was if the connection drops
- asks for days and hours, and for how many times a day
- reads how many times they were on air and how many people were listening, and downloads it as CSV

**Nothing goes on air without your yes.** What they send appears at the top of **Programming > Sponsors**, with a button to hear it and, for the hours, those of today beside those they ask for. Who manages the sponsors and connected [Telegram](remote-control.md) gets a message, and the menu shows how many are waiting. **Say yes** puts the recording in your music, in the folder of the sponsors, and on air for that sponsor only, or changes the days and the hours. **Say no** changes nothing. Either way you can add a few words. The sponsor reads the answer on their page, and by email if you wrote an address in **Their own page** and the server can send emails.

Good to know:

- The address is a long random code: whoever has it gets in. **Change the address** makes the old one stop at once, **Close the page** leaves none. Search engines are told not to keep the page.
- A sponsor sees only what is theirs: never the other sponsors, the notes you wrote about them, or the rest of the station. The totals of who was listening are the same as in **Report**, with no names or addresses.
- At most ten requests wait for each sponsor. After that they have to wait for an answer, or take one back.
- What goes on air is a copy in MP3 at 256 kbit/s made by OpenRegia, not the file they sent.
- What is kept: the address for the answers until you change it, the recording until you answer, and the request with its answer for 180 days. A refused recording is deleted at once, one uploaded and never sent, or that never arrived whole, after a day. Deleting the sponsor deletes all of it, for good: undoing brings back the sponsor but not the requests, and the page has to be opened again. An accepted recording stays in your music until you delete it there.
- Recordings that wait for an answer are not in the backup. After a restore the requests are there, and the sponsor has to send the sound again.

## Announcements

Under **Announcements** a synthetic voice says the time, the weather or whatever you write, at its minute of the hour: 0 is on the hour. Write the text and add the pieces that change with the buttons: the time, the day, the name of the station, the city, the temperature and the sky. **Hear how it sounds** plays it for you before it goes on air.

- **Right now it would say** shows, in the list, the words that would go out at this moment, with the real time and weather in their place.
- **Play it now** puts an announcement on air at once, without waiting for its minute: the song fades away. **After this track**, in the menu, waits for the end of the song.
- **Cities for the weather** is a list of up to five. The sentences with the city, the temperature or the sky are said once for each one, in that order. The pencil changes a city, the bin takes it out.

At its minute, an announcement waits for the end of the song, so it can start a few minutes later. The voice is prepared at that moment: the time it says is always right.

The voice works in the extra container, the same one of the [Telegram and Discord calls](calls.md). On the server, in the OpenRegia folder:

```bash
./openregia.sh bots on
```

If [the button for the updates](upkeep.md#with-a-button) is on, the **Announcements** page and the window of a new announcement have a **Turn it on from here** button too. The command is still the better way: there you see what is going on.

The text never leaves your server. The first time, a simple voice downloads about 60 MB, and the natural ones about 400 MB, once for all of them.

- The simple voices are those of [Piper](https://github.com/OHF-Voice/piper1-gpl), with the license written next to each one. OpenRegia offers only voices whose license allows a station to use them.
- The weather comes from [MET Norway](https://api.met.no), CC BY 4.0, and covers the whole world.
- If the forecast is missing, the sentences about the weather are left out and the rest is said.
- The cities come from [OpenStreetMap](https://www.openstreetmap.org/copyright), ODbL. OpenRegia asks only when you look for a city.

### Natural voices

From version 1.10.0, **Voice** has two groups: **Natural** and **Simple**. The natural ones sound like a person, and each of the ten speaks 13 languages: Italian, English, German, Spanish, French, Portuguese, Polish, Dutch, Romanian, Russian, Ukrainian, Turkish and Japanese. New announcements start with a natural voice. What you already have stays as it is until you change it: **Change the voices**, at the top of the **Announcements** page, does it everywhere in one go.

- **Foreign titles and names** are read in their own language by the [automatic host](#automatic-host) and by the [weekly chart](listeners.md#weekly-chart). It is automatic: an Italian voice says "Another Brick in the Wall" in English, and an English one says "La donna cannone" in Italian.
- **How it reads**: calmly, normally or with energy.
- **Read with care**, from version 1.18.0: under the choice of the voice. It reads each sentence up to four times and keeps the take that moves most like a person reading, leaves the pauses a person leaves, and gives the voice the light equalization of a radio, with no echo. The two small loudspeakers next to it play your text **As usual** and **With care**, one after the other. It is off in what you already have, until you turn it on. It uses up to four times the processor for the same sentence, and the same memory. When there is little time before it has to go on air, or another text is waiting, it makes fewer takes.
- **Give emphasis**: select some words in the text and press the button, or write a star on each side: `Tonight, *for the first time*, live from the square`.
- **Read them in**: for words of another language in a text of yours. They end up as `[it: Buon anno]`, with the two letters of the language.
- **Teach it how to say a word**: when a voice gets a name wrong, write the name and how it sounds. It applies to every voice of the station, and **Hear how it sounds** plays it right away. People still read the real name.

From version 1.18.0 dates, years, times and units are read in Italian and English the way people say them: "February 14, 2027" is "February fourteenth, twenty twenty-seven", "the 90s" is "the nineties", "35 km/h" is "35 kilometers an hour".

What they ask of the server: about 1 GB of memory while they read, given back after two minutes of silence, and one or two processor cores for less time than the sentence lasts. With little memory OpenRegia says so and starts with a simple voice.

The natural voices are [Supertonic 3](https://huggingface.co/Supertone/supertonic-3) by Supertone, under the OpenRAIL-M license. A station may use them, also to earn money, but not to deceive: whoever listens has to be able to know that the voice is not a person. That is why, when one is in use, the bottom of the public page says that some voices are made by a computer.

## News

From version 1.7.0 an announcement can read the news. Write its text and press **The news** among the pieces to add, then under **Where the news comes from** write the addresses, up to six: the RSS or Atom feed of each site. Almost every news site has one.

- **How many stories** goes up to ten. With more than one site they take turns, starting from the latest. What is older than a day is left out.
- **The first lines too** reads the beginning of each story, not only the headline.
- **A jingle before** and **Music under the voice**, in **Jingle and music**, make it sound like a news bulletin: the music is lowered under the voice and ends with it. They work for every announcement.
- When there is no news, or the sites do not answer, nothing goes on air.

OpenRegia reads the titles as they are and changes nothing. The words belong to whoever wrote them: use sites that allow it.

### The newsroom

_From version 1.18.0._ The news of your station, written by you: **Programming > Newsroom**, for who can use the Studio. Everybody writes on the same page, and at the times you choose somebody reads on air the news that still hold.

1. Press **Write a news item** and say until when it holds: all of today, until tomorrow night, for a week, until a moment you choose, or until you take it away. When its time is over nobody reads it anymore, and you find it under **No longer read**.
2. Put them in order: take a news item by its handle and move it. They are read from the top.
3. Press **New newscast** and choose the times, the days, how many news at most, and what is said before and after. Who looks after the schedule does this, once.

Who reads:

- **A synthetic voice**, one of those of the [announcements](#announcements). The sound is made some minutes before, so it is ready on time also on a small server.
- **You, from your phone.** Press **Read it yourself**: the news fill the screen in big letters, and you record while you read. Your voice goes on air at the next time, once. If somebody corrects or deletes a news item after you recorded, the recording is not used: the synthetic voice reads the new text, or you record again.
- With **Only a person**, when nobody has recorded nothing goes on air. Half an hour before, a message on Telegram reminds who uses the Studio and has connected it.

**From other sites** shows the headlines of the sites you trust: up to six addresses, the same kind as above. They are only offered: **nothing that comes from outside goes on air until somebody presses Add**, reads it, and saves it. Write it in your own words and say where it comes from: the words belong to whoever wrote them.

Good to know:

- A newscast waits for the end of the track. With **On the dot** it cuts it.
- With no news to read, nothing goes on air. The same when somebody is live, or when a show that lasts longer than a quarter of an hour is on: under the newscast you read what happened the last time.
- From the three dots you can send it on air at any moment, **Play it now** or **After this track**. **Hear how it sounds** is only for you.
- A station can have up to 200 news items at once, each of 600 characters, and a newscast reads up to 20.

## Automatic host

From version 1.7.0, in the **Announcements** page, **A voice talks between the tracks** gives the station a host for when nobody is there. It says what has played, what comes next, who asked for a track, the name of the station and the time.

- **Choose what it says** opens its choices: the voice, how many tracks apart, the hours and the days, and **Your own sentences**, one on each line. It says one at a time, in turn.
- **Over the beginning of the track** lets the last words go over the music that is starting.
- **Stop just before the singing starts**, from version 1.12.0, makes the last word come just before somebody sings, in the tracks where OpenRegia [knows that point](studio.md#talk-up-to-the-vocals). A long sentence starts before the track and ends over it, a short one ends earlier. Where nobody knows, the seconds above count as before. It is off to begin with.
- **Right now it would say** shows the words, and **Have it talk now** tries it on air.
- It stays quiet during live shows and next to jingles and announcements. The sentences change each time, and it speaks the language of its voice.
- With a [natural voice](#natural-voices) it says titles and names in their own language, and stresses the title that is coming.

News and host use the same voice as the announcements, so they need the extra container too.

## Jingle factory

From version 1.12.0, under **Programming > Jingle factory**, a sentence becomes a jingle: you write it, choose who says it, the music under the voice and a sound effect.

1. At the top of the page, write the **Tagline** of the station. It is the same one that is on your public page.
2. Press **New jingle** and write **What it says**. **Tagline** and **The name of the station**, under the text, add the words that can change.
3. Choose the voice, **How the voice sounds** (as it is, with an echo, in a big hall, deeper, like an old telephone), a **Sound effect** and, if you want, **Music under the voice**, from any of your tracks and from the second you like. The music goes down while the voice talks.
4. **Hear how it sounds**, and change what you don't like. Then press **Make the jingle**.
5. Say where it plays: by itself in a playlist, one every so many tracks, or on a [button in the Studio](studio.md#jingle-buttons).

**When the tagline changes**, press **Change the tagline**: all the jingles that say it are made again together, one after the other. Each one keeps its place in the playlists and on the buttons, and plays as it was until the new one is ready. If you change the tagline or the name of the station from **Settings**, nothing happens by itself: the page tells you how many jingles still say the old words, and **Make them again** does the rest. If you change your mind, the whole change [goes back with one button](undo.md).

Good to know:

- The voices are those of the [announcements](#announcements), so they need the extra container. Without it the jingles you already have keep playing, and new ones cannot be made.
- A jingle is a normal track of yours, in the folder `Jingles` of **Music**, as an MP3. It never plays as a song, even if a playlist takes all your music.
- The effects are made by OpenRegia, so nobody has rights on them. The music under the voice is yours to choose: use music you are allowed to play.
- A station can have up to 200, and each one can say up to 300 characters.

## Your voice between two songs

A DJ who cannot be there can still talk between one track and the next. In the **Queue**, or in a playlist played in order, press the microphone between two tracks: **Record a link**.

- **Hear how it ends** and **Hear how it starts** play the last seconds of the track before and the first of the one after, so you know what you are talking over.
- **Talk over the start of the next track** makes the music come in softly under your last words and rise while you finish.
- It works from the phone too.

In the queue your voice goes on air once, at that point. If that track has already played by the time you finish, the recording is not lost: you find it in **Music**. In a playlist it stays, and goes on air every time those two tracks play. It only fits in playlists played in order: in the others nobody knows what comes before.

## Listeners choose the next track

From version 1.7.0 people can vote for what plays next. Turn it on under **Settings > What listeners can do > Choose the next track**: every so many tracks, two, three or four songs appear on the public page, and the one with the most votes plays right after. Each person has one vote, and can change it.

- **They come from** decides which songs people can choose: all those that can be requested, or a single playlist. OpenRegia leaves out what has played a short while ago, and never offers the same artist twice if there is another.
- **Votes from the comments too**: whoever watches a [live video](live-video.md#comments-of-the-lives) votes by writing 1, 2, 3 or 4, on the platforms whose comments can be read.
- **Show the vote in the live video** puts the songs and their votes in the picture, everywhere.
- The vote closes about twenty seconds before the end of the track. If nobody votes the queue goes on as it was. During live shows, and on tracks shorter than about 50 seconds, there is no vote.

## Votes that count

Listeners can vote for the song on air, if you turn on the votes in the settings of the public page. **How much the votes count**, in the settings of the station, decides what happens next: with "Not at all" they are only a number, and with "A lot" the songs people like come back clearly sooner.

No song ever disappears, and none takes over: the limits on repeated songs and artists stay the same. The votes of the last six months count, and a couple of votes move very little, so one person alone cannot choose the music. The queue tells you when a song is there because people like it.
