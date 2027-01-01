# Due reti insieme

_Dalla versione 1.15.0._ Se il computer da cui trasmetti è collegato a due reti, per esempio il Wi-Fi del locale e un telefono attaccato con il cavo, la diretta può uscire da entrambe. Quando una cade, non se ne accorge nessuno. Si trova in **Dirette > Studio**, ed è spento finché non lo accendi.

## Come si usa

1. Collega il computer alle due reti, e lasciale accese tutte e due.
2. Nello **Studio**, sotto **La linea di questo dispositivo**, scegli che può cadere per 4 o per 10 secondi.
3. Accendi **Due reti insieme** e vai in diretta.

Guarda la riga sotto l'interruttore:

- **Le due reti stanno portando tutte e due la tua diretta**: funziona. Fai una prova: spegni un momento il Wi-Fi, e la diretta continua.
- **La tua diretta passa da una rete sola**: il browser non ne ha trovata una seconda che arrivi al server. La diretta esce come sempre, e niente va peggio di prima. Lo Studio continua a provare, quindi puoi collegare la seconda rete anche durante la diretta.

A dirlo è il server, che vede da dove arriva il suono. Non è un'ipotesi del browser.

## Come funziona

Una pagina web non può scegliere la rete da usare: decide il computer. Ma per un tipo di connessione, quella fatta per le chiamate (WebRTC), il browser prova tutte le reti che ha. OpenRegia ne apre due, e il server non risponde alla seconda finché arriva dalla rete della prima. Così la seconda può aprirsi solo dall'altra rete, se c'è.

Ogni quarto di secondo di suono esce da tutte e due, con il suo numero, e vale la prima copia che arriva. La registrazione è fatta con gli stessi pezzi, quindi non manca niente e niente c'è due volte.

## Che cosa abbiamo misurato

Un computer con due reti, una veloce e una come quella di un telefono (30 millesimi di secondo per ogni verso, un pacchetto perso su cento). Abbiamo tagliato la prima per 20 secondi, poi la seconda per altri 20, con una linea che può cadere per 4:

| | Fuori onda |
| --- | --- |
| Due reti insieme | 0 secondi |
| Una connessione, come prima | 13 secondi |

## Dove funziona, e dove forse no

- **Provato:** Chromium su Linux. Linux manda tutto dalla rete principale se nessuno gli dice altro, quindi alla seconda serve una regola sua (`ip rule`), e senza quella lo Studio dice che funziona una rete sola. Abbiamo provato anche questo.
- **Non provato:** Windows, Mac, Firefox e Safari. Accendilo e leggi che cosa dice lo Studio.
- **Telefoni: non farci conto.** Non l'abbiamo provato, e molti telefoni addormentano la rete mobile mentre il Wi-Fi funziona, oppure non la lasciano usare alle pagine. Se lo Studio dice due reti, è vero. Altrimenti usa un computer con il telefono collegato, oppure un router che unisce due linee.
- Le due reti devono uscire su internet con due indirizzi diversi. Il cavo e il Wi-Fi dello stesso router sono una rete sola.
- La porta 8000 del server deve essere aperta **per UDP**: vedi [Andare in diretta](going-live.md#da-obs-e-altri-programmi-video). Se il server vede arrivare tutti da un solo indirizzo, come dietro certi proxy, non può distinguere due reti e dice una.
- Funziona con IPv4.
- Consuma **il doppio dei dati**: con i 192 kbps dello Studio, circa 90 MB all'ora su ogni rete.
- Vale per il suono dello Studio. La telecamera e gli ospiti usano una rete sola.
