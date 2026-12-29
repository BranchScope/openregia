# Difetti di AzuraCast evitati in OpenRegia

Punto di partenza: le segnalazioni pubbliche su [github.com/AzuraCast/AzuraCast](https://github.com/AzuraCast/AzuraCast/issues), lette nel dicembre 2026. Alcune possono essere già risolte nelle versioni più recenti. OpenRegia non corregge quel codice: è un programma diverso, progettato per non ricadere negli stessi problemi.

## Provati dal vivo

Per ognuno c'è una prova automatica in `backend/livetest` o tra i test del backend.

| Segnalazione | Problema | In OpenRegia | Prova |
|---|---|---|---|
| [8747](https://github.com/AzuraCast/AzuraCast/issues/8747), [8774](https://github.com/AzuraCast/AzuraCast/issues/8774) | La coda mostrata e l'audio si disallineano dopo salti, «suona ora» e riavvii | C'è una sola coda, tenuta dal gestionale; Liquidsoap chiede un brano per volta | t2, t5 |
| [7554](https://github.com/AzuraCast/AzuraCast/issues/7554), [7928](https://github.com/AzuraCast/AzuraCast/issues/7928) | Le playlist che devono interrompere partono tardi o riprendono il brano vecchio | Lo stacco va in cima alla coda e il brano sfuma: in onda circa 3 secondi dopo l'orario | t9 |
| [8054](https://github.com/AzuraCast/AzuraCast/issues/8054) | Il DJ risulta in onda anche dopo essersi scollegato | Lo stato è quello della connessione vera | t3, t9 |
| [7599](https://github.com/AzuraCast/AzuraCast/issues/7599) | Due DJ in fila finiscono nella stessa registrazione | Ogni collegamento ha la sua sessione e il suo file | t3 |
| [6499](https://github.com/AzuraCast/AzuraCast/issues/6499) | Brani diversi con titoli non latini considerati uguali | L'identità del brano tiene conto di tutti gli alfabeti | t4 |
| [8724](https://github.com/AzuraCast/AzuraCast/issues/8724) | Rinominare `Rock` tocca anche `Rock Italiano` | Le cartelle si confrontano per intero | t4 |
| [8716](https://github.com/AzuraCast/AzuraCast/issues/8716) | File non trovati se il percorso contiene `%` | Percorsi con qualunque carattere | t4 |
| [8586](https://github.com/AzuraCast/AzuraCast/issues/8586) | Salvare la scheda cancella gli altri tag del file | Si riscrivono solo i campi modificati, su una copia che sostituisce l'originale a lavoro finito | t4 |
| [8594](https://github.com/AzuraCast/AzuraCast/issues/8594) | Il feed dei podcast dichiara una dimensione sbagliata | Dimensione in byte, confrontata con lo scaricamento | t7 |
| [8209](https://github.com/AzuraCast/AzuraCast/issues/8209) | Alcuni brani di una playlist casuale non suonano mai | Il mazzo si mescola e si esaurisce prima di ricominciare | test del pianificatore |
| [8746](https://github.com/AzuraCast/AzuraCast/issues/8746), [8771](https://github.com/AzuraCast/AzuraCast/issues/8771) | Altri brani si infilano tra i blocchi di una scaletta | La scaletta entra in coda tutta insieme | test del pianificatore |
| [8778](https://github.com/AzuraCast/AzuraCast/issues/8778) | Le sigle suonano una volta sola | Il conteggio dei brani si rifà a ogni scelta | test del pianificatore |
| [8792](https://github.com/AzuraCast/AzuraCast/issues/8792) | Una stazione nuova resta muta per minuti | Suona pochi secondi dopo il primo caricamento | t10 |
| [8767](https://github.com/AzuraCast/AzuraCast/issues/8767) | I caricamenti falliti lasciano file orfani | Il file entra nell'archivio solo dopo i controlli | t4 |
| [8649](https://github.com/AzuraCast/AzuraCast/issues/8649) | Non parte con un utente di sistema diverso | L'immagine gira senza root e senza privilegi | installazione |
| [8713](https://github.com/AzuraCast/AzuraCast/issues/8713), [8727](https://github.com/AzuraCast/AzuraCast/issues/8727) | Icecast si blocca o cade | Icecast non c'è: il server di ascolto è parte di OpenRegia, e chi ascolta resta collegato durante i riavvii | t5, t9 |

## Previsti nel progetto, senza una prova dedicata

Il codice ne tiene conto, ma non ho riprodotto il caso preciso della segnalazione: [6565](https://github.com/AzuraCast/AzuraCast/issues/6565) (brani sbagliati dopo un flusso remoto), [6223](https://github.com/AzuraCast/AzuraCast/issues/6223) e [8721](https://github.com/AzuraCast/AzuraCast/issues/8721) (AutoDJ e dirette), [867](https://github.com/AzuraCast/AzuraCast/issues/867) (titolo vuoto quando si collega un DJ), [8569](https://github.com/AzuraCast/AzuraCast/issues/8569) (file HLS dimenticati), [8582](https://github.com/AzuraCast/AzuraCast/issues/8582) (periodi dei report sfasati), [8650](https://github.com/AzuraCast/AzuraCast/issues/8650) (copertine rovinate), [4898](https://github.com/AzuraCast/AzuraCast/issues/4898) (processi rimasti dopo aver eliminato una stazione), [2525](https://github.com/AzuraCast/AzuraCast/issues/2525) (nome utente dei server esterni), [6893](https://github.com/AzuraCast/AzuraCast/issues/6893) (passkey).

## Trovati e corretti in OpenRegia durante le prove

- Uno stacco programmato poteva fermare l'intero gestionale; ora un errore in una stazione non tocca le altre.
- Un archivio S3 irraggiungibile bloccava le pagine; ora la radio continua con i brani già scaricati.
- Chi gestiva gli utenti senza essere amministratore poteva darsi più permessi.
- I file caricati via SFTP comparivano solo alla scansione successiva.
