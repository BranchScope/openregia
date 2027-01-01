# Check-up e aggiornamenti

Come sapere che tutto funziona, e come passare a una versione nuova senza sorprese.

## Check-up

Premi **Check-up** in alto, in qualsiasi pagina di una stazione; sul telefono è nella **Panoramica**. In pochi secondi OpenRegia:

- ascolta ogni indirizzo della stazione e ne misura il volume;
- entra da fuori, dal tuo dominio, e guarda il certificato HTTPS e le porte;
- bussa alle piattaforme delle tue [dirette video](live-video.md);
- scrive e rilegge un file in ogni archivio;
- guarda disco, memoria, processore, database, orologio e backup, e se hai un [codice di recupero](encryption.md).

Quello che ha bisogno di attenzione viene per primo, e dice in parole semplici che cosa fare. Il check-up non cambia niente e nessuno lo sente: puoi farlo anche durante un programma.

Certi router di casa non lasciano che un computer raggiunga sé stesso dal suo indirizzo pubblico. In quel caso una porta può sembrare chiusa e invece è aperta: prova anche da un telefono con i dati mobili.

Se una chiave di trasmissione è giusta si vede solo andando in diretta. Il check-up ti dice che la piattaforma risponde, non che accetterà la chiave.

## Cosa sta facendo il server

**Sistema > Stato del server**, dalla versione 1.8.0, non mostra solo quanto è pieno il server:

- **Chi sta usando il processore**: il mix della programmazione, la diretta video, il suono codificato per chi ascolta, i lavori che possono aspettare e tutto il resto della macchina.
- **Com'è andato il server** nell'ultimo giorno o negli ultimi sette: processore, memoria, fotogrammi persi della diretta video e buchi nel suono. Si conta un buco quando il suono di una stazione si ferma per un secondo o più.
- **Preso dal fornitore**: su un server in affitto il processore è spesso condiviso con altri clienti. Quando serve a loro, il tuo aspetta, e il suono o una diretta possono fermarsi per un attimo anche se il server sembra quasi fermo.

Quando qualcosa sta per farsi sentire, in cima alla pagina compare un avviso, che arriva anche sul [telecomando di Telegram](remote-control.md), se lo usi: processore sopra il 90% per cinque minuti, memoria sopra il 93%, più di dieci secondi di video persi in cinque minuti, tre buchi nel suono in dieci minuti, più del 10% del processore preso dal fornitore, disco quasi pieno, un archivio delle registrazioni che non risponde da cinque minuti. Quando il suono si ferma, dalla versione 1.10.3 l'avviso dice anche perché, se il server lo sa: il disco non ha risposto, o il processore aveva troppo da fare. Ogni avviso arriva una volta sola, e di nuovo solo se il problema torna dopo un quarto d'ora di calma.

OpenRegia guarda ogni dieci secondi e scrive una riga ogni cinque minuti. Le conserva per sette giorni.

### Quando il disco si blocca

Anche il disco di un server a noleggio è spesso condiviso, e a volte non risponde per qualche secondo. Dalla versione 1.10.1 la stazione va avanti da sola: i pezzi della qualità automatica e del video stanno in memoria, ogni brano viene letto prima del suo turno e una registrazione aspetta senza fermare il DJ.

Se il server ha poca memoria, i pezzi che non ci stanno restano sul disco, come prima.

### Prometheus e Grafana

Se li usi già, gli stessi numeri sono in `/api/metrics`. Crea una chiave API in **Il mio account > Chiavi API**, con un utente che può vedere il server, e aggiungi questo a `prometheus.yml`:

```yaml
scrape_configs:
  - job_name: openregia
    scheme: https
    metrics_path: /api/metrics
    authorization: { credentials: "la tua chiave API" }
    static_configs:
      - targets: ["radio.example.com"]
```

