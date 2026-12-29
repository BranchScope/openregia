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

## Manutenzione programmata

Sul server di riserva premi **Vai in onda da qui**: subentra e resta in onda finché non lo fermi, così puoi riavviare o aggiornare il server principale senza silenzio.

## Se il server principale non torna più

Sul server di riserva scegli **Fallo diventare il principale**. Tiene tutto quello che ha e smette di aspettare l'altro. Poi puoi abbinargli un nuovo server di riserva.
