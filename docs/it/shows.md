# Programmi, avvisi e ospiti

Un programma mette insieme le playlist e i DJ che lo fanno, e dà loro una pagina che la gente può seguire. Gli ospiti entrano dal loro telefono o computer, con un link.

## Programmi

Tutto si trova in **Programmi**. Premi **Nuovo programma**, dagli un nome e scegli playlist e DJ: gli orari vengono dal loro palinsesto, quindi non scrivi niente due volte. Poi aggiungi un'immagine, due parole e chi conduce.

La pagina pubblica elenca i programmi e dice quale è in onda. Ogni programma ha la sua pagina con conduttori, orari e puntate da riascoltare. Nell'[editor dei temi](themes.md) il blocco si chiama **Programmi**.

### Stagioni e pause

_Dalla versione 1.20.0._ **Programmi**, poi **Modifica** sul programma, e apri **Stagioni e pause**. È spento finché non lo usi.

- **Fai una pausa** prepara le due date da scrivere: l'ultimo giorno prima della pausa e il giorno in cui si ricomincia. In mezzo, gli orari del programma sono liberi: va in onda la solita musica, oppure la playlist che scegli in **Durante la pausa**. Non c'è altro da spegnere, e il giorno del ritorno è tutto come prima.
- Durante la pausa, la pagina del programma, il palinsesto per il pubblico e il tuo dicono quando ricomincia. Se la data non è ancora decisa, scrivi solo l'ultimo giorno: dicono che il programma è in pausa.
- Chi segue il programma riceve una notifica il giorno in cui ricomincia, alle 9 di mattina, oppure alle 7 di sera del giorno prima se il programma va in onda di mattina.
- **Aggiungi una stagione** serve per i numeri. Ogni diretta, quando finisce, prende il numero dopo, nella sua stagione: **Stagione 2, puntata 14**. Il numero è accanto alla registrazione, la segue nel podcast e arriva alle app dei podcast. Se la tua stagione è già cominciata, scrivi il **Numero della prima puntata**. La matita accanto a una registrazione corregge il numero.

Una playlist o un DJ che sta anche in un altro programma continua durante la pausa, perché a quel programma serve. Una diretta di meno di cinque minuti conta come una prova e non prende un numero. Chi torna entro tre ore è ancora nella stessa puntata. Le puntate che carichi a mano in **Podcast** prendono il numero che scrivi lì. I numeri partono da adesso: le registrazioni di prima restano senza, a meno che tu non lo scriva.

