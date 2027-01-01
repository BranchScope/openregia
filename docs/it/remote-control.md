# Telecomando su Telegram

Scrivi in privato a un bot e il telefono diventa il pannello di controllo: salti un brano, accendi una diretta video, leggi che cosa hanno scritto gli ascoltatori, mandi in onda la tua voce. Non c'è niente da installare e funziona da ovunque.

Questo bot non è quello delle [chiamate Telegram](calls.md). Vive dentro OpenRegia e non ha bisogno del contenitore aggiuntivo.

## Come si prepara

Un solo bot basta per tutto il server. Lo sceglie un amministratore, una volta sola:

1. Su Telegram scrivi `/newbot` a [@BotFather](https://t.me/BotFather) e copia il token che ti dà.
2. In OpenRegia apri **Il mio profilo** e incollalo sotto **Telecomando su Telegram**.

Poi ogni persona che lavora in una stazione apre **Il mio profilo** e preme **Collega il mio Telegram**. Si apre Telegram con il bot già pronto: premi **Avvia**. Il link funziona una volta sola e dura 15 minuti.

## Che cosa puoi fare

- Vedere che cosa c'è in onda, quanti ascoltano e quanti guardano altrove. L'ultimo menu si aggiorna da solo, in silenzio, per dodici ore da quando lo tocchi: subito quando cambia il brano, entro un minuto quando gli ascoltatori vanno e vengono.
- Saltare il brano, avviare o fermare la stazione. Prima di fermarla, il bot chiede conferma.
- Accendere e spegnere le [dirette video](live-video.md).
- Leggere i messaggi degli ascoltatori.
- **Mandare un messaggio vocale** e scegliere: in onda dopo questo brano, oppure conservato tra la musica.
- Passare da una stazione all'altra, se lavori in più di una.

Con gli **Avvisi** accesi il bot ti scrive quando un ascoltatore lascia un messaggio, scritto o a voce, quando la stazione resta muta e quando il suono torna. Se la stazione ha scelto così, qui arriva anche [la pagina del mese](statistics.md#il-mese-in-una-pagina), a chi può vedere le statistiche.

## Chi può fare che cosa

Su Telegram ognuno può fare quello che il suo account può fare in OpenRegia, e niente di più. Se togli un permesso, sparisce anche il pulsante. Per scollegare un telefono apri **Il mio profilo** e premi il cestino accanto al suo nome.

Il bot risponde solo in privato e solo a chi è collegato. Il token resta sul tuo server e non viene più mostrato.
