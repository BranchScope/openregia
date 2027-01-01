# Musica su un archivio esterno

Il server che fa andare la radio non deve per forza contenere i tuoi file. Musica, video, registrazioni, podcast e backup possono stare su uno storage box a noleggio, su un NAS o in un bucket nel cloud, mentre il server pensa solo a suonare e a trasmettere.

Trovi tutto in **Sistema > Archivi**.

## Dove puoi tenere i file

| Tipo | Esempi | Buono a sapersi |
|---|---|---|
| Questo server | la scelta iniziale | Il più semplice, e basta per una libreria piccola |
| Un altro computer via SFTP | Hetzner Storage Box, un NAS, qualsiasi macchina Linux | Di solito il più economico per terabyte, a prezzo fisso |
| Archivio compatibile con S3 | Backblaze B2, Wasabi, Cloudflare R2, AWS, MinIO | Paghi quello che usi; guarda quanto costano i download |

Prima di salvare un nuovo archivio OpenRegia ci scrive e cancella un piccolo file di prova, così scopri subito se qualcosa non va. La prima volta che si collega via SFTP mostra l'impronta del server e ti chiede di confermarla.

## Passo per passo: una Storage Box di Hetzner

Una Storage Box è spazio in affitto, a prezzo fisso ogni mese: la musica sta lì e il tuo server la suona e basta. Gli stessi passi li trovi in OpenRegia, in **Sistema > Archivi > Come affittare una Storage Box di Hetzner**, con un pulsante che compila il modulo per te.

**1. Crea la box.** Entra nella [console di Hetzner](https://console.hetzner.com/projects), apri un progetto, scegli **Storage Boxes** e poi **Create Storage Box**.

| Nella pagina di Hetzner | Cosa scegliere |
|---|---|
| Location | Quella più vicina al tuo server |
| Type | BX11, la più piccola, basta per cominciare: puoi ingrandirla dopo |
| Access | Password. Scegline una lunga, solo per questo, e tienila da parte |
| Additional settings | Accendi **External Reachability**. Puoi farne a meno solo se anche il tuo server è di Hetzner. Lascia spente le altre: SSH Support non serve |
| Name | Un nome a piacere |

**2. Scrivila in OpenRegia.** In **Sistema > Archivi** premi **Nuovo archivio**:

| In OpenRegia | Cosa scrivere |
|---|---|
| Contiene | Musica |
| Dove | Altro computer via SFTP |
| Cartella nell'archivio | `openregia/music`, senza barra all'inizio |
| Server | Quello scritto nella pagina della box, come `u123456.your-storagebox.de` |
| Porta | `22` |
| Utente | Quello scritto nella pagina della box, come `u123456` |
| Password o chiave privata | La password che hai scelto |

**3. Provala.** Premi **Prova e crea**. La prima volta OpenRegia mostra l'impronta del server e ti chiede di confermarla.

**4. Sposta la musica che hai già**, come spiegato qui sotto.

Per i backup rifai il secondo passo con **Backup** al posto della musica e un'altra cartella, per esempio `openregia/backup`: la box è la stessa.

Se non si collega, controlla che **External Reachability** sia accesa, che la porta sia 22 e che la password non abbia spazi in fondo o all'inizio. A una box appena creata può servire qualche minuto. Con un altro fornitore funziona allo stesso modo, se offre SFTP.

## Spostare una libreria già in onda

1. Aggiungi il nuovo archivio.
2. Accanto a quello attuale apri il menu e scegli **Sposta su un altro archivio**.

I file si copiano mentre la stazione continua a suonare. Quando sono arrivati tutti e sono stati controllati, la stazione passa da sola al nuovo posto. Playlist, statistiche e punti di attacco restano come sono. Gli originali non si toccano: li elimini tu, con un pulsante, quando il risultato ti convince.

## Se l'archivio non risponde più

- **Brani a portata di mano.** I brani passati più di recente restano anche sul server, così partono subito e la stazione supera una breve interruzione. Scegli quanto spazio possono occupare in **Sistema > Impostazioni**.
- **Seconda copia.** Scegli **Tieni una seconda copia** e OpenRegia copia ogni file su un altro archivio e aggiorna la copia ogni ora. Se il primo archivio non risponde più, la stazione suona dal secondo e ti avvisa, senza che nessuno faccia niente.

Un fornitore diverso per la seconda copia ti protegge anche da un problema con l'account, non solo da un disco rotto. Se invece si ferma tutto il server, vedi il [server di riserva](standby-server.md).

Dalla versione 1.10.2 aspettano anche le registrazioni, i video delle dirette e le voci una per una: se l'archivio non risponde quando la diretta finisce restano sul server, nella cartella `waiting`, e partono da sole entro due minuti dal suo ritorno. Un riavvio non le tocca. Fino ad allora occupano spazio sul disco del server.

## Quanto spazio serve

| Cosa | Spazio |
|---|---|
| 1.000 canzoni in MP3 a 320 kbit/s | circa 9 GB |
| 1.000 canzoni in FLAC | circa 30 GB |
| 100 video musicali in 1080p, di 4 minuti l'uno | da 15 a 20 GB circa |
| Un'ora di registrazione in diretta a 192 kbit/s | circa 85 MB |

Passare dal FLAC a un buon MP3 o AAC è il modo più facile per spendere meno: la trasmissione è comunque compressa.

## Prima di scegliere un fornitore

- **Se carichi file di cui non hai i diritti, la responsabilità è tua.** Tieni la musica che hai comprato o ricevuto regolarmente, e conserva le prove. Un archivio privato usato solo dalla tua stazione non è un sito di download, ma per trasmettere servono comunque le licenze del tuo paese.
- **Tieni l'archivio privato.** A OpenRegia non serve mai un bucket pubblico: chi ascolta riceve l'audio dalla stazione, non dall'archivio.
- **Scegli un posto vicino al server**, meglio se nello stesso data center o paese. I brani partono prima.
- **Leggi le condizioni sullo streaming.** Alcuni fornitori economici non permettono di usare il loro spazio per servire contenuti ad altri.
