# Check-up and updates

How to know that everything works, and how to move to a new version without surprises.

## Check-up

Press **Check-up** at the top of any page of a station; on a phone it is in the **Overview**. In a few seconds OpenRegia:

- listens to every address of the station and measures its volume;
- comes in from the outside, through your domain, and looks at the HTTPS certificate and at the ports;
- knocks on the platforms of your [live videos](live-video.md);
- writes and reads a file in every storage;
- looks at disk, memory, processor, database, clock and backups, and whether you have a [recovery code](encryption.md).

What needs attention comes first, and says in plain words what to do. The check-up changes nothing and nobody hears it, so you can run it during a show.

Some home routers do not let a computer reach itself through its public address. In that case a port can look closed while it is open: try from a phone on mobile data too.

Whether a stream key is right can only be seen by going live. The check-up tells you that the platform answers, not that it will take the key.

## Updates

**System > Updates** says whether there is a new version and what changes in it. Once a day OpenRegia reads the public list on GitHub, and tells it nothing about your radio. You can turn this off on the same page.

### With a command

On the server, in the OpenRegia folder:

```bash
./openregia.sh update
```

It saves a backup, downloads the new version and starts it. It checks [who signed it](encryption.md#signed-versions), and if the new version does not start, everything goes back as it was, data included. The stations are silent for about a minute.

Pages that were open during the update load themselves again: the public ones when nobody is listening or typing, the control panel when you move to another page or come back to its tab.

### With a button

To update from the control panel, run this once on the server:

```bash
./openregia.sh updates on
```

From then on the page has a button that does the same things, and shows them step by step. On Windows the command is `.\openregia.ps1 updates on`.

The button needs a small extra container that is allowed to use Docker, which on a server means being allowed to do everything. For this reason it is off until you ask for it, nobody can reach it from the network, and OpenRegia can only ask it for two things: to install a version that is on GitHub, and to turn the container of the [voice](between-the-songs.md#announcements) and of the [calls](calls.md) on or off. To remove it: `./openregia.sh updates off`.
