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

## Trova un'impostazione

_Dalla versione 1.15.0._ Le impostazioni sono centinaia. Invece di girare per le pagine, scrivi che cosa cerchi in **Cerca**, in cima al menu (**Trova un'impostazione** fino alla versione 1.18.0). Al computer Ctrl+K la apre da qualsiasi pagina, e anche `/` quando non stai scrivendo.

1. Scrivi una o due parole: `volume`, `logo`, `password`. I piccoli errori di battitura vanno bene, e anche il nome in inglese.
2. Sotto ogni risultato c'è il percorso per arrivarci, per esempio **Stazione > Impostazioni > Chi può ascoltare**.
3. Premilo: si apre la pagina, con la finestra o la sezione in cui si trova, e l'impostazione si illumina per due secondi.

Trova anche le pagine, e solo quello che il tuo account può aprire. Da una stazione cerca anche nelle impostazioni del server: il percorso comincia con **Sistema**.

- Alcune impostazioni compaiono solo dopo averne accesa un'altra. In quel caso si illumina quella da accendere, e una riga lo dice.
- Quello che riguarda una cosa sola, come una playlist o una puntata, è dentro quella cosa: si illumina l'elenco in cui si trova.
- L'indirizzo della pagina porta a quell'impostazione. Copialo per mostrare a qualcuno dov'è.

## Cosa sta facendo il server

**Sistema > Stato del server**, dalla versione 1.8.0, non mostra solo quanto è pieno il server:

- **Chi sta usando il processore**: il mix della programmazione, la diretta video, il suono codificato per chi ascolta, i lavori che possono aspettare e tutto il resto della macchina.
- **Com'è andato il server** nell'ultimo giorno o negli ultimi sette: processore, memoria, fotogrammi persi della diretta video e buchi nel suono. Si conta un buco quando il suono di una stazione si ferma per un secondo o più.
- **Preso dal fornitore**: su un server in affitto il processore è spesso condiviso con altri clienti. Quando serve a loro, il tuo aspetta, e il suono o una diretta possono fermarsi per un attimo anche se il server sembra quasi fermo.

Quando qualcosa sta per farsi sentire, in cima alla pagina compare un avviso, che arriva anche sul [telecomando di Telegram](remote-control.md), se lo usi: processore sopra il 90% per cinque minuti, memoria sopra il 93%, più di dieci secondi di video persi in cinque minuti, tre buchi nel suono in dieci minuti, più del 10% del processore preso dal fornitore, disco quasi pieno, un archivio delle registrazioni che non risponde da cinque minuti. Quando il suono si ferma, dalla versione 1.10.3 l'avviso dice anche perché, se il server lo sa: il disco non ha risposto, o il processore aveva troppo da fare. Ogni avviso arriva una volta sola, e di nuovo solo se il problema torna dopo un quarto d'ora di calma.

OpenRegia guarda ogni dieci secondi e scrive una riga ogni cinque minuti. Le conserva per sette giorni.

### Quanti ascoltatori regge

_Dalla versione 1.11.0._ **Sistema > Stato del server > Quanti ascoltatori regge > Provalo.** OpenRegia finge 100 ascoltatori, poi 250, 500, 1.000 e così via fino a 4.000 (2.000 con la qualità automatica). Entrano da dove entrano quelli veri e ricevono lo stesso suono allo stesso ritmo, prima con una connessione a testa e poi, se è accesa, con la qualità automatica. In due-quattro minuti ti dice qualcosa come "Circa 2.300 persone a 128 kbit/s. La prima a cedere è la rete", con i numeri per ogni qualità.

- **Quelli finti non sono persone.** Non entrano nelle statistiche, nel conto di chi ascolta, nei limiti o nelle automazioni. Nessun altro può farsi passare per uno di loro.
- **Chi ascolta davvero viene prima.** Smette di salire quando il processore arriva al 75%, quando la memoria sta per finire o quando il suono arriva tardi a qualcuno. Non parte durante una diretta, e se ne comincia una si ferma. Il pulsante **Ferma** manda via tutti subito.
- **La rete è calcolata, non provata**: dentro il server la linea verso internet non viene usata. Scrivi la **Velocità in uscita del server**, in Mbit/s. Per un server in affitto è nella pagina dell'offerta, dove 1 Gbit/s è 1000; a casa è l'upload di un test di velocità. Non c'è un pulsante per misurarla, perché servirebbe il server di qualcun altro. OpenRegia conta sul 90%, toglie quello che già esce per altro e aggiunge al suono il 6% per i pacchetti che lo portano.
- **Il disco** non rilegge per ogni ascoltatore: tutti ricevono lo stesso suono dalla memoria. Viene misurato lo stesso, e se da te non è così la pagina lo dice.

È una stima. Oltre il numero provato dà per scontato che ogni ascoltatore costi quanto quelli di prima, e non dice mai più di dieci volte quel numero. Un video in diretta, una programmazione più pesante o la linea del fornitore in una sera affollata possono abbassarla, quindi tieniti ben sotto. Se intanto il server fa altro, la pagina avverte che il numero del processore è meno sicuro: riprova quando è tranquillo. L'ultimo risultato resta lì con la sua data.

### Prova d'emergenza

_Dalla versione 1.17.0._ **Sistema > Stato del server > Prova d'emergenza > Avvia la prova.** Scopri che cosa sentirebbe chi ascolta se si rompesse qualcosa, prima che succeda. OpenRegia fa una piccola copia di una stazione, con pezzi di otto suoi brani, e tre finti ascoltatori. Lì rompe quattro cose, una alla volta:

| Che cosa si rompe | Come |
| --- | --- |
| Il motore audio | viene chiuso senza una parola, come quando si blocca |
| Il database | non risponde per un minuto |
| Il disco | per un minuto non si può scrivere nemmeno un byte, e il database si ferma con lui |
| L'archivio della musica | la linea cade per quasi due minuti, con solo tre brani [tenuti pronti](storage.md) sul server. Solo se la musica è su un [archivio esterno](storage.md) |

Per ognuna la pagina dice quanti secondi di silenzio si sono sentiti, quanti sono stati scollegati, quanto ci ha messo a tornare a posto, se manca qualche brano dalla cronologia, e che cosa fare se succede davvero.

**La tua stazione va avanti come sempre.** La copia ha un suo database con un utente che non può vedere altro, una sua cartella, e indirizzi che esistono solo dentro il server. Nessuno le dice dove sono quelli veri. Il disco vero non viene riempito, e il database vero non viene fermato: sono solo i programmi della copia a non poter scrivere e a non poter raggiungere i loro. Se il server si spegne a metà, la copia sparisce alla prossima accensione.

- Dura cinque o sei minuti, e vuole 600 MB di memoria libera e poco più di 1 GB di disco. Si ferma da sola quando comincia una diretta, e puoi fermarla quando vuoi.
- **Non è tutta la verità.** I brani della copia sono pezzi da 20 secondi, quindi in un minuto ne cominciano tre o quattro: con i tuoi, un guasto deve durare molto di più per fare lo stesso. La pagina dice quanto.
- Non prova il server che si spegne, o la sua linea verso internet che cade: per quelli c'è il [server di riserva](standby-server.md).

### Quando il disco si blocca

Anche il disco di un server a noleggio è spesso condiviso, e a volte non risponde per qualche secondo. Dalla versione 1.10.1 la stazione va avanti da sola: i pezzi della qualità automatica e del video stanno in memoria, ogni brano viene letto prima del suo turno e una registrazione aspetta senza fermare il DJ.

Se il server ha poca memoria, i pezzi che non ci stanno restano sul disco, come prima.

### Quando il database si ferma

La musica continua. OpenRegia conosce sempre la prossima ora di ogni stazione, scelta dall'AutoDJ come farebbe comunque, e la trasmette dalla memoria. Se il database resta via più a lungo, gli stessi brani fanno un altro giro, da quello sentito da più tempo.

- I brani passati nel frattempo, gli ascoltatori che arrivano e se ne vanno, le dirette e le loro registrazioni vengono scritti appena il database torna, ognuno con il suo orario.
- Un DJ può andare in diretta con il suo programma, con il nome utente e la password che aveva prima.
- La pagina pubblica mostra cosa c'è in onda. Chi chiede un brano, vota o fa l'accesso legge che il database non risponde, e di riprovare tra un momento.
- Le richieste già in coda, e una playlist che interrompe le altre a un'ora del giorno, possono dover aspettare.

Non riavviare OpenRegia mentre il database è via: senza non può partire, e quello che era ancora da scrivere va perso.

### Prometheus e Grafana

Se li usi già, gli stessi numeri sono in `/api/metrics`. Crea una chiave API in **Il mio account > Chiavi API**, con un utente che può vedere il server, e aggiungi questo a `prometheus.yml`:

```yaml
scrape_configs:
  - job_name: openregia
    scheme: https
    metrics_path: /api/metrics
    authorization: { credentials: "la tua chiave API" }
    static_configs:
      - targets: ["radio.example.com"]
```

Tutti i nomi cominciano con `openregia_`: per esempio `openregia_station_listeners`, `openregia_sound_holes_total`, `openregia_video_frames_late_total` e `openregia_machine_cpu_stolen_seconds_total`.

## Una pagina che dice come sta la stazione

_Dalla versione 1.20.0._

Quando la radio si ferma, in cento ti scrivono per sapere se è colpa del loro telefono. **Stazione > Pagina di stato** dà loro una pagina che risponde al posto tuo. È spenta finché non accendi **La pagina è aperta a tutti**, e il suo indirizzo è quello della tua stazione con `/status` in fondo, per esempio `https://radio.example.com/demo/status`. Si apre anche se la pagina pubblica della stazione è spenta. Se quella è accesa, in fondo ha un link a questa: **Funziona tutto?**

Sulla pagina la gente trova:

- **Se adesso funziona tutto**, in una riga, e da quando non funziona.
- **Una riga da parte tua**, con la sua data. Resta finché non la togli.
- **Manutenzione programmata**: premi **Programma una manutenzione**, scegli quando comincia e finisce e che cosa può fermarsi. Quello che si ferma in quel tempo non conta come guasto.
- **Gli ultimi 90 giorni**: una barra per ogni giorno, per la stazione in onda, il suono, la diretta video e la pagina.
- **Che cosa si è fermato**, da quando a quando, e perché se OpenRegia lo sa: un aggiornamento, un server spento e riacceso. Di ogni fermata puoi premere **Scrivi il perché**, e la gente lo legge lì.
- **Un feed** in formato Atom, per chi vuole saperlo dal suo lettore di notizie.

Da dove viene:

- **In onda**: se il programma che suona la tua stazione è acceso. Se spegni la stazione, è per scelta: la pagina lo dice, e non conta come guasto. Una stazione che dorme perché nessuno ascolta è in onda.
- **Suono**: dall'allarme del silenzio della stazione, in **Stazione > Impostazioni**. Se l'allarme è spento, la pagina non parla del suono.
- **Diretta video**: quella che mandi alle piattaforme. Se anche una sola non funziona, conta. La pagina non dice quale.
- **La pagina**: se OpenRegia c'era per rispondere. Se hai un computer che ascolta da fuori, conta anche quello che vede lui.

In **Di che cosa parla la pagina** puoi togliere il suono e la diretta video.

Da sapere:

- Conta da quando l'accendi, e non inventa mai quello che non ha visto. I giorni in cui nessuno guardava hanno solo una riga in fondo. Vale anche dopo il ripristino di un backup: il tempo in mezzo non si conosce.
- Quello che dura meno di 20 secondi non si conta, per esempio un riavvio per cambiare un'impostazione.
- Durante un aggiornamento chi ascolta continua a sentire la radio: manca solo la pagina, e si conta solo quella. Se non ascolta nessuno, la stazione si ferma insieme al programma, e si conta anche questo.
- Quando il server cade senza chiudersi, per esempio perché manca la corrente, l'inizio si conosce con un margine di 30 secondi.
- **Questa pagina è sullo stesso server della radio.** Se tutto il server è spento, è spenta anche questa pagina, e in fondo lo dice. Quando il server torna, il tempo in cui mancava viene contato. L'unico rimedio è un [server di riserva](standby-server.md): con uno pronto, la pagina dice che un altro server è pronto a prendere il posto di questo.
- Non ci sono mai indirizzi di server, nomi di macchine o versioni.
- Mentre è accesa, OpenRegia guarda ogni 5 secondi quello che sa già, e scrive nel database ogni 30 secondi. Mentre è spenta, non fa niente.

## Chiedere aiuto

_Dalla versione 1.17.0._ **Sistema > Chiedi aiuto > Crea il file.** Un solo file di testo con quello che serve a qualcuno per capire il tuo server:

- le versioni, il sistema, il processore, la memoria e il disco;
- le misure degli ultimi due giorni;
- le impostazioni: interruttori e numeri come sono, e di ogni testo solo se c'è;
- gli avvisi, i controlli di ogni stazione, e com'è andata l'ultima prova dei backup e l'ultima prova d'emergenza;
- che cosa è andato storto nei registri, e le loro ultime righe.

**Che cosa non c'è**: password e chiavi, nomi di persone, di stazioni e di playlist, email, indirizzi internet e IP, titoli dei brani. Dove ce n'era uno, c'è scritto `[hidden]`. OpenRegia non cerca che cosa togliere: tiene solo le parole che usa lei e quelle degli errori comuni, e toglie tutte le altre. Quindi ogni tanto se ne va anche una parola innocua.

Leggi tutto il file nella pagina prima di scaricarlo, e puoi cancellare quello che vuoi: scarichi esattamente quello che vedi. OpenRegia non lo manda a nessuno. Lo trovi solo se sei un amministratore. È in inglese, per chi ti aiuta.

## Permessi a scadenza

_Dalla versione 1.20.0._

Un ruolo, un DJ e una chiave API possono avere un inizio e una fine: per un ospite di questo fine settimana, chi sostituisce qualcuno per una settimana, un programma che stai solo provando. Lo scegli sotto ogni ruolo in **Sistema > Utenti e ruoli**, nella scheda del [DJ](control-panel.md#dj), o in **Il mio account > Chiavi API**: **Solo oggi**, **Questo fine settimana**, fino a domenica sera, **Per una settimana**, o le due date che vuoi. Gli orari sono quelli del dispositivo da cui li scegli.

- Quando il tempo finisce la porta si chiude subito, su ogni dispositivo: chi non ha più niente viene fatto uscire, e chi ha altri ruoli tiene quelli.
- **Una diretta non viene mai tagliata.** Chi è in onda finisce, con quello che serve per condurla e nient'altro, e poi la porta si chiude. Se la linea cade dopo la fine, ci sono 20 secondi per rientrare.
- Il giorno prima un messaggio avvisa la persona e chi si occupa degli account: sui loro dispositivi, su Telegram, e per email se il server può mandarla.
- **Chi entra adesso, e fino a quando**, in fondo alla stessa pagina, elenca persone, DJ e chiavi, prima chi sta per uscire. **Tutti** mostra anche chi non ha una fine.

Chi entra per un periodo non può dare a nessuno qualcosa che dura più del suo accesso, e non può creare quello che apre una porta da solo, come un utente per il trasferimento dei file, un tasto per una tastiera o un computer per i video. Quello che ha preparato mentre c'era, come playlist e programmi, resta. Un amministratore senza una fine deve restare sempre. E un amministratore per qualche giorno è comunque un amministratore: finché è dentro può leggere i backup e cambiare le impostazioni del server, quindi a un ospite dai un ruolo più piccolo.

### Due sì

_Dalla versione 1.20.0._

Alcune cose non si annullano con un clic. In **Sistema > Due sì** scegli quali si fanno solo quando anche **una seconda persona** ha detto di sì, entro un giorno. All'inizio è tutto spento.

- **Eliminare una stazione**, **Eliminare molti brani** (scegli tu da quanti, e conta anche se li elimini pochi alla volta in un'ora), **Eliminare un backup, o tenerne di meno**, **Riportare tutto il server a un momento**, **Cambiare chi è amministratore**.
- Appena ne scegli una si accende anche l'ultima: altrimenti qualcuno potrebbe creare la seconda persona, o toglierla. Comprende anche l'email, la password e la verifica in due passaggi di un amministratore cambiate da qualcun altro, e il server della posta, dove passano i link per una nuova password.
- Una stazione può chiederlo da sola, per sé e per i suoi brani, in **Stazione > Due sì**.

Chi chiede continua a lavorare: gli altri ricevono un messaggio, e chi ha lo stesso permesso, o è amministratore, dice sì o no nella stessa pagina. Con un sì viene fatto subito, a nome di chi l'ha chiesto. Chi ha chiesto può ritirarlo. Dopo un giorno senza risposta si chiude e non succede niente. Tutto viene scritto nel [registro attività](undo.md#più-tardi).

Vale anche per l'API e per Telegram, e un programma con una chiave API non può mai dare il secondo sì: serve una persona che ha fatto l'accesso. Non conta nemmeno un account che chi chiede ha creato o cambiato negli ultimi 7 giorni.

Nessuno resta chiuso fuori: se non c'è una seconda persona basta un sì, e il registro lo dice. Anche per spegnere una di queste servono due sì, e il secondo deve darlo qualcuno che potrebbe dire di sì proprio a quello che spegni.

_Dalla versione 1.20.1._ Chi toglie il permesso all'unica altra persona che poteva dire di sì non può andare avanti subito da solo: per 7 giorni queste cose vengono rifiutate, e la risposta dice perché. Non vale se l'altra persona se n'è andata da sé, o se un secondo sì era d'accordo. Una richiesta che ha già avuto risposta non si può riaprire.

Se la seconda persona non può più rispondere, o non puoi aspettare quei 7 giorni, chi ha il terminale del server esegue `./openregia.sh one-yes`. Questo dice anche i limiti: protegge da un errore e da un account rubato, non da chi ha il terminale. I brani eliminati con il trasferimento dei file o direttamente nell'archivio non passano da qui, e nemmeno quello che il [server di riserva](standby-server.md) fa da solo. E chi prepara un secondo account più di 7 giorni prima può rispondersi da solo: ogni tanto guarda **Chi entra adesso, e fino a quando**.

## Aggiornamenti

**Sistema > Aggiornamenti** dice se c'è una versione nuova e che cosa cambia. Una volta al giorno OpenRegia legge l'elenco pubblico su GitHub, e non gli racconta niente della tua radio. Puoi spegnere questa ricerca dalla stessa pagina.

### Con un comando

Sul server, nella cartella di OpenRegia:

```bash
./openregia.sh update
```

Salva un backup, scarica la versione nuova e la avvia. Controlla [chi l'ha firmata](encryption.md#versioni-firmate), e se la versione nuova non parte tutto torna com'era, dati compresi. [Chi ascolta non se ne accorge](#chi-ascolta-non-se-ne-accorge), e le [dirette video](live-video.md#gli-aggiornamenti-non-interrompono-le-dirette) restano in onda.

[Il gestionale e la pagina pubblica](#chi-ha-una-pagina-aperta) aspettano da soli la versione nuova. Poi si ricaricano: quelle pubbliche quando nessuno ascolta o scrive, il gestionale quando passi a un'altra pagina o torni sulla sua scheda.

### Chi ascolta non se ne accorge

_Per gli aggiornamenti dopo la 1.11.0._ Mentre OpenRegia viene sostituito, la musica va avanti. Non c'è niente da accendere.

1. Poco prima di andarsene, OpenRegia prepara i prossimi minuti di ogni stazione che qualcuno sta ascoltando: il resto del brano e quelli che seguono nella coda, con gli stessi volumi. In quei minuti un brano segue l'altro senza dissolvenza. Ci mette pochi secondi, con la stazione in onda.
2. Li lascia al **carrier**, il piccolo contenitore accanto che tiene già le dirette video. Lui va avanti da quel punto esatto, senza scollegare nessuno.
3. La versione nuova parte, si riprende gli ascoltatori tra un brano e l'altro e continua con la coda. Quello che è passato nel frattempo è nello storico, e il tempo di ascolto di ognuno non si spezza.

Dura da 4 a 12 minuti, molto più di quanto serve a un aggiornamento. Succede anche quando riavvii il programma con `./openregia.sh restart`, e quando una versione nuova non parte e OpenRegia torna a quella di prima.

Buono a sapersi:

- L'aggiornamento **alla** 1.11.0 è l'ultimo che ferma il suono: devono cambiare anche il carrier e nginx.
- L'aggiornamento **alla** 1.15.0 è l'ultimo che disturba: sostituisce il carrier, quindi per questa volta ascoltatori, dirette video e chiamate si fermano per qualche secondo e poi si ricollegano. Le pagine non rispondono per una decina di secondi. Fallo quando nessuno è in diretta.
- Può ricapitare solo se deve cambiare proprio il carrier, e succede di rado. Dalla 1.15.0 in poi il comando e il pulsante te lo dicono prima di cominciare. Se qualcuno è in diretta, il comando ti chiede anche se andare avanti.
- Se in quel momento un DJ è in diretta, chi ascolta sente la [musica d'attesa](#la-musica-dattesa) finché il programma del DJ non si ricollega, da solo, appena c'è la versione nuova. Dalla versione 1.20.1 una diretta che comincia in quei momenti [aspetta invece di essere rifiutata](going-live.md#se-il-server-si-riavvia-mentre-vai-in-diretta). Meglio aggiornare quando nessuno è in diretta.
- Restano collegati gli ascoltatori di tutti gli indirizzi della porta 8000, dell'HTTPS e della pagina pubblica. Quelli della porta Shoutcast e dei ripetitori di altre stazioni si ricollegano, come prima.
- Se il programma si blocca di colpo, non ha potuto preparare niente. Chi ascolta si scollega per un attimo, e il suo lettore si ricollega da solo. Dalla versione 1.15.0 trova subito qualcuno: la [musica d'attesa](#la-musica-dattesa) suona finché la stazione non torna, sullo stesso collegamento. La qualità automatica (HLS) resta fuori: in quei secondi si ferma.
- Quello che è stato preparato resta nella memoria del carrier, e se ne va pochi secondi dopo che tutti sono tornati. Tutte le stazioni insieme hanno 160 MB, o un terzo della memoria libera se è meno: se non ci sta, i minuti preparati sono di meno, ma mai meno di uno. Con la musica d'attesa e le dirette il carrier resta sotto i 400 MB; per quasi tutto il tempo ne usa qualche decina.
- Non serve se si riavvia tutta la macchina o manca la corrente: per quello c'è il [server di riserva](standby-server.md).

### Chi ha una pagina aperta

_Dalla versione 1.15.0._ Chi apre una pagina, preme un pulsante o salva qualcosa mentre OpenRegia viene sostituito non riceve un errore: il carrier tiene la richiesta e la consegna alla versione nuova. Di solito ci vogliono da due a sei secondi.

- Quello che richiede tempo, come preparare il database, viene fatto prima, con la versione vecchia ancora in onda.
- Se passano più di otto secondi, chi apre una pagina legge "Stiamo aggiornando la radio, torniamo tra un attimo", nella sua lingua, con un pulsante per ascoltare intanto. La pagina torna da sola.
- Chi ha il gestionale aperto legge una riga qualche secondo prima, e un'altra quando OpenRegia è tornato. Quello che stava scrivendo resta lì.
- Una richiesta che non può aspettare oltre riceve la risposta 503, con "riprova tra un attimo".

### La musica d'attesa

_Dalla versione 1.15.0._ È quello che si sente quando OpenRegia non c'è e il programma non può continuare: dopo un guasto, quando un DJ era in diretta, o se un aggiornamento dura più dei minuti preparati. OpenRegia ne porta una sua, un minuto e mezzo di musica tranquilla che ricomincia da capo, ed è già accesa.

Per sceglierne un'altra: **Audio > Dirette e ritardo > Musica d'attesa**. Può essere un brano, una playlist, il brano di emergenza, oppure niente. Dura al massimo quattro minuti, poi ricomincia. Nello stesso punto puoi scrivere le tue parole per la pagina d'attesa.

È preparata in anticipo e resta nella memoria del carrier, al massimo 16 MB per stazione. Viene rifatta solo quando cambi qualcosa.

### Con un pulsante

Per aggiornare dal pannello di controllo, esegui questo una volta sul server:

```bash
./openregia.sh updates on
```

Da quel momento la pagina ha un pulsante che fa le stesse cose e le mostra un passo alla volta. Su Windows il comando è `.\openregia.ps1 updates on`.

Il pulsante ha bisogno di un piccolo contenitore aggiuntivo che può usare Docker, e su un server questo vuol dire poter fare tutto. Per questo è spento finché non lo chiedi, dalla rete nessuno può raggiungerlo, e OpenRegia può chiedergli soltanto due cose: installare una versione che sta su GitHub, e accendere o spegnere due contenitori, quello della [voce](between-the-songs.md#annunci) e delle [chiamate](calls.md) e quello di [HTTP/3](#chi-cambia-rete-continua-ad-ascoltare). Per toglierlo: `./openregia.sh updates off`.

### Da solo, di notte

_Dalla versione 1.14.0._ **Sistema > Aggiornamenti > Da solo, di notte.** È spento finché non lo accendi, e gli serve il [pulsante](#con-un-pulsante). Scegli tra due modi:

- **Solo le correzioni**: dalla 1.14.0 alla 1.14.1, ma non alla 1.15.0.
- **Correzioni e versioni nuove**: anche alla 1.15.0. Una versione 2 la scegli sempre tu.

Poi scegli le ore in cui può farlo, per esempio non prima delle 2 e non dopo le 6. Le ore seguono l'orologio del server. Tra queste OpenRegia prende quella con meno ascoltatori nelle ultime quattro settimane, contando tutte le stazioni, e la pagina ti dice qual è.

Che cosa fa:

1. Salva un backup nella cartella `backups`, poi scarica la versione nuova, ne controlla la firma e la avvia.
2. La versione nuova ascolta ogni stazione che era in onda. Aspetta la fine del brano che la gente sta sentendo, quindi può volerci un quarto d'ora.
3. Se una non si sente entro tre minuti, o se la versione nuova non parte, torna alla versione e ai dati di prima.
4. Ti dice com'è andata sul [telecomando di Telegram](remote-control.md) e per email, agli amministratori, se li usi.

Lascia tutto com'è quando un DJ è in diretta, quando una stazione sta ritrasmettendo un altro flusso, o quando una delle due cose è prevista entro un'ora e mezza. Allora prova l'ora dopo, o la notte dopo, e la pagina dice che cosa ha aspettato.

Buono a sapersi:

- Una versione che qui non ha funzionato non viene più provata da sola: OpenRegia aspetta la prossima. Se invece non è riuscito a scaricarla, ci prova per tre notti.
- Se la versione nuova non parte, mentre OpenRegia torna indietro continua la musica messa da parte. Se parte ma una stazione è muta, chi ascolta resta collegato e non sente niente per circa quattro minuti: tre per esserne sicuri, uno per tornare indietro. Quello che è successo in quei pochi minuti, come i brani passati e i messaggi, si perde con i dati della versione nuova.
- Una stazione che ritrasmette un altro flusso tutto il giorno non lascia mai un momento buono. In quel caso aggiorna con il pulsante.
- Controlla che ci sia il suono, non che tutto il resto funzioni come prima.

## Un server con 1 GB di memoria

_Dalla versione 1.17.0._ I server più piccoli ed economici hanno 1 GB di memoria. OpenRegia ci sta, se lo sa: quando lo installi su un server con meno di 1,5 GB ti chiede se usare le impostazioni per i server piccoli. Per accenderle o spegnerle dopo:

```bash
./openregia.sh small on
```

Cosa cambia:

- **I lavori pesanti si fanno uno alla volta**: i brani nuovi vengono [misurati](control-panel.md#musica) uno dopo l'altro, e le parole di una registrazione, la pulizia del suo suono, la ricerca dei doppioni e la prova dei backup aspettano il loro turno.
- **Il database sta in circa 30 MB**, e OpenRegia restituisce prima la memoria.
- **Le funzioni che pesano dicono quanto consumano prima che tu le accenda**: la diretta video, la qualità automatica, le parole e le voci naturali. L'elenco completo è in **Sistema > Stato del server > Quanto costa ogni funzione**.

Il suono non cambia, e non viene tolto niente: quello che accendi funziona, se c'è posto.

| | Memoria | Processore |
|---|---|---|
| OpenRegia con una stazione in onda | 240 MB | 8% di un core |
| Un'altra stazione | 100 MB | 5% |
| Un altro indirizzo MP3 | 12 MB | 1% |
| Un altro indirizzo AAC | 48 MB | 1% |
| La qualità automatica (HLS) | 30 MB | 2% |
| Cento ascoltatori | 10 MB | 6% |
| Una diretta video a 720p | 90 MB | 12% |
| Una diretta video a 1080p | 210 MB | 22% |
| Le parole di una registrazione, mentre ascolta | 220 MB | un core, e lascia passare tutto il resto |
| Le voci naturali, mentre leggono | 1 GB | uno o due core |

La memoria è misurata con queste impostazioni accese, il processore è uno recente: uno più vecchio lavora di più.

**L'abbiamo provato** con tutto OpenRegia chiuso in 700 MB di memoria e senza swap, cioè quello che il sistema e Docker lasciano libero su un server con 1 GB, e due core: due stazioni, 50 ascoltatori, 200 brani caricati e misurati, una diretta di dieci minuti con un video a 720p, un backup nel mezzo. In venti minuti niente è stato chiuso per mancanza di memoria.

**Buono a sapersi**

- Aggiungi [un po' di swap](hosting.md#poca-memoria): aiuta quando qualcosa ha bisogno di più memoria per un momento. `./openregia.sh small on` ti dice come, se non c'è.
- Con 1 GB una diretta video a 720p va bene e due sono troppe. Le [voci naturali](between-the-songs.md) vogliono circa 1 GB tutto per loro: serve un server più grande.
- Va bene per una o due stazioni. Ognuna in più prende circa 100 MB.

## Il database

_Dalla versione 1.17.0._ OpenRegia tiene tutto, tranne la musica, in un database PostgreSQL, che finora restava con le impostazioni con cui arriva. In **Sistema > Stato del server > Database** c'è un interruttore, **Il database si cura da solo**. È acceso nelle installazioni nuove, e spento in quelle fatte prima: accendilo quando vuoi.

- **Riceve la sua parte della memoria del server**, a ogni avvio di OpenRegia, e mai più di quanta ne serve a quello che contiene. Quello che hai impostato tu, nel suo file, sulla riga di comando o con `ALTER SYSTEM`, resta com'è: **Mostra le sue impostazioni** dice quali sono le tue. Due o tre valgono dal prossimo avvio del database, e la pagina lo dice.
- **Ogni notte viene ripulito**, nell'ora tra mezzanotte e le sette con meno ascoltatori, e mai vicino a una diretta: le righe che non servono più restituiscono il loro posto, e gli indici che pesano più del doppio del dovuto vengono rifatti. Tutto succede mentre le tabelle sono in uso, quindi nessuno si deve fermare. **Fai la manutenzione ora** lo fa subito.
- Se lo spegni si riprende le impostazioni che aveva scritto, e solo quelle.

**Le statistiche di un periodo lungo si aprono subito.** Ogni giorno finito viene messo insieme una volta sola, e le pagine sommano i giorni invece di leggere ogni ascolto: con 11,5 milioni di ascolti in un anno, e 1 GB di memoria per il database, la pagina di tutto l'anno si apre in uno o due secondi. Prima ci metteva minuti. I numeri sono gli stessi, tranne sulla mappa, che non conta più i robot: le altre pagine li lasciavano già fuori. I giorni si mettono insieme da soli, la prima volta in sottofondo dopo l'aggiornamento. Questo è sempre acceso.

### Passare al PostgreSQL successivo

Ogni anno esce un PostgreSQL nuovo, e ognuno viene curato per cinque. Quello di OpenRegia è la versione 17, che riceve correzioni fino a novembre 2029: non c'è fretta. Quando vuoi passare alla 18:

```bash
./openregia.sh database          # quale hai
./openregia.sh database update   # passa a quello successivo
```

Salva un backup, copia il database in uno nuovo accanto al vecchio, e poi confronta i due: righe di ogni tabella, indici, vincoli e sequenze. Solo se sono uguali OpenRegia parte con quello nuovo. Se qualcosa va storto, o premi Ctrl+C, resta tutto com'era. Se al server manca la corrente a metà, esegui `./openregia.sh start`: OpenRegia parte con il database che aveva, e al prossimo tentativo ti propone di cancellare la copia a metà.

Un database piccolo ci mette circa un minuto, uno grande molto di più: prima di cominciare ti dice più o meno quanto. Nel frattempo il pannello di controllo e le pagine pubbliche non si aprono. Chi ascolta [continua a sentire la radio](#chi-ascolta-non-se-ne-accorge) per i primi minuti, come in un aggiornamento: con un database grande scegli un'ora tranquilla. Il disco deve avere posto per due database, e se non basta lo dice prima di cominciare.

**Il vecchio non viene cancellato.** Se cambi idea, `./openregia.sh database back` torna a quello, com'era il giorno del passaggio, dopo aver salvato un backup di oggi. Quando sei sicuro, `./openregia.sh database forget` lo cancella e libera il disco.

Su Windows i comandi sono `.\openregia.ps1 small on` e `.\openregia.ps1 database update`. Non sono ancora stati provati su un vero server Windows.

## Chi cambia rete continua ad ascoltare

_Dalla versione 1.14.0._ **Sistema > Impostazioni > Chi cambia rete continua ad ascoltare (HTTP/3).** È spento finché non lo accendi.

Con HTTP/3 un telefono che esce di casa, e passa dal Wi-Fi al 5G, tiene il collegamento che aveva con la radio invece di farne uno nuovo. Serve un [dominio con HTTPS](../../README.it.md#dominio-e-https).

1. Apri la porta UDP 443 nel firewall del server, e nel router se c'è. È una porta diversa dalla TCP 443, che è già aperta: `sudo ufw allow 443/udp`.
2. Accendi l'interruttore. Se aggiorni [con il pulsante](#con-un-pulsante) è tutto. Altrimenti esegui questo una volta sul server, nella cartella di OpenRegia:

```bash
./openregia.sh http3 on
```

La pagina dice se la porta è aperta, e lo dice anche il [check-up](#check-up). I browser vengono avvisati di HTTP/3 solo finché lo è: fino ad allora, e per chi ha una rete che lo blocca, tutto continua con HTTP/2. Per toglierlo spegni l'interruttore ed esegui `./openregia.sh http3 off`.

Quello che abbiamo misurato, con Chromium:

| | HTTP/2 | HTTP/3 |
|---|---|---|
| L'indirizzo di chi ascolta cambia, e nessuno lo dice: secondi senza suono | circa 20 | 0 |
| La pagina si apre, su una buona linea (40 ms andata e ritorno) | 0,44 s | 0,40 s |
| Lo stesso, 80 ms andata e ritorno e l'1% dei pacchetti perso | 0,88 s | 0,85 s |
| Lo stesso, con il 3% perso | 1,1 s | da 1,1 a 1,7 s |

Da sapere:

- Aiuta chi si sposta. Dove la linea perde molto, la pagina non si apre prima.
- L'indirizzo l'abbiamo cambiato in una rete di prova, non con un telefono per strada. Che cosa fa un iPhone non è provato.
- Alcuni router non lasciano che un server in casa raggiunga sé stesso da fuori. Lì OpenRegia non può sapere che la porta è aperta, e i browser restano su HTTP/2.
- Con un altro proxy davanti, come Cloudflare, è lui che parla con i browser: accendi HTTP/3 lì.
- Se la porta UDP è di un altro programma, spesso una VPN, non parte solo questa parte. Scrivi un altro numero in `.env`, come `HTTP3_PORT=444`, e apri quello. Resta sotto 1024: Chrome ignora quelli più alti.
