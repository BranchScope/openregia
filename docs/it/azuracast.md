# OpenRegia e AzuraCast

[AzuraCast](https://www.azuracast.com) ha mostrato che chiunque può tenere una radio sul proprio server, e OpenRegia si ispira a lui. L'idea è la stessa: una sola installazione, più stazioni, tutto dal browser. Il motore è nuovo, scritto in Go e React, e non contiene codice, testi o grafica di AzuraCast.

Questa pagina confronta OpenRegia 1.9.0 con AzuraCast 0.24.5, com'erano a dicembre 2026. Se qualcosa è sbagliato o è cambiato, [diccelo](https://github.com/BranchScope/openregia/issues).

## Che cosa aggiunge OpenRegia

| | OpenRegia | AzuraCast |
|---|---|---|
| [Diretta video](live-video.md) su YouTube, Twitch, Telegram, Instagram e altri | Sì, disegnata da OpenRegia, con i testi e i video dei tuoi brani | Con un progetto a parte |
| Diretta video sulla pagina pubblica | Sì, la disegna il dispositivo di chi guarda | No |
| [Chiamate su Telegram e Discord](calls.md) | Un bot ci suona la stazione | No |
| Quante persone ti seguono altrove | Telegram, YouTube, Twitch, Kick, Discord | No |
| [Ospiti in diretta](shows.md#ospiti-in-diretta) | Dal loro browser, con un link | No |
| [Telecamere](shows.md#telecamere) di chi conduce e degli ospiti nel video | Sì, dove le vuoi tu | No |
| [Programmi](shows.md) | Una pagina per ognuno, puntate passate, avvisi sul telefono | Palinsesto sulla pagina pubblica |
| [Sponsor](between-the-songs.md#sponsor) | Tante volte al giorno, concorrenti lontani, resoconto da consegnare | Con playlist da preparare a mano |
| [Annunci](between-the-songs.md#annunci) | Una voce dice l'ora, il meteo o il tuo testo | No |
| [Voce tra due brani](between-the-songs.md#la-tua-voce-tra-due-brani), registrata prima | Sì, sentendo la fine dell'uno e l'inizio dell'altro | No |
| [Video brevi](shows.md#video-brevi-per-i-social) dalle registrazioni, con le parole scritte | Sì, tutto sul tuo server | No |
| [Montare una registrazione dalle parole](shows.md#montare-una-registrazione-dalle-parole) | Cancelli una frase, e sparisce anche dal suono | No |
| [Programmi in comune](shows.md#programmi-in-comune-con-altre-radio) fra due stazioni | Un link: la tua passa sull'altra quando il programma comincia davvero, e torna quando finisce | Una playlist che trasmette l'indirizzo di uno stream a orari fissi |
| [Locandine](shows.md#locandine) prima di ogni programma | Sì, partono da sole | No |
| [Telecomando](remote-control.md) su Telegram | Sì | No |
| [Studio nel browser](studio.md) | Due piatti, microfono, pulsanti dei jingle, suoni per la voce, messaggi vocali degli ascoltatori | Due piatti e un microfono |
| [Playlist che si riempiono da sole](playlists.md) | Da regole su genere, anno, passaggi, voti e altro | Dalle cartelle |
| [Cercare la musica](find-music.md) che non hai ancora | Da una ricerca o dal link di una playlist, se lo attivi | No |
| [Mix a tempo](playlists.md#mixare-come-un-dj) | Sì, con brani che stanno bene insieme | Dissolvenze in base al volume |
| [Speaker automatico](between-the-songs.md#speaker-automatico) e [notizie](between-the-songs.md#notizie) | Sì | No |
| [Automazioni](automations.md) | Quando succede una cosa, ne fa un'altra anche nella stazione | Webhook verso altri servizi |
| Voti di chi ascolta | Possono far tornare prima un brano, o [scegliere il prossimo](between-the-songs.md#il-pubblico-sceglie-il-prossimo-brano) | No |
| [Quiz, dediche e classifica della settimana](listeners.md) | Sulla pagina, nei commenti delle dirette e in onda | No |
| [«Che canzone era?»](listeners.md#che-canzone-era) | Una pagina per ogni giorno, dove si può cercare | Gli ultimi brani |
| [Tornare indietro](listeners.md#tornare-indietro) mentre si ascolta | Sì, se la stazione lo accende | No |
| [Aspetto della pagina pubblica](themes.md) | Sei temi e un editor con i blocchi da trascinare | Immagini, più CSS e JavaScript scritti da te |
| [Statistiche che danno consigli](statistics.md) | Che cosa fa andare via o restare la gente, e che cosa farci | I brani che fanno guadagnare e perdere più ascoltatori |
| Stazioni che si consigliano a vicenda | Sì, agli orari che scegli | Elenco delle stazioni |
| [Server di riserva](standby-server.md) | Va in onda da solo se il primo si ferma | No |
| [Seconda copia della musica](storage.md) | Subentra se il primo archivio non risponde | No |
| [Chiavi e password](encryption.md) degli altri servizi | Cifrate nel database e nei backup, con un codice di recupero | Scritte come sono |
| [Suono codificato solo mentre qualcuno ascolta](sound.md#codificato-solo-mentre-qualcuno-ascolta) | Se vuoi, indirizzo per indirizzo | Sempre codificato |
| [Cosa sta facendo il server](upkeep.md#cosa-sta-facendo-il-server) | Adesso e negli ultimi sette giorni, con gli avvisi, e per Prometheus | Adesso, e per Prometheus |
| [Che cosa esce adesso](sound.md), misurato | Livelli, bitrate e video in una finestra | Registri di sistema |
| [Check-up](upkeep.md#check-up) | Un pulsante prova suono, dominio, porte, piattaforme e server | Stato dei servizi, e i log |
| Riavvio di una stazione | Nessuno viene scollegato | Gli ascoltatori vengono scollegati |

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

| | OpenRegia 1.9.0 | AzuraCast 0.24.5 |
| --- | --- | --- |
| Processore, nessuno in ascolto | 2,7% | 7,1% |
| Processore, 500 ascoltatori | 14,0% | 21,6% |
| Memoria, nessuno in ascolto | 198 MB | 847 MB |
| Memoria, 500 ascoltatori | 247 MB | 892 MB |
| Dall'avvio alla prima canzone | 5,8 s | 11,2 s |
| Da scaricare, tutto compreso | 540 MB | 861 MB |

Misurato il 31 dicembre 2026. Il tempo fino alla prima canzone è quello di mezzo fra cinque avvii.

«Processore» è la quota di un solo core, contando tutti i contenitori. «Memoria» non conta i file che il sistema tiene a portata di mano e libera quando serve spazio. Su un altro computer i numeri cambiano, ma la proporzione dovrebbe restare vicina.

Questo confronto è servito anche a noi. Al primo giro 500 ascoltatori costavano a OpenRegia il 50% di un core, molto più che ad AzuraCast: il suono partiva in troppi pezzi piccolissimi. Lo abbiamo corretto.

Gran parte della differenza viene da come sono fatti. AzuraCast mette una decina di servizi in un solo contenitore: PHP, MariaDB, una cache, Icecast, nginx, un server SFTP e altri. In OpenRegia un solo programma in Go fa il lavoro di quasi tutti: tiene la coda ed è lui stesso il server di streaming.

### Prova tu

I numeri di chi ha scritto uno dei due programmi vanno controllati. Sul tuo server, `docker stats` mostra processore e memoria di ogni contenitore mentre una stazione è in onda.
