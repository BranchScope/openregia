# Server di riserva

Un secondo OpenRegia, su un'altra macchina, che copia tutto dal primo e va in onda da solo se il primo si ferma. È facoltativo: con un solo server non devi configurare niente.

## Cosa serve

- Un secondo server con OpenRegia installato, meglio se di un altro fornitore o in un'altra città. Se si ferma un intero data center, l'altro va avanti.
- La stessa versione di OpenRegia su tutti e due.
- Il dominio su Cloudflare (basta il piano gratuito), se vuoi che l'indirizzo si sposti da solo. Vedi [sotto](#lindirizzo).

## Come si prepara

1. Sul server principale apri **Sistema > Server di riserva** e crea il codice. Dà accesso a tutto quello che c'è sul server, quindi tienilo per te.
2. Sull'altra macchina, nella primissima pagina, scegli **Questo è un server di riserva** e incolla il codice. Se lì OpenRegia è già in uso, trovi la stessa cosa in **Sistema > Server di riserva**: tutto quello che c'è su quel server viene sostituito.

La prima copia parte subito, e la pagina ti dice quando il server è pronto a subentrare. Da quel momento ci entri con gli account del server principale, e ogni modifica si fa su quello principale.

## Cosa succede quando il server principale si ferma

1. Il server di riserva chiede a quello principale come sta ogni pochi secondi. Dopo 30 secondi senza risposta (puoi cambiarli, da 10 in su) fa partire le stazioni.
2. I player e le pagine già aperti conoscono tutti e due gli indirizzi e si spostano da soli.
3. Se gli hai dato una chiave di Cloudflare, punta il dominio su di sé, così arrivano anche i nuovi ascoltatori.
4. Gli amministratori ricevono una email.

Quando il server principale risponde di nuovo da un minuto, quello di riserva gli restituisce il dominio e si spegne da solo.

Quello che succede nel frattempo (brani passati, statistiche, messaggi) non viene riportato sul server principale.

## L'indirizzo

Senza un dominio che si può spostare, solo le pagine e i player già aperti trovano il server di riserva: chi scrive l'indirizzo arriva ancora sul server fermo.

Per spostare il dominio crea un token API su Cloudflare con il modello **Modifica DNS zona**, limitato al tuo dominio, e incollalo sul server di riserva insieme al nome del dominio. OpenRegia cambia solo il record A di quel nome.

## Un dominio di riserva

_Dalla versione 1.17.0._ Un server di riserva serve quando si ferma una macchina. Un dominio di riserva serve quando la macchina sta bene e l'indirizzo no: il dominio è scaduto, il suo DNS ha un guasto, un operatore lo blocca. È un secondo indirizzo dello stesso server, e puoi averlo con o senza un server di riserva.

1. Prendi un secondo dominio, meglio da un altro venditore e con un'altra estensione: così quello che ferma uno non ferma l'altro.
2. Aggiungi un record DNS di tipo A che porta a questo server, come hai fatto per il primo.
3. Scrivilo in **Sistema > Impostazioni**, in **Dominio di riserva**. Il certificato arriva e si rinnova da solo, e la pagina ti dice quando è pronto. Fino ad allora nessuno viene mandato lì.

Da quel momento:

- **La pagina della stazione** si accorge quando il primo indirizzo non risponde, continua dal secondo, e torna al primo quando risponde di nuovo. Chi ascolta non fa niente.
- **Chi ha già aperto la pagina una volta** può riaprirla anche mentre il primo indirizzo è fermo: il browser si ricorda del secondo. Anche gli avvisi sul telefono si aprono da lì.
- **Le liste .m3u e .pls** hanno tutti e due gli indirizzi, uno dopo l'altro.
- **I podcast** dicono nel feed dove altro si trova ogni episodio, e tutto il feed si può leggere anche dal dominio di riserva.
- OpenRegia guarda ogni cinque minuti dove portano i due domini. Se uno non porta più a questo server te lo dice fra gli avvisi, dopo circa un quarto d'ora.

Quando il primo indirizzo sparisce, nelle nostre misure con Chromium e WebKit la musica non si ferma in HLS, e si ferma al massimo per circa 5 secondi con MP3 e gli altri indirizzi diretti. Al ritorno nessuno sente niente.

Cosa non può fare:

- Una radio da tavolo, o un'app dove qualcuno ha scritto un indirizzo, conosce solo quello. Dai tutti e due gli indirizzi a chi ti permette di scriverne due. Con una lista è il lettore a decidere se provare il secondo.
- Chi non ha mai aperto la tua pagina e scrive il primo indirizzo mentre è fermo non trova niente. Scrivi il secondo anche da qualche altra parte: sulle tue pagine social, per esempio.
- Un lettore sul sito di qualcun altro, aperto mentre il primo indirizzo è fermo, non compare. Uno già aperto continua.
- Le app di podcast leggono il feed all'indirizzo che conoscono. Mentre è fermo non mostrano episodi nuovi, e non tutte usano il secondo indirizzo di un episodio.
- Cuori, volume e le altre scelte tenute nel browser appartengono a un indirizzo: sul secondo ripartono da zero.
- I link nelle email hanno il primo indirizzo. Per gestire la stazione puoi entrare anche da quello di riserva, con la password: una passkey appartiene all'indirizzo dove l'hai creata.

## Manutenzione programmata

Sul server di riserva premi **Vai in onda da qui**: subentra e resta in onda finché non lo fermi, così puoi riavviare o aggiornare il server principale senza silenzio.

## Se il server principale non torna più

Sul server di riserva scegli **Fallo diventare il principale**. Tiene tutto quello che ha e smette di aspettare l'altro. Poi puoi abbinargli un nuovo server di riserva.
