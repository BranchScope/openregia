# Ideas for version 1.8.0

Proposals, not built yet and not decided. The first five are under the hood: fewer resources, fewer interruptions, more safety. The others are for whoever makes the radio and whoever listens to it.

1. 🪶 **Sound encoded only when somebody listens**: the main stream stays ready, and the other qualities start with their first listener and stop a minute after the last one. Less work for the processor, spread over more cores.
2. 📡 **One video for more platforms**: a switch that sends the same picture to YouTube, Twitch, Facebook and Kick, at a quality all of them accept. Four lives cost the server as much as one.
3. 🔁 **Updates that do not interrupt the lives**: a small separate program keeps the connections with the platforms open, and shows a "be right back" sign for the seconds of the update.
4. 📈 **What the server is doing**: processor, memory, lost frames and gaps in the sound, with seven days of history and an alert before listeners notice. For those who use them, an address for Prometheus and Grafana too.
5. 🔐 **Encrypted keys and signed versions**: stream keys and tokens encrypted in the database and in the backups, backups with a password, and updates that refuse an image without a valid signature.
6. ⏪ **Go back**: listeners move the cursor and start again from half an hour ago. Off to begin with, because of music licenses.
7. ✂️ **Editing from the words**: open a recording, delete a written sentence, and it leaves the sound too.
8. 🏆 **Chart of the week**: votes, requests and plays become a ranking, and the radio puts it on air like a real show, from number 20 to number one.
9. 🎁 **Quizzes and prizes**: ask a question live, people answer from the page or from the comments, and OpenRegia finds who got it right first, or draws a name.
10. 💌 **Dedications**: whoever requests a track can dedicate it. It appears on the page and in the video, after your yes.
11. 🔎 **What was that song?**: a page for each day with everything that went on air. "Yesterday, around three" is enough to find it.
12. 🤝 **Shows in common**: two radios with OpenRegia exchange a show. At the right time yours moves to the other one, and then comes back without gaps.
13. 🧭 **Statistics that give advice**: "after this track many people leave", "on Wednesday at nine try more rock", with the reason next to it.
