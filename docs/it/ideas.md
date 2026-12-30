# Idee per la versione 1.8.0

Sono proposte, non ancora realizzate né decise. Le prime cinque sono sotto il cofano: meno consumi, meno interruzioni, più sicurezza. Le altre sono per chi fa la radio e per chi la ascolta.

1. 🪶 **Suono codificato solo quando qualcuno ascolta**: il flusso principale resta pronto, le altre qualità partono con il primo ascoltatore e si fermano un minuto dopo l'ultimo. Meno lavoro per il processore, diviso su più core.
2. 📡 **Un video per più piattaforme**: un interruttore che manda la stessa immagine a YouTube, Twitch, Facebook e Kick, a una qualità che tutte accettano. Quattro dirette costano al server come una.
3. 🔁 **Aggiornamenti che non interrompono le dirette**: un piccolo programma a parte tiene aperte le connessioni con le piattaforme, e mostra un cartello «torniamo subito» per i secondi dell'aggiornamento.
4. 📈 **Che cosa sta facendo il server**: processore, memoria, fotogrammi persi e buchi nel suono, con sette giorni di storico e un avviso prima che se ne accorga chi ascolta. Per chi li usa, anche un indirizzo per Prometheus e Grafana.
5. 🔐 **Chiavi cifrate e versioni firmate**: chiavi delle dirette e token cifrati nel database e nei backup, backup con una password, e aggiornamenti che rifiutano un'immagine senza una firma valida.
6. ⏪ **Torna indietro**: chi ascolta sposta il cursore e riprende da mezz'ora prima. Spento all'inizio, per via delle licenze sulla musica.
7. ✂️ **Montaggio dalle parole**: apri una registrazione, cancelli una frase scritta, e sparisce anche dal suono.
8. 🏆 **Classifica della settimana**: voti, richieste e passaggi diventano una classifica, e la radio la manda in onda come un vero programma, dal numero 20 al primo.
9. 🎁 **Quiz e premi**: fai una domanda in diretta, la gente risponde dalla pagina o dai commenti, e OpenRegia trova chi ha indovinato per primo, o estrae un nome.
10. 💌 **Dediche**: chi richiede un brano può dedicarlo. Compare sulla pagina e nel video, dopo il tuo sì.
11. 🔎 **Che canzone era?**: una pagina per ogni giorno con tutto quello che è andato in onda. Basta «ieri, verso le tre» per trovarla.
12. 🤝 **Programmi in comune**: due radio con OpenRegia si scambiano un programma. All'ora giusta la tua passa sull'altra, e poi torna senza buchi.
13. 🧭 **Statistiche che danno consigli**: «dopo questo brano se ne vanno in tanti», «il mercoledì alle nove prova più rock», con il motivo accanto.
