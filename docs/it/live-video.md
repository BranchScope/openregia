# Diretta video

La tua stazione può essere anche una diretta video, su YouTube, Twitch, Instagram, Facebook, Telegram, Kick, TikTok e qualsiasi servizio che accetti RTMP. OpenRegia disegna il video da solo: il brano in onda con la copertina, l'artista, l'avanzamento, cosa arriva dopo e le barre che si muovono con la musica. Non c'è niente da installare e nessun computer da lasciare acceso. Se però ne hai uno con una scheda grafica, [il lavoro pesante può farlo lui](#creato-dal-tuo-computer) al posto del server.

Trovi tutto in **Integrazioni > Diretta video**.

## Andare in diretta su una piattaforma

1. Premi **Aggiungi una piattaforma** e sceglila.
2. Segui i passi nella finestra: dicono dove quella piattaforma tiene la chiave della diretta.
3. Incolla la chiave, scegli la qualità e premi **Vai in diretta**.

Da quel momento la diretta parte e si ferma insieme alla stazione. Se la piattaforma chiude il collegamento, OpenRegia dice perché e riprova da solo. Se il collegamento si rompe aspetta prima 12 secondi: la piattaforma deve accorgersi che la vecchia diretta non c'è più, altrimenti chi guarda vedrebbe un'immagine vuota. La chiave resta nascosta: dal gestionale nessuno può rileggerla.

| Piattaforma | Formato | Buono a sapersi |
|---|---|---|
| YouTube | Orizzontale | La prima volta YouTube può impiegare fino a 24 ore per attivare le dirette |
| Twitch | Orizzontale | La chiave resta la stessa |
| Facebook | Orizzontale | Attiva la chiave persistente, altrimenti cambia a ogni diretta |
| Telegram | Orizzontale | Funziona nei canali e nei gruppi, dal menu della diretta |
| Kick | Orizzontale | Copia sia l'indirizzo sia la chiave |
| Instagram | Verticale | Da un computer, con un account professionale. La chiave cambia a ogni diretta |
| TikTok | Verticale | Solo alcuni account ricevono una chiave, e cambia a ogni diretta |

Ogni piattaforma può avere il suo formato e la sua qualità, e puoi cambiarli quando vuoi. L'audio viene preso [prima che un indirizzo lo comprima](sound.md).

### Il massimo che accetta ogni piattaforma

Puoi scegliere qualsiasi qualità, da 360p fino alla migliore che la piattaforma accetta. OpenRegia manda tutto quello che prende per quella misura:

| Immagine | 2160p | 1440p | 1080p | 720p | 480p | 360p |
|---|---|---|---|---|---|---|
| YouTube | 42 Mbit/s | 21 Mbit/s | 14 Mbit/s | 8 Mbit/s | 4 Mbit/s | 4 Mbit/s |
| Twitch | non accetta | non accetta | 6 Mbit/s | 4,5 Mbit/s | 2,5 Mbit/s | 1,2 Mbit/s |
| Instagram | non accetta | non accetta | 6 Mbit/s | 6 Mbit/s | 3 Mbit/s | 2,25 Mbit/s |
| Facebook | non accetta | non accetta | 6 Mbit/s | 4 Mbit/s | 2 Mbit/s | 1 Mbit/s |
| Telegram | non accetta | non accetta | non accetta | 3,7 Mbit/s | 2 Mbit/s | 1 Mbit/s |
| Kick | non accetta | non accetta | 8 Mbit/s | 6 Mbit/s | 3 Mbit/s | 1,5 Mbit/s |
| TikTok | non accetta | non accetta | 4 Mbit/s | 4 Mbit/s | 2 Mbit/s | 1 Mbit/s |
| Un altro indirizzo | 25 Mbit/s | 12 Mbit/s | 6 Mbit/s | 4 Mbit/s | 2 Mbit/s | 1 Mbit/s |

