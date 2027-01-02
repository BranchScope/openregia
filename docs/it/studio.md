# Lo studio: jingle, la tua voce e i messaggi

Tutto quello che serve a una diretta oltre alla musica. Si trova nello **Studio**, e arriva con la versione 1.7.0.

## Pulsantiera dei jingle

Una pulsantiera colorata che suona sopra la musica: jingle, applausi, sigle, effetti. **Carica i jingle della stazione** la riempie con quelli che hai già, e **Aggiungi** prende qualunque brano dalla tua musica.

![La pulsantiera dei jingle: otto pulsanti colorati, ognuno con il suo nome, il suo tasto e la sua durata](../img/it/pads.webp)

- Premi un pulsante con il mouse, con un dito o con il tasto che ci vedi scritto. **Esc** li ferma tutti.
- **Modifica** li apre ai cambiamenti: premine uno per dargli nome, colore e volume, e per scegliere che cosa succede quando lo premi. Suona dall'inizio, si ripete finché non lo premi di nuovo, oppure suona solo mentre lo tieni premuto. Le frecce cambiano l'ordine.
- **Abbassa la musica mentre suona** tiene bassa la musica per tutta la durata del suono.
- **Con un controller MIDI**: collegalo, premi il pulsante MIDI, poi nella finestra di un pulsante premi **Assegna un tasto MIDI** e tocca un tasto del controller. Funziona in Chrome, Edge e Firefox. Safari non ha il MIDI.

Prima di andare in diretta li senti solo tu, in cuffia. In diretta vanno in onda. I DJ con la pagina dello studio trovano gli stessi pulsanti, pronti da suonare: li cambia solo chi gestisce la stazione.

## Come suona la tua voce

In **Microfono**, **Come suona la tua voce** ha cinque scelte: così com'è, naturale, calda, brillante e radio grande. Tolgono i rimbombi, pareggiano le parole forti e quelle piano e avvicinano la voce. **Togli il rumore di fondo** elimina ventole, traffico e ronzii.

**Senti come suono** registra cinque secondi e te li fa riascoltare, così confronti le scelte prima che ti senta qualcun altro. Il lavoro lo fa il tuo browser: al server non costa niente. Il browser ricorda la tua scelta.

Se il microfono o il mixer hanno già i loro effetti, lascia **Così com'è**.

## Parlare fino all'attacco

Dalla versione 1.12.0 OpenRegia sa dove comincia il canto in un brano, così puoi parlare sopra il suo inizio e fermarti in tempo. In **Studio** ogni piatto mostra in grande i secondi che mancano prima che qualcuno canti. Negli ultimi cinque diventano rossi.

Da dove viene quel punto, in quest'ordine:

1. **Da te.** Apri un brano in **Musica** con **Modifica**: in **Inizio, fine e volume**, **Dove comincia il canto** ha una maniglia sulla forma d'onda. Spostala, scrivi i secondi, oppure fai suonare il brano e premi **Il canto comincia qui** al momento giusto. Quello che salvi non viene più cambiato.
2. **Dal testo**, quando ha i tempi.
3. **Dal suono.** **Musica > Sistema > Dove comincia il canto** apre la pagina che ascolta la tua musica. Premi **Ascolta l'archivio** una volta, e senti uno dopo l'altro i punti che ha trovato: **È giusto** ne conferma uno, **Correggi** apre il brano. **Ascolta anche i brani nuovi** fa lo stesso con quelli che aggiungi dopo.

Quante volte ci prende il suono: l'abbiamo misurato su 600 canzoni fatte da un programma, 516 delle quali con una voce sintetica. In 82 su 100 di queste il punto era entro un secondo da quello vero. In 11 arrivava troppo presto, in 7 troppo tardi. Dei brani in cui non canta nessuno ne ha riconosciuti 75 su 100. A confonderlo di più sono i violini e gli altri strumenti che scivolano da una nota all'altra come una voce. Nella misura non c'erano dischi veri, quindi ascolta ogni punto prima di fidarti. La pagina ti dice anche quante volte il suono è d'accordo con i tuoi testi e con i punti messi a mano.

