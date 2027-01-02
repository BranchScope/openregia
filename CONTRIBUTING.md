# Contributing

Issues and pull requests are welcome, in English or Italian. Code, comments, commit messages and documentation are written in American English.

## Run it from the code

You only need Docker and Git: Go and Node run inside containers. On Windows use Git Bash.

```sh
git clone https://github.com/BranchScope/openregia && cd openregia
bash openregia.sh install    # builds the image from the code
```

| Command | What it does |
|---|---|
| `./dev.sh go test ./...` | Backend tests |
| `./fe.sh npm run build` | Type check and build of the interface |
| `./fe.sh npm run locales` | Checks the translations |
| `./fe.sh npm run settings` | Says how many settings the search of the panel finds, and which stay outside. With `-- list` it writes all of them |
| `FE_ARGS="-p 5173:5173" ./fe.sh npm run dev` | Interface with live reload on <http://localhost:5173> |
| `./check-liq.sh` | Has Liquidsoap validate every audio configuration we generate |
| `bash backend/livetest/all.sh` | Tests on a real, throwaway instance: listening, live shows, delays, SFTP, S3, email, permissions, languages, backups. It runs several copies at once, as many as your computer can take, and prints only what fails. About 20 minutes on 16 threads |

```
backend/cmd/openregia    start-up and commands
backend/internal/core    stations, queue, AutoDJ, live shows, statistics, backups
backend/internal/model   what is in the database
backend/internal/api     REST API
backend/internal/video   the picture of the live videos
backend/internal/stream  streaming server (replaces Icecast)
backend/internal/liq     Liquidsoap configuration
backend/internal/i18n    translations on the server
sound                    the program that makes AAC, for the live videos
bots                     calls of Telegram and Discord, synthetic voice (optional container)
updater                  the "Update" button of the control panel (optional container)
frontend/src             interface
locales                  translations, one file per language
nginx                    front door: ports 80 and 443
```

## Translations

Every text of the interface and of the server is in [`locales`](locales), **one file per language**: the id of the text on the left, the text on the right. [`en.json`](locales/en.json) is the original, the others have the same ids in the same order:

```json
"queue": {
  "skip_track": "Salta il brano",
  "no_dj_is_live": "Nessun DJ è in diretta"
}
```

You do not need to know how to code, or to install anything: you can edit the file on GitHub and open a pull request.

**To improve a language**, find the text and change the right side. **To add one**, use this command with the [code](https://en.wikipedia.org/wiki/List_of_ISO_639_language_codes) of your language and its name as its speakers write it. It prepares the file with every id and an empty translation:

```sh
./fe.sh npm run locales -- new sv Svenska
```

No command line? Copy `locales/en.json`, rename it, change `_name` and translate the right side. The language then shows up by itself in every language menu, and browsers set to it get it right away.

A few rules:

- Never change what is on the left.
- Leave what is inside braces as it is: `{name}` becomes a name, a number or a date. You can move it within the sentence.
- Keep tags such as `<b>` and `<a>` around the words they belong to.
- A number that changes the sentence has one line per form: `one`, `few`, `many`, `other`, as your language needs.
- An empty translation is fine: people see the text of the `_fallback` language, or the English one, until someone fills it in. You can translate a little at a time.
- Neapolitan, Barese and Venetian fall back to Italian. They were not written by native speakers: corrections are very welcome.

**If you write code**, never write a text in it. Choose an id, `like_this`, add it with the English text to `locales/en.json`, and use it: `t('skip_track')` in the interface, `bad("the_file_is_empty")` or `i18n.Note(…)` on the server, with values given by name. Then run `./fe.sh npm run locales -- fix`: it adds the id to every language file and tells you what is missing or no longer used. The comments at the top of [`i18n.ts`](frontend/src/lib/i18n.ts) and [`i18n.go`](backend/internal/i18n/i18n.go) show all the cases.

**If you add a setting**, there is nothing else to do for the search of the panel: it reads the code of the pages while building. Use the shared components, such as `Field`, `Switch` and `Section`, with a text of their own, and a page of the menu. The build stops if a file has settings and the search finds none of them.

## The video of the README

`scripts/showcase/render.sh OUT_DIR` draws it, in English and in Italian, wide and tall. The scenes are in `scripts/showcase/showcase.js`, the words in `en.json` and `it.json`, and the music is written by `music.mjs`. The finished files live in the `showcase` branch, so that they do not weigh on this one.

## Before you open a pull request

- One change per pull request, with a line on how you tried it.
- A bug fix comes with a test that fails without it.
- For something big, open an issue first so we can agree on the shape.

## License

By contributing you agree that your work is released under the [GNU AGPL v3](LICENSE) or later.
