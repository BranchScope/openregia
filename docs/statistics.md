# Statistics that give advice

**Statistics > Advice**, from version 1.8.0, reads the last 60 days and says what is worth changing, each time with the numbers it comes from:

- **During “Night drive” many people leave: play it less often.** 31 people left during 14 plays. At the same hours, about 12 usually do.
- **Every day, 9:00–10:00: try more rock.** Only 18 people left during 40 plays, about 35 usually do. Now it is 22% of the music at that hour.
- **Sunday, 18:00–19:00: it is your best hour, and nobody is at the microphone.** Put a show there.

It looks at tracks, playlists, kinds of music for each hour of the week, sponsors, announcements, jingles and live shows.

## How it works

For everything that goes on air OpenRegia knows how many people were listening and how many left meanwhile. It compares them with how many leave at that hour, with that many people, whatever is on. A long track or a crowded hour is not blamed for being long or crowded.

- **Chance is kept out.** On a small station a track can look bad for a week and be innocent. Advice appears only when chance can hardly explain the difference, and each kind shows three at most. It is better to say nothing than to say something false.
- **It needs people who leave**: at least 100 in 60 days. Until then the page says how many there are.
- **Who comes back within two minutes never left**: a tunnel, or a phone that changed network.
- **A restart of the server is nobody's fault**: when everybody disappears at the same instant, that track is left out.
- It costs nothing while you don't open it. The answer is made at most once an hour.

Advice says what happened together, not why. If people leave during the track before the news, it may be the news. Listen, change one thing at a time, and look again after a few weeks.

The statistics have to be on, under **System > Settings**. The anonymous ones are enough. Kinds of music come from the **Genre** of the files, so it helps to fill it in.

## Hearts

**Statistics > Hearts**, from version 1.13.0, shows which tracks stay in people's hearts, once [My tracks](listeners.md#my-tracks) is on. There are three lists:

- **In people's hearts**: how many people keep each track among their own, today.
- **Left in this period**: only the hearts left in the days you chose above.
- **Heard a lot, few hearts**: tracks that many people heard and hardly anybody keeps. OpenRegia works out how many hearts a track would have if it were like the others, from how many people were listening each time it played. A track is here only when chance can hardly explain the difference: less than once in a hundred. On a small station this list stays empty for a while, and that is the honest answer.

