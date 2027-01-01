# Playlist che si riempiono da sole, e mix

Due cose che una playlist sa fare dalla versione 1.7.0. Sono tutte e due nella sua finestra: **Playlist**, poi **Nuova playlist** o **Modifica**.

## Si riempie da sola

Scegli **Si riempie da sola** e scrivi le regole, per esempio «genere contiene jazz», «anno almeno 1990», «ultima volta in onda almeno 7 giorni fa». I brani che le rispettano entrano, ed escono quando non le rispettano più. Mentre scrivi, la finestra dice quanti sono.

- Una regola può guardare titolo, artista, album, genere, casa discografica, cartella e nome del file, anno, durata, velocità del ritmo, quanti giorni fa il brano è stato aggiunto o trasmesso, passaggi negli ultimi 30 giorni, mi piace meno non mi piace, e se ha un video.
- Decidi se un brano deve rispettare **Tutte le regole** o **Almeno una**.
- **Quanti brani al massimo** tiene solo i primi, nell'ordine che scegli: i più nuovi, i più vecchi, i più amati, i più o i meno trasmessi.
- I brani che aggiungi a mano restano, qualunque cosa dicano le regole.

L'elenco si aggiorna pochi secondi dopo che aggiungi o cambi la musica, e ogni dieci minuti per le regole che guardano passaggi e voti. Un brano nuovo va in onda appena le rispetta.

## Mixare come un DJ

Con **Mixa i brani come un DJ** acceso, OpenRegia trova la velocità e la tonalità di ogni brano di quella playlist. Poi sceglie il successivo tra quelli che stanno bene con quello in onda, e lo fa partire a tempo. La coda dice perché: velocità in BPM, e tonalità.

- Funziona con la musica dal ritmo costante, come house, techno, disco e molto pop. Dove il ritmo cambia, o le velocità sono troppo lontane, i brani si incrociano come sempre.
- **Nessun brano viene accelerato o rallentato**: il suono resta quello dei tuoi file. Per questo i due brani suonano insieme per qualche secondo, e non per un minuto.
- I limiti sulle ripetizioni di brani e artisti restano gli stessi. Più musica c'è nella playlist, migliore è la scelta.
- Ogni brano si misura una volta sola, uno alla volta e con la priorità più bassa: qualche secondo l'uno.
- Se le dissolvenze sono spente, nella pagina **Audio**, il mix non c'è.

## Brani con più artisti

_Dalla versione 1.9.1 contano anche gli ospiti scritti nel titolo._ OpenRegia tiene gli artisti di un brano uno per uno. Ognuno conta nelle classifiche delle **Statistiche**, si trova con la ricerca e viene visto dal limite sugli artisti ripetuti.

Li legge dal file. Se il file li elenca già uno per uno, vale quell'elenco. Altrimenti OpenRegia guarda come sono scritti:

- nell'artista: `Mina, Celentano`, `Mina; Celentano`, `Mina feat. Celentano`;
- nel titolo: `Acqua (feat. Mina, Celentano & Battisti)`, `Acqua ft. Mina`, `Acqua (con Mina)`.

Una virgola separa due artisti, tranne nei nomi molto conosciuti come *Tyler, The Creator* ed *Earth, Wind & Fire*. Una "&" nell'artista no, perché spesso fa parte del nome di un gruppo. Quello che si legge in onda non cambia.

Se uno è sbagliato, apri il brano in **Musica** e correggi i suoi **Artisti**: quello che scrivi lì resta.

## La stessa registrazione due volte

_Dalla versione 1.11.0._ Un archivio cresciuto negli anni contiene la stessa canzone più volte, con nomi diversi. **Stazione > Musica**, poi il menu **⋮** e **Trova i doppioni**, li riconosce ascoltandoli.

1. Premi **Cerca i doppioni**. OpenRegia ascolta ogni brano una volta sola, uno alla volta e con la priorità più bassa: circa mezzo secondo per brano, quindi un archivio di 50.000 richiede più o meno otto ore. Puoi chiudere la pagina, e un riavvio non fa perdere il lavoro.
2. In **Stessa registrazione** trovi i gruppi. Una copia è già scelta, e la pagina dice perché le altre sono peggiori: qualità più bassa, secondi di musica mancanti, oppure un file nato da uno peggiore. Ascoltale, e se vuoi scegline un'altra.
3. Premi **Tieni quella scelta, elimina l'altra**. La copia che resta prende il posto delle altre in playlist, coda, richieste, voti, classifiche e cronologia, e riceve i dati e i punti di attacco che non aveva. **Gli altri file vengono eliminati.**

**Stesso titolo e artista** mostra invece i brani con lo stesso nome, senza ascoltarli: possono anche essere due versioni di una canzone.

Non viene eliminato niente finché non premi quel pulsante. Se due brani non sono uguali premi **Non sono uguali**: non vengono più proposti.

Con **Ascolta anche i brani nuovi** quello che arriva dopo viene confrontato entro dieci minuti. All'inizio è spento.

**Buono a sapersi**

- Volume, formato, un inizio tagliato o qualche secondo di silenzio non contano. Una versione dal vivo, un remix, una cover o una versione radiofonica non sono la stessa registrazione: al massimo compaiono in **Simili, non uguali**, solo da ascoltare.
- È stato provato su musica creata per le prove, con 1.028 coppie di copie e 655.774 coppie di canzoni diverse, senza errori. Il tuo archivio è un'altra cosa: una cover suonata nota per nota come l'originale può sembrare uguale, quindi ascolta prima di eliminare.
- I brani più lunghi di tre ore o più corti di circa cinque secondi restano fuori.
- Le stazioni che usano lo stesso spazio di archiviazione ne condividono i file: quello che tieni o elimini qui cambia per tutte.
