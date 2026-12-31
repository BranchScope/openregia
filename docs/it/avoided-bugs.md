# Che cosa ci hanno insegnato le segnalazioni di AzuraCast

Il punto di partenza è l'elenco delle segnalazioni pubbliche su [github.com/AzuraCast/AzuraCast](https://github.com/AzuraCast/AzuraCast/issues), letto a dicembre 2026. Alcune potrebbero essere già risolte nelle versioni più recenti. OpenRegia non corregge quel codice: è un altro programma, progettato per non cadere negli stessi problemi.

## Provati su un'installazione in funzione

Ognuno ha una prova automatica in `backend/livetest` o fra le prove del backend.

| Segnalazione | Problema | In OpenRegia | Prova |
|---|---|---|---|
| [8747](https://github.com/AzuraCast/AzuraCast/issues/8747), [8774](https://github.com/AzuraCast/AzuraCast/issues/8774) | La coda sullo schermo e l'audio si separano dopo salti, «in onda adesso» e riavvii | C'è una sola coda, tenuta dal server; il motore audio riceve un brano alla volta | t2, t5 |
| [7554](https://github.com/AzuraCast/AzuraCast/issues/7554), [7928](https://github.com/AzuraCast/AzuraCast/issues/7928) | Le playlist che devono interrompere partono in ritardo o tornano al brano di prima | L'interruzione va in cima alla coda e il brano sfuma: in onda circa 3 secondi dopo l'ora stabilita | t9 |
| [8054](https://github.com/AzuraCast/AzuraCast/issues/8054) | Il DJ sembra ancora in diretta dopo essersi scollegato | Lo stato è quello della connessione reale | t3, t9 |
| [7599](https://github.com/AzuraCast/AzuraCast/issues/7599) | Due DJ uno dopo l'altro finiscono nella stessa registrazione | Ogni connessione ha la sua sessione e il suo file | t3 |
| [6499](https://github.com/AzuraCast/AzuraCast/issues/6499) | Brani diversi con titoli non latini considerati uguali | L'identità di un brano tiene conto di ogni alfabeto | t4 |
| [8724](https://github.com/AzuraCast/AzuraCast/issues/8724) | Rinominare `Rock` tocca anche `Rock Classics` | Le cartelle si confrontano per intero | t4 |
| [8716](https://github.com/AzuraCast/AzuraCast/issues/8716) | File non trovati quando il percorso contiene `%` | Percorsi con qualsiasi carattere | t4 |
| [8586](https://github.com/AzuraCast/AzuraCast/issues/8586) | Salvare i dettagli cancella gli altri tag del file | Si scrivono solo i campi modificati, su una copia che sostituisce l'originale a lavoro finito | t4 |
| [8594](https://github.com/AzuraCast/AzuraCast/issues/8594) | Il feed dei podcast dichiara una dimensione sbagliata | Dimensione in byte, confrontata con il file scaricato davvero | t7 |
| [8209](https://github.com/AzuraCast/AzuraCast/issues/8209) | Alcuni brani di una playlist casuale non passano mai | Il mazzo si mescola e si usa tutto prima di ricominciare | prove dello scheduler |
| [8746](https://github.com/AzuraCast/AzuraCast/issues/8746), [8771](https://github.com/AzuraCast/AzuraCast/issues/8771) | Altri brani si infilano fra i blocchi di una scaletta | La scaletta entra in coda tutta insieme | prove dello scheduler |
| [8778](https://github.com/AzuraCast/AzuraCast/issues/8778) | I jingle passano una volta sola | I brani si contano di nuovo a ogni scelta | prove dello scheduler |
| [8792](https://github.com/AzuraCast/AzuraCast/issues/8792) | Una stazione nuova resta muta per minuti | Suona pochi secondi dopo il primo caricamento | t10 |
| [8767](https://github.com/AzuraCast/AzuraCast/issues/8767) | I caricamenti falliti lasciano file orfani | Il file entra nell'archivio solo dopo i controlli | t4 |
| [8649](https://github.com/AzuraCast/AzuraCast/issues/8649) | Non parte con un altro utente di sistema | L'immagine gira senza root e senza privilegi | installazione |
| [8713](https://github.com/AzuraCast/AzuraCast/issues/8713), [8727](https://github.com/AzuraCast/AzuraCast/issues/8727) | Icecast si blocca o va in crash | Icecast non c'è: il server di streaming fa parte di OpenRegia e chi ascolta resta collegato durante i riavvii | t5, t9 |

## Coperti dal progetto, senza una prova dedicata

Il codice ne tiene conto, ma non ho riprodotto il caso esatto della segnalazione: [6565](https://github.com/AzuraCast/AzuraCast/issues/6565) (brani sbagliati dopo uno stream remoto), [6223](https://github.com/AzuraCast/AzuraCast/issues/6223) e [8721](https://github.com/AzuraCast/AzuraCast/issues/8721) (AutoDJ e dirette), [867](https://github.com/AzuraCast/AzuraCast/issues/867) (titolo vuoto quando si collega un DJ), [8569](https://github.com/AzuraCast/AzuraCast/issues/8569) (file HLS dimenticati), [8582](https://github.com/AzuraCast/AzuraCast/issues/8582) (periodi spostati nei resoconti), [8650](https://github.com/AzuraCast/AzuraCast/issues/8650) (copertine rovinate), [4898](https://github.com/AzuraCast/AzuraCast/issues/4898) (processi rimasti dopo aver eliminato una stazione), [2525](https://github.com/AzuraCast/AzuraCast/issues/2525) (nome utente dei server esterni), [6893](https://github.com/AzuraCast/AzuraCast/issues/6893) (passkey).

## Trovati e corretti in OpenRegia durante le prove

- Un'interruzione programmata poteva fermare tutto il server; ora un errore in una stazione non tocca le altre.
- Un archivio S3 irraggiungibile bloccava le pagine; ora la radio va avanti con i brani già scaricati.
- Chi gestiva gli utenti senza essere amministratore poteva darsi altri permessi.
- I file caricati via SFTP comparivano solo alla scansione successiva.
