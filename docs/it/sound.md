# Qualità del suono

Cosa succede a un brano fra il tuo file e chi ascolta, come tenerlo al meglio e dove vederlo mentre succede.

## Dal file all'ascoltatore

1. **Il file viene aperto.** Un MP3 torna a essere suono puro, come fa il lettore del tuo computer. Se ha una frequenza diversa, viene portato a 44,1 kHz.
2. **Il volume viene pareggiato.** Se **Porta tutti i brani allo stesso volume** è attivo, ogni brano viene alzato o abbassato una volta sola, della stessa misura dall'inizio alla fine. Niente viene schiacciato: i passaggi piano e quelli forti mantengono la loro distanza.
3. **I brani vengono uniti**: dissolvenze, jingle, dirette.
4. **Il trattamento che hai scelto**, se c'è. Con **Nessun trattamento** il suono resta com'è. **Leggero**, **Da radio FM** e **Parlato** lo cambiano apposta.
5. **Ogni indirizzo lo comprime una volta**, nel suo formato e bitrate.

Fino al punto 4 non si perde niente. Abbiamo confrontato quello che esce dalla stazione con il file originale: la differenza è 70 dB sotto la musica, cioè l'arrotondamento del suono a 16 bit.

### Perché l'ultimo passaggio non si può saltare

La stazione è un flusso unico e continuo. Per sfumare un brano nel successivo, aggiungere un jingle o far entrare un DJ, il suono va mescolato, e una mescolanza va compressa di nuovo. Un MP3 a 320 kbit/s che esce a 320 kbit/s viene quindi compresso due volte, e la seconda pesa pochissimo: nella nostra prova la distanza dall'originale passa da 22,5 a 21,7 dB, mentre già un solo passaggio a 192 kbit/s la fa scendere molto di più.

Per non perdere proprio niente aggiungi un indirizzo **FLAC** in **Audio > Qualità**. Occupa circa 1 Mbit/s per ogni ascoltatore.

### Se ti sembra comunque diverso

- **È più basso del file.** È il volume pareggiato: i dischi moderni stanno spesso intorno a -8 LUFS e il riferimento abituale di una web radio è -16. Confrontati allo stesso volume sono uguali. Puoi alzare il riferimento fino a -14, o spegnerlo, in **Audio > Suono**.
- **Dipende dal brano.** La stazione non può restituire quello che un file a 128 kbit/s ha già perso. La finestra qui sotto mostra cosa c'è in onda.
- **Chi ascolta ha scelto la qualità automatica**, che scende quando la connessione è lenta.

## Cosa sta uscendo adesso

Gli amministratori trovano un pulsante con un'onda sonora in alto, in ogni pagina della stazione. Apre i **Dati di trasmissione dal vivo**:

- **Il brano in onda**: formato, bitrate, frequenza, volume percepito e picco più alto del file, e di quanto viene cambiato il suo volume.
- **La stazione**: livelli e volume del suono mentre esce, e se qualcosa lo cambia lungo la strada.
- **Ogni indirizzo**: il bitrate davvero misurato, gli ascoltatori, la banda che usano.
- **Ogni video**: dimensioni, bitrate previsto e misurato, il secondo più pesante, i ricollegamenti, le immagini saltate.
- **Il server**: processore, memoria e rete.

Sul computer può restare in una finestra a parte mentre fai altro.

## Le dirette

Un DJ con un programma come BUTT o Mixxx manda un flusso già compresso: anche lì scegli 320 kbit/s. Lo studio nel browser manda Opus a 256 kbit/s.

La diretta video, Telegram e Discord prendono il suono della stazione prima che un indirizzo lo comprima, quindi lo comprimono una volta sola.

## Codificato solo mentre qualcuno ascolta

Dalla versione 1.8.0 una qualità può riposare quando nessuno la ascolta. L'interruttore è in **Audio > Qualità**, sotto **Quando il suono viene codificato**. È spento finché non lo accendi, e vale dal riavvio della stazione.

