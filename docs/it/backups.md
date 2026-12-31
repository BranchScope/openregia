# Backup, e tornare a un momento

Sono due, tutti e due in **Sistema > Backup**. Insieme vanno bene.

| | Backup programmato | Backup continuo |
|---|---|---|
| Ogni quanto | Una volta al giorno, all'ora che scegli | Entro mezzo minuto da ogni cambiamento |
| Dove | Su questo server o in un [archivio](storage.md) | In un archivio di tipo **Backup** |
| Cosa contiene | Impostazioni, playlist, palinsesto, statistiche, immagini. Anche la musica, se lo chiedi | Le stesse cose, mai la musica |
| Cosa perdi se il server si rompe | Fino a un giorno | L'ultimo mezzo minuto |
| Dove si torna | A uno dei giorni che conservi | A qualsiasi minuto |

## Backup continuo

_Dalla versione 1.10.0._ Chi cancella per sbaglio una playlist alle 9:43 può tornare alle 9:42.

1. In **Sistema > Archivi** controlla che ci sia un archivio di tipo **Backup**. Meglio se non è su questo computer: se si rompe il disco, è ancora tutto lì. Va bene una [Storage Box di Hetzner](storage.md#passo-per-passo-una-storage-box-di-hetzner), un NAS o un bucket S3.
2. In **Sistema > Backup > Backup continuo** accendi **Manda subito ogni cambiamento**.
3. Scegli **Quanti giorni indietro** vuoi poter tornare: da 1 a 90, all'inizio 7.

Una volta al giorno parte una copia intera, e dopo solo quello che cambia, in file piccoli. La pagina dice fino a quando è tutto al sicuro. Se l'archivio non risponde, i cambiamenti aspettano su questo server e partono quando torna. Se [cifri i backup](encryption.md#cifrare-tutto-il-backup), sono cifrati anche questi.

**Non contiene** la musica e le registrazioni: per quelle c'è la [seconda copia](storage.md), in **Archivi**. Le righe su come sta il computer e su chi è collegato ci sono solo nella copia del giorno.

All'inizio è spento. Da spento il database non prende nota di niente, e non costa niente.

## Tornare indietro

**Sistema > Backup > Torna a un momento > Scegli il momento.** Scrivi il giorno e l'ora.

- **Torna indietro** rimette impostazioni, playlist, palinsesto e statistiche di tutte le stazioni come erano allora. La radio tace per circa mezzo minuto. La musica resta dov'è.
- **Fai solo un file di backup di quel momento, senza cambiare niente** serve a guardare prima: il file finisce tra le copie disponibili.
- Puoi ripensarci e tornare avanti: anche quello che c'era prima di tornare indietro resta come momento.

Se il server non parte, o preferisci il terminale:

```
./openregia.sh restore "2026-12-31 09:42"
```

## Su un altro server

Se il server è perso, installa OpenRegia su uno nuovo, aggiungi lo stesso archivio di tipo **Backup** e apri **Scegli il momento**: sotto **Momenti di** c'è anche **Un altro server**. Chiede il [codice di recupero](encryption.md#la-prima-cosa-da-fare), o la password dei backup, del server che non c'è più. È quel codice ad aprire chiavi e password, quindi fallo prima che ti serva.

## Prima delle versioni

`./openregia.sh update` fa un backup suo prima di ogni aggiornamento, qualunque cosa tu abbia acceso qui. Vedi [Check-up e aggiornamenti](upkeep.md).
