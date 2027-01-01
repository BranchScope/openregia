# Two networks at once

_From version 1.15.0._ If the computer you broadcast from is on two networks, such as the Wi-Fi of the venue and a phone connected by cable, the show can leave by both. When one drops, nobody hears it. It is in **Live shows > Studio**, and it is off until you turn it on.

## How to use it

1. Connect the computer to both networks, and leave both on.
2. In the **Studio**, under **The line of this device**, choose that it may drop for 4 or for 10 seconds.
3. Turn on **Two networks at once** and go live.

Look at the line under the switch:

- **Both networks are carrying your show**: it works. Try it: turn off the Wi-Fi for a moment, and the show goes on.
- **Only one network is carrying your show**: the browser did not find a second one that reaches the server. The show leaves as usual and nothing is worse than before. The Studio keeps trying, so you can connect the second network during the show.

The server is the one that says so, because it sees where the sound comes from. It is not a guess of the browser.

## How it works

A web page cannot choose the network it uses: that is up to the computer. But for one kind of connection, the one made for calls (WebRTC), the browser tries every network it has. OpenRegia opens two of them, and the server does not answer the second while it comes from the network of the first. So the second can only open by the other network, if there is one.

Every quarter of a second of sound leaves by both, with its number, and the first copy that arrives is used. The recording is made of the same pieces, so nothing is missing and nothing is there twice.

## What we measured

A computer with two networks, one fast and one like that of a phone (30 thousandths of a second each way, one packet in a hundred lost). We cut the first for 20 seconds, then the second for 20 seconds, with a line that may drop for 4:

| | Off air |
| --- | --- |
| Two networks at once | 0 seconds |
| One connection, as before | 13 seconds |

## Where it works, and where it may not

- **Tried:** Chromium on Linux. Linux sends everything by its main network unless it is told otherwise, so the second one needs a rule of its own (`ip rule`), and without it the Studio says that only one network works. We tried that too.
- **Not tried:** Windows, Mac, Firefox and Safari. Turn it on and read what the Studio says.
- **Phones: do not count on it.** We have not tried it, and many phones put the mobile network to sleep while the Wi-Fi works, or keep it from pages. If the Studio says two networks, it is true. Otherwise use a computer with the phone connected to it, or a router that joins two lines.
- The two networks must reach the internet with two different addresses. The cable and the Wi-Fi of the same router are one network.
- It needs port 8000 of the server open **for UDP**: see [Going live](going-live.md#from-obs-and-other-video-programs). If the server sees everybody arrive from one address, as behind some proxies, it cannot tell two networks apart and says one.
- It works over IPv4.
- It uses **twice the data**: at the 192 kbps of the Studio, about 90 MB an hour on each network.
- It is for the sound of the Studio. The camera and the guests use one network.
