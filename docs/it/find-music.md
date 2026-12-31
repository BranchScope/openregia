# Trovare musica nuova

_Dalla versione 1.9.0._ In **Musica > Cerca musica** cerchi i brani che la tua stazione non ha ancora e li metti nella libreria senza uscire dal pannello.

È spento finché l'amministratore non aggiunge una fonte, in **Sistema > Fonti di musica**. Fino ad allora OpenRegia non chiede niente a nessuno. Dopo, l'amministratore trova anche **Gestisci le fonti** in cima alla pagina.

> Prendi solo musica che hai il diritto di usare. Una licenza per trasmettere non sempre copre la copia di un file, e le condizioni di alcuni servizi non permettono di scaricare. Ne risponde chi gestisce la stazione.

![La pagina di ricerca con una playlist: i brani con le copertine, uno che è già in libreria e uno con la domanda «È questo?»](../img/it/find-music.webp)

## Cercare un brano

1. Scrivi un titolo, meglio con l'artista, e premi **Cerca**.
2. Spunta i brani che vuoi. Quelli che hai già dicono **Nella tua libreria**. **Successivi** ne porta altri, e le spunte che hai messo restano.
3. Scegli la cartella e, se vuoi, una playlist. Poi premi il pulsante in fondo.

Arrivano uno alla volta, con titolo, artisti, album e copertina. Puoi chiudere la pagina: la lista è lì quando torni.

Hai cambiato idea? La **X** accanto a un brano lo toglie dalla lista, anche mentre sta arrivando. **Ferma e svuota** lo fa per tutti. Quello che è già in libreria ci resta. Se scegli un brano che hai già, non viene preso di nuovo: finisce solo nella playlist che hai indicato.

## Ordine e filtri

_Dalla versione 1.9.1._ Sopra i brani scegli:

- **Brani per pagina**: da 5 a 100. Il browser se lo ricorda, e si ricorda anche l'ordine.
- **Ordina per**: titolo, artista, album, durata o qualità. La freccia accanto inverte l'ordine.
- **Qualità**: solo da 192, 256 o 320 kbit/s in su, oppure solo file senza perdita. C'è quando la fonte dichiara la qualità dei brani. YouTube Music non lo fa.
- **Solo quelli che non hai**.

Le fonti danno i brani venti alla volta, quindi ordine e filtri lavorano su quelli trovati finora. Girando le pagine ne arrivano altri, che vanno al loro posto. **Prendi** prende solo i brani spuntati che passano i filtri.

## Una playlist intera da Spotify

Incolla il link di una playlist, di un album o di un brano. OpenRegia legge i nomi dalla pagina che Spotify prepara per gli altri siti, poi cerca ogni brano nella tua fonte. Da Spotify non prende altro, e non ti serve un account.

Confronta titolo, artista e durata, così una versione dal vivo o una cover non viene scambiata per l'originale. Quando non è sicuro chiede **È questo?** e mostra i più vicini. Quelli restano senza spunta finché non scegli.

Spotify mostra solo i primi 100 brani di una playlist. Se è più lunga, dividila in playlist più piccole.

Cento brani richiedono due o tre minuti. OpenRegia chiede senza fretta, perché YouTube Music smette di rispondere a chi chiede troppo di seguito. Se succede, la pagina te lo dice: aspetta 15 minuti e premi **Continua**, e riparte da dov'era.

I brani possono andare subito in una playlist nuova con lo stesso nome.

## Le fonti

| Fonte | Cosa ottieni | Cosa serve |
|---|---|---|
| YouTube Music | Opus, circa 130-160 kbit/s | Niente |
| Jamendo | FLAC | Una chiave gratuita |
| Il tuo server di musica | I file così come sono | Indirizzo, nome e password |

**YouTube Music** ha quasi tutto. La ricerca la fa OpenRegia, il file lo prende [yt-dlp](https://github.com/yt-dlp/yt-dlp). È un programma libero che non fa parte di OpenRegia: viene scaricato dalla sua pagina quando attivi questa fonte, e tenuto aggiornato.

**Jamendo** ha musica che gli autori permettono di scaricare. Accanto a ogni brano c'è la sua licenza: molte non comprendono l'uso commerciale o la trasmissione. La chiave è il «client id» di un account su [devportal.jamendo.com](https://devportal.jamendo.com).

**Il tuo server di musica** può essere Navidrome, Gonic, Nextcloud Music o qualsiasi altro che parli [OpenSubsonic](https://opensubsonic.netlify.app). Puoi aggiungerne quanti ne vuoi.

### Perché non 320 kbit/s

YouTube Music non li ha. Il suo Opus a 130-160 kbit/s suona meglio di un MP3 con lo stesso numero, e OpenRegia lo tiene così com'è. Se ti serve un MP3, per esempio per un vecchio lettore, scegli **MP3 a 320 kbit/s**: il file diventa più grande, ma il suono non migliora. Per il suono migliore prendi file FLAC, da Jamendo, dal tuo server o dai negozi dove compri la musica.

## Quando YouTube non risponde al tuo server

YouTube spesso rifiuta i server a noleggio. I brani allora dicono **YouTube non risponde a questo server**. La ricerca funziona lo stesso: sono solo i file a non arrivare.

Può prenderli per te un computer di casa, con un suo OpenRegia:

1. Sul server apri **Sistema > Fonti di musica**, modifica **YouTube Music** e scegli **Li prende un computer di casa**. Compaiono un indirizzo e un codice.
2. Sul computer di casa apri **Sistema > Fonti di musica > Aggiungi una fonte > Aiuta un altro OpenRegia**, e copiali lì.

Da quel momento scegli i brani sul server, e il computer di casa li prende e li manda. Non serve aprire porte. Quando è spento i brani aspettano.

Il codice permette a quel computer solo di ricevere la lista dei brani da prendere e di mandarli. Non dà accesso al pannello. Per cambiarlo, elimina la fonte e aggiungila di nuovo.
