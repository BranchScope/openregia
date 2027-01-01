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
