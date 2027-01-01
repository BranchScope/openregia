# Una stazione per qualcun altro

Un solo OpenRegia può far andare le stazioni di più persone. Il server resta tuo, la stazione la gestiscono loro: tu decidi quanto può occupare e le dai un indirizzo tutto suo.

## Affidare una stazione

1. In **Le mie stazioni** crea la stazione, oppure prendine una che c'è già.
2. Dal suo menu scegli **Affidala a qualcuno**, poi scrivi nome ed email.
3. Manda il link che compare: lì si sceglie la password e si entra. Vale 7 giorni. Se il server può mandare email, il link parte anche da solo. Chi ha già un account qui tiene la sua password.

Quella persona gestisce tutto nella sua stazione, e non vede né le altre né le impostazioni del server. Il ruolo si chiama "Gestore di" e il nome della stazione: in **Sistema > Utenti e ruoli** puoi togliergli qualcosa, per esempio le integrazioni, oppure togliere la persona.

## Limiti

Si trovano nelle impostazioni della stazione, alla voce **Limiti e indirizzo**. Li cambia chi gestisce le stazioni del server; chi manda avanti la stazione li vede, insieme a quanto ne sta usando.

| Limite | Che cosa succede quando si raggiunge |
| --- | --- |
| Ascoltatori | Non entra nessun altro |
| Banda degli ascoltatori | Non entra nessun altro. 10 Mbit/s bastano per 78 persone a 128 kbit/s |
| Spazio dei file | Musica, registrazioni e podcast contano insieme. I file nuovi vengono rifiutati; una diretta va in onda, ma non viene registrata |
| Qualità più alta | Gli stream e le qualità nuove restano sotto, e quelli che erano sopra scendono. Gli stream senza perdita (FLAC) vengono rifiutati |
| Stream e qualità | Non se ne possono aggiungere altri |
| Processori | L'audio e i video della stazione restano su quel numero di processori, e gli altri sono liberi per il resto |
| Memoria | Se il suo processo ne chiede di più, quella stazione riparte da sola. Le altre continuano |
| Dirette video | Si possono spegnere del tutto: usano più processore di tutto il resto |
| TV | Si può spegnere: chi guarda occupa più banda di chi ascolta |

Senza limiti tutto funziona come prima: ognuno è spento finché non scrivi un numero.

Ogni stazione è un processo a sé, quindi un guasto in una non arriva alle altre. Due limiti riguardano il processo che miscela la musica e serve gli ascoltatori: processori e memoria. Il pannello, il database e l'analisi dei brani nuovi sono in comune tra tutte le stazioni.

## Un indirizzo tutto suo

Una stazione può aprirsi a un dominio suo, per esempio `radio.example.com`, accanto al suo solito indirizzo sul tuo server.

1. Chi possiede il dominio aggiunge un record di tipo **A** che punta all'indirizzo del tuo server.
2. Scrivi il dominio in **Limiti e indirizzo**.
3. Se OpenRegia ottiene i certificati da solo, quello di questo dominio arriva in pochi minuti e si rinnova da solo. Se davanti a OpenRegia c'è un altro programma che fa l'HTTPS, aggiungi il dominio anche lì, con la stessa destinazione.

A quell'indirizzo la pagina della stazione è la prima. Lo usano anche i link che la stazione condivide, nei messaggi, nelle notifiche e nelle integrazioni.
