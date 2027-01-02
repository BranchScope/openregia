# L'orologio della radio e la prova generale

_Dalla versione 1.10.0._ Due pagine in **Programmazione > Palinsesto**, accanto al calendario. Il calendario dice quale playlist c'è a una certa ora. L'**Orologio** dice cosa succede dentro quell'ora, e la **Prova generale** mostra cosa andrebbe in onda, prima che succeda.

## L'orologio

Disegni una volta un'ora tipo, e la radio la fa da sola in tutte le ore che scegli: la sigla a :00, un successo a :02, le notizie a :30.

![La pagina Orologio: la ruota di un'ora con gli spicchi colorati, l'elenco dei momenti e la settimana con le ore in cui vale](../img/it/clock.webp)

1. Apri **Orologio** e premi **Nuovo orologio**.
2. Tocca la ruota dove deve andare in onda qualcosa, oppure premi **Aggiungi un momento**. Ogni momento ha il suo minuto e quello che suona: brani di una playlist, un annuncio o la rotazione di sempre. Per la sigla fai una playlist con dentro solo quella.
3. In **Quanto** scegli quanti brani di fila, oppure **Fino al prossimo cambio** per andare avanti fino al momento dopo.
4. In **Quando vale** colora le ore della settimana. Nelle altre la radio suona come sempre.

- **In punto** sfuma il brano in onda a quel minuto. Se è spento, il momento aspetta che il brano finisca.
- Per arrivare puntuale senza tagliare niente, OpenRegia guarda l'orologio con dodici minuti di anticipo e sceglie brani della durata giusta.
- Se un momento non può partire, per esempio perché c'è un DJ in diretta, va in onda dopo. Passato un quarto d'ora si salta: le notizie delle e mezza alle meno dieci non servono più.
- Il brano chiesto da un ascoltatore, quando lo accetti, lascia passare prima i momenti dell'orologio. Se uno è in punto e taglierebbe il brano, il brano va in onda dopo.
- Ogni ora ha un solo orologio: la prende l'ultimo che salvi.
- DJ, sponsor e playlist ogni tot brani vanno avanti come sempre. Anche le regole su canzoni e artisti ripetuti.

Senza un orologio non cambia niente.

## La prova generale

La pagina si apre con le prossime tre ore. Per un altro momento scegli un giorno e un'ora nelle prossime due settimane e premi **Inizia la prova**, oppure premi **Sabato sera**. Nel calendario, **Guarda brano per brano** fa lo stesso per il giorno che stai guardando. In un secondo leggi cosa andrebbe in onda, fino a 24 ore, minuto per minuto. Tocca un brano per leggere perché è stato scelto e per aprire la playlist da cui arriva.

In alto, **Cosa controllare** elenca quello che è meglio sistemare prima:

- un buco, con niente da trasmettere;
- una canzone o un artista che torna troppo presto;
- due playlist o due programmi alla stessa ora;
- una playlist in programma senza brani;
- un momento dell'orologio che arriva tardi, o mai;
- uno sponsor che non avrebbe tutti i suoi passaggi.

La calcola lo stesso programma che sceglie la musica per davvero, su una copia dei suoi appunti: in onda non cambia niente e nessun brano viene consumato. Resta un esempio, perché playlist casuali, richieste, voti e dirette possono cambiarlo. Gli orari e l'ordine dell'orologio restano come li vedi.

## I periodi speciali

_Dalla versione 1.19.0._ **Programmazione > Palinsesto > Periodi speciali.** Prepara la programmazione di Natale, di un festival o dell'estate quando hai tempo. Inizia nella data che dici, e quando finisce torna tutto com'era.

1. Fai quello che ti serve e lascialo spento: la playlist con le canzoni di Natale, l'orologio delle feste. Restano spenti per il resto dell'anno.
2. Apri **Periodi speciali** e premi **Prepara un periodo**. Scrivi il nome, quando inizia e l'ultimo giorno. Se finisce a mezzanotte, l'ultimo giorno è compreso per intero.
3. Scegli solo quello che cambia rispetto al solito:
   - **Playlist**: accese nei loro orari, accese in altri orari, o spente. Con **La musica di sempre si ferma** suonano solo le playlist accese qui, e i jingle.
   - **Orologi**: uno acceso qui viene prima di quelli di sempre, nelle sue ore.
   - **DJ**: altri turni, o nessuno.
   - **Tema** della pagina pubblica: lo indossa per tutto il periodo. I jingle sono playlist, quindi quelli di Natale si accendono come le altre.
