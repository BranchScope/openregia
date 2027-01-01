# Più telecamere

_Dalla versione 1.15.0._ Metti qualche telefono intorno al tavolo e il video in diretta inquadra da solo chi sta parlando, come farebbe un regista. Si trova in **Dirette > Studio > Più telecamere**. Che cosa fa una telecamera sola, e dove va nel video, è in [Programmi, avvisi e ospiti](shows.md#telecamere).

## Aggiungere i telefoni

1. Premi **Aggiungi un telefono** e inquadra il codice con ogni telefono, oppure manda il link. Non c'è nessuna app da installare. Possono riprendere fino a sei telefoni.
2. Sul telefono dai un nome alla telecamera, se vuoi, e premi **Comincia a riprendere**. Il telefono chiede la fotocamera e il microfono.
3. Ogni telefono compare nello Studio con quello che sta riprendendo. Premi **Usala**: fino a quel momento non è nel video.

Il link apre soltanto le tue telecamere: chi ce l'ha può mandarti un'immagine, e niente di suo si vede senza il tuo sì. **Crea un nuovo link** chiude quello vecchio e manda via chi lo stava usando.

Metti i telefoni in orizzontale, fermi e attaccati alla corrente: riprendere consuma la batteria. Sul telefono puoi passare dalla fotocamera davanti a quella dietro. Mentre il pubblico vede quel telefono, la sua pagina diventa rossa e dice **In onda**.

**Il microfono del telefono misura soltanto quanto forte si parla lì.** Quel numero è tutto ciò che esce. Il suono che la gente sente è quello dello Studio.

Avvisa chi è nella stanza che viene ripreso.

## Chi si vede

- **Chi sta parlando** è la scelta da cui si parte quando usi un telefono. L'inquadratura cambia quando qualcuno parla da circa un secondo, così un "sì" o una risata non la spostano, e poi resta almeno per qualche secondo. **Calmo**, **Normale** e **Vivace** dicono quanto spesso può cambiare.
- Quando due parlano insieme si vedono entrambi, uno accanto all'altro. Se una telecamera riprende tutto il tavolo, premi **Riprende tutti** sulla sua immagine: si vede quella quando parlano insieme, e quando nessuno parla da qualche secondo.
- **Chi scelgo io** resta dove la metti tu. Premi un'immagine, oppure Maiusc con il suo numero. **Maiusc + 0** torna a seguire chi parla.
- **Tutti insieme** le mostra tutte nello stesso momento, come prima.

Ne fanno parte anche la tua telecamera e quelle degli [ospiti](shows.md#ospiti-in-diretta) in onda, con la stessa regola.

Se un telefono perde la linea o la sua immagine si ferma, entro un secondo il video passa a un'altra telecamera. Il telefono torna da solo, e non gli serve un secondo sì.

## Quanto consuma

I telefoni mandano la loro immagine al tuo server, che la passa al tuo browser senza aprirla. È il tuo browser che sceglie, e manda un'immagine sola, come con una telecamera. Così le piattaforme, le chiamate e la tua pagina ricevono lo stesso tipo di video di prima, e il cambio di telecamera è pulito dappertutto: niente nero, niente immagine ferma.

Misurato con il video della pagina fatto dal server a 720p e un browser senza scheda grafica, in percentuale di un core del processore:

| Telecamere | Server | Browser di chi conduce |
| --- | --- | --- |
| Quella del computer, come prima | 79% | 60% |
| 1 telefono | 84% | 70% |
| 2 telefoni | 83% | 106% |
| 4 telefoni | 89% | 138% |

Sulla stessa rete un'immagine arriva nello Studio da 25 a 65 millesimi di secondo dopo che il telefono l'ha presa, con un telefono come con quattro, e l'inquadratura cambia circa un secondo dopo che qualcuno comincia a parlare.

Ogni telefono manda fino a 2,5 Mbit/s, e il tuo computer li riceve tutti: con quattro telefoni, 10 Mbit/s. Il server ne passa altrettanti.

## Limiti

- Capisce chi parla da quanto forte lo sente ogni telefono, quindi **ogni persona ha bisogno del suo telefono**, più vicino a lei che agli altri. Bastano mezzo metro contro un metro e mezzo. Due persone davanti allo stesso telefono per lui sono una sola.
- Abbiamo provato la regola con voci di computer intorno a un tavolo simulato: con i telefoni messi così, la persona giusta era inquadrata almeno il 97% del tempo. Una stanza vera con l'eco può essere più difficile, quindi prova prima di andare in onda.
- Un telefono senza microfono può riprendere, ma devi sceglierlo a mano.
- Voce e immagine si mettono d'accordo una volta sola per tutta la diretta. Con un Wi-Fi lento le labbra di una telecamera possono arrivare un po' in ritardo: lo Studio dice di quanto ritarda ognuna.
- Sul telefono la pagina deve restare aperta, davanti alle altre. Una telefonata ferma l'immagine finché non finisce.
- Il video lo compone il computer di chi conduce, che deve farcela. Condurre da un telefono con tante telecamere è troppo.
