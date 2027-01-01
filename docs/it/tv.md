# TV

Un canale fatto dei tuoi video, accanto alla radio: concerti, interviste, dirette registrate, uno dopo l'altro, giorno e notte. Tu scegli l'ordine e gli orari, e OpenRegia ci mette in mezzo jingle e pubblicità. È spenta finché non la accendi.

## Cominciare

1. Apri **TV** nel menu della stazione e premi **Carica video**. Va bene qualsiasi formato. Un video che è già tra la tua musica, o accanto alla registrazione di una diretta, lo trovi in **Già qui**.
2. I video vengono preparati, uno alla volta. Quelli pronti mostrano un'immagine e la durata.
3. Premi **Accendi la TV**.

Preparare un video è l'unico lavoro pesante, e dà la precedenza a tutto il resto del server. Si fa una volta sola: il server crea due copie, una buona e una piccola per le connessioni lente, tutte allo stesso volume. Da lì in poi consegna solo pezzi già pronti, come fa con un file.

Senza liste, tutti i video vanno in onda uno dopo l'altro, nell'ordine in cui sono arrivati.

## Liste

Con una lista scegli quali video, in che ordine e quando.

- **Da dov'era rimasta**: la volta dopo, la lista va avanti con il video seguente. Adatto a una serie.
- **Dal primo ogni volta**: adatto a qualcosa che comincia sempre allo stesso modo.
- **Mescolati**: in un ordine che cambia a ogni giro.

Una lista senza orari va in onda quando nessun'altra ha i suoi. Se ce ne sono più di una si alternano, un video per ciascuna. Una lista con gli orari va in onda solo allora, e parte appena finisce il video in onda. Con **In punto** non aspetta: il video in onda si ferma, e riprende più tardi da dov'era. Un orario con inizio e fine uguali manda tutta la lista una volta.

**Tra poco** mostra cosa va in onda fino alla stessa ora di domani.

## Jingle e pubblicità

Anche questi sono video: scegli che cosa sono dal loro menu, in **Modifica**. Ogni quanto vanno in onda lo decidi in **Opzioni**: un jingle ogni tot video, la pubblicità ogni tot minuti, e quanti spot di fila. Una pubblicità può avere un primo e un ultimo giorno.

La pubblicità aspetta la fine del video in onda. Nei più lunghi, oltre i 20 minuti, puoi lasciarla entrare anche a metà.

## Chi può guardarla

- Sulla pagina pubblica della stazione una riga dice che cosa c'è in TV, e apre la sua pagina: il video e quello che viene dopo. Puoi toglierla in **Opzioni**.
- L'indirizzo sotto **In onda adesso** funziona in VLC, nelle smart TV e nei programmi per IPTV.
- **Su YouTube, Twitch, Telegram e gli altri**: in **Integrazioni > Diretta video** aggiungi la piattaforma, e scegli la TV al posto della radio. Ricevono lo stesso video, quindi il processore non ha niente da fare. Le piattaforme della radio restano come sono.

Quante persone stanno guardando è nella pagina della TV, e nel tempo in **Statistiche > Piattaforme**.

## Quanto serve

| | 1280 × 720 | 1920 × 1080 |
| --- | --- | --- |
| Per ogni persona che guarda, al massimo | 3,5 Mbit/s | 5,7 Mbit/s |
| Sul disco per un'ora di video, al massimo | 1,8 GB | 2,7 GB |

A contare è la banda: 100 persone a 720p occupano fino a 350 Mbit/s. Se la linea del tuo server è più piccola, manda la TV a una piattaforma e falla guardare lì.

Qualità e immagini al secondo sono in **Opzioni**, e valgono per i video che aggiungi da quel momento. Gli originali dei video che carichi non vengono conservati: tieni i tuoi.

Chi gestisce il server può togliere la TV a una stazione, nei suoi [limiti](hosting.md#limiti). Lo spazio dei video conta insieme alla musica. I [backup](backups.md) completi hanno anche i video, e il [server di riserva](standby-server.md) li copia.

La TV va avanti anche quando la radio è ferma. Come per la musica, per i video serve il permesso di chi li ha fatti.
