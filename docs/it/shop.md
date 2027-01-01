# La bottega

**Bottega**, nel menu di ogni stazione, raccoglie quello che altre persone hanno fatto per la loro: temi della pagina pubblica, grafiche del video in diretta, jingle, automazioni ed [estensioni](extensions.md). È tutto libero, e di ogni cosa c'è scritto chi l'ha fatta e con quale licenza.

## Prendere qualcosa

Premi **Prendi**. Quello che succede dipende da che cos'è:

| Che cosa | Dove va |
| --- | --- |
| Tema | Tra i tuoi temi, in **Pagina pubblica**. La pagina non cambia finché non lo scegli. |
| Grafica del video | Nel video in diretta, dopo una domanda: prende il posto di quella che hai. |
| Jingle | Nella musica, nella cartella `Jingles`. Se lo prendi due volte resta uno, e non copre mai un tuo file. |
| Automazione | Nella sua finestra, già compilata. Scegli il brano, il podcast o il gruppo di cui si occupa, poi salvi. |
| Estensione | In **Estensioni**, spenta. Un amministratore legge che cosa chiede e decide. |

Vedi solo quello che puoi usare: chi non può toccare la musica non vede i jingle, e le estensioni sono per gli amministratori.

## Che cosa aspettarsi

- OpenRegia legge l'elenco solo quando qualcuno apre la pagina. Nella richiesta non c'è il nome di nessuna stazione.
- Ogni file viene confrontato con la sua impronta SHA-256 scritta nell'elenco. Se non è esattamente quello, non viene usato.
- Un tema, una grafica e un'automazione sono solo impostazioni, non programmi. Un'estensione è un programma, e resta [dentro quello che permetti](extensions.md#che-cosa-non-può-fare).

## Condividere qualcosa di tuo

1. In **Bottega** premi **Condividi qualcosa di tuo**, scegli un tema, la grafica del video in diretta o un'automazione, e scarica il file. Immagini, link, brani e playlist della tua stazione restano fuori. Rileggi i testi: li vedranno tutti.
2. Nel repository crea una cartella in `shop/`, per esempio `shop/theme/seaside/`, e mettici il file. Un jingle è un file `.mp3`, `.ogg` o `.flac` fino a 3 MB, un'estensione è il suo `.zip` fino a 8 MB.
3. Accanto scrivi `item.json`:

   ```json
   {
     "name": { "en": "Seaside", "it": "Mare" },
     "about": { "en": "Light blue and sand, round corners." },
     "author": "Il tuo nome, o quello della tua radio",
     "home": "https://example.com",
     "license": "CC0-1.0",
     "version": "1.0"
   }
   ```

   L'inglese serve, le altre lingue no. Le licenze accettate sono CC0-1.0, CC-BY-4.0, CC-BY-SA-4.0, MIT, Apache-2.0, GPL-3.0-or-later e AGPL-3.0-or-later.
4. Se vuoi, aggiungi un'immagine, `preview.webp`, fino a 300 kB.
5. Esegui `node scripts/shop.mjs`: controlla tutto e scrive `shop/index.json`. Poi apri una pull request.

Condividi solo quello che è tuo: un jingle con un pezzo della canzone di qualcun altro non può entrare.

## Una bottega tutta tua

Un gruppo di radio può avere la sua. Metti su un server web qualsiasi una cartella fatta come `shop/`, e scrivi in `.env` l'indirizzo del suo elenco:

```
SHOP_URL=https://radio.example.com/shop/index.json
```
