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
