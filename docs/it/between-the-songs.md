# Sponsor, annunci, notizie e voti

Quello che passa tra un brano e l'altro, chi parla nel mezzo, e come la gente sceglie la musica.

## Sponsor

Che cosa mostrare a chi può diventarlo è in [Trovare sponsor](sponsors.md).

In **Sponsor** aggiungi chi sostiene la stazione: le registrazioni da mandare, il primo e l'ultimo giorno, e quante volte al giorno. OpenRegia le distribuisce nelle ore che scegli, sempre alla fine di un brano.

- Con più registrazioni, fanno a turno.
- **Settore**, in **Settore, zone e note**, tiene lontani i concorrenti: due ristoranti non passano mai vicini. La distanza si regola nelle **Impostazioni** della stazione.
- **Resoconto** mostra ogni passaggio di uno sponsor e quante persone ascoltavano. Si stampa o si scarica in CSV, pronto da consegnare. Ogni sponsor può anche ricevere da solo [la sua pagina ogni mese](statistics.md#il-mese-in-una-pagina).

Gli sponsor non compaiono tra i brani della pagina pubblica. Li vede solo chi gestisce la stazione, nella coda e nello storico.

### Una pubblicità per ogni zona

Dalla versione 1.11.0 la stessa pausa può dire cose diverse in posti diversi: chi ascolta da Milano sente lo sponsor di Milano, chi ascolta da Napoli il suo, e tutti gli altri quello di sempre.

1. Apri **Sponsor**, aggiungine uno o modificalo, e metti la registrazione per tutti in **Spot da mandare in onda**.
2. Apri **Settore, zone e note** e, in **Una pubblicità diversa per alcune zone**, premi **Aggiungi una zona**. Scegli una o più città e quanto lontano da loro, oppure dei Paesi.
3. Aggiungi che cosa sentono. Può durare quanto la registrazione per tutti, al massimo un secondo in più. Se è più corta, il resto è silenzio.

Le pubblicità si preparano una volta sola, con lo stesso suono della stazione, e si attaccano a quello che ognuno sta ascoltando: niente viene codificato di nuovo per ogni ascoltatore, e non si sentono stacchi. Il **Resoconto** dice quante persone hanno sentito ognuna.

Buono a sapersi:

- Il luogo si ricava dall'indirizzo di chi ascolta, con la mappa degli indirizzi in **Sistema > Impostazioni**. OpenRegia la legge sul tuo server e non chiede niente a nessuno. Con la rete del telefono l'indirizzo può appartenere a un'altra città, quella dell'operatore. Intorno a una città di solito è giusto, un singolo quartiere no.
- Funziona sugli indirizzi MP3 e AAC e sulla qualità automatica del player. Su Opus, FLAC e ripetitori tutti sentono la registrazione per tutti, e anche chi torna indietro nel tempo.
- Finché uno sponsor ha delle zone, quegli indirizzi si codificano dentro OpenRegia, come con **Solo mentre qualcuno ascolta**. Senza zone non cambia niente.

### Una pagina tutta loro

Dalla versione 1.13.0 uno sponsor può fare da solo: mandare la registrazione, chiedere giorni e orari, e leggere come sta andando. In **Programmazione > Sponsor** apri il menu di uno sponsor e scegli **La sua pagina**, poi **Apri la pagina**. Copia l'indirizzo e daglielo. Non servono né account né password.

In quella pagina lo sponsor:

- carica una registrazione fino a 5 minuti e 60 MB, in qualsiasi formato audio comune. OpenRegia la legge dall'inizio alla fine e rifiuta quello che non è un suono, è troppo lungo o è solo silenzio. La riascolta e poi preme **Manda alla stazione**. Il file viaggia in pezzi da 8 MB, e riprende da dove era se la connessione cade
- chiede giorni e orari, e quante volte al giorno
- legge quante volte è andato in onda e quante persone ascoltavano, e lo scarica in CSV

**Niente va in onda senza il tuo sì.** Quello che mandano compare in cima a **Programmazione > Sponsor**, con un pulsante per ascoltarlo e, per gli orari, quelli di oggi accanto a quelli chiesti. Chi gestisce gli sponsor e ha collegato [Telegram](remote-control.md) riceve un messaggio, e il menu mostra quante richieste aspettano. **Rispondi sì** mette la registrazione nella tua musica, nella cartella degli sponsor, e in onda solo per quello sponsor, oppure cambia giorni e orari. **Rispondi no** non cambia niente. In entrambi i casi puoi aggiungere due parole. Lo sponsor legge la risposta nella sua pagina, e per email se hai scritto un indirizzo in **La sua pagina** e il server può mandarle.

Buono a sapersi:

- L'indirizzo è un lungo codice casuale: chi ce l'ha entra. **Cambia l'indirizzo** spegne subito quello vecchio, **Chiudi la pagina** non ne lascia nessuno. Ai motori di ricerca viene detto di non conservare la pagina.
- Uno sponsor vede solo quello che è suo: mai gli altri sponsor, le note che hai scritto su di lui, o il resto della stazione. I totali di chi ascoltava sono gli stessi del **Resoconto**, senza nomi né indirizzi.
- Per ogni sponsor aspettano al massimo dieci richieste. Poi deve attendere una risposta, o ritirarne una.
- In onda va una copia in MP3 a 256 kbit/s fatta da OpenRegia, non il file che hanno mandato.
- Che cosa si conserva: l'indirizzo per le risposte finché non lo cambi, la registrazione finché non rispondi, e la richiesta con la risposta per 180 giorni. Una registrazione rifiutata viene eliminata subito, una caricata e mai mandata, o mai arrivata intera, dopo un giorno. Eliminando lo sponsor si elimina tutto, per sempre: annullando torna lo sponsor ma non le richieste, e la pagina va riaperta. Una registrazione accettata resta nella tua musica finché non la elimini lì.
- Le registrazioni che aspettano una risposta non sono nel backup. Dopo un ripristino le richieste ci sono, e lo sponsor deve mandare di nuovo il suono.

## Annunci

In **Annunci** una voce sintetica dice l'ora, il meteo o quello che scrivi, al suo minuto di ogni ora: 0 è l'ora in punto. Scrivi il testo e aggiungi con i pulsanti i pezzi che cambiano: l'ora, il giorno, il nome della stazione, la città, la temperatura e il cielo. **Senti come suona** te lo fa ascoltare prima che vada in onda.

- **Adesso direbbe** mostra, nell'elenco, le parole che uscirebbero in questo momento, con l'ora e il meteo veri al loro posto.
- **Trasmetti adesso** manda in onda un annuncio subito, senza aspettare il suo minuto: il brano sfuma. **Dopo questo brano**, nel menu, aspetta che il brano finisca.
- **Città per il meteo** è un elenco, fino a cinque. Le frasi con la città, la temperatura o il cielo vengono dette una volta per ognuna, in quell'ordine. La matita cambia una città, il cestino la toglie.

Al suo minuto un annuncio aspetta la fine del brano, quindi può partire qualche minuto dopo. La voce si prepara in quel momento: l'ora che dice è sempre giusta.

La voce lavora nel contenitore aggiuntivo, lo stesso delle [chiamate Telegram e Discord](calls.md). Sul server, nella cartella di OpenRegia:

```bash
./openregia.sh bots on
```

Se è acceso [il pulsante per gli aggiornamenti](upkeep.md#con-un-pulsante), anche la pagina **Annunci** e la finestra di un nuovo annuncio hanno un pulsante **Accendilo da qui**. Il comando resta la strada migliore: lì vedi cosa succede.

Il testo non esce mai dal tuo server. La prima volta una voce semplice scarica circa 60 MB, e quelle naturali circa 400 MB, una volta sola per tutte.

- Le voci semplici sono quelle di [Piper](https://github.com/OHF-Voice/piper1-gpl), con la licenza scritta accanto a ognuna. OpenRegia propone solo voci che una stazione può usare.
- Il meteo viene da [MET Norway](https://api.met.no), CC BY 4.0, e copre tutto il mondo.
- Se le previsioni mancano, le frasi sul meteo vengono saltate e il resto viene detto.
- Le città vengono da [OpenStreetMap](https://www.openstreetmap.org/copyright), ODbL. OpenRegia chiede solo quando cerchi una città.

### Voci naturali

Dalla versione 1.10.0, **Voce** ha due gruppi: **Naturali** e **Semplici**. Quelle naturali sembrano una persona, e ognuna delle dieci parla 13 lingue: italiano, inglese, tedesco, spagnolo, francese, portoghese, polacco, olandese, rumeno, russo, ucraino, turco e giapponese. Gli annunci nuovi partono con una voce naturale. Quelli che hai già restano come sono finché non li cambi: **Cambia le voci**, in cima alla pagina **Annunci**, lo fa ovunque in una volta.

- **Titoli e nomi stranieri** vengono letti nella loro lingua dallo [speaker automatico](#speaker-automatico) e dalla [classifica della settimana](listeners.md#classifica-della-settimana). Fa tutto da solo: una voce italiana dice "Another Brick in the Wall" in inglese, e una inglese dice "La donna cannone" in italiano.
- **Come legge**: con calma, normale o con energia.
- **Leggi con cura**, dalla versione 1.18.0: sotto la scelta della voce. Legge ogni frase fino a quattro volte e tiene la lettura che si muove di più come una persona che legge, lascia le pause che lascerebbe una persona, e dà alla voce la leggera equalizzazione di una radio, senza eco. I due piccoli altoparlanti lì accanto fanno sentire il tuo testo **Come al solito** e **Con cura**, uno dopo l'altro. In quello che hai già è spento, finché non lo accendi. Per la stessa frase usa fino a quattro volte il processore, e la stessa memoria. Se manca poco a quando deve andare in onda, o c'è un altro testo che aspetta, fa meno letture.
- **Dai enfasi**: seleziona delle parole nel testo e premi il pulsante, oppure scrivi un asterisco per lato: `Stasera, *per la prima volta*, in diretta dalla piazza`.
- **Leggile in**: per le parole di un'altra lingua in un testo tuo. Diventano `[en: Happy new year]`, con le due lettere della lingua.
- **Insegnale a dire una parola**: quando una voce sbaglia un nome, scrivi il nome e come si pronuncia. Vale per tutte le voci della stazione, e **Senti come suona** te lo fa sentire subito. Le persone continuano a leggere il nome vero.

Dalla versione 1.18.0 date, anni, orari e unità di misura si leggono in italiano e in inglese come li dicono le persone: "14 febbraio 2027" diventa "quattordici febbraio duemilaventisette", "gli anni 90" diventa "gli anni novanta", "35 km/h" diventa "35 chilometri all'ora".

Che cosa chiedono al server: circa 1 GB di memoria mentre leggono, restituito dopo due minuti di silenzio, e uno o due core del processore per meno tempo di quanto dura la frase. Se la memoria è poca, OpenRegia lo dice e parte con una voce semplice.

Le voci naturali sono [Supertonic 3](https://huggingface.co/Supertone/supertonic-3) di Supertone, con licenza OpenRAIL-M. Una stazione può usarle, anche per guadagnare, ma non per ingannare: chi ascolta deve poter sapere che la voce non è una persona. Per questo, quando ne usi una, in fondo alla pagina pubblica c'è scritto che alcune voci sono fatte da un computer.

## Notizie

Dalla versione 1.7.0 un annuncio può leggere le notizie. Scrivi il testo e premi **Le notizie** tra i pezzi da aggiungere, poi in **Da dove arrivano le notizie** scrivi gli indirizzi, fino a sei: il feed RSS o Atom di ogni sito. Quasi tutti i siti di notizie ne hanno uno.

- **Quante notizie** arriva a dieci. Con più di un sito si alternano, a partire dalle più recenti. Quello che ha più di un giorno resta fuori.
- **Anche le prime righe** legge l'inizio di ogni notizia, non solo il titolo.
- **Un jingle prima** e **Musica sotto la voce**, in **Jingle e musica**, lo fanno sembrare un notiziario: la musica si abbassa sotto la voce e finisce con lei. Funzionano con tutti gli annunci.
- Quando non ci sono notizie, o i siti non rispondono, non va in onda niente.

OpenRegia legge i titoli come sono e non cambia niente. Le parole sono di chi le ha scritte: usa siti che lo permettono.

### La redazione

_Dalla versione 1.18.0._ Le notizie della tua stazione, scritte da voi: **Programmazione > Redazione**, per chi può usare lo Studio. Tutti scrivono sulla stessa pagina, e agli orari che scegli qualcuno legge in onda le notizie ancora valide.

1. Premi **Scrivi una notizia** e di' fino a quando vale: tutto oggi, fino a domani sera, per una settimana, fino a un momento che scegli tu, o finché non la togli. Quando il suo tempo è finito nessuno la legge più, e la trovi sotto **Non si leggono più**.
2. Mettile in ordine: prendi una notizia dalla maniglia e spostala. Si leggono dall'alto.
3. Premi **Nuovo giornale radio** e scegli gli orari, i giorni, quante notizie al massimo, e cosa si dice prima e dopo. Lo fa una volta sola chi si occupa della programmazione.

Chi legge:

- **Una voce sintetica**, una di quelle degli [annunci](#annunci). Il suono si prepara qualche minuto prima, così è pronto in tempo anche su un server piccolo.
- **Tu, dal telefono.** Premi **Leggilo tu**: le notizie riempiono lo schermo a caratteri grandi, e registri mentre leggi. La tua voce va in onda al prossimo orario, una volta. Se qualcuno corregge o elimina una notizia dopo che hai registrato, la registrazione non si usa: la voce sintetica legge il testo nuovo, oppure registri di nuovo.
- Con **Solo una persona**, se nessuno ha registrato non va in onda niente. Mezz'ora prima, un messaggio su Telegram lo ricorda a chi usa lo Studio e l'ha collegato.

**Da altri siti** mostra i titoli dei siti di cui ti fidi: fino a sei indirizzi, dello stesso tipo di sopra. Ti vengono solo proposti: **niente di quello che arriva da fuori va in onda finché qualcuno non preme Aggiungi**, lo legge e lo salva. Scrivilo con parole tue e di' da dove viene: le parole sono di chi le ha scritte.

Buono a sapersi:

- Il giornale radio aspetta la fine del brano. Con **In punto** lo interrompe.
- Se non ci sono notizie da leggere, non va in onda niente. Lo stesso se c'è qualcuno in diretta, o se è in onda qualcosa che dura più di un quarto d'ora: sotto il giornale radio leggi com'è andata l'ultima volta.
- Dai tre puntini lo mandi in onda in qualsiasi momento, **Trasmetti adesso** o **Dopo questo brano**. **Senti come suona** è solo per te.
- Una stazione può avere fino a 200 notizie insieme, ciascuna di 600 caratteri, e un giornale radio ne legge fino a 20.

## Speaker automatico

Dalla versione 1.7.0, nella pagina **Annunci**, **Una voce parla tra un brano e l'altro** dà alla stazione uno speaker per quando non c'è nessuno. Dice che cosa è passato, che cosa arriva, chi ha chiesto un brano, il nome della stazione e l'ora.

- **Scegli cosa dice** apre le sue scelte: la voce, ogni quanti brani, le ore e i giorni, e **Frasi tue**, una per riga. Ne dice una alla volta, a turno.
- **Sopra l'inizio del brano** lascia andare le ultime parole sulla musica che comincia.
- **Fermati appena prima che cominci il canto**, dalla versione 1.12.0, fa arrivare l'ultima parola appena prima che qualcuno canti, nei brani in cui OpenRegia [conosce quel punto](studio.md#parlare-fino-allattacco). Una frase lunga comincia prima del brano e finisce sopra, una corta finisce prima. Dove non si sa, valgono come sempre i secondi scritti sopra. All'inizio è spento.
- **Adesso direbbe** mostra le parole, e **Fallo parlare ora** lo prova in onda.
- Sta zitto durante le dirette e vicino a jingle e annunci. Le frasi cambiano ogni volta, e parla la lingua della sua voce.
- Con una [voce naturale](#voci-naturali) dice titoli e nomi nella loro lingua, e dà enfasi al titolo che sta per arrivare.

Notizie e speaker usano la stessa voce degli annunci, quindi serve anche a loro il contenitore aggiuntivo.

## Fabbrica dei jingle

Dalla versione 1.12.0, in **Programmazione > Fabbrica dei jingle**, una frase diventa un jingle: la scrivi, scegli chi la dice, la musica sotto la voce e un effetto sonoro.

1. In cima alla pagina scrivi il **Motto** della radio, cioè il suo slogan. È lo stesso della tua pagina pubblica.
2. Premi **Nuovo jingle** e scrivi **Che cosa dice**. **Motto** e **Il nome della stazione**, sotto il testo, aggiungono le parole che possono cambiare.
3. Scegli la voce, **Come suona la voce** (com'è, con l'eco, in una grande sala, più profonda, come da un vecchio telefono), un **Effetto sonoro** e, se vuoi, la **Musica sotto la voce**, da uno qualsiasi dei tuoi brani e dal secondo che preferisci. La musica si abbassa mentre la voce parla.
4. **Senti come suona**, e cambia quello che non ti piace. Poi premi **Crea il jingle**.
5. Di' dove suona: da solo in una playlist, uno ogni tanti brani, oppure su un [pulsante in Studio](studio.md#pulsantiera-dei-jingle).

**Quando cambia il motto**, premi **Cambia il motto**: tutti i jingle che lo dicono si rifanno insieme, uno dopo l'altro. Ognuno resta al suo posto nelle playlist e sui pulsanti, e suona com'era finché il nuovo non è pronto. Se cambi il motto o il nome della radio dalle **Impostazioni**, non succede niente da solo: la pagina ti dice quanti jingle dicono ancora le vecchie parole, e **Rifalli** fa il resto. Se ci ripensi, tutto il cambiamento [torna indietro con un pulsante](undo.md).

Buono a sapersi:

- Le voci sono quelle degli [annunci](#annunci), quindi serve il contenitore aggiuntivo. Senza, i jingle che hai già continuano a suonare, ma non se ne possono creare di nuovi.
- Un jingle è un tuo brano come gli altri, nella cartella `Jingles` di **Musica**, in MP3. Non suona mai come una canzone, nemmeno se una playlist prende tutta la tua musica.
- Gli effetti li crea OpenRegia, quindi nessuno ha diritti su di loro. La musica sotto la voce la scegli tu: usa musica che puoi trasmettere.
- Una radio può averne fino a 200, e ognuno può dire fino a 300 caratteri.

## La tua voce tra due brani

Un DJ che non può esserci può parlare lo stesso tra un brano e l'altro. Nella **Coda**, o in una playlist suonata in ordine, premi il microfono tra due brani: **Registra un lancio**.

- **Senti come finisce** e **Senti come inizia** fanno ascoltare gli ultimi secondi del brano prima e i primi di quello dopo, così sai su che cosa parli.
- **Parla sopra l'inizio del brano dopo** fa entrare la musica piano sotto le tue ultime parole, e la alza mentre finisci.
- Funziona anche dal telefono.

Nella coda la tua voce va in onda una volta, in quel punto. Se quando finisci quel brano è già passato, la registrazione non si perde: la trovi in **Musica**. In una playlist resta, e va in onda ogni volta che passano quei due brani. Funziona solo nelle playlist suonate in ordine: nelle altre nessuno sa che cosa c'è prima.

## Il pubblico sceglie il prossimo brano

Dalla versione 1.7.0 si può votare che cosa suona dopo. Si accende in **Impostazioni > Cosa possono fare gli ascoltatori > Scegli il prossimo brano**: ogni tot brani, due, tre o quattro canzoni compaiono sulla pagina pubblica, e quella con più voti suona subito dopo. Ogni persona ha un voto, e può cambiarlo.

- **Vengono da** decide tra quali canzoni si sceglie: tutte quelle che si possono richiedere, o una sola playlist. OpenRegia lascia fuori quello che è passato da poco, e non propone due volte lo stesso artista se ce n'è un altro.
- **Voti anche dai commenti**: chi guarda una [diretta video](live-video.md#commenti-delle-dirette) vota scrivendo 1, 2, 3 o 4, sulle piattaforme di cui si possono leggere i commenti.
- **Mostra il voto nel video in diretta** mette le canzoni e i loro voti nell'immagine, dappertutto.
- Il voto si chiude una ventina di secondi prima della fine del brano. Se nessuno vota, la coda va avanti com'era. Durante le dirette, e con i brani più corti di circa 50 secondi, non si vota.

## Voti che contano

Chi ascolta può votare il brano in onda, se accendi i voti nelle impostazioni della pagina pubblica. **Quanto contano i voti**, nelle impostazioni della stazione, decide che cosa succede dopo: con «Per niente» sono solo un numero, con «Molto» i brani che piacciono tornano chiaramente prima.

Nessun brano sparisce e nessuno prende il sopravvento: i limiti sulle ripetizioni di brani e artisti restano gli stessi. Contano i voti degli ultimi sei mesi, e un paio di voti spostano pochissimo: una persona da sola non può scegliere la musica. La coda ti dice quando un brano è lì perché piace.
