# Qualità del suono

Cosa succede a un brano fra il tuo file e chi ascolta, come tenerlo al meglio e dove vederlo mentre succede.

## Dal file all'ascoltatore

1. **Il file viene aperto.** Un MP3 torna a essere suono puro, come fa il lettore del tuo computer. Se ha una frequenza diversa, viene portato a 44,1 kHz, o a 48 [se scegli così](#441-o-48-khz).
2. **Il volume viene pareggiato.** Se **Porta tutti i brani allo stesso volume** è attivo, ogni brano viene alzato o abbassato una volta sola, della stessa misura dall'inizio alla fine. Niente viene schiacciato: i passaggi piano e quelli forti mantengono la loro distanza.
3. **I brani vengono uniti**: dissolvenze, jingle, dirette.
4. **Il trattamento che hai scelto**, se c'è. Con **Nessun trattamento** il suono resta com'è. **Leggero**, **Da radio FM**, **Parlato** e **Regolato a orecchio** lo cambiano apposta. Un indirizzo può avere un [suono suo](#un-suono-diverso-per-ogni-indirizzo).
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
- **Ogni video**: dimensioni, bitrate previsto e misurato, il secondo più pesante, i ricollegamenti, le immagini saltate. Dalla versione 1.20.1, per le chiamate di Telegram, anche il suono che entra davvero in ognuna.
- **Il server**: processore, memoria e rete.

Sul computer può restare in una finestra a parte mentre fai altro.

## Le dirette

Un DJ con un programma come BUTT o Mixxx manda un flusso già compresso: anche lì scegli 320 kbit/s. Lo studio nel browser manda Opus a 256 kbit/s.

La diretta video, Telegram e Discord prendono il suono della stazione prima che un indirizzo lo comprima. La diretta video e Telegram lo comprimono una volta sola (una chiamata con un [suono più leggero](calls.md#il-suono-di-una-chiamata-telegram) una volta in più), Discord un'altra volta, alla qualità di ogni canale.

## Il suono della stazione, regolato a orecchio

In **Audio > A orecchio** regoli il suono della tua stazione mentre lo ascolti. Quello che provi non lo sente nessun altro: va in onda quando salvi.

1. Premi **Ascolta**. I tuoi brani suonano nel browser, lontano dalla diretta. **Un altro brano** passa al successivo.
2. Scegli **Da dove partire**: **Voce chiara**, **Caldo**, **Come in FM** o **Morbido**. **Da zero** non cambia ancora niente.
3. Passa da **Prima** a **Dopo** quante volte vuoi. Prima è come suona oggi la stazione, nello stesso momento dello stesso brano.
4. Se vuoi fare di più, apri **Equalizzatore**, **Compressore** e **Volume** e muovi i cursori. Quello che muovi si sente dopo circa un terzo di secondo.
5. Salva. La prima volta la stazione deve riavviarsi, e chi ascolta sente qualche secondo di silenzio. Dopo, quando muovi ancora questo suono e salvi, cambia subito in onda e nessuno viene interrotto.

Un suono più forte sembra sempre migliore, anche quando non lo è. Per questo **Confrontali allo stesso volume** è acceso: il più forte dei due viene abbassato mentre confronti, e la pagina ti dice quanti dB ci sono tra l'uno e l'altro.

Quello che senti è fatto dallo stesso programma, con gli stessi passaggi, del suono in onda. Nella nostra prova i due erano diversi al massimo di 0,2 dB su toni bassi, medi e alti.

Da sapere:

- Il suono che provi arriva al tuo browser senza compressione: circa 3 Mbit/s. Con una connessione lenta la pagina te lo dice e si ferma.
- Su un server possono provare un suono tre persone insieme, mezz'ora ciascuna. Lavora a bassa priorità, e finisce quando lasci la pagina.
- Prende il posto della scelta fatta in **Audio > Suono**: una stazione ha l'una o l'altra.

## Come suona da loro

_Dalla versione 1.20.0._

La radio la fai con delle buone cuffie. Quasi tutti la sentono da un telefono sul tavolo, in auto, o dal soffitto di un negozio. In fondo ad **Audio > A orecchio**, **Come suona da loro** te la fa sentire come la sentono loro.

1. Scegli **Quello che è in onda** o **Un brano** della tua libreria, e premi **Ascolta**.
2. Premi uno degli otto modi: **Così com'è**, **L'altoparlante di un telefono**, **Un portatile**, **Una radio da cucina**, **Un'auto in autostrada**, **Auricolari economici**, **Il soffitto di un negozio**, **In mono**. Il suono cambia subito, senza ricominciare.
3. Dopo 8 secondi, **Che cosa si perde** te lo dice a parole. Più ascolti, più ne sa.

Che cosa ti dice:

- **In mono**: di quanti dB scendono la voce e i bassi quando i due lati diventano uno. Succede con un cavo che ha i fili invertiti, o con un effetto che allarga la voce. Telefoni, radio da cucina e negozi sono in mono, quindi quelle persone la perdono davvero.
- **Su un telefono**: quanto di quello che senti sono bassi, che un telefono non ha. Un jingle fatto solo di bassi lì non esiste.
- **In auto**: per quanto tempo la strada copre il suono, perché le parti piano sono troppo sotto quelle forti.
- **Negli auricolari economici**: se il suono è già tagliente tra 2 e 5 kHz, dove loro ne aggiungono ancora.

Da sapere:

- Lo senti solo tu, e in onda non cambia niente. Lavora nel tuo browser: il server non fa altro che mandarti il suono, e non si scarica niente.
- Ascolta con le cuffie o con delle buone casse. Dall'altoparlante di un telefono, tutto suona come un telefono.
- Sono apparecchi tipici, disegnati con dei filtri, e non un modello in vendita. Mostrano che cosa sparisce, e non come suona di preciso ognuno.
- Un brano si sente com'è nella libreria, senza il suono della stazione. Per giudicare le due cose insieme, scegli **Quello che è in onda**.
- I numeri sono misurati su quello che hai ascoltato, e solo su quello: un programma parlato e una canzone danno risposte diverse.

## 44,1 o 48 kHz

La frequenza di campionamento dice quante volte al secondo il suono viene misurato. I CD e quasi tutti gli MP3 usano 44,1 kHz, i video e quasi tutte le registrazioni fatte con un computer o un telefono usano 48. OpenRegia lavora a 44,1. In **Audio > Suono**, in **Frequenza di campionamento**, puoi portare a 48 tutta la catena: mescolanza, dirette, ogni indirizzo, HLS, Opus, video, telefonate e registrazioni. Vale dal prossimo avvio della stazione.

Cosa cambia, misurato con un tono che sale da 20 Hz fino in cima, sull'indirizzo FLAC e su Opus a 192 kbit/s:

| | A 44,1 kHz | A 48 kHz |
|---|---|---|
| File a 44,1, in FLAC | uguale fino a 21 kHz | 0,5 dB in meno a 20 kHz, 2 dB a 21 |
| File a 48, in FLAC | 1,2 dB in meno a 20 kHz, 4 dB a 21 | uguale fino a 23 kHz |
| File a 48, in Opus | 22 dB in meno a 20 kHz | 0,8 dB in meno a 20 kHz |
| Rumore e toni falsi, per la musica fino a 20 kHz | 88 dB sotto o meglio | 90 dB sotto o meglio |

Quindi:

- Scegli 48 se la tua musica è a 48 o 96 kHz, o se la maggior parte ascolta in Opus o guarda il video: c'è una conversione in meno.
- Lascia 44,1 se la tua musica viene da CD e MP3. A 48 ognuno di quei brani viene convertito una volta, e nessuno ci guadagna.
- Pochi adulti sentono qualcosa sopra i 17 kHz. Non aspettarti una differenza come quella fra due bitrate.

Quanto costa: niente che siamo riusciti a misurare nell'uso del processore, con MP3, AAC, Opus e HLS sempre codificati, con e senza trattamento. Un indirizzo FLAC occupa fino al 9% di traffico in più; gli altri tengono il bitrate che hai scelto.

Quando la cambi la stazione riparte: chi ascolta sente qualche secondo di silenzio, e in qualche programma fuori dalla tua pagina bisogna premere di nuovo play. Una radio da tavolo che conosce solo i 44,1 kHz potrebbe non suonare gli indirizzi MP3 e AAC a 48: prova la tua prima di lasciarla così.

## Un suono diverso per ogni indirizzo

Un indirizzo non deve per forza suonare come la stazione: compatto per chi è in auto, morbido per la notte, senza ritocchi in FLAC. In **Audio > A orecchio** scegli l'indirizzo in **Quale suono**, poi una di queste tre:

- **Come la stazione**: quello che fa finché non lo cambi.
- **Senza ritocchi**: niente cambia la musica. I brani vengono comunque portati allo stesso volume, se l'hai attivato.
- **Un suono suo**: quello che regoli in quella pagina, come faresti per tutta la stazione.

Ci arrivi anche da **Audio > Qualità**, nel menu di un indirizzo, con **Cambia come suona**. Anche la qualità automatica (HLS) può avere il suo. Passare da una all'altra delle tre vale dal riavvio della stazione. Per muovere i cursori di un suono già in onda non serve.

Quanto costa e cosa non fa:

- Nella nostra prova ogni suono in più occupa circa il 5% di un core di un processore da PC fisso. Un server più piccolo ne usa di più. **Senza ritocchi** non costa quasi niente.
- Con **Solo mentre qualcuno ascolta** acceso, il suono di un indirizzo MP3, AAC o HLS viene fatto solo mentre qualcuno lo ascolta. Il primo che arriva sente per circa tre secondi il suono della stazione, poi quello dell'indirizzo, senza salti nella musica.
- Gli indirizzi Opus, Ogg Vorbis e FLAC sono sempre codificati, quindi il loro suono viene fatto sempre.
- Quando aggiorni OpenRegia, ogni indirizzo va avanti con il suo suono. Prima di fermarsi, il programma prepara qualche minuto di ogni suono che qualcuno sta ascoltando, e quindi l'aggiornamento dura un po' di più. Se il server è troppo lento per farli tutti o ha poca memoria libera, alcuni indirizzi passano poco a poco al suono della stazione, e riprendono il loro quando l'aggiornamento è finito.
- La diretta video, le chiamate, le registrazioni e gli indirizzi che ritrasmettono un altro flusso non hanno un suono loro.
- Il tuo codice Liquidsoap messo appena prima dell'uscita lavora sul suono della stazione, non su quello degli indirizzi.

## Codificato solo mentre qualcuno ascolta

Dalla versione 1.8.0 una qualità può riposare quando nessuno la ascolta. L'interruttore è in **Audio > Qualità**, sotto **Quando il suono viene codificato**. È spento finché non lo accendi, e vale dal riavvio della stazione.

- MP3, AAC e la qualità automatica (HLS) riposano dopo due minuti senza ascoltatori. Il primo che arriva le risveglia. Opus, Ogg Vorbis e FLAC sono sempre codificati.
- **Nessuno sente la differenza.** OpenRegia tiene sempre da parte gli ultimi secondi della stazione così come li mixa, prima di comprimerli. Chi arriva riceve subito quei secondi codificati, poi il suono in diretta. Il primo pezzo di un MP3 arriva dopo circa 50 ms, quello di un AAC dopo circa 5 ms. La distanza dal momento della diretta resta la stessa.
- Se un codificatore si ferma da solo, riparte dal punto esatto a cui era arrivato: non resta nessun buco.
- La diretta video, le chiamate e le registrazioni non dipendono da questa scelta: prendono il suono prima che venga compresso.

Quanto fa risparmiare dipende da quante qualità hai. Su un processore da PC fisso ogni MP3 usa tra lo 0,4% e lo 0,9% di un core, e ogni AAC tra lo 0,2% e lo 0,4%. Con una stazione sola è poco. Con venti stazioni da quattro qualità ciascuna, quasi tutte senza ascoltatori, è circa mezzo core.

## Una stazione che dorme

Dalla versione 1.14.0 un'intera stazione può spegnersi mentre nessuno ascolta, e ripartire con il primo che arriva. Serve a chi ha un server con tante stazioni e pochi ascoltatori. L'interruttore è **Dorme tutta la stazione**, in **Audio > Qualità e indirizzi**, sotto **Quando non ascolta nessuno**. È spento finché non lo accendi. Scegli tu dopo quanti minuti senza ascoltatori si addormenta: all'inizio 10.

- **La programmazione va avanti.** Mentre la stazione dorme OpenRegia tiene il tempo di ogni brano: il titolo, la pagina, la coda e la cronologia sono quelli di una stazione accesa. Chi arriva sente il brano che sarebbe in onda, nel punto a cui sarebbe arrivato.
- **Chi arriva aspetta, e non riceve errori.** La svegliano un lettore, la pagina, la qualità automatica, una chiamata su Telegram o Discord, un relay esterno. MP3, AAC e la qualità automatica partono in meno di un secondo, perché i primi secondi li suona OpenRegia da sola mentre la stazione si prepara. Opus, Ogg Vorbis e FLAC aspettano la stazione, qualche secondo.
- **Cosa la tiene sveglia.** Non si addormenta mai durante una diretta, un video in diretta, una chiamata o un programma di un'altra radio, finché un server esterno riceve il suo suono, finché un server di riserva la copia, finché registra tutto quello che va in onda, e nei giorni in cui uno sponsor deve ancora avere dei passaggi. Lo stesso riquadro ti dice cosa la tiene sveglia adesso.

Misurato su un processore da PC fisso, con dieci stazioni da un MP3 e la qualità automatica: sveglie senza nessuno in ascolto occupano circa 750 MB di memoria e il 13% di un core, addormentate circa l'1% di un core e quasi niente memoria. Il primo ascoltatore di ognuna l'ha sentita dopo 0,1-0,7 secondi.

**Da sapere.**

- I primi secondi dopo il risveglio non hanno l'elaborazione del suono della stazione: il volume è giusto, il colore arriva con il resto.
- Nessuno può tornare indietro a prima del risveglio, perché non è stato registrato niente.
- I brani passati mentre dormiva restano nella cronologia con zero ascoltatori, e contano nei rapporti su cosa è stato trasmesso.
- Un programma che controlla l'indirizzo ascoltandolo conta come un ascoltatore, e tiene sveglia la stazione.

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

### Ascoltare in galleria

Dalla versione 1.17.0 la pagina può tenere da parte un minuto della stazione. Accendi **Audio > Dirette e ritardo > Sui telefoni, tieni da parte un minuto**, che compare quando la qualità automatica è accesa. All'inizio è spento, e vale subito, senza riavviare la stazione.

Chi apre la pagina pubblica da un telefono o da un tablet sente allora la stazione un minuto dopo la diretta, e la pagina quel minuto ce l'ha già. In galleria la musica continua, e la pagina dice per quanto. All'uscita prende quello che mancava, e il minuto è di nuovo intero. Titoli e copertine seguono quello che si sente. Sul computer non cambia niente, ma chiunque può scegliere **Automatica, con un minuto da parte per le gallerie** tra le qualità, o un'altra qualità sul telefono: la pagina se lo ricorda.

Abbiamo interrotto la linea perdendo tutti i pacchetti, e misurato per quanto la pagina è rimasta in silenzio:

| La linea manca per | MP3 | Qualità automatica | Con un minuto da parte |
|---|---|---|---|
| 30 s, Chromium | 30 s, e 14 s di musica persi | 24 s, e 20 s persi | non serve: vedi 50 s |
| 50 s, Chromium e WebKit | – | – | 0 s, niente perso |
| 85 s, Chromium | – | – | 33 s, niente perso |
| 85 s, WebKit | – | – | 26 s, niente perso |

- **Dopo una galleria più lunga di un minuto** la musica si ferma, e poi riprende dalla nota in cui era. Chi è più indietro di un minuto ascolta il 2% più veloce finché non torna a posto, come facevano le vecchie radio con i giradischi: mezzo minuto si recupera in circa 25 minuti.
- **Che cosa arriva tardi.** Quiz, voti per il prossimo brano, risultati delle partite e telefonate sono in diretta, quindi per questi ascoltatori arrivano con un minuto di ritardo.
- **Appena la stazione parte**, o appena accendi questa scelta, il minuto non c'è ancora: si riempie in un minuto.
- **iPhone e iPad** suonano l'HLS con il lettore di Apple. Parte un minuto indietro, e decide da solo quanto tenere. Non l'abbiamo provato su uno vero.
- Gli altri programmi e le app suonano come prima. Quelli che conoscono l'HLS possono avere anche loro il minuto, con `?aside=1` alla fine dell'indirizzo della qualità automatica.
- Il server tiene in memoria circa 20 MB in più per ogni stazione, e il traffico è lo stesso.

## AAC, per HLS e diretta video

HLS e le piattaforme video vogliono l'AAC. Dalla versione 1.7.1 OpenRegia lo crea con il codificatore scritto dal Fraunhofer per Android, in un piccolo programma tutto suo. A parità di bitrate il rumore che lascia sta più in basso rispetto alla musica: di 2 dB a 320 kbit/s, di 5 dB a 128 kbit/s. Usa anche circa un settimo del processore che chiede il codificatore solito di FFmpeg.
