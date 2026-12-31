# Andare in diretta: OBS, il telefono, due conduttori e le telefonate

_Dalla versione 1.10.0._ Il microfono dello **Studio** è uno dei modi per andare in onda. Qui ci sono gli altri, e quello che ti aiuta mentre parli. È tutto sotto **Dirette** nel menu, e niente è acceso finché non lo usi.

## La scaletta e il gobbo

In **Scalette** scrivi che cosa succede nella puntata: parlato, brani, jingle, ospiti, pause, ognuno con la sua durata. La pagina somma i tempi e ti dice a che ora comincia ogni voce.

![Una scaletta con quattro voci e i loro tempi, e accanto la stessa scaletta sul telefono, che fa da gobbo con parole grandi e bianche su nero](../img/it/rundown.webp)

1. Premi **Nuova scaletta** e aggiungi la prima cosa che farai. Se è qualcosa da dire, scrivi anche il testo: OpenRegia ti dice quanto ci vuole a leggerlo.
2. Salva, poi inquadra con la fotocamera del telefono il codice di **Il gobbo sul telefono**. Il telefono mostra in grande il testo del punto in cui sei, e che cosa viene dopo.
3. Quando cominci premi **Inizia il programma**, dal telefono o dal computer. Da lì in poi ti dice se sei in orario, in anticipo o in ritardo.

- Il testo può scorrere da solo, più piano o più veloce, ed essere più grande o più piccolo. **A specchio** lo gira per i gobbi con il vetro.
- Se nella scaletta c'è un brano trovi **Mandalo dopo questo**, che lo mette in coda.
- Gli orari sono solo scritti accanto a ogni voce: niente parte da solo.
- Chi ha il link del gobbo vede quella scaletta e la fa andare avanti, e nient'altro. **Cambia il link** chiude quello vecchio.

## Dal telefono, con una linea che va e viene

Dal telefono vai in diretta come dal computer: dallo **Studio** se gestisci la stazione, da `tuo-dominio/stazione/dj` se sei un DJ. Sul telefono scegli **Tienila come app** e resta nella schermata Home, senza le barre del browser.

**La linea di questo dispositivo**, nel riquadro da cui vai in onda, dice quanta riserva ha chi ascolta quando la tua linea cade:

| Scelta | Quando |
|---|---|
| Stabile: chi ascolta ti sente subito | A casa, con il cavo o un buon Wi-Fi |
| Può cadere: 4 secondi di riserva | La scelta abituale sui telefoni |
| Cade spesso: 10 secondi di riserva | In treno, in mezzo alla folla |

Se la linea cade per meno della riserva, nessuno se ne accorge. Se cade più a lungo, la gente sente la musica della stazione e poi di nuovo te. Continua a parlare: il telefono tiene quello che dici e lo manda quando la linea torna, così **nella registrazione non manca niente**. Se chiudi la pagina troppo presto, la volta dopo ti dice che un pezzo di puntata è ancora su quel telefono, e **Manda quel che manca** lo spedisce.

La pagina deve restare davanti: i telefoni fermano il microfono di una pagina che lasci.

## Da OBS e altri programmi video

La regia la fai in OBS, con le tue scene e le tue telecamere, e la stazione la manda ovunque: l'audio in radio, le immagini nella [diretta video](live-video.md). Nello **Studio** premi **Entra da OBS**: la finestra ti dà che cosa copiare, per tre modi di inviare.

| Modo | Dove in OBS | Quando |
|---|---|---|
| RTMP | Impostazioni, Dirette, servizio "Personalizzato", con server e chiave | Va ovunque: comincia da qui |
| SRT | Impostazioni, Dirette, servizio "Personalizzato", solo il server | Una linea che perde pezzi, come un telefono usato come modem |
| WHIP | Impostazioni, Dirette, servizio "WHIP", in OBS 30 o successivo | Il ritardo più breve, sotto il mezzo secondo |

- Sei in onda appena il programma comincia a inviare, e la diretta finisce quando smette.
- Ogni DJ ha una chiave sua, nella finestra del DJ e nella sua pagina dello studio, e va in onda con il suo nome. **Crea una nuova chiave** scollega chi ha quella vecchia.
- **L’immagine così com’è** toglie il nome di chi è in onda, se lo scrivi già in OBS.
- Audio e immagini restano insieme: nelle nostre prove erano a meno di un decimo di secondo l'uno dalle altre, in tutti e tre i modi.

