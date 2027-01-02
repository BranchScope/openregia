# Cosa possono fare gli ascoltatori

Oltre ad ascoltare, votare e chiedere un brano, chi apre la tua pagina pubblica può fare le cose di questa pagina. Ognuna ha il suo interruttore, quasi tutti in **Impostazioni > Cosa possono fare gli ascoltatori**. Sono arrivate con la versione 1.8.0, tranne le richieste, che ci sono sempre state.

![La pagina pubblica durante un quiz: la domanda, le tre scelte e il premio, sotto il lettore](../img/it/listeners.webp)

| Cosa | Dove si accende | All'inizio |
|---|---|---|
| [Richieste dei brani](#richieste-dei-brani) | Impostazioni | Spento |
| [Tornare indietro](#tornare-indietro) | Impostazioni | Spento |
| [Ascoltate insieme](#ascoltate-insieme) | Impostazioni | Spento |
| [Che canzone era?](#che-canzone-era) | Impostazioni | Acceso |
| [I miei brani](#i-miei-brani) | Impostazioni | Spento |
| [La stanza degli ascoltatori](#la-stanza-degli-ascoltatori) | Dirette > Stanza degli ascoltatori | Spento |
| [Eventi](shows.md#eventi) | Pubblico > Eventi | Quando ne aggiungi uno |
| [Dediche](#dediche) | Impostazioni, insieme alle richieste | Spento |
| [Classifica della settimana](#classifica-della-settimana) | Programmazione > Classifica della settimana | Spento |
| [Prova d'ascolto](#prova-dascolto) | Programmazione > Prova d'ascolto | Spento |
| [Quiz e premi](#quiz-e-premi) | Dirette > Quiz | Quando fai una domanda |

Il suono può andare anche sulle casse e sulla TV di casa, e su Alexa: [Casse, TV e Alexa](speakers.md).

## Richieste dei brani

Qualcuno vuole sentire una canzone? Con **Richiedere un brano** la cerca sulla tua pagina pubblica e la chiede, con il suo nome e due parole se vuole.

**Niente entra in coda da solo.** Dalla versione 1.9.1 ogni richiesta aspetta il tuo sì, in due posti: in **Dirette > Messaggi e richieste**, dove il numero accanto al nome della pagina ti dice che qualcuno ha chiesto qualcosa, e nello **Studio**, accanto alla console. **Approva** mette il brano in coda, **Rifiuta** butta via la richiesta. Una richiesta a cui nessuno risponde non va mai in onda, nemmeno dopo un riavvio.

**Attesa minima** è il tempo minimo tra la richiesta e il brano. **Non ripetere entro** rifiuta un brano appena passato. Ogni persona può avere una sola richiesta in attesa: se nessuno le risponde, dopo un giorno può chiedere di nuovo.

## Tornare indietro

Qualcuno arriva a metà di un'intervista, o vuole risentire un brano. Con **Tornare indietro durante l'ascolto** il lettore mostra una linea con gli ultimi minuti: basta trascinarla, o premere il titolo di un brano, e il suono riparte da lì. **Torna in diretta** riporta al presente.

Scegli tu di quanto si può tornare indietro, fino a un'ora. Il suono resta sul tuo server solo per quel tempo, poi viene sovrascritto: mezz'ora occupa circa 45 MB. Chi ascolta il passato conta come ascoltatore, come tutti gli altri.

All'inizio è spento, e per un motivo: le solite licenze musicali di una web radio valgono per l'ascolto in diretta, e tornare indietro potrebbe non essere compreso. Chiedi alla tua società di gestione prima di accenderlo. Una radio dove si parla soltanto non ha questo problema.

## Ascoltate insieme

_Dalla versione 1.14.0._ Il telefono in cucina, il computer e la TV suonano lo stesso istante, senza eco. Oppure due amici lontani sentono la stessa nota nello stesso momento mentre parlano al telefono.

Si accende in **Impostazioni > Cosa possono fare gli ascoltatori > Ascoltate insieme**. Serve la qualità automatica, in **Audio**, che all'inizio è accesa. Nella pagina pubblica compare il pulsante **Ascoltate insieme**. Chi lo preme trova un pulsante play, un codice QR, un link e un codice di sei segni: tutti i dispositivi che aprono lo stesso link, o scrivono lo stesso codice, suonano insieme. Nessuno deve registrarsi.

- Si sente circa sette secondi dopo il momento in diretta, un po' di più se uno dei dispositivi ha la rete lenta: tutti aspettano il più lento, fino a venti secondi.
- Misurato con due Chromium e un Firefox su tre linee diverse (buona; 1% dei pacchetti persi; 2% persi, 90 ms e 1,5 Mbit/s): i due Chromium erano entro 4 ms, Firefox entro 20 ms. Sotto i 30 ms nessuno sente l'eco.
- Casse senza filo, TV e soundbar spesso suonano più tardi di quanto dicono, anche di un quinto di secondo, e nessuna pagina può saperlo. **Senti ancora un'eco?** sposta quel dispositivo di 10 ms alla volta, e se lo ricorda.
- Su una rete mobile l'andata può essere più lenta del ritorno: due dispositivi su reti diverse possono allora essere distanti qualche decina di ms.
- Su iPhone e iPad la pagina deve restare aperta e lo schermo acceso: la pagina chiede al telefono di tenerlo acceso. Quando lo schermo si spegne, o passi a un'altra app, l'audio può fermarsi. Non l'abbiamo provato su un iPhone vero. Il solito pulsante play continua anche a schermo spento, come sempre.
- Dalla pagina non va a una cassa con Chromecast o AirPlay: quelle suonano quando vogliono loro.
- Fino a 100 dispositivi per ogni link. Ognuno conta come un ascoltatore, come con la qualità automatica.

## Che canzone era?

Sotto gli ultimi brani della pagina pubblica c'è un link, **Che canzone era?**. Apre una pagina per ogni giorno con tutto quello che è andato in onda e quando, e una casella dove si scrive come si parla:

- `ieri verso le tre`, `sabato alle nove e mezza`, `un'ora fa`, `29 dicembre alle 21:30`: la pagina si apre in quel momento e segna il brano.
- tutto il resto viene cercato fra titoli e artisti degli ultimi tre mesi.

Capisce la lingua della pagina. Da qui non si può riascoltare niente: è solo un elenco.

## I miei brani

Dalla versione 1.13.0. Con **I miei brani**, in **Impostazioni > Cosa possono fare gli ascoltatori**, compare un cuore accanto al brano in onda, agli ultimi brani e nella pagina di ogni giorno. Chi lo preme ritrova quel brano in **I miei brani**, anche un mese dopo, senza iscriversi. Il link è sotto gli ultimi brani e in fondo alla pagina.

- **Su un altro dispositivo**: nella lista, **Mostra il link privato** dà un indirizzo e un quadrato da inquadrare con il telefono. Chi ha il link vede la lista e può cambiarla, quindi non è da condividere. Se l'altro dispositivo ha già una lista, le due si possono unire.
- **Cosa resta**: il browser ricorda la lista e la sua chiave. Il tuo server tiene i brani e il giorno in cui ognuno è stato scelto, e della chiave solo un'impronta. Non ci sono nome, email o indirizzo della connessione, quindi né tu né altri potete sapere di chi è una lista.
- **Per quanto tempo**: finché la persona non preme **Cancella i miei brani**, che toglie la lista da ogni dispositivo e dai tuoi numeri. Una lista che nessuno apre per due anni si cancella da sola.
- Chi svuota i dati del browser, senza avere il link da un'altra parte, perde la lista: nessuno può ridargliela, perché nessuno sa di chi era.

Un cuore non è un voto: non cambia niente di quello che va in onda, a meno che tu non [ne faccia una playlist](statistics.md#cuori).

### Il loro anno

Dalla versione 1.19.0. A dicembre e a gennaio **I miei brani** racconta a ciascuno il suo anno con la tua stazione: le canzoni che ha tenuto, il suo artista, il mese con più cuori, il primo, e per quanto tempo ha ascoltato, a che ora e in quante notti. Si apre con **Guarda il tuo anno**, e in fondo c'è un'immagine da condividere. Nel resto dell'anno lo apre un link in fondo alla [storia dell'anno](statistics.md#la-storia-dellanno), quando pubblichi la tua.

- I cuori vengono dalla sua lista. Il tempo di ascolto lo conta **il suo browser**, solo mentre la radio suona e solo se tiene una lista. Quel conto non arriva mai al tuo server, e tu non puoi vederlo.
- Conta minuto per minuto, da quando la persona ha una lista e la tua stazione ha questa versione. Ogni dispositivo conta per sé, e chi ascolta da un'app o da una cassa non viene contato.
- **Dimentica quanto ho ascoltato** cancella il conto, e lo fa anche **Cancella i miei brani**. L'[informativa sulla privacy](privacy.md) dice tutto questo da sola.

## La stanza degli ascoltatori

Dalla versione 1.13.0. Una chat accanto al player: sul computer resta di fianco alla pagina, sul telefono un pulsante la apre sopra la pagina mentre la radio continua. La accendi in **Dirette > Stanza degli ascoltatori**, con **Accendi la stanza degli ascoltatori**.

**Niente appare senza il tuo sì.** Ogni messaggio aspetta in **Dirette > Stanza degli ascoltatori**, e nello **Studio** accanto alla console, con due pulsanti: **Fallo passare** e **Rifiuta**. Chi l'ha scritto vede che è in attesa, e viene avvisato se lo rifiuti. Il numero accanto al nome della pagina dice quanti aspettano.

Se preferisci, **Quando appare un messaggio** può essere **Subito**. In quel caso assicurati che ci sia qualcuno: la pagina elenca chi può tenere in ordine.

### Chi tiene in ordine

Tenere in ordine è un permesso a sé, **Tenere in ordine la stanza degli ascoltatori**, in **Sistema > Utenti e ruoli**. Chi ha solo quello vede la stanza e nient'altro del pannello di controllo, quindi puoi darlo a un ascoltatore di cui ti fidi. Gli amministratori ce l'hanno già; a tutti gli altri devi darlo tu, anche ai responsabili della radio.

**Aprila da sola** mostra solo la stanza, con pulsanti grandi: sul telefono, aggiungi quella pagina alla schermata principale. Accanto a ogni messaggio un menu permette di:

- **zittire** chi l'ha scritto per dieci minuti, un'ora o un giorno: la persona sa quanto deve aspettare;
- **allontanare** la persona per un giorno, un mese o un anno: tutto quello che ha scritto sparisce. Se torna con un altro soprannome dalla stessa connessione, i suoi messaggi aspettano un sì anche in una stanza libera, e tu lo sai. Non viene chiusa fuori subito, perché una scuola intera o un intero operatore telefonico possono avere una connessione sola.

Sopra i messaggi ci sono **Ferma la stanza**, quando non può più scrivere nessuno tranne te, l'attesa tra due messaggi della stessa persona, e **Svuota la stanza**. Quello che scrivi tu appare subito, a nome della radio o tuo, con un'etichetta che nessun altro può avere.

### Cosa viene accettato

- **Soprannomi**: nessuno può prendere il nome della radio o di uno dei tuoi DJ, nemmeno scritto con altre lettere che sembrano uguali, né uno che sta usando qualcun altro.
- **I link** vengono rifiutati, a meno che tu non accenda **I messaggi possono avere link**.
- **Parole mai accettate**: una per riga. Un asterisco alla fine vale per tutto quello che comincia così. Lettere staccate, ripetute o cambiate con un numero non bastano ad aggirarla. Non può conoscere ogni trucco, quindi non prende il posto di una persona.
- Un messaggio ha al massimo 300 lettere. Della stessa persona possono aspettare un sì al massimo cinque messaggi.

### Cosa resta, e per quanto

Non c'è nessun account. Il tuo server tiene il soprannome, i messaggi e due impronte, una di una chiave che conosce solo quel browser e una della sua connessione, che serve a riconoscere chi è stato allontanato. L'indirizzo vero e proprio non viene mai tenuto.

**I messaggi si cancellano dopo** il tempo che scegli, da un'ora a 30 giorni, 24 ore all'inizio. Alla fine escono dalla pagina, ed entro dieci minuti anche dal database, insieme al soprannome di chi non ha più scritto. Non sono nei [backup](backups.md). Un allontanamento resta finché non finisce il suo tempo.

Ogni persona può cancellare un suo messaggio, o tutto con **Cancella quello che ho scritto**, anche quando la stanza è spenta.

Mille persone con la pagina aperta e dieci messaggi al secondo occupano circa il 6% di un core del processore e 35 MB di memoria in più rispetto alla sola radio, e il suono arriva come prima: l'abbiamo misurato. Un messaggio è sulla pagina di tutti entro un secondo.

## Dediche

Chi chiede un brano può aggiungere due parole. Con **Dediche per tutti** le possono leggere tutti mentre quel brano è in onda: in cima alla pagina pubblica e nel [video in diretta](live-video.md), con il nome di chi le ha scritte.

**Non compare niente senza il tuo sì.** Ognuna aspetta in **Dirette > Messaggi e richieste** e nello **Studio**, con due pulsanti: **Falla leggere a tutti** e **Tienila privata**. Senza una risposta resta privata. Il modulo avvisa che quelle parole possono diventare pubbliche.

## Classifica della settimana

Voti, richieste e passaggi di sette giorni diventano una classifica, in **Programmazione > Classifica della settimana**. Accendila, scegli quanti brani e quando si chiude. Decidi tu quanti punti valgono un voto, una richiesta e un passaggio: all'inizio 3, 3 e 1. Con i passaggi a 0 decidono solo le persone, e un brano che passi spesso non ci guadagna niente.

- **Nella pagina**: l'ultima classifica, con chi sale, chi scende e chi è nuovo. **Come sta andando** la vedi solo tu.
- **In onda**: con **Mandala in onda come un programma** la classifica parte appena si chiude, dall'ultimo posto al primo. Se c'è un DJ in diretta aspetta fino a due ore, poi rinuncia. Dopo riprende la musica di sempre.
- **Con una voce**: una voce sintetica può presentare ogni brano e dire dov'era la settimana prima. Servono le voci, che si accendono in **Programmazione > Annunci**.

Una persona ha un voto per ogni brano, anche se preme il pulsante più volte.

## Prova d'ascolto

Dalla versione 1.12.0, prima che un brano entri in rotazione puoi chiedere alla gente che cosa ne pensa. Ne sente dieci secondi sulla tua pagina pubblica e preme **Mi piace** o **Non mi piace**. Tu vedi i numeri, e decidi.

1. Apri **Programmazione > Prova d'ascolto** e premi **Scegli i brani**. Al massimo 10 insieme.
2. OpenRegia ascolta tutto il brano e prende dieci secondi dal ritornello: il pezzo che torna con la stessa voce e le stesse parole. Se ci sono i testi a tempo, usa anche quelli. Può sbagliare, soprattutto con una canzone senza ritornello. Ascolta i dieci secondi, e scegline altri con **Cambia i dieci secondi**, nel menu del brano. Lì **Trova il ritornello** lo cerca di nuovo. Prima della versione 1.14.1 i dieci secondi partivano da dove comincia il canto.
3. Accendi **Mostra la prova sulla pagina pubblica**.
4. Quando hai visto abbastanza, premi **Mettilo in una playlist** o **Lascialo fuori**.

Finché un brano è in questa pagina suona solo dove lo metti tu: le playlist che si riempiono da sole, da una cartella o con delle regole, lo lasciano fuori. Se lo elimini dalla pagina, lo riprendono.

**Come leggere i voti.** Con meno di 10 voti la pagina dice che sono troppo pochi. Da lì in su dice che cosa pensa la maggioranza solo quando la differenza è abbastanza grande da non essere un caso, 95 volte su 100. Altrimenti dice che è troppo in bilico. Ricorda chi vota: chi visita la tua pagina e ha voglia di rispondere, non tutti i tuoi ascoltatori.

- **Dieci secondi, e niente di più**: la pagina riceve un file a parte con solo quei dieci secondi. Il brano intero non ha nessun indirizzo pubblico, e il file non dice da dove viene.
- **Un voto a testa**: per ogni brano, un voto da ogni connessione a internet, che si può cambiare. Chi è sulla stessa connessione, come in un ufficio, conta per uno. OpenRegia non chiede nomi, e tiene i singoli voti per 30 giorni dopo la fine di una prova, con un codice al posto dell'indirizzo da cui arrivano.
- Sulla pagina pubblica nessuno vede i numeri, così i primi voti non influenzano gli altri.
- Se la radio stava suonando, riparte dopo i dieci secondi.

## Quiz e premi

Prepara le domande in **Dirette > Quiz**, poi falle con un pulsante da lì o dallo **Studio**. La domanda compare nella pagina pubblica e torna ogni minuto nel video in diretta.

1. **Come si risponde**: scegliendo fra due, tre o quattro risposte, oppure scrivendo. Accenti, maiuscole e piccoli errori sono perdonati: `beatels` va bene, `1968` al posto di `1969` no.
2. **Chi vince**: il primo che indovina, o un nome estratto fra le risposte giuste. L'estrazione usa i numeri casuali fatti per la sicurezza: nessuno può prevederla.
3. **Da dove**: dalla pagina e, se vuoi, anche dai [commenti delle tue dirette](live-video.md#commenti-delle-dirette). Lì un commento con la risposta giusta partecipa da solo.

Quando si chiude, chi ha vinto compare nella pagina e nel video. Se non si fa vivo, premi **Estrai un altro nome**: chi ha già vinto resta fuori.

**Privacy.** Ognuno risponde una volta sola. Il telefono o l'email si chiedono solo se vuoi, solo nella pagina, e li vedi soltanto tu. Nomi e contatti vengono eliminati 30 giorni dopo la chiusura del quiz.

**La legge.** In molti paesi dare premi a chi indovina o viene estratto è un concorso a premi, con le sue regole, anche se il premio è piccolo. In Italia di solito serve una comunicazione al ministero. OpenRegia queste regole non le conosce: informati prima.

## Nel tuo sito WordPress

_Dalla versione 1.16.0._ Se il tuo sito è fatto con WordPress, la stazione entra nelle sue pagine senza copiare codice.

1. In **Stazione > Pagina pubblica**, sotto **Sul tuo sito**, apri **Il tuo sito è fatto con WordPress?** e premi **Scarica il plugin**.
2. In WordPress, carica il file in Plugin > Aggiungi plugin > Carica plugin, e attivalo.
3. In WordPress, in Impostazioni > OpenRegia, scrivi l'indirizzo della pagina pubblica della tua stazione. Viene chiesto una volta sola, e ti dice subito se la stazione è stata trovata.
4. Modifica una pagina, premi + e cerca OpenRegia. Un menu sul blocco sceglie che cosa mostra: il lettore, il lettore come barra sottile, il palinsesto della settimana, i podcast, la classifica settimanale, gli eventi, gli ultimi brani o le richieste di brani.

Ogni pezzo prende il colore della stazione, la lingua del sito e l'altezza che gli serve. Un podcast si apre al suo posto, e le puntate si ascoltano senza lasciare la pagina. Gli altri link aprono la pagina della stazione in una nuova scheda.

Con un tema vecchio, o un altro editor, scrivi `[openregia show="player"]` dove la vuoi. Le altre parole sono `bar`, `schedule`, `podcasts`, `chart`, `events`, `history` e `requests`. L'elenco completo è nella pagina delle impostazioni in WordPress.

Senza WordPress, gli stessi pezzi sono in **Sul tuo sito**, con il codice da copiare.

Buono a sapersi:

- Servono WordPress 6.9 o successivo e PHP 8.1 o successivo.
- La pagina pubblica della stazione deve essere accesa.
- Se il tuo sito ha il lucchetto (HTTPS), deve averlo anche l'indirizzo della stazione: altrimenti i browser non la mostrano. Il plugin te lo dice.
- Se hai acceso **Solo sui siti che scelgo**, aggiungi il tuo sito all'elenco. Il plugin ti dice anche questo.
- Il browser di chi visita la pagina si collega alla tua stazione, e a nessun altro. WordPress non conserva niente di queste persone.
- Il plugin non si aggiorna da solo: scarica quello nuovo e caricalo nello stesso modo.
- Se il lettore suona e si passa a un'altra pagina del tuo sito, il suono si ferma. Le pagine di WordPress funzionano così.
- Senza HTTPS un browser tiene aperti pochi collegamenti alla volta: nella stessa pagina non mettere più di quattro lettori o elenchi degli ultimi brani.

## Sui siti degli altri

_Dalla versione 1.14.0._ Una stazione si può mettere in qualsiasi pagina: con il player che trovi in **Stazione > Pagina pubblica**, sotto **Sul tuo sito**, o con l'indirizzo del flusso. Spesso è proprio quello che vuoi. Se invece qualcuno riempie il suo sito con la tua stazione, puoi scegliere chi può farlo.

In **Stazione > Impostazioni**, sotto **Sui siti degli altri**, accendi **Solo sui siti che scelgo**:

- **Siti che possono**, uno per riga. `example.com` comprende `www.example.com` e tutto quello che c'è sotto. Questo server e il sito scritto nelle impostazioni della stazione possono sempre.
- **Anche i siti che elencano le radio** lascia funzionare TuneIn, Radio Garden e gli altri elenchi più conosciuti. È acceso fin dall'inizio.
- **Che cosa si sente sugli altri**: un testo letto da una voce sintetica, o una registrazione della tua libreria. Si ripete in continuazione, e al posto del tuo player c'è un link alla tua pagina. Ti costa poco: 32 kbit/s, mentre un ascoltatore di solito ne prende 128 o più, per non più di 10 minuti, a 200 persone alla volta.
- **Siti dove si è sentito l'invito** mostra quali erano, dall'ultimo avvio. Se uno è un amico, premi **Fai entrare** e salva.

App, radio, altoparlanti, automobili, Chromecast e programmi come VLC continuano come prima. Lo stesso vale per le altre radio che ti ritrasmettono.

Che cosa non può fare:

- Si fida del browser, che dice da quale pagina arriva. Una pagina può chiedere al browser di non dirlo: in quel caso il flusso lì si sente. Il tuo player invece no, perché l'elenco lo controlla il browser stesso.
- Chi prende il flusso con un suo programma, e lo rimanda in onda dal suo server, sembra un ascoltatore come gli altri. Se scopri qual è il suo indirizzo, bloccalo in **Chi può ascoltare**.
- Alcuni servizi per fare siti mostrano quello che inserisci dentro una pagina con un altro nome. Se sul sito di un amico si sente l'invito, cerca nell'elenco il nome da far entrare.
- Nei pochi secondi di un aggiornamento, o di un riavvio, non si controlla nessuno.

## Farsi trovare

_Dalla versione 1.20.0._

La gente cerca una radio in un'app o in auto, e quelle prendono le loro liste da pochi elenchi. **Pubblico > Farsi trovare** dice che cosa chiede ognuno, con le tue risposte pronte da copiare. OpenRegia non manda niente da sola: apri il loro modulo, incolli le risposte e lo mandi tu.

**Le tue risposte.** Scrivi una volta la città, il Paese, le lingue e i generi. Il nome e il sito vengono dalle impostazioni della stazione, il logo dalla pagina pubblica.

**Gli elenchi** sono Radio Browser, TuneIn, Radio Garden, Streema con Simple Radio, myTuner, radio.net e iHeartRadio. Per ognuno trovi l'indirizzo del modulo, che cosa vuole, e il logo già nelle misure che chiede. Quando l'hai mandato, premi **L'ho mandato** e il giorno resta lì. Apple Music, Siri, Google e Android Auto non hanno un modulo: la pagina dice da dove prendono le stazioni.

**Quello che hanno è giusto?** Radio Browser è aperto a tutti, e lo leggono molte app. Premi **Cerca in Radio Browser**: OpenRegia cerca lì il nome che hai scritto, e ti dice se l'indirizzo dello stream, il nome, il logo o il sito è vecchio. È una sola richiesta, fatta quando premi il pulsante, ed esce solo il nome.

Lì nessuno può modificare una stazione a mano. Con **Lascia che gli elenchi si correggano da soli** il tuo stream dice anche il suo indirizzo principale, il logo, il Paese e le lingue, nel modo in cui li legge Radio Browser quando controlla le stazioni: li mette al posto di quello che ha. Se l'indirizzo che conosce non funziona più non può sentirti: aggiungi di nuovo la stazione.

**Nelle auto.** Un'autoradio parte da quello che sente in FM o in DAB. Se la tua stazione è solo su internet, non la trova da sola: in auto ti ascoltano con un'app degli elenchi, o con la tua pagina aperta sul telefono.

- **Il nome e i titoli** sono già nel tuo stream, e la tua pagina dà al telefono il titolo e la copertina. Con il Bluetooth molte auto li mostrano.
- **Il file per le autoradio** ha il nome, il logo e gli indirizzi della stazione, come chiedono RadioDNS e ETSI TS 102 818. Accendilo se sei anche in FM o in DAB, e scrivi i codici delle tue frequenze: la pagina ti dà i nomi che cercano le auto, e i record da aggiungere al tuo dominio. Registrarsi su radiodns.org non costa niente.
- **La tua pagina pubblica** dice ai motori di ricerca il nome, il logo, le lingue, i generi e il brano in onda.

Da sapere:

- **Carica un logo grande.** TuneIn vuole 1200 × 1200 pixel. I loghi caricati prima della versione 1.20.0 sono stati tenuti al massimo a 600: ricarica il tuo.
- **Gli elenchi vogliono MP3 o AAC.** La pagina dà l'indirizzo del primo stream in uno di questi due formati.
- **Abbiamo guardato che cosa chiedono il 2 gennaio 2027.** Non siamo riusciti ad aprire le pagine di radio.net e iHeartRadio, quindi per quei due trovi le risposte che vogliono gli altri.
- **Il file per le auto non è stato provato in una vera auto**, solo confrontato con le regole del suo formato.

## Facile da leggere

_Dalla versione 1.19.0._ Chi vede poco, è dislessico o è infastidito da quello che si muove può avere le pagine fatte per sé: lettere più grandi, contrasto forte, un carattere fatto per essere letto, niente che si muove.

- **Nella pagina pubblica**: **Facile da leggere** è in fondo, accanto alla lingua e al tema. Chi usa la tastiera lo trova prima di tutto il resto, con la prima pressione di Tab. Lo ricorda il browser, per ogni pagina della tua radio.
- **Nel gestionale**: **Il mio account > Profilo**, sotto **Lingua e aspetto**. Lo ricorda il tuo account, su ogni dispositivo da cui accedi. È anche in fondo alla pagina di accesso.

| Scelta | Che cosa fa |
|---|---|
| **Grandezza del testo** | 125% o 150%, e tutto quello che sta intorno alle parole cresce con loro. Nel gestionale si aggiunge alla grandezza del gestionale |
| **Carattere** | [Atkinson Hyperlegible](https://www.brailleinstitute.org/freefont/), del Braille Institute, per chi vede poco, o [OpenDyslexic](https://opendyslexic.org) per chi è dislessico. Le parole tutte maiuscole sono scritte in minuscolo |
| **Contrasto forte** | Nero su bianco, o bianco su nero con il tema scuro. Bordi, link e quello che è scelto si vedono bene |
| **Meno movimento** | Niente scorre, lampeggia o gira |

### Che cosa sapere

- Con il contrasto forte la pagina lascia da parte il tema, i colori e il CSS della radio, e tiene le sue parti nell’ordine che hai scelto. Il tuo codice per la pagina pubblica continua a funzionare.
- I caratteri sono liberi, con la SIL Open Font License. Stanno sul tuo server, e li scarica solo chi ne sceglie uno: da 20 a 65 KB circa.
- Atkinson Hyperlegible non ha le lettere cirilliche, quindi non è proposto in russo e in ucraino. In giapponese e in cinese non è proposto nessuno dei due.
- Chi ha già chiesto meno movimento al suo dispositivo lo ha senza scegliere niente.
- Il player su [altri siti](#sui-siti-degli-altri) non sa che cosa è stato scelto nella tua pagina: i browser tengono separate le due cose.
- Le immagini e il video non cambiano.
