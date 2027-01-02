# Casse, TV e Alexa

Dalla versione 1.11.0 la tua radio esce dal telefono: chi apre la tua pagina può mandarla alle casse e alla TV di casa, e con una skill tutta tua si può chiedere ad Alexa chiamandola per nome.

## Chromecast e AirPlay

Non c'è niente da accendere. Mentre qualcuno ascolta dalla tua pagina pubblica, **Ascolta su una cassa o una TV** compare accanto agli altri comandi quando il browser ha trovato un dispositivo. C'è anche nei piccoli player che metti su altri siti. Si preme, si sceglie il dispositivo e il suono si sposta lì. Si preme di nuovo per riportarlo indietro.

| Da dove si ascolta | Che cosa si può usare |
|---|---|
| Chrome su Android | Chromecast, casse e TV con Google Cast |
| Chrome ed Edge su un computer | Gli stessi dispositivi, finché il computer resta acceso |
| Safari su iPhone, iPad e Mac | AirPlay: Apple TV, HomePod, casse e TV che lo supportano |
| Firefox e gli altri browser | Niente: il pulsante non compare |

OpenRegia usa quello che il browser ha già, e non carica nessuno script di Google o di Apple: nessun altro viene a sapere chi visita la tua pagina.

Da sapere:

- **Alla stazione serve uno stream MP3 o AAC**, in **Audio**. Chi sta ascoltando la qualità automatica, o un altro formato, passa a quello stream finché il suono è sul dispositivo, e poi torna a quello che aveva.
- **Con Android il Chromecast apre lo stream da solo**: puoi bloccare il telefono, o andartene. Da un computer e con AirPlay il suono di solito passa dal dispositivo da cui sei partito, che deve restare acceso.
- **Il titolo sulla TV**: con AirPlay la pagina dice al telefono il nome del brano e la copertina, e il telefono può passarli. Su un Chromecast il browser non può mandarli senza lo script di Google, quindi la TV mostra solo il suo player.
- **Quando aggiorni OpenRegia** o cade la connessione, la pagina fa ripartire il suono sul dispositivo, se è ancora aperta. Se il telefono è bloccato o la pagina è chiusa, bisogna farlo ripartire a mano.
- **Il video in diretta** sulla pagina ha i comandi del browser. In Safari c'è anche AirPlay. Chrome non può mandare il video.

**Nelle statistiche**, in **Statistiche > Pubblico**, questi dispositivi contano come TV o smart speaker quando dicono chi sono. Un Chromecast che apre lo stream da solo lo dice. Con AirPlay, o da un computer, di solito si vede il telefono o il computer.