4. Premi **Guarda brano per brano**: la prova generale mostra il periodo come andrebbe in onda, anche se mancano mesi o se non hai finito di prepararlo.
5. Accendi **È pronto**. Fino ad allora, nella data scelta non succede niente.

Quando inizia e quando finisce, chi può vedere i resoconti riceve un messaggio sul [telecomando su Telegram](remote-control.md). Il calendario mostra già i giorni del periodo come saranno.

- **Fermalo adesso** riporta subito tutto com'era. Anche eliminarlo.
- **Riusalo l'anno prossimo**, nel suo menu, ne fa una copia nelle stesse date di un anno dopo. È una bozza, così la guardi con calma.
- Due periodi possono stare uno dentro l'altro, come Capodanno dentro Natale. Dove cambiano la stessa cosa decide l'ultimo iniziato. Quando finisce, torna l'altro.

**Da sapere**

- Niente di quello che hai impostato viene riscritto. Un periodo ci sta sopra finché dura, quindi non c'è niente da rimettere a posto, nemmeno se il server era spento quando è finito.
- Mentre è in corso, le pagine di playlist, palinsesto, orologio, DJ e pagina pubblica lo dicono in alto. Quello che cambi lì è la programmazione di sempre, e lo senti quando il periodo è finito.
- Il brano in onda non viene tagliato: la nuova programmazione comincia dal successivo. Una playlist o un orologio in punto arrivano comunque in punto.
- La prova di un giorno lontano più di due settimane non sa cosa sarà andato in onda fino ad allora: le canzoni possono tornare prima di quanto farebbero davvero.
- Le serate degli [eventi](shows.md) restano dove sono, e gli sponsor continuano. Anche le playlist che hanno come orario la data di un solo giorno, come una [puntata a pezzi](going-live.md): **La musica di sempre si ferma** non le tocca.
- Un periodo dura al massimo un anno. Date e ore sono quelle della stazione.

## Il canale di prova

_Dalla versione 1.14.0._ **Programmazione > Palinsesto > Canale di prova.** Un indirizzo nascosto dove ascolti quello che non è ancora in onda: sul computer, sul telefono, in auto. La stazione va avanti come sempre, e nessun altro se ne accorge.

1. Scegli cosa ascoltare: una **playlist**, oppure **un orario del palinsesto** entro due settimane.
2. Scegli il suono: quello della stazione o un altro. Da **Audio > A orecchio**, il pulsante **Ascoltalo sul telefono o in auto** apre il canale per un'ora con il suono che stai facendo, prima di salvarlo.
3. Scegli per quanto funziona l'indirizzo, da 1 a 24 ore, e premi **Apri il canale di prova**.
4. Ascolta nella pagina, o inquadra il quadrato con il telefono. **Salta il brano** passa al successivo.

Senti i brani come andrebbero in onda: la dissolvenza, i passaggi che hai sistemato, il volume e il trattamento del suono sono gli stessi.

**Da sapere**

- L'indirizzo contiene un lungo codice casuale. Chi ce l'ha può ascoltare senza accedere, quindi mandalo solo a chi deve sentirlo. **Chiudi** lo ferma subito.
- Un canale per ogni stazione: quando ne apri un altro, l'indirizzo di prima smette di funzionare. Possono ascoltarlo insieme fino a cinque persone, e su un server possono suonare tre canali alla volta.
- Finché nessuno ascolta non consuma niente: il suo motore audio parte con la prima persona, in un secondo o due, e si ferma mezzo minuto dopo l'ultima. Chi arriva dopo lo sente dall'inizio.
- Un orario del palinsesto è una previsione, come la prova generale: ascolti tre ore, senza le dirette e gli stream esterni. Di una playlist ascolti al massimo 200 brani. Poi ricominciano.
- Chi ascolta lì non conta tra gli ascoltatori, e i brani non entrano nella cronologia.
- L'indirizzo non sopravvive a un riavvio o a un aggiornamento di OpenRegia: aprilo di nuovo.

## La rotazione di una grande radio

_Dalla versione 1.12.0._ **Programmazione > Palinsesto > Rotazione.** Le novità passano spesso, poi sempre meno, poi diventano classici. È così che le grandi radio fanno conoscere una canzone, e qui va avanti da sola.

1. Scegli quanta musica nuova vuoi: **Un po' di novità**, **Come una grande radio** o **Successi a ripetizione**. Sotto ognuna leggi per quante settimane e quante volte al giorno.
2. Guarda **I brani che hai già**. Se hai appena riempito la libreria, lascia **Sono tutti classici**: le novità sono i brani che aggiungi da oggi in poi. Altrimenti contano dal giorno in cui sono arrivati, e un brano con un anno più vecchio dell'anno scorso parte come classico.
3. Premi **Salva**.

