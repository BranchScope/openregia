# Cifratura, recupero e versioni firmate

*Dalla 1.8.0.* Chiavi delle dirette, token e password sono cifrati, e c'è sempre un modo per riaverli. È tutto in **Sistema > Backup**, per gli amministratori.

## La prima cosa da fare

Premi **Crea il codice** in **Sistema > Backup** e conserva il codice di recupero lontano dal server: su carta, o in un gestore di password. Ci vuole un minuto, ed è quello che riapre tutto se il server si rompe. Dal terminale è `./openregia.sh recovery-code`.

Il codice si vede una volta sola. Finché il server funziona puoi crearne un altro quando vuoi: il nuovo prende il posto del vecchio, che continua ad aprire solo i backup fatti prima.

## Che cosa è cifrato

Nel database, e quindi in ogni backup:

- le chiavi e gli indirizzi delle [dirette video](live-video.md), e i segreti delle app per commenti e spettatori;
- i bot di [Telegram e Discord](calls.md), le loro sessioni, e il [telecomando](remote-control.md);
- le impostazioni delle [integrazioni](notifications.md), con i loro token;
- le password di [archivi esterni](storage.md), ripetitori, server email e ponte per gli ospiti;
- la password del broker di una [casa domotica](smart-home.md), e gli indirizzi dei tasti di uno Stream Deck;
- i segreti della verifica in due passaggi.

Le password degli account e dei DJ non sono mai state salvate in modo leggibile: ne resta solo un'impronta.

Il resto del database non è cifrato: playlist, statistiche, messaggi, indirizzi email degli account. Per nascondere anche quello, [cifra tutto il backup](#cifrare-tutto-il-backup).

## La chiave

I segreti si aprono con una chiave che OpenRegia crea al primo avvio. Sta in un volume Docker tutto suo, `keys`, separato dai dati e dal database. Nessun backup la contiene: chi mette le mani su un backup o su una copia del database non può leggere i segreti.

Non protegge da chi può già dare comandi da amministratore sul server mentre OpenRegia funziona: una radio che va in diretta da sola deve poter aprire le sue chiavi.

## Se il server va perso

1. Installa OpenRegia sul server nuovo.
2. Ripristina il backup: `./openregia.sh restore FILE`. Chiede il codice di recupero, o la password dei backup se ne hai scelta una.
3. Finito. Dirette, bot e integrazioni ripartono.

Puoi anche rispondere dopo: la radio suona lo stesso, una riga gialla in alto dice che alcune chiavi sono bloccate, e in **Sistema > Backup** c'è una casella per il codice.

### Senza il codice

Musica, playlist, palinsesto, statistiche e account tornano comunque. Resta bloccato solo l'elenco qui sopra: **Non posso aprirli** cancella quei segreti, spegne quello che li usava e ti lascia riscriverli. Chi usava la verifica in due passaggi entra con uno dei codici salvati quando l'ha attivata, oppure un amministratore lancia `./openregia.sh reset-password EMAIL`.

Un backup cifrato per intero non si apre senza il codice, la password o la chiave. Per questo OpenRegia te lo lascia attivare solo dopo che hai creato un modo per aprirlo.

## La password dei backup

È facoltativa: un secondo modo per aprire le stesse cose, per chi preferisce ricordare tre o quattro parole invece di conservare un codice. Deve avere almeno 12 caratteri ed essere diversa da quella del tuo account.

## Cifrare tutto il backup

**Sistema > Backup > Cifra tutto il backup.** Il file finisce con `.tar.gz.age` e dentro non si legge niente, nemmeno i titoli delle canzoni. Utile quando i backup vanno su un [archivio](storage.md) di qualcun altro.

Su questo server si apre da solo, altrove con il codice di recupero o la password dei backup. Non ha bisogno di OpenRegia: con la chiave scaricata da **Sistema > Backup** lo apre anche il programma gratuito [age](https://age-encryption.org) (dalla 1.3 in poi).

```bash
age -d -i openregia.key BACKUP.tar.gz.age > backup.tar.gz
```

Il backup che `./openregia.sh update` fa prima di un aggiornamento segue la stessa scelta.

## Cambiare la chiave

Se qualcuno può aver visto la chiave, premi **Cambia la chiave**. Tutto viene cifrato di nuovo con una nuova, ricevi un nuovo codice di recupero, e la password dei backup continua a valere. La chiave vecchia resta sul server solo per aprire i backup fatti prima. Se qualcuno ha visto anche le chiavi delle dirette, cambiale sulle piattaforme: quelle non può cambiarle OpenRegia.

## Server di riserva

Un [server di riserva](standby-server.md) riceve la chiave da quello principale, chiusa con il codice di abbinamento, così può andare in diretta al suo posto. Codice di recupero e password sono gli stessi su entrambi, e si cambiano su quello principale.

## Versioni firmate

GitHub costruisce e firma ogni versione, dalla 1.8.0 in poi. La firma dice da quale progetto, da quale procedura e da quale versione viene. `./openregia.sh install` e `update`, e il pulsante nel pannello, la controllano prima di avviare qualsiasi cosa. Se non è giusta non viene installato niente, e la versione che hai continua a suonare.

Il controllo usa [Cosign](https://docs.sigstore.dev), scaricato per l'occasione (circa 70 MB) e poi tolto, e deve poter raggiungere i server di Sigstore. Se non rispondono e non vuoi aspettare, `./openregia.sh update --unsigned` lo salta.

Per controllare un'immagine a mano:

```bash
cosign verify ghcr.io/branchscope/openregia:1.8.0 \
  --certificate-identity https://github.com/BranchScope/openregia/.github/workflows/image.yml@refs/tags/v1.8.0 \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

## Tornare a una versione prima della 1.8

Le versioni prima della 1.8 non sanno leggere i segreti cifrati. Per tornare indietro, installa la versione vecchia e ripristina il backup che l'aggiornamento alla 1.8 ha lasciato nella cartella `backups`.

## Per i curiosi

| Che cosa | Come |
|---|---|
| Segreti nel database | XChaCha20-Poly1305, con un nonce casuale per ognuno. Il nome della tabella e della colonna fa parte del controllo: un valore spostato altrove non si apre. |
| Chiave | Un'identità age che resiste anche ai computer quantistici (ML-KEM-768 con X25519). La chiave del database ne deriva con HKDF-SHA256. |
| Codice di recupero | 130 bit casuali, più due caratteri che scoprono gli errori di battitura. |
| Password dei backup | Argon2id: 64 MiB di memoria, 3 passaggi. |
| Backup cifrato | Il formato age v1. Un file tagliato o modificato viene rifiutato prima di toccare qualsiasi cosa. |
| Firme | Sigstore, senza una chiave privata che si possa rubare. |

Gli algoritmi vengono dal progetto Go e da [age](https://github.com/FiloSottile/age), non da noi. Il codice che li mette insieme è in [`backend/internal/vault`](../../backend/internal/vault).

Le impostazioni `KEY_DIR` (la cartella della chiave) e `RECOVERY_CODE` (per un ripristino senza nessuno alla tastiera) sono variabili d'ambiente, per chi installa senza `openregia.sh`. Senza `KEY_DIR` la chiave è nella cartella `secret` dei dati.
