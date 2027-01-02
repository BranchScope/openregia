# Backup, e tornare a un momento

Sono due, tutti e due in **Sistema > Backup**. Insieme vanno bene.

| | Backup programmato | Backup continuo |
|---|---|---|
| Ogni quanto | Una volta al giorno, all'ora che scegli | Entro mezzo minuto da ogni cambiamento |
| Dove | Su questo server o in un [archivio](storage.md) | In un archivio di tipo **Backup** |
| Cosa contiene | Impostazioni, playlist, palinsesto, statistiche, immagini, il brano di emergenza e il suono iniziale di ogni flusso. Anche la musica, se lo chiedi | Le stesse cose, mai la musica |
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

## Si apre davvero?

_Dalla versione 1.11.0._ Un backup che nessuno ha mai aperto potrebbe rivelarsi rovinato proprio il giorno in cui serve. Una volta alla settimana, subito dopo un backup, OpenRegia prende l'ultimo **da dove è stato mandato** e lo ripristina in un database a parte, che poi cancella. La radio non viene toccata.

Controlla che il file sia intero, che ogni parte del database torni con tutte le sue righe, che ci siano le immagini e che chiavi e password si aprano. Se il backup contiene la musica, controlla che i file ci siano, con la dimensione giusta. Se il backup continuo è acceso, controlla anche che si applichino gli ultimi cambiamenti, fino all'ultimo minuto mandato.

- Il risultato è in **Sistema > Backup > Prova dei backup**, insieme agli ultimi dieci. **Provalo adesso** ne fa una subito.
- Se qualcosa non va, dice cosa fare. L'avviso è anche in **Sistema > Stato del server**, nel check-up e sul [telecomando di Telegram](remote-control.md), se lo usi.
- All'inizio è accesa. Per spegnerla: **Prova l'ultimo backup ogni settimana**. Senza backup non c'è niente da provare, e non fa niente.

Lavora con calma, lascia il processore a tutto il resto e non parte mai durante una diretta: se ne comincia una, si ferma. Sul nostro computer un database da 1,3 GB ha richiesto circa un minuto con due core del processore e due minuti con uno, e il suono non ha avuto pause più lunghe del solito. A una radio piccola bastano pochi secondi.

Da sapere:

