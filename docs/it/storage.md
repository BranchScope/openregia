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

## Spostare una libreria già in onda

1. Aggiungi il nuovo archivio.
2. Accanto a quello attuale apri il menu e scegli **Sposta su un altro archivio**.

I file si copiano mentre la stazione continua a suonare. Quando sono arrivati tutti e sono stati controllati, la stazione passa da sola al nuovo posto. Playlist, statistiche e punti di attacco restano come sono. Gli originali non si toccano: li elimini tu, con un pulsante, quando il risultato ti convince.

## Se l'archivio non risponde più

- **Brani a portata di mano.** I brani passati più di recente restano anche sul server, così partono subito e la stazione supera una breve interruzione. Scegli quanto spazio possono occupare in **Sistema > Impostazioni**.
- **Seconda copia.** Scegli **Tieni una seconda copia** e OpenRegia copia ogni file su un altro archivio e aggiorna la copia ogni ora. Se il primo archivio non risponde più, la stazione suona dal secondo e ti avvisa, senza che nessuno faccia niente.

Un fornitore diverso per la seconda copia ti protegge anche da un problema con l'account, non solo da un disco rotto. Se invece si ferma tutto il server, vedi il [server di riserva](standby-server.md).

## Quanto spazio serve

| Cosa | Spazio |
|---|---|
| 1.000 canzoni in MP3 a 320 kbps | circa 9 GB |
| 1.000 canzoni in FLAC | circa 30 GB |
| 100 video musicali in 1080p, di 4 minuti l'uno | da 15 a 20 GB circa |
| Un'ora di registrazione in diretta a 192 kbps | circa 85 MB |

Passare dal FLAC a un buon MP3 o AAC è il modo più facile per spendere meno: la trasmissione è comunque compressa.

## Prima di scegliere un fornitore

- **Se carichi file di cui non hai i diritti, la responsabilità è tua.** Tieni la musica che hai comprato o ricevuto regolarmente, e conserva le prove. Un archivio privato usato solo dalla tua stazione non è un sito di download, ma per trasmettere servono comunque le licenze del tuo paese.
- **Tieni l'archivio privato.** A OpenRegia non serve mai un bucket pubblico: chi ascolta riceve l'audio dalla stazione, non dall'archivio.
- **Scegli un posto vicino al server**, meglio se nello stesso data center o paese. I brani partono prima.
- **Leggi le condizioni sullo streaming.** Alcuni fornitori economici non permettono di usare il loro spazio per servire contenuti ad altri.