Da quel momento un brano nuovo parte dal primo gruppo, va avanti quando finiscono le sue settimane, e dopo l'ultimo gruppo è un classico. I classici passano nel tempo che resta, che è almeno un quarto della giornata.

- In **Cambia i gruppi, le settimane e i passaggi al giorno** ci sono i numeri: fino a sei gruppi, ognuno con il suo nome.
- **Le novità, brano per brano** dice in quale gruppo è ogni brano, fino a quando, e quante volte è passato nelle ultime 24 ore. Lì sposti un brano a mano. **Sposta un brano** riporta un brano vecchio tra le novità, o rende un classico un brano nuovo.
- Con la rotazione accesa, l'AutoDJ non mette mai lo stesso artista due volte di fila, né due brani troppo simili per velocità, tonalità ed energia, finché c'è altro da mettere: con un artista solo non c'è scelta. Possono farlo anche la richiesta di un ascoltatore, l'orologio, o un brano che metti in coda a mano.
- Lavora sulle playlist di brani che suonano in generale o a certe ore. I jingle, le playlist in ordine e quelle che suonano ogni tot brani vanno avanti come sempre. Anche l'orologio, gli sponsor, le richieste e i pesi tra le tue playlist. I voti contano solo tra i classici.
- Se chiedi più passaggi di quanti ne stanno in una giornata, la pagina ti dice di quanto rallenta ogni brano.
- Con pochi artisti le novità passano un po' meno di quanto chiedi, perché aspettano che il loro si sia riposato. In una prova con 30 brani e otto artisti, una novità che doveva passare cinque volte al giorno è passata in media quattro volte e mezzo, e tra tre e sei.

Si spegne con **Nessuna rotazione**: ogni brano torna a passare quanto dice la sua playlist.

## L'energia della giornata

_Dalla versione 1.12.0._ **Programmazione > Palinsesto > Energia della giornata.** Disegna quanto dev'essere calma o carica ogni ora: piano al mattino, forte il sabato sera. La musica la segue.

1. Scegli un giorno e disegna sulla curva con il dito o con il mouse. Con la tastiera, destra e sinistra scelgono l'ora, su e giù la cambiano. C'è una settimana già disegnata da cui partire, e **Uguale tutti i giorni** copia il giorno che stai guardando.
2. Accendi **La musica segue la curva** e premi **Salva**.

Il server allora ascolta i brani delle tue playlist, una volta ciascuno, quando ha tempo libero: circa un secondo a brano su un computer normale, e si ferma ad aspettare mentre qualcuno è in diretta. La pagina dice quanti ne mancano. Finché un brano non è misurato, conta come uno nel mezzo.

- I numeri confrontano i tuoi brani tra loro: 0 è il più calmo che hai, 100 il più carico. In **Cosa vuol dire calmo e carico, con la tua musica** ne ascolti qualcuno di ogni tipo.
- Il server guarda quante cose succedono ogni secondo, quanto è brillante il suono e quanto poco riposa. Il volume del file non conta. Non è il gusto di una persona: una canzone commovente ma sommessa per lui è calma.
- La curva sceglie tra i brani che possono passare in quel momento. Le playlist, l'orologio, la rotazione e i limiti sulle ripetizioni vengono prima, quindi con poca musica può solo avvicinarsi.
- Le lineette sulla curva sono i brani passati davvero in quel giorno della settimana, l'ultima volta. Tocca un'ora per leggere quali.

È stata provata su suoni fatti apposta, da una ninna nanna a una pista da ballo, e non su una libreria di musica vera. Se un brano ti sembra fuori posto, gli esempi nella pagina sono il modo più rapido per vedere come sono stati capiti i tuoi.

## I passaggi, ascoltati prima

_Dalla versione 1.12.0._ **Programmazione > Palinsesto > Passaggi.** Ascolta come si uniscono i brani di domani, in pochi minuti, e sistema i passaggi che non ti piacciono.

1. La pagina si apre con un'ora di domani mattina. Se vuoi scegli un altro giorno, un'altra ora o un tempo più lungo.
2. Premi **Ascoltali tutti**. Di ogni coppia senti gli ultimi otto secondi di un brano e i primi otto del successivo, con la dissolvenza e il suono della tua radio. Per prepararne uno ci vogliono un secondo o due, e il prossimo si prepara mentre ascolti.
3. Se uno non ti piace, premi **Sistema**. Scegli per quanto i due suonano insieme, dove finisce il primo e dove comincia il secondo. Con **Ascolta come viene** lo senti prima di salvare.

