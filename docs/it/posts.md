# Locandine e post

Dalla versione 1.18.0 ogni programma, episodio, evento e ospite ha un'immagine pronta per i social, con i colori della tua radio.

Vai in **Pubblico > Locandine e post**.

## Locandine

Non c'è niente da disegnare. Appena aggiungi un programma, un evento o l'episodio di un podcast, la sua locandina è pronta. Prende il titolo, il giorno e la foto da ciò che annuncia, il colore e il logo dalla tua pagina pubblica.

Se l'evento si sposta a un altro giorno, la locandina dice il giorno nuovo.

### I formati

| Formato | Pixel | Dove va |
|---|---|---|
| **Quadrata** | 1080 × 1080 | I post, dappertutto |
| **Ritratto** | 1080 × 1350 | I post su Instagram e Facebook |
| **Storia** | 1080 × 1920 | Le storie e gli stati |
| **Schermo** | 1920 × 1080 | YouTube, o la TV di un bar |
| **Link** | 1200 × 630 | L'anteprima che appare sotto un link |

Apri una locandina, scegli il formato e premi **Scarica**. **Tutti i formati** ti dà le cinque immagini in un solo file. **Copia il testo** copia titolo, giorno e link, pronti da incollare accanto all'immagine.

### L'aspetto

In cima alla pagina scegli l'aspetto di tutte le locandine:

- **Foto e parole**: la foto da una parte, le parole dall'altra. Le locandine dei programmi sono sempre state così.
- **Foto dappertutto**: la foto riempie l'immagine e le parole stanno sulla parte bassa, che diventa più scura perché si leggano.
- **Solo parole**: nessuna foto, solo il tuo colore e lettere grandi. Va bene per chi non ha foto.

Una singola locandina può avere un aspetto suo: aprila e scegline un altro.

### Correggere una locandina

Aprila e scrivi sopra il titolo, la riga sotto o il giorno. Vedi il risultato mentre scrivi, e non cambia niente finché non premi **Salva**. Puoi anche aggiungere una foto che vale solo per la locandina.

Ciò che non tocchi continua a seguire il programma, l'evento o l'episodio. **Torna automatica** dimentica le tue correzioni.

### Un ospite

Un ospite non è scritto da nessuna parte in OpenRegia, perciò la sua locandina è l'unica che fai tu. Premi **Locandina per un ospite**, scrivi il nome e scegli il programma: il giorno viene dalla prossima puntata. Poi aggiungi una foto.

Chiedi all'ospite prima di pubblicare il suo nome e la sua faccia.

### Buono a sapersi

- La locandina che parte da sola prima di un programma è la stessa: l'aspetto che scegli qui e le tue correzioni valgono anche lì. Vedi [Locandine dei programmi](shows.md#locandine).
- Per un programma vicino la locandina dice **Oggi** o **Domani**. Scaricala il giorno in cui la pubblichi. Le locandine degli eventi hanno sempre la data.
- Le lettere sono quelle di OpenRegia: non puoi caricare un carattere.

## Post

Un episodio, un video breve o una locandina va insieme su YouTube, Telegram e Mastodon, ognuno con il suo testo. Niente parte prima del tuo sì.

### Collegare gli account

Vai in **Pubblico > Locandine e post > Account**. Si fa una volta sola. Per collegare un account serve il permesso per le integrazioni; per scrivere i post serve quello per i podcast.

Pubblichi con le tue chiavi. Restano cifrate sul tuo server, e dal pannello nessuno può più leggerle.

#### Telegram

1. Su Telegram scrivi a **@BotFather**, manda `/newbot` e seguilo. Alla fine ti dà un token.
2. Nel tuo canale aggiungi il bot tra gli amministratori, e lascia che pubblichi messaggi.
3. In OpenRegia premi **Collega Telegram** e scrivi il nome del canale, per esempio `@miaradio`, e il token.

Se hai già un bot per gli avvisi o per la diretta, puoi usare lo stesso.

#### Mastodon

1. Sul tuo server apri **Preferenze > Sviluppo > Nuova applicazione**.
2. Scrivi un nome e spunta solo `profile` (o `read:accounts`), `write:media` e `write:statuses`.
3. Salva, apri l'applicazione e copia il **token di accesso**.
4. In OpenRegia premi **Collega Mastodon** e scrivi l'indirizzo del tuo server e il token.

OpenRegia chiede al server quanto può essere lungo un testo e quanto può pesare un file, perché ognuno ha i suoi limiti.

#### YouTube

YouTube vuole che ogni radio abbia un suo progetto su Google. È gratuito e servono circa dieci minuti.

