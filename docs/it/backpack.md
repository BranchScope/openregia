# Una radio nello zaino

Un piccolo computer con una copia di tutto, per esempio un Raspberry Pi 5. A una festa o in piazza è la radio di chi è lì vicino, anche senza internet. Quando c'è la rete, il server principale può mandarla in onda anche lui. Tornata a casa, gli racconta cosa è successo.

È facoltativa, e il server principale resta sempre in onda.

## Cosa serve

- Un Raspberry Pi 5, o un qualsiasi piccolo computer con Linux, con [OpenRegia installato](../../README.it.md#installazione) nella stessa versione del server principale.
- Spazio per la musica. Viene copiata da tutti gli spazi, anche da quelli su internet: in piazza non risponderebbero.
- **L'ora giusta.** Senza internet e senza una batteria per l'orologio, un Raspberry Pi riparte da quando è stato spento, e quello che ha un orario parte al momento sbagliato. Il Pi 5 ha il connettore: la batteria costa pochi euro. Se l'orologio è sbagliato, la pagina lo dice.
- Per un Wi-Fi tutto suo, Linux con NetworkManager, come Raspberry Pi OS.

## Prepararla

1. Sul server principale apri **Sistema > Server di riserva**, vai a **Una radio nello zaino** e crea il codice. Dà accesso a tutto il server, quindi tienilo per te.
2. Sul piccolo computer, nella primissima pagina, scegli **Questo è un server di riserva, o uno zaino** e incolla il codice.
3. Aspetta la prima copia. Poi il piccolo computer copia da solo le novità, quando è a casa e acceso.

In **Come viaggia** scegli il resto: quali stazioni porta con sé, se va in onda da sola quando la accendi lontano da casa, e se il server principale manda in onda anche lei.

## In piazza

1. Accendila. Dopo circa un minuto senza il server principale va in onda da sola. Puoi anche premere **Portala in giro** prima di partire.
2. Chi è sulla stessa rete apre il suo indirizzo, e trova la pagina pubblica con la musica, le richieste e i messaggi. Tu entri con il tuo solito account.
3. Se la spegni e la riaccendi, continua il viaggio.

I DJ [si collegano](../../README.it.md#collegare-un-dj) al suo indirizzo con i loro soliti account. Per parlare dal browser un telefono vuole HTTPS: vedi sotto, oppure usa un programma come BUTT o Mixxx.

### Un Wi-Fi tutto suo

```sh
./openregia.sh wifi on "Radio in piazza" una-password
```

Chi ci entra apre `http://radio.lan`. Senza password il Wi-Fi è aperto a tutti. Per spegnerlo: `./openregia.sh wifi off`.

- Il Wi-Fi del computer a quel punto è occupato. Per avere internet nello stesso momento usa un cavo, o un telefono collegato via USB che condivide la sua rete.
- I telefoni dicono che questo Wi-Fi non ha internet, e chiedono se restare. La risposta è sì.

### L'indirizzo di sempre

Accendi **L'indirizzo di sempre funziona anche lì vicino**, copia di nuovo a casa, e aggiungi il tuo indirizzo al Wi-Fi:

```sh
./openregia.sh wifi on "Radio in piazza" una-password --address radio.example.com
```

Chi ci entra apre l'indirizzo che conosce già, con HTTPS, e funziona anche l'[app](app.md) della stazione. Deve esserci il certificato del server principale, che dura fino a tre mesi: ogni copia porta quello nuovo. Funziona se del certificato si occupa OpenRegia, e non un altro programma davanti.

## Quando c'è la rete

Con **Quando c'è la rete va in onda anche sul server principale**, il server principale tratta lo zaino come un DJ che va in diretta. I suoi ascoltatori lo sentono circa dieci secondi dopo, con i titoli. Un buco della rete di pochi secondi non si sente. Se dura di più torna la musica del server principale, e poi di nuovo lo zaino. Chi è al server principale può sempre mandarlo via.

Intanto il server principale comincia anche a ricevere quello che è successo.

## Di nuovo a casa

Premi **Sono tornato**. Le stazioni dello zaino si fermano, e appena il server principale risponde riceve:

- i brani e chi ha ascoltato, che entrano nelle [statistiche](statistics.md) e nei [rapporti](reports.md);
- le registrazioni delle dirette, con il loro video, e finiscono nel podcast se hai scelto così;
- messaggi, richieste di brani e voti;
- la musica che hai aggiunto durante il viaggio.

Ogni cosa arriva una volta sola, anche se la linea cade a metà. Poi lo zaino torna a copiare il server principale. Se era solo una prova, **Dimentica questo viaggio** butta via tutto.

Quello che *cambi* durante un viaggio resta lì: playlist, palinsesto e impostazioni si cambiano sul server principale.

## Se la perdi

Uno zaino si può dimenticare su una panchina. Dentro ci sono la musica, i tuoi account con le password in una forma che non si può leggere, e i testi della stazione. Non ci sono le chiavi di piattaforme, spazi, bot e posta, né l'elenco di chi ha ascoltato a casa: vengono buttati via dopo ogni copia. Per questo dirette video, bot, avvisi e backup da lì non partono mai.

Sul server principale premi **Scollega**, e il suo codice non vale più niente. Se aveva il certificato dell'indirizzo di sempre, richiedine anche uno nuovo.

Tutto questo lo abbiamo provato tra due server, e con gli strumenti di NetworkManager. Non ancora con un vero Raspberry Pi in una vera piazza.
