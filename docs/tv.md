# TV

A channel made of your videos, next to the radio: concerts, interviews, recorded shows, one after the other, day and night. You choose the order and the hours, and OpenRegia puts jingles and ads in between. It is off until you turn it on.

## Starting

1. Open **TV** in the menu of the station and press **Upload videos**. Any format will do. A video that is already among your music, or next to the recording of a show, is under **Already here**.
2. Each video is prepared, one at a time. Prepared videos show a picture and their length.
3. Press **Turn the TV on**.

Preparing a video is the only heavy work, and it gives way to everything else on the server. It is done once: the server makes two copies, a good one and a small one for slow lines, all at the same volume. From then on it only hands out pieces that are ready, as it does with a file.

Without lists, all the videos go on air one after the other, in the order they arrived.

## Lists

With a list you choose which videos, in which order and when.

- **From where it was**: the next time, the list goes on with the following video. Right for a series.
- **From the first one every time**: right for something that always begins in the same way.
- **Shuffled**: in an order that changes at every round.

A list without hours goes on air whenever no other list has its own. If there are several, they take turns, one video each. A list with hours goes on air only then, and starts as soon as the video on air ends. With **On the dot** it does not wait: the video on air stops, and goes on later from where it was. An hour with the same beginning and end plays the whole list once.

**Coming up** shows what goes on air until the same time tomorrow.

## Jingles and ads

They are videos too: choose what they are in their menu, under **Edit**. How often they go on air is in **Options**: a jingle every so many videos, ads every so many minutes, and how many of them in a row. An ad can have a first and a last day.

Ads wait for the end of the video on air. For the longest ones, over 20 minutes, you can let them come in the middle.

## Who can watch

- On the public page of the station a line says what is on the TV, and opens its page: the video and what comes next. You can take it away in **Options**.
- The address under **On air now** works in VLC, in smart TVs and in the programs for IPTV.
- **On YouTube, Twitch, Telegram and the others**: in **Integrations > Live video** add the platform, and choose the TV in place of the radio. They receive the same video, so the processor has nothing to do. The platforms of the radio go on as they are.

How many people are watching is in the page of the TV, and over time in **Statistics > Platforms**.

## What it takes

| | 1280 × 720 | 1920 × 1080 |
| --- | --- | --- |
| For each person who watches, at most | 3.5 Mbit/s | 5.7 Mbit/s |
| On the disk for an hour of video, at most | 1.8 GB | 2.7 GB |

The bandwidth is what counts: 100 people at 720p take up to 350 Mbit/s. If the line of your server is smaller, send the TV to a platform and let people watch it there.

Quality and pictures a second are in **Options**, and hold for the videos you add from then on. The originals of the videos you upload are not kept: keep yours.

Who runs the server can take the TV away from a station, in its [limits](hosting.md#limits). The space of the videos counts together with the music. Full [backups](backups.md) have the videos too, and the [standby server](standby-server.md) copies them.

The TV goes on even when the radio is stopped. As for the music, the videos need the permission of who made them.
