# Playlist che si riempiono da sole, e mix

Due cose che una playlist sa fare dalla versione 1.7.0. Sono tutte e due nella sua finestra: **Playlist**, poi **Nuova playlist** o **Modifica**.

## Si riempie da sola

Scegli **Si riempie da sola** e scrivi le regole, per esempio «genere contiene jazz», «anno almeno 1990», «ultima volta in onda almeno 7 giorni fa». I brani che le rispettano entrano, ed escono quando non le rispettano più. Mentre scrivi, la finestra dice quanti sono.

- Una regola può guardare titolo, artista, album, genere, casa discografica, cartella e nome del file, anno, durata, velocità del ritmo, quanti giorni fa il brano è stato aggiunto o trasmesso, passaggi negli ultimi 30 giorni, mi piace meno non mi piace, [cuori](statistics.md#cuori), e se ha un video.
- Decidi se un brano deve rispettare **Tutte le regole** o **Almeno una**.
- **Quanti brani al massimo** tiene solo i primi, nell'ordine che scegli: i più nuovi, i più vecchi, i più amati, i più o i meno trasmessi.
- I brani che aggiungi a mano restano, qualunque cosa dicano le regole.

L'elenco si aggiorna pochi secondi dopo che aggiungi o cambi la musica, e ogni dieci minuti per le regole che guardano passaggi e voti. Un brano nuovo va in onda appena le rispetta.

## Mixare come un DJ

Con **Mixa i brani come un DJ** acceso, OpenRegia trova la velocità e la tonalità di ogni brano di quella playlist. Poi sceglie il successivo tra quelli che stanno bene con quello in onda, e lo fa partire a tempo. La coda dice perché: velocità in BPM, e tonalità.

- Funziona con la musica dal ritmo costante, come house, techno, disco e molto pop. Dove il ritmo cambia, o le velocità sono troppo lontane, i brani si incrociano come sempre.
- **Nessun brano viene accelerato o rallentato**: il suono resta quello dei tuoi file. Per questo i due brani suonano insieme per qualche secondo, e non per un minuto.
- I limiti sulle ripetizioni di brani e artisti restano gli stessi. Più musica c'è nella playlist, migliore è la scelta.
- Con pochi artisti, il tempo prima che uno di loro ritorni si accorcia. Lo stesso artista non passa mai due volte di fila, finché nella playlist c'è qualcun altro che non è appena passato _(dalla versione 1.12.1)_.
- Ogni brano si misura una volta sola, uno alla volta e con la priorità più bassa: qualche secondo l'uno.
- Se le dissolvenze sono spente, nella pagina **Audio**, il mix non c'è.

## Brani con più artisti

_Dalla versione 1.9.1 contano anche gli ospiti scritti nel titolo._ OpenRegia tiene gli artisti di un brano uno per uno. Ognuno conta nelle classifiche delle **Statistiche**, si trova con la ricerca e viene visto dal limite sugli artisti ripetuti.

Li legge dal file. Se il file li elenca già uno per uno, vale quell'elenco. Altrimenti OpenRegia guarda come sono scritti:

- nell'artista: `Mina, Celentano`, `Mina; Celentano`, `Mina feat. Celentano`;
- nel titolo: `Acqua (feat. Mina, Celentano & Battisti)`, `Acqua ft. Mina`, `Acqua (con Mina)`.

Una virgola separa due artisti, tranne nei nomi molto conosciuti come *Tyler, The Creator* ed *Earth, Wind & Fire*. Una "&" nell'artista no, perché spesso fa parte del nome di un gruppo. Quello che si legge in onda non cambia.

Se uno è sbagliato, apri il brano in **Musica** e correggi i suoi **Artisti**: quello che scrivi lì resta.

## La stessa registrazione due volte

_Dalla versione 1.11.0._ Un archivio cresciuto negli anni contiene la stessa canzone più volte, con nomi diversi. **Stazione > Musica > Sistema > Doppioni** li riconosce ascoltandoli.

1. Premi **Cerca i doppioni**. OpenRegia ascolta ogni brano una volta sola, uno alla volta e con la priorità più bassa: circa mezzo secondo per brano, quindi un archivio di 50.000 richiede più o meno otto ore. Puoi chiudere la pagina, e un riavvio non fa perdere il lavoro.
2. In **Stessa registrazione** trovi i gruppi. Una copia è già scelta, e la pagina dice perché le altre sono peggiori: qualità più bassa, secondi di musica mancanti, oppure un file nato da uno peggiore. Ascoltale, e se vuoi scegline un'altra.
3. Premi **Tieni quella scelta, elimina l'altra**. La copia che resta prende il posto delle altre in playlist, coda, richieste, voti, classifiche e cronologia, e riceve i dati e i punti di attacco che non aveva. **Gli altri file vengono eliminati.**

**Stesso titolo e artista** mostra invece i brani con lo stesso nome, senza ascoltarli: possono anche essere due versioni di una canzone.

Non viene eliminato niente finché non premi quel pulsante. Se due brani non sono uguali premi **Non sono uguali**: non vengono più proposti.

Con **Ascolta anche i brani nuovi** quello che arriva dopo viene confrontato entro dieci minuti. All'inizio è spento.

**Buono a sapersi**

- Volume, formato, un inizio tagliato o qualche secondo di silenzio non contano. Una versione dal vivo, un remix, una cover o una versione radiofonica non sono la stessa registrazione: al massimo compaiono in **Simili, non uguali**, solo da ascoltare.
- È stato provato su musica creata per le prove, con 1.028 coppie di copie e 655.774 coppie di canzoni diverse, senza errori. Il tuo archivio è un'altra cosa: una cover suonata nota per nota come l'originale può sembrare uguale, quindi ascolta prima di eliminare.
- I brani più lunghi di tre ore o più corti di circa cinque secondi restano fuori.
- Le stazioni che usano lo stesso spazio di archiviazione ne condividono i file: quello che tieni o elimini qui cambia per tutte.

## File che hanno qualcosa che non va

_Dalla versione 1.12.0._ Un file può sembrare a posto e suonare male: salvato a 320 kbit/s da uno più piccolo, tagliato a metà, distorto, con un canale muto. **Stazione > Musica > Sistema > Radiografia dei file** li trova e dice che cosa fare di ognuno.

1. Premi **Controlla i file**. OpenRegia ascolta ogni file una volta sola, uno alla volta e con la priorità più bassa: meno di un secondo per un brano di quattro minuti, sul computer dove è stato provato. Si ferma quando il server ha cose più urgenti da fare. Puoi chiudere la pagina, e un riavvio non fa perdere il lavoro.
2. Leggi l'elenco, dal peggiore. Ogni brano dice che cosa non va, perché conta, e se conviene sostituirlo, ascoltarlo o lasciarlo. **Ascolta a** parte qualche secondo prima del punto.
3. Scegli:
   - **Sostituiscilo con una copia migliore**: scegli il file dal tuo dispositivo. Viene controllato anche quello, e ti si chiede conferma se la durata è diversa o se ha qualcosa che non va. Poi prende il posto del vecchio in playlist, richieste e statistiche, e tiene i dettagli che avevi scritto. Il vecchio file va nel [cestino](undo.md#quello-che-cancelli-aspetta-in-un-cestino).
   - **Mandalo in onda solo da … a …**, per un silenzio lungo nel mezzo, e **Fallo sfumare**, per un brano che finisce di colpo. Spostano i punti di attacco: il file non cambia.
   - **Lascialo così**: sparisce dall'elenco, e lo ritrovi in **Lasciati così**.

| Che cosa trova | Che cosa vuol dire |
|---|---|
| Illeggibile | Nel file non c'è nessun suono |
| Tagliato | Il file dice di durare più di quanto dura: una copia o un download si è interrotto |
| Rovinato | Alcuni pezzi non si leggono, e possono sentirsi come clic o buchi |
| Canale muto | Si sente solo la parte sinistra o solo la destra, per tutto il brano o da un certo punto |
| Distorto | Registrato troppo forte, con i picchi tagliati |
| Qualità minore di quella scritta | È salvato a 320 kbit/s o in FLAC, ma il suono viene da un file di circa 128, 160 o 192 |
| Canali in opposizione | Le due parti si annullano dove c'è una cassa sola |
| Silenzio lungo | Dieci secondi o più senza suono, nel mezzo |
| Finisce di colpo | La musica si ferma a tutto volume: forse manca il finale |

In **Stazione > Musica** il filtro **Con qualcosa che non va nel file** mostra gli stessi brani, e ognuno ha la sua **Radiografia del file** nei dettagli, dove puoi anche controllarne uno solo. Con **Controlla anche i file nuovi** quello che arriva dopo viene controllato entro dieci minuti. All'inizio è spento.

**Buono a sapersi**

- È stato provato su musica creata per le prove, non su dischi veri: 17 pezzi, da un pianoforte leggero al rock forte, salvati in 42 modi con i programmi più comuni. Nessuno di quei 714 file buoni è stato chiamato falso. Il tuo archivio è un'altra cosa: ascolta prima di sostituire.
- Preferisce lasciarsi scappare un falso che accusare un file buono. Dei file salvati di nuovo partendo da un MP3 o un AAC da 128 a 192 kbit/s ne trova poco più della metà. Gli sfuggono quasi tutti quelli che vengono da Opus o WMA, quelli salvati di nuovo a qualità variabile e la musica leggera con pochi suoni acuti.
- Una registrazione presa da una radio FM, da una cassetta digitale a 32 kHz o da un vecchio campionatore si ferma allo stesso punto di un file piccolo, quindi sembra falsa anche quando è l'originale. Lasciala così.
- La musica distorta apposta, e i suoni fatti al computer con onde quadre, possono risultare distorti.
- Non può vedere tutto: una buona copia di una brutta registrazione resta una brutta registrazione.

## Dettagli che mancano

_Dalla versione 1.12.0._ **Stazione > Musica > Sistema > Dettagli mancanti** cerca l'anno, il genere, la copertina, l'album, l'etichetta, il compositore e il codice ISRC che i tuoi brani non hanno. Li chiede a [MusicBrainz](https://musicbrainz.org), un'enciclopedia libera della musica scritta da chi la usa, e al suo [Cover Art Archive](https://coverartarchive.org).

1. Premi **Cerca quello che manca**. L'enciclopedia risponde a una domanda al secondo, quindi per un brano ci vuole qualche secondo, e per 1.000 brani circa due ore. Puoi chiudere la pagina. Per pochi brani, selezionali in **Stazione > Musica** e premi **Cerca i dettagli mancanti**, oppure premilo nei dettagli di uno.
2. Quello che si trova aspetta in **Da decidere**. **Senza dubbi** vuol dire che i nomi e la durata coincidono. **Da controllare** vuol dire che qualcosa non torna: può essere una versione dal vivo, o un'altra canzone.
3. Togli la spunta a quello che non vuoi, poi **Accetta** oppure **No, grazie**. **Accetta i … senza dubbi** prende in un colpo tutti quelli sicuri, e **Annulla** rimette tutto com'era.

Non cambia niente finché non accetti, e si riempiono solo le caselle vuote: quello che hai scritto tu resta. Se la stazione scrive i dettagli nei file, li ricevono anche i file.

**Riconosci i brani dal suono.** Senza, un brano si cerca dal codice ISRC, oppure da titolo e artista: con un nome sbagliato non si trova. [AcoustID](https://acoustid.org) riconosce il suono stesso. Vuole una chiave, gratuita solo per uso non commerciale: registra un'applicazione sul suo sito, e incolla la chiave in **Dettagli mancanti > Riconosci i brani dal suono**. Così un brano senza artista riceve anche il nome.

**Buono a sapersi**

- MusicBrainz riceve il titolo, l'artista e il codice ISRC. AcoustID riceve un'impronta dei primi due minuti e la durata. Tutti e due vedono l'indirizzo internet del tuo server e il nome del programma, come qualunque sito, e nient'altro della radio.
- L'anno è quello in cui quella registrazione è uscita la prima volta. Quando l'enciclopedia la conosce solo da una raccolta di vecchie canzoni, anno, album e copertina non vengono proposti.
- L'enciclopedia è spesso troppo occupata per rispondere. OpenRegia aspetta e richiede. Dopo cinque errori di fila la ricerca si ferma, la pagina lo dice, e riparte da sola entro dieci minuti.
- I generi sono in inglese. Se il tuo archivio usa già uno di quelli trovati viene proposto quello, scritto a modo tuo.
- L'enciclopedia è scritta da persone: può sbagliare, e sa poco degli artisti piccoli o locali. Una registrazione può avere più codici ISRC: viene proposto il primo, quindi controllalo prima di un [borderò](reports.md) in cui conta.
- Le copertine sono protette dal diritto d'autore, come la musica. L'archivio non dà una licenza per usarle.
- Con **Cerca anche i dettagli dei brani nuovi** si cercano anche i brani che arrivano dopo. All'inizio è spento.

## A puntate

_Dalla versione 1.18.0._ Un audiolibro, una commedia o un lungo concerto va in onda un pezzo alla volta, sempre alla stessa ora. **Programmazione > A puntate**.

1. Metti la registrazione intera in **Stazione > Musica**, in un solo file.
2. Premi **Scegli una registrazione**, poi **Dividi**. Viene tagliata nelle pause più lunghe, o tra due capitoli se il file li ha. Per dieci ore di audio ci vuole qualche minuto, e puoi lasciare la pagina.
3. Guarda **Le puntate**: il triangolo fa sentire come comincia ognuna. Con la matita le dai un titolo e sposti il taglio a un'altra pausa. Il menu divide una puntata in due, o la unisce alla successiva. Per averle più lunghe o più corte, premi **Dividi di nuovo** nel menu in alto.
4. Premi **Attiva**, e scegli l'ora, i giorni e il primo giorno.

**Riprende da dove era rimasta.** Se una puntata viene interrotta, da una diretta o perché qualcuno la salta, la volta dopo riprende dalla pausa prima di quel punto. Se a quell'ora la radio era spenta, la volta dopo va in onda la stessa puntata. Per tornare indietro o andare avanti, apri il menu di una puntata e premi **Riprendi da questa puntata**.

**Una voce prima di ogni puntata.** Dice il titolo, il numero della puntata e cosa è successo prima. Quello che succede in una puntata lo scrivi con la sua matita, e viene letto prima della successiva. **Proponilo da quello che si dice** ascolta la puntata e prende le frasi che contano di più: leggile prima di usarle. Serve il [riconoscimento del parlato](shows.md#cercare-in-quello-che-è-stato-detto).

**Buono a sapersi**

- Alla sua ora la puntata taglia il brano in onda. Nel palinsesto e nella pagina pubblica c'è come ogni altra playlist, con il suo titolo.
- La puntata dopo viene preparata appena ne finisce una. Se non si può, la pagina dice perché, chi cura le playlist riceve un messaggio su Telegram, e OpenRegia ci riprova ogni dieci minuti. Fino ad allora al suo posto non va in onda niente.
- La puntata in onda è un file nella cartella **Installments** della tua musica, sostituito ogni volta. La registrazione intera non cambia mai.
- Audiolibri, commedie e concerti hanno diritti propri, che la licenza normale di una radio spesso non copre. Chiedi prima di trasmetterli.

## Portarle da un altro programma

_Dalla versione 1.14.0._ Se arrivi da un altro programma per la radio, le playlist non vanno rifatte. **Programmazione > Playlist**, pulsante **Da un altro programma**.

1. Prima carica la musica, nelle stesse cartelle che aveva. Questi file dicono solo dove stava: OpenRegia ritrova ogni brano dal nome e dalla cartella, o da artista e titolo.
2. Scegli i file del programma, tutti insieme.
3. Guarda che cosa è stato trovato: quanti brani sono nella tua libreria e quali mancano, ogni playlist con i suoi orari, che cosa non può arrivare.
4. Lascia la spunta su quello che vuoi e premi **Porta qui**. È un'unica modifica, e **Annulla** toglie tutto.

Le playlist arrivano spente, così non va in onda niente prima che tu abbia guardato. Se preferisci, spunta **Accendi subito quelle che lì erano accese**.

| Da | I file | Che cosa arriva |
|---|---|---|
| Mixxx | `mixxxdb.sqlite`. In Windows è in `%LOCALAPPDATA%\Mixxx`, in Linux in `~/.mixxx`. Chiudi Mixxx prima di copiarlo | Playlist e casse. Dove un brano comincia e finisce, e dove entra quello dopo: dai punti di intro e outro, o dal primo e dall'ultimo suono trovati da Mixxx. Mixxx non ha orari |
| RadioBOSS | Il file `.sdl` del pianificatore e le playlist `.m3u8` che manda in onda | Playlist, e gli eventi che mandano in onda una playlist o un file: a un'ora, o in certi minuti di ogni ora, nei loro giorni. In questi file i punti di attacco non ci sono |
| SAM Broadcaster | Le tabelle `songlist`, `category` e `categorylist`, in SQL da MySQL o Firebird, in CSV o in XML | Categorie, jingle, dove comincia il canto e dove entra il brano dopo |
| Un altro | Playlist `.m3u`, `.m3u8` o `.pls` | Playlist |

Per AzuraCast c'è una strada che porta anche la musica: vedi [Portare qui le tue stazioni](azuracast.md#portare-qui-le-tue-stazioni).

Da sapere:

- RadioBOSS e SAM non pubblicano come sono fatti i loro file. Seguiamo quello che ha scoperto chi li legge, e l'abbiamo provato su file fatti da noi, non su quelli di una stazione vera. Se qualcosa non torna, premi **Annulla** e faccelo sapere.
- Gli eventi di RadioBOSS che sono comandi, come cambiare il volume, e quelli che tornano una volta l'anno restano fuori. Un evento in certi minuti dell'ora manda in onda un brano per volta, non tutta la lista.
- Gli orari e gli script PAL di SAM restano fuori, e così gli altri suoi punti. Il database di Firebird vero e proprio (`.fdb`) non si può leggere: prima esportalo in SQL.
- I punti di attacco non si mettono su un brano che dura due secondi in più o in meno di quello di là: sarebbe un'altra versione. E nemmeno dove ne hai già messi tu, a meno che tu non lo chieda.
- Al massimo 500 file e 1 GB per volta. Il server li legge, li dimentica subito e non esegue niente di quello che c'è dentro.
