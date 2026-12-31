# La versione 2.0.0

La 2.0.0 cambia le fondamenta, quindi chiede più tempo e più prove, e prima usciranno ancora altre versioni: la [1.10.0](ideas.md) e la [1.11.0](ideas-1.11.md) restano come sono. Qui sotto ci sono due elenchi separati: quello che nella 2.0.0 c'è già, e quello che aspetta un sì.

## Già decise

1. 🦀 **OpenRegia riscritta in Rust**: tutto il server, con le stesse pagine e gli stessi indirizzi di oggi. Meno processore, meno memoria, e nessuna pausa mentre va in onda. Chi ha una 1.x passa alla 2.0.0 con un aggiornamento normale: stazioni, musica e impostazioni restano, e si può tornare indietro.
2. ⚙️ **Un motore audio nostro**: prende il posto di Liquidsoap. Niente più «serve un riavvio», passaggi precisi al singolo campione, e una giornata intera simulata in pochi secondi.
3. 🧱 **Ogni stazione nel suo recinto**: un processo ciascuna, con un tetto di processore, memoria e banda. Se una si guasta, le altre non se ne accorgono, e il gestionale si riavvia senza fermare nessuno.
4. 🧩 **Estensioni**: piccoli programmi scritti da chiunque, in Go, Rust o TypeScript. Ognuno vede solo quello che gli concedi, e se sbaglia non può fermare la radio né leggere le chiavi.
5. 📺 **OpenRegia TV**: un canale di video tuoi, con palinsesto, sigle e pubblicità, giorno e notte. Ogni video si prepara una volta sola, poi in onda costa pochissimo.
6. 🔑 **Accessi e API su misura**: si entra anche con Google, Keycloak o Authentik. Le chiavi API hanno permessi e scadenza, così un programma può leggere i brani e nient'altro.
7. 👥 **Ospita gli amici**: dai una stazione a chi vuoi, con limiti di spazio, ascoltatori e qualità, e con il suo indirizzo.
8. 🌍 **Più server, una radio**: un secondo server in un altro paese distribuisce l'ascolto e prende il comando se il primo si spegne. Serve un altro server, anche piccolo.
9. 🚗 **L'app della tua radio**: con il tuo nome e la tua icona, per Android e iPhone, con Android Auto e CarPlay. Per iPhone serve l'abbonamento sviluppatori di Apple, a pagamento.
10. 🧰 **Bottega della comunità**: temi, disposizioni del video, jingle liberi e automazioni fatti da altri, da installare con un clic.
11. 🎒 **Radio nello zaino**: OpenRegia su un Raspberry Pi 5, per una festa o una piazza. Trasmette in zona anche senza internet, e quando torna la rete manda tutto al server.

## Da approvare

Idee nuove: nessuna entra nella 2.0.0 senza un sì. Hanno una lettera, così basta rispondere, per esempio, «A, C e F».

- 📦 **A. Un file solo, senza Docker**: un unico programma per Windows, macOS e Linux, che si installa con un doppio clic. Chi usa Docker continua come adesso.
- ⚡ **B. Ascolto sotto il secondo**: nella 1.10.0 il ritardo scende a circa 3 secondi. Qui diventa quasi nullo, per quiz, telefonate ed eventi dal vivo. Costa più processore per ogni ascoltatore, quindi si accende solo quando serve.
- 🔍 **C. Scatola nera**: gli ultimi 15 minuti di suono, coda, decisioni e rete restano sempre da parte. Se qualcosa si inceppa, un pulsante fa vedere dove e perché. Occupa sempre lo stesso spazio, poche centinaia di MB (stima).
- 🎛️ **D. I tuoi effetti in onda**: compressori, equalizzatori e voci dei programmi musicali (plugin CLAP e VST3), dentro la catena del suono. Se un effetto si blocca, il suono passa senza.
- 🤖 **E. Comandare la radio a parole**: «metti più anni 80 il venerdì sera». Un assistente come Claude si collega al gestionale con i permessi che gli dai, e chiede conferma prima di cambiare qualcosa.
- 🐘 **F. Una rete di radio**: le stazioni si seguono da Mastodon e simili, con un elenco comune fatto dalle radio stesse. Nessuna azienda in mezzo.
- 📡 **G. La radio via etere**: un piccolo computer accanto al trasmettitore riceve la stazione, manda titolo e artista sul display delle autoradio, e se manca internet suona da solo. Servono il trasmettitore e le autorizzazioni.
- 💬 **H. Sottotitoli e traduzione in diretta**: le parole di chi parla, sulla pagina e nel video, anche in un'altra lingua. Li calcola la scheda video del tuo PC, non il server.
- 🎤 **I. Voce e base separate**: da ogni brano escono la voce e la musica, per sfumare senza due voci insieme, parlare sopra la base o fare un karaoke. Si calcola una volta sola, sul tuo PC.
- 🧪 **J. La prossima versione, accanto a quella di adesso**: un pulsante la avvia con una copia dei tuoi dati. La provi con calma, e quando ti convince passi con un clic.
