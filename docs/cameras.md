# Several cameras

_From version 1.15.0._ Put a few phones around the table and the live video shows who is speaking by itself, as a director would. It is in **Live shows > Studio > Several cameras**. What a single camera does, and where it goes in the video, is in [Shows, alerts and guests](shows.md#cameras).

## Adding the phones

1. Press **Add a phone** and point the camera of each phone at the code, or send the link. There is no app to install. Up to six phones can film.
2. On the phone give the camera a name, if you like, and press **Start filming**. The phone asks for the camera and for the microphone.
3. Each phone appears in the Studio with what it is filming. Press **Use it**: until then it is not in the video.

The link opens only your cameras: whoever has it can send you a picture, and nothing of theirs is seen without your yes. **Make a new link** closes the old one and sends away who was using it.

Lay the phones on their side, still, and plugged in: filming uses the battery. On a phone you can change between the front and the back camera. While a phone is the one people see, its page turns red and says **On air**.

**The microphone of the phone only measures how loud it is there.** That number is all that leaves. The sound people hear is the one of the Studio.

Tell who is in the room that they are being filmed.

## Who is seen

- **Who is speaking** is how it starts once you use a phone. The picture changes when somebody has been speaking for about a second, so a "yes" or a laugh does not move it, and then stays for a few seconds at least. **Calm**, **Normal** and **Lively** say how often it may change.
- When two speak together you see both, side by side. If one camera sees the whole table, press **It sees everybody** on it: that is the one shown when they speak together, and when nobody has been speaking for some seconds.
- **The one I choose** stays where you put it. Press a picture, or Shift with its number. **Shift + 0** goes back to following who speaks.
- **Everybody together** shows all of them at once, as before.

Your own camera and those of the [guests](shows.md#guests-of-a-live-show) who are on air are part of it, and follow the same rule.

If a phone loses its line or its picture stops, the video leaves it within a second for another camera. The phone comes back by itself, and needs no second yes.

## What it uses

The phones send their pictures to your server, which passes them on to your browser without opening them. Your browser chooses and sends one picture, as it does with a single camera. So the platforms, the calls and your page get the same kind of video as before, and a change of camera is clean everywhere: no black, no still picture.

Measured with the video of the page made by the server at 720p, and a browser without a graphics card, in parts of one processor core:

| Cameras | Server | Browser of who hosts |
| --- | --- | --- |
| The one of the computer, as before | 79% | 60% |
| 1 phone | 84% | 70% |
| 2 phones | 83% | 106% |
| 4 phones | 89% | 138% |

On the same network, a picture reaches the Studio 25 to 65 thousandths of a second after the phone takes it, with one phone as with four, and the cut comes about a second after somebody starts speaking.

Each phone sends up to 2.5 Mbit/s, and your computer receives all of them: with four phones, 10 Mbit/s. The server passes the same amount.

## Limits

- It knows who speaks from how loud each phone hears them, so **each person needs a phone of their own**, closer to them than to the others. Half a meter against a meter and a half is enough. Two people in front of the same phone are one person for it.
- We tried the rule with computer voices around a simulated table: with the phones placed like that, the right person was in the picture at least 97% of the time. A real room with an echo can be harder, so try before you go live.
- A phone without the microphone can film, but you have to choose it by hand.
- Voice and picture are put in step once for the whole show. With a slow Wi-Fi the lips of one camera can be a little late: the Studio shows how late each one is.
- The page has to stay open on the phone, in front. A phone call stops the picture until it ends.
- The video is put together by the computer of whoever hosts, so that computer has to keep up. From a phone, hosting with many cameras is too much.
