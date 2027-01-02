# The clock of the radio, and the dress rehearsal

_From version 1.10.0._ Two pages under **Programming > Schedule**, next to the calendar. The calendar says which playlist is on at a given hour. The **Clock** says what happens inside that hour, and the **Dress rehearsal** shows what would go on air, before it does.

## The clock

Draw a typical hour once, and the station does it by itself in all the hours you choose: the station ID at :00, a hit at :02, the news at :30.

![The Clock page: a wheel of an hour with colored slices, the list of its moments, and the week with the hours in which it holds](img/clock.webp)

1. Open **Clock** and press **New clock**.
2. Touch the wheel where something should play, or press **Add a moment**. Each moment has its minute and what plays: tracks from a playlist, an announcement or the usual rotation. For the station ID, make a playlist with only that in it.
3. Under **How much**, choose how many tracks in a row, or **Until the next change** to go on until the moment after it.
4. Under **When it holds**, paint the hours of the week. In the others the station plays as it always has.

- **On the dot** fades out the track on air at that minute. When it is off, the moment waits for the track to end.
- To arrive on time without cutting anything, OpenRegia looks at the clock twelve minutes ahead and chooses tracks of the right length.
- If a moment cannot start, because a DJ is live for example, it plays afterwards. After a quarter of an hour it is left out: the news of half past are no good at ten to.
- A song that a listener asked for, and you accepted, waits for the moments of the clock. If one of them is on the dot and would cut the song, the song plays after it.
- An hour has one clock: the last one you save takes it.
- DJs, sponsors, and the playlists that play every few tracks go on as always. The rules on repeated songs and artists too.

Without a clock nothing changes.

## The dress rehearsal

The page opens with the next three hours. For another time choose a day and an hour in the next two weeks and press **Start the rehearsal**, or press **Saturday night**. In the calendar, **See it track by track** does the same for the day you are looking at. In a second you read what would go on air, up to 24 hours, minute by minute. Touch a track to read why it was chosen and to open the playlist it comes from.

At the top, **What to look at** lists what is better fixed first:

- a gap, with nothing to play;
- a song or an artist that comes back too soon;
- two playlists or two shows at the same time;
- a playlist in the schedule with no tracks in it;
- a moment of the clock that arrives late, or never;
- a sponsor that would not get all its plays.

It is worked out by the same program that chooses the music for real, on a copy of its notes: nothing changes on air, and no track is used up. It stays an example, because playlists in random order, requests, votes and live shows can change it. The hours and the order of the clock stay as you see them.

## Special periods

_From version 1.19.0._ **Programming > Schedule > Special periods.** Prepare the programming of Christmas, of a festival or of the summer when you have the time. It begins on the date you say, and when it is over everything is as it was before.

1. Make what you need and leave it off: the playlist with the Christmas songs, the clock of the holidays. They stay off for the rest of the year.
2. Open **Special periods** and press **Prepare a period**. Write its name, when it begins and the last day. With midnight as its end, the last day is whole.
3. Choose only what is different from usual:
   - **Playlists**: on at their usual times, on at other times, or off. With **The usual music stops** only the playlists turned on here play, and the jingles.
   - **Clocks**: one turned on here comes before the usual ones, in its hours.
   - **DJs**: other turns, or none.
   - **Theme** of the public page: it wears this one for the period. Jingles are playlists, so the ones of Christmas turn on like the others.
4. Press **See it track by track**: the dress rehearsal shows the period as it would go on air, even if it is months away or you have not finished it.
5. Turn on **It's ready**. Until then nothing happens on the date you chose.

When it begins and when it is over, whoever can see the reports gets a message on the [remote control on Telegram](remote-control.md). The calendar already shows the days of the period as they will be.

- **Stop it now** brings everything back at once. So does deleting it.
- **Use it again next year**, in its menu, makes a copy on the same dates a year later. It is a draft, for you to look at.
- Two periods can be one inside the other, such as New Year's Eve inside Christmas. Where they both change something, the one that began last decides. When it ends, the other one is back.

**Good to know**