Tutti i nomi cominciano con `openregia_`: per esempio `openregia_station_listeners`, `openregia_sound_holes_total`, `openregia_video_frames_late_total` e `openregia_machine_cpu_stolen_seconds_total`.

## Aggiornamenti

**Sistema > Aggiornamenti** dice se c'è una versione nuova e che cosa cambia. Una volta al giorno OpenRegia legge l'elenco pubblico su GitHub, e non gli racconta niente della tua radio. Puoi spegnere questa ricerca dalla stessa pagina.

### Con un comando

Sul server, nella cartella di OpenRegia:

```bash
./openregia.sh update
```

Salva un backup, scarica la versione nuova e la avvia. Controlla [chi l'ha firmata](encryption.md#versioni-firmate), e se la versione nuova non parte tutto torna com'era, dati compresi. [Chi ascolta non se ne accorge](#chi-ascolta-non-se-ne-accorge), e le [dirette video](live-video.md#gli-aggiornamenti-non-interrompono-le-dirette) restano in onda.

Le pagine rimaste aperte durante l'aggiornamento si ricaricano da sole: quelle pubbliche quando nessuno ascolta o scrive, il gestionale quando passi a un'altra pagina o torni sulla sua scheda.

### Chi ascolta non se ne accorge

_Per gli aggiornamenti dopo la 1.11.0._ Mentre OpenRegia viene sostituito, la musica va avanti. Non c'è niente da accendere.

1. Poco prima di andarsene, OpenRegia prepara i prossimi minuti di ogni stazione che qualcuno sta ascoltando: il resto del brano e quelli che seguono nella coda, con gli stessi volumi e le stesse dissolvenze. Ci mette pochi secondi, con la stazione in onda.
2. Li lascia al **carrier**, il piccolo contenitore accanto che tiene già le dirette video. Lui va avanti da quel punto esatto, senza scollegare nessuno.
3. La versione nuova parte, si riprende gli ascoltatori tra un brano e l'altro e continua con la coda. Quello che è passato nel frattempo è nello storico, e il tempo di ascolto di ognuno non si spezza.

Dura da 4 a 12 minuti, molto più di quanto serve a un aggiornamento. Succede anche quando riavvii il programma con `./openregia.sh restart`, e quando una versione nuova non parte e OpenRegia torna a quella di prima.

Buono a sapersi:

- L'aggiornamento **alla** 1.11.0 è l'ultimo che ferma il suono: devono cambiare anche il carrier e nginx.
- Se in quel momento un DJ è in diretta, chi ascolta sente la musica della stazione finché il programma del DJ non si ricollega, da solo, appena c'è la versione nuova. Meglio aggiornare quando nessuno è in diretta.
- Restano collegati gli ascoltatori di tutti gli indirizzi della porta 8000, dell'HTTPS e della pagina pubblica. Quelli della porta Shoutcast e dei ripetitori di altre stazioni si ricollegano, come prima.
- Le servono quei pochi secondi di preavviso. Se il programma si blocca di colpo, chi ascolta si ricollega, come prima.
- Non serve se si riavvia tutta la macchina o manca la corrente: per quello c'è il [server di riserva](standby-server.md).

### Con un pulsante

Per aggiornare dal pannello di controllo, esegui questo una volta sul server:

```bash
./openregia.sh updates on
```

Da quel momento la pagina ha un pulsante che fa le stesse cose e le mostra un passo alla volta. Su Windows il comando è `.\openregia.ps1 updates on`.

Il pulsante ha bisogno di un piccolo contenitore aggiuntivo che può usare Docker, e su un server questo vuol dire poter fare tutto. Per questo è spento finché non lo chiedi, dalla rete nessuno può raggiungerlo, e OpenRegia può chiedergli soltanto due cose: installare una versione che sta su GitHub, e accendere o spegnere il contenitore della [voce](between-the-songs.md#annunci) e delle [chiamate](calls.md). Per toglierlo: `./openregia.sh updates off`.
