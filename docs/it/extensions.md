# Estensioni

Un'estensione è un piccolo programma che aggiunge quello che OpenRegia non fa. Chiunque può scriverne una, in Rust, Go, TypeScript o in qualsiasi altro linguaggio che diventa [WebAssembly](https://webassembly.org). Ognuna fa solo quello che le permetti.

Le estensioni arrivano con la versione 2.0.0. Finché non ne installi una, non occupano niente.

## Installarne una

1. In **Sistema > Estensioni** scegli **Installa da un file**, e prendi il file .zip.
2. Leggi che cosa chiede: che cosa può fare, con quali server parla, quando parte.
3. Scegli le stazioni dove lavora, scrivi le sue impostazioni, e premi **Permetti e salva**. Se non ti fidi, annulla ed eliminala: fino al tuo sì non fa niente.

**Avviala ora** la fa partire subito. Sotto il suo nome leggi che cosa ha scritto, dal più recente. Per aggiornarla installa il file nuovo sopra al vecchio: le impostazioni restano. Se la nuova versione chiede più di prima, si ferma e aspetta un altro sì.

Questa pagina la vedono solo gli amministratori.

## Che cosa non può fare

- Lavora a nome di chi ha detto sì, una stazione alla volta, con i permessi che ha chiesto e nessun altro. Usa la stessa API delle pagine, con gli stessi controlli.
- Parla solo con i server che ha nominato, e mai con l'interno della tua rete.
- Non vede file, password, chiavi né altre stazioni. Un brano o un ascoltatore ci sono solo se i permessi glieli lasciano leggere.
- Ha 64 MB di memoria e un minuto di tempo. Se lavora troppo viene fermata, e la musica non se ne accorge: gira per conto suo, con una priorità più bassa del suono.
- Fa al massimo 200 richieste ogni volta, e parte da sola al massimo 20 volte al minuto su ogni stazione.

Un'estensione però fa le cose per davvero: una che può gestire la musica può anche cancellarla. Prima di dire sì, pensa a chi l'ha scritta.

## Tre per cominciare

Sono in [samples/extensions](../../samples/extensions), una per ogni linguaggio. `./build.sh` in quella cartella prepara i file .zip, e ha bisogno solo di Docker.

| Estensione | Che cosa fa | Scritta in |
| --- | --- | --- |
| Jingle of the record | Quando la stazione ha più ascoltatori che mai, manda un jingle dopo il brano | Rust |
| Earthquakes nearby | Tiene aggiornato il testo di un annuncio con i terremoti intorno alla tua città | Go |
| Clean titles | Toglie dai titoli "(Official Video)", "[Lyrics]" e simili | TypeScript |

## Scriverne una

Nel .zip ci sono due file: `extension.json`, dove l'estensione dice che cos'è, e `program.wasm`, il programma.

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

- `id`: lettere minuscole, numeri e trattini. Non cambia mai: un file con lo stesso è una nuova versione.
- `wants`: i permessi, con i nomi che usa l'API. In `actions` quelli di una stazione: `view`, `reports`, `logs`, `profile`, `broadcast`, `streamers`, `mounts`, `relays`, `media`, `playlists`, `webhooks`, `podcasts`, `studio`. In `global` quelli del server. Con `"reads": true` può solo guardare.
- `hosts`: i server con cui parla. `*.example.com` vuol dire tutti quelli di un dominio.
- `when`: che cosa la fa partire. `button`, cioè il pulsante, oppure quello che succede in onda: `song_changed`, `song_changed_live`, `listener_gained`, `listener_lost`, `live_connect`, `live_disconnect`, `station_online`, `station_offline`, `silence`, `silence_end`, `request`, `message`, `show_soon`.
- `minutes`: parte anche ogni tot minuti. 0 o niente: non lo fa.
- `settings`: che cosa chiedere a chi la installa. I tipi sono `text`, `number`, `secret` e `yes`.

### Come parla

Il programma legge righe e scrive righe, ognuna un JSON. Parte, legge che cosa è successo, fa il suo lavoro e finisce. La prima riga che legge è così:

```json
{"event": "listener_gained", "time": "…", "station": {"id": 1, "name": "…"}, "now": {…}, "settings": {"jingle": 12}, "notes": null}
```

`now` è quello che l'API pubblica dice della stazione: il brano in onda, il prossimo, gli ascoltatori, il programma. Poi può chiedere, e dopo ogni richiesta legge una riga con la risposta:

| Scrive | Che cosa succede |
| --- | --- |
| `{"call": "GET /api/stations/{station}/queue"}` | Chiede all'API. `{station}` diventa il numero della stazione. Quello da mandare va in `body` |
| `{"fetch": "https://api.example.com/x"}` | Chiede a un server esterno. Ci possono essere `method`, `headers`, e `json` o `body` |
| `{"remember": {"record": 31}}` | La volta dopo lo ritrova in `notes`. Ogni stazione ha il suo, fino a 64 kB |

Una risposta ha `status`, che è 200 quando è andata bene, e `body`. Ogni altra riga che il programma scrive finisce nella sua pagina. Un programma che finisce con un codice diverso da 0 è fallito, e la pagina lo dice.

L'elenco delle chiamate è in **Il mio account > Documentazione API**.

### Costruirla

- **Rust**: `cargo build --release --target wasm32-wasip1`
- **Go**: `GOOS=wasip1 GOARCH=wasm go build -o program.wasm`
- **TypeScript e JavaScript**: prepara un file unico con esbuild, poi `javy build` con [Javy](https://github.com/bytecodealliance/javy).
