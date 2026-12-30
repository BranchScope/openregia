# Diretta video

La tua stazione può essere anche una diretta video, su YouTube, Twitch, Instagram, Facebook, Telegram, Kick, TikTok e qualsiasi servizio che accetti RTMP. OpenRegia disegna il video da solo: il brano in onda con la copertina, l'artista, l'avanzamento, cosa arriva dopo e le barre che si muovono con la musica. Non c'è niente da installare e nessun computer da lasciare acceso.

Trovi tutto in **Integrazioni > Diretta video**.

## Andare in diretta su una piattaforma

1. Premi **Aggiungi una piattaforma** e sceglila.
2. Segui i passi nella finestra: dicono dove quella piattaforma tiene la chiave della diretta.
3. Incolla la chiave, scegli la qualità e premi **Vai in diretta**.

Da quel momento la diretta parte e si ferma insieme alla stazione. Se la piattaforma chiude il collegamento, OpenRegia dice perché e riprova da solo. Se il collegamento si rompe aspetta prima 12 secondi: la piattaforma deve accorgersi che la vecchia diretta non c'è più, altrimenti chi guarda vedrebbe un'immagine vuota. La chiave resta nascosta: dal gestionale nessuno può rileggerla.

| Piattaforma | Formato | Buono a sapersi |
|---|---|---|
| YouTube | Orizzontale | La prima volta YouTube può impiegare fino a 24 ore per attivare le dirette |
| Twitch | Orizzontale | La chiave resta la stessa |
| Facebook | Orizzontale | Attiva la chiave persistente, altrimenti cambia a ogni diretta |
| Telegram | Orizzontale | Funziona nei canali e nei gruppi, dal menu della diretta |
| Kick | Orizzontale | Copia sia l'indirizzo sia la chiave |
| Instagram | Verticale | Da un computer, con un account professionale. La chiave cambia a ogni diretta |
| TikTok | Verticale | Solo alcuni account ricevono una chiave, e cambia a ogni diretta |

Ogni piattaforma può avere il suo formato e la sua qualità, e puoi cambiarli quando vuoi. YouTube e gli indirizzi che scrivi tu accettano anche 1440p. L'audio arriva dall'indirizzo migliore della tua stazione: se ne hai uno a 320 kbit/s, lo sente anche chi guarda la diretta.

### Perché Telegram riceve un video più leggero

Telegram non rielabora la diretta. Taglia quello che riceve in pezzi da un secondo e li consegna così come sono, e le sue app leggono solo i primi 512 KB di ogni pezzo. Quello che non ci sta va perso, audio compreso: la musica sembra rallentare e si stacca dalle immagini. Per questo nessun secondo del video per Telegram supera mai quella misura, nemmeno quando le immagini cambiano molto. 1080p a 3,2 Mbit/s con audio stereo a 256 kbit/s è il massimo che arriva intero.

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

**Fai guardare la stazione** aggiunge un pulsante Guarda alla pagina pubblica. All'inizio è spento, perché ogni persona che guarda usa la banda del tuo server: 100 persone a 720p sono circa 290 Mbit/s. Su YouTube o Twitch dal tuo server parte una copia sola, quante che siano le persone.

## Cosa serve al server

Con un processore recente, una qualità a 720p usa circa un quinto di un core, 1080p un quarto e 1440p poco più di metà. Telegram, la pagina pubblica e le chiamate usano lo stesso video quando hanno la stessa qualità, e così le altre piattaforme fra loro: aggiungerne un'altra costa quasi solo banda.

| Qualità | YouTube, Twitch e le altre | Telegram, pagina pubblica e chiamate |
|---|---|---|
| 1440p | 10,3 Mbit/s | |
| 1080p | 6,2 Mbit/s | 3,5 Mbit/s |
| 720p | 3,7 Mbit/s | 2,9 Mbit/s |
| 480p | 1,7 Mbit/s | 1,6 Mbit/s |
| 360p | 0,9 Mbit/s | 0,9 Mbit/s |

Se il processore non ce la fa, la pagina te lo dice. Su un server virtuale controlla che si veda il processore vero: con uno generico, spesso chiamato "QEMU Virtual CPU", lo stesso video costa circa sei volte tanto. Se il fornitore lo permette, imposta il tipo di processore su `host`.

## Diritti sulla musica

Di solito le licenze di una web radio non coprono queste piattaforme. Riconoscono la musica da sole e possono silenziare, bloccare o chiudere una diretta con brani di cui non hai i diritti, e segnalazioni ripetute possono costarti l'account. Controlla i tuoi accordi, oppure usa musica di cui hai i diritti.
