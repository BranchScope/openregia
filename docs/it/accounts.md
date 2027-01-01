# Persone, accesso e chiavi API

**Sistema > Utenti e ruoli** decide chi entra e che cosa può fare. Un ruolo è un insieme di permessi, e una persona può averne più di uno. I DJ che trasmettono con un programma non hanno bisogno di un utente: si creano nella stazione.

## Entrare con Google, Keycloak o Authentik

Dalla versione 2.0.0 le persone possono usare un account che hanno già. Funziona con Google, Keycloak, Authentik e ogni servizio che parla OpenID Connect. Password e passkey continuano a funzionare come prima, e senza un servizio non cambia niente.

Solo chi amministra può aggiungere un servizio, in **Sistema > Utenti e ruoli > Accesso con altri account**:

1. Scrivi l'indirizzo pubblico di OpenRegia in **Sistema > Impostazioni**, se non c'è ancora.
2. Premi **Aggiungi un servizio** e scegli quale. La finestra mostra un **indirizzo di ritorno**: serve al passo dopo.
3. Nell'altro servizio registra OpenRegia come applicazione web e scrivi quell'indirizzo di ritorno:
   - **Google**: nella [console di Google](https://console.cloud.google.com/auth/clients), un client del tipo "Applicazione web". L'indirizzo di ritorno va in "URI di reindirizzamento autorizzati".
   - **Keycloak**: nel tuo realm, un client del tipo "OpenID Connect" con "Client authentication" acceso. L'indirizzo di ritorno va in "Valid redirect URIs". L'indirizzo del servizio finisce con `/realms/` e il nome del realm.
   - **Authentik**: un'applicazione con un provider "OAuth2/OpenID". L'indirizzo del servizio è quello che Authentik chiama "OpenID Configuration Issuer".
4. Copia in OpenRegia l'ID client e il segreto, e salva. OpenRegia chiede al servizio se c'è: se l'indirizzo è sbagliato lo dice subito.

Il pulsante compare nella pagina di accesso.

### Chi entra

- **Chi c'è già**, con lo stesso indirizzo email, entra nel proprio account. Da quel momento OpenRegia lo riconosce anche se l'indirizzo cambia.
- **Chi non c'è ancora** resta fuori. Puoi farlo entrare con un ruolo a tua scelta, che non può essere amministratore, e solo da un dominio. Con Google il dominio è obbligatorio, perché chiunque può avere un account Google.
- **Chi lì ha un altro indirizzo** entra una volta con la password e collega l'account in **Il mio account > Accesso e sicurezza**.

A chi ha la [verifica in due passaggi](#verifica-in-due-passaggi) il codice viene chiesto lo stesso.

OpenRegia crede a un indirizzo solo quando il servizio dice di averlo controllato. Alcuni servizi fatti in casa non lo dicono. Se gli indirizzi lì li scrivi tu, accendi **I suoi indirizzi email sono giusti**. Lascialo spento se le persone possono cambiare il proprio indirizzo: potrebbero scrivere quello di un altro ed entrare nel suo account.

Se una persona lascia il gruppo, spegnere il suo account nell'altro servizio non basta: cancella anche l'utente qui, o almeno fai uscire i suoi dispositivi.

Se qualcosa non funziona, in **Sistema > Stato del server** c'è il registro con il motivo.

### Verifica in due passaggi

In **Il mio account > Accesso e sicurezza** ognuno può accendere un codice dal telefono e aggiungere le passkey: impronta, volto o PIN del dispositivo.

## Chiavi API

Con una chiave un programma può fare quello che fai tu con le pagine. Si creano in **Il mio account > Chiavi API**, e l'elenco completo degli indirizzi è in **Il mio account > Documentazione API**. La chiave va nell'intestazione `X-API-Key`, oppure in `Authorization: Bearer`.

Dalla versione 2.0.0 una chiave può essere più piccola di chi la possiede:

- **Fino a quando funziona**: 30 giorni, 90 giorni, un anno, o finché non la cancelli.
- **Che cosa può fare**: i permessi che scegli, nelle stazioni che scegli. Una chiave non fa mai più del suo proprietario.
- **Può solo guardare**: legge e non cambia niente.

Una chiave con dei limiti non può toccare l'account: niente altre chiavi, né password, né dispositivi. Per esempio, a un programma che mostra la musica sul tuo sito basta "Vedere la stazione", e a chi [raccoglie i numeri](upkeep.md#prometheus-e-grafana) basta "Vedere log e registro attività".

Se torni [alla 1.x](upkeep.md#tornare-dalla-20-alla-1x), che non conosce i limiti, le chiavi con limiti o scadenza lì smettono di funzionare, invece di aprire tutto. Con la 2.0 funzionano di nuovo.
