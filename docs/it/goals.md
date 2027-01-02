# Obiettivi e grazie

_Dalla versione 1.10.0._ Di' per cosa ti servono i soldi, mostra a che punto sei e ringrazia per nome chi ti aiuta. È in **Dirette > Obiettivi e grazie**, per chi può usare lo Studio.

**I soldi non passano mai da qui.** La gente dona sulla pagina del servizio che usi, e i soldi vanno direttamente sul tuo conto lì. Il servizio dice a OpenRegia solo il nome e l'importo.

## Un obiettivo

1. Premi **Nuovo obiettivo**. Scrivi cosa ti serve, quanto costa e quanto hai già. Senza una cifra non c'è la barra, solo i grazie.
2. In **Dove donare** incolla l'indirizzo della tua pagina su Ko-fi, PayPal, Stripe o un altro servizio. Diventa il pulsante nella pagina pubblica.
3. Scegli dove si vede: nella pagina pubblica, e nella [diretta video](live-video.md) sempre oppure ogni tanto, per 25 secondi ogni cinque minuti e ogni volta che qualcuno dona.

L'obiettivo attivo è uno alla volta. Gli altri restano nell'elenco, e puoi farne tornare attivo uno.

## I doni che arrivano da soli

Premi **Collega un servizio**. Per ognuno la finestra ti dà un indirizzo da incollare lì, e ti chiede il segreto che distingue i messaggi veri da quelli falsi.

| Servizio | Dove incollare l'indirizzo | Buono a sapersi |
|---|---|---|
| Ko-fi | ko-fi.com/manage/webhooks | Il verification token è nella stessa pagina, sotto Advanced |
| PayPal | Impostazioni conto, Notifiche, Notifiche immediate di pagamento | Serve un conto business. Conta ogni pagamento, anche quelli che non sono doni. OpenRegia chiede a PayPal se ogni messaggio è vero |
| Stripe | Sviluppatori, Webhook | Crea un link di pagamento e aggiungici un campo di testo facoltativo chiamato Nome: senza, non si può ringraziare nessuno per nome |
| Buy Me a Coffee | Integrations, Webhooks | Il signing secret è lì |
| Qualsiasi altro | Un programma che sappia mandare una richiesta web | Nella finestra c'è un esempio |

- Gli indirizzi sono segreti: chi ne ha uno potrebbe aggiungere doni che non esistono. **Crea nuovi indirizzi** chiude quelli vecchi.
- Lo stesso dono annunciato due volte conta una volta sola.
- Puoi segnare i doni anche a mano, per esempio quelli in contanti.
- Un dono in un'altra valuta non conta finché non scrivi quanto vale: OpenRegia non conosce i cambi.

Questi servizi sono stati provati con messaggi scritti come dicono le loro guide, non con account veri. Dopo averne collegato uno, fai tu un piccolo dono e guarda se arriva.

## I grazie

Quando arriva un dono, un cartello con il nome appare per dodici secondi nella pagina pubblica e nella diretta video. **Prova il grazie** lo mostra con un nome inventato.

**Il nome lo controlli prima tu.** Come nome si può scrivere qualsiasi cosa, quindi aspetta che tu prema **Ringrazia**, in questa pagina o nello **Studio**. Se lo spegni, i nomi escono da soli. Chi non lascia un nome viene ringraziato senza, e **Togli il nome dalla pagina** ne leva uno quando vuoi. L'importo si dice solo se lo scegli tu.

## Un indirizzo tutto suo per chi dona

_Dalla versione 1.16.0._ Chi dona la cifra che scegli, o di più, riceve un codice. Con quello ascolta la radio senza pubblicità, o con una qualità che hanno solo loro. È spento finché non lo accendi: **Dirette > Obiettivi e grazie > Chi ti sostiene**, per chi può modificare il profilo della radio.

1. Accendi **Dai un indirizzo a chi dona**, e scegli la cifra, la valuta e quanti giorni dura. Un'altra donazione con la stessa email lo allunga.
2. **Senza pubblicità**: mentre gli altri sentono lo spot, loro sentono un po' di musica, da una tua playlist o un brano qualsiasi. Non finisce nell'elenco dei brani trasmessi, ma c'è nei [rapporti per le società di raccolta](reports.md), con quante persone l'hanno sentita.
3. **Una qualità che hanno solo loro**: in **Stazione > Audio** aggiungi una qualità e accendi **Solo per chi sostiene la radio**. Gli altri non la vedono, e il suo indirizzo senza codice non si apre.
4. Copia l'indirizzo della pagina dove trovano il codice, e mettilo nei ringraziamenti del servizio dove si dona. Su Stripe usa quello più lungo come pagina dopo il pagamento: il codice appare da solo.

**Come arriva il codice.** Se hanno lasciato un'email al servizio e il tuo server può mandare email (**Sistema > Impostazioni**), parte per email. Altrimenti scrivono in quella pagina il numero del pagamento. Ko-fi, PayPal, Stripe e Buy Me a Coffee comunicano l'email solo se la persona ne ha lasciata una.

**Come si usa.** Nella pagina pubblica scrivono il codice una volta, e quel dispositivo lo ricorda. Per una radio, una cassa o un'app c'è un indirizzo, come `https://radio.example.com/listen/radio/ABCDEFGHJKLM`, che non ha bisogno d'altro. Finiti i giorni non resta muto: suona quello che sentono tutti.

**Se un indirizzo gira.** Quando suona insieme in più posti di quanti ne permetti, te lo dice la Panoramica, e anche [Telegram](notifications.md) se lo usi. Chi sta nella stessa casa conta come un posto, e un telefono che passa dal Wi-Fi alla rete mobile può contare come due per un momento. **Dai un indirizzo nuovo** chiude subito quello vecchio, ovunque stia suonando, e manda il nuovo. Niente si chiude da solo.

Puoi anche dare un indirizzo a mano, a un amico o a chi ha donato in contanti, con o senza una fine.

### Cosa sapere

- Senza pubblicità funziona sulle qualità MP3 e AAC e su quella automatica. Su FLAC, Ogg Vorbis e Opus, e su un flusso che arriva da altrove, gli spot restano.
- Prima e dopo ogni spot tutti sentono circa un secondo di silenzio, solo mentre un sostenitore è in ascolto. Chi si collega nei pochi secondi prima di uno spot può sentire quello.
- Le donazioni in un'altra valuta, o più piccole, non danno un codice da sole. E una seconda donazione senza email non allunga la prima: crea un codice nuovo.
- **Abbonamenti.** Con Stripe, dalla versione 1.19.1, arriva ogni pagamento: chi lo aveva già collegato aggiunge l'evento `invoice.paid` al webhook, su Stripe. Quelli dopo il primo non hanno nome né parole, perché Stripe non li manda di nuovo. Con Buy Me a Coffee arriva solo il primo: aggiungi i giorni a mano.
- Il nome e l'email di chi dona restano qui finché non elimini la persona dall'elenco. Se ne vanno con la radio quando la elimini.

## Prima di chiedere soldi

In alcuni paesi una raccolta fondi ha le sue regole: sulle tasse, su chi la può fare, su cosa va dichiarato. OpenRegia non le conosce: informati prima. E un annuncio in onda che chiede soldi può contare come pubblicità per la tua licenza musicale.