**Make a playlist** makes one that fills by itself with the tracks that have at least as many hearts as you say, and keeps itself up to date. It starts turned off, so you can look at it first. The same rule, **Hearts**, is there for any [playlist that fills by itself](playlists.md#it-fills-by-itself).

Remember whose hearts they are: of the people who open your page, not of everybody who listens. When somebody deletes their list, its hearts leave these numbers too.

## The month on one page

**Statistics > Month**, from version 1.11.0, tells a whole month on one page: hours listened, different people, how long they stay, the best day and the best hour, the shows and tracks heard most, what makes people leave, where they listen from, what was new, and up to three things to try next month. Everything is compared with the month before and, once there is one, with the same month a year earlier. Months of different lengths are compared by the day.

It reads well on a phone, and **Print or save as PDF** puts it on two sheets.

**It can arrive by itself.** Press **Who receives it**, turn on the sending and write the addresses. On the 1st of every month at 8:00 in the morning, in the time zone of the station, the page of the month that just ended leaves by email, and on the [remote control on Telegram](remote-control.md) for whoever can see the statistics. Each page leaves once. If the server was off at that hour it leaves when it is back, and if the email server refuses it OpenRegia tries again for about two days and then shows the reason. The first page after you turn it on is the one of the current month. **Send it now** sends the last one right away.

Email needs a mail server, under **System > Settings**.

**Each sponsor has their own version.** Choose the sponsor in **Written for**: how many times they were on air, on which days and at what hours, how many people heard them from beginning to end, and where those people were. It says nothing about the other sponsors, and there is no advice. Write the sponsor's address under **Who receives it** and they get it every month they were on air.

**Private links.** The messages carry a link that opens the page without an account. Who has a link sees only the months that are over. **Share the link**, above the page, makes the link, ready to copy. There you can also make a new one, and the one before stops working, or close it. With a sponsor chosen in **Written for**, it is the link of that sponsor.

What to know:

- With few listens the page says that people are too few, and doesn't invent a best day.
- A month that is over is counted once and then kept as it is, even after the single listens are deleted. Of a month whose listens were already deleted only the hours are left.
- With the anonymous statistics nobody can tell whether somebody came back another day: the page shows how many people there are in a day, on average. Places are missing too.
- A sponsor doesn't see places with fewer than three people.
- Who follows on another platform counts in the hours, not among the different people.
- On a very large station, with hundreds of thousands of listens a month, the first opening of a month can take a minute.

## The story of the year

**Statistics > Year**, from version 1.19.0, tells the year of your station as a story: how long people listened all together, the month, the day and the hour they liked most, the sleepless night, the moment with the most people, what went on air, the first song of the year, the shows and the songs heard most, the hearts. At the end there is a **picture to share**, tall for stories or square.

From January to June it opens on the year that has just ended, otherwise on the one in progress. Choose another one at the top right.

**Only your team sees it, until you say so.** Under **What it tells** turn off the parts you want to keep for yourself, and write a few words of your own if you like: they open the story. Then press **Put it on the public page**: the story gets its own address, `https://radio.example.com/your-station/year/2026`, and the public page a link to it at the bottom. **Take it off the page** closes it again.

Each listener has their own too, under **My tracks**: see [Their year](listeners.md#their-year).

What to know:

- It is made of the numbers OpenRegia already keeps, and adds nothing about people. It doesn't tell how many different people listened in a year, because single listens are deleted before the year is over.
- A part you hide isn't in the page at all, not even in its code. If you hide how long people listened, the other parts don't say any hours either.
- A song shows its hearts only when at least three people left one.
- A year that is over is counted once, the first time somebody opens it, and then stays as it is. If the played tracks are kept for less than a year, the older ones are missing.
- Who watches or listens on other platforms counts in the hours, when their numbers are [turned on](reports.md).

## Podcasts, counted properly

**Statistics > Podcasts**, from version 1.16.0, says how many people really listened to your episodes: by day, episode, app, country and device. Choose the period above and, if you have several, the podcast. **CSV** downloads the table of the episodes.

A **listen** is one person who took at least one minute of the sound of an episode. The same person counts once a day for each episode. These are the rules that advertisers use (IAB Podcast Measurement Technical Guidelines 2.2), so it is the number to give to a sponsor:

- An app that takes an episode in a hundred pieces is one listen. The pieces are put together, and a second taken twice counts once.
- The title and the cover at the beginning of a file are not sound, and do not count towards the minute.
- Robots that say who they are, search engines and programs that only look whether the file is there stay out. So does an Apple Watch that copies what the phone already has.
- Of an episode shorter than a minute the whole file is needed.

Next to it there are the **requests for the file**: every time a program asked for it, robots and pieces included. Many simple counters show that number, and it is always higher. If you come from one of them, your listeners did not go down: it is another way of counting.

What to know:

- A person is an internet address together with an app. Two people with the same app behind the same Wi-Fi are one, and somebody who goes from home to the street is two. It is so for everybody who counts podcasts.
- Taking is not hearing: many apps download an episode that nobody opens. Only your public page knows what came out of the speakers, and it is in **Heard on your page**.
- Platforms that copy the episodes and give them from their own servers, as YouTube does, show their numbers to you there. OpenRegia cannot see them.
- OpenRegia follows the rules, but has no certificate, and it does not use the paid lists of addresses of data centers.
- The count starts from the day you update to 1.16.0. Listens of your own team on the public page count too; those from the control panel do not.
- Addresses are never written down: only a fingerprint, another one each day, which goes away with the listens after the time you chose under **System > Settings**. How many they were stays.

## How many on Saturday night?

**Statistics > Forecast**, from version 1.16.0, says how many people will listen in each hour of the next seven days: the best hour of the week, a chart, and the best hour of each day.

It looks at the same hours of the weeks before, up to sixteen, and at whether you are growing. A public holiday counts as a Sunday: the country comes from the time zone of the station, and you can choose another one, or none. The holidays of 37 countries are there, only those that hold in the whole country.

The line is the forecast, and the **band** around it is where the truth ends up eight times out of ten. It is as wide as the forecast was wrong in the last weeks: on a station where every week is different it is wide, and that is the honest answer. Under the page you read how much it was wrong.

**A notice when something is broken.** Turn on **Tell me when far fewer people than usual listen**. When for 20 minutes in a row there are far fewer people than the lower side of the band, so few that chance hardly explains it, a message leaves on the [remote control on Telegram](remote-control.md) for those who can see the statistics. Most of the time it is a fault nobody has noticed: a stream without sound, a broken page, an app with the old address. It writes once, and again only after things have been normal for a quarter of an hour. For an email or a notification on the phone choose the event **Far fewer people than usual are listening** under **Integrations > Notifications**, and for something that happens by itself choose it in the [automations](automations.md).

What to know:

- It needs at least four weeks of listening. Before that, and with fewer than two people on average, it says nothing.
- The notice needs at least five people usually there at that hour. With ten or twenty people only a fault that takes almost everybody away can be told from chance.
- It doesn't know about special events: a match, an interview, a strike. You do.
- It counts who listens to your streams, not who follows on YouTube or on the other platforms.
- If the server is off it cannot write: for that there is [an eye from outside](notifications.md#an-eye-from-outside).

## Everything about a track

_From version 1.18.0._ Every track has a page of its own. Press its name in **Statistics > History**, in **Hearts** or in the **Weekly chart**; in the library open the track and press **Everything about this track**. On one page you find:

- how many times it was on air, the first and the last, month by month and at what time of day;
- how many people were listening on average, next to how many there usually are at those hours;
- **Who stays and who leaves**: of those who were there when the track began, how many are still there at each moment, next to the other tracks of the same length. It needs at least 20 people, all the times together, in the last six months;
- votes, hearts, requests and its best place in the chart;
- its words, if they are in the file or were already found;
- **Other versions you have**: the same recording in another file, the live one, the remix, and who else sings a song with that title.

A track that was cut by a live show, or skipped in its first seconds, does not count for who stays: everybody would seem to have left. If you deleted the file, the page shows what the history remembers.

Who can only look at the station sees the track, its words and its versions. The numbers are for who can see the statistics.

## The curve of a show and of an episode

**Statistics > Minute by minute**, from version 1.16.0, shows who comes in and who leaves in every minute, next to what was on and to the words.

Choose a show: there are the live shows of the last three months and the shows made of playlists of the last two weeks. With **Choose day and hours** you look at any other moment, up to twelve hours. The line is how many people are there. Under it, upwards who came in, downwards who left, then the tracks, the jingles and the sponsors, and where somebody is talking. Go over it with the mouse, a finger or the arrow keys to read one minute.

Below are **the minutes that matter**: the ones when many more people than usual left or came in, so many that chance hardly explains it, three of each kind at most. Each one says what was on and, if the recording was [written down](shows.md#editing-a-recording-from-its-words), what was being said.

**For an episode of a podcast** the page says what is known and what is not:

- on your public page the player tells which minutes came out of the speakers: the line is made of these people only;
- some apps take the sound in pieces while they play it: the dots say how far they got, at most;
- the other apps download everything at once, and nobody, neither you nor the big platforms that host podcasts, can know from the file what was heard. The page says how many they are.

The link is also next to each episode in **Statistics > Podcasts**.

What to know:

- With fewer than 20 people the curve is drawn, but no minute is pointed out: two people who leave together are not a judgment.
- Whoever is back within two minutes never left, and who stays less than half a minute never came.
- When everybody leaves at the same instant it was the server or its network: the page says so and doesn't count it.
- Players keep some seconds in reserve: people hear things a little after the clock of the studio, some of them half a minute after.
- It counts who listens to your streams, not who follows on other platforms. When the statistics are off there is nothing to draw.
- The curve says what happened together, not why.

## Does it keep more people?

**Statistics > Experiments**, from version 1.16.0, compares two versions of one thing: two clocks, two playlists at the same hours, or two jingles. They take turns, a day each, for at least two weeks. In the end you read which one kept more people, and whether the difference is real or can be chance.

1. Prepare the new version: a clock, a playlist that is turned off, or a jingle in a playlist of jingles, even one that is turned off.
2. Press **New experiment**, choose A, the one of now, and B, the new one, and for how long. To try whether a clock is useful at all, choose **No clock** as A.
3. Read what is going to happen and press **Start the experiment**. It begins at midnight.

On the days of B the new version takes the place of the old one: the same hours, the same turn among the other playlists. **Nothing you have set up is changed**: when the experiment ends, or when you press **Stop**, the program is right away what it was before. The [dress rehearsal](clock.md#the-dress-rehearsal) shows both, each on its days.

**How it decides.** It counts the people who leave for every hour of listening, in the hours when what you compare is on. For a jingle it looks at the three minutes from its start. In two weeks every weekday has both versions, and a Monday is compared with a Monday. Then it asks how often two identical versions would differ as much by chance: fewer than 5 times out of 100, and it says who won. Otherwise it says that it can be chance, and how big a difference had to be to be seen.

What to know:

- Until the end it doesn't say who is ahead. Whoever looks every day and stops when they like the numbers always finds something.
- At least six pairs of days and 50 people who leave are needed for each version. With fewer it says **Too little to tell**.
- In trials on invented data, with 30 people on average for twelve hours a day, two weeks are enough to see 30% fewer people leaving, four weeks for 15%. Two identical versions were told apart by mistake about 5 times out of 100: that is what the limit means.
- The hours with a live show don't count, and neither do the moments when the server sent everybody away.
- One experiment at a time. What happens around it, a holiday, a match, counts as chance: with more weeks it weighs less.
- It counts who listens to your streams, and it needs the statistics turned on.
- When you have the answer, making the new version permanent is up to you, under **Programming > Schedule** or **Programming > Playlists**.
