# Going live: OBS, your phone, two hosts and phone calls

_From version 1.10.0._ The microphone of the **Studio** is one way to go on air. Here are the others, and what helps you while you talk. Everything is under **Live shows** in the menu, and nothing is on until you use it.

## The rundown and the prompter

Under **Rundowns** you write what happens in the show: talk, tracks, jingles, guests, breaks, each with how long it lasts. The page adds up the times and tells you at what time each item begins.

![A rundown with four items and their times, and next to it the same rundown on a phone, as a prompter with big white words on black](img/rundown.webp)

1. Press **New rundown** and add the first thing you will do. For something you say, write the text too: OpenRegia tells you how long it takes to read.
2. Save, then point the camera of your phone at the code of **The prompter on the phone**. The phone shows the text of the item you are at, large, and what comes next.
3. When the show starts press **Start the show**, on the phone or on the computer. From then on it says whether you are on time, early or late.

- The text can scroll by itself, slower or faster, and be larger or smaller. **Mirror** turns it around for a prompter with a glass.
- With a track in the rundown there is **Play it next**, which puts it in the queue.
- The times are only written beside each item: nothing starts by itself.
- Whoever has the link of the prompter sees that rundown and moves it on, and nothing else. **Change the link** closes the old one.

## From your phone, on a line that comes and goes

Go live from the phone as from the computer: the **Studio** for those who manage the station, `your-domain/station/dj` for the DJs. On the phone choose **Keep it as an app** and it stays on the Home Screen, without the bars of the browser.

**The line of this device**, in the box where you go live, says how much reserve listeners have when your line drops:

| Choice | When |
|---|---|
| Steady: listeners hear you at once | At home, with a cable or good Wi-Fi |
| It may drop: 4 seconds of reserve | The usual choice on phones |
| It drops often: 10 seconds of reserve | On a train, in the middle of a crowd |

From version 1.20.1 your first words go out about 3 seconds sooner. In our test, with 3 seconds of reserve, they were heard after 4.6 seconds instead of 7.8.

If the line drops for less than the reserve, nobody hears it. If it drops for longer, people hear the music of the station, then you again. Go on talking: the phone keeps what you say and sends it when the line is back, so **nothing is missing from the recording**. If you close the page too early, the next time it says that part of a show is still on that phone, and **Send what is missing** sends it.

The page has to stay in front: phones stop the microphone of a page that you leave.

## A DJ with their own program

BUTT, Mixxx and the other programs for DJs connect with a username and a password. Under **DJs and recordings** press **New DJ**: when you save, a window shows what goes in the settings of the program, and **Copy it all** puts it in one message to send them. Later it is in **How to connect**, without the password, which nobody can read again.

- While they are live the page says so, and **Disconnect** takes them off the air.
- When you delete a DJ you choose whether their recordings stay or go too. Those that stay keep the name of the DJ.

## From OBS and other video programs

You direct in OBS, with your scenes and your cameras, and the station sends it everywhere: the sound on the radio, the pictures in the [live video](live-video.md). In the **Studio** press **Come in from OBS**: the window gives you what to copy, for three ways of sending.

| Way | Where in OBS | When |
|---|---|---|
| RTMP | Settings, Stream, service "Custom", with server and key | It works everywhere: start from here |
| SRT | Settings, Stream, service "Custom", only the server | A line that loses pieces, such as a phone used as a modem |
| WHIP | Settings, Stream, service "WHIP", in OBS 30 or later | The shortest delay, under half a second |

- You are live as soon as the program starts to send, and the show ends when it stops.
- Each DJ has a key of their own, in the window of the DJ and on their page of the studio, and goes on air with their own name. **Make a new key** disconnects whoever has the old one.
- **The picture as it is** leaves out the name of who is on air, if you already write it in OBS.
- Sound and pictures stay together: in our tests they were less than a tenth of a second apart, in all three ways.

