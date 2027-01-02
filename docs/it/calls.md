# Chiamate su Telegram e Discord

La tua stazione può suonare dentro la videochat di un gruppo Telegram e nei canali vocali di un server Discord. Si ascolta tutti insieme, senza uscire dalla chat, e la musica parte con un comando.

Trovi tutto in **Integrazioni > Chiamate**.

| | Telegram | Discord |
|---|---|---|
| Audio | Sì | Sì |
| Diretta video | Sì, fino a 4K | No: Discord non permette ai bot di inviare video |
| Persone contate nelle statistiche | Sì | Sì |
| Cosa serve | Un bot e un secondo account Telegram | Un bot |
| Comandi | `/play` `/video` `/stop` `/now` | `/play` `/stop` `/now` |

## Accendere i bot

I bot sono un contenitore separato, spento all'inizio. Sul server, nella cartella di OpenRegia:

```bash
./openregia.sh bots on
```

Su Windows è `.\openregia.ps1 bots on`. La prima volta scarica circa 300 MB. `bots off` li toglie e conserva le impostazioni.

## Telegram

1. Su [my.telegram.org](https://my.telegram.org) crea un'applicazione e copia `api_id` e `api_hash`.
2. Scrivi `/newbot` a [@BotFather](https://t.me/BotFather) e copia il token.
3. In OpenRegia premi **Configura** e incolla tutti e tre.
4. Accedi con l'account che entra nelle chiamate: numero di telefono, codice e, se c'è, la password della verifica in due passaggi. OpenRegia usa la password una volta sola e non la salva.
5. Premi **Aggiungi il bot a un gruppo** e scegli il gruppo: Telegram propone già i due permessi che servono, invitare persone e gestire le videochat. Poi scrivi lì `/play` e, la prima volta, di' di sì in OpenRegia: vedi [chi può portarlo dove](#chi-può-portarlo-dove).

Perché serve anche un account? Telegram non permette ai bot di entrare nelle videochat. **Usa un secondo account, non quello personale**: Telegram può limitare gli account che si comportano come programmi, e chi controlla il tuo server controlla quell'account.

Possono dare i comandi solo gli amministratori del gruppo, tranne `/now`, che è per tutti.

## Discord

1. Nel [portale sviluppatori di Discord](https://discord.com/developers/applications) crea un'applicazione.
2. In **Bot** premi **Reset Token** e copia il token.
3. In OpenRegia premi **Configura** e incollalo.
4. Premi **Porta il bot sul tuo server** e scegli il server.
5. Entra in un canale vocale e usa `/play`: la prima volta di' di sì in OpenRegia ([chi può portarlo dove](#chi-può-portarlo-dove)). In ogni server il bot suona in un canale alla volta: usato in un altro canale, `/play` lo sposta lì.

All'inizio `/play` e `/stop` sono solo per chi può gestire il server. Per permetterli anche ad altri apri **Impostazioni server > Integrazioni** su Discord e scegli il bot.

Qui OpenRegia usa solo bot ufficiali. Automatizzare un account personale è contro le regole di Discord, che lo banna.

## Dal gestionale

**Aggiungi una chiamata** fa lo stesso di `/play`, senza scrivere nella chat e senza chiedere. Le chiamate accese ripartono da sole dopo un riavvio. Se qualcuno chiude la chiamata o fa uscire il bot, la chiamata si spegne: non torna senza invito.

## Chi può portarlo dove

Chiunque può aggiungere un bot a un gruppo o a un server suo, dove è lui a comandare. Per questo un `/play` da un posto nuovo (un gruppo, o un canale vocale) non avvia niente: compare nell'elenco come **Aspetta il tuo sì**, e non entra nessuno, né il bot né l'account. Accendilo e ci va subito; da quel momento lì `/play` e `/stop` funzionano senza chiedere. Eliminalo e viene dimenticato. I posti che avevi già continuano a funzionare.

Se vuoi che tutti portino la stazione dove preferiscono, accendi **Chiunque può portare la stazione in un gruppo suo**. Con Telegram questo significa che il tuo secondo account entra in gruppi scelti da sconosciuti.

## Quanto costa al server

I bot prendono il suono della stazione [prima che un indirizzo lo comprima](sound.md). OpenRegia lo comprime una volta per tutte le chiamate, al massimo che il formato permette. Una chiamata di Telegram lo riceve così com'è. Il bot lo comprime di nuovo solo per una chiamata in cui scegli un [suono più leggero](#il-suono-di-una-chiamata-telegram), e questo prende circa l'1% di un core di un processore recente. L'immagine del video viene inoltrata così com'è. Su Discord la qualità la decide il server, e il bot adatta il suono: fino a 96 kbit/s, o 384 con il livello di potenziamento più alto. Ogni chiamata usa circa la banda di un ascoltatore. Con il video acceso il server deve anche disegnarlo: vedi la [diretta video](live-video.md#cosa-serve-al-server).

Un [server di riserva](standby-server.md) non accende l'account Telegram quando subentra: lo stesso account collegato da due posti viene disconnesso da Telegram.

## Il suono di una chiamata Telegram

_Dalla versione 1.20.1._ In **Integrazioni > Chiamate** ogni chiamata ha il suo **Suono**, accanto alla qualità del video. Qualsiasi suono va con qualsiasi video, e cambiarlo non fa uscire l'account dalla chiamata: quello nuovo prende il posto subito, senza una pausa.

| Suono | Cosa parte | Quando |
|---|---|---|
| **Migliore** | 510 kbit/s, stereo | Quello di sempre: il massimo che una chiamata può portare |
| **Bilanciato** | 256 kbit/s, stereo | La metà dei dati. Nelle nostre misure, quello che manca resta sotto ciò che un orecchio può notare |
| **Leggero** | 128 kbit/s, destra e sinistra insieme | Per le connessioni deboli. La musica piena e i piatti perdono qualcosa |

Fino alla 1.20.0 una chiamata perdeva pezzetti di suono quando il processore del server era occupato, per esempio mentre si caricavano molti brani. Nelle nostre prove non succede più: i pezzetti arrivano un po' in ritardo, e le app di Telegram lo recuperano.

**Una chiamata non suona come la tua radio, e più kbit/s non cambiano la cosa.** Con **Migliore**, quello che parte è ciò che ha fatto OpenRegia, senza comprimerlo di nuovo. Il resto succede nell'app di chi ascolta:

- Per quanto si legge nel loro codice, le app di Telegram suonano una chiamata in un canale solo: senti destra e sinistra insieme. Non l'abbiamo provato su ogni dispositivo.
- Quando la connessione è irregolare, l'app accelera o rallenta la musica per un istante per stare al passo. Un video pesante lo fa succedere più spesso sulle connessioni sotto gli 8 Mbit/s circa: lì scegli una qualità più bassa per il **video**.
- I telefoni trattano una chiamata come una voce, e alcuni ne cambiano il suono.

Chi vuole ascoltare bene apre la pagina della stazione.

## Durante un aggiornamento

_Dalla versione 1.15.0._ **Le chiamate vanno avanti mentre OpenRegia si aggiorna o si riavvia, e anche se si blocca.** Il bot e l'account restano dentro, e il suono non si ferma. Il video per il tempo di un aggiornamento viene preparato prima, quindi va avanti anche lui. Dopo un blocco, o se durante l'aggiornamento c'è qualcuno in diretta, l'ultima immagine resta ferma per qualche secondo, poi il video riprende dal punto in cui è la stazione.

- Un comando scritto in quei secondi non riceve risposta: riscrivilo un attimo dopo.
- Cambiare il volume o il suono di una chiamata, o accendere e spegnere il suo video, non la fa più uscire e rientrare.
- I bot vengono sostituiti solo quando cambia qualcosa nel loro programma, e succede di rado. Quella volta le chiamate escono e rientrano da sole, una volta. Succede quando passi da una versione precedente alla 1.15.0, e di nuovo con l'aggiornamento alla 1.20.1.
- `./openregia.sh restart` lascia stare i bot. Per farli ripartire usa `bots off` e poi `bots on`.

## Diritti sulla musica

Una chiamata di gruppo può contare come trasmissione al pubblico. La licenza della tua web radio potrebbe non coprirla: chiedi a chi te l'ha rilasciata.
