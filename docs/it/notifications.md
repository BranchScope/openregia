# Notifiche

OpenRegia può avvisare altri servizi quando in onda succede qualcosa: un nuovo brano, un DJ che va in diretta, una richiesta, un silenzio che dura troppo.

Trovi tutto in **Integrazioni > Notifiche**: premi **Nuova integrazione**, scegli dove, scegli quando e provala con **Prova adesso** dal menu.

## Dove

| Servizio | Cosa fa | Cosa serve |
|---|---|---|
| ntfy | Una notifica sul telefono | L'indirizzo di un argomento e l'app gratuita [ntfy](https://ntfy.sh) |
| Email | Un messaggio a una o più persone | Un server di posta, in **Sistema > Impostazioni** |
| Telegram | Un messaggio in una chat, un gruppo o un canale | Il token di un bot di @BotFather e l'ID della chat |
| Discord, Slack | Un messaggio in un canale | L'indirizzo webhook del canale |
| GroupMe | Un messaggio in un gruppo | L'ID del bot |
| Mastodon, Bluesky | Un post dal tuo account | Un token di accesso o una password per le app |
| Webhook generico | I dati in onda, in JSON, a un tuo indirizzo | Un indirizzo che accetta richieste POST |
| TuneIn, radio.de | Il brano in onda nei loro elenchi | Le chiavi che ti hanno dato |
| Google Analytics 4, Matomo | Quante persone ascoltano, ogni minuto | L'ID della tua proprietà o del sito |

## Quando

Il cambio di brano (sempre, o solo durante le dirette), un ascoltatore che si collega o se ne va, un DJ che comincia o finisce, la stazione che parte o si ferma, un silenzio prolungato e il ritorno dell'audio, una richiesta musicale, un messaggio per lo studio, un programma che sta per iniziare, con [la sua locandina](shows.md#locandine), e [molte meno persone del solito](statistics.md#quanti-sabato-sera) in ascolto.

**Comincia da questa**: ntfy, o email, su **Silenzio prolungato in onda**. Ti dice che la radio è muta prima che lo facciano gli ascoltatori.

## Il testo

Il messaggio lo scrivi tu. Queste parole vengono sostituite con quello che sta succedendo:

| Scrivi | Ottieni |
|---|---|
| `{{now.title}}` `{{now.artist}}` | Il brano in onda |
| `{{station.name}}` | Il nome della stazione |
| `{{live.streamer}}` | Chi è in diretta |
| `{{listeners.total}}` | Quante persone ascoltano |
| `{{event}}` | Cosa è successo, a parole |

## Un occhio da fuori

_Dalla versione 1.14.0._ Quando il server è spento, non può scriverti. Qualcosa su un'altra linea sì. Ascolta la stazione come farebbe un ascoltatore, e ti scrive su Telegram o per email quando il suono sparisce, e di nuovo quando torna.

È in **Integrazioni > Notifiche**, nel riquadro **Un occhio da fuori**. Ce ne sono di due tipi.

**Un tuo computer che resta acceso**, a casa se il server è altrove. Può prepararlo solo chi gestisce il server.

1. Scegli a chi scrive: **Telegram** raggiunge chi lavora alla stazione ed è collegato al bot del [telecomando](remote-control.md), l'**email** vuole il server di posta in **Sistema > Impostazioni**.
2. Premi **Usa un computer**, poi scarica il programma per Windows, Mac o Linux e aprilo lì.
3. Ti scrive subito per dire che ascolta. Se quel messaggio non arriva, la pagina dice perché.

Lascia aperta la sua finestra. La prima volta chiede se deve partire da solo con il computer. Non fa i video e non vuole nient'altro di installato.

**La radio di un amico.** Premi **Ascolta un'altra radio** e scrivi l'indirizzo della sua pagina, se è fatta con OpenRegia, o del suo stream, con qualunque cosa sia fatta. È questo server ad ascoltarla. Chiedi al tuo amico di fare lo stesso con la tua, e di scrivere il tuo indirizzo tra le email.

### Quando scrive

Ogni minuto ascolta per otto secondi e apre la pagina. Se qualcosa va storto guarda di nuovo ogni 15 secondi, e scrive solo quando è andato storto per i minuti che hai scelto, all'inizio 3. Un pacchetto perso o un riavvio non ti svegliano. Può volerci un minuto in più, perché guarda una volta al minuto. Scrive quando:

- il server non risponde
- lo stream si apre e non arriva nessun suono, o c'è solo silenzio
- la pagina non si apre
- il certificato di sicurezza non è valido, o sta per scadere e nessuno l'ha rinnovato

Se è la sua linea a essere giù, o quel computer dormiva, quel tempo non conta. Se fermi tu la stazione, non avvisa nessuno.

### Da sapere

- Per scriverti a server spento, quel computer tiene il token del bot e la password del server di posta. In Windows sono chiusi con la chiave della persona che lo usa, in Mac e Linux il file lo legge solo quella persona. Scegli un computer che usano solo persone di cui ti fidi, e metti la stazione in HTTPS prima di collegarlo.
- La chiave dentro il programma è buona per un computer solo, il primo che la usa. Per spostarlo, scegli **Dagli una nuova chiave** nel suo menu.
- Se perdi il computer, eliminalo dalla pagina e cambia il token e la password: quello che aveva già ricevuto resta lì.
- Se quel computer è spento, non ascolta nessuno. La pagina dice quando si è visto l'ultima volta.
- Il silenzio si riconosce negli stream MP3 quando è completo. Con FFmpeg su quel computer anche il fruscio di una linea aperta, e anche negli altri formati. Un server che ascolta un amico ha sempre FFmpeg.
- Usa circa 180 MB al giorno con uno stream a 128 kbit/s, e non è contato tra i tuoi ascoltatori. Una radio che non è fatta con OpenRegia lo conta.

## Da non confondere con

- Le [automazioni](automations.md), che fanno qualcosa quando succede qualcosa: avviano una diretta, accendono una playlist, pubblicano una registrazione.
- La [diretta video](live-video.md), che manda la stazione stessa su YouTube, Twitch e gli altri.
- Le [chiamate](calls.md), che fanno suonare la stazione dentro Telegram e Discord.
