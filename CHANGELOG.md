# Changelog

Every version of OpenRegia, newest first. The same news is on [t.me/openregia](https://t.me/openregia) and in the [releases](https://github.com/BranchScope/openregia/releases).

## 1.20.1

**Telegram calls that hold when the server is busy, and shows that survive a restart**

- 📞 [Telegram calls](docs/calls.md#the-sound-of-a-telegram-call) no longer stutter when the server is busy, for example while many songs are being uploaded. Before, pieces of the sound were lost; in our tests they no longer are
- 🎚️ Each Telegram call now has its own quality of the sound: **Best**, **Balanced** or **Light**, next to the one of the video. You change it without leaving the call. In **Integrations > Calls**
- 📢 [Uploading many songs](docs/control-panel.md#music) in a row no longer makes announcements arrive late or get skipped. The songs are in the library at once; measuring many of them takes longer than before, two or three times on a server with 8 processors
- 🎙️ Whoever [goes live from the browser](docs/going-live.md#from-your-phone-on-a-line-that-comes-and-goes) on a line that drops is heard about 3 seconds sooner: in our test, after 4.6 seconds instead of 7.8
- 🔄 A show that begins [while the server restarts](docs/going-live.md#if-the-server-restarts-while-you-go-live) is no longer refused: OBS and the other programs wait, then go on air. A show from the browser that is cut at once stays in the list, with its recording
- 🎵 On small servers, an update no longer leaves holes in the automatic quality, and whoever listens in Opus no longer hears a click when it begins
- 🎧 [Cues from the control room](docs/studio.md#the-directors-headset): while somebody is on air, only they can answer. The others read who can. Before, another DJ with the page open could answer in their place
- 🔑 [Putting a change back](docs/undo.md#later) no longer gives anybody a permission that you could not give by hand
- 🤝 [Two yeses](docs/upkeep.md#two-yeses): whoever takes the permission away from the only other person waits 7 days before going on alone, and a request already answered stays answered. To turn the rule off takes the yes of somebody who could give it. If you get stuck, `./openregia.sh one-yes` on the server still gets you out
- 📊 [Live transmission data](docs/sound.md#what-is-going-out-right-now), the button with the sound wave at the top, shows the sound that really goes into the Telegram calls
- 🔁 With this update the calls leave and come back by themselves, once

## 1.20.0

**The complete control room: direct a show from far away, a week that stands by itself, the station outside the studio, and the past of before**

All fifteen ideas planned for this version are here. They are off, or out of the way, until you use them.

**In the studio, even from far away**

- 🎧 [The director's headset](docs/studio.md#the-directors-headset): somebody of the team follows the show from another computer or from a phone, and talks in the ears of the host. Nothing goes on air. There are ready-made cues too: wrap up, thirty seconds, guest on the line. In **Live shows > Direct a show**
- 🎛️ [Your buttons](docs/studio.md#your-buttons): a MIDI keyboard, a pedal, a pad with keys or any key of the keyboard commands the desk. Press it, choose what it does, done. In **Live shows > Studio**
- 🤝 [Change hosts without a gap](docs/studio.md#change-hosts-without-a-gap): who comes next is ready at their own desk, hears the one on air and sees how long is left. The line passes in an instant, by hand or at the time of the schedule. In **Live shows > Studio**
- 🎤 [The audience in the room](docs/studio.md#the-audience-in-the-room): a code on the screen of the venue. Who is there votes, applauds and writes from their phone, and it shows live. Messages go on the screen only after your yes. In **Live shows > Audience in the room**

**A schedule that stands by itself**

- 🧩 [A week in ten minutes](docs/clock.md#a-week-in-ten-minutes): answer a few questions, and playlists, hours and clocks are ready, made from your music. You correct them and hear how they go, and only then they go on air. In **Programming > Schedule > A week in ten minutes**
- 🛟 [If the host isn't there](docs/studio.md#if-the-host-isnt-there): after the minutes you say, a playlist, a rerun or a show in pieces goes on air. When the host arrives, they take its place. In **Live shows > DJs and recordings**
- 📆 [Seasons and breaks](docs/shows.md#seasons-and-breaks): numbered episodes, a summer break with the day of the return, and a notification for who follows the show. In **Programming > Shows**
- 📓 [The log of the shift](docs/studio.md#the-log-of-the-shift): at the end of a live show a sheet is already written with what went on air, who wrote and what broke. Add two lines for who comes next. In **Live shows > The team's board**

**The station away from home**

- 🏪 [A shop, a bar, a waiting room](docs/speakers.md#a-shop-a-bar-a-waiting-room): a page for the tablet on the shelf, with announcements heard only there. You see which places are playing, and hear of it when one goes silent. In **Audience > Shops and places**
- 🧭 [Get found](docs/listeners.md#get-found): what each directory of stations asks, ready to copy, and a look at what Radio Browser, which many apps read, has about you. With the file for the radios in cars. In **Audience > Get found**
- 🔊 [How it sounds to them](docs/sound.md#how-it-sounds-to-them): hear your station from a phone, a car, cheap earbuds or the ceiling of a shop, and read what is lost. In **Audio > By ear**

**The things that stay**

- 📼 [Old recordings](docs/memory.md#old-recordings): add the tapes of thirty years ago. The sound is mended, talk is told from music and written down, the dates are looked for, and the pieces are proposed to you. In **Audience > Old recordings**
- 🏛️ [Open archive](docs/memory.md#open-archive): the pieces you choose, for everybody, year by year, with pictures and who was there. The music stays out. In **Audience > Open archive**
- 🔑 [Permissions with an end](docs/upkeep.md#permissions-with-an-end): somebody comes in only for the weekend, and then the door closes by itself. In **System > Users and roles**. What can't be taken back can need a second yes: in **System > Two yeses**
- 📣 [A page that says how the station is doing](docs/upkeep.md#a-page-that-says-how-the-station-is-doing): what works, what stopped and when it comes back, so that nobody has to ask you. In **Station > Status page**

**Put right**

- 🎄 In a [special period](docs/clock.md#special-periods) its own music is also what people vote for, what plays when everything else fails and what covers a live show. Before, those three went on with the usual music
- 🔁 With the rotation by age turned on, a playlist that is off for the rest of the year now plays during its special period. Before, there was nothing to play
- ⏹️ A show in pieces or an installment that is over no longer starts again until the end of a special period that kept it on air
- 🎬 A live video that begins while a film is on shows the film at once
- 🔔 If the sound engine started again during a silence, the alarm of the next silence never came, and the check-up went on saying that the station was silent. Both are right now
- 🖼️ The logo of a station is kept up to 1200 pixels, as the directories ask. Before it was 600: if yours was larger, upload it again

## 1.19.1

**What a restored backup was missing, and special periods that forget nothing**

- 💾 Every [backup](docs/backups.md) now has the emergency track, the sound at the beginning of each stream and the news read by a person. They were left out, and so they were also missing from a standby server. If you restored a backup in the past, check that they are still there
- 💶 Of a [Stripe subscription](docs/goals.md) every payment counts for your goal, not only the first. Add the event `invoice.paid` to the webhook at Stripe: the window with the instructions says where
- 🎄 In a [special period](docs/clock.md#special-periods) that stops the usual music, shows [in installments](docs/playlists.md#in-installments) still go on air on their day, and the page writes the right dates
- 🩺 The check-up says in time that a special period will leave hours without music. It no longer reports a hole for a period that is about to end
- 📄 The settings in a file carry a special period with its theme, also to a station that doesn't have that theme
- ⚖️ An experiment with the music leaves out the hours that a special period took for itself, when neither of the two was on air
- 👁 If the computer that [listens from outside](docs/notifications.md#an-eye-from-outside) has been off for a day, you get one message. Before, nobody was listening any more and nobody said it
- 🔕 After a restart, the notice that few people are listening doesn't arrive a second time
- 🪶 Four background works ran twice at the same moment, and on servers with little memory they didn't wait for their turn. Now each runs once

## 1.19.0

**Made to measure: each person, each station and each season has its own**

All ten ideas planned for this version are here. What you have stays where it is, until somebody chooses something else.

**The control panel**

- 🧭 [Your control panel](docs/control-panel.md#your-control-panel): choose which blocks you see when you come in, and in which order, and hide the pages you don't use. It counts only for your account. At the end of the menu, **Choose what you see**
- ⌨️ [Search and do](docs/control-panel.md#search-and-do): one box for tracks, people, playlists, pages and settings. It also does things: write "skip", press Enter and say yes. **Search**, at the top of the menu, or Ctrl+K
- 💡 [The guide next to you](docs/control-panel.md#the-guide-next-to-you): every page opens its own explanation beside it, also without internet, and you ask in your own words. For who begins there is a tour of five minutes. The question mark at the top, or F1
- 👥 [Two on the same page](docs/control-panel.md#two-on-the-same-page): you see who else is working on the same playlist, rundown, clock or show, what they do arrives by itself, and nobody erases the work of the other

**The station**

- 🎄 [Special periods](docs/clock.md#special-periods): prepare the programming of Christmas or of a festival now. It begins on the day you choose and, once it is over, everything is as it was before. In **Programming > Schedule > Special periods**
- 📋 [Templates](docs/backups.md#templates): a show, a clock, a playlist or a theme that works goes to another station, or stays ready for the next one. In **Station > Templates**
- 🎸 [Mail from the artists](docs/artists.md): who makes music sends you their tracks from a page of yours, and states that they own the rights. You hear them in a row and decide with two buttons. In **Programming > From the artists**
- 🔔 [Notifications without Telegram](docs/notifications.md#on-your-phone-without-an-app-and-without-telegram): a request to approve, a guest who waits, the station that stops. They arrive on your phone like those of any app, and you choose which. In **My account > Notifications**

**Who listens**

- 🎆 [The story of the year](docs/statistics.md#the-story-of-the-year): the hours, the tracks and the sleepless nights of your station, with a picture to share, and [their own](docs/listeners.md#their-year) for each person who listens. In **Statistics > Year**
- 👓 [Easy to read](docs/listeners.md#easy-to-read): larger letters, strong contrast, a typeface designed for dyslexia and less movement, on your public page and in the control panel

## 1.18.0

**Making things: from an idea to what goes on air, without leaving the browser**

All eleven ideas planned for this version are here. What you have goes on as before: the new pages do nothing until you use them.

**Making what goes on air**

- 🎚️ [An editing desk](docs/desk.md#the-editing-desk) in the browser: voice, music and effects on up to 12 tracks. You cut, move and fade, and the music goes down by itself under the voice. The finished piece goes to your music or into an episode. In **Live shows > Editing desk**
- 🎹 [Music beds](docs/desk.md#music-beds): the music under your voice lasts exactly as long as you talk. When you close the microphone, it ends with its own last hit. In **Programming > Music beds**, and on the desk of the **Studio**
- 👏 [A box of effects](docs/desk.md#the-box-of-effects): 44 applause, laughs, bells and short stings, and 3 music beds. OpenRegia made them all, so they are free of rights. In the **Studio > Box of effects**
- 🗞️ [The newsroom](docs/between-the-songs.md#the-newsroom): you write the news on a shared page, each with an end. At the right time a voice reads them, or one of you who recorded them from the phone. In **Programming > Newsroom**
- 📖 [In installments](docs/playlists.md#in-installments): an audiobook or a long concert divides itself in the pauses, and goes on air a part a day at the same hour. Before each part a voice can say what happened so far. In **Programming > In installments**
- 🗣️ [Voices that sound more like a person](docs/between-the-songs.md#natural-voices). **Read with care** tries each sentence up to four times, and keeps the best one. We compared 60 sentences in Italian and English with two judges made of software: one preferred it in 49, for the other they are even. Dates, years and times are read the way people say them. Under the choice of the voice, in announcements, news and introductions

**Letting people know**

- 🖼️ [Posters by themselves](docs/posts.md#posters): every show, event, episode and guest has a picture with the colors of your station, in five sizes. In **Audience > Posters and posts**
- 📤 [Publish everywhere](docs/posts.md): an episode or a short video goes to YouTube, Telegram and Mastodon together, each with its own words. Nothing leaves before your yes. In **Audience > Posters and posts**

**What you have already done**

- 🕰️ [On this day](docs/memory.md#on-this-day): a year ago, on your air. The best moments of that day, ready to play again. In **Programming > On this day**
- 💿 [A page for every track](docs/statistics.md#everything-about-a-track): how many times it was on air and when, who stayed, the votes, the words and the other versions you have. Press the name of a track in **Statistics > History**
- 🗄️ [The memory of the station](docs/memory.md#memory-of-the-station): who was a guest, what you talked about and what you played, show by show. People can have a page on your site, if they want it too. In **Live shows > Memory of the station**

## 1.17.0

**Light and unbreakable: it fits in the smallest servers, and goes on when something breaks**

All ten ideas planned for this version are here. After the update the station sounds as before, and everything you can turn on is off. Three things change by themselves: the statistics of a long period open at once, a live video takes less memory, and a new installation looks at the computer first.

**When something breaks**

- 🔥 [Fire drill](docs/upkeep.md#fire-drill): the audio engine crashes, the database stops, the disk fills up, the storage of the music does not answer. It all happens in a small copy, and you read what your listeners would have heard and what to do. In **System > Server status > Fire drill**
- 🛰️ [A spare domain](docs/standby-server.md#a-spare-domain): if your domain expires or does not answer, whoever is on your page goes on from the second one, and comes back by themselves. In **System > Settings > Spare domain**
- 🚇 [Listening in a tunnel](docs/sound.md#listening-in-a-tunnel): on a phone the page keeps a minute of the station aside. We cut the line for 50 seconds, and the music never stopped. In **Audio > Live shows and delay > On phones, keep a minute aside**
- 🩺 [One file to ask for help](docs/upkeep.md#ask-for-help): versions, measures, settings and what went wrong, without passwords, names, addresses or titles. You read all of it before you give it to anybody. In **System > Ask for help**

**The server**

- 🧰 [Installing without surprises](docs/hosting.md): it looks at the ports, the domain, the disk, the memory and the clock before it touches anything, and says what to do. With what to click at Hetzner, OVHcloud, DigitalOcean, Oracle Cloud and Contabo, and on the router at home. With `./openregia.sh install`, or `check` to look only
- 🪶 [A server with 1 GB of memory](docs/upkeep.md#a-server-with-1-gb-of-memory): the heavy jobs take turns, and each feature says what it takes before you turn it on. With `./openregia.sh small on`. The list is in **System > Server status > What each feature costs**
- 🗃️ [A database that looks after itself](docs/upkeep.md#the-database): it gets its share of the memory and is cleaned in the hour with the fewest listeners. One command moves it to PostgreSQL 18, and keeps the old one until you say so. In **System > Server status > Database**
- 🖥️ [The graphics card of the server](docs/live-video.md#made-by-the-graphics-card-of-the-server) makes the live videos. If it stops in the middle of one, the processor takes over and the platforms notice nothing. First `./openregia.sh card on`, then **Integrations > Live video > The graphics card of the server**

**On the air**

- 🎼 [The whole chain at 48 kHz](docs/sound.md#441-or-48-khz): for music recorded at 48 or more, for Opus and for the video it is one conversion less. We measured what changes, and when it is better to leave 44.1. In **Audio > Sound > Sample rate**
- 💡 [The "on air" light](docs/smart-home.md): in Home Assistant a lamp turns red when you open the microphone. And the keys of a Stream Deck open it, play a jingle or skip a track. In **Integrations > Smart home**

**Underneath**

- 🎞️ A live video takes much less memory. In 4K at 60 frames, the most that OpenRegia itself needs went from 1005 MB to 198 MB. We compared 5,400 pictures before and after, and they are the same. FFmpeg, which encodes them, takes what it took before
- 🗺️ The map of the listeners no longer counts robots, as the other pages already did: its numbers can be a little lower

## 1.16.1

**If the database stops, the music goes on**

- 🗄️ OpenRegia keeps [the next hour of each station](docs/upkeep.md#when-the-database-stops) in memory. If the database stops, freezes or starts again, your listeners notice nothing. Before, the music stopped for about ten seconds, and after ten minutes the emergency playlist was empty
- 🕰️ The tracks, the listeners and the live shows of those minutes are in the history and in the statistics as soon as the database is back, each at its own time. Before, they were lost
- 🎙️ A DJ can go live in the meantime with the program they always use, and the show is recorded
- 💬 The public page goes on showing what is on air. Who asks for a track, votes or signs in reads that the database does not answer, and to try again in a moment

## 1.16.0

**The station that grows: who supports it, who pays for it, and who really listens**

All ten ideas planned for this version are here. Everything is off until you turn it on, and the pages you know are where they were.

**Who supports the station, and who pays for it**

- 🎟️ [A special way to listen for your supporters](docs/goals.md#an-address-of-their-own-for-supporters): whoever gives on Ko-fi, PayPal, Stripe or Buy Me a Coffee gets an address without ads, or a quality that only they have. In **Live shows > Goals and thanks > Who supports you**
- 📊 [Your station on one page, for sponsors](docs/sponsors.md#the-page-for-new-sponsors): listening, cities and times of day, always up to date, behind a private link. You choose what they see. In **Programming > Sponsors > The page for new sponsors**
- 🧮 [How much room you have to sell](docs/sponsors.md#ad-breaks-to-sell): the free ad breaks of the next four weeks, your prices, and a quote in PDF ready to send. A yes becomes a sponsor. In **Programming > Sponsors > Ad breaks to sell**

**Who really listens**

- 🔮 [How many on Saturday night?](docs/statistics.md#how-many-on-saturday-night): a forecast for every hour of the next seven days. If far fewer people than usual listen, it tells you: most of the time it is a fault. In **Statistics > Forecast**
- 📈 [The curve of a show and of an episode](docs/statistics.md#the-curve-of-a-show-and-of-an-episode): minute by minute, who comes in and who leaves, next to the tracks and the words. In **Statistics > Minute by minute**
- 🧪 [Experiments](docs/statistics.md#does-it-keep-more-people): two clocks, two playlists or two jingles on alternate days. In the end you read which one kept more people, and whether it can be only chance. In **Statistics > Experiments**
- 🎙️ [Podcasts, counted properly](docs/statistics.md#podcasts-counted-properly): without robots, and each person once, with the rules advertisers use. In **Statistics > Podcasts**

**Where people find you**

- 💌 [The weekly letter](docs/shows.md#the-weekly-letter): an email with the chart, the new episodes and what is coming. It writes itself, you correct it, and it leaves with your yes. In **Audience > Weekly letter**
- 🧩 [A plugin for WordPress](docs/listeners.md#in-your-wordpress-site): player, schedule, podcasts and chart in the site you already have, picked from a menu. In **Station > Public page > On your site**
- 🔏 [Privacy in order](docs/privacy.md): the privacy notice writes itself from what you have turned on. If somebody asks for their data, you find it and delete it with a button. In **Station > Privacy**

## 1.15.0

**The live show: the desk, the cameras, and everything that can go wrong while you talk**

All ten ideas planned for this version are here. Whoever goes live today finds the same desk, with the same buttons in the same places: what is new is off, or is behind a button.

**At the desk**

- 🎛️ [A full mixer](docs/studio.md#the-full-mixer-and-your-headphones): bass, mids, treble and a filter for every channel, and a track in your headphones while another is on air. A MIDI controller learns every button and every knob. In **Live shows > Studio > Full mixer**
- 🔁 [Points, loops and the same beat](docs/studio.md#points-loops-and-two-tracks-at-the-same-beat): mark the chorus and go back to it with a key, repeat four bars, bring two tracks to the same speed without changing their pitch. In **Live shows > Studio > Points and loops**
- ⏪ [Play that again](docs/studio.md#play-that-again): the goal, the laugh or the joke of the last thirty seconds is back on air with a key, and can become a jingle. In **Live shows > Studio > Play that again**

**While you talk**

- 🚨 [The key that saves you](docs/going-live.md#the-key-that-saves-you): the show goes out from 5 to 20 seconds late. If a swear word or a phone number slips out, a key throws it away and nobody hears it. With any program you go live from. In **Audio > Live shows and delay > Seconds of safety**
- 🎚️ [Microphones that balance themselves](docs/shows.md#microphones-that-balance-themselves): with four guests, listeners hear the noise of one room and not of four. The voice of whoever talks stays clear. In **Live shows > Studio > The call with your guests**
- 📶 [Two networks at once](docs/two-networks.md): a computer on two networks sends the show by both. We cut each one for 20 seconds, and nobody would have heard it. Before, it was 13 seconds of silence. In **Live shows > Studio**

**In front of the cameras**

- 🎥 [Several cameras](docs/cameras.md): up to six phones around the table, with one link and no app. The video shows who is speaking, or the camera you choose. In **Live shows > Studio > Several cameras**
- ⚽ [Live sports](docs/live-sports.md): score, clock and scorers in the video and on your page. A friend keeps them from the phone at the field, also where the line comes and goes. In **Live shows > Live sports**

**For those who are not there**

- 🎙️ [A show recorded in pieces](docs/going-live.md#a-show-recorded-in-pieces): you record only when you talk, from the phone too. OpenRegia puts the tracks in between, and each one counts as a play. In **Live shows > Shows in pieces**
- 🌐 [The show in other languages](docs/languages.md): an interpreter listens to you from a link and talks over you, at an address of its own. People choose the language on your page. In **Live shows > Other languages**

**Updates that nobody notices**

- 🔄 [Update while you are on air](docs/upkeep.md#who-is-listening-does-not-notice): listeners, live videos and the calls on Telegram and Discord stay connected, and the sound does not stop. We updated 16 times in a row with everything on, and nobody was cut off. Before, a call lost 20 seconds of sound and a live video showed a card for 15. Whoever opens a page or saves something waits a few seconds, with no error
- 🎼 [Waiting music](docs/upkeep.md#the-waiting-music): if the program crashes, or takes too long to come back, people hear music of your choice and not silence. In **Audio > Live shows and delay > Waiting music**
- 📣 A notice with the name and the colors of the station, in the language of whoever reads it, when a page has to wait more than eight seconds. It has a button to listen meanwhile, and you can write your own words

**The update to 1.15.0 itself is the last one that disturbs**: this once, in our tests, listeners lose about 5 seconds, live videos 8, and calls from 20 to 27. They all connect again by themselves. Do it when nobody is live. If it ever has to happen again, the command and the button will tell you before they start

**In the whole panel**

- 🔎 [Find a setting](docs/upkeep.md#find-a-setting): write a word and each result shows the way to get there, such as **Station > Settings > Who can listen**. Press it: the page opens where the setting is, and the setting lights up. At the top of the menu, or with Ctrl+K from any page

**Also fixed**

*On the public page*

- 🧩 A quiz asked a second time can be answered again by everybody. Before, who had already played read that their answer had arrived
- 💬 In the listeners' room, a message approved while the phone was away appears once. Before, it appeared twice
- 📅 The schedule on a page that stays open on a screen is updated every five minutes. Two quick taps on **Send** make one message to the studio

*Stations and music*

- 👻 A new station with the same name as one you have just deleted is heard at once. Before, if somebody was listening when you deleted it, the old one went on answering in its place until a restart
- 📦 One song that cannot be read no longer makes a whole remote storage count as down. Moving to another storage brings along every track, or says which one is missing
- 🔑 What you write in **DJs and recordings > Recordings > Consent of the guests** stays there when you go to another tab and come back
- 🚚 [Moving from AzuraCast](docs/azuracast.md#moving-your-stations-here): a backup larger than the free disk stops before the disk is full, and a station with its music in an S3 no longer takes the music of the others

*Updates*

- ⏩ **Play now**, pressed while a station is coming back from an update, plays that track at once. Before, it could wait for the end of another one
- ↩️ When a new version does not start and OpenRegia goes back to the one before, the site no longer refuses everybody for ten seconds

*Live videos and calls*

- 🎬 When another computer makes the video, turning a live off could, rarely, stop OpenRegia for a moment. It no longer does
- 🎧 After a delay of the server, the sound of a call on Discord no longer breaks up every second
- 🔊 Changing the volume of a call, or turning its video on or off, no longer makes it leave and come back

*Copies*

- 🛟 The second copy and the standby server never delete a file only because a folder of the first disk could not be read for a moment. The backup of the day waits when another one is running, and no longer says that it failed
- 🧹 An SFTP upload cut by the line leaves nothing behind
- 🔗 Integrations hear "the station is on" and "the station is off" in the right order

## 1.14.2

**Somebody else's trouble is no longer yours**

**On air**

- 🧊 When you also send the station to another Icecast or Shoutcast server and that server freezes, your listeners no longer notice. Before, everybody heard silence for up to 30 seconds at a time, over and over. They are in **Station > Audio**, under **External servers**. The same goes for another station that plays inside yours, from a playlist with an address
- 🔁 Another station that plays inside yours comes back by itself after a restart or an update. Before, it could stay away until its next time in the schedule
- 🖼️ In the live video made by a computer, the photo in the background and the logo stay in their place. Before, they could disappear after about 200 covers

**Time**

- 🌍 A station created from Chrome in India, Ukraine, Argentina or Vietnam gets its own time zone. Before, it was on UTC without saying so. If yours was made that way, correct it in **Settings > Time zone**
- 🕛 Where the clocks go forward at midnight, as in Chile or in the Azores, the programs at midnight and the announcements of the day go out on that night too. Times that you write for the night the clocks change no longer move by an hour
- 📅 In the statistics, in the listeners and in the royalties, "Today" is the day where the station is, not where you are
- 🐧 A new installation on Debian 13 or Fedora finds the time zone of the server. If yours is already there and the backup of the night starts at the wrong hour, write for example `TZ=Europe/Rome` in the `.env` file, then `./openregia.sh start`

**On the public page**

- 🎵 When many people ask for a track in the same moment, each request is checked in its turn: no doubles, and nobody has more of them than allowed
- 🔌 After an update or a break in the connection, a quiz, a vote or a goal that is over goes away from the page and from the video on a phone. Who opens a podcast, a show or an event while the server starts again reads that the connection was lost, and then sees the page. Before, they read that the station did not exist

**Underneath**

- ⚡ The checks on GitHub and the making of a version take about half the time. Every image is still signed, and only after all the checks

## 1.14.1

**The refrain, not the first seconds**

- 🎯 In the [listening test](docs/listeners.md#listening-test) people hear the refrain. OpenRegia listens to the whole track and looks for the piece that comes back with the same voice, with the help of the timed lyrics when they are there. Before, a song could start from an intro that says nothing. The tests that are open now get the better piece by themselves, unless you had chosen it. In **Programming > Listening test**, **Change the ten seconds** has a new button: **Find the refrain**
- 💾 Restoring a backup that takes more than a minute no longer ends with an error when it worked, on Linux and on Windows
- 💶 The natural voices in English read "€1.50" as "one euro fifty"

## 1.14.0

**The engine room: who takes care of the server, and the sound that arrives everywhere**

All ten ideas planned for this version are here. Nothing changes by itself: what is new is off, or is a button.

**The sound, everywhere at once**

- 🎧 [Listen together](docs/listeners.md#listen-together): phone, computer and TV in the same house play the same instant, without an echo. Two friends far apart can do it too, with a link, a QR code or a code of six characters. Turn it on in **Settings > What listeners can do**
- 📶 [Whoever changes network goes on listening](docs/upkeep.md#whoever-changes-network-goes-on-listening): with HTTP/3 a phone that goes from Wi-Fi to 5G keeps its connection. In our trials the silence went from about 20 seconds to none. In **System > Settings**, and it needs UDP port 443 open
- 🎙️ [The test channel](docs/clock.md#the-test-channel): a hidden address where you hear a playlist, another time of the schedule or another sound before it goes on air, on the phone and in the car too. In **Programming > Schedule > Test channel**

**A server that looks after itself**

- 😴 [A station that nobody listens to can sleep](docs/sound.md#a-station-that-sleeps). Ten stations awake took about 750 MB of memory, ten asleep almost nothing, and the first who arrives hears them in less than a second. In **Audio > Quality and addresses > When nobody listens**
- 🌙 [Updates by itself, at night](docs/upkeep.md#by-itself-at-night): in the hour with the fewest listeners, with a backup first. If a station is not heard any more, it goes back to the version and the data of before. In **System > Updates > By itself, at night**
- 👂 [An eye from outside](docs/notifications.md#an-eye-from-outside): a computer on another line, or a friend who has OpenRegia, listens to your radio and writes to you when it is gone. It works with your server off too. In **Integrations > Notifications**

**Your radio, in your hands**

- 📼 [A recording of everything that goes on air](docs/reports.md#a-recording-of-everything-that-goes-on-air), to go back to any minute and download it. It is private, and takes about half a gigabyte a day. In **Audience > 24-hour recording**
- 📄 [The settings in a file](docs/backups.md#the-settings-in-a-file) that you can read: compare it with yesterday's, copy it to another station, keep it in Git. Passwords and keys are never in it. In **Station > Settings > In a file**
- 🔗 [On the sites of others](docs/listeners.md#on-the-sites-of-others): choose which sites can have your station in their pages. On the others people hear an invitation to come to yours. In **Station > Settings**
- 📦 [From Mixxx, RadioBOSS and SAM Broadcaster](docs/playlists.md#bringing-them-from-another-program): playlists, times, jingles and cue points come over, and you choose which ones after seeing them. In **Programming > Playlists > From another program**

**If something breaks, it breaks alone**

- 🧯 More than fifty jobs that work on their own, such as lyrics, clips, messages, webhooks and copies, now have a net under them. If one of them breaks it ends there, and the station stays on air
- 🌙 A station with nothing to play yet no longer looks through its playlists three times a second: every two seconds is enough, and the first track you upload still goes on air right away
- 🎲 What reads files and messages made by others is tried with data made at random: news, lyrics, playlists, live shows, phone calls, donations. We also called the addresses of the API 25,000 times with wrong data, without a single internal error

## 1.13.4

**The music always comes back, and the voices read numbers better**

- 🎙️ A live show of about one second, for example a wrong click in the Studio, could leave the station silent until the next show. Now the music comes back every time
- ☎️ The natural voices read a telephone number digit by digit, in its groups and with its zeros. Before, "0532 417 208" became three quantities
- 💶 Prices are read the way people say them: "8,50 euro" is "otto euro e cinquanta", and "$8.50" is "eight dollars fifty". Before, they said "eight point five"
- ✍️ Words written short are read whole: "dott." is "dottor", "sig.ra" is "signora", "Mr." is "mister". This works in Italian, English, German, Spanish, Portuguese and French. The voices are in **Programming > Announcements**

## 1.13.3

**Update soon: a message from outside could stop a station**

- 🛡️ A message written badly on purpose, sent to the address where people listen, could stop the program, and every station with it, until it started again. No password was needed. Now that connection is closed and nothing else happens
- 🧯 A net under every door: if something unexpected happens while serving a visitor, a phone call or a DJ, only that connection ends. Before, it could take everybody off the air
- 🎲 We found it by sending millions of messages made at random to what reads live shows and sound. These tests are now part of the project, and run at every change

## 1.13.2

**Settings tried at random, until nothing stays silent**

- 🎙️ The sound for speech is heard. With **Speech** in **Station > Audio**, the station went on air silent: the filter that takes away the rumble broke after a few seconds
- 🎚️ An Ogg address at 32 kbps, or an MP3 with a bitrate that does not exist, no longer stops the station. Now each format takes the closest bitrate it can have, and the page shows only those. The form is in **Station > Audio**
- 👂 With the sound set by ear you can hear how two tracks go one into the other, in **Programming > Schedule > Transitions**. Before, it answered that the transition could not be prepared
- 🔕 The sound set by ear works also with the alarm for silence turned off. Before, the changes were refused with an error hard to understand
- 🎲 We started hundreds of stations with settings and programming chosen at random, listened to every address and measured the sound: that is how we found these, and at the end none was silent

## 1.13.1

**Small things put in order**

- 🔔 Whoever asked for the reminder of an event is told when you change the day, the time or the place. Before, they were told only if you canceled it
- 🕑 If you change the time zone of a station, the DJ of an event goes on air at the same instant as before
- 🔒 After an installation or a restart with a new domain, the HTTPS certificate arrives in a few seconds. Before, the second try came after a minute
- 🧹 Whoever asks for their messages to be deleted from the listeners’ room is told if something went wrong. Before, the page could say it was done when the database was not answering
- 🔊 When you add an address for listening and make it the main one, your page keeps playing. Before, whoever pressed play heard silence until you applied the changes
- 📁 A station with a very long address starts like the others. Before, its folders could not be made, and it stayed silent
- 🐒 We let a program press and type at random on every page for an hour and a half, and opened all of them in seven languages, on phone and computer: that is how we found the last two

## 1.13.0

**The audience and the team: what people do on your page, and how you work together**

All nine ideas planned for this version are here. What is for the public is off until you turn it on, and nothing that people write or send appears without your yes.

**For who listens**

- ❤️ [My tracks](docs/listeners.md#my-tracks): a heart next to each track on your page. People find it again a month later without signing up, and on another device with a private link. You see [the most loved tracks](docs/statistics.md#hearts), and those heard a lot that nobody keeps. Turn it on in **Settings > What listeners can do**
- 💬 [The listeners' room](docs/listeners.md#the-listeners-room): a chat next to the player. Every message waits for your yes, unless you leave it free. Your names are protected, links are off, and you can mute, ban or slow everybody down. Somebody you trust can keep order without seeing anything else. In **Live shows > Listeners' room**, off at the start
- 🎟️ [Events](docs/shows.md#events): nights, concerts and special shows on your page, with picture, place and the link for the tickets. "I'll be there" with one tap, the calendar and a reminder on the phone. In **Audience > Events**

**For the team**

- 🎓 [Practice studio](docs/studio.md#the-practice-studio): the same desk as the Studio, but nobody hears you. At the end you listen to it again and see where the voice was low, where you talked over the singing and where nothing was heard. In **Live shows > Practice studio**
- 🗂️ [The team's board](docs/studio.md#the-teams-board): things to do, a word for whoever has the next shift, and notes that show up where the track or the episode is. Who has to act is told on Telegram. In **The team's board**, right below **Overview**
- 🤝 [Sponsors have a page of their own](docs/between-the-songs.md#a-page-of-their-own): they send the recording, ask for days and hours and read their results. Nothing goes on air without your yes. In **Programming > Sponsors > Their own page**

**What was said**

- 🔎 [Search the words](docs/shows.md#searching-what-was-said): "when did we talk about the festival?". It finds the sentence in the recordings and in the podcasts, and plays it from there. In **DJs and recordings > Search the words**
- 📑 [Podcasts with chapters](docs/shows.md#chapters-of-an-episode): from the words of an episode come the chapters, a title and a description, for you to correct. People jump to the part they want. In **Podcasts > Chapters and words**
- ✍️ [The consent of the guests](docs/shows.md#what-may-be-done-with-the-recording): before coming in, guests read what you will do with the recording and say yes or no, point by point. Who, when and for what stays written. In **DJs and recordings > Consent of the guests**

**Measured**

- 💨 With a thousand pages open and ten messages a second, the room took 13% of one processor core, and the longest wait for the sound did not change
- 🔎 In 500 hours of recordings the first search took 1.2 seconds, the next ones less than 0.04

## 1.12.1

**What the AutoDJ chooses**

- 🎶 With few artists in a playlist, one of them could play twice in a row: with eight artists it happened about 7 times out of 100. Now somebody else comes in between, as long as there is somebody who has not just played, and every track still plays as often as the others
- 🕑 On the night the clocks change, a show at 2 in the morning starts on time. Before, it could start up to an hour late
- 📣 An ad that plays many times in a few hours always plays all of them. Before, the last one could be missing
- 🎲 We tried the AutoDJ on 1,200 stations made at random, nine days each: no silence, every show in its hours, every jingle and every ad on time

**What you write about a track reaches the file**

- 🏷️ Ogg and Opus files with a cover take your changes. Before, OpenRegia said that they could not be written, and the file kept the old details
- ✍️ The words of a song in an MP3 are seen by the other programs too. Before, they ended up where nobody looks, next to the old ones
- 🖼️ A cover, the words or an ISRC that you remove leave the file as well. Before, they stayed there, and could come back
- 📅 When you change a title, the whole date of a track stays in the file, not only the year. AAC and AIFF files keep their details
- ↩️ Covers, logos and the photos of the DJs are in **Activity**, and go back with a click like everything else

**Nothing stops while you change it**

- 🔇 The emergency track can be changed or removed while it is playing. Before, the audio engine stopped and started again, with a few seconds of silence
- 🎬 The intro of an address follows the format and the bitrate of that address when you change them. On Ogg, Opus and FLAC, which cannot have one, the button is not there any more
- 📶 When the line of a listener dies without a word, as when a router starts again, the music is back on its own after 19 seconds instead of 24
- 👯 A station copied from another one has its own emergency track and its own intros. Before, it used the files of the first

**Names, and big libraries**

- 🈶 Stations, custom fields, storages and HLS qualities can have names in any alphabet: Japanese, Arabic, Greek. Before, some gave an error or an empty address
- 🧹 Deleting a custom field also deletes what was written in it, in every track
- ⚡ With a hundred thousand tracks, **Transitions** open in half a second instead of six, and the **Dress rehearsal** in less than half
- 🎛️ On a phone the length written on a jingle button can be read, also in the sun
- 🇩🇪 In German, nouns keep their capital letter in the middle of a sentence

We also tried to go straight to this version from 1.1, 1.4, 1.7, 1.9 and 1.11, each with its music, people and playlists: everything is there, and the radio plays.

There is nothing to turn on.

## 1.12.0

**The music: how it sounds, in what order it comes, and what is missing from it**

All ten ideas planned for this version are here. Nothing you have changes by itself: what is new is off, or is a button.

**The sound**

- 🎚️ [The sound of the station, set by ear](docs/sound.md#the-sound-of-the-station-set-by-ear): an equalizer and a compressor to move while you listen to your own tracks. Only you hear the before and the after: it goes on air when you save. In **Audio > By ear**
- 📻 [A different sound for each address](docs/sound.md#a-different-sound-for-each-address): compact for who is in the car, soft for the night, untouched in FLAC. An extra sound is made only if you ask for it, and if you want only while somebody listens. In **Audio > By ear > Which sound**
- 🎧 [Transitions, heard in advance](docs/clock.md#the-transitions-heard-in-advance): the joints between the tracks of tomorrow, one after the other, in a few minutes. Fix the one you don't like, and from then on it always goes that way. In **Schedule > Transitions**

**What plays, and when**

- 🔥 [The rotation of a big station](docs/clock.md#the-rotation-of-a-big-station): new music plays often, then less and less, then becomes a classic. You decide the groups, the weeks and the plays a day, and two tracks too much alike never follow each other. In **Schedule > Rotation**
- 🌡️ [The energy of the day](docs/clock.md#the-energy-of-the-day): draw a curve, quiet in the morning and loud on Saturday night, and the music follows it. In **Schedule > Energy of the day**
- 🧪 [Listening test](docs/listeners.md#listening-test): before a track joins the rotation, listeners hear ten seconds of it on your page and say whether they like it. You see the numbers and decide. In **Programming > Listening test**

**Your library**

- 🩻 [An X-ray of your files](docs/playlists.md#files-with-something-wrong): finds the 320 kbit/s that come from smaller files, the tracks that are cut or distorted and those with a silent channel, and tells you which are worth replacing. In **Music > Tidy up**
- 🏷️ [Missing details](docs/playlists.md#details-that-are-missing): year, genre, cover, album, label, composer and ISRC code, looked for in MusicBrainz, an open encyclopedia. They arrive as proposals: nothing changes without your yes. We tried it with 22 famous songs: it found them all, 20 with the right year, one a year early and one left for you to check. In **Music > Tidy up**
- 🧹 **Music** has a new button, **Tidy up**: duplicates, X-ray, missing details and where the singing starts are on one page, with how much is left to decide

**Voices**

- ⏱️ [Talk up to the vocals](docs/studio.md#talk-up-to-the-vocals): OpenRegia finds where the singing starts. In the **Studio** you see the seconds left, and the automatic host ends its sentence just in time. In our test it found the point within a second in 8 tracks out of 10, and you can correct it
- 🎺 [Jingle factory](docs/between-the-songs.md#jingle-factory): write the line, choose the voice, the music and an effect, and the jingle is ready. If the tagline changes, they are all made again together. In **Programming > Jingle factory**

**And also**

- 🗣️ A sentence of the host, or a link recorded in the **Studio**, that stays over the next track longer than the crossfade is no longer cut. During long talks the music stays low, and comes back up at the end
- 🔀 Two tracks with the same beat can now overlap for longer than the usual crossfade. Before, they were cut to that length
- 📥 A station that was off in AzuraCast arrives off, and a number that makes no sense in its backup is skipped
- 🌍 All the new texts are in 14 languages from the start

## 1.11.14

**A DJ is always heard**

- 🎙️ Who goes live with a microphone of one channel, from a phone app or a program with WHIP, is heard. Before, the **Studio** said that they were live, and listeners went on hearing the automatic music
- 🔁 If the audio engine starts again during a live, the DJ is heard again after a few seconds also with Ogg, Opus, FLAC and from the browser. Before, with these they had to connect again
- ⏱️ When the audio engine stops by itself it starts again after one second. Before, it took from 4 to 30. The recording of the show goes on meanwhile
- ⚠️ If the audio engine cannot read what a DJ sends, the **Overview** says that nobody hears them, and what to do

**What is left when something is deleted**

- 🎧 Deleting a playlist no longer empties the podcast that takes its episodes from it. Before, within ten minutes they all disappeared, also from the apps of who follows it. Now the podcast keeps them, and new ones are added by hand
- 🔇 An episode made from a track of your **Music** is no longer published once that track is deleted: it was there, without a sound
- 🕐 In **Programming > Schedule > Clock**, the minutes of a deleted playlist or announcement go back to the usual rotation. Before, the clock could not be saved any more. The vote for the next track stops too
- 📄 The **Royalty report** still says who wrote and who recorded a track that was on air and then deleted
- ✍️ The writers of very famous songs are found too, when you look for the missing credits. The answer about them was longer than what OpenRegia read
- 💰 The **Overview** says when a sponsor that is on has no recording left, and when an automation uses something that was deleted

**Nothing gets lost in the panel**

- ⬅️ The Back button of the browser asks before losing changes that were not saved: in the settings, in **Audio**, and in the editors of themes and video
- ↩️ When two or more changes can be undone, each message says what it is about
- 🎤 On a phone the microphone comes first in the **Studio**
- 📡 The feed of a podcast gives the real length of a track that was cut later, and is not sent again to the apps that have it already
- 💻 The program that makes the video on your PC gives up on a download that stalled, and tries again
- 🔑 With an IP address in the browser, passkeys say why they cannot work instead of giving an error

There is nothing to turn on.

## 1.11.13

**The public page, users, podcasts and settings**

- 📱 On a phone the public page takes you straight to requests and messages, and today's songs begin from the last one
- ♿ Screen readers find the player, its title and its heading in every theme, and in the players for other sites
- 💾 **Settings** and **Backups** ask before a click in the menu throws away what you changed
- 👥 A new user can be given a new role without starting again, and there is a message ready that tells them how to sign in
- 🎙️ A new podcast only asks for what is needed to begin, and lists what Apple and Spotify will want
- 📜 The log is split by day, and calls a recording by who was live and the time
- 🎥 The editor of the live video opens on the shape you are broadcasting
- 📖 The prompter can be read in the light theme too, and moves from the keyboard
- 🔔 The places to notify begin with the ones people know. The webhook for programs is last
- 📣 When nobody is listening, the address to share is one click away

There is nothing to turn on.

## 1.11.12

**DJs, recordings and the Studio**

- 🎧 A DJ gets the data to connect in one message, ready to copy: **DJs**, then the name. From the same page you can take them off the air
- 🎬 Every recording has its editing, its short videos and its podcast next to it
- 🗑️ Deleting a DJ asks what to do with their recordings. The ones that stay keep the name
- 🎤 A guest whose microphone is closed or unplugged reads it in large letters. Before, the page went on saying that everybody could hear them
- 🎛️ At the end of a show the **Studio** says where the recording is. On a phone a row of names takes you to each part of the page
- 📊 The month has a button to share its link
- ✂️ On a phone the piece you chose for a short video is on the screen

There is nothing to turn on.

## 1.11.11

**The schedule on a phone, and very large libraries**

- 📅 On a phone a day of the **Schedule** is a list: what is planned, and which playlists play in between. Touch an empty stretch to plan something there. On a computer the week scrolls with the page
- 🔍 "See it track by track" opens the dress rehearsal of that day, which starts by itself and says why each track was chosen
- ▶️ **Overview** has a Listen button, next to Skip track. Restarting a station asks first, because the sound stops
- ⏭️ The **Queue** begins with the track on air and the button to skip it
- 📣 A new announcement starts from what it says and when. Sponsors and quizzes ask less at first too: the rest is folded
- 📱 Requests and the chart fit a phone without scrolling sideways
- 🗃️ A playlist of 50,000 tracks opens in 1.2 seconds. Before, it stopped the browser
- 🕰️ The start of a rundown is written with the clock of the station, also from another country
- 🏢 With more than twelve stations there is a search

There is nothing to turn on.

## 1.11.10

**Music and playlists in everyday words**

- 🗓️ A playlist now asks when it plays like this: all day in turn with the others, only at certain times, or now and then between the tracks. Before there were "rotation", "weight" and "time slots". It also says how many of the tracks come from it
- 📂 The list of the **Playlists** is in the same groups, with a search when they are many. An empty playlist offers what fills it: tracks, files or a folder
- 🎼 An empty library has the button to upload right there, and says in which playlist the tracks go
- 👯 "Doubles" and "Duplicates" are one page, **Music > Duplicates**, with what to compare at the top: the same recording, or the same title
- 🏷️ The menu of a track also says which playlists it is in. Lyrics, label and the codes for the rights are folded
- 🗑️ Deleting a track no longer says that it can't be undone: it can, from the bin

Your playlists play as before: only the words changed.

## 1.11.9

**The panel keeps your place**

From here on the fixes are about what was hard to use. We went through the panel like somebody who opens it for the first time, from a phone and from a computer.

- ↩️ Going back, a page is where you left it. A page opened from the menu starts from its top
- ✍️ Esc on a form with something written in it asks before throwing it away
- ⌨️ **Ctrl+Z** undoes what you just did, like the Undo button, which also stays on the screen longer
- 💾 The forms of a quiz, of the chart and of a gift close once saved. They stayed open as if nothing had happened, and whoever pressed Save again had two
- 👆 Small boxes and the menu button have room for a finger
- 🌍 "On air 1 times" is gone: plurals, dates and sentences are written the way each language does
- ♿ The focus goes where you expect after every window, and comes back to the button that opened it

There is nothing to turn on.

## 1.11.8

**Large stations open in a moment**

We tried OpenRegia with 20 million listens in the archive, as a large radio has after some years.

- 💿 The list for royalties took more than five minutes for two days of music. Now 0.6 seconds, and 3 seconds for a month
- 💡 The advice in **Statistics** took two minutes. Now 10 seconds
- 🚀 Starting, and the cleanup of every hour, no longer read all the past listens: 4 to 8 GB less from the disk each time
- 🎶 Many people can open the list of the tracks to request at the same time without slowing the radio: it is read once every five seconds, and not once for each of them

There is nothing to turn on.

## 1.11.7

**The server notices by itself when something goes wrong**

- 💾 If the backup of the night fails, you get a notice and OpenRegia tries again every hour until the morning. Before, it was only written in **System > Backups**
- 🈵 A backup or an upload that doesn't fit on the disk is refused at once, and 200 MB always stay free. With a full disk the database stops, and the station with it
- 🔐 When the HTTPS certificate can't be renewed you get a notice long before it expires, with the reason. An expired one is replaced without restarting
- ⬆️ An upload never takes the place of a different file with the same name, even when the storage doesn't say if the name is free
- 🗄️ A storage that stops answering no longer holds up the others
- 📬 If one address no longer exists, everybody else still gets the mail, once. Servers that refused the mail because of how OpenRegia introduced itself now take it
- 🔗 Integrations: if an address has moved, a message says where to. Before, its messages arrived empty
- 📣 A Telegram notice such as "the disk is almost full" is sent again if it doesn't get through
- ⏰ Automations at a fixed time start once on the nights when the clocks change
- 🧹 A restore stopped halfway no longer leaves a copy of the database among the files

There is nothing to turn on.

## 1.11.6

**Live shows that keep everything, and keep going**

- 🎙️ An update, a power cut or a sudden stop in the middle of a show no longer throws away its recording. What was recorded goes to the storage a minute after the start, and if the show goes on, its video and the voices recorded on their own go on too
- 🧑‍🎤 "Record each voice" goes on to the end even if the line of the DJ drops, or the studio is opened on a second page
- 🈵 With the disk full the DJ stays on air, and what was recorded until then is kept
- 🎧 A microphone that is unplugged is heard again as soon as there is another one. A camera that is unplugged turns off, instead of leaving its last picture in the video
- 📺 A live video that never stops no longer freezes after 24 days and 20 hours, which is when the times written in the video run out
- 🧠 A long show with a camera and the program for the PC no longer fills the memory of the server
- 🤖 The bots stay in the calls of Telegram and Discord when the database or the station restarts
- 📡 An address that relays another radio comes back by itself when that radio goes mute without hanging up
- ⏱️ With the short delay, players no longer stall for 8 seconds at a time after the station restarts
- 🔒 Strangers can no longer take all the places for who sends by SRT, and the password of the phone number never goes to another server by itself

There is nothing to turn on.

## 1.11.5

**What goes on air is what you asked for**

- 💼 On a busy station a sponsor could play twice as many times as it bought: 8 instead of 4. Now the count is right, whatever the station plays in between
- 📋 A lineup every hour took over almost the whole program, 22 tracks out of 24. Now it plays once an hour. And "play once" means once
- 🔇 After a lineup with its own hours the station could stay silent, if there was no other music. Now it plays the same tracks by themselves
- 🆕 In playlists that fill by themselves, "at most 100 tracks, the newest first" took any 100. Now it takes the newest. With 50,000 tracks it also takes 0.4 seconds
- 🎷 "Genre is not jazz" also leaves out "Rock; Jazz", and the copy of such a playlist also lets tracks go
- 🕰️ The times in the **Queue** are the ones at which the tracks start, also with jingles in between
- 🔄 **Rebuild the queue** really chooses other tracks
- 🎭 The dress rehearsal counts the sponsors right, and sees what has just been on air
- 🌦️ An announcement with the weather is said even when the forecast doesn't answer
- 🌙 The night summer time ends, the news plays once an hour
- 📄 The track details exported as CSV have every track, once. You can edit the file and import it again in every language
- 🩹 A damaged file no longer makes the queue start over every five minutes

There is nothing to turn on.

## 1.11.4

**The standby server, the Telegram bot and the automations**

- 🛟 If the [standby server](docs/standby-server.md) had to go on air in the middle of a copy, the copy could take it off the air, or delete what it had recorded. Now it stays on air, with everything it records
- 👤 After a copy, who was signed in on the standby server could become another person. Now only the same person stays in
- ⏰ An automation that goes by the clock also runs when an update falls on its minute
- 🤖 The Telegram bot answers again after you change it for another one, or after a week without messages. It also shows the last messages when they are long
- 🔌 If too many files were open for a moment, programs that use Shoutcast and SFTP could no longer connect until a restart. Now they can
- ❓ A quiz closes even when its winner can't be drawn, and you can draw again

There is nothing to turn on.

## 1.11.3

**Live shows that don't close by themselves**

- 📶 When the phone woke up or the line came back, one request without an answer was enough to close the **Studio**, and the show with it. Now what is open stays open. The public page no longer says that the station doesn't exist
- 🎙️ If the microphone is unplugged, or a headset goes out of range, the Studio tells you, and the next press opens the microphone that is there
- 🔴 The microphone no longer stays on after a voice message, if you pressed twice or left the page
- 👥 A guest whose phone goes off no longer keeps a place, nor holds back the sound of the others. And one who writes without stopping can no longer put the host out
- 🐢 Guests go on talking also while the database is slow: before, up to 6.4 seconds of silence
- 🎥 Video sent from OBS with WHIP keeps its time after six hours and a half, and programs that vanish leave nothing behind
- 🎧 If the line drops during an episode, the page goes on with the episode from where it was, and not with the live radio
- 😴 The sleep timer can still be put off in its last five seconds, while the sound is going down
- 🔔 The control panel shows the messages and requests that arrived while its line was down

There is nothing to turn on.

## 1.11.2

**Nothing gets lost in the library**

- 💽 If a disk or a network folder was not connected, the library looked empty and all the tracks went away, with their playlists and everything you had written. Now, when almost nothing is left, the tracks stay and a warning tells you
- 📁 A folder moved while the library was being scanned could lose its tracks: in our trial 14,637 out of 70,000. Now none. Moving 70,000 tracks also went from 78 seconds to less than 5
- ⬆️ Files with the same name uploaded together are all kept. Before, only one was left
- ☁️ If your storage on the internet doesn't answer, requests and tracks added by hand wait for it, and playlists in order don't skip ahead
- ✍️ Renaming a folder on S3 no longer brings back the old titles over the ones you wrote, and a download that got stuck ends by itself
- 🏷️ If you leave the destination empty, tracks go to the main folder, and not into one called "untitled"
- 🔁 A file replaced by another one just as long is measured again: cue points, loudness and waveform are the new ones
- 🗂️ With more than 65,535 tracks, removing them, putting a playlist in order or analyzing them again said "done" and did nothing. Now it works, and quickly
- 🎧 The episodes of a podcast survive a database that fails for a moment, and deleted ones give back their room
- 🧰 A backup no longer fails because a track was deleted while it was being made

There is nothing to turn on.

## 1.11.1

**Who can see what, and nobody signed out by mistake**

After 1.11.0 we went through the whole program again, page by page, as somebody who wants to break it. What we found comes out in several small versions, the most urgent first.

- 🔒 People who may only look at a station no longer receive what belongs to who manages it: passwords of relays, email addresses, the right answers of the quizzes, what listeners write. If you gave somebody this permission, change the passwords they could have seen
- 🗝️ A link to choose a new password stops working as soon as the password or the email changes
- 🔑 Passkeys still open the door after you change your email
- 🚪 If you take a person off the staff, or turn off a DJ, while they are live, they go off the air at once. Before, the show went on until they ended it
- 💾 If the database didn't answer for a moment, everybody was signed out, and who was live from the browser went off the air. Now the page waits and tries again
- 🔎 A search with hundreds of words on the public page could keep the database busy for 19 seconds. Now it looks for the first ten
- 🎼 A station no longer sees what is in the playlists of another one that shares its storage

There is nothing to turn on.

## 1.11.0

**The music goes on while OpenRegia updates, and every change can be undone**

All ten ideas planned for this version are here. Nothing you have changes by itself: what is new is off, or is a button, unless this page says otherwise.

**For who keeps the station going**

- 🔁 [Updates that listeners do not notice](docs/upkeep.md#who-is-listening-does-not-notice): while OpenRegia is replaced the music goes on, with the same tracks, volumes and crossfades, and nobody is disconnected. **It works from the next update on**: this one still stops the sound for a moment, because the parts that make it possible arrive with it
- ↩️ [Undo](docs/undo.md) for everything: after each change a button puts it back, and **Log > Activity log** does it for the last 30 days. You see who changed what, how it was and how it became. What you delete waits in a bin for 7 days: change that in **System > Settings**
- 🧪 [Backups that test themselves](docs/backups.md#does-it-really-open): once a week, after a backup, the last one is opened in a corner and checked, then thrown away. If it does not open you know at once. It is on from the start, in **System > Backups**
- 📊 [How many listeners it can take](docs/upkeep.md#how-many-listeners-it-can-take): a button sends in 100, 500, 1,000 pretend listeners and tells you where the server stops, and if it is the processor, the memory or the network. In **System > Server status**

**For who makes the radio**

- 🧬 [A library without doubles](docs/playlists.md#the-same-recording-twice): the same recording is recognized from its sound, even under another name. You choose the copy to keep, and it takes the place of the others in playlists, queue, votes and charts. In **Music**, in the **⋮** menu
- 🎚️ [Recordings that sound good by themselves](docs/going-live.md#recordings-that-sound-good-by-themselves): less hiss and echo, every voice as loud as the others, the music lower under who talks. It works best with the voices recorded one by one, and the original stays. In **DJs and recordings**, or for all of them in **Audio > Live shows and delay**
- 📍 [An ad for each area](docs/between-the-songs.md#an-ad-for-each-area): who listens from Milan hears the sponsor of Milan, who listens from Naples hears another. In **Sponsors**
- 📬 [The month on one page](docs/statistics.md#the-month-on-one-page): hours, people, best moments, tracks and what to try next month. If you want, it leaves by itself on the 1st, by email and on Telegram, with a version for each sponsor. In **Statistics > Month**
- 📡 [HEVC and AV1](docs/live-video.md#hevc-and-av1-half-the-weight) for the live on YouTube: half the weight, and almost the same picture. They are made by the graphics card of your computer, with [its program](docs/live-video.md#made-by-your-computer). We have not tried them on the real YouTube yet. In **Integrations > Live video**

**For who listens**

- 🔊 [Speakers and TVs](docs/speakers.md): on your public page, a button to play on a Chromecast or on an AirPlay speaker, when there is one nearby. It is there from the start, and needs an MP3 or AAC address
- 🗣️ [A skill for Alexa](docs/speakers.md#alexa) with the name of your station: OpenRegia prepares it, you publish it with your Amazon account. In **Integrations > Alexa**. We tried it with requests like those of Amazon, not with a skill already in the store

**And also**

- 🎵 On Opus addresses browsers could make a click where one track ends and the next begins. Now they don't
- 🧰 A backup made by an older version goes back on this one. Before, the restore could stop with an error
- 🛟 If an update stops halfway, because the network or the room on the disk is over, the station stays on air as it was
- 📏 Speeds of the sound are written in kbit/s everywhere
- 🌍 All the new texts are in 14 languages from the start

## 1.10.3

**Warnings that say what happened, and the first trial of the Windows program**

- 🌡️ "The sound stopped 3 times in ten minutes" used to send you to the logs. Now the [warning](docs/upkeep.md#what-the-server-is-doing) says why, when the server knows: the disk did not answer, and for how many seconds, or the processor had too much to do. You find it in **System > Server status** and in the Telegram remote control
- 🖥️ When the provider takes part of the processor, the warning also says what you can do in the meantime, if the server is making the live video: let your computer make it, in **Integrations > Live video**
- 📼 A new warning: the storage of the recordings has not answered for more than five minutes. It says how many files are waiting
- 🪟 The [program for Windows](docs/live-video.md#made-by-your-computer) that makes the live video had been built but never opened. We ran it under Wine, which stands in for Windows on Linux: it gets FFmpeg by itself, connects, makes the video, starts with the computer and updates itself. There was nothing to fix. It is still to be tried on a computer with real Windows
- 📝 If you add or move an item of the [rundown](docs/going-live.md#the-rundown-and-the-prompter) during the show, the item on air stays on air. Before, the one next to it could take its place

## 1.10.2

**A recording is never lost, even when your storage doesn't answer**

- 📼 If the recordings go to a storage on the internet, and it didn't answer at the end of a show, the recording was lost. The same for the video of the show and for the voices one by one. Now they [wait on the server](docs/storage.md#if-the-storage-stops-answering), and leave by themselves within two minutes of its return
- 🔁 They also survive a restart or an update of the server while they are leaving: a long video takes a while
- 🎙️ They are published by themselves in the podcast when they arrive, if the show wants so
- 🔌 A guest's line that asked for too many places was refused, but it stayed open on the server. Now it is closed

There is nothing to turn on.

## 1.10.1

**A slow disk no longer stops the sound**

- 💽 On a rented server the disk can stop answering for some seconds, because other customers use it too. The program that mixes the sound was also writing on it, so the station went silent until the disk came back. Now the last pieces of the sound and of the video [stay in memory](docs/upkeep.md#when-the-disk-stops), and each track is read before its turn. In our trial we stopped the disk for 8 seconds: before, the station was silent for 8.2 seconds; now nobody hears anything
- 🔴 The same goes for a live show that is being recorded: the DJ no longer waits for the disk
- 📝 And for the logs of the program

There is nothing to turn on. It takes a few megabytes of memory for the sound, and up to 40 for a video at 1080p.

## 1.10.0

**Your computer makes the video, OBS comes in, and the show has a clock, a rundown and a video desk**

All of it is optional, and nothing you have changes by itself.

**Behind the scenes**

- 🖥️ [Your computer makes the live video](docs/live-video.md#made-by-your-computer): a small program uses its graphics card, and the server is left with the sound. In our trial the server went from 64% of a core to 24%. If the computer goes off, the server takes over within a second or two. In **Integrations > Live video**
- 📥 [Come in from OBS](docs/going-live.md#from-obs-and-other-video-programs), with RTMP, SRT or WHIP: you direct there, and the station sends sound and pictures everywhere. Each DJ has a key of their own. In the **Studio**
- ⚡ [About three seconds behind](docs/sound.md#how-soon-it-starts-and-how-far-behind-it-is), instead of 12 to 16, with the automatic quality. In **Audio > Live shows and delay**
- ⏱️ [Continuous backup](docs/backups.md#continuous-backup): every change leaves for your storage within half a minute, and you can go back to any minute of the last days. In **System > Backups**
- 🔌 [Guests who don't drop](docs/shows.md#how-the-voices-travel): their voices go through the server, so routers and mobile networks no longer get in the way. If you want, [each voice is recorded on its own](docs/going-live.md#the-voices-one-by-one) too

**For who makes the radio**

- 📱 [On air from the phone](docs/going-live.md#from-your-phone-on-a-line-that-comes-and-goes): it stays on the Home Screen like an app. When the line drops for a few seconds nobody hears it, and the recording has no gaps
- 📝 [Rundown and prompter](docs/going-live.md#the-rundown-and-the-prompter): the show minute by minute, and the phone that scrolls the text and says whether you are early or late. In **Live shows > Rundowns**
- 🕐 [The clock of the radio](docs/clock.md#the-clock): draw a typical hour on a wheel, the station ID at :00, a hit at :02, the news at :30. In **Schedule > Clock**
- 🔮 [Dress rehearsal](docs/clock.md#the-dress-rehearsal): what would go on air on Saturday night, with the gaps, the repeats and the overlaps. In **Schedule > Dress rehearsal**
- 🎬 [The video desk](docs/going-live.md#titles-pictures-and-your-screen-in-the-video): titles, pictures and your screen in the live video, put together by your browser. In the **Studio**
- 🎧 [A studio for two](docs/going-live.md#two-hosts-with-the-same-desk): two hosts in two cities, with the same decks and the same guests. In the **Studio**
- ☎️ [Phone calls](docs/going-live.md#phone-calls-experimental), **beta**: who calls your number waits among the guests until you put them on air. It is experimental: we tried it with a phone exchange of our own, not with a real provider yet. You need a VoIP number. In the **Studio > Phone line**
- 💶 [Goals and thanks](docs/goals.md): a bar for the new microphone, on the page and in the video, and the name of who gives, after you have checked it. With Ko-fi, PayPal, Stripe and Buy Me a Coffee. In **Live shows > Goals and thanks**
- 🗣️ [Natural voices](docs/between-the-songs.md#natural-voices) for announcements, automatic host and chart. They say English titles in English and Italian ones in Italian, give emphasis to the words you choose, and learn how to say a name. In **Announcements > Change the voices**

**For who listens**

- ▶️ The player [starts at once](docs/sound.md#how-soon-it-starts-and-how-far-behind-it-is). In Chrome half of the starts took more than four seconds: now they take 28 thousandths of a second. The public page opens sooner too
- 💿 The album has a place and an icon of its own in every list of tracks, and no longer looks like one more artist

**And also**

- 📦 A [step by step guide to a Hetzner Storage Box](docs/storage.md#step-by-step-a-hetzner-storage-box), in the docs and in **System > Storage**, which fills in the form for you
- 📏 In the window of what goes out, the measured speed of the lives on the platforms was always 0. Now it is there
- 🖼️ Since 1.9.1, once a second, what stands still in the video of the public page and of the Telegram live flickered a little. Now it is as steady as before
- 🔓 WHIP, guests and phone calls work better with port 8000 open for UDP too. If it isn't, guests and WHIP go over TCP

## 1.9.1

**Song requests wait for your yes, and smooth video in the Telegram calls**

- ✋ A track that a listener asks for no longer joins the queue by itself. It waits in **Live shows > Messages and requests** and in the **Studio**, with two buttons: **Approve** and **Reject**. [How requests work](docs/listeners.md#song-requests)
- 🔔 The number next to **Messages and requests** in the menu also counts the requests that wait for an answer
- 🔁 Requests that were already in the queue go back to waiting when you update
- 💬 Whoever asks reads that the station decides, instead of a promise that the track will play
- 🧹 A request that nobody answers for a day no longer stops that person from asking again
- 🎞️ The [video in the Telegram calls](docs/calls.md) no longer stops for a moment every second. It was there at 30 pictures per second too, and at 50 and 60 it showed more. The station made the video evenly: it was the call that sent the heaviest picture of each second too slowly
- 👥 The artists after a "feat." in the title [join the track by themselves](docs/playlists.md#tracks-with-more-than-one-artist), one by one, also when commas separate them. The music you already have is read again once, at the update. When a file already lists its artists, that list counts
- 📄 [Find music](docs/find-music.md) is in pages now, from 5 to 100 songs each, and goes on as far as the source does. **Manage sources**, at the top, opens the sources
- 🔀 There you also [sort and filter the songs](docs/find-music.md#sorting-and-filters): by title, artist, album, length or quality, from a quality up, or only the ones you don't have
- ⏹️ **Stop and clear**, and the **X** next to a song, now also stop the song that is arriving. The next one starts at once
- ♻️ A song you already have isn't downloaded a second time: it only goes in the playlist you picked

## 1.9.0

**New music from a search, and smoother video**

- 🔎 [Find music](docs/find-music.md), in **Music**: look for songs you don't have yet, tick them, and they land in your library with title, artists, album and cover
- 🟢 Paste the [link of a Spotify playlist](docs/find-music.md#a-whole-playlist-from-spotify), an album or a song: OpenRegia reads the names and finds each one in your source. When it is not sure, it asks
- 🎚️ [You choose where it looks](docs/find-music.md#the-sources), in **System > Sources of music**: YouTube Music, Jamendo, or your own music servers, as many as you like. Off until you add one, because the rights to the music are up to you
- 🏠 If YouTube doesn't answer your server, [a computer at home takes the songs](docs/find-music.md#when-youtube-doesnt-answer-your-server) and sends them over
- 🎞️ [Video at 50 and 60 frames per second](docs/live-video.md#50-or-60-frames-per-second): on YouTube, Twitch, Facebook, Kick, Instagram and in the Telegram calls, where they take it. Bars, lyrics and videos move more smoothly
- 🔋 With **Automatic** it is 60 while the processor has room, and 30 otherwise. Whoever changes nothing stays at 30, at the same cost as before
- 🔌 When the whole computer turns off, OpenRegia stops in a few seconds even if the database is gone already

## 1.8.3

**The Telegram calls at the best they can sound**

- 🎧 The sound of the [Telegram calls](docs/calls.md#what-it-costs-the-server) leaves at a steady 510 kbit/s, the most they allow, and the bot passes it on as it is
- 📺 With the video on, the sound used to be compressed twice: once for the video, once for the call. Now it is once, and it stays in time with the picture
- 🔋 One preparation serves all the Telegram calls of a station, and it rests when there are none
- 🤖 The bots use the newest version of the library that takes them into the calls

## 1.8.2

**Statistics that open at once, even after years on air**

We filled a trial station with 50,000 tracks and a year of listening, 1.5 million listens, and timed every page of the control panel.

- ⚡ **Statistics** over a long time are much faster. The playlists of a month: from 1.9 seconds to 0.1. Where and how people listened in a year: from 10 seconds to 3
- 📄 The **Royalty report**, in **Statistics**: a month is ready in half a second. On a big station it never finished
- 🎵 The **Never played** filter in **Music** answers right away in a library with a long history: before, it kept you waiting for minutes
- 🎙️ A track that a live show interrupts, and that then goes on, no longer counts the time of the show as its own: in **Statistics**, in the history and in the **Royalty report**
- 🔌 After a power cut, the hours with the server off no longer count as listening
- 🔋 Counting the different listeners of the last hour, every 10 minutes, now takes a thousandth of the time on a station with many years behind it
- 💤 A playlist without music no longer asks the database for its tracks again and again, and the times of the queue are written only when they change by a second or more

## 1.8.1

**A closer look at security**

We read again every question OpenRegia asks its database, every file it opens and every page it shows. Nothing was found that let a stranger in. These are the doors we made thicker.

- 🧱 Your browser now runs only the scripts made by OpenRegia, on every page. If words written by somebody else ever ended up in a page as code, they would stay words
- 🧩 The code you add to a public page lives there and nowhere else: when you open the control panel from that page, it is gone
- 🔒 With **Always send visitors to HTTPS** (System > Settings), browsers remember it and go there by themselves
- 📻 The [port of the streams](README.md#your-domain-and-https) (8000) answers over HTTPS too
- 🗝 Connections use only the ways of encrypting that stay closed even if one day somebody gets hold of the certificate, with a key exchange ready for the computers of tomorrow
- 🗄 Restoring a backup reads data and nothing else: a file prepared by somebody with bad intentions is refused
- 🎼 The files for players (.m3u and .pls) and the feeds of the podcasts give the HTTPS address when you open them over HTTPS

## 1.8.0

**Your listeners take part, and your keys are safe**

- ⏪ [Going back](docs/listeners.md#going-back): who listens on your page moves the cursor and hears the last minutes again, up to an hour. Off until you turn it on, because of the music licenses
- 🔎 ["What song was that?"](docs/listeners.md#what-song-was-that): a page for each day with everything that went on air. People write "yesterday around three", in their language, and find it
- 🎁 [Quizzes and prizes](docs/listeners.md#quizzes-and-prizes): ask a question on air, people answer on the page or in the comments of the lives, and OpenRegia finds who guessed first or draws a name
- 🏆 [Weekly chart](docs/listeners.md#weekly-chart): votes, requests and plays become a chart on your page, and it can go on air by itself, with a voice that presents it
- 💌 [Dedications](docs/listeners.md#dedications): the words that come with a request, on the page and in the video after your yes
- 🤝 [Shows in common](docs/shows.md#shows-in-common-with-other-radios): share a show with another OpenRegia station with a link. At the right time it moves over to yours, then goes back to its own music
- ✂️ [Editing a recording from its words](docs/shows.md#editing-a-recording-from-its-words): delete a sentence from the text and it leaves the sound too. Songs, long pauses and every "um" go away with one button
- 🧭 [Statistics that give advice](docs/statistics.md): what makes people leave or stay, and what to do about it, only when it is not chance
- 🔐 [Stream keys, tokens and passwords are encrypted](docs/encryption.md) in the database and in the backups. **Make your recovery code in System > Backups**: if the server is lost, it opens them again
- 🔏 [Signed versions](docs/encryption.md#signed-versions): `openregia.sh` checks that every image was made by our repository, and refuses the others
- 🔁 [Updates do not interrupt the lives](docs/live-video.md#updates-do-not-interrupt-the-lives) anymore: a small program keeps the platforms connected, with a "back in a moment" picture for those seconds. It works from the update after this one
- 📡 [One video for several platforms](docs/live-video.md#one-video-for-several-platforms): four lives cost the server as much as one
- 💤 [Sound encoded only while somebody listens](docs/sound.md#encoded-only-while-somebody-listens), if you want: less processor with many stations, and nobody waits longer
- 📈 [What the server is doing](docs/upkeep.md#what-the-server-is-doing): who uses the processor, lost frames, holes in the sound, the last seven days and a warning in time. For Prometheus and Grafana too
- 🌍 The interface is now translated from end to end in 14 languages

## 1.7.1

**The same radio, for much less work**

We went through all of OpenRegia again, one file at a time: what it uses, what was slow, what was hard to read. Nothing to learn and nothing to set: update, and your server breathes.

- 🪶 [Live video](docs/live-video.md#what-the-server-needs) takes about a third less processor, and its sound is closer to the original: a small program of ours makes it, with the encoder that Fraunhofer wrote for Android
- 🔊 The addresses that follow the connection of who listens (HLS) sound better too, and cost a fraction of before
- 📱 Your public page downloads about half the code: listeners get only their own part, without the control panel, and already compressed
- 🎙 [A live show does not end with the line](docs/shows.md#if-the-connection-drops) anymore: the Studio connects again by itself, with the same title and clock
- 🚦 When somebody else is already live, the Studio says so at once. It used to stay on "One moment" for ever
- 💤 OpenRegia asks its database far less when nothing happens, and Docker checks the containers a quarter of the times
- 📐 In the live video a long title with the lyrics no longer pushes the artist over the progress line
- 🗳 Turning off the vote for the next track also takes away the result still on show
- 📞 [Calls](docs/calls.md): the account asks Telegram for its groups only while you are choosing one
- 🎧 New podcasts start in your language, chosen among 40 instead of 6
- ♿️ With a screen reader the bar on top, the menu, the queue and the log are easier to find and to read
- 🧹 For who reads the code: it is divided by subject, with a function for every address of the API

## 1.7.0

**A radio that runs itself, and a studio with everything at hand**

- 🎛 [Jingle buttons](docs/studio.md#jingle-buttons) in the Studio: jingles, applause and effects over the music, with a click, with the keyboard or with a MIDI controller
- 🎙 [A radio voice](docs/studio.md#how-your-voice-sounds): four ready-made sounds, and the noise of the room goes away. Your browser does it, so the server does not notice
- 📩 [Voice messages from listeners](docs/studio.md#voice-messages-from-listeners), up to a minute from the public page. You hear them, read what they say, and put on air the ones you want
- 🗳 [Listeners choose the next track](docs/between-the-songs.md#listeners-choose-the-next-track), on your page and in the comments of the lives, with the votes in the video
- 🧠 [Playlists that fill themselves](docs/playlists.md#it-fills-by-itself): you write the rules, the right tracks come in and go out
- 🎚 [Mixing like a DJ](docs/playlists.md#mixing-like-a-dj): the next track goes well with the one on air and starts on the beat. Nothing is sped up or slowed down
- 🗣 [Automatic host](docs/between-the-songs.md#automatic-host): a voice introduces the tracks and says who asked for them when nobody is there
- 📰 [News](docs/between-the-songs.md#news): the voice reads the headlines of the sites you choose, with your jingle before and your music underneath
- ⚡️ [Automations](docs/automations.md): when something happens, do something. No code to write
- 📆 [The shifts of the DJs](docs/studio.md#the-shifts-of-the-djs): swap one, get a reminder on Telegram, see them in the calendar of the phone
- ⏰ [Alarm clock](docs/shows.md#alarm-clock) on the public page: people wake up with your station
- 🎞 [The video of a whole show](docs/live-video.md#the-video-of-a-whole-show), with cameras and covers, next to its recording
- 🛠 DJs who connect over IPv6 no longer stay locked out after a few wrong passwords, even once they typed the right one

## 1.6.4

**Every line read again, looking for ways in**

We read the whole code of OpenRegia looking for security holes and mistakes, and closed what we found. Nobody told us of a break-in, but **update**: some of these matter if several people work on your radio, or if your server is open to the internet.

- 🔐 Signing in: wrong passwords and codes are counted better, even when they come from many addresses, and a two-step verification code works only once. Password, email, passkeys and API keys can only be changed after signing in from the browser, not with an API key
- 👥 Who can do what: only administrators can write their own Liquidsoap code and scripts for the public page, or change the address, the certificate and the mail server of OpenRegia. Everybody else keeps what they already had
- 🧱 Addresses typed in the settings (webhooks, relays, remote music, live video) can no longer lead inside the server itself. When one changes, OpenRegia asks for its password again
- 📞 [Calls](docs/calls.md#who-can-bring-it-where): when somebody writes `/play` in a new group, the station waits for your yes instead of joining. The groups you already have keep working
- 🎵 Uploaded files are only opened as what they should be: music, video or pictures. Titles and names are cleaned before they reach the audio engine
- 🌐 Behind another proxy, the address of whoever visits can no longer be made up. With IPv6 the limits count the home, not the single device
- 🐳 Installed by hand, without a setup code? OpenRegia makes one and writes it in its log, so nobody else can create the first account. The database container has fewer rights
- 📦 Every release now takes the latest security corrections of Debian and of the libraries inside its images
- 🛟 Moving from AzuraCast checks names and addresses like the control panel does
- 🧹 Deleting a station also deletes its short videos and the transcripts of its live shows, which used to stay on the disk

## 1.6.3

**The call with your guests, and a place for every face**

- 🎛 [The call with your guests](docs/shows.md#guests-of-a-live-show) has its own panel in the Studio: a card for each person with their camera and how loud they are, who is on air, who is in the video, in what order, and the volume of each one
- 📐 [You choose where the cameras go](docs/shows.md#where-the-cameras-go) in the live video: large, in place of the cover, in a corner, or anywhere you drag them. Horizontal and vertical are arranged separately
- 👀 The Studio shows the live video before you go live, and what happens in it when nobody talks, when you do, with a guest or with three
- 📹 Guests can be in the video even when your camera is off
- ⚡ [The live video](docs/live-video.md#what-the-server-needs) uses about a third less processor at every quality, with the same picture: a picture identical to the one before is no longer encoded again
- 🔄 A page left open during an update loads itself again when nobody is listening or typing. It used to stay on the old version, where the bars of the live video could jump at random

## 1.6.2

**A few words live, seen and heard from the first to the last**

- 📹 [The camera](docs/shows.md#cameras) is in the video even when you go live for a few seconds: it used to disappear before its turn came. In a vertical video without the cover it shows up too
- 🖼 [Whoever watches on your page](docs/live-video.md#on-your-own-page) sees the camera inside the video their device draws, in step with what they hear, with no change of player. The server encodes it once for everybody
- ⏯ [After the live show](docs/shows.md#after-the-live-show) the track you interrupted goes on from where it was. In the Studio you choose each time whether to start a new one instead
- 🎨 [The editor for the live video](docs/live-video.md#the-look) changes the horizontal and the vertical video together, with and without lyrics. Whoever is watching sees the new look as soon as you save
- 🔊 [The voice of the announcements](docs/between-the-songs.md#announcements): when it is off, the window says why you cannot hear it and how to turn it on, also with a button
- 🪶 The page asks the server for a quarter of the data while it draws the video, and for nothing while it is hidden

## 1.6.1

**The first corrections from people who use it**

- 📹 [Cameras](docs/shows.md#cameras) show up a few seconds after you turn them on, even if nobody is talking yet, and on your own page too. On a phone you choose between front and back, instead of a list of lenses
- 🎯 Lips and sound match much sooner and better: the comparison ran 0.25% too fast. The video of a track finds its place better too
- 🎙 [Your voice from a phone](docs/shows.md#your-voice-in-the-studio) comes out in the center and at the right volume. On an iPhone it was only on the left, and very low
- 🔴 In every video "On air now" is red and blinks, like the light outside a studio
- 🛟 A mistake in drawing the video can no longer stop the radio. In a vertical live, a camera or a track with its own video did
- 🩺 [Check-up](docs/upkeep.md) is at the top of every page of the station
- 📐 No page is wider than the phone anymore
- 🎨 In the [editor for the live video](docs/live-video.md#the-look) every piece can be turned off and on again, and stays where it was. Logo and tagline can be added right there
- 📣 [Announcements](docs/between-the-songs.md#announcements): **Play it now** puts one on air at once, and the list shows the words it would say at this moment
- 🌦 The weather can be said for up to five cities, in a list you can edit
- 📱 [Remote control on Telegram](docs/remote-control.md): the menu follows what is on air by itself, with no need to press Refresh
- 💬 [The comments of the lives](docs/live-video.md#comments-of-the-lives): the notices no longer run out of their box, and say in plain words why a platform sends nothing
- ▶️ Unlisted lives on YouTube: paste the link of the live as its channel, and comments and viewers arrive. Pasting a new link no longer keeps reading the live of before
- 🎚 [The best each platform takes](docs/live-video.md#the-best-each-platform-takes): the unit is next to every number
- 🖼 The video that the device of whoever watches draws behaves like a video: its text cannot be selected or copied
- 🎛 [Live transmission data](docs/sound.md#what-is-going-out-right-now) fit in their window without scrolling, messages have an X to close them, and the title written before a show is no longer lost
- 📊 [OpenRegia and AzuraCast](docs/azuracast.md#how-much-they-ask-of-the-server): processor and memory measured again with this version

## 1.6.0

**Faces, short videos and a radio in your pocket**

- 📹 [Cameras in the live video](docs/shows.md#cameras): the host and the guests side by side while they talk, then the covers again when the music returns
- 🎬 [Short videos](docs/shows.md#short-videos-for-social-media) from the recordings of the shows, with the words lighting up as they are spoken. The words are recognized on your server, and nothing is sent to anyone
- 📱 [Remote control on Telegram](docs/remote-control.md): skip a track, turn a live on, read the messages, go on air with a voice message
- 💬 [The comments of every live](docs/live-video.md#comments-of-the-lives) in one list in the studio, and the ones you like in the video
- 🎨 [Editor for the live video](docs/live-video.md#the-look): drag cover, title, bars and lyrics where you want them
- 🎙 [Your voice between two songs](docs/between-the-songs.md#your-voice-between-two-songs), recorded hearing how one ends and the other starts
- 🗓 [Posters](docs/shows.md#posters) that announce a show by themselves on Telegram, Discord, Mastodon and the others
- 🧾 [Reports for collecting societies](docs/reports.md), with the missing composers, labels and codes looked up on MusicBrainz
- 🩺 [Check-up](docs/upkeep.md): one button tries the sound, the domain, the ports, the platforms and the server, and says what to fix
- ⬆️ [Updates from the control panel](docs/upkeep.md#updates). If a new version does not start, everything goes back by itself, from the command line too
- 📦 [Moving from AzuraCast](docs/azuracast.md#moving-your-stations-here) with its backup file: stations, music, playlists, schedule and DJs with their passwords
- 🛰 Guests get in [from any network](docs/shows.md#when-a-guest-cannot-connect), with no relay to install

Fixed:

- 🎞 The video of a track no longer disappears when the text around it changes

![The host and a guest side by side in the live video](docs/releases/1.6.0/channel/2-camera.jpg)
![A short video, with the words lighting up as they are spoken](docs/releases/1.6.0/channel/3-clips.jpg)
![The remote control on Telegram: skip, messages, live video and a voice message on air](docs/releases/1.6.0/channel/4-remote.jpg)

## 1.5.1

**The music comes first**

- 🛡 If the database is slow or stops for a while, nobody who listens notices: tracks keep changing on time, and new listeners still get in
- 🎥 A live video that no platform accepts, like one with an expired key, stops using the processor, and leaves again by itself as soon as it is accepted
- 🐢 Studying new music never takes the processor away from what is on air
- 🪶 The archive of the countries stays on the disk instead of filling the memory

## 1.5.0

**Shows, guests and a bigger control panel**

- 🎙 Guests join your live show from their own browser, with a link and nothing to install: [how it works](docs/shows.md)
- ⭐️ A page for every show, with hosts, times and past episodes, and an alert on the phone when it starts
- 💰 [Sponsors](docs/between-the-songs.md): recordings spread over the day, competitors kept apart, and a report to hand over
- 🗣 Announcements: a synthetic voice says the time, the weather or what you write
- 👍 The songs people vote for come back sooner, as much as you decide
- 📊 How many people follow you on Telegram, YouTube, Twitch and Kick, in the statistics
- 🎥 On your page, the live video is drawn by the device of whoever watches: always sharp, in time with the radio, and free for your server
- 🎧 A window that measures what goes out right now, and [one single compression](docs/sound.md) between your files and the listeners
- 🪶 Listeners weigh a quarter of what they did: 500 people take 13% of one processor core ([measured](docs/azuracast.md))
- 🛟 Wrong Liquidsoap code of your own no longer silences the station after a restart: it goes on without, and tells you
- 👥 More than one artist for each track
- 🔎 The control panel fills the whole screen, and grows to the size you like

![Guests join with a link: the host puts them on air from the studio](docs/releases/1.5.0/guests.jpg)
![The page of a show, and the alert when it starts](docs/releases/1.5.0/shows.jpg)
![An announcement read by the synthetic voice, and the sponsors spread over the day](docs/releases/1.5.0/sponsors.jpg)

## 1.4.4

**Live video at the most every platform takes**

- 🎚 Every platform now offers all its qualities, from 360p up to the best it accepts: 2160p on YouTube and on any other address, 1080p on Twitch, Instagram, Facebook, Kick and TikTok
- 📈 Every quality goes out at the most the platform accepts for that size. Instagram gets up to 6 Mbit/s of picture and 256 kbit/s of sound
- 📏 Twitch, Instagram, Facebook and Kick get a constant weight, the way they work best
- 📺 Telegram gets 720p, the size it shows every live at: 1080p ones were shrunk and blurred on its servers
- 📖 [The guide](docs/live-video.md) has a table with the limits of every platform

## 1.4.3

- 👋 Live video: a stream is now closed properly when you turn it off, change it or update the server. Platforms such as Telegram kept waiting for the old one, and the next could show an empty picture
- ⏳ After a broken connection OpenRegia waits until the platform has let the old stream go
- 📶 A network that stops for a few seconds no longer restarts the live

## 1.4.2

- 🔊 Live video: the sound on Telegram no longer plays in slow motion. Every platform now receives the exact format of the sound from the very first byte of the live

## 1.4.1

- 🔊 The sound of the Telegram live no longer slows down or drifts away from the picture
- 📞 Telegram calls in stereo at 510 kbit/s, with 1080p video

## 1.4.0

**The public page, your way**

- 🎨 Six [themes](docs/themes.md) for the public page: Classic, Tuning dial, Poster, Cassette, Sky and Album cover
- ✏️ An editor to make your own theme by dragging blocks, from a computer or a phone
- 🖼 The images of the public page are kept when the address of a station changes, and copied with a duplicated station
- 🤝 The live video and the radio never play together on the public page
- 🔗 The install scripts show the domain as the address once it works

![Six themes for the public page](docs/releases/1.4.0/themes.jpg)
![The theme editor](docs/releases/1.4.0/theme-editor.jpg)

## 1.3.0

**The radio becomes a video**

- 🎥 [Live video](docs/live-video.md) on YouTube, Twitch, Instagram and others, with a switchable quality. OpenRegia draws the picture by itself
- 🎤 Scrolling lyrics in the live video
- 📞 The station in the [calls](docs/calls.md) of Telegram and Discord
- 🌍 Turkish, simplified Chinese and Japanese: 17 languages
- 📖 Every guide in Italian too

![The live video with scrolling lyrics](docs/releases/1.3.0/live-video.jpg)

## 1.2.0

**A radio that does not stop**

- 🛟 [Standby server](docs/standby-server.md): a second installation copies everything and goes on air by itself when the first one stops, moving the domain through Cloudflare
- 💾 [External storage](docs/storage.md): move a library to an SFTP server or an S3 bucket while the station plays, and keep a second copy that steps in by itself
- 📻 A main station for the front page, and recommendations between stations with their own times, place and form
- 🎛 Qualities, addresses, sound and delay together in one page, with ready-made sets
- 🌍 14 languages, with Neapolitan, Barese and Venetian among them

## 1.1.1

- ⚡️ Pages open at once on phones, long forms no longer freeze Safari, and every page fits the screen
- 🌙 A sun and moon button switches between light and dark
- ⏯ The play button next to the recent tracks and the download buttons are off until you turn them on: playing or downloading a chosen track usually needs a different license

## 1.1.0

- 🌍 The interface can be translated: every text is in one file per language
- 🌙 Light, dark and system themes everywhere, public pages included
- ⏱ Listeners hear a skip after about 2 seconds and a live voice after about 3. The delay can be adjusted for each station
- 🎧 New stations start at MP3 320 kbps, with an automatic quality at 64, 128 and 320 kbps

![The control panel in the dark theme](docs/releases/1.1.0/dark.jpg)

## 1.0.1

- 🔒 HTTPS: the server notices by itself when the domain arrives, and gets the certificate

## 1.0.0

**Your own web radio, on your own server**

- 🎶 AutoDJ with playlists, jingles and a weekly calendar. Every track in the queue tells you why it was picked
- 🎙 Live shows from the browser, with two decks and a microphone, or from BUTT, Mixxx and Shoutcast software
- 🌐 A public page with player, requests, votes and messages, podcasts, statistics and airplay reports
- ❤️ Free and open source, installed with one command

![The control panel](docs/releases/1.0.0/overview.jpg)
![The studio in the browser](docs/releases/1.0.0/studio.jpg)
