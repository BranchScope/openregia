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

## File che hanno qualcosa che non va

_Dalla versione 1.12.0._ Un file può sembrare a posto e suonare male: salvato a 320 kbit/s da uno più piccolo, tagliato a metà, distorto, con un canale muto. **Stazione > Musica**, poi il menu **⋮** e **Radiografia dei file**, li trova e dice che cosa fare di ognuno.

1. Premi **Controlla i file**. OpenRegia ascolta ogni file una volta sola, uno alla volta e con la priorità più bassa: meno di un secondo per un brano di quattro minuti, sul computer dove è stato provato. Si ferma quando il server ha cose più urgenti da fare. Puoi chiudere la pagina, e un riavvio non fa perdere il lavoro.
2. Leggi l'elenco, dal peggiore. Ogni brano dice che cosa non va, perché conta, e se conviene sostituirlo, ascoltarlo o lasciarlo. **Ascolta a** parte qualche secondo prima del punto.
3. Scegli:
   - **Sostituiscilo con una copia migliore**: scegli il file dal tuo dispositivo. Viene controllato anche quello, e ti si chiede conferma se la durata è diversa o se ha qualcosa che non va. Poi prende il posto del vecchio in playlist, richieste e statistiche, e tiene i dettagli che avevi scritto. Il vecchio file va nel [cestino](undo.md#quello-che-cancelli-aspetta-in-un-cestino).
   - **Mandalo in onda solo da … a …**, per un silenzio lungo nel mezzo, e **Fallo sfumare**, per un brano che finisce di colpo. Spostano i punti di attacco: il file non cambia.
   - **Lascialo così**: sparisce dall'elenco, e lo ritrovi in **Lasciati così**.

| Che cosa trova | Che cosa vuol dire |
|---|---|
| Illeggibile | Nel file non c'è nessun suono |
| Tagliato | Il file dice di durare più di quanto dura: una copia o un download si è interrotto |
| Rovinato | Alcuni pezzi non si leggono, e possono sentirsi come clic o buchi |
| Canale muto | Si sente solo la parte sinistra o solo la destra, per tutto il brano o da un certo punto |
| Distorto | Registrato troppo forte, con i picchi tagliati |
| Qualità minore di quella scritta | È salvato a 320 kbit/s o in FLAC, ma il suono viene da un file di circa 128, 160 o 192 |
| Canali in opposizione | Le due parti si annullano dove c'è una cassa sola |
| Silenzio lungo | Dieci secondi o più senza suono, nel mezzo |
| Finisce di colpo | La musica si ferma a tutto volume: forse manca il finale |

In **Stazione > Musica** il filtro **Con qualcosa che non va nel file** mostra gli stessi brani, e ognuno ha la sua **Radiografia del file** nei dettagli, dove puoi anche controllarne uno solo. Con **Controlla anche i file nuovi** quello che arriva dopo viene controllato entro dieci minuti. All'inizio è spento.

**Buono a sapersi**

- È stato provato su musica creata per le prove, non su dischi veri: 17 pezzi, da un pianoforte leggero al rock forte, salvati in 42 modi con i programmi più comuni. Nessuno di quei 714 file buoni è stato chiamato falso. Il tuo archivio è un'altra cosa: ascolta prima di sostituire.
- Preferisce lasciarsi scappare un falso che accusare un file buono. Dei file salvati di nuovo partendo da un MP3 o un AAC da 128 a 192 kbit/s ne trova poco più della metà. Gli sfuggono quasi tutti quelli che vengono da Opus o WMA, quelli salvati di nuovo a qualità variabile e la musica leggera con pochi suoni acuti.
- Una registrazione presa da una radio FM, da una cassetta digitale a 32 kHz o da un vecchio campionatore si ferma allo stesso punto di un file piccolo, quindi sembra falsa anche quando è l'originale. Lasciala così.
- La musica distorta apposta, e i suoni fatti al computer con onde quadre, possono risultare distorti.
- Non può vedere tutto: una buona copia di una brutta registrazione resta una brutta registrazione.
