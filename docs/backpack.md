# A radio in a backpack

A small computer with a copy of everything, such as a Raspberry Pi 5. At a party or in a square it is the radio for whoever is nearby, also without the internet. When there is a network, your main server can put it on air too. Back home, it tells the main server what happened.

It is optional, and the main server stays on air all the time.

## What you need

- A Raspberry Pi 5, or any small computer with Linux, with [OpenRegia installed](../README.md#install) in the same version as the main server.
- Room for the music. It is copied from every storage, also from those on the internet: in a square they would not answer.
- **The right time.** Without the internet and without a battery for its clock, a Raspberry Pi goes on from when it was turned off, and what has an hour starts at the wrong moment. The Pi 5 has the connector: the battery costs a few dollars. If the clock is wrong, the page says so.
- For a Wi-Fi of its own, Linux with NetworkManager, like Raspberry Pi OS.

## Set it up

1. On the main server open **System > Standby server**, go to **A radio in a backpack** and create the code. It gives access to everything on the server, so keep it to yourself.
2. On the small computer, on the very first page, choose **This is a standby server, or a backpack** and paste the code.
3. Wait for the first copy. Then the small computer copies what is new by itself, when it is at home and turned on.

Under **How it travels** you choose the rest: which stations it takes along, whether it goes on air by itself when you turn it on away from home, and whether the main server has it on air too.

## In the square

1. Turn it on. After about a minute without the main server it goes on air by itself. You can also press **Take it out** before leaving.
2. Whoever is on the same network opens its address, and finds the public page with the music, the requests and the messages. You sign in with your usual account.
3. If you turn it off and on again, it goes on with the trip.

DJs [connect](../README.md#connect-a-dj) to its address with their usual accounts. To speak from the browser a phone wants HTTPS: see below, or use a program like BUTT or Mixxx.

### A Wi-Fi of its own

```sh
./openregia.sh wifi on "Radio in the square" a-password
```

Whoever joins it opens `http://radio.lan`. Without a password the Wi-Fi is open to everybody. To turn it off: `./openregia.sh wifi off`.

- The Wi-Fi of the computer is then taken. To have the internet at the same time, use a cable, or a phone connected by USB that shares its network.
- Phones say that this Wi-Fi has no internet, and ask whether to stay. The answer is yes.

### The usual address

Turn on **The usual address works nearby too**, copy again at home, and add your address to the Wi-Fi:

```sh
./openregia.sh wifi on "Radio in the square" a-password --address radio.example.com
```

Whoever joins it opens the address they already know, with HTTPS, and the [app](app.md) of the station works too. The certificate of the main server has to be there, and it lasts up to three months: each copy brings the new one. It works if OpenRegia looks after the certificate, and not another program in front of it.

## When there is a network

With **When there is a network, it goes on air on the main server too**, the main server treats the backpack like a DJ who goes live. Its listeners hear it about ten seconds later, with the titles. A hole in the network of a few seconds is not heard. If it lasts longer, the music of the main server comes back, and then the backpack again. Whoever is at the main server can always send it away.

In the meantime the main server also starts receiving what happened.

## Back home

Press **I'm back**. The stations of the backpack stop, and as soon as the main server answers it receives:

- the tracks and who listened, which join the [statistics](statistics.md) and the [reports](reports.md);
- the recordings of the shows, with their video, and they are published in the podcast if you chose so;
- messages, track requests and votes;
- the music you added during the trip.

Every thing arrives once, even if the line drops in the middle. Then the backpack goes back to copying the main server. If it was only a test, **Forget this trip** throws everything away.

What you *change* during a trip stays there: playlists, schedule and settings are changed on the main server.

## If you lose it

A backpack can be forgotten on a bench. It has the music, your accounts with their passwords in a form that cannot be read, and the texts of your station. It does not have the keys of your platforms, storages, bots and mail, nor the list of who listened at home: they are thrown away after each copy. For this reason live videos, bots, notices and backups never leave from there.

On the main server press **Unpair**, and its code is worth nothing. If it had the certificate of the usual address, ask for a new one too.

We have tried all this between two servers, and with the tools of NetworkManager. Not yet with a real Raspberry Pi in a real square.