Entrano tutti e tre dalla porta 8000, quella dell'ascolto diretto. A SRT serve aperta anche per **UDP**. WHIP, [ospiti](shows.md#ospiti-in-diretta) e telefonate ne fanno a meno, passando da TCP, ma con UDP reggono meglio una linea cattiva:

```
sudo ufw allow 8000/udp
```

Se il server è dietro un router, inoltra anche la porta 8000 UDP. Se ha un indirizzo interno e non riesce a riconoscere da solo quello pubblico, scrivilo nel file `.env` come `PUBLIC_IP=`, poi lancia `./openregia.sh restart`.

## Due conduttori con la stessa regia

Due persone in due città possono condurre la stessa puntata, con gli stessi piatti, jingle, volumi e ospiti.

1. Il primo va nello **Studio** e accende **Tieni libera una sedia per un altro conduttore**, sotto **Studio per due**.
2. Il secondo apre lo **Studio** dal suo computer e preme **Siediti accanto a chi conduce**.

Quello che preme uno succede sulla regia di tutti e due. Ognuno parla dal suo microfono, e tutti e due sentono la puntata. Al secondo serve un account che possa usare lo Studio. Se la sua linea cade, la puntata va avanti e può sedersi di nuovo.

## Titoli, immagini e il tuo schermo nel video

**Apri la regia video**, nello **Studio**, mette nella diretta video più delle telecamere:

- **Il tuo schermo**, o una sua finestra. Da computer lo fanno Chrome, Edge, Firefox e Safari, dal telefono no.
- **Immagini**, una alla volta: una copertina, una locandina, una foto dell'ospite.
- **Titoli**, con un nome e una seconda riga, per qualche secondo o finché non li togli.

Le telecamere possono restare piccole in un angolo, di fianco all'immagine, o nascoste. La finestra mostra come viene, e nessuno lo vede finché non vai in onda. Monta tutto il tuo browser: il server non fa niente di più che per una telecamera.

## Le voci una per una

Con **Audio > Dirette e ritardo > Registra anche ogni voce per conto suo** la registrazione arriva con un file in più per ogni voce: chi conduce e ogni ospite, tutti con lo stesso inizio. Li trovi in **DJ e registrazioni**, accanto alla registrazione, per mixare di nuovo la puntata con un programma come Audacity o Reaper. All'inizio è spento, perché occupa più spazio sul disco.

## Telefonate, sperimentali

> **È una beta.** È stata provata con un operatore telefonico finto, fatto per le prove, e non ancora con i veri operatori. Prima di dire un numero in onda, chiamalo tu. Se qualcosa non va, spegnila: il resto della trasmissione non dipende da lei. Se la provi, [raccontaci com'è andata](https://github.com/BranchScope/openregia/issues), con il nome dell'operatore.

Chi chiama il numero della stazione finisce tra gli ospiti. Sente la trasmissione e aspetta che tu prema **Manda in onda**, come tutti gli altri nella chiamata.

**Cosa ti serve**

- **Un numero VoIP.** Gli operatori telefonici li affittano al mese: chiedine uno con un "account SIP" o un "trunk SIP con registrazione". Il prezzo del numero e delle chiamate lo fanno loro.
- **La porta 8000 raggiungibile** dal browser di chi conduce, meglio se anche per UDP, come per OBS qui sopra: l'audio della telefonata passa da lì. Verso l'operatore non c'è niente da aprire, perché è il server a chiamarlo, come fa un telefono da tavolo.

**Come si accende**

1. Nello **Studio**, nel riquadro degli ospiti, premi **Linea telefonica**.
2. Copia quello che ti ha dato l'operatore: server, nome utente e password. UDP va bene quasi ovunque. Scegli TCP o TLS se te lo chiede l'operatore.
3. Accendi **Rispondi alle chiamate a questo numero** e aspetta **Il numero funziona**. Poi chiamalo.

**Buono a sapersi**

- Le chiamate ricevono risposta solo mentre qualcuno è nello Studio con la chiamata degli ospiti aperta. Altrimenti il numero è occupato.
- Ci stanno al massimo tre chiamate insieme. La quarta trova occupato.
- Vedi chi sta chiamando. **Blocca questo numero** lo manda via per sempre, e **Rifiuta chi nasconde il numero** fa lo stesso con chi non lo mostra.
- Un telefono suona come un telefono: il suo audio si ferma a 3,4 kHz.
- La password del numero è conservata [cifrata](encryption.md), e i numeri di chi chiama non vengono salvati, tranne quelli che blocchi.
