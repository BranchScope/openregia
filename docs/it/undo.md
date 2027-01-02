# Annulla

_Dalla versione 1.11.0._ Ogni modifica fatta nel gestionale si può riportare indietro, anche il giorno dopo. Il motivo è semplice: in una stazione con più persone, prima o poi qualcuno cancella la playlist sbagliata.

## Subito

Dopo una modifica compare in basso un messaggio con **Annulla**. Premilo, o premi Ctrl+Z finché è lì, e tutto è come prima: la playlist con i suoi brani e i suoi orari, il brano con il suo file, le impostazioni con i loro valori.

Se annulli per sbaglio, annulla anche quello.

## Più tardi

Apri il **Log** della stazione, poi **Registro attività**. C'è chi ha cambiato che cosa e quando, com'era e com'è diventato. Quello che può ancora tornare indietro ha **Rimetti com'era**.

Chi amministra ce l'ha anche per tutto il server, in **Sistema > Registro attività**.

- Se dopo qualcuno ha cambiato la stessa cosa, OpenRegia dice che cosa e chiede prima di andare avanti.
- In una pagina di impostazioni torna indietro solo quello che quella modifica aveva toccato. Ciò che altri hanno cambiato dopo resta.
- _Dalla versione 1.20.1._ Riportare indietro una modifica non dà a nessuno un permesso che oggi non potresti dare a mano. In quel caso **Rimetti com'era** non c'è.
- Le modifiche si possono riportare indietro per 30 giorni. Dopo restano nell'elenco, per memoria.

## Quello che cancelli aspetta in un cestino

Brani, puntate e registrazioni non si cancellano subito: aspettano in un cestino dentro il loro archivio, così possono tornare. In **Sistema > Impostazioni** scegli per quanto con **Tieni quello che cancelli**: all'inizio 7 giorni, 0 per cancellare subito.

- Il cestino occupa spazio. In **Sistema > Archivi** vedi quanto, e **Svuota il cestino** lo libera.
- Quando il disco sta per riempirsi il cestino si svuota da solo, dal file più vecchio.
- Una stazione cancellata torna con la sua musica e i suoi programmi, ma senza le statistiche e l'elenco di quello che ha mandato in onda.

## Chi usava la cosa cancellata

_Dalla versione 1.11.14._ Tutto quello che la usava continua a funzionare senza:

| Cancelli | Che cosa succede a chi la usava |
| --- | --- |
| Un brano | Esce dalle playlist e dai pulsanti dello **Studio**. La sua puntata di podcast non è più pubblicata. Il report dei diritti dice ancora chi l’ha scritto |
| Una playlist | Il suo podcast tiene le puntate, e le nuove si aggiungono a mano. I suoi minuti dell’[orologio](clock.md) tornano alla rotazione di sempre. Il voto per il prossimo brano si ferma |
| Un DJ | Le registrazioni restano, se lo dici tu, con il nome di chi le ha fatte |
| Un podcast, un programma, un annuncio | Il programma, la scaletta o l’orologio che lo usava resta, senza |

Quando qualcosa resta senza niente da fare lo dice la **Panoramica**: uno sponsor che non ha più registrazioni, un’automazione che usa qualcosa di cancellato.

## Quello che non torna indietro

- Quello che è già successo: un brano andato in onda, un messaggio spedito, una diretta su una piattaforma.
- Password e chiavi: per sicurezza nel registro non si scrivono mai.
- Tutto insieme, com'era a una certa ora: per quello c'è il [backup continuo](backups.md#backup-continuo).
