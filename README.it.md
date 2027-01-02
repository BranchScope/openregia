<p align="center"><img src="docs/img/logo.svg" width="96" alt=""></p>
<h1 align="center">OpenRegia</h1>
<p align="center"><b>La tua web radio, sul tuo server.</b><br>
Carichi la musica, componi il palinsesto, vai in diretta dal browser e vedi che cosa la gente ascolta davvero.</p>

<p align="center">
<a href="https://github.com/BranchScope/openregia/actions/workflows/ci.yml"><img src="https://github.com/BranchScope/openregia/actions/workflows/ci.yml/badge.svg" alt="Controlli"></a>
<a href="https://github.com/BranchScope/openregia/releases/latest"><img src="https://img.shields.io/github/v/release/BranchScope/openregia" alt="Ultima versione"></a>
<a href="https://t.me/openregia"><img src="https://img.shields.io/badge/Telegram-news-26A5E4?logo=telegram&logoColor=white" alt="Novità su Telegram"></a>
<a href="LICENSE"><img src="https://img.shields.io/github/license/BranchScope/openregia" alt="Licenza: AGPL-3.0"></a>
</p>

<p align="center"><a href="README.md">English</a> | <b>Italiano</b></p>

<a href="https://cdn.jsdelivr.net/gh/BranchScope/openregia@showcase/it-wide.mp4"><picture>
  <source media="(prefers-reduced-motion: reduce)" srcset="https://raw.githubusercontent.com/BranchScope/openregia/showcase/it-wide.webp">
  <source media="(max-width: 700px)" type="image/avif" srcset="https://raw.githubusercontent.com/BranchScope/openregia/showcase/it-tall.avif">
  <source type="image/avif" srcset="https://raw.githubusercontent.com/BranchScope/openregia/showcase/it-wide.avif">
  <img src="https://raw.githubusercontent.com/BranchScope/openregia/showcase/it-wide.webp" width="100%" alt="OpenRegia in circa sette minuti: installazione, musica, file controllati uno per uno, energia della giornata, suono regolato a orecchio, studio per le dirette, jingle fatti da soli, conto alla rovescia fino alla voce, ospiti, messaggi vocali, voti, diretta video con le telecamere, telecomando, temi, programmi, video brevi, chiavi cifrate e statistiche">
</picture></a>

<p align="center">Guardalo con l'audio: <a href="https://cdn.jsdelivr.net/gh/BranchScope/openregia@showcase/it-wide.mp4">orizzontale</a> o <a href="https://cdn.jsdelivr.net/gh/BranchScope/openregia@showcase/it-tall.mp4">per il telefono</a></p>

OpenRegia è un gestionale per web radio, libero e gratuito, che gira sul tuo server. Un comando installa tutto quello che serve a una stazione: l'AutoDJ, il server di ascolto, lo studio per le dirette, le pagine pubbliche e le statistiche. Un solo server può tenere più stazioni.

