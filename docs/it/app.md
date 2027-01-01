# App

La stazione sui telefoni delle persone, con il suo nome e la sua icona. La musica continua a schermo spento e con altre app aperte, si comanda dalle cuffie e dalla schermata di blocco, e c'è anche in macchina. La crei dal pannello di controllo in un minuto, e non costa niente.

## Crearla

1. Prima dai al server il suo [dominio](../../README.it.md#dominio-e-https): l'app apre quell'indirizzo.
2. Apri **App** nel menu della stazione. Scrivi il nome che va sotto l'icona, e carica un'immagine quadrata. Se non la metti, l'icona è il logo della stazione.
3. Guarda l'**Identificativo dell'app**. Distingue la tua app da tutte le altre del mondo, e poi non può cambiare. La scelta migliore è un tuo dominio scritto al contrario, come `com.example.radio`.
4. Premi **Crea l'app**.

L'app apre la pagina pubblica della stazione, con il suo tema. Quello che cambi lì cambia anche nell'app. Una versione nuova serve solo per il nome, l'icona e l'indirizzo della stazione: nasce da sola, e chi ha l'app trova un avviso al suo interno.

## Android

Le persone trovano **Scarica l'app** in fondo alla pagina pubblica. Scaricano il file, lo aprono, e la prima volta consentono al browser di installare app. Pesa meno di un megabyte, e funziona da Android 7 in poi.

L'app suona con il lettore del telefono, non con la pagina. Se la linea cade riprova da sola; se hai un [server di riserva](standby-server.md), va lì. Anche il timer di spegnimento funziona a schermo spento. L'HLS non c'è, perché il lettore di Android non lo riproduce nella forma in cui lo manda OpenRegia: si ascoltano gli altri indirizzi della stazione.

### Google vuole sapere chi fa le app

Dal 2027 un telefono con i servizi di Google installa un'app senza storie solo se chi l'ha fatta ha detto a Google chi è. Vale anche per le app che non vengono da Google Play. La registrazione costa 25 dollari una volta sola, e fino a 50 telefoni basta un account gratuito: è tutto nella [pagina di Google](https://developer.android.com/developer-verification). Google chiede due dati che trovi nella pagina **App**: l'identificativo e l'impronta della chiave. Senza, le persone possono installare l'app lo stesso, per una strada più lunga che Google chiama *advanced flow*.

### Google Play

Per pubblicarla lì serve un account da sviluppatore di Google. Prendi il **File per Google Play** e caricalo. Quando l'app è lì, scrivi il suo indirizzo in **Nei negozi**: la sua pagina avrà il pulsante.

Google Play firma di nuovo quello che dà alle persone. Chi ha installato l'app dalla tua pagina deve toglierla prima di prendere quella di Google, a meno che tu non dia a Google la tua chiave quando crei l'app.

### In macchina

Con Android Auto la stazione è tra le app che suonano musica, con i suoi podcast accanto a quello che è in onda. Android Auto mostra solo le app che vengono da Google Play. Per provare la tua prima di allora, apri le impostazioni di Android Auto sul telefono, tocca più volte la versione, e accendi *Origini sconosciute* nelle impostazioni per sviluppatori.

## iPhone

Apple non lascia dare un'app ad altri senza il suo abbonamento per sviluppatori, che costa 99 dollari all'anno, e vuole che l'app sia costruita con i suoi strumenti. Perciò OpenRegia ti dà il progetto intero, con nome, icona e indirizzo già dentro: **Progetto per iPhone**. Le istruzioni sono all'interno, per chi ha un Mac e per chi non ce l'ha.

CarPlay vuole un permesso in più, che Apple dà app per app. La schermata per la macchina è già nel progetto.

Nel frattempo chi ha un iPhone può aggiungere la pagina pubblica alla schermata Home.

## La chiave

I telefoni accettano una versione nuova di un'app solo se è firmata con la chiave di quella vecchia. La tua è nel database, cifrata, e nei [backup](backups.md): conservali. **Elimina l'app** elimina anche la chiave, e nessuno potrà più aggiornare le app che sono in giro.