L'audio parte in stereo fino a 320 kbit/s, oppure 256 su Instagram e Facebook, che si fermano lì, e su Kick e TikTok. I fotogrammi sono 30 al secondo, oppure [50 o 60](#50-o-60-fotogrammi-al-secondo) se vuoi.

- **YouTube, Instagram e Facebook** pubblicano questi numeri. YouTube riceve di meno quando l'immagine si muove poco.
- **Twitch, Instagram, Facebook e Kick** ricevono sempre lo stesso peso, secondo dopo secondo, perché è così che lavorano meglio.
- **TikTok** non pubblica limiti, quindi OpenRegia resta sul sicuro.
- **Telegram** mostra ogni diretta a 1280x720, qualunque cosa riceva, e deforma quelle verticali. Le sue app leggono solo i primi 512 KB di ogni secondo, e quello che non ci sta va perso, audio compreso: la musica sembra rallentare. Per questo OpenRegia resta sempre sotto quella misura.

Quasi tutte le piattaforme comprimono di nuovo la diretta per chi guarda. Quello che mandi è il meglio da cui possono partire, non quello che arriva su un telefono.

### 50 o 60 fotogrammi al secondo

Dalla versione 1.9.0, nella finestra di ogni diretta c'è **Fotogrammi al secondo**: 30, 50, 60 o **Automatico**. Con più fotogrammi le barre, i testi che scorrono e i video dei brani si muovono più fluidi. Una copertina ferma resta uguale.

| Immagine a 50 o 60 | 2160p | 1440p | 1080p | 720p | 480p | 360p |
|---|---|---|---|---|---|---|
| YouTube | 50 Mbit/s | 34 Mbit/s | 17 Mbit/s | 8 Mbit/s | solo 30 | solo 30 |
| Twitch | non accettata | non accettata | 6 Mbit/s | 6 Mbit/s | solo 30 | solo 30 |
| Instagram | non accettata | non accettata | solo 30 | 6 Mbit/s | solo 30 | solo 30 |
| Facebook | non accettata | non accettata | 9 Mbit/s | 6 Mbit/s | 3 Mbit/s | 1,5 Mbit/s |
| Kick | non accettata | non accettata | 8 Mbit/s | 8 Mbit/s | solo 30 | solo 30 |
| Un altro indirizzo | 35 Mbit/s | 18 Mbit/s | 9 Mbit/s | 6 Mbit/s | 3 Mbit/s | 1,5 Mbit/s |

- **Telegram e TikTok** non dicono di accettarne più di 30, quindi lì la scelta non c'è.
- **50** serve a chi lavora con telecamere e video fatti in Europa, che spesso ne hanno 25 o 50. Per tutto il resto scegli 60.
- **Automatico** decide quando il video parte: 60 se negli ultimi minuti il processore è stato occupato per meno di metà, altrimenti 30. Se non riesce a stare al passo torna a 30 da solo.
- **Con un solo video per più piattaforme**, i fotogrammi sono quelli che tutte accettano.
- Le [chiamate](calls.md) su Telegram, il video che il tuo server fa per la pagina pubblica e il video di tutta la diretta hanno la stessa scelta. Quando il video lo disegna il dispositivo di chi guarda, segue già il suo schermo: 60 su quasi tutti i telefoni, 120 su alcuni.

### Un video per più piattaforme

Dalla versione 1.8.0. Di solito ogni piattaforma riceve un video fatto per i suoi limiti, e il server ne codifica uno per ciascuna. Con **Manda lo stesso video a tutte le piattaforme**, in **Integrazioni > Diretta video**, ne codifica uno solo e lo manda a tutte: YouTube, Twitch, Facebook e Kick insieme pesano sul processore come una diretta sola.

