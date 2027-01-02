# Posters and posts

From version 1.18.0, every show, episode, event and guest has a picture ready for the social networks, in the colors of your station.

Go to **Audience > Posters and posts**.

## Posters

There is nothing to draw. As soon as you add a show, an event or an episode of a podcast, its poster is there. It takes the title, the day and the photo from what it announces, and the color and the logo from your public page.

If the event moves to another day, the poster says the new day.

### The sizes

| Size | Pixels | Where it goes |
|---|---|---|
| **Square** | 1080 × 1080 | Posts, everywhere |
| **Portrait** | 1080 × 1350 | Posts on Instagram and Facebook |
| **Story** | 1080 × 1920 | Stories and status updates |
| **Screen** | 1920 × 1080 | YouTube, and a TV in a bar |
| **Link** | 1200 × 630 | The preview that appears under a link |

Open a poster, choose the size and press **Download**. **All the sizes** gives you the five pictures in one file. **Copy the text** copies the title, the day and the link, ready to paste next to the picture.

### The look

At the top of the page you choose the look of all the posters:

- **Photo and words**: the photo on one side, the words on the other. This is how the posters of the shows have always been.
- **Photo everywhere**: the photo fills the picture and the words are over its lower part, which gets darker so that they can be read.
- **Only words**: no photo, just your color and large letters. Good for whoever has no photos.

A single poster can have a look of its own: open it and choose another one.

### Correcting a poster

Open it and write over the title, the line below or the day. You see the result while you write, and nothing changes until you press **Save**. You can also add a photo only for the poster.

What you do not touch keeps following the show, the event or the episode. **Back to automatic** forgets your corrections.

### A guest

A guest is not written anywhere in OpenRegia, so their poster is the only one you make. Press **Poster for a guest**, write the name and choose the show: the day comes from its next episode. Then add a photo.

Ask the guest before you publish their name and their face.

### Good to know

- The poster that goes out by itself before a show is the same one: the look you choose here and your corrections count there too. See [Posters of the shows](shows.md#posters).
- A poster says **Today** or **Tomorrow** for a show that is near. Download it on the day you publish it. Posters of events always have the date.
- The letters are those of OpenRegia: you cannot upload a font.

## Posts

An episode, a short video or a poster goes to YouTube, Telegram and Mastodon together, each with its own text. Nothing leaves before your yes.

### Connecting the accounts

Go to **Audience > Posters and posts > Accounts**. You do it once. Connecting an account needs the permission for the integrations; writing posts needs the one for the podcasts.

You publish with your own keys. They are kept encrypted on your server, and nobody can read them again from the panel.

#### Telegram

1. On Telegram write to **@BotFather**, send `/newbot` and follow it. At the end it gives you a token.
2. In your channel add the bot among the administrators, and let it post messages.
3. In OpenRegia press **Connect Telegram** and write the name of the channel, like `@myradio`, and the token.

If you already have a bot for the alerts or for the live, you can use the same one.

#### Mastodon

1. On your server open **Preferences > Development > New application**.
2. Write a name and tick only `profile` (or `read:accounts`), `write:media` and `write:statuses`.
3. Save, open the application and copy **Your access token**.
4. In OpenRegia press **Connect Mastodon** and write the address of your server and the token.

OpenRegia asks the server how long a text can be and how much a file can weigh, because each one has its own limits.

#### YouTube

YouTube wants every station to have a project of its own at Google. It is free and takes about ten minutes.

1. Open the [Google Cloud console](https://console.cloud.google.com/) with any Google account and create a project.
2. In **APIs & Services > Library** look for **YouTube Data API v3** and turn it on.
3. In **Google Auth Platform** write the name of the station and your email, and choose **External**.
4. Under **Audience** press **Publish app**. Do not skip this: an app left in testing stops working after seven days.
5. Under **Clients** create a client of the type **TVs and Limited Input devices**. Copy its ID and its secret.
6. In OpenRegia press **Connect YouTube**, paste them and press **Go on**.
7. You get a short code. Write it on the page of Google, choose the account of your channel and say yes. Google may warn you that it does not know the app: the app is yours, so you can go on.

The page of OpenRegia notices by itself and shows the name of the channel.

Google has no permission for uploading alone with this kind of client: the one you give lets the key manage the videos of the channel. OpenRegia only reads the name of the channel and uploads the videos you say yes to. You can take the permission back at any time at [myaccount.google.com/connections](https://myaccount.google.com/connections), or by deleting the account here.

### Publishing

1. Open an episode, a short video or a poster and press **Publish**.
2. For each account read the text, correct it, or turn the account off. Under the text you see how much room is left.
3. Choose who sees it. On YouTube it can be everybody, only who has the link, or nobody but you: handy for a trial.
4. Choose **Right away** or a day and time.
5. Say that you have the right to publish the music, if there is any. If a guest said no to this use of their voice, or has not answered yet, you see their name and have to say that now they agree.
6. Press **Yes, publish it**.

Until then it is a draft: whoever works with you can open it, read it and say yes in your place. The page then shows how it is going in each place, with the link at the end.

An episode that comes out tomorrow does not leave before tomorrow, even if you say yes today.

### What goes to each place

| | YouTube | Telegram | Mastodon |
|---|---|---|---|
| **Episode** | A video with the poster and the sound | The sound, to play in the channel, or the poster with the link | The poster with the link, or the sound |
| **Short video** | The video | The video | The video |
| **Poster** | No: YouTube lets nobody but its own page publish pictures | The poster | The poster |

- On YouTube the chapters of the episode go in the description, if there are at least three, the first one starts at the beginning, and each lasts ten seconds or more.
- A bot of Telegram can send files of up to 50 MB. What weighs more is made lighter. An episode longer than about two hours and a quarter does not fit even so: it goes with the poster and the link.

### If something does not leave

- **The place does not answer**: it tries again by itself, after a minute, then less and less often, for about a day. An upload to YouTube goes on from where it had arrived.
- **YouTube takes no more today**: Google gives each project a number of uploads a day. It tries again a few hours later.
- **To be checked**: the line dropped at the last moment, so the post may be there or not. Look first, then press **Send it again** if it is missing. OpenRegia does not do it by itself, because it could publish it twice.
- **Connect it again**: the key was taken back, or the bot is no longer in the channel. The posts for the other places leave anyway.

Whoever takes care of the podcasts gets an alert when a post was not published.

### Good to know

- **Stop it** stops what has not left yet. What is already published stays there: take it down on that platform.
- Uploads go slowly on purpose and one at a time, so that they do not take the line away from your listeners. An hour of sound needs a few minutes to become a video.
- OpenRegia publishes, but does not read comments or numbers from those platforms.
- If you want on YouTube every episode, always, without choosing, YouTube can also read the address of your podcast by itself: in YouTube Studio, **Create > New podcast > Submit RSS feed**. Do not use both, or the episodes will be there twice.
- Instagram, Facebook and TikTok are not here: they only let approved companies publish for others. Download the poster or the video and share it from your phone.
