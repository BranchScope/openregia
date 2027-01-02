# OpenRegia e AzuraCast

[AzuraCast](https://www.azuracast.com) ha mostrato che chiunque può tenere una radio sul proprio server, e OpenRegia si ispira a lui. L'idea è la stessa: una sola installazione, più stazioni, tutto dal browser. Il motore è nuovo, scritto in Go e React, e non contiene codice, testi o grafica di AzuraCast.

Questa pagina confronta OpenRegia 1.19.0 con AzuraCast 0.24.5, com'erano a gennaio 2027. Se qualcosa è sbagliato o è cambiato, [diccelo](https://github.com/BranchScope/openregia/issues).

## Che cosa aggiunge OpenRegia

| | OpenRegia | AzuraCast |
|---|---|---|
| [Diretta video](live-video.md) su YouTube, Twitch, Telegram, Instagram e altri | Sì, disegnata da OpenRegia, con i testi e i video dei tuoi brani | Con un progetto a parte |
| Diretta video sulla pagina pubblica | Sì, la disegna il dispositivo di chi guarda | No |
| [La diretta video creata dal tuo computer](live-video.md#creato-dal-tuo-computer) | Un piccolo programma usa la sua scheda grafica, e se si spegne riprende il server | No |
| [Chiamate su Telegram e Discord](calls.md) | Un bot ci suona la stazione | No |
| Quante persone ti seguono altrove | Telegram, YouTube, Twitch, Kick, Discord | No |
| [Ospiti in diretta](shows.md#ospiti-in-diretta) | Dal loro browser, con un link, o da un numero di telefono (beta) | No |
| [Uno studio per due](going-live.md#due-conduttori-con-la-stessa-regia) | Due conduttori in due posti con la stessa regia | No |
| [Andare in diretta da OBS](going-live.md#da-obs-e-altri-programmi-video) | Il suono in radio e le immagini nella diretta video, con RTMP, SRT o WHIP | Solo il suono, da programmi che trasmettono verso Icecast o Shoutcast |
| [Andare in diretta dal telefono](going-live.md#dal-telefono-con-una-linea-che-va-e-viene) | La registrazione non ha buchi se cade la linea | Dalla pagina dei DJ |
| [Titoli, immagini e il tuo schermo](going-live.md#titoli-immagini-e-il-tuo-schermo-nel-video) nella diretta video | Sì, li mette insieme il tuo browser | No |
| [Scaletta e gobbo](going-live.md#la-scaletta-e-il-gobbo) | Sì, con il gobbo sul telefono | No |
| [Telecamere](shows.md#telecamere) di chi conduce e degli ospiti nel video | Sì, dove le vuoi tu | No |
| [Programmi](shows.md) | Una pagina per ognuno, puntate passate, avvisi sul telefono | Palinsesto sulla pagina pubblica |
| [Sponsor](between-the-songs.md#sponsor) | Tante volte al giorno, concorrenti lontani, resoconto da consegnare | Con playlist da preparare a mano |
| [Orologio della radio](clock.md#lorologio) | Un'ora tipo disegnata su una ruota | Playlist a un certo minuto di ogni ora |
| [Una settimana in dieci minuti](clock.md#una-settimana-in-dieci-minuti) | Poche domande, e playlist, orari e orologi sono pronti, fatti con la tua musica | No |
| [Se chi conduce non c'è](studio.md#se-chi-conduce-non-cè) | Una playlist, una replica o una puntata a pezzi, dopo i minuti che dici tu | Va avanti la solita musica |
| [Prova generale](clock.md#la-prova-generale) | Che cosa andrebbe in onda un altro giorno, con le cose da sistemare | I brani in coda |
| [La rotazione di una grande radio](clock.md#la-rotazione-di-una-grande-radio) | La musica nuova passa spesso, poi sempre meno, e invecchia da sola | Playlist con un peso e un orario |
| [L'energia della giornata](clock.md#lenergia-della-giornata) | Una curva disegnata ora per ora, e la musica la segue | No |
| [I passaggi, ascoltati prima](clock.md#i-passaggi-ascoltati-prima) | Quelli di domani, in pochi minuti, e sistemi quello che non ti piace | No |
| [Una pubblicità per ogni zona](between-the-songs.md#una-pubblicità-per-ogni-zona) | Chi ascolta da Milano sente uno sponsor, chi ascolta da Napoli un altro | No |
| [Annunci](between-the-songs.md#annunci) | Una voce naturale dice l'ora, il meteo o il tuo testo, con i nomi stranieri nella loro lingua | No |
| [Fabbrica dei jingle](between-the-songs.md#fabbrica-dei-jingle) | Una frase, una voce, la musica e un effetto; rifatti tutti se cambia lo slogan | No |
| [Voce tra due brani](between-the-songs.md#la-tua-voce-tra-due-brani), registrata prima | Sì, sentendo la fine dell'uno e l'inizio dell'altro | No |
| [Video brevi](shows.md#video-brevi-per-i-social) dalle registrazioni, con le parole scritte | Sì, tutto sul tuo server | No |
| [Montare una registrazione dalle parole](shows.md#montare-una-registrazione-dalle-parole) | Cancelli una frase, e sparisce anche dal suono | No |
| [Un banco di montaggio](desk.md#il-banco-di-montaggio) | Voce, musica ed effetti su 12 tracce al massimo, nel browser | No |
| [Registrazioni che suonano bene da sole](going-live.md#registrazioni-che-suonano-bene-da-sole) | Via il rumore, voci allo stesso volume, musica più bassa sotto chi parla | No |
| [Programmi in comune](shows.md#programmi-in-comune-con-altre-radio) fra due stazioni | Un link: la tua passa sull'altra quando il programma comincia davvero, e torna quando finisce | Una playlist che trasmette l'indirizzo di uno stream a orari fissi |
| [Locandine](shows.md#locandine) prima di ogni programma | Sì, partono da sole | No |
| [Un posto solo per pubblicare](posts.md) | Una puntata o un video breve su YouTube, Telegram e Mastodon insieme, dopo il tuo sì | Messaggi su ciò che è in onda |
| [Telecomando](remote-control.md) su Telegram | Sì | No |
| [Studio nel browser](studio.md) | Due piatti, microfono, pulsanti dei jingle, suoni per la voce, messaggi vocali degli ascoltatori | Due piatti e un microfono |
| [Parlare fino all'attacco](studio.md#parlare-fino-allattacco) | I secondi che mancano al canto, per te e per il presentatore automatico | No |
| [Playlist che si riempiono da sole](playlists.md) | Da regole su genere, anno, passaggi, voti e altro | Dalle cartelle |
| [La stessa registrazione due volte](playlists.md#la-stessa-registrazione-due-volte) | Riconosciuta dal suono; la copia che tieni prende il posto delle altre | Riconosciuta da titolo e artista |
| [File che hanno qualcosa che non va](playlists.md#file-che-hanno-qualcosa-che-non-va) | Falsi 320 kbit/s, tagliati, distorti, con un canale muto | I file che non riesce a leggere |
| [Dettagli che mancano](playlists.md#dettagli-che-mancano) | Anno, genere, copertina e codici da un'enciclopedia libera, da accettare | La copertina, da MusicBrainz o Last.fm |
| [Cercare la musica](find-music.md) che non hai ancora | Da una ricerca o dal link di una playlist, se lo attivi | No |
| [La posta degli artisti](artists.md) | Mandano i brani da una tua pagina e dichiarano di averne i diritti, e tu dici sì o no | No |
| [Mix a tempo](playlists.md#mixare-come-un-dj) | Sì, con brani che stanno bene insieme | Dissolvenze in base al volume |
| [Speaker automatico](between-the-songs.md#speaker-automatico) e [notizie](between-the-songs.md#notizie) | Sì | No |
| [La redazione](between-the-songs.md#la-redazione) | Le vostre notizie su una pagina, ognuna con la sua scadenza, lette in onda all'ora giusta | No |
| [Automazioni](automations.md) | Quando succede una cosa, ne fa un'altra anche nella stazione | Webhook verso altri servizi |
| Voti di chi ascolta | Possono far tornare prima un brano, o [scegliere il prossimo](between-the-songs.md#il-pubblico-sceglie-il-prossimo-brano) | No |
| [Obiettivi e grazie](goals.md) per chi sostiene la stazione | Una barra e i nomi, sulla pagina e nel video | No |
| [Quiz, dediche e classifica della settimana](listeners.md) | Sulla pagina, nei commenti delle dirette e in onda | No |
| [Prova d'ascolto](listeners.md#prova-dascolto) | Chi ascolta sente dieci secondi di un brano nuovo e dice se gli piace | No |
| [I miei brani](listeners.md#i-miei-brani) | Un cuore, una lista che resta senza iscriversi, e [quello che ne impari](statistics.md#cuori) | No |
| [Una chat accanto al player](listeners.md#la-stanza-degli-ascoltatori) | Ogni messaggio aspetta il tuo sì, oppure scegli chi tiene in ordine | No |
| [Eventi](shows.md#eventi) | Con «Ci sarò», il calendario e un promemoria | No |
| [Studio di prova](studio.md#lo-studio-di-prova) | La console vera senza pubblico, e un resoconto alla fine | No |
| [La bacheca della squadra](studio.md#la-bacheca-della-squadra) | Cose da fare, una parola per il turno dopo, appunti su brani e puntate | No |
| [Cercare quello che è stato detto](shows.md#cercare-in-quello-che-è-stato-detto) | In tutte le registrazioni e i podcast, e si ascolta da lì | No |
| [Capitoli di un podcast](shows.md#i-capitoli-di-una-puntata) | A mano, o proposti dalle parole | No |
| [Consenso degli ospiti](shows.md#cosa-si-può-fare-della-registrazione) | Chiesto prima che entrino, e resta scritto | No |
| [Una pagina per ogni sponsor](between-the-songs.md#una-pagina-tutta-loro) | Mandano la pubblicità e leggono i loro risultati | No |
| [La cuffia della regia](studio.md#la-cuffia-della-regia) | Una persona della squadra parla nelle orecchie di chi conduce, e non va in onda | No |
| [I tuoi pulsanti](studio.md#i-tuoi-pulsanti) | Tasti, un pedale, un pad o una tastiera MIDI comandano la console | No |
| [Cambiare conduttore](studio.md#cambiare-conduttore-senza-buchi) | Chi arriva è pronto alla sua console, e la linea passa senza un buco | Uno si scollega, e l'altro si collega |
| [Il pubblico in sala](studio.md#il-pubblico-in-sala) | Vota, applaude e scrive dal telefono, sullo schermo del locale | No |
| [Un mixer completo](studio.md#il-mixer-completo-e-le-tue-cuffie), ripetizioni e brani allo stesso ritmo | Nel browser, anche con un controller MIDI | Due piatti con il volume |
| [Riascoltiamolo](studio.md#riascoltiamolo) | Gli ultimi trenta secondi di nuovo in onda con un tasto | No |
| [Il tasto che ti salva](going-live.md#il-tasto-che-ti-salva) | Butta via quello che è stato detto prima che qualcuno lo senta | No |
| [Una puntata registrata a pezzi](going-live.md#una-puntata-registrata-a-pezzi) | Registri solo quando parli, e ogni brano conta come un passaggio | No |
| [Microfoni che si regolano da soli](shows.md#microfoni-che-si-regolano-da-soli) | Con due ospiti o più | No |
| [Più telecamere](cameras.md) | Fino a sei telefoni, e il video mostra chi parla | No |
| [Sport in diretta](live-sports.md) | Risultato, cronometro e marcatori nel video e sulla pagina | No |
| [Due reti insieme](two-networks.md) | Una cade, e nessuno se ne accorge | No |
| [La trasmissione in altre lingue](languages.md) | Un interprete, a un indirizzo suo | No |
| [Ascoltate insieme](listeners.md#ascoltate-insieme) | Più dispositivi suonano lo stesso istante, senza eco | No |
| [Stazioni che dormono](sound.md#una-stazione-che-dorme) | Si spengono quando non ascolta nessuno, e si svegliano in meno di un secondo | No |
| [Una registrazione di tutto quello che va in onda](reports.md#una-registrazione-di-tutto-quello-che-va-in-onda) | Privata, per tornare a qualsiasi minuto | No |
| [Canale di prova](clock.md#il-canale-di-prova) | Un indirizzo nascosto per ascoltare quello che non è ancora in onda | No |
| [Periodi speciali](clock.md#i-periodi-speciali) | La programmazione di Natale, preparata prima: comincia nel suo giorno e poi tutto torna com'era | Date su ogni playlist |
| [Si aggiorna da solo, di notte](upkeep.md#da-solo-di-notte) | Nell'ora con meno ascoltatori, e torna indietro se una stazione non si sente | No |
| [Aggiornamenti mentre sei in onda](upkeep.md#chi-ascolta-non-se-ne-accorge) | Ascoltatori, dirette video e chiamate vanno avanti, e le pagine aspettano qualche secondo | Il contenitore viene sostituito, e chi ascolta deve ricollegarsi |
| [HTTP/3](upkeep.md#chi-cambia-rete-continua-ad-ascoltare) | Chi passa dal Wi-Fi al 5G non sente un buco | No |
| [Un occhio da fuori](notifications.md#un-occhio-da-fuori) | Un computer su un'altra linea ti avvisa quando il server sparisce | No |
| [Notifiche sul telefono](notifications.md#sul-telefono-senza-unapp-e-senza-telegram), senza un'app | Sì, e ognuno sceglie quali | No |
| [Le impostazioni in un file](backups.md#le-impostazioni-in-un-file) | Un testo che si legge, da confrontare o copiare su un'altra stazione | No |
| [Quali siti possono avere la tua stazione](listeners.md#sui-siti-degli-altri) | Lo scegli tu, e sugli altri si sente un invito a venire sul tuo | No |
| [«Che canzone era?»](listeners.md#che-canzone-era) | Una pagina per ogni giorno, dove si può cercare | Gli ultimi brani |
| [Un negozio, un bar, una sala d'attesa](speakers.md#un-negozio-un-bar-una-sala-dattesa) | Una pagina per il loro tablet, annunci che si sentono solo lì, e un avviso se tace | No |
| [Farsi trovare](listeners.md#farsi-trovare) | Quello che chiede ogni elenco delle radio, pronto da copiare, e il file per le autoradio | No |
| [Casse e TV](speakers.md) | Chromecast e AirPlay dalla pagina pubblica, e una skill per Alexa | No |
| [Tornare indietro](listeners.md#tornare-indietro) mentre si ascolta | Sì, se la stazione lo accende | No |
| [Aspetto della pagina pubblica](themes.md) | Sei temi e un editor con i blocchi da trascinare | Immagini, più CSS e JavaScript scritti da te |
| [Statistiche che danno consigli](statistics.md) | Che cosa fa andare via o restare la gente, e che cosa farci | I brani che fanno guadagnare e perdere più ascoltatori |
| [Il mese in una pagina](statistics.md#il-mese-in-una-pagina) | Per te e per i tuoi sponsor, si manda da sola se vuoi | No |
| [La storia dell'anno](statistics.md#la-storia-dellanno) | Per te, e una per ogni persona che ascolta | No |
| [La memoria della stazione](memory.md) | Chi è stato ospite e di cosa avete parlato, puntata per puntata, e cosa andava in onda un anno fa | No |
| [Vecchie registrazioni](memory.md#vecchie-registrazioni) | I nastri digitalizzati vengono ripuliti, trascritti, datati e divisi, e tu confermi | No |
| [Archivio aperto](memory.md#archivio-aperto) | I pezzi del passato che scegli tu, per tutti, senza la musica | No |
| [Un indirizzo tutto suo per chi ti sostiene](goals.md#un-indirizzo-tutto-suo-per-chi-dona) | Senza pubblicità, o con una qualità solo per lui | No |
| [I tuoi numeri in una pagina, per gli sponsor](sponsors.md#la-pagina-per-i-nuovi-sponsor) | Sempre aggiornati, con un link privato | No |
| [Spazi pubblicitari da vendere](sponsors.md#spazi-da-vendere) | Quelli liberi, i tuoi prezzi, e preventivi in PDF | No |
| [Una lettera ogni settimana](shows.md#la-lettera-della-settimana) | Si scrive da sola, e parte con il tuo sì | No |
| [In un sito WordPress](listeners.md#nel-tuo-sito-wordpress) | Un plugin: otto pezzi scelti da un menu | Un codice da copiare |
| [Quanti ascolteranno](statistics.md#quanti-sabato-sera) | Per ogni ora dei prossimi sette giorni, e un avviso quando sono molti meno | No |
| [Minuto per minuto](statistics.md#la-curva-di-un-programma-e-di-un-episodio) | Chi arriva e chi va via, accanto ai brani e alle parole | Il cambio di ascoltatori a ogni brano |
| [Esperimenti](statistics.md#trattiene-più-persone) | Due orologi, playlist o jingle a giorni alterni | No |
| [Ascolti dei podcast](statistics.md#podcast-contati-bene) | Ogni persona una volta, senza robot, con le regole degli inserzionisti | No |
| [Privacy](privacy.md) | L’informativa si scrive da sola, e i dati di una persona si trovano e si cancellano | Statistiche senza indirizzi |
| Stazioni che si consigliano a vicenda | Sì, agli orari che scegli | Elenco delle stazioni |
| [Annulla](undo.md) | Ogni modifica torna indietro con un pulsante, per 30 giorni | Un registro delle modifiche |
| [In due sulla stessa pagina](control-panel.md#in-due-sulla-stessa-pagina) | Ciò che fa uno arriva all'altro, e nessuno cancella niente | No |
| [Il tuo pannello](control-panel.md#il-tuo-pannello) | Ognuno sceglie cosa vedere, e una casella sola trova tutto e lo fa anche | Uguale per tutti |
| [La guida di ogni pagina](control-panel.md#la-guida-accanto-a-te), dentro il programma | Anche senza internet, e chiedi con parole tue | Sul suo sito |
| [I modelli](backups.md#i-modelli) | Un programma, un orologio o un tema va in un'altra stazione | Si può clonare una stazione intera |
| [Backup che si provano da soli](backups.md#si-apre-davvero) | Una volta a settimana l'ultimo viene aperto davvero | No |
| [Tornare a un certo minuto](backups.md#tornare-indietro) | Sì, con il backup continuo | All'ora di un backup |
| [Server di riserva](standby-server.md) | Va in onda da solo se il primo si ferma | No |
| [Seconda copia della musica](storage.md) | Subentra se il primo archivio non risponde | No |
| [Chiavi e password](encryption.md) degli altri servizi | Cifrate nel database e nei backup, con un codice di recupero | Scritte come sono |
| [Suono codificato solo mentre qualcuno ascolta](sound.md#codificato-solo-mentre-qualcuno-ascolta) | Se vuoi, indirizzo per indirizzo | Sempre codificato |
| [Il suono regolato a orecchio](sound.md#il-suono-della-stazione-regolato-a-orecchio) | Prima e dopo mentre lo muovi, e [uno diverso per ogni indirizzo](sound.md#un-suono-diverso-per-ogni-indirizzo) | master_me o Stereo Tool, uguale per ogni indirizzo |
| [Come suona da loro](sound.md#come-suona-da-loro) | Come da un telefono, da un'auto o dal soffitto di un negozio, e cosa si perde, a parole | No |
| [Cosa sta facendo il server](upkeep.md#cosa-sta-facendo-il-server) | Adesso e negli ultimi sette giorni, con gli avvisi, e per Prometheus | Adesso, e per Prometheus |
| [Quanti ascoltatori regge](upkeep.md#quanti-ascoltatori-regge) | Provato con ascoltatori finti, e dice che cosa cede per primo | No |
| [Che cosa esce adesso](sound.md), misurato | Livelli, bitrate e video in una finestra | Registri di sistema |
| [Una pagina che dice come sta la stazione](upkeep.md#una-pagina-che-dice-come-sta-la-stazione) | Cosa funziona, cosa si è fermato in 90 giorni e i lavori previsti, per tutti | No |
| [Permessi a scadenza](upkeep.md#permessi-a-scadenza) | Una persona entra solo per il fine settimana, e per le cose pericolose si può essere in due | No |
| [Check-up](upkeep.md#check-up) | Un pulsante prova suono, dominio, porte, piattaforme e server | Stato dei servizi, e i log |
| Riavvio di una stazione | Nessuno viene scollegato | Gli ascoltatori vengono scollegati |
| [Passaggio a una versione nuova](upkeep.md#chi-ascolta-non-se-ne-accorge) | La musica continua, nessuno viene scollegato | Gli ascoltatori vengono scollegati |

## Portare qui le tue stazioni

Stazioni, musica, playlist, palinsesto, qualità del suono e DJ arrivano da un backup. I DJ conservano le password, e gli ascoltatori i nomi degli stream.

1. In AzuraCast apri **Amministrazione > Backup** e avvia un backup manuale, senza escludere la musica. Scarica il file.
2. In OpenRegia apri **Stazioni** e premi **Trasloca da AzuraCast**.
3. Scegli il file e aspetta. Ci vuole il tempo di caricare la musica: tieni aperta la pagina.

Alla fine OpenRegia ti dice che cosa ha portato e che cosa conviene guardare. Le stazioni che hai già qui restano come sono.

Che cosa non arriva: le persone che entrano nel pannello, le integrazioni, i podcast, le registrazioni e le statistiche passate. Nemmeno il tuo codice Liquidsoap, perché i due programmi lo usano in punti diversi: copia in **Audio** le parti che ti servono ancora. Le playlist fatte di altre playlist arrivano vuote e spente.

Prima di puntare qui il dominio, lascia suonare i due server insieme per un giorno. Quando sei pronto, cambia l'indirizzo del dominio: gli ascoltatori vengono dietro.

## Che cosa ha AzuraCast e OpenRegia no

- I plugin. (Il codice tuo dentro la configurazione di Liquidsoap funziona in tutti e due.)
- La musica su Dropbox, e i podcast che seguono una playlist.
- Icecast e Shoutcast come server separati, per chi ne ha bisogno.
- Molti più anni in onda, e una comunità molto più grande.

## Quanto chiedono al server

Li abbiamo misurati sullo stesso computer, fianco a fianco, con lo stesso lavoro: una stazione, gli stessi otto brani, un indirizzo MP3 a 192 kbit/s, due secondi di dissolvenza, HLS spento. Gli ascoltatori erano collegamenti veri, dall'indirizzo pubblico di ognuno.

| | OpenRegia 1.19.0 | AzuraCast 0.24.5 |
| --- | --- | --- |
| Processore, nessuno in ascolto | 2,5% | 7,2% |
| Processore, 500 ascoltatori | 13,2% | 17,0% |
| Memoria, nessuno in ascolto | 260 MB | 847 MB |
| Memoria, 500 ascoltatori | 288 MB | 902 MB |
| Dall'avvio alla prima canzone | 3,4 s | 11,1 s |
| Da scaricare, tutto compreso | 590 MB | 861 MB |

Misurato il 2 gennaio 2027. Il tempo fino alla prima canzone è quello di mezzo fra tre avvii.

«Processore» è la quota di un solo core, contando tutti i contenitori. «Memoria» non conta i file che il sistema tiene a portata di mano e libera quando serve spazio. Su un altro computer i numeri cambiano, ma la proporzione dovrebbe restare vicina.

Questo confronto è servito anche a noi. Al primo giro 500 ascoltatori costavano a OpenRegia il 50% di un core, molto più che ad AzuraCast: il suono partiva in troppi pezzi piccolissimi. Lo abbiamo corretto.

Gran parte della differenza viene da come sono fatti. AzuraCast mette una decina di servizi in un solo contenitore: PHP, MariaDB, una cache, Icecast, nginx, un server SFTP e altri. In OpenRegia un solo programma in Go fa il lavoro di quasi tutti: tiene la coda ed è lui stesso il server di streaming.

### Prova tu

I numeri di chi ha scritto uno dei due programmi vanno controllati. Sul tuo server, `docker stats` mostra processore e memoria di ogni contenitore mentre una stazione è in onda.
