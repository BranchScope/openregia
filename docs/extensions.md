# Extensions

An extension is a small program that adds what OpenRegia does not do. Anybody can write one, in Rust, Go, TypeScript or any other language that becomes [WebAssembly](https://webassembly.org). Each does only what you allow.

Extensions arrive with version 2.0.0. Until you install one, they take nothing.

## Installing one

1. In **System > Extensions** choose **Install from a file**, and pick the .zip file.
2. Read what it asks for: what it may do, which servers it speaks with, when it starts.
3. Choose the stations where it works, write its settings, and press **Allow and save**. If you do not trust it, cancel and delete it: until your yes it does nothing.

**Run it now** starts it at once. Below its name you read what it has written, the newest first. To update it, install the new file over it: the settings stay. If the new version asks for more than before, it stops and waits for another yes.

Only administrators see this page.

## What it can't do

- It works in the name of whoever said yes, one station at a time, with the permissions it asked for and no others. It uses the same API as the pages, with the same checks.
- It speaks only with the servers that it has named, and never with the inside of your network.
- It sees no files, no passwords, no keys and no other stations. A track or a listener is there only if the permissions let it read them.
- It has 64 MB of memory and a minute of time. If it works too much it is stopped, and the music does not notice: it runs on its own, with a lower priority than the sound.
- It makes at most 200 requests each time, and starts by itself at most 20 times a minute on each station.

Still, an extension does things for real: one that may manage the music can also delete it. Before saying yes, think about who wrote it.

## Three to begin with

They are in [samples/extensions](../samples/extensions), one for each language. `./build.sh` in that folder makes the .zip files, and needs only Docker.

| Extension | What it does | Written in |
| --- | --- | --- |
| Jingle of the record | When the station has more listeners than ever, it plays a jingle after the track | Rust |
| Earthquakes nearby | It keeps the text of an announcement up to date with the earthquakes around your town | Go |
| Clean titles | It removes "(Official Video)", "[Lyrics]" and the like from the titles | TypeScript |

## Writing one

The .zip holds two files: `extension.json`, where the extension says what it is, and `program.wasm`, the program.

```json
{
  "id": "jingle-record",
  "name": "Jingle of the record",
  "version": "1.0",
  "description": "When the station has more listeners than ever, it plays a jingle.",
  "wants": { "actions": ["broadcast"] },
  "hosts": ["api.example.com"],
  "when": ["listener_gained", "button"],
  "minutes": 0,
  "settings": [{ "key": "jingle", "label": "Number of the track", "type": "number" }]
}
```

- `id`: small letters, numbers and dashes. It never changes: a file with the same one is a new version.
- `wants`: the permissions, with the names that the API uses. In `actions` those of a station: `view`, `reports`, `logs`, `profile`, `broadcast`, `streamers`, `mounts`, `relays`, `media`, `playlists`, `webhooks`, `podcasts`, `studio`. In `global` those of the server. With `"reads": true` it can only look.
- `hosts`: the servers it speaks with. `*.example.com` means all those of a domain.
- `when`: what makes it start. `button`, or what happens on air: `song_changed`, `song_changed_live`, `listener_gained`, `listener_lost`, `live_connect`, `live_disconnect`, `station_online`, `station_offline`, `silence`, `silence_end`, `request`, `message`, `show_soon`.
- `minutes`: it also starts every so many minutes. 0 or nothing: it does not.
- `settings`: what to ask whoever installs it. The types are `text`, `number`, `secret` and `yes`.

### How it speaks

The program reads lines and writes lines, each a JSON. It starts, reads what has happened, does its work and ends. The first line that it reads is like this:

```json
{"event": "listener_gained", "time": "…", "station": {"id": 1, "name": "…"}, "now": {…}, "settings": {"jingle": 12}, "notes": null}
```

`now` is what the public API says about the station: the track on air, the next one, the listeners, the show. Then it can ask, and after each request it reads one line with the answer:

| It writes | What happens |
| --- | --- |
| `{"call": "GET /api/stations/{station}/queue"}` | It asks the API. `{station}` becomes the number of the station. What to send goes in `body` |
| `{"fetch": "https://api.example.com/x"}` | It asks a server outside. There can be `method`, `headers`, and `json` or `body` |
| `{"remember": {"record": 31}}` | Next time it finds this in `notes`. Each station has its own, up to 64 kB |

An answer has `status`, which is 200 when it went well, and `body`. Every other line that the program writes ends up on its page. A program that ends with a code other than 0 has failed, and the page says so.

The list of the calls is under **My account > API docs**.

### Building it

- **Rust**: `cargo build --release --target wasm32-wasip1`
- **Go**: `GOOS=wasip1 GOARCH=wasm go build -o program.wasm`
- **TypeScript and JavaScript**: make a single file with esbuild, then `javy build` with [Javy](https://github.com/bytecodealliance/javy).
