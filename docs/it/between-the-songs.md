# Sponsor, annunci e voti

Quello che passa tra un brano e l'altro, e quali brani tornano prima.

## Sponsor

In **Sponsor** aggiungi chi sostiene la stazione: le registrazioni da mandare, il primo e l'ultimo giorno, e quante volte al giorno. OpenRegia le distribuisce nelle ore che scegli, sempre alla fine di un brano.

- Con più registrazioni, fanno a turno.
- **Settore** tiene lontani i concorrenti: due ristoranti non passano mai vicini. La distanza si regola nelle **Impostazioni** della stazione.
- **Resoconto** mostra ogni passaggio di uno sponsor e quante persone ascoltavano. Si stampa o si scarica in CSV, pronto da consegnare.

Gli sponsor non compaiono tra i brani della pagina pubblica. Li vede solo chi gestisce la stazione, nella coda e nello storico.

## Annunci

In **Annunci** una voce sintetica dice l'ora, il meteo o quello che scrivi, al suo minuto di ogni ora. Scrivi il testo e aggiungi con i pulsanti i pezzi che cambiano: l'ora, il giorno, il nome della stazione, la città, la temperatura e il cielo. **Senti come suona** te lo fa ascoltare prima che vada in onda.

Un annuncio aspetta la fine del brano, quindi può partire qualche minuto dopo. La voce si prepara in quel momento: l'ora che dice è sempre giusta.

La voce lavora nel contenitore aggiuntivo, lo stesso delle [chiamate Telegram e Discord](calls.md). Sul server, nella cartella di OpenRegia:

```bash
./openregia.sh bots on
```

Il testo non esce mai dal tuo server. La prima volta ogni voce scarica circa 60 MB.

- Le voci sono quelle di [Piper](https://github.com/OHF-Voice/piper1-gpl), con la licenza scritta accanto a ognuna. OpenRegia propone solo voci che una stazione può usare.
- Il meteo viene da [MET Norway](https://api.met.no), CC BY 4.0, e copre tutto il mondo.
- Le città vengono da [OpenStreetMap](https://www.openstreetmap.org/copyright), ODbL. OpenRegia chiede solo quando cerchi una città.

## Voti che contano

Chi ascolta può votare il brano in onda, se accendi i voti nelle impostazioni della pagina pubblica. **Quanto contano i voti**, nelle impostazioni della stazione, decide che cosa succede dopo: con «Per niente» sono solo un numero, con «Molto» i brani che piacciono tornano chiaramente prima.

Nessun brano sparisce e nessuno prende il sopravvento: i limiti sulle ripetizioni di brani e artisti restano gli stessi. Contano i voti degli ultimi sei mesi, e un paio di voti spostano pochissimo: una persona da sola non può scegliere la musica. La coda ti dice quando un brano è lì perché piace.