Se un [periodo speciale](clock.md#i-periodi-speciali) che comincia durante la pausa accende il programma, vince il periodo.

### Registrazioni che diventano puntate

Se la registrazione delle dirette è accesa, nella pagina **Audio**, ogni registrazione dei DJ di un programma compare accanto al programma. **Pubblica come puntata** la mette in un podcast, che OpenRegia crea la prima volta. Una registrazione senza programma ha lo stesso pulsante in **DJ e registrazioni**: lì scegli il podcast, oppure scrivi il nome di uno nuovo. Può succedere anche da solo, con **Pubblica da sola ogni registrazione**. Se vuoi, prima OpenRegia [ne pulisce il suono](going-live.md#registrazioni-che-suonano-bene-da-sole).

All'inizio l'opzione è spenta: per far riascoltare una registrazione, la musica che c'è dentro di solito richiede una licenza che una web radio non ha. Un programma di solo parlato non ha questo problema.

### Montare una registrazione dalle parole

Dalla versione 1.8.0. In **DJ e registrazioni**, accanto alla registrazione, o tra le registrazioni di un programma, premi **Monta dalle parole**: il server scrive quello che viene detto, poi lavori sul testo come in una lettera. Trascina su una frase, toglila, e sparisce anche dal suono.

![Il montaggio dal testo: le parole di un programma, con ogni «ehm» barrato, e di fianco la durata della copia montata](../img/it/words.webp)

- **In un colpo solo** toglie le canzoni, accorcia le pause o elimina gli "ehm". Ogni taglio ha i bordi sfumati, così non si sente lo scatto.
- Un doppio clic su una parola fa ascoltare da lì. Quello che togli resta solo barrato finché non premi **Crea la copia**.
- **La registrazione resta com'è**: ottieni un secondo file, da scaricare o da mettere nella puntata, anche se è già pubblicata.

Le parole vengono dallo stesso sistema dei video brevi, sul tuo server. Le canzoni vengono riconosciute come tali, ma i loro confini non sono sempre esatti all'istante: riascolta i passaggi prima di pubblicare.

### Cercare in quello che è stato detto

«Quando abbiamo parlato del festival?» Dalla versione 1.13.0, **DJ e registrazioni > Cerca nelle parole**, o lo stesso pulsante in **Podcast**, lo cerca in tutto quello che è stato detto nelle registrazioni e nelle puntate. Accanto a ogni frase, il pulsante rotondo la fa sentire da quel secondo. **Apri in quel punto** ti porta alla registrazione in **Monta dalle parole**, con la frase già scelta, oppure alla pagina della puntata.

- Scrivi qualche parola, o una domanda intera. Accenti e maiuscole non contano, e basta l'inizio di una parola, da quattro lettere in su. Le parole possono stare in frasi vicine, entro venti secondi.
- **Tra virgolette** le parole devono essere proprio quelle, una dopo l'altra: `"il porto vecchio"`.
- In una domanda di quattro parole o più contano solo quelle rare, perché «quando» e «abbiamo» sono dappertutto. Se nessun punto ha tutte le parole, qualcuna viene lasciata fuori. In tutti e due i casi la pagina dice quali.
- Una puntata nata da una registrazione ha le stesse parole, senza quello che hai tolto. Se cancelli la registrazione, la puntata le tiene.

La ricerca trova solo quello che è già stato scritto. **Le parole in cui cercare** dice quante registrazioni e puntate non hanno ancora le parole: **Scrivile tutte** lo fa in un colpo solo, una alla volta, quando nessuno è in diretta e il processore è libero. Puoi fermarlo, e dopo un riavvio continua da solo. **Scrivi anche le parole di quelle nuove** fa lo stesso dopo ogni diretta; all'inizio è spento. Le parole di una sola puntata sono nel suo menu, in **Podcast**, alla voce **Capitoli e parole**.

Cosa non sa fare: conosce le parole, non il loro significato. Se cerchi «concerto» non trova «esibizione». E trova quello che il server ha capito: un nome può essere scritto in un altro modo, quindi prova con un pezzo, o con una parola vicina. **Più preciso** sbaglia meno di **Più veloce**, e ci mette circa il triplo.

Le parole restano sul tuo server, nella cartella del programma, e ogni backup le contiene. Se ne vanno insieme alla registrazione o alla puntata.

### I capitoli di una puntata

Dalla versione 1.13.0, **Podcast**, apri il podcast, poi **Capitoli e parole** nel menu di una puntata. Con i capitoli chi ascolta va dritto alla parte che gli interessa. Puoi scriverli in due modi, anche insieme:

- **A mano**: ascolta la puntata, e dove comincia un argomento nuovo premi **Aggiungi un capitolo a 3:20** (il minuto è quello che stai sentendo), poi scrivi il titolo. Il minuto si può correggere, e i capitoli si mettono in ordine da soli.
- **Dalle parole**: se le parole della puntata sono state scritte, **Proponili dalle parole** la divide dove cambia l'argomento, e suggerisce anche un titolo e una descrizione. **Meno** e **Di più** riprovano. Niente viene pubblicato finché non premi **Salva e pubblica**.

I capitoli escono nella tua pagina pubblica, dove ognuno è un pulsante, nel lettore, che dice in quale ti trovi, e nelle app per i podcast. Le app li leggono in uno di tre posti, e OpenRegia li riempie tutti e tre: il feed (`podcast:chapters`), l'MP3 stesso e, per le app che non conoscono nessuno dei due, un elenco di minuti in fondo alla descrizione. Se lì hai già scritto dei minuti, come 12:30, l'elenco non viene aggiunto. Solo un MP3 può portarli dentro di sé: con gli altri formati stanno nel feed e nella pagina. Il file sul server non viene mai cambiato.

Se togli altri pezzi dalla registrazione e aggiorni la puntata, i capitoli si spostano insieme alle loro parole.

**Quanto è buona la proposta?** OpenRegia non capisce quello che si dice, e non lo chiede a nessuno fuori. Guarda quali parole ritornano: dove cambiano, soprattutto dopo una pausa o una canzone, comincia un capitolo, e le parole dette lì più che altrove diventano il titolo. L'abbiamo provata su 219 pezzi delle nostre guide, in inglese e in italiano, incollati a sei a sei come se fossero puntate, con una parola sbagliata ogni sette frasi. Ha trovato da 94 a 97 cambi di argomento su 100 entro trenta secondi, e da 87 a 91 su 100 di quelli proposti erano giusti. I titoli sono la parte debole: circa uno su tre aveva una parola del titolo vero, e gli altri dicono di cosa si parla in modo un po' goffo. Quelli però sono testi scritti, con argomenti netti: in una chiacchierata tra amici, che salta di qua e di là, aspettati di peggio. Conosce le parole comuni di inglese, italiano, spagnolo, francese, tedesco e portoghese. Nelle altre lingue i titoli sono più poveri, e in cinese e giapponese hai solo i minuti.

### Video brevi per i social

In **DJ e registrazioni**, accanto alla registrazione, o tra le registrazioni di un programma, premi **Video brevi**. OpenRegia ascolta la registrazione, scrive quello che è stato detto e propone i momenti migliori. Scegline uno, oppure indica tu la prima e l'ultima frase, e premi **Crea il video**: ottieni un video verticale o orizzontale con le parole che si accendono mentre vengono dette, pronto per Reels, TikTok e Shorts.

- **Le parole si riconoscono sul tuo server.** La registrazione non viene mandata a nessuno. La prima volta OpenRegia scarica quello che serve per ascoltare: 60 MB per **Più veloce**, 190 MB per **Più preciso**.
- Lavora con la priorità più bassa: la radio viene prima. Un'ora di programma richiede qualche minuto su un buon server, molto di più su uno piccolo.
- Capisce un centinaio di lingue, e scopre da solo di quale si tratta. I nomi propri a volte escono sbagliati: riascolta il pezzo prima di pubblicarlo.
- I suggerimenti lasciano fuori le parti con la musica, perché le piattaforme spesso bloccano quella che non è tua. **Mostra anche le parti con la musica** le rimette, e a quel punto la scelta è tua.
- I video restano anche se cancelli la registrazione.

## Programmi in comune con altre radio

Dalla versione 1.8.0 due radio con OpenRegia possono trasmettere lo stesso programma alla stessa ora, ovunque siano i loro server.

1. Chi fa il programma apre **Programmi**, preme **Condividi un programma** e manda il link all'altra radio.
2. L'altra radio preme **Aggiungi un programma di un'altra radio** e lo incolla.

Basta così. Orari, nome e modifiche arrivano da soli, e il programma compare nel palinsesto di tutte e due.

- **Il passaggio avviene quando il programma comincia davvero.** Da mezzo minuto prima l'altra radio chiede ogni due secondi se il programma è iniziato, e solo allora ne prende il suono. Se chi conduce è in ritardo, la sua musica continua finché non arriva. Se il programma va lungo resta collegata, fino a un quarto d'ora.
- **È indietro di circa otto secondi**, una riserva che copre i piccoli singhiozzi della linea. Il passaggio ne tiene conto: nessuno sente cosa c'era prima sulla prima radio, né cosa viene dopo.
- **Se la linea cade più a lungo**, la musica della seconda radio copre il buco e il programma torna appena può.
- I titoli arrivano dalla prima radio, e la cronologia dice da dove viene ogni brano.
- La prima radio vede chi prende il suo programma e quante persone lo ascoltano lì. **Smetti di condividere** lo interrompe subito.

Un DJ che va in diretta sulla seconda radio ha sempre la precedenza. Ogni radio ha bisogno dei propri diritti per quello che va in onda, anche quando arriva da un'altra. I rapporti per le società di gestione comprendono anche questi brani.

Il link è una chiave: chi lo ha può trasmettere quel programma, e nient'altro. Creane uno per ogni radio, così puoi toglierlo a una sola. Il primo server deve essere raggiungibile da internet all'indirizzo scritto in **Sistema > Impostazioni**.

## Locandine

Prima di un programma OpenRegia disegna un'immagine con nome, giorno, ora e conduttori, nei colori della tua pagina pubblica, e la consegna ai servizi che hai collegato: Telegram, Discord, Slack, Mastodon, Bluesky, email e ntfy.

1. In **Integrazioni > Notifiche** apri il servizio e spunta **Un programma sta per iniziare**.
2. Nel programma scegli quanto prima, in **Annuncialo con una locandina**. Di solito è mezz'ora; **Non annunciarlo** lascia fuori quel programma.

**Locandina**, nel menu del programma, ti dà la stessa immagine, da scaricare e pubblicare dove vuoi. Dalla versione 1.18.0 è in cinque formati, puoi correggerla, e ce l'hanno anche episodi, eventi e ospiti: vedi [Locandine e post](posts.md).

## Avvisi sul telefono

Chi apre la pagina di un programma può premere **Avvisami quando comincia**. Quando il programma comincia, il telefono o il computer mostra una notifica, anche con il browser chiuso. Non serve un account né un'email: OpenRegia tiene solo l'indirizzo che il browser gli dà per questo.

- Serve HTTPS.
- **Su iPhone e iPad** la pagina deve prima stare nella schermata Home: Condividi, poi Aggiungi alla schermata Home. Apple permette le notifiche solo lì.
- Gli avvisi passano dal servizio di chi fa il browser, come Apple, Google o Mozilla. Sono cifrati: quel servizio non li legge.

## Eventi

Dalla versione 1.13.0 serate, concerti e programmi speciali hanno una pagina tutta loro. Le persone dicono che ci saranno, mettono l'evento nel calendario del telefono e chiedono un promemoria, tutto senza iscriversi.

Vai in **Pubblico > Eventi** e premi **Nuovo evento**. Servono un titolo, un inizio e una fine. Il resto lo decidi tu: luogo e indirizzo, due parole, un'immagine e il **Link per i biglietti**, che apre il sito che li vende. OpenRegia non tocca mai soldi.

Gli eventi compaiono sulla pagina pubblica dal più vicino. In un tema tuo, trascina il blocco **Eventi** dove vuoi; senza il blocco stanno sopra a tutti gli altri. Quando un evento è finito sparisce da solo dalla pagina, e lo trovi in **Eventi passati**, pronto per **Duplica**. La sua pagina resta e dice che è finito, perché qualcuno potrebbe aver condiviso il link. Chi gestisce podcast e programmi gestisce anche gli eventi.

### In onda

Accendi **Va in onda** e l'evento sta anche nel palinsesto, sulla tua pagina e in **Programmazione > Palinsesto**. Con **Chi è in diretta** diventa un turno di quel DJ: lo vede nella sua pagina, riceve il solito promemoria, e può andare in diretta a quell'ora anche se di solito entra solo nei suoi orari. Se cambi o elimini l'evento, cambia anche il turno. Per scegliere il DJ serve il permesso di gestire i DJ.

Non cambia quello che suonano le playlist: se nessuno va in diretta, la radio continua come sempre. Un evento in onda dura meno di 24 ore.

### Chi ci sarà, il calendario e il promemoria

- **Ci sarò** conta le persone con un tocco, e un altro tocco lo toglie. La pagina mostra quanti sono. Chi sono non lo sa nessuno, nemmeno tu. Senza un account nessuno può essere sicuro che siano tutte persone diverse: prendi il numero come un'idea, non come una lista di invitati. Una connessione può aggiungerne 30 in un'ora.
- **Aggiungi al calendario** dà un file che i calendari di telefoni e computer aprono. Se poi cambi l'ora, il calendario di chi l'aveva già aggiunto non lo sa.
- **Ricordamelo** manda una sola notifica, con l'anticipo che scegli in **Promemoria sul telefono**. Chiede le stesse cose degli [avvisi](#avvisi-sul-telefono): HTTPS, e la schermata Home su iPhone e iPad.
- Se segni l'evento come **annullato**, resta sulla pagina con quella scritta, e chi ha chiesto il promemoria viene avvisato appena salvi. Dalla versione 1.13.1 viene avvisato anche quando cambi il giorno, l'ora o il posto. Se lo elimini non viene avvisato nessuno.

### Cosa resta salvato, e per quanto

Per **Ci sarò** OpenRegia tiene una chiave a caso, che conosce solo il browser che ha premuto, e l'ora. Sette giorni dopo l'evento le chiavi vengono cancellate e resta solo il numero. Per il promemoria tiene l'indirizzo che il browser dà per le notifiche, e lo dimentica quando l'evento è finito: fino ad allora potresti ancora annullarlo, e devono saperlo. Per far cancellare il proprio, basta premere di nuovo lo stesso pulsante. Se elimini un evento e poi lo rimetti, chi aveva premuto i due pulsanti non torna.

### Motori di ricerca

La pagina di ogni evento si descrive nel modo che i motori di ricerca capiscono (schema.org), con giorno, luogo, immagine e biglietti, così può comparire tra gli eventi di una città. Se e quando succede lo decidono loro.

## La lettera della settimana

_Dalla versione 1.16.0._ Chi la vuole lascia un'email sulla tua pagina pubblica, e una volta alla settimana riceve le novità: la classifica, le nuove puntate, i programmi dei prossimi sette giorni e i prossimi eventi. È in **Pubblico > Lettera della settimana**, per chi può modificare il profilo della radio. È spenta finché non la accendi.

Servono un server di posta e l'indirizzo pubblico di OpenRegia, tutti e due in **Sistema > Impostazioni**.

1. Accendi **Scrivi una lettera ogni settimana**, poi scegli il giorno, l'ora e che cosa c'è dentro.
2. Se vuoi, scrivi due parole con cui comincia ogni lettera.
3. Salva. In fondo alla tua pagina pubblica adesso c'è un riquadro per chiederla.

La lettera si scrive il giorno prima di partire, nella lingua di OpenRegia, e chi ha il [bot del telecomando](remote-control.md) riceve un messaggio. Leggila, premi **Correggi** per cambiare le parole o togliere qualcosa, poi **Sì, mandala**. Dal menu accanto puoi mandarla prima a te, mandarla subito, o saltare questa settimana. Con **Parte da sola**, parte alla sua ora anche se nessuno dice niente.

Se non c'è niente di nuovo da raccontare, quella settimana la lettera non si scrive.

### Chi la riceve

Solo chi conferma. Chi lascia un indirizzo riceve un messaggio con un link, e deve dire di sì sulla pagina che si apre. Senza un sì entro sette giorni, l'indirizzo viene eliminato.

Ogni lettera ha un link per fermarla, e funziona anche il pulsante che molti programmi di posta mostrano accanto al mittente. Chi la ferma viene eliminato subito. Può farlo sempre, anche dopo che hai spento la lettera.

Trovi gli indirizzi in **Chi la riceve**, e puoi scaricarli. Chi non può modificare il profilo della radio non li vede. Sono stati dati per questa lettera: non usarli per altro.

### Quando un indirizzo non funziona

- Se il server di posta dice che l'indirizzo non esiste, viene messo da parte subito. Chi lo usa può chiedere di nuovo la lettera.
- Se dice di no per un altro motivo, OpenRegia riprova dopo 15 minuti, un'ora e quattro ore. Dopo tre lettere di fila mette da parte l'indirizzo.
- Se rifiuta tutti, o non si riesce a raggiungerlo, nessuno viene messo da parte. La pagina dice perché, e la lettera prova a partire per due giorni.

### Cosa sapere

- Le lettere partono una alla volta, 20 al minuto se non scegli altro: per 1.000 persone ci vogliono 50 minuti. Il tuo server di posta può avere un limite per ogni ora o giorno: chiedi a chi te lo dà.
- OpenRegia sa solo quello che il server di posta risponde mentre prende la lettera. Se un indirizzo viene rifiutato dopo, l'avviso arriva nella casella di chi manda, e l'indirizzo lo togli a mano.
- Se le lettere finiscono tra quelle indesiderate dipende dal tuo dominio e dal tuo server di posta (SPF, DKIM e DMARC).
- Non conta chi apre la lettera né che cosa preme, quindi non può dirtelo.
- Se il server si ferma mentre una lettera sta partendo, riprende da lì. Nessuno la riceve due volte, e al massimo una persona non la riceve.

## Sveglia

Dalla versione 1.7.0, **Sveglia** sulla pagina pubblica fa svegliare la gente con la tua stazione. Ognuno sceglie l'ora e i giorni, fino a cinque sveglie. A quell'ora arriva un avviso, e toccandolo parte la radio, con un pulsante grande nel caso il telefono chieda un altro tocco.

- Un telefono non lascia che una pagina faccia rumore da sola: il suono che sveglia è quello dell'avviso, quindi il suo volume deve essere alto. È un modo piacevole di cominciare la giornata, non qualcosa a cui affidare un treno.
- Chiede le stesse cose degli avvisi qui sopra: HTTPS, e la schermata Home su iPhone e iPad.
- Lì accanto, **Spegnimento automatico** spegne la radio da sola la sera.

## Ospiti in diretta

Nello **Studio**, sotto **La chiamata con gli ospiti**, premi **Invita un ospite** e manda il link. Chi lo apre scrive un nome, permette il microfono ed è in studio con te, senza installare niente. Anche i DJ senza account possono invitare ospiti dalla loro pagina.

Ognuno nella chiamata ha il suo riquadro, e il primo è il tuo. Mostra la sua telecamera e quanto forte parla, e dice se gli ascoltatori lo sentono.

- Gli ospiti sentono il programma e te. Gli ascoltatori sentono un ospite solo dopo che premi **Manda in onda**. Con due ospiti o più, un pulsante lo fa per tutti.
- Possono essere fino a sei alla volta. Ognuno ha il suo volume.
- **Nel video** e **Fuori dal video** decidono chi si vede, senza cambiare chi si sente.
- Le frecce cambiano l'ordine degli ospiti, sulla pagina e nel video. La croce toglie qualcuno dalla chiamata.
- **Parla con gli ospiti anche a microfono chiuso** serve a mettersi d'accordo mentre va un brano.
- Il link vale per tutto il programma, e anche se chiudi la pagina e ci torni. **Crea un nuovo link** lascia fuori chi aveva quello vecchio.
- Le cuffie fanno la differenza: senza, il browser dell'ospite toglie l'eco e con l'eco se ne va un po' di voce.

### Microfoni che si regolano da soli

_Dalla versione 1.15.0._ Con quattro persone in quattro stanze, chi ascolta sente il rumore di tutte e quattro, anche quando parla una sola. Accendi **Microfoni che si regolano da soli**, nello **Studio**, in **La chiamata con gli ospiti**: chi parla resta chiaro, e chi tace si abbassa da solo. La somma è sempre quella di un microfono aperto. Nessuno deve aprire e chiudere i microfoni mentre si chiacchiera.

È spento finché non lo accendi. Poi questo browser se lo ricorda, e funziona ogni volta che ci sono due ospiti o più. Con un ospite solo, o nessuno, il suono passa come sempre.

Lo abbiamo misurato con quattro voci in quattro stanze, ognuna con il suo rumore:

- mentre parla una persona, il rumore delle altre stanze si abbassa di 29 dB o più. A chi ascolta resta il rumore della stanza di chi parla;
- quando non parla nessuno, il rumore delle quattro stanze insieme si abbassa di 6 dB;
- la voce di chi parla non cambia, e nemmeno i suoi primi 50 millesimi di secondo. Il rumore si muove di meno di 2 dB, quasi come con tutti i microfoni aperti;
- quando parlano in due, ognuno si abbassa di 3 dB, così insieme sono forti come uno solo.

Per farlo, le voci vanno in onda 11 millesimi di secondo più tardi. Cosa sapere:

- Cambia solo quello che sente chi ascolta. Gli ospiti si sentono tra loro come prima, e le [voci una per una](going-live.md#le-voci-una-per-una) vengono registrate così come sono.
- Non toglie il rumore della stanza di chi parla. Per il tuo microfono c’è [Togli il rumore di fondo](studio.md#come-suona-la-tua-voce).
- Chi suona piano uno strumento mentre un altro parla si abbassa, come se fosse rumore. Per una canzone, spegnilo.
- Se qualcuno interrompe un altro e la sua prima lettera è molto debole, quella lettera si abbassa per qualche centesimo di secondo. La copre comunque la voce dell’altro.

### Cosa si può fare della registrazione

Dalla versione 1.13.0. Un ospite che viene a parlare in diretta magari non vuole restare per sempre in un podcast. **DJ e registrazioni > Consenso degli ospiti** glielo chiede prima. All'inizio è spento.

Accendi **Chiedi prima che entrino**, scegli cosa chiedere (rimandare in onda la registrazione, un podcast, video brevi) e premi **Salva**. Togli quello che non fai mai. Da quel momento chi apre il tuo invito legge un testo nella sua lingua e risponde sì o no a ogni domanda. Nessuna risposta è già scelta, e senza tutte le risposte non entra nessuno. Un no va bene: si entra lo stesso. Andare in diretta non è una domanda, perché entrano per quello, e il pulsante lo dice.

- **Il testo può essere il tuo**, in quante lingue vuoi. Chi legge in una lingua in cui non hai scritto niente trova il tuo testo in inglese, se c'è, o quello solito di OpenRegia. Il testo solito per ora è in inglese e in italiano.
- **Mentre sei in diretta**, il riquadro di ogni ospite dice a cosa ha detto no.
- **Prima di pubblicare**, la registrazione mostra chi ha detto no e a cosa: nell'elenco, nella finestra in cui la pubblichi, in **Monta dalle parole**, dove puoi togliere quello che dice, e in **Video brevi**. È un avviso: la scelta resta tua. Si ferma solo **Pubblica da sola ogni registrazione**, quando un ospite ha detto no al podcast o non gli è stato chiesto.
- **Al telefono** non c'è una pagina da leggere. Chi chiama entra, e risulta non ancora chiesto finché non glielo chiedi a voce e scrivi la risposta con **Scrivi la sua risposta**. Per chi è in studio di persona c'è **Scrivi una risposta**.

**Risposte** conserva chi ha risposto, quando, come, il testo che ha letto, le dirette in cui c'era, e le puntate e i video brevi che ne sono nati. **Scarica CSV** salva tutto in un file. Nessuno della radio può trasformare un no in un sì: può farlo solo l'ospite, rispondendo di nuovo.

**Se un ospite cambia idea.** Una volta dentro trova il link a una pagina tutta sua, dove può rileggere la risposta e ritirarla, tutta o in parte. Chi l'ha persa può scriverti, e la ritiri tu. La registrazione lo mostra subito, e se hai [il bot su Telegram](remote-control.md) ti avvisa. Quello che è già online resta lì finché non lo togli.

**Cosa resta**: il nome che ha scritto, l'ora, la lingua, il testo e le risposte. Nessun indirizzo, nessuna email e, per chi telefona, non il numero. Resta finché non lo cancelli, anche quando la registrazione non c'è più, perché la puntata può essere ancora fuori. Se qualcuno ti chiede di dimenticarlo, **Elimina** lo fa subito e per sempre, tranne che nelle copie dei tuoi [backup](backups.md), che se ne vanno insieme a loro.

Questo ti aiuta a chiedere e a ricordare. Non è un parere legale: il testo solito può non bastare per il tuo Paese o per quello che fai, e per i minori servono i genitori.

### Come viaggiano le voci

Dalla versione 1.10.0 ogni ospite ha una linea sola, con il tuo server, che passa voci e telecamere agli altri senza aprirle. Un ospite manda la sua voce una volta, quanti che siate, quindi sei ospiti chiedono a un telefono quanto uno. Il server usa la banda che occupano voci e telecamere, e quasi niente processore.

**Se un ospite cade, tiene il suo posto.** Torna da solo come la stessa persona, con lo stesso nome e lo stesso volume, e in onda se lo era. Chi non torna entro 25 secondi esce dalla chiamata.

La linea passa dalla porta 8000, con UDP o con TCP, quello che la rete lascia passare. Se non funziona, per esempio perché quella porta è chiusa, i browser si parlano direttamente, e se non riescono nemmeno così la voce passa nella connessione della pagina. Succede tutto da solo. In quest'ultimo caso arriva un po' più tardi, e la telecamera di quell'ospite resta spenta. Per dare alla linea il meglio, [apri la porta anche per UDP](going-live.md#da-obs-e-altri-programmi-video).

Se hai già un ponte come [coturn](https://github.com/coturn/coturn), scrivi il suo indirizzo in **Sistema > Impostazioni > Ospiti delle dirette**. I browser lo usano quando si parlano direttamente.

Per trovarsi, i browser chiedono a un server esterno il proprio indirizzo su internet. È quello di Cloudflare, se non ne scrivi un altro, o `none` per farne a meno. L'audio non ci passa.

## Telecamere

Se c'è una [diretta video](live-video.md) accesa, chi conduce può comparirci. Comincia il programma nello **Studio**, poi premi **Accendi la telecamera**.

- **Quando qualcuno parla**, la scelta di partenza, ti mostra mentre parli e torna alle copertine quando riprende la musica. Puoi scegliere anche **Sempre** o **Mai**.
- Gli ospiti accendono la loro telecamera dalla loro pagina. Sono nel video, con il nome, mentre sono in onda, anche se la tua telecamera è spenta.

### Dove vanno le telecamere

**Telecamere nel video**, nello **Studio**, mostra la diretta video come la vede la gente, anche prima di andare in onda. Guardala in **Orizzontale** o in **Verticale**, e scegli che cosa ci succede: adesso, nessuno parla, solo tu, tu e un ospite, tu e tre ospiti. Una sagoma prende il posto di chi non ha la telecamera accesa.

Poi scegli dove vanno:

- **In grande**, la scelta di partenza: le telecamere prendono tutta l'immagine, una accanto all'altra, e il titolo del brano resta in un angolo. In un video verticale prendono una fascia.
- **Al posto della copertina**: il resto del video resta com'è, con il titolo e il testo.
- **In un angolo**, piccole, in quello che scegli tu.
- **Dove le trascini tu**: sposta ognuna con il mouse o con un dito, e tira il suo angolo per ingrandirla. Dalla tastiera le frecce la spostano, più in fretta con Maiusc, e + e - ne cambiano la grandezza. Orizzontale e verticale si sistemano separatamente.

Tranne che **In grande**, scegli anche la forma: larga, quadrata o in piedi. Puoi cambiare tutto durante la diretta, e il video ti segue pochi secondi dopo. Il browser ricorda le tue scelte.

### Labbra, telefoni e banda

Sei nel video pochi secondi dopo aver acceso la telecamera. La voce e l'immagine arrivano al server per strade diverse, quindi all'inizio il ritardo è stimato. Poi OpenRegia ascolta la tua voce e mette a tempo labbra e suono: di' due parole all'inizio.

**Dal telefono** scegli tra la telecamera **Davanti** e quella **Dietro**, e conviene tenerlo in orizzontale, perché il video è largo. Un browser sul telefono apre una telecamera alla volta: per una seconda inquadratura aggiungi un altro telefono. Vedi [Più telecamere](cameras.md).

Anche due parole si vedono dalla prima all'ultima: il video è qualche secondo indietro rispetto a te, quindi la telecamera ci resta finché ha mostrato tutto quello che hai ripreso.

Le telecamere si vedono sulle piattaforme, nelle [chiamate Telegram](calls.md) con il video e sulla tua pagina. Se il video della pagina lo disegna il dispositivo di chi guarda, viaggia solo la telecamera, circa 2 Mbit/s a persona e solo mentre è accesa: 100 persone sono circa 200 Mbit/s. Il server la codifica una volta per tutti. I pochi browser che non riescono a mostrarla così guardano in quei minuti il video del tuo server.

## Se cade la connessione

Dalla versione 1.7.1 la diretta non finisce insieme alla linea. Lo **Studio** te lo dice e si ricollega da solo, per due minuti al massimo, con il titolo e l'orologio che avevi. Intanto chi ascolta sente la musica della stazione. Se la linea è troppo lenta per il suono, lo Studio ne dimezza la qualità invece di lasciare buchi.

La pagina deve restare aperta. Se si chiude, premi di nuovo **Vai in diretta**.

Se il tuo computer è collegato a due reti, la diretta può uscire da entrambe: vedi [Due reti insieme](two-networks.md).

## Dopo la diretta

Quando finisci, il brano che hai interrotto riprende da dov'era. Se preferisci un brano nuovo, spegni **Alla fine riprende il brano interrotto** nello **Studio**, prima o durante la diretta. La scelta normale della stazione, che vale anche per i DJ che usano un loro programma, è in **Audio > Dirette e ritardo > Quando finisce la diretta**.

Dopo dieci minuti di diretta parte comunque un brano nuovo: quello di prima non se lo ricorda più nessuno.

## La tua voce nello Studio

I pulsanti dei jingle, il suono della voce, i messaggi vocali degli ascoltatori e i turni dei DJ sono in [Lo studio](studio.md).

- La voce esce sempre al centro, anche da un microfono che riempie solo il lato sinistro, come quelli degli iPhone.
- **Porta da sola la mia voce al volume giusto** alza una voce che arriva troppo bassa. All'inizio è attiva su telefoni e tablet, che registrano molto piano, e spenta sui computer.
- Il titolo che scrivi prima di andare in diretta compare appena comincia il programma.
