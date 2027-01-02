# Standby server

A second OpenRegia, on another machine, that copies everything from the first one and goes on air by itself if the first one stops. It is optional: with one server you do not have to set up anything.

## What you need

- A second server with OpenRegia installed, best with a different provider or in a different city. If a whole data center goes down, the other one keeps going.
- The same version of OpenRegia on both.
- Your domain on Cloudflare (the free plan is enough), if you want the address to move by itself. See [below](#the-address).

## Set it up

1. On the main server open **System > Standby server** and create the code. It gives access to everything on the server, so keep it to yourself.
2. On the other machine, on the very first page, choose **This is a standby server** and paste the code. If OpenRegia is already in use there, the same thing is under **System > Standby server**: everything on that server gets replaced.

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

## A spare domain

_From version 1.17.0._ A standby server helps when a machine stops. A spare domain helps when the machine is fine and the address is not: the domain expired, its DNS has a fault, a provider blocks it. It is a second address of the same server, and you can have it with or without a standby server.

1. Get a second domain, better from another seller and with another ending: what stops one then does not stop the other.
2. Add a DNS record of type A that leads to this server, as you did for the first.
3. Write it in **System > Settings**, under **Spare domain**. Its certificate arrives and renews by itself, and the page tells you when it is ready. Until then nobody is sent there.

From then on:

- **The page of the station** notices when the first address does not answer, goes on from the second, and comes back to the first when it answers again. Listeners do nothing.
- **Whoever has already opened the page once** can open it again even while the first address is down: the browser remembers the second one. The alerts on the phone open from there too.
- **The .m3u and .pls lists** have both addresses, one after the other.
- **Podcasts** say in the feed where else each episode is, and the whole feed can also be read from the spare domain.
- OpenRegia looks every five minutes where both domains lead. If one no longer leads to this server it tells you among the warnings, after about a quarter of an hour.

When the first address goes away, in our measures with Chromium and WebKit the music does not stop in HLS, and stops for about 5 seconds at most with MP3 and the other direct addresses. On the way back nobody hears anything.

What it cannot do:

- A radio receiver, or an app where somebody typed one address, knows only that one. Give both addresses to whoever lets you write two. With a list, it is the player that decides whether to try the second.
- Who has never opened your page and types the first address while it is down finds nothing. Write the second one somewhere too: on your social pages, for example.
- A player on somebody else's site, opened while the first address is down, does not appear. One that is already open goes on.
- Podcast apps read the feed at the address they know. While that is down they show no new episodes, and not every app uses the second address of an episode.
- Hearts, volume and the other choices kept in the browser belong to one address: on the second they start from zero.
- The links in the emails have the first address. To manage the station you can sign in at the spare one too, with the password: a passkey belongs to the address where you made it.

## Planned maintenance

On the standby server press **Go on air from here**: it takes over and stays on air until you stop it, so you can restart or update the main server without silence.

## If the main server is gone for good

On the standby server choose **Make it the main server**. It keeps everything it has and stops waiting for the other one. You can then pair a new standby server with it.
