# The shop

**Shop**, in the menu of each station, holds what other people made for theirs: themes of the public page, looks of the live video, jingles, automations and [extensions](extensions.md). Everything is free, and every thing says who made it and under which license.

## Taking something

Press **Take it**. What happens depends on what it is:

| What | Where it goes |
| --- | --- |
| Theme | Among your themes, in **Public page**. The page does not change until you choose it. |
| Look of the video | In the live video, after a question: it takes the place of the one you have. |
| Jingle | Among the music, in the folder `Jingles`. Taken twice it stays one, and it never covers a file of yours. |
| Automation | In its form, already filled in. You choose the track, the podcast or the group it is about, then save. |
| Extension | In **Extensions**, turned off. An administrator reads what it asks for and decides. |

You see only what you may use: who cannot touch the music does not see the jingles, and extensions are for administrators.

## What to expect of it

- OpenRegia reads the list only when somebody opens the page. No station is named in the request.
- Every file is compared with its SHA-256 fingerprint in the list. If it is not exactly that one, it is not used.
- A theme, a look and an automation are only settings, not programs. An extension is a program, and it stays [inside what you allow](extensions.md#what-it-cant-do).

## Sharing something of yours

1. In **Shop**, press **Share something of yours**, choose a theme, the look of the live video or an automation, and download the file. Pictures, links, tracks and playlists of your station stay out of it. Read the texts again: everybody will see them.
2. In the repository, make a folder in `shop/`, such as `shop/theme/seaside/`, and put the file in it. A jingle is an `.mp3`, `.ogg` or `.flac` file of up to 3 MB, an extension is its `.zip` of up to 8 MB.
3. Next to it write `item.json`:

   ```json
   {
     "name": { "en": "Seaside", "it": "Mare" },
     "about": { "en": "Light blue and sand, round corners." },
     "author": "Your name, or the one of your station",
     "home": "https://example.com",
     "license": "CC0-1.0",
     "version": "1.0"
   }
   ```

   English is needed, the other languages are not. The licenses accepted are CC0-1.0, CC-BY-4.0, CC-BY-SA-4.0, MIT, Apache-2.0, GPL-3.0-or-later and AGPL-3.0-or-later.
4. If you like, add a picture, `preview.webp`, of up to 300 kB.
5. Run `node scripts/shop.mjs`: it looks at everything and writes `shop/index.json`. Then open a pull request.

Share only what is yours: a jingle with a piece of somebody else's song cannot go in.

## A shop of your own

A group of stations can have its own. Put a folder made like `shop/` on any web server, and write the address of its list in `.env`:

```
SHOP_URL=https://radio.example.com/shop/index.json
```
