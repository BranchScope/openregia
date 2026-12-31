# Dopo la 1.10.0: la 1.11.0 e la 2.0.0

Idee, non promesse: niente di tutto questo è ancora realizzato. La 1.11.0 è una versione normale e può arrivare subito dopo la 1.10.0. La 2.0.0 cambia le fondamenta, quindi chiede più tempo e più prove.

## 1.11.0: più solida, e più comoda ogni giorno

1. 🔁 **Aggiornare senza che chi ascolta se ne accorga**: dalla 1.8.0 le dirette video restano collegate durante un aggiornamento. Qui tocca a chi ascolta: la musica continua, nessuno viene staccato.
2. ↩️ **Annulla, per ogni cosa**: ogni modifica nel gestionale si può riportare indietro, anche il giorno dopo. Vedi chi ha cambiato che cosa, com'era prima, e lo rimetti con un clic.
3. 🧪 **Backup che si provano da soli**: una volta alla settimana OpenRegia riapre l'ultimo backup in un angolo, controlla che ci sia tutto e te lo dice. Un backup mai provato è solo una speranza.
4. 📊 **Quanto regge il tuo server?**: un pulsante finge cento, cinquecento, mille ascoltatori e ti dice dove si ferma: processore, rete o disco.
5. 🧬 **Libreria senza doppioni**: riconosce lo stesso brano dal suono, anche con nomi diversi. Tieni la copia migliore, e le playlist si aggiornano da sole.
6. 🎚️ **Registrazioni che suonano bene da sole**: via il fruscio e l'eco, tutte le voci allo stesso volume, la musica più bassa sotto chi parla. Il server lo fa quando ha tempo libero, e l'originale resta.
7. 📍 **Una pubblicità per ogni zona**: chi ascolta da Milano sente lo sponsor di Milano, chi ascolta da Napoli il suo. I pezzi si preparano una volta sola e si attaccano al volo, senza codificare di nuovo.
8. 📡 **HEVC e AV1 verso YouTube**: la stessa qualità con circa metà della banda (stima). Li codifica la scheda video del tuo PC, quindi vengono dopo il programma per il PC della 1.10.0.
9. 📬 **Il mese in una pagina**: ascolti, brani, momenti migliori e che cosa provare il mese dopo. Arriva da sola a te e a chi ti sponsorizza.
10. 🔊 **Casse e televisori**: Chromecast e AirPlay dalla tua pagina, e una skill da pubblicare per Alexa con il nome della radio.

## 2.0.0: fondamenta nuove

1. ⚙️ **Un motore audio nostro**: prende il posto di Liquidsoap. Niente più «serve un riavvio», passaggi precisi al singolo campione, e una giornata intera simulata in pochi secondi. Per una versione girano tutti e due, a confronto.
2. 🧱 **Ogni stazione nel suo recinto**: un processo ciascuna, con un tetto di processore, memoria e banda. Se una si guasta, le altre non se ne accorgono, e il gestionale si riavvia senza fermare nessuno.
3. 🧩 **Estensioni**: piccoli programmi scritti da chiunque, in Go, Rust o TypeScript. Ognuno vede solo quello che gli concedi, e se sbaglia non può fermare la radio né leggere le chiavi.
4. 📺 **OpenRegia TV**: un canale di video tuoi, con palinsesto, sigle e pubblicità, giorno e notte. Ogni video si prepara una volta sola, poi in onda costa pochissimo.
5. 🔑 **Accessi e API su misura**: si entra anche con Google, Keycloak o Authentik. Le chiavi API hanno permessi e scadenza, così un programma può leggere i brani e nient'altro.
6. 👥 **Ospita gli amici**: dai una stazione a chi vuoi, con limiti di spazio, ascoltatori e qualità, e con il suo indirizzo.
7. 🌍 **Più server, una radio**: un secondo server in un altro paese distribuisce l'ascolto e prende il comando se il primo si spegne. Serve un altro server, anche piccolo.
8. 🚗 **L'app della tua radio**: con il tuo nome e la tua icona, per Android e iPhone, con Android Auto e CarPlay. Per iPhone serve l'abbonamento sviluppatori di Apple, a pagamento.
9. 🧰 **Bottega della comunità**: temi, disposizioni del video, jingle liberi e automazioni fatti da altri, da installare con un clic.
10. 🎒 **Radio nello zaino**: OpenRegia su un Raspberry Pi 5, per una festa o una piazza. Trasmette in zona anche senza internet, e quando torna la rete manda tutto al server.

## Il mio consiglio

Prima la 1.11.0. I punti 1, 3 e 4 servono comunque alla 2.0.0: aggiornare senza stacchi, backup sicuri e limiti misurati sono la rete di sicurezza per cambiare il motore. Nella 2.0.0 comincerei dai punti 1 e 2, perché TV, estensioni e stazioni degli amici ci si appoggiano sopra.
