# Shows, alerts and guests

A show puts together the playlists and the DJs that make it, and gives them a page that people can follow. Guests come in from their own phone or computer, with a link.

## Shows

Everything is under **Shows**. Press **New show**, give it a name and choose its playlists and DJs: the times come from their schedule, so there is nothing to write twice. Then add a picture, a few words and the hosts.

The public page lists the shows and says which one is on air. Each show has its own page with hosts, times and the episodes to hear again. In the [theme editor](themes.md) the block is called **Shows**.

### Seasons and breaks

_From version 1.20.0._ **Shows**, then **Edit** on the show, and open **Seasons and breaks**. It is off until you use it.

- **Take a break** writes the two dates to fill in: the last day before the break, and the day when it starts again. Between the two the times of the show are free: the usual music plays, or the playlist you choose in **During the break**. Nothing else has to be turned off, and on the day of the return everything is as it was before.
- During the break, the page of the show, the schedule for the public and your own schedule say when it starts again. If the date isn't decided yet, leave only the last day: they say that the show is on a break.
- Whoever follows the show gets a notification on the day it starts again, at 9 in the morning, or at 7 the evening before when the show is in the morning.
- **Add a season** is for the numbers. Each live show gets the next number when it ends, in its season: **Season 2, episode 14**. The number is next to the recording, goes with it into the podcast, and reaches the podcast apps. If yours has already begun, write the **Number of its first episode**. The pencil beside a recording puts a number right.

A playlist or a DJ that is also in another show goes on during the break, because that show needs it. A live of less than five minutes counts as a test and gets no number. Who comes back within three hours is still in the same episode. Episodes that you upload by hand in **Podcasts** get the number you write there. The numbers start from now: the recordings of before stay without one, unless you write it.

