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

Salva un backup, scarica la versione nuova e la avvia. Controlla [chi l'ha firmata](encryption.md#versioni-firmate), e se la versione nuova non parte tutto torna com'era, dati compresi. Le stazioni tacciono per circa un minuto. Le [dirette video](live-video.md#gli-aggiornamenti-non-interrompono-le-dirette) restano in onda, con un cartello che dice che torni subito.

Le pagine rimaste aperte durante l'aggiornamento si ricaricano da sole: quelle pubbliche quando nessuno ascolta o scrive, il gestionale quando passi a un'altra pagina o torni sulla sua scheda.

### Con un pulsante

Per aggiornare dal pannello di controllo, esegui questo una volta sul server:

```bash
./openregia.sh updates on
```

Da quel momento la pagina ha un pulsante che fa le stesse cose e le mostra un passo alla volta. Su Windows il comando è `.\openregia.ps1 updates on`.

Il pulsante ha bisogno di un piccolo contenitore aggiuntivo che può usare Docker, e su un server questo vuol dire poter fare tutto. Per questo è spento finché non lo chiedi, dalla rete nessuno può raggiungerlo, e OpenRegia può chiedergli soltanto due cose: installare una versione che sta su GitHub, e accendere o spegnere il contenitore della [voce](between-the-songs.md#annunci) e delle [chiamate](calls.md). Per toglierlo: `./openregia.sh updates off`.

### Tornare dalla 2.0 alla 1.x

La 2.0 apre un'installazione della 1.x così com'è. Aggiunge quello che manca e non toglie niente, quindi puoi tornare indietro quando vuoi, e quello che hai cambiato nel frattempo resta:

```bash
./openregia.sh update 1.10.3
```

La prima volta che parte, la 2.0 fa anche un backup prima di toccare qualunque cosa. Si chiama `before-2-` seguito dalla data, lo trovi in **Sistema > Backup**, e resta lì finché non lo cancelli tu.

Quel backup serve solo per tornare a una versione prima della 1.8, che non sa leggere i [segreti cifrati](encryption.md). Scaricalo, mettilo nella cartella di OpenRegia sul server, poi:

```bash
./openregia.sh update 1.7.1
./openregia.sh restore before-2-2027-01-31_09-42-00.tar.gz
```