Lo abbiamo provato con dispositivi simulati, non con ogni cassa e TV. Se la tua si comporta in modo diverso, [diccelo](https://github.com/BranchScope/openregia/issues).

## Alexa

«Alexa, apri radio esempio», e parte la diretta. Lo fa una skill, un piccolo programma che sta da Amazon. OpenRegia la prepara e tu la pubblichi con il tuo account, con il nome della tua radio. Non costa niente.

È tutto in **Integrazioni > Alexa**, un passo dopo l'altro:

1. **Che cosa si dice.** Scegli la lingua e il nome. Amazon vuole almeno due parole, senza numeri né simboli, e ne rifiuta alcune, come «Alexa», «skill» o «apri»: la pagina ti dice quali.
2. **Il pacchetto.** Uno zip con le frasi che Alexa deve capire, le icone fatte con il tuo logo e i testi.
3. **Crea la skill su Amazon.** La pagina elenca tutti i pulsanti da premere nella console di Alexa.
4. **Accendila qui**, con l'ID della skill che ti ha dato Amazon. **Controlla che Amazon la raggiunga** chiama il tuo server da fuori e ti dice che cosa non va se non risponde. Quando Amazon chiama per la prima volta, la pagina te lo dice.
5. **Provala e pubblicala.** Finché Amazon non la approva, possono aprirla solo i dispositivi del tuo account.

Che cosa si può dire, oltre ad aprirla:

- «Alexa, chiedi a radio esempio cosa c'è in onda», oppure «che canzone è questa»: dice titolo e artista, o chi è in diretta.
- «Alexa, stop», «Alexa, pausa», «Alexa, riprendi». Dopo una pausa la radio riparte dal presente, non da dove era rimasta.
- «Alexa, avanti» riceve un no gentile: è una radio in diretta.

Che cosa serve:

- **Un dominio con HTTPS**, sulla porta normale (443). Amazon non chiama un indirizzo fatto di numeri, né un'altra porta. Se manca, la pagina lo dice e il pacchetto non si può ancora scaricare.
- **Uno stream MP3 o AAC, fino a 384 kbit/s.** Se non c'è, Alexa riceve la qualità automatica, quando la stazione ce l'ha.
- **Tedesco, inglese, spagnolo, francese, italiano, giapponese, olandese o portoghese.** Alexa non parla le altre lingue di OpenRegia. Per essere in due lingue, prepara il pacchetto due volte e aggiungi il secondo alla stessa skill.

Da sapere:

- Il titolo sullo schermo degli Echo Show è il nome della tua radio. Alexa non ha modo di cambiarlo durante una diretta.
- La console di Amazon fa alcune domande sulla privacy e sulla tua radio. Devi rispondere tu: OpenRegia non può farlo al posto tuo.
- Quando cambi il nome, il logo o i testi, la skill su Amazon resta com'era finché non la cambi anche lì e Amazon non la approva di nuovo.
- L'indirizzo che Alexa chiama risponde solo ad Amazon. Ogni richiesta deve avere la firma di Amazon, essere partita da meno di due minuti e mezzo ed essere per la tua skill. Tutte le altre vengono rifiutate.
- Chi ascolta da un Echo nelle statistiche si chiama **Alexa**.

Abbiamo provato tutto con richieste firmate come le firma Amazon, non con una skill già pubblicata.

La cartella dentro lo zip è pronta anche per gli strumenti a riga di comando di Amazon (ASK CLI), per chi già li usa.

## Un negozio, un bar, una sala d'attesa

_Dalla versione 1.20.0._

Un tablet su uno scaffale può essere la radio di un negozio. In **Pubblico > Negozi e locali** dai un nome a ogni luogo, e lui riceve un link privato: aprilo sul tablet di quel luogo, e la radio suona. La pagina ha un pulsante grande, un volume, e nient'altro da premere per sbaglio. Tiene acceso lo schermo, e quando internet va via e torna, il suono torna da solo.

Nell'elenco vedi quali luoghi stanno suonando adesso, quale è stato fermato da qualcuno e quale tablet non risponde. Con **Avvisami se resta in silenzio** la squadra riceve un avviso sui telefoni e su Telegram, dopo i minuti che scegli, e un altro quando il luogo ricomincia a suonare. Succede solo negli **orari di apertura**, e solo mentre la stazione è in onda. Fuori da quegli orari il tablet sta in silenzio e la sua pagina è nera.

Gli **Annunci che si sentono solo lì** servono per le offerte del giorno o per l'orario di chiusura: un testo letto da una voce, una registrazione lunga fino a 3 minuti, o un tuo annuncio con il suo meteo e le sue notizie. Scegli gli orari, oppure ogni quanti minuti tra due ore, e i luoghi. È il tablet che abbassa la radio, dice l'annuncio esattamente alla sua ora e rialza la radio: gli altri ascoltatori non lo sentono, e il server non prepara un altro stream apposta. I testi hanno bisogno del [container delle voci](between-the-songs.md#annunci).

**Partire senza un tocco.** Ogni browser vuole un tocco prima di far sentire un suono. Tocca lo schermo una volta, e da lì la pagina va da sola. Quello che cambia è che cosa succede dopo un blackout, quando non c'è nessuno:

| Tablet | Dopo che è rimasto spento |
|---|---|
| Android | La pagina aggiunta alla schermata Home con Chrome suona senza un tocco. Per farla aprire all'accensione serve un'app per chioschi |
| iPad | Qualcuno deve aprire la pagina e toccarla una volta. Accesso guidato tiene l'iPad su quella pagina |
| Windows | Microsoft Edge in modalità chiosco si apre da solo e suona subito: la pagina ti dà la riga da copiare |

I passi per ognuno sono nella finestra del link.

Da sapere:

- **Nelle statistiche** un luogo è un solo dispositivo, con il suo nome, anche quando la sua linea cambia indirizzo.
- **Su iPad** una pagina non può cambiare il volume: usa i tasti. Durante un annuncio la radio va in silenzio invece di abbassarsi.
- **Se all'ora di un annuncio il tablet è senza internet**, lo dice solo se l'aveva già ricevuto. Un testo con l'ora dentro arriva tre minuti prima.
- **Chiunque ha il link** può far suonare la radio con gli annunci di quel luogo. Se finisce in giro, fanne uno nuovo: quello di prima smette di funzionare.
- **La musica in un negozio può richiedere un permesso**, con un compenso per autori e discografici. Tocca a chi gestisce il locale, e i permessi della tua stazione di solito non bastano.

L'abbiamo provato con Chromium su un computer. Non l'abbiamo provato su un vero iPad né con un'app per chioschi.