Quando salvi, scegli fin dove vale:

- **Solo quando questi due si incontrano**: ogni volta che il secondo segue il primo. Lo trovi nell'elenco **I passaggi che hai sistemato**, e puoi tornare all'automatico quando vuoi.
- **Sempre, per tutti e due i brani**: il primo finisce sempre così, e il secondo comincia sempre lì. Cambia i due brani, come fa la loro finestra in **Musica**, e serve il permesso sulla musica. Non c'è per due brani mixati a tempo.

**Buono a sapersi**

- È una previsione, come la prova generale. Una richiesta, una diretta o il caso possono cambiare gli incontri. Quello che sistemi vale ogni volta che quei due si incontrano, domani o tra un mese.
- L'elenco mostra ogni coppia una volta sola, al massimo sessanta, con quante volte si incontrano. I jingle restano fuori, se non li accendi.
- Con la dissolvenza intelligente, due brani tutti e due molto forti suonano uno dopo l'altro: lo senti anche nell'anteprima.
- Mentre OpenRegia si aggiorna i brani passano uno dopo l'altro, senza dissolvenza: allora quello che hai sistemato dice solo dove finisce il primo e dove comincia il secondo.
- Non si prepara niente finché non premi un pulsante, e uno alla volta. Quello che è stato preparato si cancella dopo un giorno.

## Una settimana in dieci minuti

_Dalla versione 1.20.0._ In **Programmazione > Palinsesto > Una settimana in dieci minuti** rispondi a poche domande, e un'intera settimana è pronta: playlist che si riempiono da sole, i loro orari, gli orologi con i jingle, l'energia della giornata. La correggi, guardi come andrebbe, e solo dopo la mandi in onda. Fino ad allora non cambia niente, e la bozza aspetta nel tuo browser anche se lasci la pagina.

**Le domande.** Che tipo di radio è, chi ascolta soprattutto, quanto si parla, quante canzoni nuove. Chiuse lì sotto, per chi ne ha bisogno:

- **Generi che non passano mai**
- **Canzoni nella nostra lingua**: un brano non dice in che lingua è, quindi indichi la cartella o il genere dove sono i tuoi, e ogni quanto tornano
- **Chi va in diretta, e quando**: i DJ devono esserci già, in **Dirette > DJ e registrazioni**. Gli orari che hanno oggi restano come sono. Finché non si collegano, va avanti la musica della settimana
- **Quello che hai già**: quello che è spuntato resta in onda ai suoi orari, e la settimana lascia liberi quei minuti. Le playlist dei tuoi programmi sono spuntate fin dall'inizio

**La settimana.** OpenRegia guarda la tua musica: quali generi ci sono, di che anni, quante ore, quanta energia. Ogni parte della giornata riceve la musica adatta, e dove ce n'è troppo poca lo dice invece di far finta di niente. Scrive, per esempio, che una playlist ha 3 ore di musica per 7 ore al giorno.

Per cambiarla, scegli una musica e trascina sopra le ore. Con la tastiera le frecce spostano, la barra spaziatrice colora, e le frecce con Maiusc colorano mentre vai. I nomi delle playlist si cambiano in **Le playlist di questa settimana**.

**Provala, brano per brano** mostra tre ore di un giorno qualsiasi, come fa la [prova generale](#la-prova-generale).

**Mandala in onda** elenca cosa si spegne, e chiede conferma. È una modifica sola: **Annulla** nel messaggio, o in **Radio > Registro**, la riporta indietro tutta. Le playlist e gli orologi che avevi si spengono, non si eliminano mai. Da lì in poi tutto quello che la settimana ha fatto ha la sua pagina, come le cose fatte a mano.

Cosa sapere:

- le parti della giornata hanno musica diversa solo se i brani dicono il loro genere, o il loro anno per **Le canzoni di una volta**. Altrimenti tutta la settimana suona la stessa musica, e cambia solo l'energia
- per conoscere l'energia di un brano il server deve ascoltarlo. Lo fa piano, quando la settimana è in onda: con migliaia di brani ci mette giorni
- i file parlati si riconoscono dal genere (podcast, parlato, intervista e simili), e passano agli stessi minuti di ogni ora
- annunci, sponsor, periodi speciali e jingle con orari propri non vengono toccati
- dalle 50 ore di musica in su, chi ascolta tutto il giorno non si accorge che i brani tornano
