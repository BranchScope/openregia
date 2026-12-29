# Contributing

Issues and pull requests are welcome, in English or Italian. Code comments and the interface are in Italian.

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
| `FE_ARGS="-p 5173:5173" ./fe.sh npm run dev` | Interface with live reload on <http://localhost:5173> |
| `./check-liq.sh` | Has Liquidsoap validate every audio configuration we generate |
| `bash backend/livetest/all.sh` | Tests on a real, throwaway instance: listening, live shows, SFTP, S3, email, permissions, backups. About 10 minutes |

```
backend/cmd/openregia    start-up and commands
backend/internal/core    stations, queue, AutoDJ, live shows, statistics, backups
backend/internal/api     REST API
backend/internal/stream  streaming server (replaces Icecast)
backend/internal/liq     Liquidsoap configuration
frontend/src             interface
nginx                    front door: ports 80 and 443
```

## Before you open a pull request

- One change per pull request, with a line on how you tried it.
- A bug fix comes with a test that fails without it.
- For something big, open an issue first so we can agree on the shape.

## Translations

The interface is written in Italian, with the texts inside the components. If you would like to help bring it to other languages, open an issue: extracting the texts comes first, and it is best planned together.

## Licence

By contributing you agree that your work is released under the [GNU AGPL v3](LICENSE) or later.