- **La qualità** è la più alta che tutte accettano, e mai più alta della più bassa che hai scelto. Con YouTube, Twitch, Facebook e Kick a 1080p è 1080p a 6 Mbit/s. YouTube da solo ne prenderebbe 14: se ci tieni, lascialo a parte.
- **Chi partecipa** lo decidi tu: ogni diretta ha un interruttore nella sua finestra. Telegram resta a parte finché non lo accendi, perché accetta al massimo 720p a 3,7 Mbit/s e le altre scenderebbero a tanto.
- **Orizzontali e verticali** non si mescolano: sono due immagini diverse.
- Contano anche le dirette spente. Così accenderne o spegnerne una non interrompe mai le altre.
- **Le dirette in HEVC o AV1** condividono il video solo con quelle che hanno la stessa [compressione](#hevc-e-av1-metà-del-peso). Se il loro computer se ne va, il server crea un video in più per loro.

La banda resta la stessa: ogni piattaforma riceve comunque la sua copia.

### HEVC e AV1: metà del peso

_Dalla versione 1.11.0._ HEVC e AV1 sono modi più recenti di comprimere un video. Pesano la metà di quello solito, H.264, e si vedono quasi uguali. Servono quando il limite è la linea del tuo server, o del tuo computer. Può crearli solo [un tuo computer](#creato-dal-tuo-computer) con una scheda grafica recente: per il server sarebbe troppo lavoro.

1. Aggiungi il tuo computer in **Integrazioni > Diretta video > Crea i video sul tuo computer**, e lascia aperto il suo programma. Sotto il nome la pagina dice cos'altro può creare.
2. Apri la diretta, o aggiungine una, e scegli HEVC o AV1 in **Compressione**. **Automatico** è H.264, come prima. Quando nessun computer collegato può creare uno dei due, l'elenco lo dice e non puoi sceglierlo.

| YouTube | 2160p | 1440p | 1080p | 720p | 480p | 360p |
|---|---|---|---|---|---|---|
| H.264, 30 fotogrammi | 42 Mbit/s | 21 Mbit/s | 14 Mbit/s | 8 Mbit/s | 4 Mbit/s | 4 Mbit/s |
| HEVC o AV1, 30 fotogrammi | 21 Mbit/s | 10,5 Mbit/s | 7 Mbit/s | 4 Mbit/s | 2 Mbit/s | 2 Mbit/s |
| H.264, 50 o 60 fotogrammi | 50 Mbit/s | 34 Mbit/s | 17 Mbit/s | 8 Mbit/s | solo 30 | solo 30 |
| HEVC o AV1, 50 o 60 fotogrammi | 25 Mbit/s | 17 Mbit/s | 8,5 Mbit/s | 4 Mbit/s | solo 30 | solo 30 |

Restano tutti dentro quello che [chiede YouTube](https://support.google.com/youtube/answer/2853702) per questi due.

**Dove puoi usarli.** Su YouTube, e su un indirizzo tuo. Facebook e Kick scrivono che accettano solo H.264. Twitch accetta HEVC solo con il suo Enhanced Broadcasting, che è un altro modo di trasmettere, e Instagram, TikTok e Telegram non ne parlano: lì la scelta non c'è. Su un indirizzo tuo sceglili solo se quel servizio dice di accettarli via RTMP. Se chiude la connessione due volte, OpenRegia va avanti in H.264. Se accetta la connessione ma non mostra niente, OpenRegia non può accorgersene: torna ad **Automatico**.

**Quando il computer se ne va.** Il server crea solo H.264, e nessuna piattaforma dice di poter cambiare compressione a metà. Quindi OpenRegia chiude la connessione e ne apre una nuova in H.264, con lo stesso peso. Nella nostra prova le nuove immagini sono arrivate 2,6 secondi dopo che il computer si era spento, e la piattaforma è rimasta senza connessione per 1,7. Chi guarda vede una breve pausa. YouTube chiude una diretta solo dopo circa un minuto senza video, quindi la tua va avanti.

**Quando torna.** La diretta resta in H.264, creata dal computer, perché tornare indietro costa un'altra breve pausa. Ci torna quando il computer è collegato da 10 minuti di fila. Se il computer se ne va di nuovo, l'attesa cresce di 10 minuti ogni volta, fino a un'ora. Per riaverla subito, spegni e riaccendi la diretta. Intanto la pagina dice **Per ora H.264**, e perché.

**Gli aggiornamenti** non interrompono nemmeno queste dirette: il video [va avanti](#gli-aggiornamenti-non-interrompono-le-dirette), nella stessa compressione e sulla stessa connessione. Se entro un minuto dal riavvio il computer non è tornato, la diretta va avanti in H.264 come sopra.

**Quanto ci guadagni.** Con la copertina e le barre non vedi differenze: a 1080p tutti e tre sono perfetti già a 3 Mbit/s. Con un'immagine che si muove di continuo, HEVC e AV1 a 7 Mbit/s sono venuti come H.264 a circa 8,5: meglio di H.264 con lo stesso peso, non come H.264 a 14. Lo abbiamo misurato con una scheda NVIDIA recente.

**Cosa non abbiamo provato.** Li abbiamo provati con quella scheda NVIDIA e senza scheda, verso una piattaforma finta. Non li abbiamo provati sul vero YouTube, né con schede Intel, AMD e Apple: il programma le prova da solo quando parte, e offre solo quello che funziona. Il video che [conservi di tutta la diretta](#il-video-di-tutta-la-diretta), la pagina pubblica e le chiamate restano in H.264, che ogni browser riproduce.

### Gli aggiornamenti non interrompono le dirette

Dalla versione 1.8.0 le connessioni con le piattaforme le tiene un piccolo programma a parte, il **carrier**, installato accanto a OpenRegia. Non c'è niente da accendere.

- _Dalla versione 1.15.0._ **Chi guarda non si accorge di un aggiornamento.** Prima di andarsene OpenRegia prepara fino a 45 secondi di video, con i brani che vengono dopo, e il carrier li manda al loro momento. La versione nuova va avanti da dove finiscono. Titolo, copertina, barre e musica non si fermano mai, sulla stessa connessione e con lo stesso orologio. Nelle nostre prove nessuna immagine è arrivata due volte, e l'audio non ha avuto silenzi.
- **Se la versione nuova ci mette di più**, gli ultimi uno o due secondi di video si ripetono mentre la musica va avanti. Dopo 20 secondi così, un cartello con i colori della tua stazione dice **Torniamo subito**, oppure le parole che hai scelto in **Impostazioni > Aspetto**.
- **Se OpenRegia si ferma senza preavviso** non c'è niente di pronto: le ultime immagini si ripetono, per circa 8 secondi nelle nostre prove, con la musica d'attesa della stazione.
- **Con una telecamera accesa o un DJ in diretta** quello che viene dopo non si può preparare: durante un aggiornamento anche lì si ripetono le ultime immagini. Meglio aggiornare quando nessuno è in diretta.
- **Il video che il server crea per la pagina pubblica** va avanti allo stesso modo: chi guarda non deve farlo ripartire.
- L'aggiornamento **alla** 1.15.0 è l'ultimo che disturba le dirette: la versione che hai adesso non sa preparare niente, e cambia anche il carrier.
- Il cartello resta al massimo dieci minuti. Se OpenRegia non è ancora tornato, la diretta si chiude come si deve.
- Un aggiornamento non tocca il carrier. Viene sostituito solo quando cambia lui: le novità di quella versione lo dicono, e quella volta le dirette ripartono.
- Le chiavi di trasmissione arrivano al carrier quando una diretta comincia, e restano nella sua memoria. Non scrive niente sul disco, e dalla rete nessuno può raggiungerlo.
- `./openregia.sh stop`, spegnere il computer, spegnere una diretta e cambiarne la qualità chiudono comunque la diretta, o la fanno ripartire.

## Brani con il video

Carica un file MP4, MKV, MOV o WebM insieme alla musica. La radio ne suona l'audio come per qualsiasi brano e la diretta mostra le immagini, a tempo con la musica, con il titolo in una striscia in basso. Anche i video possono stare su un [archivio esterno](storage.md).

## Testi a scorrimento

Attiva **Testi a scorrimento** e le parole seguono la musica, riga per riga, accanto alla copertina. OpenRegia trova il punto esatto del brano confrontando il suono, quindi restano a tempo anche dopo una dissolvenza o un inizio tagliato.

![La diretta video: i testi scorrono accanto alla copertina, e la riga cantata è più scura](../img/it/live-video.webp)

Le parole arrivano da due posti:

- **Dal brano stesso.** Incolla un testo con i tempi (formato LRC, righe come `[01:23.45]Le parole`) in **Testo**, fra i dettagli del brano. Vengono letti anche i testi già presenti nel file.
- **Da [LRCLIB](https://lrclib.net)**, un archivio libero scritto dai suoi utenti, se attivi **Cerca online quelli che mancano**. Riceve solo artista e titolo. OpenRegia prende solo i testi scritti per una registrazione della stessa durata e li conserva, così ogni brano si cerca una volta sola.

Un brano senza tempi mostra il video di sempre, e lo stesso fanno le dirette dei DJ e i brani con un video.

I testi sono protetti dal diritto d'autore. LRCLIB non chiede soldi, ma non rilascia nemmeno una licenza per mostrarli in pubblico: per questo tutte e due le opzioni sono spente all'inizio. Le grandi app comprano la licenza da aziende come Musixmatch, con contratti riservati alle imprese. Se hai un accordo del genere, incolla qui i testi che ti forniscono.

## L'aspetto

**Cambia aspetto: sposta i pezzi** apre l'editor. Trascina copertina, titolo, barre, testo e tutto il resto dove li vuoi, e tira il pallino bianco per ingrandire o rimpicciolire un pezzo. L'interruttore accanto a ogni pezzo lo toglie dal video o ce lo rimette, e la matita apre le sue impostazioni. Puoi anche aggiungere il logo, uno slogan o un testo tuo, e scriverli direttamente lì.

I video sono quattro: orizzontale e verticale, con e senza il testo della canzone. Con **Modifica tutti i video insieme**, acceso all'inizio, quello che aggiungi, togli o allinei cambia in tutti, e ognuno tiene le sue posizioni. Spegnilo per cambiare solo quello che vedi. Se mostrano cose diverse, **Rendili tutti come questo** li mette d'accordo.

**Torna alle posizioni di sempre** annulla tutto. Le dirette accese, le chiamate Telegram e chi sta guardando dalla tua pagina prendono l'aspetto nuovo appena salvi.

## Commenti delle dirette

Durante una diretta lo **Studio** mostra i commenti di tutte le piattaforme in un solo elenco. Premi **Mostra nel video** su quelli che ti piacciono: restano nell'immagine per dodici secondi, dappertutto insieme.

| Piattaforma | Che cosa serve |
|---|---|
| Twitch | Il nome del canale, nella diretta |
| YouTube | Il canale, o il link della diretta, e la chiave API usata per [contare chi guarda](#chi-sta-guardando) |
| Kick | L'app usata per contare chi guarda. Nelle sue impostazioni accendi i webhook e scrivi `https://il-tuo-dominio/api/kick` |
| Telegram | L'account collegato, come per [contare](#chi-sta-guardando) |
| Facebook, Instagram, TikTok, altri | Si tengono i commenti per sé |

Se da una piattaforma non arrivano commenti, lo Studio dice quale e che cosa manca.

**YouTube mostra solo le dirette pubbliche di un canale.** Se la tua è "Non in elenco", scrivi il suo link al posto del nome del canale: modifica la diretta e incollalo in **Canale**. Una diretta privata non si può leggere, né per i commenti né per gli spettatori.

I commenti restano in memoria finché la diretta è accesa, e non vengono salvati. La chiave gratuita di YouTube permette un numero limitato di domande al giorno, quindi OpenRegia gliele fa solo mentre qualcuno ha lo Studio aperto.

## Telecamere

Durante un programma il video può mostrare chi conduce e gli ospiti. Nello **Studio** scegli dove metterli, grandi, al posto della copertina, in un angolo o dove li trascini, e lo vedi prima di andare in diretta. Come funziona è scritto in [Programmi, avvisi e ospiti](shows.md#telecamere).

## Il video di tutta la diretta

Dalla versione 1.7.0, **Integrazioni > Diretta video > Tieni il video di ogni diretta** conserva quello che la gente ha visto: telecamere, copertine, commenti, dal primo all'ultimo minuto. Quando la diretta finisce lo trovi in **DJ e registrazioni**, nel menu della registrazione (⋮), da guardare o scaricare.

- Se la diretta sta già andando su una piattaforma, lo stesso video viene scritto anche in un file, alla sua qualità, senza altro lavoro per il server. Altrimenti il server ne fa uno alla qualità che scegli, come per [qualunque diretta](#cosa-serve-al-server).
- La pagina dice quanto occupa un'ora sul disco. Sotto i 3 GB liberi OpenRegia smette di tenere i video, così resta posto per la musica.
- Se cancelli la registrazione si cancella anche il video. All'inizio è spento, e può guardarlo solo chi gestisce la stazione.

## Sulla tua pagina

**Fai guardare la stazione** aggiunge un pulsante Guarda alla pagina pubblica. Scegli tu chi crea il video:

- **Il dispositivo di chi guarda**, la scelta normale. Il server manda solo la copertina, i testi e il movimento delle barre, meno di un kilobyte al secondo, e il telefono o il computer disegna il resto. Mentre la pagina è nascosta, niente. L'immagine è nitida quanto lo schermo, è a tempo con la radio perché il suono è la radio stessa, e mille persone che guardano costano al server poco più di mille ascoltatori. Non serve un CDN. Mentre una [telecamera](shows.md#telecamere) è accesa, viaggia anche quella.
- **Il tuo server**, se vuoi che si veda anche il video dei brani che ne hanno uno. Ogni persona che guarda usa banda: 100 persone a 720p sono circa 330 Mbit/s. Questo video è qualche secondo indietro rispetto alla radio. Su YouTube o Twitch dal tuo server parte una copia sola, quante che siano le persone.

## Chi sta guardando

**Statistiche > Piattaforme** mostra quante persone ti seguono su ogni piattaforma, durante la diretta e nel tempo, accanto agli ascoltatori della tua pagina. OpenRegia lo chiede a ogni piattaforma una volta al minuto. Solo alcune rispondono:

| Piattaforma | Che cosa serve |
|---|---|
| Telegram | Un account che fa parte del canale, collegato in [Chiamate](calls.md) |
| Kick, Twitch | Una tua app gratuita su quella piattaforma: la finestra della diretta dice dove crearla |
| YouTube | Una chiave API gratuita |
| Facebook, Instagram, TikTok, altre | Non c'è modo: non lo dicono agli altri programmi |

Le chiavi si mettono nella diretta stessa, in **Conta chi guarda**. Senza, la diretta funziona lo stesso. I numeri dicono quante persone ci sono, non chi sono: per questo non contano tra le persone diverse.

## L'indirizzo nel video

L'indirizzo della stazione sta nell'angolo in alto, così chi guarda sa dove trovarti. Per toglierlo spegni **Mostra l'indirizzo della stazione in alto**.

## Creato dal tuo computer

_Dalla versione 1.10.0._ Disegnare e codificare il video è il lavoro più pesante per il tuo server. Può farlo un tuo computer con una scheda grafica, e al server resta l'audio. È in **Integrazioni > Diretta video > Crea i video sul tuo computer**.

1. Premi **Aggiungi un computer** e dagli un nome. Se sai quanto può inviare la sua linea, scrivilo: quello che non ci sta lo fa il server.
2. La finestra ti chiede che computer è e ti dà il suo programma, per Windows, Mac o Linux. Aprilo lì. Appena si collega la pagina te lo dice, e con quale scheda codifica.
3. Tutto qui. Le dirette accese passano a quel computer da sole, senza interrompersi.

**Se il computer si spegne o perde la linea, continua il server** in un secondo o due: chi guarda non vede salti, e le piattaforme non si accorgono di niente. Quando il computer torna, riprende lui il video. Solo le dirette in [HEVC o AV1](#hevc-e-av1-metà-del-peso) hanno una breve pausa.

| Due dirette, 1080p a 60 e 720p a 30, e la pagina | Create dal server | Create dal computer |
|---|---|---|
| Processore del server | 64% di un core | 24% di un core |
| Memoria del server | 766 MB | 342 MB |
| Processore del computer | niente | 32% di un core |
| Il suo codificatore video | niente | 30% |
| Dal server al computer | niente | 0,3 Mbit/s |

Il computer aveva una NVIDIA RTX 5070 Ti. Da lì al server partono i video finiti, quindi alla sua linea serve in upload quello che ricevono le piattaforme: la pagina dice quanto, per quello che è acceso. Poi il server manda ognuno alla sua piattaforma, come sempre.

**Cosa usa.** Le schede NVIDIA, Intel e AMD, e il codificatore dei Mac. Se non c'è niente di tutto questo usa il processore. Le immagini sono le stesse che farebbe il server: stesso aspetto, commenti, testi, telecamere, e i video dei brani, che legge dal server mentre vanno in onda.

**Su Windows** la prima volta si ferma con una finestra blu, perché Windows non conosce ancora questo programma: premi "Ulteriori informazioni", poi "Esegui comunque". Scarica anche [FFmpeg](https://ffmpeg.org), che codifica i video, dal suo progetto su GitHub, circa 200 MB, e controlla che sia il file giusto. **Su Mac e Linux** FFmpeg lo installi tu: la finestra ti dà il comando.

**Buono a sapersi**

- Lascia aperta la sua finestra. La prima volta ti chiede se partire da solo quando accendi il computer.
- Quando il server si aggiorna, il programma si aggiorna da solo prendendo la versione nuova dal server.
- Nel programma c'è una chiave: chi ha quel file può prendere il posto del tuo computer. Se finisce nelle mani sbagliate, **Dagli una nuova chiave** chiude quella vecchia. La chiave non apre il gestionale, e il programma non riceve mai le chiavi delle piattaforme.
- Puoi aggiungere fino a cinque computer. Ne lavora uno alla volta, e un altro prende il suo posto quando se ne va.
- Con un computer collegato, i fotogrammi al secondo in **Automatico** sono 60.
- Crea tutti i video in diretta della stazione: quelli per le piattaforme, per la pagina pubblica, per le chiamate Telegram, e quello che [conservi di tutta la diretta](#il-video-di-tutta-la-diretta).

Finora è stato provato con una scheda NVIDIA, con il programma per Linux. Quello per Windows è stato aperto con Wine, che fa le veci di Windows su Linux: scarica FFmpeg, fa il video, parte con il computer e si aggiorna da solo. Su un Windows vero non è ancora stato provato. Quello per Mac nasce dallo stesso codice ed è stato compilato, ma non aperto. Se li provi, [raccontaci com'è andata](https://github.com/BranchScope/openregia/issues).

## Creato dalla scheda grafica del server

_Dalla versione 1.17.0._ Se il server ha una scheda grafica sua, può essere lei a codificare le dirette video al posto del processore. È spenta finché non la accendi.

1. Affida la scheda a OpenRegia: nella cartella dove l'hai installato esegui `./openregia.sh card on` (su Windows `.\openregia.ps1 card on`). Cerca una scheda NVIDIA, oppure una Intel o AMD, prova se Docker riesce a passarla, e scrive quello che serve in un file a parte, `docker-compose.card.yml`. Se non si può fare dice perché, e non cambia niente.
2. Accendi **Integrazioni > Diretta video > La scheda grafica del server > Fai i video con la scheda**. OpenRegia prova la scheda con un secondo di video: se non funziona l'interruttore resta spento, e leggi il motivo.

Da quel momento la scheda crea tutte le dirette video di tutte le stazioni. **Se si ferma nel mezzo di una diretta, continua il processore** nel giro di un secondo o due, e le piattaforme non si accorgono di nulla: la pagina dice quando è successo e perché. OpenRegia riprova la scheda ogni dieci minuti. Un [computer tuo](#creato-dal-tuo-computer), se c'è, viene prima della scheda.

**Quando conviene.** Più grande è l'immagine, più lavoro la scheda toglie al processore. Con la copertina e le barre, fino a 1080p il processore lavora più o meno uguale con o senza, perché disegnare l'immagine e passarla costa quanto codificarla. A 2160p lavora circa un terzo in meno. La scheda fa anche usare meno memoria al server.

**Buono a sapersi**

- Una scheda NVIDIA ha bisogno del suo driver e di [NVIDIA Container Toolkit](https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/install-guide.html) sul server. A quelle Intel e AMD non serve altro, su un server con processore Intel o AMD.
- Su Windows funzionano solo le schede NVIDIA, perché Docker Desktop non ne passa altre.
- La scheda codifica soltanto: l'immagine la disegna sempre il processore, ed è la stessa.
- Una scheda più recente crea anche [HEVC e AV1](#hevc-e-av1-metà-del-peso), e la pagina lo dice.
- Prima di togliere la scheda dal server esegui `./openregia.sh card off`. Se te ne dimentichi, `./openregia.sh start` si accorge che la scheda non c'è più e va avanti senza.

È stata provata con una NVIDIA RTX 5070 Ti. Per Intel e AMD c'è tutto, ma nessuno l'ha ancora provata su una scheda vera: se lo fai, [raccontaci com'è andata](https://github.com/BranchScope/openregia/issues).

## Cosa serve al server

Con un processore recente, una diretta a 720p usa circa l'8% di un core, 1080p il 13%, 1440p il 20% e 2160p il 39%, con la copertina e le barre. A [60 fotogrammi al secondo](#50-o-60-fotogrammi-al-secondo) sono il 15%, il 25%, il 40% e il 78%, e a 50 un po' meno. Prima della versione 1.7.1 era circa la metà in più. Una telecamera o il video di un brano chiedono di più finché ci sono: un film che riempie l'immagine in 2160p a 60 tiene occupati quasi quattro core. Ogni piattaforma riceve un video fatto per i suoi limiti, quindi contale una per una, a meno che non [ne condividano uno](#un-video-per-più-piattaforme). Le chiamate e il video che il server crea per la pagina pubblica sono lo stesso video quando hanno la stessa qualità e gli stessi fotogrammi.

| Qualità | Pagina pubblica e chiamate |
|---|---|
| 2160p | 9,3 Mbit/s |
| 1440p | 6,3 Mbit/s |
| 1080p | 4,3 Mbit/s |
| 720p | 3,3 Mbit/s |
| 480p | 1,6 Mbit/s |
| 360p | 0,9 Mbit/s |

A 50 o 60 fotogrammi questi numeri crescono di un quarto.

Se il processore non ce la fa, la pagina te lo dice. Su un server virtuale controlla che si veda il processore vero: con uno generico, spesso chiamato "QEMU Virtual CPU", lo stesso video costa circa sei volte tanto. Se il fornitore lo permette, imposta il tipo di processore su `host`.

## Diritti sulla musica

Di solito le licenze di una web radio non coprono queste piattaforme. Riconoscono la musica da sole e possono silenziare, bloccare o chiudere una diretta con brani di cui non hai i diritti, e segnalazioni ripetute possono costarti l'account. Controlla i tuoi accordi, oppure usa musica di cui hai i diritti.
