# La diretta in altre lingue

_Dalla versione 1.15.0._ Un interprete ascolta la tua diretta da un link e ci parla sopra, e chi ti segue in quella lingua sente lui con la diretta piano sotto. È in **Dirette > Altre lingue**, per chi può gestire i DJ.

## Come si prepara

1. Premi **Aggiungi una lingua** e scrivi il nome come lo scrive chi la parla: English, Español, Deutsch.
2. Manda il **Link per l'interprete** a chi lo farà. Chi lo apre può parlare sulla tua radio in quella lingua, quindi trattalo come una chiave. **Crea un nuovo link** chiude quello vecchio, anche per chi è già dentro.
3. L'interprete lo apre dal telefono o dal computer, mette le cuffie, scrive il suo nome e preme **Entra**. Sente la diretta come esce dal tuo server e parla quando apre il microfono.

Non c'è nessuna app da installare. Il microfono funziona solo se la tua radio è su un indirizzo sicuro (https).

## Cosa sente chi ascolta

Ogni lingua ha un indirizzo suo, per esempio `https://radio.example.com/listen/my-station/english`, per app, altoparlanti e autoradio. Sulla tua pagina, sotto il lettore, **Ascolta nella tua lingua** compare mentre c'è un interprete, e se ne va con lui.

- **Mentre l'interprete parla** la diretta si abbassa da sola un attimo prima della prima parola, e si rialza un secondo dopo l'ultima. Di quanto lo decidi nelle impostazioni della lingua.
- **Mentre sta zitto, o se l'interprete non c'è,** quell'indirizzo trasmette il programma di sempre.
- **Se gli cade la linea** chi ascolta sente la diretta senza di lui, e l'interprete rientra da solo.
- **Le due voci restano insieme.** Quello che dice l'interprete va esattamente sopra quello che stava sentendo mentre lo diceva, qualunque cosa faccia la sua connessione. L'abbiamo misurato con un browser che ripete subito tutto quello che sente: 18 millesimi di secondo di distanza, uguali dopo quindici secondi come dopo uno.

## Limiti

- Questo indirizzo è **due secondi indietro** rispetto a quello normale: il tempo che ha la voce dell'interprete per arrivare. Se la sua linea è più lenta di così qualche parola si perde, e la sua pagina lo dice.
- È un MP3 tra 64 e 192 kbps, come il tuo indirizzo principale. Non c'è nella versione per le reti instabili (HLS), e non si può tornare indietro nel tempo.
- Un interprete alla volta per ogni lingua. Aprire lo stesso link da un'altra parte prende il posto di chi c'era, ed è anche il modo per darsi il cambio.
- All'interprete servono circa 0,4 megabit al secondo in ogni direzione.
- Vale per l'audio. La diretta video resta in originale.
- Quando aggiorni OpenRegia, chi ascolta una lingua si ricollega.

## Quanto costa al server

Niente finché nessuno ascolta o interpreta. Poi ogni lingua è un MP3 in più da preparare, quante che siano le persone che lo ascoltano.