Si ispira ad [AzuraCast](https://www.azuracast.com), che ha mostrato quanto può essere semplice una radio sul proprio server. OpenRegia parte dalla stessa idea con un motore nuovo, scritto in Go e React, e la porta più avanti: [che cosa cambia](docs/it/azuracast.md).

L'interfaccia parla **17 lingue** e segue il browser di ciascuno: cinese, francese, giapponese, inglese, italiano, olandese, polacco, portoghese, romeno, russo, spagnolo, tedesco, turco, ucraino, e perfino barese, napoletano e veneto. Ogni traduzione è [un solo file, facile da leggere](CONTRIBUTING.md#translations): aggiungere o correggere la tua è semplice.

## Installazione

Serve un computer o un server che faccia girare [Docker](https://docs.docker.com/get-docker/): Linux, macOS o Windows, Intel/AMD o ARM. Con 2 GB di RAM si parte comodi, e [1 GB può bastare](docs/it/upkeep.md#un-server-con-1-gb-di-memoria). [Dove installarlo](docs/it/hosting.md) dice che cosa premere dai fornitori più comuni, e sul router di casa.

**Linux e macOS**

```sh
mkdir openregia && cd openregia
curl -fsSL https://raw.githubusercontent.com/BranchScope/openregia/main/openregia.sh -o openregia.sh
bash openregia.sh install
```

Prima di toccare qualsiasi cosa, lo script [guarda il computer](docs/it/hosting.md#il-controllo-prima-di-installare) e dice che cosa non va e come sistemarlo. Se su Linux manca Docker, si offre di installarlo.

**Windows**, da PowerShell, con Docker Desktop acceso:

```powershell
mkdir openregia; cd openregia
irm https://raw.githubusercontent.com/BranchScope/openregia/main/openregia.ps1 -OutFile openregia.ps1
powershell -ExecutionPolicy Bypass -File openregia.ps1 install
```

Alla fine compare un link per creare il tuo account amministratore. Contiene un codice che vale una volta sola, così nessun altro può impossessarsi di un server appena installato. Puoi partire da una stazione di prova già in onda oppure da una vuota.

### Dominio e HTTPS

Fai puntare il dominio al server con un record DNS di tipo A, poi installa con `--domain radio.esempio.it` oppure scrivilo più tardi in **Sistema > Impostazioni**. Il certificato Let's Encrypt arriva e si rinnova da solo. Fino a quel momento la radio funziona sull'indirizzo IP del server.

I browser concedono il microfono solo alle pagine sicure: per andare in diretta dal browser serve HTTPS (oppure `localhost`).

Con **Porta sempre i visitatori su HTTPS**, in **Sistema > Impostazioni**, chi è entrato una volta con HTTPS da lì in poi ci va direttamente. Una vecchia radio da tavolo può non conoscere la cifratura di oggi: dalle l'indirizzo con la porta, come `http://radio.example.com:8000/listen/…`. Dalla versione 1.8.1 quella porta risponde anche con HTTPS.

### Porte

| Porta | A cosa serve |
|---|---|
| 80, 443 | Gestionale, pagine pubbliche e ascolto |
| 8000 | Ascolto diretto, DJ con BUTT, Mixxx e altri programmi Icecast, [OBS](docs/it/going-live.md#da-obs-e-altri-programmi-video) |
| 8000 UDP | OBS con SRT. Audio e immagini migliori per ospiti e telefonate su una linea cattiva |
| 8001 | DJ con programmi Shoutcast v1 |
| 2022 | SFTP, per caricare molta musica insieme |

A chi ascolta bastano la 80 e la 443. Fino alla versione 1.9 la porta 8000 era solo TCP: se hai un firewall, aprila anche per UDP quando ti serve. Per cambiare una porta modifica `.env` e lancia `./openregia.sh start`.

## Ogni giorno

| Comando | Cosa fa |
|---|---|
| `./openregia.sh update` | Salva un backup e passa all'ultima versione |
| `./openregia.sh backup --media` | Salva tutto in `./backups`; senza `--media`, tutto tranne la musica |
| `./openregia.sh restore FILE` | Riporta tutto a com'era in quel backup |
| `./openregia.sh recovery-code` | Crea il codice che apre chiavi e password se questo server va perso |
| `./openregia.sh reset-password tu@esempio.it` | Ti fa rientrare se dimentichi la password |
| `./openregia.sh logs` | Mostra cosa succede. Per chiedere aiuto a qualcuno c'è [un file senza nomi e chiavi](docs/it/upkeep.md#chiedere-aiuto) |
| `./openregia.sh uninstall` | Ferma tutto, e chiede prima di cancellare i dati |

Su Windows i comandi sono gli stessi, con `openregia.ps1`.

## Cosa fa

![La pagina delle statistiche: la classifica delle playlist più ascoltate](docs/img/it/playlists.webp)

**Per la stazione**

- **AutoDJ**: playlist casuali, in ordine, ogni tot brani o minuti, a un minuto preciso; blocchi, sigle, flussi remoti e un palinsesto settimanale. Ogni brano in coda spiega perché è stato scelto.
- **[Playlist che si riempiono da sole](docs/it/playlists.md)** con le regole che scrivi, e un mix che unisce i brani a tempo, come un DJ.
- **[L'orologio della radio](docs/it/clock.md)**: disegni una volta un'ora tipo e la radio la fa da sola, puntuale. Una prova generale mostra che cosa andrebbe in onda stasera, con i buchi e le ripetizioni da sistemare.
- **[Periodi speciali](docs/it/clock.md#i-periodi-speciali)**: la programmazione di Natale o di un festival, preparata adesso. Comincia nel suo giorno e, quando finisce, tutto torna com'era.
- **[Una settimana in dieci minuti](docs/it/clock.md#una-settimana-in-dieci-minuti)**: rispondi a qualche domanda e playlist, orari e orologi sono pronti, fatti con la tua musica. Li correggi, e solo dopo vanno in onda.
- **[Rotazione ed energia della giornata](docs/it/clock.md#la-rotazione-di-una-grande-radio)**: la musica nuova passa spesso, poi sempre meno, e una curva dice quando deve essere calma e quando carica. Ascolti prima [i passaggi di domani](docs/it/clock.md#i-passaggi-ascoltati-prima), e sistemi quelli che non ti piacciono.
- **Musica**: trascinamento o SFTP, cartelle collegate alle playlist, modifica dei tag, punti di inizio e fine sulla forma d'onda, import ed export M3U e CSV. [La stessa registrazione due volte](docs/it/playlists.md#la-stessa-registrazione-due-volte) si riconosce dal suono, anche con un altro nome. Trova i file [tagliati, distorti o buoni solo in apparenza](docs/it/playlists.md#file-che-hanno-qualcosa-che-non-va), e cerca [l'anno, la copertina e i codici che mancano](docs/it/playlists.md#dettagli-che-mancano), da accettare. Il volume è uniforme secondo EBU R128 e i silenzi si tagliano senza toccare i file.
- **[Cerca musica](docs/it/find-music.md)**: cerchi i brani che ti mancano, uno per uno o dal link di una playlist di Spotify, e li metti nella libreria. Le fonti le scegli tu, e finché non lo fai OpenRegia non chiede niente a nessuno.
- **[La posta degli artisti](docs/it/artists.md)**: chi fa musica ti manda i suoi brani da una tua pagina e dichiara di averne i diritti. Li ascolti in fila e dici sì o no.
- **Dirette**: uno studio nel browser con due piatti e microfono, oppure BUTT, Mixxx e programmi Shoutcast. Account per i DJ con i loro orari e una registrazione per ogni collegamento. Con qualche secondo di sicurezza, [un tasto butta via](docs/it/going-live.md#il-tasto-che-ti-salva) quello che non andava detto. Oppure [registri una puntata a pezzi](docs/it/going-live.md#una-puntata-registrata-a-pezzi), solo quando parli.
- **[Lo studio](docs/it/studio.md)**: pulsanti dei jingle per mouse, tastiera e MIDI, una voce da radio senza il rumore della stanza, messaggi vocali degli ascoltatori, e turni che i DJ si possono scambiare. Conta [i secondi che mancano al canto](docs/it/studio.md#parlare-fino-allattacco), e un nuovo DJ può [fare pratica](docs/it/studio.md#lo-studio-di-prova) senza che nessuno lo senta. Dietro un pulsante ci sono [un mixer completo](docs/it/studio.md#il-mixer-completo-e-le-tue-cuffie), le ripetizioni e due brani allo stesso ritmo.
- **[La cuffia della regia](docs/it/studio.md#la-cuffia-della-regia)**: qualcuno della squadra segue il programma da lontano e parla nelle orecchie di chi conduce. Con i [pulsanti veri](docs/it/studio.md#i-tuoi-pulsanti) per il banco, e [conduttori che si danno il cambio](docs/it/studio.md#cambiare-conduttore-senza-buchi) senza un secondo di silenzio.
- **[Se chi conduce non c'è](docs/it/studio.md#se-chi-conduce-non-cè)**: dopo i minuti che dici tu, va in onda quello che avevi scelto. E alla fine di ogni programma [un foglio è già scritto](docs/it/studio.md#il-diario-del-turno) per chi viene dopo.
- **[In diretta da dove vuoi](docs/it/going-live.md)**: da OBS con le tue scene, da un telefono con la linea che cade, o in due città con la stessa console. Con una scaletta minuto per minuto, il gobbo sul telefono, titoli e il tuo schermo nel video, e le telefonate degli ascoltatori (beta).
- **[Ospiti](docs/it/shows.md#ospiti-in-diretta)**: chi inviti entra nel programma dal suo browser, con un link e senza installare niente, da qualunque rete. I microfoni si possono [regolare da soli](docs/it/shows.md#microfoni-che-si-regolano-da-soli), e con [più telecamere](docs/it/cameras.md) il video segue chi parla.
- **[Programmi](docs/it/shows.md)**: una pagina per ognuno con conduttori, orari e puntate passate, un avviso sul telefono quando comincia, e una locandina che parte da sola poco prima.
- **[Stagioni e pause](docs/it/shows.md#stagioni-e-pause)**: puntate numerate, la pausa estiva con il giorno del ritorno, e un avviso a chi segue il programma.
- **[Video brevi](docs/it/shows.md#video-brevi-per-i-social)**: i momenti migliori di un programma registrato, con le parole scritte sopra, pronti per i social. Le parole si riconoscono sul tuo server.
- **[Registrazioni che suonano bene da sole](docs/it/going-live.md#registrazioni-che-suonano-bene-da-sole)**: dopo un programma il server toglie il rumore, porta ogni voce allo stesso volume e abbassa la musica sotto chi parla. L'originale resta.
- **[Un banco di montaggio](docs/it/desk.md)**: voci, musica ed effetti su più tracce, nel browser. Con [tappeti musicali](docs/it/desk.md#tappeti-musicali) che finiscono quando smetti di parlare, e [44 effetti](docs/it/desk.md#la-scatola-degli-effetti) liberi da diritti.
- **[La redazione](docs/it/between-the-songs.md#la-redazione)**: le vostre notizie su una pagina sola, ognuna con una scadenza, lette in onda all'ora giusta da una voce o da uno di voi dal telefono.
- **[A puntate](docs/it/playlists.md#a-puntate)**: un audiolibro o un lungo concerto va in onda un pezzo al giorno, da dove era rimasto.
- **[La tua voce tra due brani](docs/it/between-the-songs.md#la-tua-voce-tra-due-brani)**, registrata dal computer o dal telefono sentendo come finisce uno e come inizia l'altro.
- **[Sponsor e annunci](docs/it/between-the-songs.md)**: registrazioni distribuite nella giornata con un resoconto da consegnare, e una voce sintetica che dice l'ora, il meteo, le notizie o quello che scrivi. Può anche presentare i brani quando non c'è nessuno. [Chi ascolta da Milano](docs/it/between-the-songs.md#una-pubblicità-per-ogni-zona) può sentire lo sponsor di Milano. La [fabbrica dei jingle](docs/it/between-the-songs.md#fabbrica-dei-jingle) mette insieme una frase, una voce, la musica e un effetto. Ogni sponsor può avere [una pagina sua](docs/it/between-the-songs.md#una-pagina-tutta-loro).
- **Pubblico**: pagina della stazione con player, [richieste dei brani](docs/it/listeners.md#richieste-dei-brani) che aspettano il tuo sì, voti, [scelta del prossimo brano](docs/it/between-the-songs.md#il-pubblico-sceglie-il-prossimo-brano), [sveglia](docs/it/shows.md#sveglia), messaggi allo studio, un elenco di brani da riascoltare (spento finché non lo attivi), podcast con RSS e player da incorporare nel tuo sito.
- **[Casse, TV e Alexa](docs/it/speakers.md)**: dalla tua pagina a un Chromecast o a una cassa AirPlay, e una skill tutta tua, così la gente chiede la tua radio ad Alexa per nome.
- **[Un negozio, un bar, una sala d'attesa](docs/it/speakers.md#un-negozio-un-bar-una-sala-dattesa)**: una pagina per il tablet sullo scaffale, con annunci che si sentono solo lì, e un avviso quando tace.
- **[Farsi trovare](docs/it/listeners.md#farsi-trovare)**: quello che chiedono gli elenchi delle radio, già pronto da copiare, e un controllo che dice se quello che hanno è giusto.
- **[Quiz, dediche e classifica della settimana](docs/it/listeners.md)**: domande con un premio, a cui si risponde dalla pagina o nei commenti delle tue dirette; due parole insieme a una richiesta, che tutti leggono dopo il tuo sì; e i brani più amati, mandati in onda come un programma se vuoi. Una [prova d'ascolto](docs/it/listeners.md#prova-dascolto) chiede che cosa pensano di un brano prima che entri in rotazione. Chi ha sentito una canzone ieri verso le tre scopre qual era.
- **[Ascoltate insieme](docs/it/listeners.md#ascoltate-insieme)**: più dispositivi suonano lo stesso istante, senza eco, nella stessa casa o lontani.
- **[Cuori e una chat](docs/it/listeners.md#i-miei-brani)**: le persone tengono i brani che amano senza iscriversi, e si parlano in [una stanza accanto al player](docs/it/listeners.md#la-stanza-degli-ascoltatori), dove ogni messaggio aspetta il tuo sì.
- **[Obiettivi e grazie](docs/it/goals.md)**: per cosa ti servono i soldi, a che punto sei, e un grazie per nome a chi dona su Ko-fi, PayPal, Stripe o Buy Me a Coffee. I soldi non passano mai da qui. In cambio possono avere [un indirizzo tutto loro](docs/it/goals.md#un-indirizzo-tutto-suo-per-chi-dona), senza pubblicità o con la qualità migliore.
- **[Trovare sponsor](docs/it/sponsors.md)**: una pagina con i tuoi numeri da mandare con un link privato, gli spazi pubblicitari che hai ancora da vendere, e preventivi in PDF.
- **[Una lettera ogni settimana](docs/it/shows.md#la-lettera-della-settimana)** a chi la chiede, con la classifica e quello che arriva, e [un plugin per WordPress](docs/it/listeners.md#nel-tuo-sito-wordpress) che mette la radio nel tuo sito.
- **[Programmi in comune](docs/it/shows.md#programmi-in-comune-con-altre-radio)**: due radio con OpenRegia trasmettono lo stesso programma. All'ora giusta la tua passa sull'altra, poi torna alla sua musica senza buchi.
- **[Montaggio dalle parole](docs/it/shows.md#montare-una-registrazione-dalle-parole)**: togli una frase dal testo di una registrazione e sparisce anche dal suono.
- **[Cerca le parole](docs/it/shows.md#cercare-in-quello-che-è-stato-detto)**: ritrovi il minuto in cui avete parlato di una cosa, in tutte le registrazioni e i podcast. Dalle parole nascono anche [i capitoli di una puntata](docs/it/shows.md#i-capitoli-di-una-puntata).
- **[Sport in diretta](docs/it/live-sports.md)**: risultato, cronometro e marcatori nel video e sulla pagina, tenuti da un telefono a bordo campo. E [la trasmissione in altre lingue](docs/it/languages.md), con un interprete.
- **[Locandine e pubblicazioni](docs/it/posts.md)**: un'immagine per ogni programma, evento ed episodio con i colori della tua radio, e un posto solo per pubblicare su YouTube, Telegram e Mastodon. Niente parte prima del tuo sì.
- **[Il passato della tua radio](docs/it/memory.md)**: cosa andava in onda un anno fa, pronto da riascoltare, e chi è stato ospite, puntata per puntata.
- **[Vecchie registrazioni](docs/it/memory.md#vecchie-registrazioni)**: i nastri di trent'anni fa, sistemati, trascritti e con la data. I pezzi che scegli vanno in [un archivio aperto a tutti](docs/it/memory.md#archivio-aperto), senza la musica.
- **[Eventi](docs/it/shows.md#eventi)**: serate, concerti e programmi speciali sulla tua pagina, con «Ci sarò», il calendario e un promemoria sul telefono.
- **[Il pubblico in sala](docs/it/studio.md#il-pubblico-in-sala)**: un codice sullo schermo del locale, e chi è lì vota, applaude e scrive dal telefono.
- **[Temi](docs/it/themes.md)**: sei aspetti già pronti per la pagina pubblica, e un editor per creare il tuo trascinando i blocchi, con i tuoi testi, immagini e pulsanti.
- **Statistiche**: quali brani e playlist si ascoltano davvero, quando ci si collega, che cosa fa andare via, [che cosa cambiare](docs/it/statistics.md), da dove e con quale dispositivo, e quanti ti seguono su Telegram, YouTube, Twitch e Kick. Ogni grafico ha la sua tabella di numeri e le classifiche si scaricano in CSV.
- **[Che cosa dicono i numeri](docs/it/statistics.md#quanti-sabato-sera)**: quante persone ascolteranno sabato sera, il minuto in cui se ne sono andate, quale di due orologi ne trattiene di più, e i podcast [contati come vogliono gli inserzionisti](docs/it/statistics.md#podcast-contati-bene).
- **[La storia dell'anno](docs/it/statistics.md#la-storia-dellanno)**: le ore, i brani e le notti in bianco della tua stazione, con un'immagine da condividere, e [la sua](docs/it/listeners.md#il-loro-anno) per ogni persona che ascolta.
- **[Il mese in una pagina](docs/it/statistics.md#il-mese-in-una-pagina)**: ascoltatori, brani, momenti migliori e che cosa provare il mese dopo, per te e per i tuoi sponsor. Se vuoi si manda da sola.
- **Le tue stazioni insieme**: scegli la principale per la prima pagina e lascia che ogni stazione consigli le altre, agli orari e nella forma che vuoi.
- **[Borderò per le società dei diritti](docs/it/reports.md)**, con compositori e codici mancanti cercati per te, e [una registrazione di tutto quello che va in onda](docs/it/reports.md#una-registrazione-di-tutto-quello-che-va-in-onda), se la vuoi.
- **Chiaro e scuro, grande o piccolo**: ogni pagina segue il sistema o il tema che scegli, e il gestionale cresce con lo schermo o fino alla dimensione che preferisci.
- **[Il tuo pannello](docs/it/control-panel.md)**: ognuno sceglie cosa vedere e in quale ordine, una casella sola trova tutto e lo fa anche, la guida di ogni pagina si apre lì accanto, e in due si lavora sulla stessa playlist senza cancellarsi niente.

![Sei temi per la pagina pubblica: Classico, Sintonia, Locandina, Cassetta, Cielo e Copertina](docs/img/it/themes.webp)

**Per il server**

![La diretta video: copertina, titolo, testi a scorrimento e barre che si muovono con la musica](docs/img/it/live-video.webp)

- **[Diretta video](docs/it/live-video.md)**: la stazione va in diretta su YouTube, Twitch, Instagram, Facebook, Telegram e altri, in orizzontale o in verticale. OpenRegia disegna il video da solo e usa circa un ottavo di un core del processore, oppure lo fa per lui [un tuo computer](docs/it/live-video.md#creato-dal-tuo-computer) con una scheda grafica, o [la scheda grafica del server](docs/it/live-video.md#creato-dalla-scheda-grafica-del-server) stesso; sulla tua pagina lo disegnano i dispositivi di chi guarda, quindi il server non fa quasi niente. I brani possono avere un loro video, o il testo che scorre a tempo con la musica. Durante un programma può mostrare chi conduce e gli ospiti, e i commenti di tutte le piattaforme, e puoi tenere il video di tutta la diretta. Ogni pezzo lo metti dove vuoi tu.
- **[Il suono com'è nei tuoi file](docs/it/sound.md)**: niente viene compresso lungo la strada, tranne una volta, alla fine, da ogni indirizzo. Una finestra mostra agli amministratori cosa sta uscendo adesso, misurato: livelli, bitrate, ascoltatori, ogni video e il server. Se vuoi cambiarlo, lo [regoli a orecchio](docs/it/sound.md#il-suono-della-stazione-regolato-a-orecchio), anche [indirizzo per indirizzo](docs/it/sound.md#un-suono-diverso-per-ogni-indirizzo). Se la tua musica è a 48 kHz, [può esserlo tutta la catena](docs/it/sound.md#441-o-48-khz).
- **[Come suona da loro](docs/it/sound.md#come-suona-da-loro)**: ascolti la tua radio da un telefono, da un'auto o dal soffitto di un negozio, e leggi che cosa si perde.
- **[Ascoltare in galleria](docs/it/sound.md#ascoltare-in-galleria)**: sul telefono la pagina tiene da parte un minuto della stazione, e la musica continua dove non c'è linea.
- **[Telecomando su Telegram](docs/it/remote-control.md)**: salti un brano, accendi una diretta, leggi i messaggi o vai in onda con un vocale, dal telefono.
- **[Chiamate su Telegram e Discord](docs/it/calls.md)**: un bot suona la stazione nella videochat del tuo gruppo o in un canale vocale, con un comando. Su Telegram anche con il video.
- **[Musica su un archivio esterno](docs/it/storage.md)**: i file stanno su uno storage box, un NAS o un bucket S3 e il server pensa solo a trasmettere. La libreria si sposta mentre la stazione suona, e una seconda copia subentra se la prima non risponde più.
- **[Server di riserva](docs/it/standby-server.md)**: una seconda macchina copia tutto e va in onda da sola se la prima si ferma, dominio compreso. E con [un dominio di riserva](docs/it/standby-server.md#un-dominio-di-riserva) i lettori passano a un altro indirizzo quando il primo non risponde.
- MP3, AAC, AAC+, Ogg Vorbis, Opus, FLAC e HLS, dissolvenze, elaborazione del suono, rilanci su altri server.
- Utenti e ruoli, verifica in due passaggi, passkey, chiavi API, registro delle attività, e [una bacheca](docs/it/studio.md#la-bacheca-della-squadra) per le cose che la squadra deve fare.
- **[Notifiche](docs/it/notifications.md)** sul telefono, per email, su Telegram, Discord, Slack, Mastodon, Bluesky o a un tuo indirizzo: un nuovo brano, un DJ che va in diretta, un silenzio che dura troppo. E [un occhio da fuori](docs/it/notifications.md#un-occhio-da-fuori) ti avvisa quando sparisce tutto il server.
- **[La luce «in onda»](docs/it/smart-home.md)**: una lampada della tua casa domotica diventa rossa quando si apre il microfono, e i tasti di uno Stream Deck lo aprono, lanciano un jingle o saltano un brano.
- **[Automazioni](docs/it/automations.md)**: quando succede una cosa, fanne un'altra. Quando una registrazione è pronta, pubblicala e avvisa la squadra; alle undici di sera, cambia playlist.
- **[Check-up e aggiornamenti](docs/it/upkeep.md)**: un pulsante prova tutto e dice che cosa sistemare, un altro passa alla versione nuova e torna indietro da solo se non parte. [Nessuno se ne accorge](docs/it/upkeep.md#chi-ascolta-non-se-ne-accorge): musica, dirette video e chiamate vanno avanti, e una pagina aspetta qualche secondo.
- **[Una pagina che dice come sta la stazione](docs/it/upkeep.md#una-pagina-che-dice-come-sta-la-stazione)**: che cosa funziona, che cosa si è fermato e quando torna.
- **[Stazioni che dormono](docs/it/sound.md#una-stazione-che-dorme)** quando non ascolta nessuno, e si svegliano in meno di un secondo per il primo che arriva.
- **[Quanti ascoltatori regge](docs/it/upkeep.md#quanti-ascoltatori-regge)**: il server prova con ascoltatori finti e ti dice che cosa cede per primo. Una [prova d'emergenza](docs/it/upkeep.md#prova-demergenza) rompe una copia della stazione, e ti dice che cosa avrebbe sentito chi ascolta.
- **[Un database che si cura da solo](docs/it/upkeep.md#il-database)**: riceve la sua parte di memoria e viene pulito di notte, e le statistiche di un anno intero si aprono subito.
- **[Trasloco da AzuraCast](docs/it/azuracast.md#portare-qui-le-tue-stazioni)** con il suo file di backup: stazioni, musica, playlist, palinsesto e DJ. E [playlist e orari da Mixxx, RadioBOSS e SAM Broadcaster](docs/it/playlists.md#portarle-da-un-altro-programma).
- **[Chiavi e password cifrate](docs/it/encryption.md)**, nel database e nei backup, con un codice di recupero che le riapre se il server va perso. Ogni versione è firmata, e un aggiornamento rifiuta quella che non lo è.
- **[Permessi a scadenza](docs/it/upkeep.md#permessi-a-scadenza)**: qualcuno entra solo per il fine settimana, poi la porta si chiude da sola. Per le cose pericolose possono servire due persone.
- **[Privacy](docs/it/privacy.md)**: l’informativa si scrive da sola da quello che accendi, e i dati di chi li chiede si trovano e si cancellano con un pulsante.
- **[Annulla](docs/it/undo.md)** per ogni modifica, anche il giorno dopo: chi ha cambiato che cosa, com'era, e un pulsante che lo rimette.
- **[I modelli](docs/it/backups.md#i-modelli)**: un programma, un orologio, una playlist o un tema che funziona va in un'altra stazione, o resta pronto per la prossima.
- **[Backup](docs/it/backups.md)** ogni giorno o a ogni cambiamento, sul server o altrove, cifrati se vuoi: puoi tornare a com'era ieri alle 9:42. Una volta a settimana l'ultimo viene [aperto davvero](docs/it/backups.md#si-apre-davvero), per essere sicuri che funzioni.
- Riavviare una stazione o cambiarne le impostazioni non scollega chi ascolta.
- API REST documentata, in **Il mio account > Documentazione API**.

| | |
|---|---|
| ![Palinsesto settimanale](docs/img/it/schedule.webp) | ![Studio per le dirette nel browser](docs/img/it/studio.webp) |
| ![Andamento degli ascolti](docs/img/it/statistics.webp) | ![Pagina pubblica di una stazione](docs/img/it/station.webp) |

*Brani, artisti e numeri nelle immagini sono inventati.*

## Collegare un DJ

Crea l'account in **DJ e registrazioni**: la pagina mostra i dati da copiare nel programma. In breve:

| | Icecast (BUTT, Mixxx…) | Shoutcast v1 |
|---|---|---|
| Indirizzo | il tuo server | il tuo server |
| Porta | 8000 | 8001 |
| Mount | `/nome-stazione` | non serve |
| Utente | quello del DJ | non serve |
| Password | quella del DJ | `nome-stazione:utente:password` |

## Com'è fatto

Un solo processo Go tiene la coda, gli ascoltatori e i DJ, ed è lui stesso il server di ascolto. [Liquidsoap](https://www.liquidsoap.info) si occupa dell'audio, un processo per stazione, e chiede a Go il prossimo brano. [PostgreSQL](https://www.postgresql.org) conserva i dati, [nginx](https://nginx.org) sta davanti e l'interfaccia è in React con Tailwind CSS. Il tutto gira in tre contenitori Docker.

Cosa è cambiato in ogni versione: [CHANGELOG.md](CHANGELOG.md), in inglese. Che cosa ci hanno insegnato le segnalazioni pubbliche di AzuraCast: [docs/it/avoided-bugs.md](docs/it/avoided-bugs.md). Le idee per il futuro: [docs/it/ideas.md](docs/it/ideas.md).

## Limiti da conoscere

- Se usi Cloudflare con la nuvola arancione («Proxied»), passano solo le porte 80 e 443: per i programmi dei DJ e per SFTP serve un secondo record DNS impostato su «DNS only».
- Su Docker Desktop (Windows e macOS) tutti gli ascoltatori sembrano arrivare dallo stesso indirizzo interno: mappa e Paesi sono affidabili solo su un server Linux.
- Trasmettere musica di altri richiede le licenze del tuo Paese (in Italia SIAE e SCF): OpenRegia prepara gli elenchi, non le licenze.
- La posizione degli ascoltatori usa [DB-IP Lite](https://db-ip.com), licenza CC BY 4.0.

## Aiuto e contributi

Hai trovato un difetto o ti manca qualcosa? [Apri una segnalazione](https://github.com/BranchScope/openregia/issues). Per lavorare sul codice parti da [CONTRIBUTING.md](CONTRIBUTING.md). Per i problemi di sicurezza segui [SECURITY.md](SECURITY.md) invece di aprire una segnalazione pubblica.

## Licenza

OpenRegia è software libero con licenza [GNU AGPL v3](LICENSE) o successiva. Puoi usarlo, modificarlo e guadagnare con la tua radio. Se offri ad altri, in rete, una versione modificata, devi condividere le modifiche con la stessa licenza.

Le immagini già pronte contengono anche programmi di altri, ognuno con la sua licenza: Liquidsoap, FFmpeg, PostgreSQL, nginx, whisper.cpp e il codificatore AAC del Fraunhofer (la sua [licenza](https://github.com/mstorsjo/fdk-aac/blob/v2.0.3/NOTICE) è anche in `/opt/aac`).