- Nothing of what you set up is written over. A period lies on top of it while it lasts, so there is nothing to put back, even if the server was off when it ended.
- While it is on, the pages of playlists, schedule, clock, DJs and public page say so at the top. What you change there is the usual programming, and you hear it when the period is over.
- The track on air is not cut: the new programming begins with the next one. A playlist or a clock on the dot still arrives on the dot.
- The rehearsal of a day more than two weeks away does not know what will have played until then, so songs may come back sooner than they really would.
- The nights of the [events](shows.md) stay where they are, and the sponsors go on. So do the playlists with the date of a single day as their time, such as a [show in pieces](going-live.md): **The usual music stops** does not touch them.
- A period lasts a year at most. Dates and hours are those of the station.

## The test channel

_From version 1.14.0._ **Programming > Schedule > Test channel.** A hidden address where you hear what is not on air yet: on the computer, on the phone, in the car. The station goes on as usual, and nobody else notices.

1. Choose what to hear: a **playlist**, or **a time of the schedule** within two weeks.
2. Choose the sound: the one of the station, or another one. From **Audio > By ear**, the button **Hear it on the phone or in the car** opens the channel for an hour with the sound you are making, before you save it.
3. Choose how long the address works, from 1 to 24 hours, and press **Open the test channel**.
4. Listen in the page, or point the camera of the phone at the square. **Skip the track** takes you to the next one.

You hear the tracks as they would go on air: the crossfade, the transitions you fixed, the volume and the processing are the same.

**Good to know**

- The address holds a long random code. Whoever has it can listen without signing in, so send it only to those who have to hear it. **Close it** makes it stop at once.
- One channel for each station: when you open another one, the address of before stops working. Up to five people can listen to it together, and three channels can play at the same time on a server.
- It takes nothing while nobody listens: its audio engine starts with the first person, in a second or two, and stops half a minute after the last one. Then the next person hears it from the beginning.
- A time of the schedule is a forecast, like the dress rehearsal: you hear three hours, without the live shows and the streams from outside. Of a playlist you hear at most 200 tracks. After that they begin again.
- Who listens there does not count among the listeners, and the tracks do not enter the history.
- The address does not survive a restart or an update of OpenRegia: open it again.

## The rotation of a big station

_From version 1.12.0._ **Programming > Schedule > Rotation.** New music plays often, then less and less, then it becomes a classic. It is how the big stations make a song known, and here it goes on by itself.

1. Choose how much new music you want: **A little new music**, **Like a big station** or **Hits, over and over**. Under each one you read for how many weeks and how many times a day.
2. Look at **The tracks you already have**. If you have just filled the library, leave **They are all classics**: new music is what you add from today on. Otherwise they count from the day they arrived, and a track whose year is older than last year starts as a classic.
3. Press **Save**.

From then on a new track starts in the first group, moves on when its weeks are over, and after the last group it is a classic. The classics play in the time that is left, which is at least a quarter of the day.

- **Change the groups, the weeks and the plays a day** has the numbers: up to six groups, each with its name.
- **New music, track by track** says in which group each track is, until when, and how many times it played in the last 24 hours. There you move a track by hand. **Move a track** brings an old one back among the new, or makes a new one a classic.
- While the rotation is on, the AutoDJ never plays the same artist twice in a row, nor two tracks that are too much alike in speed, key and energy, as long as something else can play: with a single artist there is no choice. A listener's request, the clock, or a track you put in the queue by hand can also do it.
- It works on the playlists of tracks that play in general or at certain hours. Jingles, playlists in order and those that play every few tracks go on as always. So do the clock, the sponsors, the requests, and the weights among your playlists. Votes count only among the classics.
- If you ask for more plays than a day can hold, the page tells you by how much each track slows down.
- With few artists the new tracks play a little less than asked, because they wait for theirs to have rested. In a trial with 30 tracks and eight artists, a new track that had to play five times a day played four and a half times on average, and between three and six.

Turn it off with **No rotation**: every track goes back to playing as often as its playlist says.

## The energy of the day

_From version 1.12.0._ **Programming > Schedule > Energy of the day.** Draw how calm or how charged each hour should be: quiet in the morning, loud on Saturday night. The music follows.

1. Choose a day and draw on the curve with a finger or the mouse. With the keyboard, left and right choose the hour, up and down change it. There is a week already drawn to start from, and **The same every day** copies the day you are looking at.
2. Turn on **The music follows the curve** and press **Save**.

The server then listens to the tracks of your playlists, once each, when it has time to spare: about a second per track on a normal computer, and it stops to wait while somebody is live. The page says how many are left. Until a track is measured, it counts as one in the middle.

