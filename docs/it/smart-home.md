# La luce "in onda", e i tasti di uno Stream Deck

Una lampada fuori dallo studio che diventa rossa quando il microfono è aperto. Un tasto che lo apre, uno che fa partire un jingle, uno che dice quante persone ascoltano. È tutto in **Stazione > Integrazioni > Casa domotica**, dalla versione 1.17.0, ed è tutto facoltativo.

## Home Assistant

OpenRegia parla MQTT, la lingua di molte cose di una casa domotica. Ti serve un broker MQTT: in Home Assistant è il componente aggiuntivo **Mosquitto broker**, con l'integrazione MQTT.

1. In **Stazione > Integrazioni > Casa domotica** accendi **Collegati al broker**.
2. Scrivi il suo indirizzo, per esempio `homeassistant.example.com:1883`, e il nome e la password di un utente del broker.
3. Premi **Salva**. In alto dice se è collegata e, se non lo è, perché.

In Home Assistant compare da solo un nuovo dispositivo, col nome della stazione:

| Che cosa | Tipo |
| --- | --- |
| In onda, In diretta, Microfono, Silenzio | acceso o spento |
| Chi è in diretta, Titolo, Ascoltatori | testo o numero |
| Salta il brano, e uno per ogni jingle sui pulsanti dello [Studio](studio.md) | pulsanti |

Per accendere una lampada col microfono, crea un'automazione in Home Assistant: quando **Microfono** si accende, accendi la lampada.

**Il server deve raggiungere il broker.** Se OpenRegia è su un server a noleggio e il broker è a casa, un indirizzo come `192.168.1.5` non funziona. Apri la porta del broker sul router, con la **Connessione cifrata (TLS)** da entrambe le parti, o collega i due con una VPN. Senza cifratura la password viaggia in chiaro.

**Chi può scrivere al broker può premere i pulsanti.** Se vuoi solo le luci, spegni **Pulsanti in casa**. La password del broker è conservata cifrata, e se cambi l'indirizzo OpenRegia te la chiede di nuovo.

### Con qualcosa di diverso da Home Assistant

È tutto sotto un solo argomento, `openregia/` e il nome breve della stazione, e resta lì per chi arriva dopo:

| Argomento | Che cosa dice |
| --- | --- |
| `openregia/radio/on_air`, `/live`, `/microphone`, `/silence` | `ON` o `OFF` |
| `openregia/radio/host`, `/title`, `/listeners` | un testo, o un numero |
| `openregia/radio/status` | `online`, oppure `offline` quando OpenRegia non è collegata |

Per saltare il brano, scrivi una cosa qualsiasi in `openregia/radio/skip/press`.

## Tasti per uno Stream Deck

Nella stessa pagina premi **Nuovo tasto** e scegli che cosa fa: aprire e chiudere il microfono, far partire un jingle, saltare il brano, avviare un'[automazione](automations.md), o solo mostrare se sei in onda o quante persone ascoltano.

Ogni tasto ha due indirizzi: **Premi**, che lo fa, e **Immagine**, che mostra come stanno le cose adesso. Quella del microfono è rossa quando è aperto. Può usarli tutto ciò che sa aprire un indirizzo.

**Con [Companion](https://bitfocus.io/companion)**, che è gratis e comanda ogni Stream Deck:

1. Aggiungi la connessione **Generic: HTTP Requests**.
2. Su un pulsante aggiungi l'azione **GET** con l'indirizzo di **Premi**.
3. Aggiungi il feedback **Image from URL** con l'indirizzo di **Immagine**, e 1000 come **Poll Interval**.

**Col programma di Elgato**: aggiungi **Sistema > Sito web**, incolla l'indirizzo di **Premi** e accendi la richiesta GET in background. Preme il tasto, ma non ha modo di mostrare un'immagine che cambia.

- **Chi ha l'indirizzo può premere il tasto**, senza password. Non mostrarlo in un video. Se finisce in giro, **Un altro indirizzo** nel menu del tasto fa smettere di funzionare quello vecchio.
- Un indirizzo fa quella sola cosa e nient'altro: con quello nessuno entra in OpenRegia.

## Che cosa funziona quando

- **Il microfono** si può aprire da fuori solo mentre qualcuno è in diretta [col browser](going-live.md), ed è il microfono di quella pagina. OpenRegia non può vedere né aprire quello di BUTT, Mixxx o altri programmi: lì la luce resta spenta, e **In diretta** è accesa.
- **Un jingle** passa dalla pagina di chi è in diretta, come se fosse stato premuto lì. Se nessuno è in diretta va in onda dopo il brano, o subito se lo accendi.
- Le luci cambiano in meno di un secondo, il numero di ascoltatori ogni dieci secondi.
