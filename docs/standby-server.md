# Standby server

A second OpenRegia, on another machine, that copies everything from the first one and goes on air by itself if the first one stops. It is optional: with one server you do not have to set up anything.

## What you need

- A second server with OpenRegia installed, best with a different provider or in a different city. If a whole data center goes down, the other one keeps going.
- The same version of OpenRegia on both.
- Your domain on Cloudflare (the free plan is enough), if you want the address to move by itself. See [below](#the-address).

## Set it up

1. On the main server open **System > Standby server** and create the code. It gives access to everything on the server, so keep it to yourself.
2. On the other machine, on the very first page, choose **This is a standby server, or a backpack** and paste the code. If OpenRegia is already in use there, the same thing is under **System > Standby server**: everything on that server gets replaced.

The first copy starts right away, and the page tells you when the server is ready to take over. From then on you sign in there with the accounts of the main server, and you make every change on the main one.

## What happens when the main server stops

1. The standby server asks the main one how it is every few seconds. After 30 seconds without an answer (you can change this, from 10 seconds up) it starts the stations.
2. Players and pages that are already open know both addresses and move over by themselves.
3. If you gave it a Cloudflare key, it points your domain to itself, so new listeners arrive too.
4. The administrators get an email.

When the main server has been answering again for a minute, the standby server points the domain back to it and goes off air by itself.

What happens in the meantime (tracks played, statistics, messages) is not copied back to the main server.

## The address

Without a domain that can move, only the pages and players that are already open find the standby server: anyone who types the address still reaches the server that is down.

To move the domain, create an API token on Cloudflare with the **Edit zone DNS** template, limited to your domain, and paste it on the standby server together with the name of the domain. OpenRegia changes only the A record of that name.

## Sharing the listeners

While it waits, the standby server can also carry the stations. It takes each address once from the main server and hands it out to everybody who listens from there, so the connection of the main server stays free. It helps when there are many listeners, or when many of them are in another country.

On the main server, in **System > Standby server**, press **Share the listeners** and choose who goes there:

- **From how many listeners on**: once the main server has that many, the next ones go to the other one.
- **From which countries**: whoever listens from there always goes to the other one.

Players are sent there when they connect, and whoever is already listening is not moved. The listeners of both servers are counted together, in the control panel, in the statistics and in the limits of the station. If the standby server stops answering, within 15 seconds everybody listens from the main one again.

- It needs an address of its own that listeners can reach, with HTTPS if the main one has it.
- It takes every address of every station all the time, even when nobody listens from there: with three addresses at 128 kbit/s that is about 0.4 Mbit/s.
- The automatic quality (HLS), the sound of the last minutes and the video stay on the main server.
- If the main server stops, whoever listens from the standby one stays connected and waits for it to go on air.

## Planned maintenance

On the standby server press **Go on air from here**: it takes over and stays on air until you stop it, so you can restart or update the main server without silence.

## If the main server is gone for good

On the standby server choose **Make it the main server**. It keeps everything it has and stops waiting for the other one. You can then pair a new standby server with it.
