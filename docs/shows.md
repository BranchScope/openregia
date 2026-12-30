# Shows, alerts and guests

A show puts together the playlists and the DJs that make it, and gives them a page that people can follow. Guests come in from their own phone or computer, with a link.

## Shows

Everything is under **Shows**. Press **New show**, give it a name and choose its playlists and DJs: the times come from their schedule, so there is nothing to write twice. Then add a picture, a few words and the hosts.

The public page lists the shows and says which one is on air. Each show has its own page with hosts, times and the episodes to hear again. In the [theme editor](themes.md) the block is called **Shows**.

### Recordings that become episodes

If the recording of live shows is on, in the **Audio** page, every recording of the DJs of a show appears next to it. **Publish as an episode** puts it in a podcast, which OpenRegia creates the first time. It can also happen by itself, with **Publish every recording by itself**.

That option is off to begin with: to let people hear a recording again, the music inside usually needs a license that a web radio does not have. A show where people only talk has no such problem.

## Alerts on the phone

Whoever opens the page of a show can press **Tell me when it starts**. When the show begins, the phone or the computer shows a notification, even with the browser closed. There is no account and no email: OpenRegia keeps only the address that the browser gives it for this.

- It needs HTTPS.
- **On iPhone and iPad** the page has to be on the Home Screen first: Share, then Add to Home Screen. Apple allows notifications only there.
- Alerts pass through the service of whoever makes the browser, such as Apple, Google or Mozilla. They are encrypted: that service does not read them.

## Guests of a live show

In the **Studio** press **Invite a guest** and send the link. Whoever opens it writes a name, allows the microphone and is in the studio with you, with nothing to install. DJs without an account can invite guests from their own page too.

- Guests hear the show and you. Listeners hear a guest only after you press **Put on air**.
- There are up to six guests at a time. Each one has a volume and a level.
- **Talk to guests even with the microphone closed** lets you agree on things while a track plays.
- The link works for the whole show, and again if you close the page and come back. **Make a new link** leaves out everyone who had the old one.
- Headphones make a difference: without them the browser of the guest removes the echo, and some of the voice goes with it.

### When a guest cannot connect

The voice goes straight from the browser of the guest to yours, so it does not wait for the server and does not use its bandwidth. Some networks do not allow it, often those of offices and of some phone carriers. The page of the guest says so, and changing network, for example from Wi-Fi to mobile data, usually solves it.

If it happens often, install a relay such as [coturn](https://github.com/coturn/coturn) and write its address under **System > Settings > Guests of the live shows**. The browsers use it only when they need it.

To find each other, the browsers ask an outside server for their own address on the internet. It is the one of Cloudflare unless you write another, or `none` to do without. No sound goes through it.
