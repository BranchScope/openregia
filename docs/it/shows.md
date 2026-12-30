# Programmi, avvisi e ospiti

Un programma mette insieme le playlist e i DJ che lo fanno, e dà loro una pagina che la gente può seguire. Gli ospiti entrano dal loro telefono o computer, con un link.

## Programmi

Tutto si trova in **Programmi**. Premi **Nuovo programma**, dagli un nome e scegli playlist e DJ: gli orari vengono dal loro palinsesto, quindi non scrivi niente due volte. Poi aggiungi un'immagine, due parole e chi conduce.

La pagina pubblica elenca i programmi e dice quale è in onda. Ogni programma ha la sua pagina con conduttori, orari e puntate da riascoltare. Nell'[editor dei temi](themes.md) il blocco si chiama **Programmi**.

### Registrazioni che diventano puntate

Se la registrazione delle dirette è accesa, nella pagina **Audio**, ogni registrazione dei DJ di un programma compare accanto al programma. **Pubblica come puntata** la mette in un podcast, che OpenRegia crea la prima volta. Può succedere anche da solo, con **Pubblica da sola ogni registrazione**.

All'inizio l'opzione è spenta: per far riascoltare una registrazione, la musica che c'è dentro di solito richiede una licenza che una web radio non ha. Un programma di solo parlato non ha questo problema.

## Avvisi sul telefono

Chi apre la pagina di un programma può premere **Avvisami quando comincia**. Quando il programma comincia, il telefono o il computer mostra una notifica, anche con il browser chiuso. Non serve un account né un'email: OpenRegia tiene solo l'indirizzo che il browser gli dà per questo.

- Serve HTTPS.
- **Su iPhone e iPad** la pagina deve prima stare nella schermata Home: Condividi, poi Aggiungi alla schermata Home. Apple permette le notifiche solo lì.
- Gli avvisi passano dal servizio di chi fa il browser, come Apple, Google o Mozilla. Sono cifrati: quel servizio non li legge.

## Ospiti in diretta

Nello **Studio** premi **Invita un ospite** e manda il link. Chi lo apre scrive un nome, permette il microfono ed è in studio con te, senza installare niente. Anche i DJ senza account possono invitare ospiti dalla loro pagina.

- Gli ospiti sentono il programma e te. Gli ascoltatori sentono un ospite solo dopo che premi **Manda in onda**.
- Possono essere fino a sei alla volta. Ognuno ha il suo volume e il suo livello.
- **Parla con gli ospiti anche a microfono chiuso** serve a mettersi d'accordo mentre va un brano.
- Il link vale per tutto il programma, e anche se chiudi la pagina e ci torni. **Crea un nuovo link** lascia fuori chi aveva quello vecchio.
- Le cuffie fanno la differenza: senza, il browser dell'ospite toglie l'eco e con l'eco se ne va un po' di voce.

### Se un ospite non riesce a collegarsi

La voce va direttamente dal browser dell'ospite al tuo, quindi non aspetta il server e non usa la sua banda. Alcune reti non lo permettono, spesso quelle degli uffici e di certi operatori mobili. La pagina dell'ospite lo dice, e di solito basta cambiare rete, per esempio passare dal Wi-Fi ai dati mobili.

Se capita spesso, installa un ponte come [coturn](https://github.com/coturn/coturn) e scrivi il suo indirizzo in **Sistema > Impostazioni > Ospiti delle dirette**. I browser lo usano solo quando serve.

Per trovarsi, i browser chiedono a un server esterno il proprio indirizzo su internet. È quello di Cloudflare, se non ne scrivi un altro, o `none` per farne a meno. L'audio non ci passa.
