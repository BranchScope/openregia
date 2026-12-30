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

Il cambio di brano (sempre, o solo durante le dirette), un ascoltatore che si collega o se ne va, un DJ che comincia o finisce, la stazione che parte o si ferma, un silenzio prolungato e il ritorno dell'audio, una richiesta musicale, un messaggio per lo studio, un programma che sta per iniziare, con [la sua locandina](shows.md#locandine).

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

## Da non confondere con

- Le [automazioni](automations.md), che fanno qualcosa quando succede qualcosa: avviano una diretta, accendono una playlist, pubblicano una registrazione.
- La [diretta video](live-video.md), che manda la stazione stessa su YouTube, Twitch e gli altri.
- Le [chiamate](calls.md), che fanno suonare la stazione dentro Telegram e Discord.
