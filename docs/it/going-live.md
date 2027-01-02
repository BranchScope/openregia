# Andare in diretta: OBS, il telefono, due conduttori e le telefonate

_Dalla versione 1.10.0._ Il microfono dello **Studio** è uno dei modi per andare in onda. Qui ci sono gli altri, e quello che ti aiuta mentre parli. È tutto sotto **Dirette** nel menu, e niente è acceso finché non lo usi.

## La scaletta e il gobbo

In **Scalette** scrivi che cosa succede nella puntata: parlato, brani, jingle, ospiti, pause, ognuno con la sua durata. La pagina somma i tempi e ti dice a che ora comincia ogni voce.

![Una scaletta con quattro voci e i loro tempi, e accanto la stessa scaletta sul telefono, che fa da gobbo con parole grandi e bianche su nero](../img/it/rundown.webp)

1. Premi **Nuova scaletta** e aggiungi la prima cosa che farai. Se è qualcosa da dire, scrivi anche il testo: OpenRegia ti dice quanto ci vuole a leggerlo.
2. Salva, poi inquadra con la fotocamera del telefono il codice di **Il gobbo sul telefono**. Il telefono mostra in grande il testo del punto in cui sei, e che cosa viene dopo.
3. Quando cominci premi **Inizia il programma**, dal telefono o dal computer. Da lì in poi ti dice se sei in orario, in anticipo o in ritardo.

- Il testo può scorrere da solo, più piano o più veloce, ed essere più grande o più piccolo. **A specchio** lo gira per i gobbi con il vetro.
- Se nella scaletta c'è un brano trovi **Mandalo dopo questo**, che lo mette in coda.
- Gli orari sono solo scritti accanto a ogni voce: niente parte da solo.
- Chi ha il link del gobbo vede quella scaletta e la fa andare avanti, e nient'altro. **Cambia il link** chiude quello vecchio.

## Dal telefono, con una linea che va e viene

Dal telefono vai in diretta come dal computer: dallo **Studio** se gestisci la stazione, da `tuo-dominio/stazione/dj` se sei un DJ. Sul telefono scegli **Tienila come app** e resta nella schermata Home, senza le barre del browser.

**La linea di questo dispositivo**, nel riquadro da cui vai in onda, dice quanta riserva ha chi ascolta quando la tua linea cade:

| Scelta | Quando |
|---|---|
| Stabile: chi ascolta ti sente subito | A casa, con il cavo o un buon Wi-Fi |
| Può cadere: 4 secondi di riserva | La scelta abituale sui telefoni |
| Cade spesso: 10 secondi di riserva | In treno, in mezzo alla folla |

Dalla versione 1.20.1 le tue prime parole escono circa 3 secondi prima. Nella nostra prova, con 3 secondi di riserva, si sono sentite dopo 4,6 secondi invece di 7,8.

Se la linea cade per meno della riserva, nessuno se ne accorge. Se cade più a lungo, la gente sente la musica della stazione e poi di nuovo te. Continua a parlare: il telefono tiene quello che dici e lo manda quando la linea torna, così **nella registrazione non manca niente**. Se chiudi la pagina troppo presto, la volta dopo ti dice che un pezzo di puntata è ancora su quel telefono, e **Manda quel che manca** lo spedisce.

La pagina deve restare davanti: i telefoni fermano il microfono di una pagina che lasci.

## Un DJ con il suo programma

BUTT, Mixxx e gli altri programmi per DJ si collegano con un nome utente e una password. In **DJ e registrazioni** premi **Nuovo DJ**: quando salvi, una finestra mostra che cosa va scritto nelle impostazioni del programma, e **Copia tutto** lo mette in un solo messaggio da mandare. Dopo lo ritrovi in **Come collegarsi**, senza la password, che nessuno può più leggere.

- Durante la diretta la pagina lo dice, e **Scollega** toglie il DJ dalla messa in onda.
- Se cancelli un DJ scegli se le sue registrazioni restano o se ne vanno anche loro. Quelle che restano tengono il suo nome.

## Da OBS e altri programmi video

La regia la fai in OBS, con le tue scene e le tue telecamere, e la stazione la manda ovunque: l'audio in radio, le immagini nella [diretta video](live-video.md). Nello **Studio** premi **Entra da OBS**: la finestra ti dà che cosa copiare, per tre modi di inviare.