If a [special period](clock.md#special-periods) that begins during the break turns the show on, the period wins.

### Recordings that become episodes

If the recording of live shows is on, in the **Audio** page, every recording of the DJs of a show appears next to it. **Publish as an episode** puts it in a podcast, which OpenRegia creates the first time. A recording without a show has the same button under **DJs and recordings**: there you choose the podcast, or write the name of a new one. It can also happen by itself, with **Publish every recording by itself**. If you like, OpenRegia [cleans up their sound](going-live.md#recordings-that-sound-good-by-themselves) first.

That option is off to begin with: to let people hear a recording again, the music inside usually needs a license that a web radio does not have. A show where people only talk has no such problem.

### Editing a recording from its words

From version 1.8.0. Under **DJs and recordings**, next to the recording, or in the recordings of a show, press **Edit from the words**: the server writes down what is said, then you work on the text as in a letter. Drag over a sentence, take it out, and it disappears from the sound too.

![Editing from the words: the text of a show, with every "um" crossed out, and the length of the edited copy on the side](img/words.webp)

- **All at once** takes out the songs, shortens the pauses or removes the "um". Every cut has a soft edge, so it doesn't click.
- A double click on a word plays from there. What you take out is only crossed out until you press **Make the copy**.
- **The recording stays as it is**: you get a second file, that you can download or put in the episode, even one that is already published.

The words come from the same system as the short videos, on your server. Songs are recognized as such, but their edges are not always exact to the instant: listen to the passages before you publish.

### Searching what was said

"When did we talk about the festival?" From version 1.13.0, **DJs and recordings > Search the words**, or the same button in **Podcasts**, looks for it in everything that was said in your recordings and in your episodes. Next to each sentence, the round button plays it from that second. **Open it there** takes you to the recording in **Edit from the words**, with that sentence already chosen, or to the page of the episode.

- Write some words, or a whole question. Accents and capitals don't matter, and the beginning of a word is enough, from four letters on. The words can be in sentences that follow each other, within twenty seconds.
- **Between quotation marks** the words have to be exactly those, one after the other: `"the old harbor"`.
- In a question of four words or more only the rare ones count, because "when" and "about" are everywhere. If no place has all the words, some are left out. In both cases the page says which ones.
- An episode made from a recording has the same words, without what you took out. If you delete the recording, the episode keeps them.

A search finds only what has been written down. **The words to search in** says how many recordings and episodes have no words yet: **Write them all** does it in one go, one at a time, when nobody is live and the processor is free. You can stop it, and it goes on by itself after a restart. **Write the words of the new ones too** does the same after every show; it is off to begin with. The words of a single episode are in its menu, in **Podcasts**, under **Chapters and words**.

What it cannot do: it knows the words, not their meaning. If you look for "concert" it doesn't find "gig". It also finds what the server understood, and a name can be written in another way: try with a piece of it, or with a word nearby. **More accurate** makes fewer mistakes than **Faster**, and takes about three times as long.

The words stay on your server, in the folder of the program, and every backup has them. They go away with the recording or the episode.

### Chapters of an episode

From version 1.13.0, **Podcasts**, open the podcast, then **Chapters and words** in the menu of an episode. Chapters let people go straight to the part they care about. You can write them in two ways, also together:

- **By hand**: play the episode, and where a new subject begins press the button **Add a chapter at 3:20** (the minute is the one you are hearing), then write its title. You can correct the minute, and the chapters put themselves in order.
- **From the words**: if the words of the episode have been written, **Propose them from the words** divides it where the subject changes, and suggests a title and a description too. **Fewer** and **More** try again. Nothing is published until you press **Save and publish**.

The chapters come out on your public page, where each one is a button, in the player, which says which one you are in, and in the apps for podcasts. Those read them in one of three places, and OpenRegia fills all three: the feed (`podcast:chapters`), the MP3 itself, and, for the apps that know neither, a list of times at the end of the description. If you already wrote some times there, like 12:30, the list is not added. Only an MP3 can carry them inside: with the other formats they are in the feed and on the page. Your file on the server is never changed.

If you take other pieces out of the recording and update the episode, the chapters move with their words.

**How good is the proposal?** OpenRegia doesn't understand what is said, and doesn't ask anyone outside. It looks at which words come back: where they change, above all after a pause or a song, a chapter begins, and the words said there more than anywhere else become its title. We tried it on 219 pieces of our own guides, in English and in Italian, glued six at a time as if they were episodes, with one wrong word in every seven sentences. It found 94 to 97 changes of subject out of 100 within thirty seconds, and 87 to 91 of 100 that it proposed were right. Titles are the weak part: about one in three had a word of the real title, and the others say what is talked about in a clumsy way. Those are written texts, though, with clear subjects: in a chat among friends, which jumps back and forth, expect worse. It knows the common words of English, Italian, Spanish, French, German and Portuguese. In other languages the titles are poorer, and in Chinese and Japanese you get only the minutes.

### Short videos for social media

Under **DJs and recordings**, next to the recording, or in the recordings of a show, press **Short videos**. OpenRegia listens to the recording, writes down what was said and suggests the best moments. Pick one, or choose the first and the last sentence yourself, and press **Make the video**: you get a vertical or horizontal video with the words lighting up as they are spoken, ready for Reels, TikTok and Shorts.

- **The words are recognized on your server.** The recording is not sent to anyone. The first time OpenRegia downloads what it needs to listen: 60 MB for **Faster**, 190 MB for **More accurate**.
- It works with the lowest priority, so the radio comes first. An hour of show takes some minutes on a good server, and much longer on a small one.
- It understands about a hundred languages, and finds out by itself which one it is. Proper names sometimes come out wrong: listen to the piece before you share it.
- The suggestions leave out the parts with music, because platforms often block music that is not yours. **Show the parts with music too** puts them back, and then the choice is yours.
- Videos stay when you delete the recording.

## Shows in common with other radios

From version 1.8.0 two stations with OpenRegia can broadcast the same show at the same time, wherever their servers are.

1. Whoever makes the show opens **Shows**, presses **Share a show** and sends the link to the other station.
2. The other station presses **Add a show of another station** and pastes it.

That's all. Times, name and later changes arrive by themselves, and the show appears in the schedule of both.

- **It moves over when the show really begins.** From half a minute before, the other station asks every two seconds whether the show has started, and only then takes its sound. If the host is late, its own music goes on until they arrive. If the show runs over, it stays, for up to a quarter of an hour.
- **It is about eight seconds behind**, a reserve that covers the small hiccups of the line. The change takes this into account, so nobody hears what the first station had on before, nor what comes after.
- **If the line drops for longer**, the music of the second station covers the hole, and the show comes back as soon as it can.
- The titles come from the first station, and the history says where each track came from.
- The first station sees who takes its show and how many people are hearing it there. **Stop sharing** ends it at once.

A DJ who goes live on the second station always comes first. Each station needs its own rights for what goes on air, also when it comes from somebody else. Reports for collecting societies include these tracks.

The link is a key: whoever has it can broadcast that show, and nothing else. Make one for each station, so that you can take back just one. The first server has to be reachable from the internet at the address written in **System > Settings**.

## Posters

Before a show begins OpenRegia draws a picture with its name, day, time and hosts, in the colors of your public page, and hands it to the services you connected: Telegram, Discord, Slack, Mastodon, Bluesky, email and ntfy.

1. Under **Integrations > Notifications** open the service and tick **A show is about to start**.
2. In the show choose how long before under **Announce it with a poster**. The usual choice is half an hour; **Don't announce it** leaves that show out.

**Poster**, in the menu of the show, gives you the same picture, to download and post where you like. From version 1.18.0 it comes in five sizes, you can correct it, and episodes, events and guests have one too: see [Posters and posts](posts.md).

## Alerts on the phone

Whoever opens the page of a show can press **Tell me when it starts**. When the show begins, the phone or the computer shows a notification, even with the browser closed. There is no account and no email: OpenRegia keeps only the address that the browser gives it for this.

- It needs HTTPS.
- **On iPhone and iPad** the page has to be on the Home Screen first: Share, then Add to Home Screen. Apple allows notifications only there.
- Alerts pass through the service of whoever makes the browser, such as Apple, Google or Mozilla. They are encrypted: that service does not read them.

## Events

From version 1.13.0, nights, concerts and special shows have a page of their own. People say they will be there, add the event to the calendar of their phone and ask for a reminder, all without signing up.

Go to **Audience > Events** and press **New event**. It needs a title, a start and an end. Everything else is up to you: place and address, a few words, a picture, and the **Link for the tickets**, which opens the site that sells them. OpenRegia never handles money.

Events appear on the public page from the nearest. In a theme of your own, drag the **Events** block where you want it; without the block they stay above all the others. When an event is over it leaves the page by itself, and you find it under **Past events**, ready for **Duplicate**. Its own page stays and says that it is over, because people may have shared the link. Whoever manages the podcasts and the shows manages the events too.

### On air

Turn on **It goes on air** and the event is also in the schedule, on your page and under **Programming > Schedule**. With **Who is live** it becomes a shift of that DJ: they see it on their page, get the usual reminder, and can go live at that time even if they are only allowed in at their own times. Changing or deleting the event changes the shift too. Choosing the DJ takes the permission to manage DJs.

It does not change what the playlists play: if nobody goes live, the radio goes on as usual. An event on air lasts less than 24 hours.

### Who will be there, the calendar and the reminder

- **I'll be there** counts people with one tap, and another tap takes it back. The page shows how many they are. Nobody knows who, not even you. Without an account nobody can be sure that each one is a different person: take the number as an idea, not as a guest list. One connection can add 30 in an hour.
- **Add to the calendar** gives a file that the calendars of phones and computers open. If you change the time later, the calendar of who already added it does not know.
- **Remind me** sends one notification, as long before as you choose in **Reminder on the phone**. It asks for the same things as the [alerts](#alerts-on-the-phone): HTTPS, and the Home Screen on iPhone and iPad.
- If you mark the event as **canceled**, it stays on the page with that word, and people who asked for the reminder are told as soon as you save. From version 1.13.1 they are also told when you change the day, the time or the place. Deleting it tells nobody.

### What is kept, and for how long

For **I'll be there** OpenRegia keeps a random key, known only to the browser that pressed it, and the time. Seven days after the event the keys are deleted and only the number stays. For the reminder it keeps the address that the browser gives for notifications, and forgets it when the event is over: until then you may still cancel it, and they have to know. To have their own deleted, people press the same button again. If you delete an event and put it back, who had pressed the two buttons does not come back.

### Search engines

The page of each event describes itself in the way search engines understand (schema.org), with day, place, picture and tickets, so it can appear among the events of a town. Whether and when it does is up to them.

## The weekly letter

_From version 1.16.0._ Whoever wants it leaves an email on your public page, and once a week receives what is new: the chart, the new episodes, the shows of the next seven days and the coming events. It is under **Audience > Weekly letter**, for those who can change the station's profile. It is off until you turn it on.

It needs an email server and the public address of OpenRegia, both under **System > Settings**.

1. Turn on **Write a letter every week**, then choose the day, the time and what is in it.
2. If you like, write a few words with which every letter begins.
3. Save. At the bottom of your public page there is now a box to ask for it.

The letter is written the day before it leaves, in the language of OpenRegia, and those who have the [bot of the remote control](remote-control.md) get a message. Read it, press **Correct it** to change the words or take something out, then **Yes, send it**. From the menu beside it you can send it to yourself first, send it at once, or skip this week. With **It leaves by itself**, it leaves at its time even if nobody says anything.

With nothing new to tell, no letter is written that week.

### Who receives it

Only who confirms. Who leaves an address gets a message with a link, and has to say yes on the page that opens. Without a yes within seven days, the address is deleted.

Every letter has a link to stop it, and the button that many mail programs show beside the sender works too. Who stops is deleted at once. They can always do it, also after you turn the letter off.

You find the addresses under **Who receives it**, and you can download them. Those who can't change the station's profile don't see them. They were given for this letter: don't use them for anything else.

### When an address doesn't work

- If the mail server says that the address doesn't exist, it is set aside at once. Who it belongs to can ask for the letter again.
- If it says no for another reason, OpenRegia tries again after 15 minutes, one hour and four hours. After three letters in a row it sets the address aside.
- If it refuses everybody, or can't be reached, nobody is set aside. The page says why, and the letter tries to leave for two days.

### What to know

- Letters leave one by one, 20 a minute unless you choose otherwise: for 1,000 people it takes 50 minutes. Your mail server may have a limit for each hour or day: ask your provider.
- OpenRegia only knows what the mail server answers while it takes the letter. If an address is refused later, the notice arrives in the mailbox of the sender, and you remove the address by hand.
- Whether letters end up among the unwanted ones depends on your domain and your mail server (SPF, DKIM and DMARC).
- It doesn't count who opens the letter or what they press, so it can't tell you.
- If the server stops while a letter is leaving, it goes on from there. Nobody receives it twice, and at most one person misses it.

## Alarm clock

From version 1.7.0, **Alarm clock** on the public page wakes people up with your station. They choose the time and the days, up to five alarms. At that time an alert arrives, and touching it starts the radio, with a large button in case the phone asks for one more touch.

- A phone does not let a page make noise by itself: the sound that wakes people is the one of the alert, so its volume should be up. It is a pleasant way to start the day, not something to trust for a train.
- It asks for the same things as the alerts above: HTTPS, and the Home Screen on iPhone and iPad.
- Next to it, **Sleep timer** turns the radio off by itself at night.

## Guests of a live show

In the **Studio**, under **The call with your guests**, press **Invite a guest** and send the link. Whoever opens it writes a name, allows the microphone and is in the studio with you, with nothing to install. DJs without an account can invite guests from their own page too.

Everybody in the call has a card, and yours is the first one. It shows their camera and how loud they are, and says whether listeners hear them.

- Guests hear the show and you. Listeners hear a guest only after you press **Put on air**. With two guests or more, one button does it for everybody.
- There are up to six guests at a time. Each one has a volume.
- **In the video** and **Not in the video** decide who is seen, without changing who is heard.
- The arrows change the order of the guests, on the page and in the video. The cross removes somebody from the call.
- **Talk to guests even with the microphone closed** lets you agree on things while a track plays.
- The link works for the whole show, and again if you close the page and come back. **Make a new link** leaves out everyone who had the old one.
- Headphones make a difference: without them the browser of the guest removes the echo, and some of the voice goes with it.

### Microphones that balance themselves

_From version 1.15.0._ With four people in four rooms, listeners hear the noise of all four, even when one person talks. Turn on **Microphones that balance themselves**, in the **Studio**, under **The call with your guests**: the voice of whoever talks stays clear, and the others go down by themselves. The sum is always that of one open microphone. Nobody has to open and close the microphones during the talk.

It is off until you turn it on. Then this browser remembers it, and it works each time there are two guests or more. With one guest, or none, the sound goes as it always did.

We measured it with four voices in four rooms, each with its own noise:

- while one person talks, the noise of the other rooms goes down by 29 dB or more. Listeners are left with the noise of the room of the person who talks;
- when nobody talks, the noise of the four rooms together goes down by 6 dB;
- the voice of the person who talks does not change, and neither do its first 50 thousandths of a second. The noise moves by less than 2 dB, nearly as it does with all the microphones open;
- when two people talk together, each one goes down by 3 dB, so that together they are as loud as one.

To do it, the voices go on air 11 thousandths of a second later. What to know:

- It only changes what listeners hear. Guests hear each other as before, and the [voices one by one](going-live.md#the-voices-one-by-one) are recorded as they are.
- It does not take away the noise of the room of the person who talks. For your microphone there is [Remove the background noise](studio.md#how-your-voice-sounds).
- Somebody who plays an instrument softly while another person talks goes down, as if it were noise. For a song, turn it off.
- If someone breaks in while another person talks, and their first letter is very soft, that letter goes down for some hundredths of a second. The voice of the other person covers it anyway.

### What may be done with the recording

From version 1.13.0. A guest who comes in to talk live may not want to be in a podcast forever. **DJs and recordings > Consent of the guests** asks them first. It is off to begin with.

Turn on **Ask before they come in**, choose what to ask about (broadcasting the recording again, a podcast, short videos), and press **Save**. Leave out what you never do. From then on, whoever opens your invitation reads a text in their own language and says yes or no to each question. No answer is chosen for them, and without all the answers nobody comes in. A no is fine: they come in all the same. Going live is not a question, because it is what they come in for, and the button says so.

- **The text can be yours**, in as many languages as you like. Who reads in a language where you wrote nothing finds your English text, if there is one, or the usual one of OpenRegia. The usual text is in English and Italian for now.
- **While you are live**, the card of each guest says what they said no to.
- **Before you publish**, the recording shows who said no and to what: in the list, in the window where you publish it, in **Edit from the words**, where you can take out what they say, and in **Short videos**. It is a warning: the choice stays yours. Only **Publish every recording by itself** stops, when a guest said no to the podcast or was not asked.
- **On the phone** there is no page to read. Callers come in, and count as not asked until you ask them out loud and write the answer with **Write their answer**. For who is in the studio in person there is **Write an answer**.

**Answers** keeps who answered, when, how, the text they read, the shows they were in, and the episodes and short videos made from them. **Download CSV** saves it all in a file. Nobody at the radio can turn a no into a yes: only the guest, by answering again.

**When a guest changes their mind.** Once inside, they find a link to a page of their own, where they can read their answer and withdraw it, all of it or one part. Who has lost it can write to you, and you withdraw it for them. The recording shows it at once, and if you have [the bot on Telegram](remote-control.md) it tells you. What is already online stays there until you take it down.

**What is kept**: the name they wrote, the time, the language, the text and the answers. No address, no email, and for who calls, not the number. It stays until you delete it, also when the recording is gone, because the episode may still be out. If somebody asks you to forget them, **Delete** does it at once and for good, except for the copies in your [backups](backups.md), which go away with them.

This helps you to ask and to remember. It is not legal advice: the usual text may not be enough for your country or for what you do, and for minors you need their parents.

### How the voices travel

From version 1.10.0 every guest has one line, with your server, which passes the voices and the cameras on without opening them. A guest sends their voice once, however many you are, so six guests ask no more of a phone than one. The server spends as much bandwidth as the voices and the cameras take, and almost no processor.

**If a guest drops, they keep their place.** They come back by themselves as the same person, with the same name and volume, and on air if they were. Whoever does not come back within 25 seconds leaves the call.

The line goes through port 8000, over UDP or TCP, whichever the network lets through. If it does not work, because that port is closed for example, the browsers talk directly with each other, and if they cannot do that either, the voice passes through the connection of the page. All of it happens by itself. In this last case it arrives a little later, and the camera of that guest stays off. To give the line its best, [open the port for UDP too](going-live.md#from-obs-and-other-video-programs).

If you already have a relay such as [coturn](https://github.com/coturn/coturn), write its address under **System > Settings > Guests of the live shows**. The browsers use it when they talk directly with each other.

To find each other, the browsers ask an outside server for their own address on the internet. It is the one of Cloudflare unless you write another, or `none` to do without. No sound goes through it.

## Cameras

If a [live video](live-video.md) is on, whoever hosts the show can be in it. Start the show in the **Studio**, then press **Turn on the camera**.

- **When somebody talks**, the usual choice, shows you while you speak and goes back to the covers when the music returns. You can also choose **Always** or **Never**.
- Guests turn on their own camera from their page. They are in the video, with their name, while they are on air, even if your camera is off.

### Where the cameras go

**Cameras in the video**, in the **Studio**, shows the live video as people see it, before you go live too. Look at it as **Horizontal** or **Vertical**, and choose what happens in it: right now, nobody talks, just you, you and a guest, you and three guests. A silhouette stands in for whoever has no camera on.

Then choose where they go:

- **Large**, the usual choice: the cameras take the whole picture, side by side, and the title of the track stays in a corner. In a vertical video they take a band across it.
- **In place of the cover**: the rest of the video stays as it is, with the title and the lyrics.
- **In a corner**, small, in the one you choose.
- **Where you drag them**: move each one with the mouse or a finger, and pull its corner to make it larger. From the keyboard, the arrows move it, faster with Shift, and + and - change its size. Horizontal and vertical are arranged separately.

Except for **Large**, you also choose the shape: wide, square or upright. You can change everything during the show, and the video follows a few seconds later. The browser remembers your choices.

### Lips, phones and bandwidth

You are in the video a few seconds after you turn the camera on. The voice and the picture reach the server by different roads, so at first the delay is estimated. OpenRegia then listens to your voice and puts lips and sound in step: say a few words at the beginning.

**From a phone** you choose between the **Front** and the **Back** camera, and the phone should lie on its side, because the video is wide. A browser on a phone opens one camera at a time: for a second angle, add another phone: see [Several cameras](cameras.md).

Even a few words are seen from the first to the last: the video runs some seconds behind you, so the camera stays in it until it has shown everything you filmed.

The cameras are seen on the platforms, in the [Telegram calls](calls.md) with video and on your own page. If the video of the page is drawn by the device of whoever watches, only the camera travels, at about 2 Mbit/s for each person and only while it is on: 100 people are about 200 Mbit/s. The server encodes it once for everybody. The few browsers that cannot show it that way watch the video of your server in those minutes.

## If the connection drops

From version 1.7.1 the show does not end with the line. The **Studio** says so and connects again by itself, for up to two minutes, with the title and the clock you had. Meanwhile people hear the music of the station. When the line is too slow for the sound, the Studio halves its quality instead of leaving holes.

The page has to stay open. If it closes, press **Go live** again.

If your computer is on two networks, the show can leave by both: see [Two networks at once](two-networks.md).

## After the live show

When you finish, the track that you interrupted goes on from where it was. If you prefer a new one, turn off **Afterwards, the interrupted track goes on** in the **Studio**, before or during the show. The usual choice of the station, which is also the one for the DJs with their own program, is under **Audio > Live shows and delay > When the live show ends**.

After ten minutes of live show a new track starts anyway: nobody remembers the old one.

## Your voice in the Studio

Jingle buttons, the sound of your voice, the voice messages of the listeners and the shifts of the DJs are in [The studio](studio.md).

- The voice always comes out in the center, even from a microphone that fills only the left side, as those of iPhones do.
- **Bring my voice to the right volume by itself** raises a voice that arrives too low. It is on to begin with on phones and tablets, which record very quietly, and off on computers.
- The title you write before going live is shown as soon as the show begins.
