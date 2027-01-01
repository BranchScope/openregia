# A station for somebody else

One OpenRegia can run the stations of several people. You keep the server, they run their station: you decide how much it may take, and give it an address of its own.

## Giving a station

1. In **My stations**, create the station, or take one that is already there.
2. In its menu choose **Give it to somebody**, then write their name and email.
3. Send them the link that appears: there they choose a password and come in. It works for 7 days. If the server can send email, the link leaves by itself too. Somebody who already has an account here keeps their password.

They manage everything in that station, and see neither the other stations nor the settings of the server. The role is called "Manager of" and the name of the station: in **System > Users and roles** you can take something away from it, for example the integrations, or remove the person.

## Limits

They are in the settings of the station, under **Limits and address**. Whoever manages the stations of the server can change them; who runs the station sees them, with how much of each is taken.

| Limit | What happens when it is reached |
| --- | --- |
| Listeners | Nobody else gets in |
| Bandwidth of the listeners | Nobody else gets in. 10 Mbit/s are enough for 78 people at 128 kbit/s |
| Space of the files | Music, recordings and podcasts count together. New files are refused; a show goes on air, and is not recorded |
| Highest quality | New streams and qualities stay below it, and those that were above come down to it. Streams without loss (FLAC) are refused |
| Streams and qualities | No more of them can be added |
| Processors | The sound and the videos of the station stay on that many processors, and the others are left to the rest |
| Memory | If its process needs more, that station starts again by itself. The others go on |
| Live videos | They can be turned off altogether: they take more processor than everything else |
| TV | It can be turned off: whoever watches takes more bandwidth than whoever listens |

Without limits everything works as before: each one is off until you write a number.

Every station is a process of its own, so a fault in one does not reach the others. Two limits are about the process that mixes the music and serves the listeners: processors and memory. The control panel, the database and the analysis of new tracks are shared by all the stations.

## An address of its own

A station can open at a domain of its own, such as `radio.example.com`, next to its usual address on your server.

1. Whoever owns the domain adds a record of type **A** that points to the address of your server.
2. Write the domain in **Limits and address**.
3. If OpenRegia gets the certificates by itself, the one for this domain arrives in a few minutes, and is renewed by itself. If another program does HTTPS in front of OpenRegia, add the domain there too, with the same destination.

At that address the page of the station is the first one. The links that the station shares, in messages, notifications and integrations, use it too.
