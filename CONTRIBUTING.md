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
| `FE_ARGS="-p 5173:5173" ./fe.sh npm run dev` | Interface with live reload on <http://localhost:5173> |
| `./check-liq.sh` | Has Liquidsoap validate every audio configuration we generate |
| `bash backend/livetest/all.sh` | Tests on a real, throwaway instance: listening, live shows, delays, SFTP, S3, email, permissions, languages, backups. About 15 minutes |

```
backend/cmd/openregia    start-up and commands
backend/internal/core    stations, queue, AutoDJ, live shows, statistics, backups
backend/internal/api     REST API
backend/internal/stream  streaming server (replaces Icecast)
backend/internal/liq     Liquidsoap configuration
backend/internal/i18n    translations on the server
frontend/src             interface
locales                  translations, one file per language
nginx                    front door: ports 80 and 443
```

## Translations

OpenRegia is written in English. Every other language is **one file** in [`locales`](locales), where the English text is on the left and the translation on the right:

```json
"Queue": {
  "Skip track": "Salta il brano",
  "No DJ is live": "Nessun DJ è in diretta"
}
```

You do not need to know how to code, or to install anything: you can edit the file on GitHub and open a pull request.

**To improve a language**, find the text and change the right side. **To add one**, create `locales/es.json` (use the [two-letter code](https://en.wikipedia.org/wiki/List_of_ISO_639_language_codes) of your language) with this command, which prepares the file with every text and an empty translation:

```sh
./fe.sh npm run locales -- new es
```

No command line? Copy `locales/it.json`, rename it and replace the Italian. The language then shows up by itself in every language menu, and browsers set to it get it right away.

A few rules:

- Leave what is inside braces as it is: `{name}` becomes a name, a number or a date. You can move it within the sentence.
- Keep tags such as `<b>` and `<a>` around the words they belong to.
- `"Light|theme"`: what follows `|` is a note for you, to tell apart two uses of the same word. Do not translate it and do not copy it to the right.
- A number that changes the sentence has one line per form: `"{n} listener"`. Use the forms your language needs, such as `one`, `few`, `many`, `other`.
- An empty translation is fine: people see the English text until someone fills it in. You can translate a little at a time.

**If you write code**, put the English text straight in it: `t('Skip the track')` in the interface, `bad("The file is empty")` or `i18n.Note(…)` on the server. Then run `./fe.sh npm run locales -- fix`: it adds the new texts to every language file and removes the ones no longer used. The comments at the top of [`i18n.ts`](frontend/src/lib/i18n.ts) and [`i18n.go`](backend/internal/i18n/i18n.go) show all the cases.

## Before you open a pull request

- One change per pull request, with a line on how you tried it.
- A bug fix comes with a test that fails without it.
- For something big, open an issue first so we can agree on the shape.

## License

By contributing you agree that your work is released under the [GNU AGPL v3](LICENSE) or later.