- The numbers compare your tracks with each other: 0 is the calmest you have, 100 the most charged. **What calm and charged mean, with your music** lets you hear some of each.
- The server looks at how much happens every second, how bright the sound is and how little it rests. The volume of the file doesn't count. It is not the taste of a person: a song that is moving but quiet is calm for it.
- The curve chooses among the tracks that can play at that moment. Playlists, the clock, the rotation and the limits on repeats come first, so with little music it can only get close.
- The short lines on the curve are the tracks that really played on that day of the week, the last time. Touch an hour to read which ones.

It was tried on sounds made for the tests, from a lullaby to a dance floor, and not on a library of real music. If a track seems out of place to you, the samples on the page are the quickest way to see how yours was understood.

## The transitions, heard in advance

_From version 1.12.0._ **Programming > Schedule > Transitions.** Hear how the tracks of tomorrow go one into the other, in a few minutes, and fix the ones you don't like.

1. The page opens with an hour of tomorrow morning. Choose another day, another hour or a longer time if you like.
2. Press **Listen to them all**. For each pair you hear the last eight seconds of one track and the first eight of the next, with the crossfade and the sound of your station. Each one takes a second or two to prepare, and the next is prepared while you listen.
3. If you don't like one, press **Fix it**. Choose how long the two play together, where the first ends and where the second starts. **Listen to how it sounds** lets you hear it before you save.

When you save, choose how far it holds:

- **Only when these two meet**: every time the second one follows the first. It is in the list **The transitions you fixed**, and you can go back to automatic whenever you like.
- **Every time, for both tracks**: the first always ends like that, and the second always starts there. It changes the two tracks, as their window in **Music** does, and it takes the permission on the music. It isn't offered for two tracks mixed on the beat.

**Good to know**

- It is a forecast, like the dress rehearsal. A request, a live show or the luck of the draw can change who meets whom. What you fix holds whenever those two meet, tomorrow or in a month.
- The list shows each pair once, at most sixty, with how many times they meet. Jingles are left out, unless you turn them on.
- With the smart crossfade, two tracks that are both very loud play one after the other: you hear it in the preview too.
- While OpenRegia updates itself the tracks play one after the other, without a crossfade: then what you fixed only says where the first ends and where the second starts.
- Nothing is prepared until you press a button, and one at a time. What was prepared is deleted after a day.

## A week in ten minutes

_From version 1.20.0._ Under **Programming > Schedule > A week in ten minutes** you answer a few questions, and a whole week is ready: playlists that fill by themselves, their hours, the clocks with the jingles, the energy of the day. You correct it, hear how it would go, and only then put it on air. Until then nothing changes, and the draft waits in your browser even if you leave the page.

**The questions.** What kind of station it is, who listens above all, how much talking, how many new songs. Folded below them, for who needs them:

- **Genres that never play**
- **Songs in our language**: a track doesn't say which language it is in, so you point at the folder or the genre where yours are, and how often they come back
- **Who goes live, and when**: the DJs must be there already, under **Live shows > DJs and recordings**. The hours they have today stay as they are. Until they connect, the music of the week goes on
- **What you have already**: what is ticked stays on air at its times, and the week leaves those minutes free. The playlists of your shows are ticked from the start

**The week.** OpenRegia looks at your library: which genres there are, from which years, how many hours, how much energy. Each part of the day gets the music that suits it, and where there is too little it says so instead of pretending. It writes, for example, that a playlist has 3 hours of music for 7 hours a day.

To change it, choose some music and drag over the hours. With the keyboard the arrows move, the space bar paints, and the arrows with Shift paint as they go. The names of the playlists can be changed under **The playlists of this week**.

**Try it, track by track** shows three hours of any day, as the [dress rehearsal](#the-dress-rehearsal) does.

**Put it on air** lists what is switched off, and asks. It is one change: **Undo** in the message, or in **Station > Log**, takes all of it back. The playlists and the clocks you had are switched off, never deleted. From then on everything the week made has its own page, like the things you make by hand.

What to know:

- the parts of the day have different music only if the tracks say their genre, or their year for **The songs of the past**. Otherwise the same music plays all week, and only the energy changes
- to know the energy of a track the server has to listen to it. It does it slowly, once the week is on air: with thousands of tracks it takes days
- spoken files are found by their genre (podcast, speech, interview and the like), and play at the same minutes of every hour
- announcements, sponsors, special periods and jingles with hours of their own are not touched
- from 50 hours of music on, who listens all day doesn't notice that the tracks come back
