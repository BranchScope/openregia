# Dove installarlo

Che cosa premere dal fornitore da cui affitti un server, o sul router di casa tua. E che cosa guarda OpenRegia prima di installare qualcosa.

## Il controllo prima di installare

_Dalla versione 1.17.0._ `./openregia.sh install` prima guarda il computer, e non cambia niente finché non ha finito. Su Windows è `.\openregia.ps1 install`. Per guardare senza installare:

```bash
bash openregia.sh check --domain radio.example.com
```

Guarda il processore, la memoria, lo spazio libero, l'orologio, la rete, Docker, le porte e dove porta il tuo dominio. Ogni riga comincia con uno di questi:

- `[ok]`: niente da fare;
- `[??]`: funziona, o funzionerà, ma leggi che cosa dice;
- `[no]`: OpenRegia non funzionerebbe. L'installazione si ferma qui, e dice come rimediare.

Se ne sai di più tu, `install --no-check` va dritto (`-NoCheck` su Windows). Le frasi sono in inglese.

Per sapere l'indirizzo del computer su internet e l'ora giusta, chiede a `1.1.1.1`, che è di Cloudflare. Non manda lì il tuo dominio né altro.

**Non può dire se le porte sono aperte da fuori**: può farlo solo qualcuno che sta fuori. Una volta installato OpenRegia, il [Check-up](upkeep.md#check-up) entra dal tuo dominio e prova.

## Che cosa serve dappertutto

- **Un server con 2 GB di memoria**, con Ubuntu o Debian. 1 GB basta per una o due stazioni, con [impostazioni fatte apposta](upkeep.md#un-server-con-1-gb-di-memoria). Vanno bene sia Intel/AMD sia ARM.
- **Un indirizzo IPv4.** GitHub, da cui arriva OpenRegia, non si raggiunge col solo IPv6.
- **Queste porte aperte**, tutte TCP:

| Porta | Per |
| --- | --- |
| 80 e 443 | le pagine, il lettore e il certificato |
| 8000 | i lettori che usano l'indirizzo diretto, e i programmi dei DJ |
| 8001 | i DJ con un programma per Shoutcast, se ne hai |
| 2022 | mandare la musica con SFTP, se lo usi |

- **Un record di tipo A** nel DNS del tuo dominio, con l'indirizzo IPv4 del server. Elimina quello di tipo AAAA, se ce n'è uno che non hai messo tu: con quello il certificato non arriva.

Poi collegati al server con SSH e [installa](../../README.it.md#installazione).

I nomi dei pulsanti qui sotto sono quelli di gennaio 2027: ogni tanto i fornitori li cambiano.

## Hetzner

1. In [Hetzner Console](https://console.hetzner.com) apri il tuo progetto, poi **Servers > Add server**.
2. In **Image** scegli Ubuntu. In **Networking** lascia acceso l'IPv4 pubblico.
3. In **SSH keys** aggiungi la tua, e crea il server.
4. Senza un firewall tutte le porte sono aperte, e non c'è altro da fare. Se ne vuoi uno: **Firewalls > Create Firewall**, una regola in entrata per ogni porta della tabella e una per la porta 22, che è SSH, poi **Apply to > Servers**. Quello che non è nell'elenco è chiuso.

## OVHcloud

1. Ordina un VPS con Ubuntu o Debian. L'indirizzo e l'utente per SSH arrivano per email.
2. Le porte sono aperte. OVHcloud ha un suo filtro, l'Edge Network Firewall, che fa passare tutto quello che nessuna tua regola vieta: in **Bare Metal Cloud > Network > IP addresses** la colonna **Edge Firewall** dice se è acceso.
3. Durante un attacco si accende da solo, con le regole che hai scritto. Se ne hai, controlla che facciano passare le porte della tabella.

## DigitalOcean

1. Apri **Create Droplet** e scegli la regione più vicina a chi ti ascolta.
2. In **Choose an image**, scheda **OS**, prendi Ubuntu. In **Authentication** prendi **SSH Keys**.
3. Premi **Create Droplet**.
4. Senza un firewall tutte le porte sono aperte. Se ne crei uno (**Networking > Firewalls > Create Firewall**), aggiungi una regola in entrata per ogni porta della tabella, tieni quella per SSH, e scrivi il nome del Droplet in **Apply to Droplets**. Quello che non è nell'elenco è chiuso.

## Oracle Cloud

Qui tutte le porte sono chiuse tranne quella di SSH, ed è quello che ferma quasi tutti.

1. Crea un'istanza con Ubuntu. Vanno bene sia il tipo ARM sia quello AMD. Falle avere un indirizzo IPv4 pubblico.
2. Apri **Virtual Cloud Networks**, poi la rete dell'istanza.
3. Nella scheda **Security** apri l'elenco di sicurezza, poi **Security rules**, e premi **Add Ingress Rules**.
4. Scrivi `0.0.0.0/0` come origine, TCP come protocollo, e le porte di destinazione `80`, `443` e `8000`, separate da virgole. Aggiungi 8001 e 2022 solo se ti servono.

Le immagini di Ubuntu di Oracle hanno anche regole loro dentro il server. Docker scrive le sue prima di quelle, quindi non devi toccarle.

## Contabo

1. Ordina un VPS con Ubuntu o Debian. L'indirizzo e la password arrivano per email.
2. Senza un firewall tutte le porte sono aperte. Se ne crei uno (**Network Services > Firewall**), tutto quello che entra è chiuso finché non lo permetti: aggiungi una regola per ogni porta della tabella e una per la porta 22, poi assegnagli il tuo VPS.

## Un computer di casa

Funziona, a tre condizioni: il computer resta acceso, la linea è abbastanza buona, e il tuo fornitore lascia entrare le persone.

**La tua linea lascia entrare le persone?** Cerca l'indirizzo che il tuo router ha su internet, nella sua pagina, e confrontalo con quello che scrive `openregia.sh check`.

- Se sono uguali, vai avanti.
- Se sono diversi, o se quello del router comincia con 100 e un secondo numero da 64 a 127, il tuo fornitore divide un indirizzo tra molti clienti. Nessuno può entrare. Chiedigli un indirizzo IPv4 pubblico: alcuni lo danno gratis a chi lo chiede, alcuni a pagamento, alcuni mai. Altrimenti affitta un server.

**Sul router:**

1. Dai al computer sempre lo stesso indirizzo dentro casa. Spesso si chiama *prenotazione DHCP* o *IP statico*.
2. Cerca *port forwarding*, *inoltro delle porte* o *server virtuale*. Manda le porte 80, 443 e 8000, TCP, a quell'indirizzo.
3. Se il tuo indirizzo su internet cambia, usa un servizio di DNS dinamico: molti router ne hanno uno dentro. Nel DNS del tuo dominio metti un record CNAME che porta al nome che ti dà.

**Sul computer:**

- spegni la sospensione, e su un portatile anche quello che succede quando chiudi il coperchio;
- su Windows, fai partire Docker Desktop all'accesso. Dopo un riavvio di Windows qualcuno deve accedere, altrimenti la radio resta muta.

**Quante persone possono ascoltare?** Ognuna occupa in uscita quanto la qualità che sente: cento persone a 128 kbit/s sono 13 Mbit/s, per tutto il tempo. Tieni libera metà della linea in uscita, altrimenti il suono si ferma quando qualcuno in casa manda un video.

Alcuni router non ti lasciano aprire il tuo dominio da dentro casa. Prova da un telefono con i dati mobili prima di pensare che non funzioni.

## Quando c'è già un server web

Se le porte 80 e 443 sono di un altro sito, possono restare entrambi. Installa OpenRegia su altre porte:

```bash
bash openregia.sh install --http-port 127.0.0.1:8080 --https-port 127.0.0.1:8443
```

Poi fai passare il tuo dominio dal server web alla porta 8080. Il certificato resta al server web. Con nginx:

```nginx
server {
  listen 443 ssl;
  server_name radio.example.com;
  # ssl_certificate and ssl_certificate_key: those of your domain
  client_max_body_size 0;
  location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_http_version 1.1;
    proxy_buffering off;
    proxy_read_timeout 1h;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
  }
}
```

In OpenRegia accendi **Sistema > Impostazioni > Davanti a questo server c'è un altro proxy, per esempio Cloudflare**: senza, sembrerebbe che tutti ascoltino dallo stesso indirizzo. Lì lascia vuoto **Dominio**, altrimenti anche OpenRegia chiede un certificato, e scrivi `https://radio.example.com` in **Indirizzo pubblico**.

Con Cloudflare davanti, nella sua pagina del DNS premi la nuvola arancione, così diventa grigia. Una radio è uno scaricamento che non finisce mai, e i programmi dei DJ non riescono a passare dal suo proxy.

## Poca memoria

Con 1 GB accendi [le impostazioni per i server piccoli](upkeep.md#un-server-con-1-gb-di-memoria), e aggiungi un po' di swap. Senza, quando la memoria finisce il sistema chiude un programma, e può essere la radio. Così aggiungi 1 GB sul disco:

```bash
sudo fallocate -l 1G /swapfile && sudo chmod 600 /swapfile
sudo mkswap /swapfile && sudo swapon /swapfile
echo '/swapfile none swap sw 0 0' | sudo tee -a /etc/fstab
```