1. Apri la [console di Google Cloud](https://console.cloud.google.com/) con un account Google qualsiasi e crea un progetto.
2. In **API e servizi > Libreria** cerca **YouTube Data API v3** e attivala.
3. In **Google Auth Platform** scrivi il nome della radio e la tua email, e scegli **Esterno**.
4. In **Pubblico** premi **Pubblica app**. Non saltare questo passo: un'app lasciata in prova smette di funzionare dopo sette giorni.
5. In **Client** crea un client del tipo **TV e dispositivi con input limitato**. Copia il suo ID e il suo secret.
6. In OpenRegia premi **Collega YouTube**, incollali e premi **Continua**.
7. Ricevi un codice breve. Scrivilo sulla pagina di Google, scegli l'account del tuo canale e di' di sì. Google può avvisarti che non conosce l'app: l'app è tua, quindi puoi andare avanti.

La pagina di OpenRegia se ne accorge da sola e mostra il nome del canale.

Con questo tipo di client Google non ha un permesso per il solo caricamento: quello che dai permette alla chiave di gestire i video del canale. OpenRegia legge solo il nome del canale e carica i video a cui dici di sì. Puoi togliere il permesso quando vuoi su [myaccount.google.com/connections](https://myaccount.google.com/connections), o eliminando l'account da qui.

### Pubblicare

1. Apri un episodio, un video breve o una locandina e premi **Pubblica**.
2. Per ogni account leggi il testo, correggilo, oppure spegni l'account. Sotto il testo vedi quanto spazio resta.
3. Scegli chi lo vede. Su YouTube possono essere tutti, solo chi ha il link, o solo tu: comodo per una prova.
4. Scegli **Subito** oppure un giorno e un'ora.
5. Di' che hai il diritto di pubblicare la musica, se ce n'è. Se un ospite ha detto di no a questo uso della sua voce, o non ha ancora risposto, vedi il suo nome e devi dire che ora è d'accordo.
6. Premi **Sì, pubblicalo**.

Fino ad allora è una bozza: chi lavora con te può aprirla, leggerla e dire di sì al posto tuo. Poi la pagina mostra come va in ogni posto, con il link alla fine.

Un episodio che esce domani non parte prima di domani, anche se dici di sì oggi.

### Che cosa va in ogni posto

| | YouTube | Telegram | Mastodon |
|---|---|---|---|
| **Episodio** | Un video con la locandina e l'audio | L'audio, da ascoltare nel canale, o la locandina con il link | La locandina con il link, o l'audio |
| **Video breve** | Il video | Il video | Il video |
| **Locandina** | No: YouTube lascia pubblicare immagini solo dalla sua pagina | La locandina | La locandina |

- Su YouTube i capitoli dell'episodio vanno nella descrizione, se sono almeno tre, il primo parte dall'inizio e ognuno dura dieci secondi o più.
- Un bot di Telegram può mandare file fino a 50 MB. Ciò che pesa di più viene alleggerito. Un episodio più lungo di circa due ore e un quarto non ci sta nemmeno così: va con la locandina e il link.

### Se qualcosa non parte

- **Il posto non risponde**: riprova da solo, dopo un minuto, poi sempre più di rado, per circa un giorno. Un caricamento su YouTube riprende da dove era arrivato.
- **Per oggi YouTube non prende altri video**: Google dà a ogni progetto un numero di caricamenti al giorno. Riprova qualche ora dopo.
- **Da controllare**: la linea è caduta all'ultimo momento, quindi il post potrebbe esserci o no. Prima guarda, poi premi **Mandalo di nuovo** se manca. OpenRegia non lo fa da solo, perché potrebbe pubblicarlo due volte.
- **Collegalo di nuovo**: la chiave è stata tolta, o il bot non è più nel canale. I post per gli altri posti partono lo stesso.

Chi si occupa dei podcast riceve un avviso quando un post non è stato pubblicato.

### Buono a sapersi

- **Fermalo** ferma ciò che non è ancora partito. Ciò che è già pubblicato resta lì: toglilo su quella piattaforma.
- I caricamenti vanno piano apposta e uno alla volta, per non togliere la linea ai tuoi ascoltatori. Un'ora di audio ha bisogno di qualche minuto per diventare un video.
- OpenRegia pubblica, ma non legge i commenti né i numeri di quelle piattaforme.
- Se su YouTube vuoi ogni episodio, sempre, senza scegliere, YouTube può anche leggere da solo l'indirizzo del tuo podcast: in YouTube Studio, **Crea > Nuovo podcast > Invia feed RSS**. Non usare tutti e due, o gli episodi ci saranno due volte.
- Instagram, Facebook e TikTok non ci sono: lasciano pubblicare per altri solo ad aziende approvate. Scarica la locandina o il video e condividilo dal telefono.