- Serve spazio libero: il doppio del database, più 1 GB. Se non basta, lo dice e non comincia.
- Scarica il backup dall'archivio. Se l'archivio fa pagare quello che scarichi, tienilo presente. Sopra i 5 GB la prova settimanale non legge la musica: **Provalo adesso** sì.
- Non può provare il tuo [codice di recupero](encryption.md#la-prima-cosa-da-fare): ce l'hai solo tu. Controlla di sapere dov'è.
- Se usi un PostgreSQL tuo, il suo utente deve poter creare database e ruoli. Quello installato con OpenRegia può già.

## Su un altro server

Se il server è perso, installa OpenRegia su uno nuovo, aggiungi lo stesso archivio di tipo **Backup** e apri **Scegli il momento**: sotto **Momenti di** c'è anche **Un altro server**. Chiede il [codice di recupero](encryption.md#la-prima-cosa-da-fare), o la password dei backup, del server che non c'è più. È quel codice ad aprire chiavi e password, quindi fallo prima che ti serva.

## Le impostazioni in un file

_Dalla versione 1.14.0._ Un backup serve a rimettere a posto tutto. Per guardare le impostazioni, confrontarle o copiarle, ogni stazione può scriverle tutte in un testo che si legge: flussi, playlist con i loro orari, DJ, orologi, annunci, programmi, sponsor, automazioni, l'aspetto della pagina, il suono.

**Stazione > Impostazioni**, pulsante **In un file**:

- **Scarica le impostazioni** ti dà `la-tua-stazione.yaml`. L'ordine è sempre lo stesso, quindi due file di due giorni sono diversi solo dove è cambiato qualcosa.
- **Scegli il file** confronta un file con la stazione com'è adesso, e mostra una per una le cose che cambierebbero. Finché non premi il pulsante **Applica 3 modifiche** non tocca niente. Arriva tutto come un'unica modifica: **Annulla** rimette tutto com'era.
- **Oppure da un'altra tua stazione** fa lo stesso senza scaricare niente.

Nel file puoi anche scrivere a mano, o tenerne solo un pezzo. Questo è un file intero:

```yaml
openregia: 1
playlists:
  - name: Musica del mattino
    weight: 5
    schedule:
      - start_time: "07:00"
        end_time: "10:00"
        days: [mon, tue, wed, thu, fri]
```

Quello che il file non dice resta com'è. Per togliere le playlist, i DJ e il resto che nel file non c'è, spunta **Togli anche quello che nel file non c'è**. Podcast, sponsor e obiettivi restano sempre, perché con loro se ne andrebbe la loro storia.

Da sapere:

- **Nel file non ci sono mai**: chiavi, password, codici di accesso, gli account delle integrazioni, gli indirizzi IP bloccati, le note su un DJ o su uno sponsor, il codice Liquidsoap. Un indirizzo che potrebbe aprire qualcosa, come `http://utente:password@…`, dice che è stato lasciato fuori. In un'altra stazione li riscrivi a mano, e l'elenco ti dice quali.
- Musica, jingle, registrazioni, immagini, episodi e i brani scelti a mano per una playlist non sono impostazioni: quelli stanno nel [backup](#backup-e-tornare-a-un-momento). Le cartelle collegate e le regole di una playlist nel file ci sono.
- In un'altra stazione le cose si ritrovano per nome. Se un nome non c'è, l'elenco lo dice.
- Puoi cambiare solo quello che il tuo ruolo permette.

Per tenerlo in Git, un programma può scaricarlo con una [chiave API](upkeep.md) di chi si occupa della stazione:

```sh
curl -fsS -H "Authorization: Bearer LA-TUA-CHIAVE" https://radio.example.com/api/stations/la-tua-stazione/file > la-tua-stazione.yaml
```

## I modelli

_Dalla versione 1.19.0._ Un programma, un orologio, una playlist, un tema o un [periodo speciale](clock.md#i-periodi-speciali) che funziona può passare a un'altra stazione in un momento, o restare pronto per la prossima che apri.

Apri il suo menu (i tre puntini accanto a una playlist, a un programma, a un periodo speciale o a un tuo tema; per un orologio il pulsante in fondo alla sua pagina) e scegli **Usa altrove**. Poi scegli dove:

- **Un'altra tua stazione.** Prima vedi cosa arriverebbe, cosa c'è già e cosa controllare. Non succede niente finché non premi **Copia lì**.
- **Tieni pronto per la prossima stazione.** Va in **Stazione > Modelli**, che è lo stesso elenco in ogni stazione. Lì **Usa qui** lo porta nella stazione in cui sei. Quello che tieni resta com'era quel giorno, anche se l'originale cambia o la sua stazione viene eliminata.

Ogni cosa porta con sé quello di cui è fatta: un orologio le sue playlist e i suoi annunci, una scaletta le sue playlist, un programma le sue playlist e la sua immagine, un tema le sue immagini.

- **Arriva spento**, a meno che tu non scelga **Attiva subito**. In onda e sulla pagina pubblica non cambia niente finché non lo attivi.
- **Quello che c'è resta com'è.** Se l'orologio ha bisogno della playlist "Jingle" e l'altra stazione ne ha già una con quel nome, si usa quella. Se c'è già un orologio con lo stesso nome, quello nuovo si chiama "Mattina (2)".
- Arriva tutto come un'unica modifica: **Annulla** lo toglie.

Da sapere:

- **I brani** arrivano quando le due stazioni condividono la musica, o quando la stessa canzone è nella musica dell'altra. I file audio non vengono copiati: la finestra dice quanti brani su quanti sono stati trovati.
- **Le persone non viaggiano**: un programma va senza i suoi DJ, a meno che l'altra stazione non abbia un DJ con lo stesso nome utente. Anche i podcast restano dove sono.
- Puoi prendere da una stazione, e portare in un'altra, solo le cose che il tuo ruolo ti lascia cambiare lì. Un modello lo vede chi lo tiene e chi si occupa di quelle cose nella stazione da cui viene. Solo chi lo tiene, o un amministratore, può rinominarlo o eliminarlo.
- Per copiare una stazione intera, duplicala da **Le mie stazioni**; per confrontarne due usa [le impostazioni in un file](#le-impostazioni-in-un-file).

## Prima delle versioni

`./openregia.sh update` fa un backup suo prima di ogni aggiornamento, qualunque cosa tu abbia acceso qui. Vedi [Check-up e aggiornamenti](upkeep.md).
