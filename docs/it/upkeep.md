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

## Aggiornamenti

**Sistema > Aggiornamenti** dice se c'è una versione nuova e che cosa cambia. Una volta al giorno OpenRegia legge l'elenco pubblico su GitHub, e non gli racconta niente della tua radio. Puoi spegnere questa ricerca dalla stessa pagina.

### Con un comando

Sul server, nella cartella di OpenRegia:

```bash
./openregia.sh update
```

Salva un backup, scarica la versione nuova e la avvia. Controlla [chi l'ha firmata](encryption.md#versioni-firmate), e se la versione nuova non parte tutto torna com'era, dati compresi. Le stazioni tacciono per circa un minuto.

Le pagine rimaste aperte durante l'aggiornamento si ricaricano da sole: quelle pubbliche quando nessuno ascolta o scrive, il gestionale quando passi a un'altra pagina o torni sulla sua scheda.

### Con un pulsante

Per aggiornare dal pannello di controllo, esegui questo una volta sul server:

```bash
./openregia.sh updates on
```

Da quel momento la pagina ha un pulsante che fa le stesse cose e le mostra un passo alla volta. Su Windows il comando è `.\openregia.ps1 updates on`.

Il pulsante ha bisogno di un piccolo contenitore aggiuntivo che può usare Docker, e su un server questo vuol dire poter fare tutto. Per questo è spento finché non lo chiedi, dalla rete nessuno può raggiungerlo, e OpenRegia può chiedergli soltanto due cose: installare una versione che sta su GitHub, e accendere o spegnere il contenitore della [voce](between-the-songs.md#annunci) e delle [chiamate](calls.md). Per toglierlo: `./openregia.sh updates off`.