All three come in through port 8000, the one of the direct listening. SRT needs it open for **UDP** too. WHIP, [guests](shows.md#guests-of-a-live-show) and phone calls do without, over TCP, but with UDP they stand a bad line better:

```
sudo ufw allow 8000/udp
```

If the server is behind a router, forward port 8000 UDP as well. If it has an internal address that it cannot recognize by itself, write the public one in the `.env` file as `PUBLIC_IP=`, then run `./openregia.sh restart`.

## If the server restarts while you go live

_From version 1.20.1._ A show that begins while OpenRegia is starting, for example during an [update](upkeep.md#who-is-listening-does-not-notice), is not refused and does not disappear.

- **From the browser**, leave the page open and go on talking: it connects again by itself and sends what you said in the meantime. If the show is cut before anybody heard it, you still find it in the list, with its recording if the station records the live shows.
- **From another program**, such as BUTT, Mixxx or OBS, over RTMP, SRT and WHIP too, whoever connects while the station is starting waits for it, up to 40 seconds, and then goes on air. A show that was already on air loses its connection when the server leaves: turn on the automatic reconnection in your program, so that it comes back by itself.

It is still better to update when nobody is live: until you are back, people hear the [waiting music](upkeep.md#the-waiting-music).

## The key that saves you

_From version 1.15.0._ The show goes out some seconds late. If somebody says what they should not, press the key: **everything nobody has heard yet is thrown away**, and a jingle or some of your music takes its place. Your voice comes back when it ends.

It is off to begin with. Turn it on for everybody in **Audio > Live shows and delay > Seconds of safety**, from 5 to 20. There you also choose **What plays in place of what is thrown away**. Or each DJ chooses for themselves, in the **Studio**, with **Seconds of safety** before going live. They can ask for more than the station does, not for less.

The key **Throw away what was just said** is:

- in the **Studio**, in the red box, when you go live from the browser. Whoever sits beside the host has it too. The `Delete` key of the keyboard does the same, and so does `Backspace`, which on a Mac is the one called delete, and so does a button of a MIDI controller, if you assign one;
- in the **Studio** and in the **Overview** of those who manage the station, when the DJ uses another program;
- on the page of the DJs, `your-domain/station/dj`, with **I am live from another program: show me the key**.

Next to the key you read how many seconds can be thrown away at that moment.

**The seconds grow while you talk.** At the beginning the delay is nearly nothing. OpenRegia makes the sound last up to 3% longer, without changing the voices or the notes, until all the seconds are there: about two minutes and three quarters for 5 seconds, five and a half for 10. After the key it is quicker, because what you say while the jingle plays is kept for later. With a jingle as long as the seconds of safety, they are nearly all back at once. To begin with them, go live and press the key before you say anything.

What goes with the sound goes late with it: the titles, the camera, the count of the vocals in the video. What you throw away is not in the streams, not in the live videos, and not in the recordings of the show. In the [voices one by one](#the-voices-one-by-one) there is silence in its place.

**What to know**

- It can only throw away what the gauge says. If it shows 3 seconds, what was said 4 seconds ago is already out.
- **Guests, phone calls and who sits beside you hear the show without delay**, or they could not talk with you. So they hear what you throw away. Who calls must turn down the radio at home: it is some seconds behind.
- From another program, what is said in the two seconds after the key is thrown away too, because we do not know how late it arrives. From the browser it is exact.
- If your line is down when you press it, the order leaves as soon as the line is back. What had already arrived goes out in the meantime.
- Titles written inside an Ogg sound are not read while the safety is on. The ones sent in the usual way work.
- The sound is encoded once more, at 320 kbit/s, before it reaches the station. With 0 seconds nothing changes, not even one instant of delay.

## A show recorded in pieces

_From version 1.15.0._ Prepare a show without doing it live, and **record only when you talk**. OpenRegia puts the tracks in between, lowers them under your voice, and sends the show on air at the time you choose. A phone is enough, from beginning to end.

It is in **Live shows > Shows in pieces**, for whoever can use the Studio.

1. Press **New show** and give it a title.
2. Press **Add tracks**, and put them in order with the arrows.
3. Between one track and the other press **Talk here**. Before recording you can hear how the last track ends and how the next one starts. Then press **Start recording**, talk, and stop.
4. **Hear it with the tracks** plays your voice with the music around it, as it will go on air. If you don't like it, press **Do it again**. You also choose how many seconds you begin over the end of the track before, and how many before you finish the next one starts.
5. At the bottom, choose the day and the time under **When it goes on air**, and press **On air at that time**. Or press **Only put it together**, to listen to it all first.

**What you recorded is not lost.** While you talk, the sound is written on the device every second, and it reaches the server as soon as you stop. If the page closes, the battery runs out or the line drops, open the show again on the same device: what was missing leaves by itself and goes back in its place.

The tracks are taken from your music as they are, not from what the phone hears, and the show is made at 320 kbit/s. Your voice and the tracks get the same loudness, and the silence before and after your words is taken away. Two tracks with nobody talking between them cross as they do on the station.

**On air, each track counts as a play.** Listeners read the title of what they hear. The history, the statistics and the report for the rights have every track at its time, and not one file of an hour. While you talk, the title is the one of the show. In the schedule it is a date of its own, with a playlist that has the name of the show.

**What to know**

- An hour of show was put together in 36 seconds on our computer, and in 66 with one processor only. A small or busy server takes longer. Shows are put together one at a time, behind everything else, so choose a time that is not too near. If the show is not ready by then, it does not go on air, and the page says so.
- It starts within half a minute of its time, and interrupts the track that is playing. If a live show begins in the middle, the show waits and then goes on from there.
- **Skip track** ends the whole show, because on air it is one file.
- A change made after the show was put together is not in it until you put it together again. The page says so.
- Who can't change the schedule can record and put together, and somebody else chooses the time. DJs who have only a name and a password can't use this page: they need an account.
- The same show can be open on the phone and on the computer, or by two people: what each one changes is put together.
- A show lasts up to 6 hours, with up to 200 pieces. Each recording lasts up to 20 minutes.
- The file stays in your music, in the folder `Recorded shows`. Deleting the show deletes the voices you recorded, not that file.
- When you make a copy of the station, these shows are not copied, as it is for recordings.

## Two hosts with the same desk

Two people in two cities can host the same show, with the same decks, jingles, volumes and guests.

1. The first one goes to the **Studio** and turns on **Keep a chair free for another host**, under **Studio for two**.
2. The second one opens the **Studio** from their computer and presses **Sit beside the host**.

What one presses happens on the desk of both. Each speaks from their own microphone, and both hear the show. The second one needs an account that can use the Studio. If their line drops, the show goes on and they can sit down again.

## Titles, pictures and your screen in the video

**Open the video desk**, in the **Studio**, puts more than the cameras in the live video:

- **Your screen**, or one window of it. Chrome, Edge, Firefox and Safari can do it on a computer, phones cannot.
- **Pictures**, one at a time: a cover, a poster, a photo of the guest.
- **Titles**, with a name and a second line, for a few seconds or until you take them away.

Cameras can stay small in a corner, beside the picture, or hidden. The window shows how it looks, and nobody sees it until you go live. It is all put together by your browser: the server does nothing more than for a camera.

## The voices one by one

With **Audio > Live shows and delay > Record each voice on its own too**, the recording comes with one more file for each voice: the host and every guest, all beginning at the same instant. You find them under **DJs and recordings**, in the menu of the recording (⋮), to mix the show again in a program such as Audacity or Reaper. It is off to begin with, because it takes more room on the disk.

## Recordings that sound good by themselves

_Since version 1.11.0._ OpenRegia can clean up the recording of a show: less hiss and echo, every voice at the same volume, the music lower under who talks. It makes a second file, and the recording stays as it is.

- **For one recording**: in **Station > DJs and recordings**, open the menu of the recording (⋮), press **Clean up the sound**, then **Clean it up**. When it's ready you can switch between **Original** and **Cleaned up** while it plays.
- **For all of them**: in **Station > Audio > Live shows and delay**, under **Clean up the recordings**. Choose whether the copy stays next to the original, or is used in its place. It is off to begin with.

With **Use the cleaned copy** on, podcasts, short videos, the editing from the words and the downloads of that page take the cleaned copy. An episode that is already out keeps its file until you press **Put it in the episode**.

**It works much better with the voices one by one.** Turn on **Record each voice on its own too**, above. Then each voice is cleaned apart and put back in its place, and only where OpenRegia hears it in the recording too. In our tests nothing said with the microphone closed came out, but it is a guess made by listening: if something private was said, check that point before you publish. Without separate voices OpenRegia has only the finished recording. It lowers the noise behind the talk and evens out the volume, but the echo stays, and so does the music under the voices.

| In a show made for the tests | Before | After, with the voices | After, from the recording alone |
|---|---|---|---|
| Loudest and faintest voice, how far apart | 14 dB | 1 dB | 5 dB |
| Noise in the pauses, compared with the voice | 30 dB lower | 67 dB lower | 38 dB lower |
| Music while somebody talks, compared with when it is alone | 10 dB lower | 20 dB lower | as it was |
| Loudness of the whole | -19 LUFS | -16 LUFS | -16 LUFS |

**When it does it**

- One recording at a time, with the lowest priority. An hour with two voices takes about five minutes of one processor core, and two without separate voices.
- Never while somebody is live on this server, or while the processor is busy with something else. It stops where it is, and goes on later. After a restart of the server it begins that recording again.
- If episodes or automations wait for the cleaned copy, they wait six hours at most. Then they take the recording as it is.

**Good to know**

- The voices above are made by a computer. With real people, microphones and rooms the result changes: listen before you publish.
- A strong echo gets weaker, it doesn't disappear. Words covered by a noise don't come back.
- Recordings longer than six hours are left as they are.
- While it works it needs room on the disk of the server: about 1.5 GB free for an hour. Then the copy takes about as much as the recording.

## Phone calls, experimental

> **This is a beta.** It has been tried with a phone company made for the tests, not yet with real providers. Before you say a number on air, call it yourself. If something is wrong, turn it off: the rest of the show does not depend on it. If you try it, [tell us how it went](https://github.com/BranchScope/openregia/issues), with the name of the provider.

Whoever calls the number of the station ends up among the guests. They hear the show and wait until you press **Put on air**, like everybody else in the call.

**What you need**

- **A VoIP number.** Phone providers rent them by the month: ask for one with a "SIP account" or "SIP trunk with registration". The price of the number and of the calls is theirs.
- **Port 8000 reachable** from the browser of whoever hosts, better if for UDP too, as for OBS above: the sound of the call passes from there. Nothing has to be opened towards the phone provider, because it is the server that calls it, like a desk phone does.

**How to turn it on**

1. In the **Studio**, in the box of the guests, press **Phone line**.
2. Copy what the provider gave you: server, username and password. UDP works nearly everywhere. Choose TCP or TLS if the provider asks for it.
3. Turn on **Answer the calls to this number** and wait for **The number works**. Then call it.

**Good to know**

- Calls are answered only while somebody is in the Studio with the call of the guests open. Otherwise the number is busy.
- There are up to three calls at a time. The fourth one finds it busy.
- You see who is calling. **Block this number** sends them away for good, and **Refuse who hides their number** does it for whoever does not show it.
- A phone sounds like a phone: its sound stops at 3.4 kHz.
- The password of the number is kept [encrypted](encryption.md), and the numbers of who calls are not saved, except the ones you block.