| Modo | Dove in OBS | Quando |
|---|---|---|
| RTMP | Impostazioni, Dirette, servizio "Personalizzato", con server e chiave | Va ovunque: comincia da qui |
| SRT | Impostazioni, Dirette, servizio "Personalizzato", solo il server | Una linea che perde pezzi, come un telefono usato come modem |
| WHIP | Impostazioni, Dirette, servizio "WHIP", in OBS 30 o successivo | Il ritardo più breve, sotto il mezzo secondo |

- Sei in onda appena il programma comincia a inviare, e la diretta finisce quando smette.
- Ogni DJ ha una chiave sua, nella finestra del DJ e nella sua pagina dello studio, e va in onda con il suo nome. **Crea una nuova chiave** scollega chi ha quella vecchia.
- **L’immagine così com’è** toglie il nome di chi è in onda, se lo scrivi già in OBS.
- Audio e immagini restano insieme: nelle nostre prove erano a meno di un decimo di secondo l'uno dalle altre, in tutti e tre i modi.

Entrano tutti e tre dalla porta 8000, quella dell'ascolto diretto. A SRT serve aperta anche per **UDP**. WHIP, [ospiti](shows.md#ospiti-in-diretta) e telefonate ne fanno a meno, passando da TCP, ma con UDP reggono meglio una linea cattiva:

```
sudo ufw allow 8000/udp
```

Se il server è dietro un router, inoltra anche la porta 8000 UDP. Se ha un indirizzo interno e non riesce a riconoscere da solo quello pubblico, scrivilo nel file `.env` come `PUBLIC_IP=`, poi lancia `./openregia.sh restart`.

## Se il server si riavvia mentre vai in diretta

