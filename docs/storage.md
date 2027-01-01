# Music on external storage

The server that runs your radio does not have to hold your files. Music, videos, recordings, podcasts and backups can live on a rented storage box, on a NAS, or in a cloud bucket, while the server only takes care of playing and streaming.

Everything here is under **System > Storage**.

## Where you can keep the files

| Kind | Examples | Good to know |
|---|---|---|
| This server | the default | The simplest, and all you need for a small library |
| Another computer over SFTP | Hetzner Storage Box, a NAS, any Linux machine | Usually the cheapest per terabyte, at a fixed price |
| S3-compatible storage | Backblaze B2, Wasabi, Cloudflare R2, AWS, MinIO | Pay for what you use; check what the provider charges for downloads |

OpenRegia writes and deletes a small test file before it saves a new storage, so you find out right away if something is wrong. The first time it connects over SFTP it shows the fingerprint of the server and asks you to confirm it.

## Step by step: a Hetzner Storage Box

A Storage Box is space for rent, at a fixed price each month: the music stays there and your server only plays it. The same steps are in OpenRegia, under **System > Storage > How to rent a Hetzner Storage Box**, with a button that fills in the form for you.

**1. Create the box.** Sign in to [Hetzner's console](https://console.hetzner.com/projects), open a project, choose **Storage Boxes** and then **Create Storage Box**.

| On Hetzner's page | What to choose |
|---|---|
| Location | The one nearest to your server |
| Type | BX11, the smallest, is enough to begin: you can make it bigger later |
| Access | Password. Choose a long one, only for this, and keep it |
| Additional settings | Turn on **External Reachability**. You can do without it only if your server is at Hetzner too. Leave the others off: SSH Support is not needed |
| Name | Any name you like |

**2. Write it in OpenRegia.** Under **System > Storage** press **New storage**:

| In OpenRegia | What to write |
|---|---|
| Contains | Music |
| Where | Another computer over SFTP |
| Folder in the storage | `openregia/music`, without a slash at the beginning |
| Server | The one on the page of the box, like `u123456.your-storagebox.de` |
| Port | `22` |
| User | The one on the page of the box, like `u123456` |
| Password or private key | The password you chose |

**3. Try it.** Press **Test and create**. The first time OpenRegia shows the fingerprint of the server and asks you to confirm it.

**4. Move the music you already have**, as explained below.

For the backups, do the second step again with **Backup** in place of the music and another folder, such as `openregia/backup`: the box is the same.

If it does not connect, check that **External Reachability** is on, that the port is 22, and that the password has no spaces at the ends. A box just created may need a few minutes. With another provider it works the same way, if it offers SFTP.

## Moving a library that is already on air

1. Add the new storage.
2. Next to the current one, open the menu and choose **Move to another storage**.

The files are copied while the station keeps playing. When all of them have arrived and have been checked, the station switches to the new place by itself. Playlists, statistics and cue points stay as they are. The originals are not touched: you delete them, with one button, when you are happy with the result.

## If the storage stops answering

- **Tracks at hand.** The most recently played tracks also stay on the server, so they start at once and the station keeps going through a short outage. You choose how much space they can take under **System > Settings**.
- **Second copy.** Choose **Keep a second copy** and OpenRegia copies every file to another storage, and brings the copy up to date every hour. If the first storage stops answering, the station plays from the second one and tells you, without anyone doing anything.

A different provider for the second copy also protects you from a problem with an account, not only with a disk. For the case where the whole server goes down, see the [standby server](standby-server.md).

From version 1.10.2 the recordings, the videos of the shows and the voices one by one wait too: if the storage does not answer when the show ends, they stay on the server, in the folder `waiting`, and leave by themselves within two minutes of its return. A restart does not touch them. Until then they take space on the disk of the server.

## How much space you need

| What | Space |
|---|---|
| 1,000 songs in MP3 at 320 kbit/s | about 9 GB |
| 1,000 songs in FLAC | about 30 GB |
| 100 music videos in 1080p, 4 minutes each | about 15 to 20 GB |
| One hour of live recording at 192 kbit/s | about 85 MB |

Going from FLAC to a good MP3 or AAC is the easiest way to spend less: the broadcast is compressed anyway.

## Before you choose a provider

- **Uploading files you do not own the rights to is on you.** Keep the music you bought or received legitimately, and keep the proof of it. A private storage used only by your station is not a public download site, but your broadcast still needs the licenses of your country.
- **Keep the storage private.** OpenRegia never needs a public bucket: listeners get the audio from your station, not from the storage.
- **Pick a place near your server**, best in the same data center or country. Tracks start faster.
- **Read the terms on streaming.** Some cheap providers do not allow their storage to be used to serve content to others.
