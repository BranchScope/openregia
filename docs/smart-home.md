# The "on air" light, and the keys of a Stream Deck

A lamp outside the studio that turns red when the microphone is open. A key that opens it, one that plays a jingle, one that says how many people listen. Everything is in **Station > Integrations > Smart home**, from version 1.17.0, and all of it is optional.

## Home Assistant

OpenRegia speaks MQTT, the language of many things in a smart home. You need an MQTT broker: in Home Assistant it is the **Mosquitto broker** add-on, with the MQTT integration.

1. In **Station > Integrations > Smart home** turn on **Connect to the broker**.
2. Write its address, for example `homeassistant.example.com:1883`, and the name and password of a user of the broker.
3. Press **Save**. At the top it says whether it is connected and, if it is not, why.

In Home Assistant a new device appears by itself, with the name of the station:

| What | Kind |
| --- | --- |
| On air, Live, Microphone, Silence | on or off |
| Who is live, Title, Listeners | text or number |
| Skip the track, and one for each jingle on the buttons of the [Studio](studio.md) | buttons |

To turn on a lamp with the microphone, make an automation in Home Assistant: when **Microphone** turns on, turn on the lamp.

**The server has to reach the broker.** If OpenRegia is on a rented server and the broker is at home, an address such as `192.168.1.5` does not work. Open the port of the broker on your router, with **Encrypted connection (TLS)** on both sides, or connect the two with a VPN. Without encryption the password travels in the clear.

**Who can write to the broker can press the buttons.** If you only want the lamps, turn off **Buttons in the home**. The password of the broker is kept encrypted, and if you change the address OpenRegia asks for it again.

### With something else than Home Assistant

Everything is under one topic, `openregia/` and the short name of the station, and stays there for who arrives later:

| Topic | What it says |
| --- | --- |
| `openregia/radio/on_air`, `/live`, `/microphone`, `/silence` | `ON` or `OFF` |
| `openregia/radio/host`, `/title`, `/listeners` | text, or a number |
| `openregia/radio/status` | `online`, or `offline` when OpenRegia is not connected |

To skip the track, write anything to `openregia/radio/skip/press`.

## Keys for a Stream Deck

In the same page press **New key** and choose what it does: open and close the microphone, play a jingle, skip the track, run an [automation](automations.md), or only show whether you are on air or how many people listen.

Each key has two addresses: **Press**, which does it, and **Picture**, which shows how things are now. The one of the microphone is red when it is open. Anything that can open an address can use them.

**With [Companion](https://bitfocus.io/companion)**, which is free and drives every Stream Deck:

1. Add the connection **Generic: HTTP Requests**.
2. On a button add the action **GET** with the address of **Press**.
3. Add the feedback **Image from URL** with the address of **Picture**, and 1000 as **Poll Interval**.

**With the program of Elgato**: add **System > Website**, paste the address of **Press** and turn on **GET request in background**. It presses the key, but it has no way to show a picture that changes.

- **Who has the address can press the key**, without a password. Do not show it in a video. If it gets around, **Another address** in the menu of the key makes the old one stop working.
- An address does that one thing and nothing else: nobody gets into OpenRegia with it.

## What works when

- **The microphone** can be opened from outside only while somebody is live [with the browser](going-live.md), and it is the microphone of that page. OpenRegia cannot see or open the one of BUTT, Mixxx or other programs: there the light stays off, and **Live** is on.
- **A jingle** goes through the page of who is live, as if they had pressed it. If nobody is live it goes on air after the track, or right away if you turn that on.
- The lights change in less than a second, the number of listeners every ten seconds.
