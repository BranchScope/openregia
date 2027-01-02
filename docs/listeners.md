# What listeners can do

Besides listening, voting and asking for a track, whoever opens your public page can do the things on this page. Each one has its switch, almost all under **Settings > What listeners can do**. They arrived with version 1.8.0, except the requests, which have always been there.

![The public page during a quiz: the question, the three choices and the prize, under the player](img/listeners.webp)

| What | Where you turn it on | To begin with |
|---|---|---|
| [Song requests](#song-requests) | Settings | Off |
| [Going back](#going-back) | Settings | Off |
| [Listen together](#listen-together) | Settings | Off |
| [What song was that?](#what-song-was-that) | Settings | On |
| [My tracks](#my-tracks) | Settings | Off |
| [The listeners' room](#the-listeners-room) | Live shows > Listeners' room | Off |
| [Events](shows.md#events) | Audience > Events | When you add one |
| [Dedications](#dedications) | Settings, with the requests | Off |
| [Weekly chart](#weekly-chart) | Programming > Weekly chart | Off |
| [Listening test](#listening-test) | Programming > Listening test | Off |
| [Quizzes and prizes](#quizzes-and-prizes) | Live shows > Quizzes | When you ask a question |

The sound can also go to the speakers and the TV at home, and to Alexa: [Speakers, TVs and Alexa](speakers.md).

## Song requests

Somebody wants to hear a song? With **Request a track** they look for it on your public page and ask for it, with their name and a few words if they like.

**Nothing joins the queue by itself.** Since version 1.9.1 every request waits for your yes, in two places: under **Live shows > Messages and requests**, where the number next to the name of the page tells you that somebody asked, and in the **Studio**, next to the desk. **Approve** puts the track in the queue, **Reject** throws the request away. A request that nobody answers never goes on air, not even after a restart.

**Minimum wait** is the least time between the request and the track. **Don't repeat within** refuses a track that has just played. A person can have one request waiting at a time: if nobody answers it, after a day they can ask again.

## Going back

Somebody comes in halfway through an interview, or wants to hear a track again. With **Go back while listening** the player shows a line for the last minutes: drag it, or press the title of a track, and the sound starts again from there. **Back to live** returns to the present.

You choose how far back, up to one hour. The sound stays on your server only for that long, then it is overwritten: half an hour takes about 45 MB. Who listens to the past counts as a listener, like everybody else.

It is off to begin with, for a reason: the usual music licenses for a web radio are for listening live, and going back may not be covered. Ask your collecting society before you turn it on. A station that only talks has no such problem.

## Listen together

_From version 1.14.0._ The phone in the kitchen, the computer and the TV play the same instant, without an echo. Or two friends far apart hear the same note at the same moment while they talk on the phone.

Turn it on in **Settings > What listeners can do > Listen together**. It needs the automatic quality, in **Audio**, which is on to begin with. A **Listen together** button appears on the public page. Who presses it finds a play button, a QR code, a link and a code of six signs: every device that opens the same link, or types the same code, plays together. Nobody has to sign in.

- It is heard about seven seconds after the live moment, a little more if one of the devices has a slow network: everybody waits for the slowest, up to twenty seconds.
- Measured with two Chromium and one Firefox on three different lines (good; 1% of the packets lost; 2% lost, 90 ms and 1.5 Mbit/s): the two Chromium were within 4 ms, Firefox within 20 ms. Under 30 ms nobody hears an echo.
- Wireless speakers, TVs and sound bars often play later than they say, even a fifth of a second, and no page can know it. **Do you still hear an echo?** moves that device by 10 ms at a time, and remembers it.
- On a mobile network the way up can be slower than the way down: two devices on different networks can then be some tens of ms apart.
- On iPhone and iPad the page has to stay open and the screen on: the page asks the phone to keep it on. When the screen turns off, or another app comes forward, the sound may stop. We have not tried it on a real iPhone. The normal play button goes on with the screen off, as always.
- It does not go to a speaker through Chromecast or AirPlay from the page: those play when they want.
- Up to 100 devices for each link. Each one counts as a listener, as with the automatic quality.

## What song was that?

Under the last tracks on the public page there is a link, **What song was that?**. It opens a page for each day with everything that went on air and when, and a box where people write as they would say it:

- `yesterday around three`, `Saturday at half past nine`, `an hour ago`, `December 29 at 21:30`: the page opens at that moment and marks the track.
- anything else is looked for among titles and artists of the last three months.

It understands the language of the page. Nobody can listen again from here: it is only a list.

## My tracks

From version 1.13.0. With **My tracks**, in **Settings > What listeners can do**, a heart appears next to the track on air, next to the last tracks and in the page of each day. Whoever presses it finds that track again under **My tracks**, even a month later, without signing up. The link is under the last tracks and at the bottom of the page.

- **On another device**: in the list, **Show the private link** gives an address and a square to point the phone at. Whoever has the link sees the list and can change it, so it is not one to share. If the other device already has a list, the two can be put together.
- **What is kept**: the browser remembers the list and its key. Your server keeps the tracks and the day each one was chosen, and only a fingerprint of the key. There is no name, no email and no address of the connection, so neither you nor anybody else can tell whose list it is.
- **For how long**: until the person presses **Delete my tracks**, which takes the list off every device and out of your numbers. A list that nobody opens for two years is deleted by itself.
- Whoever clears the data of the browser, without having the link somewhere else, loses the list: nobody can give it back, because nobody knows whose it was.

A heart is not a vote: it changes nothing in what goes on air, unless you [make a playlist of them](statistics.md#hearts).

### Their year

From version 1.19.0. In December and January, **My tracks** tells each person their year with your station: the songs they kept, their artist, the month with the most hearts, the first one, and how long they listened, at what hour and on how many nights. They open it with **See your year**, and at the end there is a picture to share. The rest of the year a link at the bottom of [the story of the year](statistics.md#the-story-of-the-year) opens it, once you publish yours.

- The hearts come from their list. How long they listened is counted by **their own browser**, only while the radio is playing and only if they keep a list. That count never reaches your server, and you can't see it.
- It counts minute by minute, from the moment they have a list and your station has this version. Each device counts for itself, and who listens from an app or a speaker isn't counted.
- **Forget how long I listened** deletes the count, and so does **Delete my tracks**. The [privacy notice](privacy.md) says all this by itself.

## The listeners' room

From version 1.13.0. A chat next to the player: on a computer it stays beside the page, on a phone a button opens it over the page while the radio goes on. You turn it on under **Live shows > Listeners' room**, with **Turn on the listeners' room**.

**Nothing appears without your yes.** Every message waits under **Live shows > Listeners' room**, and in the **Studio** next to the desk, with two buttons: **Let it through** and **Reject**. Who wrote it sees that it waits, and is told if you refuse it. The number next to the name of the page says how many are waiting.

If you prefer, **When a message appears** can be **At once**. Then make sure that somebody is there: the page lists who can keep order.

### Who keeps order

Keeping order is a permission of its own, **Keep order in the listeners' room**, under **System > Users and roles**. Whoever has only that one sees the room and nothing else of the control panel, so you can give it to a listener you trust. Administrators have it already; to everybody else you have to give it, the managers of the station too.

**Open it on its own** shows the room alone, with big buttons: on a phone, add that page to the home screen. Next to each message a menu can:

- **mute** who wrote it for ten minutes, an hour or a day: they are told how long they have to wait;
- **ban** them for a day, a month or a year: everything they wrote disappears. If they come back with another nickname from the same connection, their messages wait for a yes even in a free room, and you are told. They are not shut out straight away, because a whole school or a whole telephone company can share one connection.

Above the messages there are **Stop the room**, when nobody can write any more except you, the wait between two messages of the same person, and **Empty the room**. What you write yourself appears at once, in the name of the station or in yours, with a label nobody else can have.

### What is accepted

- **Nicknames**: nobody can take the name of the station or of one of your DJs, not even written with other letters that look the same, nor one that somebody else is using.
- **Links** are refused, unless you turn on **Messages can have links**.
- **Words never accepted**: one on each line. A star at the end covers everything that begins that way. Letters apart, repeated or changed for a number don't get around it. It cannot know every trick, so it does not take the place of a person.
- A message has up to 300 letters. At most five of the same person can wait for a yes.

### What is kept, and for how long

There is no account. Your server keeps the nickname, the messages and two fingerprints, one of a key that only that browser knows and one of its connection, which is there to recognize who was banned. The address itself is never kept.

**Messages are deleted after** the time you choose, from one hour to 30 days, 24 hours to begin with. At the end they leave the page, and within ten minutes the database too, together with the nickname of who has not written since. They are not in the [backups](backups.md). A ban stays until its time is over.

Each person can delete one message of theirs, or everything with **Delete what I wrote**, also when the room is off.

A thousand people with the page open and ten messages a second take about 6% of one processor core and 35 MB of memory more than the radio alone, and the sound arrives as before: we measured it. A message is on everybody's page within a second.

## Dedications

Whoever asks for a track can add a few words. With **Dedications for everybody** they can be read by all while that track plays: at the top of the public page and in the [live video](live-video.md), with the name of whoever wrote them.

**Nothing appears without your yes.** Each one waits under **Live shows > Messages and requests** and in the **Studio**, with two buttons: **Show it to everybody** and **Keep it private**. Without an answer it stays private. The form tells people that their words may become public.

## Weekly chart

Votes, requests and plays of seven days become a chart, under **Programming > Weekly chart**. Turn it on, choose how many tracks and when it closes. You decide how many points a vote, a request and a play are worth: to begin with 3, 3 and 1. With plays at 0 only people decide, and a track you play often gets nothing for it.

- **On the page**: the last chart, with who goes up, who goes down and who is new. **How it stands now** is for you only.
- **On air**: with **Broadcast it as a show** the chart goes out as soon as it closes, from the last place to the first. If a DJ is live it waits up to two hours, then gives up. Afterwards the usual music goes on.
- **With a voice**: a synthetic voice can introduce each track and say where it was the week before. It needs the voices, which are turned on under **Programming > Announcements**.

A person has one vote for each track, however many times they press the button.

## Listening test

From version 1.12.0, before a track joins the rotation you can ask people what they think. They hear ten seconds of it on your public page and press **I like it** or **I don't like it**. You see the numbers, and you decide.

1. Open **Programming > Listening test** and press **Choose the tracks**. Up to 10 together.
2. OpenRegia listens to the whole track and takes ten seconds from the refrain: the piece that comes back with the same voice and the same words. If the lyrics with their times are there, it uses them too. It can be wrong, above all with a song that has no refrain. Hear the ten seconds, and choose others with **Change the ten seconds**, in the menu of the track. There, **Find the refrain** looks for it again. Before version 1.14.1 the ten seconds began where the singing starts.
3. Turn on **Show the test on the public page**.
4. When you have seen enough, press **Put it in a playlist** or **Leave it out**.

As long as a track is on this page it plays only where you put it: the playlists that fill by themselves, from a folder or with rules, leave it out. If you delete it from the page they take it again.

**How to read the votes.** With fewer than 10 votes the page says they are too few. Above that, it says what most people think only when the difference is large enough not to be chance, 95 times out of 100. Otherwise it says that it is too close to tell. Remember who votes: the people who visit your page and feel like answering, not all your listeners.

- **Ten seconds, and nothing more**: the page receives a separate file with only those ten seconds. The whole track has no public address, and the file does not say where it comes from.
- **One vote each**: for each track, one vote from each internet connection, which can be changed. People on the same connection, as in an office, count as one. OpenRegia asks no names, and keeps the single votes for 30 days after the end of a test, with a code in place of the address they came from.
- Nobody sees the numbers on the public page, so the first votes do not influence the others.
- If the radio was playing, it starts again after the ten seconds.

## Quizzes and prizes

Prepare the questions under **Live shows > Quizzes**, then ask one with a button there or in the **Studio**. The question appears on the public page and comes back every minute in the live video.

1. **How people answer**: they pick one of two to four choices, or write it. Accents, capital letters and small slips are forgiven: `beatels` is right, `1968` in place of `1969` is not.
2. **Who wins**: the first who guesses, or a name drawn among the right answers. The draw uses the random numbers meant for security, so nobody can foresee it.
3. **Where from**: the page, and if you want the [comments of your lives](live-video.md#comments-of-the-lives) too. There a comment with the right answer takes part by itself.

When it closes the winner appears on the page and in the video. If they don't show up, press **Draw another one**: whoever has already won stays out.

**Privacy.** Each person answers once. A phone number or an email is asked for only if you want it, only on the page, and only you see it. Names and contacts are deleted 30 days after the quiz closes.

**The law.** In many countries giving prizes to those who guess or are drawn is a prize contest, with rules of its own, even when the prize is small. OpenRegia doesn't know them: ask first.

## In your WordPress site

_From version 1.16.0._ If your site is made with WordPress, the station goes into its pages without copying any code.

1. In **Station > Public page**, under **On your site**, open **Is your site made with WordPress?** and press **Download the plugin**.
2. In WordPress, upload the file under Plugins > Add plugin > Upload plugin, and activate it.
3. In WordPress, under Settings > OpenRegia, write the address of the public page of your station. It is asked only once, and it says at once whether the station was found.
4. Edit a page, press +, and look for OpenRegia. A menu on the block chooses what it shows: the player, the player as a thin bar, the schedule of the week, the podcasts, the weekly chart, the events, the latest tracks or the song requests.

Each piece takes the color of the station, the language of the site, and the height it needs. A podcast opens in its place, and its episodes play without leaving the page. The other links open the page of the station in a new tab.

With an old theme, or another editor, write `[openregia show="player"]` where you want it. The other words are `bar`, `schedule`, `podcasts`, `chart`, `events`, `history` and `requests`. The page of the settings in WordPress has the whole list.

Without WordPress, the same pieces are in **On your site**, with the code to copy.

Good to know:

- It needs WordPress 6.9 or later and PHP 8.1 or later.
- The public page of the station must be on.
- If your site has the padlock (HTTPS), the address of the station must have it too: otherwise browsers do not show it. The plugin tells you.
- If you turned on **Only on the sites I choose**, add your site to the list. The plugin tells you this too.
- The browser of who visits the page connects to your station, and to nobody else. WordPress keeps nothing about them.
- The plugin does not update by itself: download the new one and upload it in the same way.
- If a player is playing and somebody moves to another page of your site, the sound stops. It is how WordPress pages work.
- Without HTTPS, a browser keeps few connections open at a time: put no more than four players or lists of latest tracks on the same page.

## On the sites of others

_From version 1.14.0._ A station can be put in any page: with the player you find in **Station > Public page**, under **On your site**, or with the address of its stream. That is often what you want. If instead somebody fills their own site with your station, you can choose who may.

**Station > Settings**, under **On the sites of others**, turn on **Only on the sites I choose**:

- **Sites that may**, one per line. `example.com` includes `www.example.com` and everything under it. This server and the site written in the settings of the station always may.
- **The sites that list the radios too** keeps TuneIn, Radio Garden and the other well-known directories working. It is on from the start.
- **What people hear on the others**: a text read by a synthetic voice, or a recording from your library. It plays again and again, and in place of your player there is a link to your page. It costs you little: 32 kbit/s, where a listener usually takes 128 or more, for 10 minutes at most, to 200 people at a time.
- **Sites where people heard the invitation** shows which ones they were since the last start. If one is a friend, press **Let it in** and save.

Apps, radios, smart speakers, cars, Chromecast and programs such as VLC go on as before. So do other radios that relay you.

What it cannot do:

- It believes the browser, which says from which page it comes. A page can ask the browser not to say it: then your stream plays there. Your player does not, because there the browser itself checks the list.
- Somebody who takes the stream with a program of their own, and sends it out again from their server, looks like any other listener. If you find out which address it is, block it under **Who can listen**.
- Some site builders show what you insert inside a page with another name. If a friend's site has the invitation, look in the list for the name to let in.
- For the few seconds of an update, or of a restart, nobody is checked.

## Get found

_From version 1.20.0._

People look for a radio station in an app or in the car, and those take their lists from a few directories. **Audience > Get found** says what each of them asks, with your answers ready to copy. OpenRegia sends nothing by itself: you open their form, paste the answers and send it.

**Your answers.** Write the city, the country, the languages and the genres once. The name and the website come from the settings of the station, the logo from the public page.

**The directories** are Radio Browser, TuneIn, Radio Garden, Streema with Simple Radio, myTuner, radio.net and iHeartRadio. For each one you find the address of its form, what it wants, and the logo already in the sizes it asks. When you have sent it, press **I have sent it** and the day stays there. Apple Music, Siri, Google and Android Auto have no form: the page says where they take the stations from.

**Is what they have right?** Radio Browser is open to everybody, and many apps read it. Press **Look in Radio Browser**: OpenRegia looks there for the name you wrote, and tells you if the address of the stream, the name, the logo or the website is old. It is one request, made when you press the button, and only the name leaves.

Nobody can change a station there by hand. With **Let the directories correct themselves** your stream also says its main address, its logo, its country and its languages, in a way that Radio Browser reads when it checks the stations: it puts them in place of what it has. If the address it knows does not work any more it cannot hear you: add the station again.

**In the cars.** A car radio starts from what it hears on FM or DAB. If your station is only on the internet, it does not find it by itself: in the car people hear you with an app of the directories, or with your page open on the phone.

- **The name and the titles** are already in your stream, and your page gives the title and the cover to the phone. With Bluetooth, many cars show them.
- **The file for the car radios** has the name, the logo and the addresses of the station, as RadioDNS and ETSI TS 102 818 ask. Turn it on if you are on FM or DAB too, and write the codes of your frequencies: the page gives you the names that cars look for, and the records to add to your domain. To register at radiodns.org costs nothing.
- **Your public page** tells the search engines the name, the logo, the languages, the genres and the track on air.

What to know:

- **Upload a large logo.** TuneIn wants 1200 × 1200 pixels. Logos uploaded before version 1.20.0 were kept at 600 at most: upload yours again.
- **The directories want MP3 or AAC.** The page gives the address of the first stream in one of these two formats.
- **We looked at what they ask on January 2, 2027.** We could not open the pages of radio.net and iHeartRadio, so for those two you find the answers that the others want.
- **The file for the cars was not tried in a real car**, only against the rules of its format.

## Easy to read

_From version 1.19.0._ Who sees little, has dyslexia or is bothered by what moves can have pages made for them: larger letters, strong contrast, a typeface made to be read, nothing that moves.

- **On the public page**: **Easy to read** is at the bottom, next to the language and the theme. Who uses the keyboard finds it before everything else, with the first press of Tab. The browser remembers it, for every page of your station.
- **In the control panel**: **My account > Profile**, under **Language and appearance**. Your account remembers it, on every device where you sign in. It is at the bottom of the sign-in page too.

| Choice | What it does |
|---|---|
| **Size of the text** | 125% or 150%, and everything around the words grows with them. In the panel it adds to the size of the control panel |
| **Typeface** | [Atkinson Hyperlegible](https://www.brailleinstitute.org/freefont/), of the Braille Institute, for who sees little, or [OpenDyslexic](https://opendyslexic.org) for who has dyslexia. Words all in capitals are written in small letters |
| **Strong contrast** | Black on white, or white on black with the dark theme. Borders, links and what is selected stand out |
| **Less movement** | Nothing slides, flashes or turns |

### What to know

- With the strong contrast the page leaves aside the theme, the colors and the CSS of the station, and keeps its parts in the order you chose. Your code for the public page goes on working.
- The typefaces are free, with the SIL Open Font License. They are on your server, and only who chooses one downloads it: about 20 to 65 KB.
- Atkinson Hyperlegible has no Cyrillic letters, so it is not offered in Russian and Ukrainian. Neither of the two is offered in Japanese and Chinese.
- Who has already asked their device for less movement gets it without choosing anything.
- The player on [other sites](#on-the-sites-of-others) doesn't know what was chosen on your page: browsers keep the two apart.
- The pictures and the video don't change.
