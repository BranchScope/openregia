# Borderò per le società dei diritti

Chi trasmette musica di solito deve consegnare l'elenco di quello che ha mandato in onda. OpenRegia lo prepara dallo storico della stazione, ordinato come lo chiede ogni tipo di società.

Apri **Statistiche** e premi **Borderò per i diritti**, poi scegli il periodo.

## Quale scegliere

| A chi lo consegni | Alcune | Che cosa contiene |
|---|---|---|
| Chi tutela gli autori | SIAE, SACEM, GEMA, SGAE, PRS, SPA, ZAiKS, BUMA | Titolo, compositori, artista, quante volte e per quanto tempo |
| Chi tutela interpreti e case discografiche | SCF, Nuovo IMAIE, PPL, GVL, SCPP, AGEDI, SENA | Titolo, artista, album, etichetta, ISRC, quante volte e per quanto tempo |
| SoundExchange | Stati Uniti | Il file di testo che chiede |

Ci sono anche un semplice elenco dei brani e un elenco di ogni singolo passaggio. Si aprono con Excel, LibreOffice e Fogli Google.

Ogni società ha le sue regole, e alcune vogliono l'elenco solo dal loro sito o dal loro programma. La prima volta controlla con la tua: se manca una colonna, [diccelo](https://github.com/BranchScope/openregia/issues).

## Completare quello che manca

Compositori, etichette e codici ISRC mancano spesso dai file musicali. La pagina mostra i brani a cui manca qualcosa, dal più trasmesso, e puoi scrivere tu quello che sai.

**Cerca quello che manca** chiede a [MusicBrainz](https://musicbrainz.org), un'enciclopedia libera della musica scritta da chi la usa. Riceve solo titolo e artista, un brano al secondo come chiedono le sue regole. OpenRegia riempie solo le caselle vuote, e lascia stare un brano quando non è sicuro di quale sia.

Riguarda il risultato prima di consegnarlo. MusicBrainz è affidabile ma non completo, e la firma sul borderò è la tua.

## Che cosa conta come trasmesso

Tutto quello che è andato in onda nel periodo, con il tempo effettivo: un brano saltato a metà conta solo per i minuti che si sono sentiti. Jingle, sponsor e annunci restano fuori. Quello che un DJ suona in diretta c'è solo se il suo programma manda il titolo.

## Una registrazione di tutto quello che va in onda

Dalla versione 1.14.0 la stazione può conservare quello che trasmette, giorno e notte: per un ascoltatore che si lamenta, uno sponsor che vuole sentire il suo passaggio, una diretta che qualcuno si è dimenticato di registrare. È in **Pubblico > Registrazione 24 ore**, ed è spenta finché non la accendi.

1. Accendi **Registra tutto quello che va in onda** e scegli il formato, la qualità, per quanti giorni tenerla e in quale archivio. Prima che tu salvi, la pagina dice quanto spazio occupa e quanto ce n'è. A 48 kbit/s è circa mezzo gigabyte al giorno.
2. Per trovare un momento scegli il giorno, poi tocca un punto della barra, oppure scrivi l'ora e premi **Ascolta da qui**. Da un'ora all'altra va avanti da sola.
3. Per portare via un pezzo scrivi anche l'ora in **Alle** e premi **Scarica il pezzo**. È un MP3, di al massimo tre ore.

- **Che cosa c'è dentro.** Quello che la stazione trasmette prima di comprimerlo: musica, dirette, chiamate, pubblicità, con l'elaborazione del suono. Ogni ora è un file, nell'archivio che hai scelto, nella cartella `on-air`. Finché l'archivio non lo ha ricevuto, aspetta sul server.
- **Quello che manca è scritto.** Nella registrazione ogni suono è all'ora in cui è andato in onda. Dove non ce n'era c'è silenzio, e la pagina elenca quei momenti, al secondo. Quando aggiorni OpenRegia la registrazione continua con il suono che intanto sentono gli ascoltatori. Se il server o la stazione ripartono per conto loro, mancano i secondi senza suono.
- **Il disco.** Quando restano meno di 2 GB liberi la registrazione si ferma, e la panoramica lo dice. Riparte da sola quando c'è spazio.
- **Chi può ascoltarla.** Solo chi ha il permesso **Ascoltare la registrazione 24 ore**, in **Utenti e ruoli > Ruoli**. Per cambiare come si registra serve anche il permesso di modificare la stazione. Non finisce mai sulla pagina pubblica, nei podcast o nei feed, e ogni pezzo scaricato resta nel registro delle attività.

**Da sapere.** Le ore più vecchie di quanto hai scelto si cancellano per sempre, e non sono nei backup: se ti servono più a lungo scegli più giorni, o un archivio che abbia le sue copie. Un server di riserva copia anche loro, quando stanno su questo server. Una stazione registrata non [dorme](sound.md#una-stazione-che-dorme) mai. Per quanto tempo si può tenere una registrazione così, e cosa va detto a chi ci parla dentro, dipende dal tuo paese: chiedi a chi ti segue.