- MP3, AAC e la qualità automatica (HLS) riposano dopo due minuti senza ascoltatori. Il primo che arriva le risveglia. Opus, Ogg Vorbis e FLAC sono sempre codificati.
- **Nessuno sente la differenza.** OpenRegia tiene sempre da parte gli ultimi secondi della stazione così come li mixa, prima di comprimerli. Chi arriva riceve subito quei secondi codificati, poi il suono in diretta. Il primo pezzo di un MP3 arriva dopo circa 50 ms, quello di un AAC dopo circa 5 ms. La distanza dal momento della diretta resta la stessa.
- Se un codificatore si ferma da solo, riparte dal punto esatto a cui era arrivato: non resta nessun buco.
- La diretta video, le chiamate e le registrazioni non dipendono da questa scelta: prendono il suono prima che venga compresso.

Quanto fa risparmiare dipende da quante qualità hai. Su un processore da PC fisso ogni MP3 usa tra lo 0,4% e lo 0,9% di un core, e ogni AAC tra lo 0,2% e lo 0,4%. Con una stazione sola è poco. Con venti stazioni da quattro qualità ciascuna, quasi tutte senza ascoltatori, è circa mezzo core.

## Quanto ci mette a partire, e quanto è in ritardo

**Dal tocco al primo suono.** Chi si collega riceve subito gli ultimi secondi della stazione, come riserva per i piccoli singhiozzi della linea, e poi il suono in diretta. Quanti lo scegli in **Audio > Dirette e ritardo > Riserva per chi ascolta**: all'inizio 2. Dalla versione 1.10.0 nessuno riceve meno di 40 KB, perché molti browser aspettano di averli prima di suonare, e i dispositivi Apple ricevono almeno cinque secondi, perché li vuole Safari.

Prima della 1.10.0 fino a metà degli avvii di un MP3 su Chrome impiegava più di quattro secondi. Il primo pezzo poteva cominciare a metà di un fotogramma, e allora il browser aspettava 256 KB prima di fidarsi. Ora comincia sempre da un fotogramma intero:

| Dalla richiesta al primo suono, MP3 a 320 kbit/s, 24 avvii | Prima | Dalla 1.10.0 |
|---|---|---|
| Metà degli avvii entro | 4347 ms | 28 ms |
| Il più lento | 4705 ms | 69 ms |
| Metà degli avvii entro, su una linea 4G simulata | non misurato | 250 ms |

**Circa tre secondi di ritardo.** La qualità automatica (HLS) di solito si sente da 12 a 16 secondi dopo, perché viaggia in pezzi di diversi secondi. Dalla versione 1.10.0, con **Audio > Dirette e ritardo > Circa tre secondi di ritardo**, viaggia in pezzi di tre quarti di secondo, e quiz, voti e commenti arrivano in tempo.

- La pagina pubblica la usa da sola quando chi ascolta sceglie la qualità automatica. I programmi che non conoscono i pezzi corti, come VLC, suonano lo stesso indirizzo come prima, con il ritardo di sempre.
- Ogni ascoltatore fa due piccole richieste ogni 0,74 secondi, quindi chiede qualcosa in più al server, e di più alle reti deboli. Chi ha una linea cattiva resta un po' più indietro da solo.
- A iPhone e iPad serve HTTPS con HTTP/2, che OpenRegia accende con [il tuo dominio](../../README.it.md#dominio-e-https). Senza, restano al ritardo di sempre. Questa parte segue le regole di Apple, ma non è ancora stata provata su un iPhone vero.
- L'MP3 e gli altri indirizzi diretti sono in ritardo della loro riserva, di solito da 2 a 5 secondi, e non hanno bisogno di niente di tutto questo.

All'inizio è spento, e compare solo quando la qualità automatica è accesa.

## AAC, per HLS e diretta video

HLS e le piattaforme video vogliono l'AAC. Dalla versione 1.7.1 OpenRegia lo crea con il codificatore scritto dal Fraunhofer per Android, in un piccolo programma tutto suo. A parità di bitrate il rumore che lascia sta più in basso rispetto alla musica: di 2 dB a 320 kbit/s, di 5 dB a 128 kbit/s. Usa anche circa un settimo del processore che chiede il codificatore solito di FFmpeg.