Ascolta un brano alla volta, con la priorità più bassa, e aspetta quando il processore è occupato. Lo stesso punto può usarlo lo [speaker automatico](between-the-songs.md#speaker-automatico).

## Il mixer completo e le tue cuffie

Dalla versione 1.15.0 la console ha bassi, medi, acuti e un filtro per ogni canale, e ti fa sentire un brano prima di chi ti ascolta. Tutto è dov'era: in **Dirette > Studio**, sotto i deck, c'è una nuova riga di pulsanti chiusi. Premi **Mixer completo** per aprire il primo. Il browser ricorda che cosa hai lasciato aperto.

Ogni canale (i due deck, il microfono, i jingle e gli ospiti tutti insieme) ha la sua striscia:

- **Guadagno**, da −12 a +12 dB, e un indicatore di quanto è forte il canale.
- **Bassi**, **Medi** e **Acuti**, da −24 a +9 dB. **Togli** elimina quella parte del suono: i bassi scendono di circa 50 dB a 60 Hz, gli acuti di 44 dB a 8.000 Hz e i medi di 34 dB a 800 Hz.
- **Filtro**: a sinistra restano solo i suoni gravi, a destra solo quelli acuti. Al centro non fa niente.

Un doppio clic su una manopola la riporta al centro, e la freccia rotonda di una striscia le riporta tutte. Con tutto al centro il suono passa come prima, e la striscia non ritarda mai il tuo microfono.

**Nelle mie cuffie** ti fa sentire un brano mentre un altro è in onda. Non lo manda in onda: lo fa il volume del suo deck. Se quel deck è fermo, il suo volume scende a zero. Premi **Riproduci**, cerca il punto giusto, poi alza il volume: da lì lo sente chi ti ascolta, e parte anche il titolo.

Dove lo senti:

- **Con una sola uscita**, il brano che prepari è nell'orecchio sinistro e la diretta nel destro. Funziona in tutti i browser.
- **Con una seconda uscita**, per esempio una scheda audio oltre a quella del computer, sceglila in **Dove senti il brano che prepari**. L'elenco compare dopo che hai aperto il microfono una volta. Quell'uscita è in ritardo di qualche centesimo di secondo: per mettere a tempo due brani a orecchio, usa un orecchio per ciascuno. Safari non fa scegliere l'uscita.

Gli ospiti hanno una striscia sola: ognuno conserva il suo volume. Chi sta accanto al conduttore di un'altra diretta non vede questi pulsanti. Ci sono anche nello [studio di prova](#lo-studio-di-prova).

### Con un controller MIDI

Premi **Tasti MIDI** nella stessa riga, poi premi nella pagina quello che vuoi fare: un pulsante, o il nome di una manopola. Ora premi il tasto, o gira la manopola, del controller. **Fatto** chiude la lezione. Il browser ricorda i tasti, e un controller con due metà può usare lo stesso tasto su ognuna. Funziona dove i jingle imparano i loro: Chrome, Edge e Firefox.

## Punti, ripetizioni e due brani allo stesso ritmo

Dalla versione 1.15.0 puoi segnare il ritornello e tornarci con un tasto, ripetere quattro battute e portare due brani allo stesso ritmo. In **Dirette > Studio**, apri **Punti e ripetizioni** sotto i deck. Ogni deck ha la sua metà.

**Punti.** Un brano ne ha fino a otto. Un pulsante vuoto mette un punto dove si trova il brano in quel momento, uno pieno ci va. Sulla tastiera è **Maiusc** con **Q W E R T Y U I** per il deck A, e **Maiusc** con **A S D F G H J K** per il deck B, finché il pannello è aperto. **Modifica** dà un nome a un punto, lo sposta o lo toglie.

I punti restano con il brano nella tua musica, per tutti e su ogni computer. Resistono ai nuovi dati del brano, a un nuovo nome del file, all'annullamento e alle copie di sicurezza. Un file del tuo computer tiene i suoi punti solo in quel browser. Li cambia chiunque va in diretta: per lasciarlo fare solo a chi gestisce la musica, sceglilo in **Audio > Dirette e ritardo > Chi segna i punti dei brani**. Gli altri continuano a usarli.

**Ripetizioni.** **1**, **2**, **4** o **8** battute si ripetono dal colpo in cui sei, finché non premi di nuovo. Poi il brano prosegue da lì. Abbiamo misurato quattro battute per un minuto, come arrivano in onda: ogni colpo era al suo posto, con un errore sotto un quinto di millesimo di secondo.

**Stesso ritmo.** Il pulsante porta un deck alla velocità dell'altro e allinea i colpi, senza cambiare l'intonazione. Le due frecce piccole lo spostano di un centesimo di secondo, le due grandi di un colpo intero. **La sua velocità** lo riporta indietro piano piano. Tra un brano a 120 BPM e uno a 126, per mezzo minuto i colpi sono rimasti a 9 millesimi di secondo al massimo l'uno dall'altro.

**Resta a tempo quando segno un punto, salto o ripeto** è attivo dall'inizio. Spegnilo per non seguire il tempo.

Che cosa aspettarsi:

- Il ritmo viene misurato la prima volta che metti un brano su un deck con il pannello aperto, in pochi secondi. Se non viene trovato, **batti il tempo otto volte** mentre il brano suona.
- Una battuta è sempre di quattro colpi. Per un valzer servono i punti.
- Un brano suonato da persone accelera e rallenta: dopo un po' i colpi si allontanano, e li correggi con le frecce.
- Due velocità troppo lontane vengono rifiutate, perché uno dei brani suonerebbe male.
- Ripetizioni e velocità tengono tutto il brano nella memoria del browser, circa 10 MB al minuto. Oltre i 12 minuti funzionano solo i punti.
- Con il pannello chiuso non succede niente di tutto questo, e il brano suona come ha sempre fatto.

## Riascoltiamolo

Dalla versione 1.15.0 il gol, la risata o la battuta tornano in onda con un tasto. In **Dirette > Studio**, apri **Riascoltiamolo** sotto i deck. Da quel momento gli ultimi trenta secondi di quello che va in onda sono sempre pronti: musica, voci, ospiti e jingle.

- Premi il pulsante grande, o **Backspace** sulla tastiera, e gli ultimi **5**, **10**, **20** o **30** secondi vanno in onda una volta. Premilo di nuovo per fermarli. I deck continuano, e intanto la loro musica si abbassa.
- **Un jingle prima** li introduce con uno dei tuoi jingle, lungo fino a 15 secondi.
- **Scegli il punto sull’onda** tiene fermi i trenta secondi. Scegli dove cominciano e dove finiscono, ascoltali **Solo nelle mie cuffie**, poi mandali in onda.
- **Salvalo tra i jingle** dà al pezzo un nome e un pulsante. Va nella tua musica, nella cartella **Sigle**. Serve il permesso di gestire la musica.

I secondi stanno nella memoria della pagina, circa 5 MB, e in nessun altro posto: chiudere la pagina, o il pannello, li butta via. Non si salva niente se non lo salvi tu. Prima che tu apra il pannello non viene tenuto niente, quindi aprilo all'inizio della diretta.

In una diretta con i [secondi di sicurezza](going-live.md#il-tasto-che-ti-salva), **Backspace** butta via quello che hai appena detto, e per riascoltare si usa il pulsante. Quello che butti via sparisce anche da qui: i secondi ricominciano da lì.

## I tuoi pulsanti

_Dalla versione 1.20.0._ Tutto quello che fai sul banco con il mouse può avere un pulsante vero: un tasto di un controller MIDI, un pedale, uno Stream Deck o un tasto qualsiasi della tastiera. In **Dirette > Studio** apri **I tuoi pulsanti** sotto i piatti.

1. Premi **Aggiungi un pulsante**, poi il pulsante vero.
2. Scegli cosa fa: accendere e spegnere il microfono, tenerlo acceso o spento solo finché premi, avviare e mettere in pausa i piatti, mandare il brano successivo, un jingle, una telecamera, il tasto che ti salva, una chiamata alla regia, o una manopola del mixer.
3. Premilo. È tutto: prima di una diretta non c'è niente da accendere.

**Un pedale** che scrive un tasto per il computer è una tastiera, quindi funziona così com'è. Se il suo programma ti lascia scegliere il tasto, prendine uno da **F13** a **F24**: nessuna tastiera li ha, e funzionano anche mentre scrivi in un campo.

**Uno Stream Deck** parla con questa pagina da solo, senza il suo programma. Prima chiudi quel programma, o disegnano in due sugli stessi tasti. Premi **Collega uno Stream Deck** e sceglilo nella finestra del browser. I suoi tasti compaiono nella pagina: toccane uno per scegliere cosa fa quello vero, il nome e il colore. **Riempi i tasti liberi per me** mette in un buon ordine il microfono, i piatti, i tuoi jingle e il resto. Un tasto è scuro finché quello che fa non sta succedendo, e luminoso con una cornice mentre succede: dal tavolo vedi se il microfono è acceso. Funziona con i modelli da 6, 15 e 32 tasti, con lo **Stream Deck +**, le cui manopole regolano i volumi, e con il **Pedal**.

**Luci.** Su un controller MIDI che accende le sue luci quando riceve indietro la sua nota, anche le luci seguono.

Cosa aspettarti:

- Uno Stream Deck e un controller MIDI vogliono Chrome o Edge, su un computer. Firefox ha il MIDI e non lo Stream Deck; Safari nessuno dei due. La tastiera e i pedali che scrivono un tasto funzionano ovunque.
- La tastiera si sente solo mentre questa pagina è davanti. Un controller MIDI e uno Stream Deck si sentono anche mentre guardi un'altra finestra.
- I pulsanti restano in questo browser, perché sono collegati qui. Su un altro computer li scegli di nuovo.
- Mentre è aperta una finestra della pagina, come quella per scegliere un brano, i pulsanti non fanno niente.
- Abbiamo provato i messaggi dello Stream Deck con un'imitazione, e non con uno vero di ogni modello.

I tasti assegnati con **Tasti MIDI**, e quelli dei singoli jingle, continuano a funzionare e sono elencati anche qui.

## La cuffia della regia

_Dalla versione 1.20.0._ Un'altra persona della squadra può seguire la tua diretta da un altro computer, o da un telefono, e parlarti in cuffia mentre sei in onda. Chi ascolta la radio non la sente mai.

1. Chi fa la regia apre **Dirette > Regia della diretta** e preme **Metti la cuffia**. Sente lo studio com'è in quel momento, prima che vada in onda: chi conduce, la musica, gli ospiti e le telefonate.
2. Tiene premuto il pulsante grande, o la barra spaziatrice, e parla. Tu lo senti in cuffia, la trasmissione si abbassa un po' mentre parla e il banco dice chi è. Quando lascia, è finita.
3. Con **Mi sentono anche gli ospiti** lo sentono pure gli ospiti. La loro pagina li avvisa che non è in onda.

**Segnali.** Con un pulsante manda **Chiudi**, **Trenta secondi**, **Ospite in linea** e qualche altro, oppure poche parole sue. Il segnale compare grande sul tuo banco, e quelli con il conto alla rovescia mostrano i secondi che restano. Rispondi con un clic: **Ricevuto** o **Tra poco**. Se accendi **Un breve suono quando arriva un segnale** senti anche due note brevi, solo in cuffia. In **I vostri segnali** la radio aggiunge quelli che usa tutti i giorni. **Chiama la regia**, sul banco, avvisa chi è in regia di guardarti. Dalla versione 1.20.1, mentre qualcuno è in onda può rispondere solo lui: chiunque altro abbia i segnali aperti li legge, e legge chi può rispondere.

**Se vai in diretta con un altro programma**, come BUTT o Mixxx, i segnali ti arrivano lo stesso, la voce no. Sul telefono, o accanto al programma, apri l'indirizzo della tua pagina pubblica seguito da `/cues`: la pagina della regia lo ha pronto da copiare. Chiede nome utente e password del DJ, oppure niente se hai già fatto l'accesso al pannello.

**Perché non può andare in onda.** La voce della regia arriva al tuo browser su una linea tutta sua, e la suona una parte della pagina che non ha nessuna strada verso il mixer. Quindi non è nella trasmissione, nella registrazione, nelle voci separate né nel video. Tieni però le cuffie: dalle casse tornerebbe nel microfono, come qualunque altra cosa suoni nella stanza.

Può fare la regia chiunque possa usare lo Studio della radio, fino a quattro persone insieme. Di quello che si dice e si manda non resta niente: a fine diretta i segnali spariscono.

## Cambiare conduttore senza buchi

_Dalla versione 1.20.0._ Quando una diretta segue l'altra, chi viene dopo può essere già pronto al suo banco mentre il primo è ancora in onda. La linea passa dall'uno all'altro in un istante: chi ascolta sente le ultime parole del primo, poi le prime del secondo.

**Chi viene dopo**

1. Apri **Dirette > Studio**, o la pagina dello studio con il tuo nome utente. Mentre c'è qualcun altro in onda trovi il riquadro **Subentra a** con il suo nome: premi **Dopo tocca a me**.
2. Lo senti com'è in quel momento, ospiti e musica compresi, e vedi quanto manca alla fine del suo turno. Metti i brani sui piatti e apri il microfono: nessuno ti sente. Con **Senti la mia voce** ti senti in cuffia, per essere sicuro che il microfono funzioni. Non accenderlo mai con le casse: fischierebbe.
3. Premi **Tutto pronto**. Chi è in onda lo vede sul suo banco. Se manca ancora qualcosa, **Un momento, non ancora** lo annulla.
4. Quando la linea è tua il riquadro in alto diventa rosso, come in ogni diretta. Quello che dici e che metti si sente da quel momento.

**Chi è in onda**

Un riquadro dice chi viene dopo, se è pronto e quanto manca alla fine del tuo turno. Premi **Passa la linea** quando vuoi. Oppure spunta **Passala da sola alle** con l'ora in cui finisce il tuo turno: passa da sola in quel momento, e solo se anche chi viene dopo ha detto che è pronto. La tua musica e il tuo microfono se ne vanno in un istante, e la tua diretta è finita. Anche se premi **Chiudi la diretta** mentre c'è qualcuno pronto, la linea passa a chi viene dopo.

L'ora viene dal tuo turno, in **Dirette > DJ e registrazioni**. Se non ne hai uno, è il momento in cui comincia il turno del DJ che viene dopo; se mancano tutti e due non c'è un'ora, e la linea passa quando la dai tu. Un DJ che può andare in diretta solo nei suoi turni può prendere la linea fino a 15 minuti prima.

**Restano due dirette.** Ognuna ha la sua registrazione, il suo titolo, le sue statistiche e, se la radio lo fa, il suo video. Il brano interrotto dalla prima diretta è sempre quello che torna dopo la seconda.

**Cosa sapere**

- Se il primo usa **un altro programma**, dice di sì dalla pagina dei segnali: l'indirizzo della tua pagina pubblica seguito da `/cues`. Chi viene dopo lo sente dalla radio, con qualche secondo di ritardo. Quando il programma si scollega e c'è qualcuno pronto, la linea passa a chi viene dopo.
- Quel programma deve mandare MP3, in stereo e con la frequenza di campionamento della radio. Con un altro formato il cambio funziona, ma tra i due si sentono uno o due secondi della musica di sempre.
- Chi viene dopo deve usare lo Studio nel browser. La sua diretta comincia sulla linea stabile, senza i secondi di riserva per le linee che cadono: non possono esserci dalla prima parola.
- Se la radio va in onda con qualche secondo di ritardo, le ultime parole del primo escono comunque, tutte, e poi arrivano quelle nuove.
- Se il primo sparisce, perché gli è caduta la linea o perché qualcuno lo ha scollegato, non passa niente da solo: potrebbe tornare subito. Chi è pronto trova il pulsante **Vai in diretta**.

## Il pubblico in sala

_Dalla versione 1.20.0._ Per una serata con la gente davanti, in un locale, in un teatro o in piazza. Inquadrano con il telefono uno schermo del locale e sono dentro, senza installare niente: votano, applaudono e scrivono, e tutto compare su quello schermo, e nel tuo **Studio**, mentre succede.

**Prima che arrivino**

1. Apri **Dirette > Pubblico in sala** e premi **Comincia la serata**.
2. Sul computer del proiettore premi **Apri lo schermo**, poi il pulsante in alto a destra per lo schermo intero. Se su quel computer nessuno ha fatto l'accesso, mandagli il link che trovi sotto il pulsante. Quel link mostra il codice: dallo solo a chi si occupa del proiettore. Smette di funzionare quando la serata finisce.
3. Lo schermo mostra un grande codice QR, l'indirizzo della pagina e un codice di sei lettere e cifre, per chi preferisce scriverlo.

**Durante la serata**

- **Voti.** Premi **Chiedi alla sala**, scrivi una domanda e da due a sei risposte. Le barre si muovono sullo schermo mentre la gente vota. **Chiudi il voto** lascia lì il risultato, **Togli dallo schermo** lo fa sparire. Una domanda lunga con molte risposte prende il posto dei messaggi, che tornano dopo. Un [quiz](listeners.md#quiz-e-premi), e il voto per il prossimo brano se lo usi, compaiono da soli sullo schermo e sui telefoni.
- **Applausi.** Ogni telefono ha un grande pulsante. La barra cresce con quante persone stanno applaudendo in quel momento, non con la velocità di chi tocca: quando applaudono tutti è piena.
- **Messaggi.** Ognuno aspetta te: va sullo schermo solo quando premi **Sullo schermo**. Dallo stesso telefono ne possono aspettare al massimo tre. Se qualcuno esagera, il menu accanto al messaggio ha **Basta messaggi da questo telefono**. Con **Possono scrivere** i messaggi si spengono.

Tutto questo si trova anche accanto al mixer in **Dirette > Studio**, finché dura la serata.

**Solo chi c'è.** Il codice cambia ogni 30 secondi, e ognuno vale al massimo un minuto e mezzo. Chi è entrato resta dentro fino alla fine, senza riscriverlo. Per far partecipare anche chi è a casa accendi **Anche da casa**: la tua pagina pubblica lo invita, e non si chiede nessun codice.

**Un telefono, un voto.** I telefoni di un locale sono spesso tutti sullo stesso Wi-Fi, quindi OpenRegia conta ogni telefono e non ogni connessione. Chi rientra da una finestra privata, o con un secondo telefono, conta due volte: è un gioco per una serata, non un'elezione.

**Cosa resta.** Quando premi **Chiudi la serata**, i messaggi, i nomi, chi ha votato cosa e chi ha risposto ai quiz si cancellano per sempre. Restano solo i totali, in **Serate passate**: quanti telefoni, quanti al massimo insieme, i voti, quante persone al massimo hanno applaudito insieme, i messaggi e il risultato di ogni domanda. Durante la serata tutto questo sta in un file del tuo server, fuori dal database e dalle [copie di sicurezza](backups.md). Solo le risposte a un quiz sono nel database, quindi una copia fatta in quelle ore le contiene. Una serata che nessuno chiude si chiude da sola dopo 12 ore.

**Cosa sapere.** Lo schermo e i telefoni hanno bisogno di internet, e i telefoni raggiungono il tuo server al suo indirizzo pubblico: provalo dal locale prima della serata, con il tuo telefono sulla loro rete. Una serata accetta fino a 3.000 telefoni.

## Lo studio di prova

Dalla versione 1.13.0 un nuovo DJ può imparare sulla console vera, senza pubblico. **Dirette > Studio di prova** ha i deck, la tua musica, la pulsantiera dei jingle, il microfono con le sue voci e i secondi prima del canto, come nello Studio. Quello che manca è la strada per andare in onda: nella pagina non c'è nessun pulsante per la diretta, e la console si rifiuta di farla. È blu invece che rossa, e per tutto il tempo dice **Prova: nessuno ti sente**.

1. Metti dei brani sui deck e premi **Inizia la prova**. Fai la tua diretta come se fosse vera, per due ore al massimo. Resta su quella pagina fino alla fine: se la lasci, la prova si perde.
2. Premi **Finisci e riascolta**. La registrazione va al server, che la misura con la priorità più bassa.
3. Il resoconto si apre da solo. Riascolti la prova sopra un disegno della tua voce e della musica, con un puntino dove c'è qualcosa da risentire. Premi un orario e parte da lì.

Cosa cerca il resoconto:

- **Hai parlato sopra il canto**: da quale secondo, e per quanto. Gli serve il punto in cui comincia il canto, quindi dice quanti brani non ce l'avevano. Dove il canto si interrompe a metà canzone non lo sa nessuno: lì giudichi tu. Gli ultimi 30 secondi di un brano non contano, perché sono fatti per parlarci sopra.
- **La tua voce era troppo bassa**, o **troppo forte**, e di quanti dB. Tra −27 e −12 dB va bene.
- **La musica copriva la tua voce**: era meno di 4 dB sotto.
- **Non si sentiva niente**: più di due secondi e mezzo di silenzio tra il primo suono e l'ultimo.
- **Ti sei fermato appena prima del canto**: meno di tre secondi prima. Questo è un complimento.

**Chi può fare pratica.** Chi usa lo Studio può già. Per chi non deve ancora andare in diretta, crea in **Utenti e ruoli** un ruolo con il solo permesso **Fare pratica nello studio, dove nessuno ti sente**: vede la radio e lo studio di prova, e ogni porta che manda in onda resta chiusa. Serve un account: i DJ che entrano dalla pagina dello studio, con un nome utente tutto loro, per ora non hanno le prove.

**Chi la sente.** Chi l'ha fatta, e chi può **Gestire i DJ**: trova le prove di tutti nella stessa pagina e può lasciare una nota sotto ognuna. Nessun altro, nemmeno chi gestisce la musica. Di una prova il server tiene la registrazione, il nome di chi l'ha fatta, i brani e il resoconto, per 30 giorni; ogni persona può tenerne 30. Eliminarla, o eliminare l'account di quella persona, elimina la registrazione per sempre. I backup non contengono le registrazioni.

Se sei in onda in un'altra finestra dello stesso browser, la prova non comincia. Se vai in onda mentre fai la prova, si ferma.

## Messaggi vocali degli ascoltatori

Dalla pagina pubblica si può lasciare un messaggio fino a un minuto, accanto a quelli scritti. Si accende in **Impostazioni > Cosa possono fare gli ascoltatori**: **Scrivere allo studio**, poi **Anche messaggi vocali**. All'inizio è spento.

Chi registra riascolta il messaggio prima di mandarlo. Arriva nello **Studio** e in **Messaggi e richieste**, dove lo ascolti e scegli **Trasmetti adesso** o **Dopo questo brano**. Da solo non va in onda niente.

- **Scrivi quello che dicono** aggiunge le parole sotto ogni messaggio, così sai che cosa dice prima di trasmetterlo. Le riconosce il tuo server, con il programma dei [video brevi](shows.md#video-brevi-per-i-social): va scaricato una volta, dalla pagina dei video brevi.
- Tutti i messaggi escono allo stesso volume. Con gli avvisi del [telecomando](remote-control.md) accesi, te li segnala Telegram.
- Una persona può mandarne sei in dieci minuti. Un messaggio si cancella dopo 30 giorni, o quando lo elimini. I backup non li contengono.

## I turni dei DJ

Se i DJ hanno degli orari in **DJ e registrazioni**, OpenRegia sa quando tocca a ognuno. Nella pagina dello studio, `tuo-dominio/stazione/dj`, scrivono nome utente e password e premono **I miei turni**:

- **Non posso esserci** chiede agli altri, con una nota facoltativa. Chi è libero preme **Lo prendo io**. Fino ad allora il turno non cambia. Chi lo prende può andare in diretta in quelle ore, anche se il suo account permette solo le proprie.
- **Ricordamelo su Telegram** collega il DJ al bot del [telecomando](remote-control.md). Scrive prima di ogni turno, e quando qualcuno cerca un sostituto. Quanto prima lo decide la stazione, nella finestra del DJ.
- **Abbonati al calendario** mette i turni nel calendario del telefono o del computer, dove seguono ogni cambiamento. L'indirizzo funziona senza password, quindi meglio non darlo in giro. Una nuova password lo cambia.

Chi gestisce la stazione vede i turni di tutti in **DJ e registrazioni > Prossimi turni**, e può dare a chi vuole quello che nessuno ha preso.

## Se chi conduce non c'è

_Dalla versione 1.20.0._ Un programma è alle nove e nessuno è in diretta: dopo i minuti che dici tu, va in onda da solo quello che hai scelto. È spento finché non lo scegli, in **DJ e registrazioni > Se chi conduce non c'è**.

Premi **Scegli cosa va in onda** e indica:

- **Quanto aspettare** dopo l'orario del programma. Gli orari sono quelli dei DJ: senza orari nessuno può essere in ritardo.
- Cosa va in onda. **Una playlist** suona fino alla fine del programma, e può essere una che il resto del tempo è spenta. **Una replica** è l'ultima registrazione dello stesso programma, oppure quella che scegli, e serve che tu dica che le tue registrazioni possono andare di nuovo in onda. Il nome del brano dice che è una replica. **Una puntata a pezzi** è una che hai [già registrato](going-live.md#una-puntata-registrata-a-pezzi).
- **Un messaggio prima**, se vuoi: parole lette da una voce, o una tua registrazione.
- **Anche quando una diretta si interrompe**: se la linea cade e la diretta non riprende entro gli stessi minuti, quando mancano più di dieci minuti alla fine.

Quello che scegli vale per tutti i programmi. In **Un programma diverso dagli altri** uno di loro può avere qualcosa di suo, oppure niente.

Quando parte, chi conduce lo sa da Telegram, se l'ha collegato, e lo sa anche la squadra, sui suoi dispositivi e su Telegram. Lo **Studio** e questa pagina dicono cosa è in onda, con **Fermalo**: torna la solita musica, e per quella volta non parte altro. Quando chi conduce arriva preme **Vai in diretta** come sempre, e prende il posto di quello che c'era.

- Prima finisce il brano in onda, a meno che non gli manchino più di cinque minuti.
- Alla fine dell'orario del programma una replica si ferma, anche se non è finita.
- Un programma in cui qualcuno è in diretta non si tocca mai, anche se non è il DJ di quell'orario.
- Chi chiude dallo Studio ha salutato. Gli altri programmi non distinguono un saluto da un guasto: con quelli, chiudere prima conta come un'interruzione.
- Una registrazione con un ospite che [ha detto no alle repliche](shows.md#cosa-si-può-fare-della-registrazione) non viene mai usata.
- Se OpenRegia riparte a metà di una replica, continua la solita musica.


## La bacheca della squadra

Dalla versione 1.13.0, in **La bacheca della squadra**, subito sotto **Panoramica**, chi lavora in stazione si scrive le cose invece di perderle in una chat. Ce ne sono di tre tipi:

- **Una cosa da fare**, per qualcuno o per nessuno in particolare, con un giorno se c'è.
- **Per il prossimo turno**: quello che deve sapere chi viene dopo. Si vede anche accanto al mixer in **Dirette > Studio**, dove **Lascia detto** scrive a chi arriva dopo di te.
- **Una nota**, che resta finché qualcuno non la cancella. Se riguarda un brano si vede dove c'è il brano: in **Programmazione > Musica** (un foglietto giallo accanto al titolo, e il testo nella finestra del brano) e sul piatto dello Studio quando lo carichi. Le note su un episodio si scrivono nella finestra dell'episodio, in **Programmazione > Podcast**.

Chiunque può entrare nella stazione legge la bacheca, ci scrive e spunta quello che è fatto. Modificare o cancellare può farlo solo chi ha scritto, o chi ha il permesso per il profilo della stazione. Il numero accanto al menu conta quello che aspetta te.

**Chi deve fare qualcosa riceve un messaggio**, una volta sola, e un promemoria alle 9 di mattina del giorno che hai scelto:

- su Telegram, se l'ha collegato nel proprio account (vedi [Telecomando su Telegram](remote-control.md)), altrimenti per email, se il server può mandarle
- i DJ senza account solo su Telegram, se l'hanno collegato con **Ricordamelo su Telegram**. Trovano la bacheca nella loro pagina, `tuo-dominio/stazione/dj`, in **I miei turni**: quello che è stato lasciato per il loro turno, e **Lascia detto**
- quello che è per il prossimo turno e per nessuno in particolare arriva al DJ del turno successivo, se i DJ hanno degli orari. Chi scrive non riceve mai il proprio messaggio. Senza orari non parte nessun messaggio, e la cosa aspetta in bacheca

Mentre scegli una persona, la finestra dice come le arriva il messaggio. Se niente può raggiungerla, dice anche quello.

Quello che è fatto resta in **Fatto** (si vedono gli ultimi 50) finché qualcuno non lo cancella. La nota su un brano o un episodio se ne va insieme a lui, e torna se annulli. È una bacheca, non un programma per gestire progetti: niente passaggi, niente file, niente commenti, e al massimo 500 cose aperte.

## Il diario del turno

_Dalla versione 1.20.0._ Alla fine di una diretta c'è una scheda già scritta, e chi viene dopo la legge prima di andare in onda. È spento: accendilo in **La bacheca della squadra**, con **Scrivi una scheda per ogni diretta**.

Nella scheda c'è:

- chi conduceva, in quale programma, da che ora a che ora
- cosa è andato in onda: i brani di cui è arrivato il titolo a OpenRegia
- quanti messaggi sono arrivati, e quanti a voce; quante telefonate e quanti ospiti sono entrati dallo studio
- cosa si è rotto: la diretta interrotta e per quanto, il silenzio, il motore audio che si è fermato, cosa [è andato in onda al suo posto](#se-chi-conduce-non-cè)
- quante persone erano in ascolto al massimo, e quando

**Due righe per chi viene dopo** serve per le parole che nessuna macchina può scrivere: "il secondo microfono gracchia". Chi conduceva trova il pulsante in **Dirette > Studio** appena la diretta è finita. Un DJ senza account lo trova nella sua pagina, `tuo-dominio/radio/dj`, sotto **I miei turni**.

Chi viene dopo trova l'ultima scheda nello Studio quando nessuno è in diretta, e nella pagina dei DJ. Tutte le schede sono in **La bacheca della squadra**.

**I messaggi da tenere** hanno una stella: premila in **Dirette > Studio > Messaggi degli ascoltatori**, e il messaggio è nella scheda. Non è una copia: quando il messaggio viene eliminato, o finiscono i suoi 30 giorni, sparisce anche dalla scheda. Vale lo stesso per i nomi degli ospiti. Chi non può aprire lo Studio vede quanti messaggi c'erano, non cosa dicono.

**Per quanto si tengono** lo decidi tu: 7, 30, 90 o 365 giorni, 30 se non scegli. Poi le schede si cancellano da sole. **Non scrivere più schede** spegne tutto: quello che era scritto non si vede più, e si cancella al massimo dopo 30 giorni. Se lo riaccendi prima, lo ritrovi.

Cosa non può sapere:

- una diretta più corta di un minuto non ha una scheda, e una che torna entro mezz'ora continua la stessa
- senza i titoli dal programma di chi conduce, l'elenco dei brani è vuoto
- il silenzio viene scritto solo se il suo avviso è acceso, in **Radio > Audio**
- i programmi come BUTT chiudono il collegamento allo stesso modo quando la diretta è finita e quando si bloccano: risulta interrotta solo se la diretta torna