_Dalla versione 1.20.1._ Una diretta che comincia mentre OpenRegia si sta avviando, per esempio durante un [aggiornamento](upkeep.md#chi-ascolta-non-se-ne-accorge), non viene rifiutata e non sparisce.

- **Dal browser**, lascia aperta la pagina e continua a parlare: si ricollega da sola e manda quello che hai detto nel frattempo. Se la diretta viene interrotta prima che qualcuno l'abbia sentita, la trovi lo stesso nell'elenco, con la sua registrazione se la stazione registra le dirette.
- **Da un altro programma**, come BUTT, Mixxx oppure OBS, anche con RTMP, SRT e WHIP, chi si collega mentre la stazione si avvia la aspetta, fino a 40 secondi, e poi va in onda. Una diretta già in onda perde il collegamento quando il server si ferma: accendi la riconnessione automatica nel tuo programma, così torna da sola.

Resta meglio aggiornare quando nessuno è in diretta: finché non torni, la gente sente la [musica d'attesa](upkeep.md#la-musica-dattesa).

## Il tasto che ti salva

_Dalla versione 1.15.0._ La diretta esce con qualche secondo di ritardo. Se qualcuno dice quello che non doveva, premi il tasto: **tutto quello che nessuno ha ancora sentito viene buttato via**, e al suo posto parte un jingle o un po’ della tua musica. Quando finisce si torna a sentire te.

All’inizio è spento. Lo accendi per tutti in **Audio > Dirette e ritardo > Secondi di sicurezza**, da 5 a 20. Lì scegli anche **Cosa si sente al posto di quello che butti via**. Oppure lo sceglie ogni DJ per sé, nello **Studio**, con **Secondi di sicurezza** prima di andare in diretta. Può chiederne più della radio, non di meno.

Il tasto **Butta via quello che hai appena detto** si trova:

- nello **Studio**, nel riquadro rosso, per chi va in diretta dal browser. Ce l’ha anche chi siede accanto a chi conduce. Fa lo stesso il tasto `Canc` della tastiera, o `Backspace`, che sui Mac è quello per cancellare, e un pulsante di un controller MIDI, se gliene assegni uno;
- nello **Studio** e nella **Panoramica** di chi gestisce la radio, quando il DJ usa un altro programma;
- nella pagina dei DJ, `tuo-dominio/radio/dj`, con **Sono in diretta da un altro programma: mostrami il tasto**.

Accanto al tasto leggi quanti secondi si possono buttare via in quel momento.

**I secondi crescono mentre parli.** All’inizio il ritardo è quasi niente. OpenRegia fa durare il suono fino al 3% in più, senza cambiare le voci né le note, finché i secondi ci sono tutti: circa due minuti e tre quarti per 5 secondi, cinque e mezzo per 10. Dopo il tasto si fa prima, perché quello che dici mentre suona il jingle viene tenuto per dopo. Con un jingle lungo quanto i secondi di sicurezza, tornano quasi tutti subito. Per averli dall’inizio, vai in diretta e premi il tasto prima di dire qualcosa.

Quello che va insieme al suono ritarda con lui: i titoli, la telecamera, il conto alla rovescia del cantato nel video. Quello che butti via non c’è negli stream, non c’è nelle dirette video e non c’è nelle registrazioni della puntata. Nelle [voci una per una](#le-voci-una-per-una) al suo posto c’è silenzio.

**Da sapere**

- Può buttare via solo quello che dice l’indicatore. Se segna 3 secondi, quello che è stato detto 4 secondi fa è già uscito.
- **Gli ospiti, le telefonate e chi siede accanto a te sentono la puntata senza ritardo**, altrimenti non potreste parlarvi. Quindi sentono anche quello che butti via. Chi telefona deve abbassare la radio di casa: è indietro di qualche secondo.
- Da un altro programma viene buttato via anche quello che si dice nei due secondi dopo il tasto, perché non si sa con quanto ritardo arriva. Dal browser è preciso.
- Se quando lo premi la tua linea è caduta, l’ordine parte appena torna. Nel frattempo esce quello che era già arrivato.
- I titoli scritti dentro un suono Ogg non vengono letti finché la sicurezza è accesa. Quelli mandati nel modo solito funzionano.
- Il suono viene codificato una volta in più, a 320 kbit/s, prima di arrivare alla radio. Con 0 secondi non cambia niente, nemmeno un istante di ritardo.

## Una puntata registrata a pezzi

_Dalla versione 1.15.0._ Prepara una puntata senza farla in diretta, e **registra solo quando parli**. OpenRegia mette i brani in mezzo, li abbassa sotto la tua voce e manda in onda la puntata all’ora che scegli. Basta il telefono, dall’inizio alla fine.

Si trova in **Dirette > Puntate a pezzi**, per chi può usare lo Studio.

1. Premi **Nuova puntata** e dalle un titolo.
2. Premi **Aggiungi brani**, e mettili in ordine con le frecce.
3. Tra un brano e l’altro premi **Parla qui**. Prima di registrare puoi sentire come finisce il brano di prima e come inizia quello dopo. Poi premi **Inizia a registrare**, parla e ferma.
4. **Sentilo con i brani** ti fa sentire la tua voce con la musica attorno, come andrà in onda. Se non ti piace, premi **Rifallo**. Scegli anche quanti secondi inizi sopra la fine del brano di prima, e quanti secondi prima che tu finisca parte quello dopo.
5. In fondo scegli il giorno e l’ora in **Quando va in onda**, e premi **In onda a quell’ora**. Oppure premi **Metti solo insieme**, per ascoltarla prima tutta.

**Quello che hai registrato non si perde.** Mentre parli, il suono viene scritto sul dispositivo ogni secondo, e arriva al server appena ti fermi. Se la pagina si chiude, la batteria finisce o la linea cade, riapri la puntata sullo stesso dispositivo: quello che mancava parte da solo e torna al suo posto.

I brani vengono presi dalla tua musica così come sono, non da quello che sente il telefono, e la puntata è fatta a 320 kbit/s. La tua voce e i brani hanno lo stesso volume, e il silenzio prima e dopo le tue parole viene tolto. Due brani senza nessuno che parla in mezzo si incrociano come fanno di solito sulla radio.

**In onda ogni brano conta come un passaggio.** Chi ascolta legge il titolo di quello che sente. Lo storico, le statistiche e il resoconto per i diritti hanno ogni brano alla sua ora, e non un solo file di un’ora. Mentre parli, il titolo è quello della puntata. Nel palinsesto è una data a sé, con una playlist che ha il nome della puntata.

**Cosa sapere**

- Un’ora di puntata è stata messa insieme in 36 secondi sul nostro computer, e in 66 con un processore solo. Un server piccolo o occupato ci mette di più. Le puntate vengono messe insieme una alla volta, dopo tutto il resto: scegli un’ora non troppo vicina. Se per quell’ora la puntata non è pronta, non va in onda, e la pagina te lo dice.
- Parte entro mezzo minuto dalla sua ora, e interrompe il brano che sta suonando. Se in mezzo inizia una diretta, la puntata aspetta e poi riprende da lì.
- **Salta il brano** fa finire tutta la puntata, perché in onda è un file solo.
- Una modifica fatta dopo aver messo insieme la puntata non c’è finché non la metti insieme di nuovo. La pagina te lo dice.
- Chi non può cambiare il palinsesto può registrare e mettere insieme, e l’ora la sceglie qualcun altro. I DJ che hanno solo un nome e una password non possono usare questa pagina: serve un account.
- La stessa puntata può essere aperta sul telefono e sul computer, o da due persone: quello che cambia ognuno si mette insieme.
- Una puntata dura al massimo 6 ore, con al massimo 200 pezzi. Ogni registrazione dura al massimo 20 minuti.
- Il file resta nella tua musica, nella cartella `Recorded shows`. Se cancelli la puntata si cancellano le voci che hai registrato, non quel file.
- Quando fai una copia della radio, queste puntate non vengono copiate, come le registrazioni.

## Due conduttori con la stessa regia

Due persone in due città possono condurre la stessa puntata, con gli stessi piatti, jingle, volumi e ospiti.

1. Il primo va nello **Studio** e accende **Tieni libera una sedia per un altro conduttore**, sotto **Studio per due**.
2. Il secondo apre lo **Studio** dal suo computer e preme **Siediti accanto a chi conduce**.

Quello che preme uno succede sulla regia di tutti e due. Ognuno parla dal suo microfono, e tutti e due sentono la puntata. Al secondo serve un account che possa usare lo Studio. Se la sua linea cade, la puntata va avanti e può sedersi di nuovo.

## Titoli, immagini e il tuo schermo nel video

**Apri la regia video**, nello **Studio**, mette nella diretta video più delle telecamere:

- **Il tuo schermo**, o una sua finestra. Da computer lo fanno Chrome, Edge, Firefox e Safari, dal telefono no.
- **Immagini**, una alla volta: una copertina, una locandina, una foto dell'ospite.
- **Titoli**, con un nome e una seconda riga, per qualche secondo o finché non li togli.

Le telecamere possono restare piccole in un angolo, di fianco all'immagine, o nascoste. La finestra mostra come viene, e nessuno lo vede finché non vai in onda. Monta tutto il tuo browser: il server non fa niente di più che per una telecamera.

## Le voci una per una

Con **Audio > Dirette e ritardo > Registra anche ogni voce per conto suo** la registrazione arriva con un file in più per ogni voce: chi conduce e ogni ospite, tutti con lo stesso inizio. Li trovi in **DJ e registrazioni**, nel menu della registrazione (⋮), per mixare di nuovo la puntata con un programma come Audacity o Reaper. All'inizio è spento, perché occupa più spazio sul disco.

## Registrazioni che suonano bene da sole

_Dalla versione 1.11.0._ OpenRegia può pulire la registrazione di una diretta: meno fruscio ed eco, tutte le voci allo stesso volume, la musica più bassa sotto chi parla. Crea un secondo file, e la registrazione resta com'è.

- **Per una sola registrazione**: in **Stazione > DJ e registrazioni** apri il menu della registrazione (⋮), premi **Pulisci il suono**, poi **Pulisci**. Quando è pronta puoi passare da **Originale** a **Pulita** mentre suona.
- **Per tutte**: in **Stazione > Audio > Dirette e ritardo**, alla voce **Pulisci le registrazioni**. Scegli se la copia resta accanto all'originale o se viene usata al suo posto. All'inizio è spento.

Con **Usa la copia pulita** acceso, i podcast, i video brevi, il montaggio dalle parole e i download di quella pagina prendono la copia pulita. Una puntata già uscita tiene il suo file finché non premi **Mettila nella puntata**.

**Funziona molto meglio con le voci una per una.** Accendi **Registra anche ogni voce per conto suo**, qui sopra. Così ogni voce viene pulita a parte e rimessa al suo posto, e solo dove OpenRegia la sente anche nella registrazione. Nelle nostre prove niente di quello che era stato detto a microfono chiuso è uscito, ma è una stima fatta ascoltando: se è stato detto qualcosa di privato, controlla quel punto prima di pubblicare. Senza le voci separate OpenRegia ha solo la registrazione finita. Abbassa il rumore dietro al parlato e pareggia il volume, ma l'eco resta, e anche la musica sotto le voci.

| In una diretta creata per le prove | Prima | Dopo, con le voci | Dopo, dalla sola registrazione |
|---|---|---|---|
| Distanza tra la voce più forte e la più debole | 14 dB | 1 dB | 5 dB |
| Rumore nelle pause, rispetto alla voce | 30 dB più basso | 67 dB più basso | 38 dB più basso |
| Musica mentre qualcuno parla, rispetto a quando è sola | 10 dB più bassa | 20 dB più bassa | com'era |
| Volume dell'insieme | -19 LUFS | -16 LUFS | -16 LUFS |

**Quando lo fa**

- Una registrazione alla volta, con la priorità più bassa. Un'ora con due voci richiede circa cinque minuti di un core del processore, e due senza le voci separate.
- Mai mentre qualcuno è in diretta su questo server, o mentre il processore è occupato con altro. Si ferma dov'è e riprende più tardi. Dopo un riavvio del server ricomincia quella registrazione.
- Se puntate o automazioni aspettano la copia pulita, aspettano sei ore al massimo. Poi prendono la registrazione com'è.

**Buono a sapersi**

- Le voci qui sopra sono create da un computer. Con persone, microfoni e stanze vere il risultato cambia: ascolta prima di pubblicare.
- Un'eco forte si attenua, non sparisce. Le parole coperte da un rumore non tornano.
- Le registrazioni più lunghe di sei ore restano come sono.
- Mentre lavora serve spazio sul disco del server: circa 1,5 GB liberi per un'ora. Poi la copia occupa più o meno quanto la registrazione.

## Telefonate, sperimentali

> **È una beta.** È stata provata con un operatore telefonico finto, fatto per le prove, e non ancora con i veri operatori. Prima di dire un numero in onda, chiamalo tu. Se qualcosa non va, spegnila: il resto della trasmissione non dipende da lei. Se la provi, [raccontaci com'è andata](https://github.com/BranchScope/openregia/issues), con il nome dell'operatore.

Chi chiama il numero della stazione finisce tra gli ospiti. Sente la trasmissione e aspetta che tu prema **Manda in onda**, come tutti gli altri nella chiamata.

**Cosa ti serve**

- **Un numero VoIP.** Gli operatori telefonici li affittano al mese: chiedine uno con un "account SIP" o un "trunk SIP con registrazione". Il prezzo del numero e delle chiamate lo fanno loro.
- **La porta 8000 raggiungibile** dal browser di chi conduce, meglio se anche per UDP, come per OBS qui sopra: l'audio della telefonata passa da lì. Verso l'operatore non c'è niente da aprire, perché è il server a chiamarlo, come fa un telefono da tavolo.

**Come si accende**

1. Nello **Studio**, nel riquadro degli ospiti, premi **Linea telefonica**.
2. Copia quello che ti ha dato l'operatore: server, nome utente e password. UDP va bene quasi ovunque. Scegli TCP o TLS se te lo chiede l'operatore.
3. Accendi **Rispondi alle chiamate a questo numero** e aspetta **Il numero funziona**. Poi chiamalo.

**Buono a sapersi**

- Le chiamate ricevono risposta solo mentre qualcuno è nello Studio con la chiamata degli ospiti aperta. Altrimenti il numero è occupato.
- Ci stanno al massimo tre chiamate insieme. La quarta trova occupato.
- Vedi chi sta chiamando. **Blocca questo numero** lo manda via per sempre, e **Rifiuta chi nasconde il numero** fa lo stesso con chi non lo mostra.
- Un telefono suona come un telefono: il suo audio si ferma a 3,4 kHz.
- La password del numero è conservata [cifrata](encryption.md), e i numeri di chi chiama non vengono salvati, tranne quelli che blocchi.
