# Diretta video

La tua stazione può essere anche una diretta video, su YouTube, Twitch, Instagram, Facebook, Telegram, Kick, TikTok e qualsiasi servizio che accetti RTMP. OpenRegia disegna il video da solo: il brano in onda con la copertina, l'artista, l'avanzamento, cosa arriva dopo e le barre che si muovono con la musica. Non c'è niente da installare e nessun computer da lasciare acceso.

Trovi tutto in **Integrazioni > Diretta video**.

## Andare in diretta su una piattaforma

1. Premi **Aggiungi una piattaforma** e sceglila.
2. Segui i passi nella finestra: dicono dove quella piattaforma tiene la chiave della diretta.
3. Incolla la chiave, scegli la qualità e premi **Vai in diretta**.

Da quel momento la diretta parte e si ferma insieme alla stazione. Se la piattaforma chiude il collegamento, OpenRegia dice perché e riprova da solo. La chiave resta nascosta: dal gestionale nessuno può rileggerla.

| Piattaforma | Formato | Buono a sapersi |
|---|---|---|
| YouTube | Orizzontale | La prima volta YouTube può impiegare fino a 24 ore per attivare le dirette |
| Twitch | Orizzontale | La chiave resta la stessa |
| Facebook | Orizzontale | Attiva la chiave persistente, altrimenti cambia a ogni diretta |
| Telegram | Orizzontale | Funziona nei canali e nei gruppi, dal menu della diretta |
| Kick | Orizzontale | Copia sia l'indirizzo sia la chiave |
| Instagram | Verticale | Da un computer, con un account professionale. La chiave cambia a ogni diretta |
| TikTok | Verticale | Solo alcuni account ricevono una chiave, e cambia a ogni diretta |

Ogni piattaforma può avere il suo formato e la sua qualità, e puoi cambiarli quando vuoi.

## Brani con il video

Carica un file MP4, MKV, MOV o WebM insieme alla musica. La radio ne suona l'audio come per qualsiasi brano e la diretta mostra le immagini, a tempo con la musica, con il titolo in una striscia in basso. Anche i video possono stare su un [archivio esterno](storage.md).

## Testi a scorrimento

Attiva **Testi a scorrimento** e le parole seguono la musica, riga per riga, accanto alla copertina. OpenRegia trova il punto esatto del brano confrontando il suono, quindi restano a tempo anche dopo una dissolvenza o un inizio tagliato.

![La diretta video: i testi scorrono accanto alla copertina, e la riga cantata è più scura](../img/it/live-video.webp)

Le parole arrivano da due posti:

- **Dal brano stesso.** Incolla un testo con i tempi (formato LRC, righe come `[01:23.45]Le parole`) in **Testo**, fra i dettagli del brano. Vengono letti anche i testi già presenti nel file.
- **Da [LRCLIB](https://lrclib.net)**, un archivio libero scritto dai suoi utenti, se attivi **Cerca online quelli che mancano**. Riceve solo artista e titolo. OpenRegia prende solo i testi scritti per una registrazione della stessa durata e li conserva, così ogni brano si cerca una volta sola.

Un brano senza tempi mostra il video di sempre, e lo stesso fanno le dirette dei DJ e i brani con un video.

I testi sono protetti dal diritto d'autore. LRCLIB non chiede soldi, ma non rilascia nemmeno una licenza per mostrarli in pubblico: per questo tutte e due le opzioni sono spente all'inizio. Le grandi app comprano la licenza da aziende come Musixmatch, con contratti riservati alle imprese. Se hai un accordo del genere, incolla qui i testi che ti forniscono.

## Sulla tua pagina

**Fai guardare la stazione** aggiunge un pulsante Guarda alla pagina pubblica. All'inizio è spento, perché ogni persona che guarda usa la banda del tuo server: 100 persone a 480p sono circa 130 Mbit/s. Su YouTube o Twitch dal tuo server parte una copia sola, quante che siano le persone.

## Cosa serve al server

Una qualità a 720p usa circa il 10% di un core del processore, una a 1080p circa il 14%. Le piattaforme con lo stesso formato e la stessa qualità usano lo stesso video, quindi aggiungerne un'altra costa quasi solo banda.

| Qualità | Banda in uscita per ogni piattaforma |
|---|---|
| 1080p | 4,7 Mbit/s |
| 720p | 2,7 Mbit/s |
| 480p | 1,3 Mbit/s |
| 360p | 0,8 Mbit/s |

Se il processore non ce la fa, la pagina te lo dice.

## Diritti sulla musica

Di solito le licenze di una web radio non coprono queste piattaforme. Riconoscono la musica da sole e possono silenziare, bloccare o chiudere una diretta con brani di cui non hai i diritti, e segnalazioni ripetute possono costarti l'account. Controlla i tuoi accordi, oppure usa musica di cui hai i diritti.
