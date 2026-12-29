package core

import (
	"fmt"
	"time"

	"openregia/internal/model"
	"openregia/internal/schedule"
	"openregia/internal/storage"
)

type Check struct {
	Level   string `json:"level"` // error, warning, info, ok
	Title   string `json:"title"`
	Detail  string `json:"detail"`
	Link    string `json:"link"` // sezione del gestionale dove si risolve
	LinkTxt string `json:"link_text"`
}

// Health controlla la stazione e spiega in parole semplici cosa non va e dove si sistema.
func (e *Engine) Health() []Check {
	st := e.Station()
	db := e.app.DB
	out := []Check{}
	add := func(l, t, d, link, txt string) { out = append(out, Check{l, t, d, link, txt}) }
	ps := e.Status()
	if !st.IsEnabled {
		add("error", "La stazione è disattivata", "Finché resta così non trasmette.", "impostazioni", "Apri le impostazioni")
	} else if !ps.Running {
		d := "Premi «Vai in onda» per iniziare a trasmettere."
		if ps.LastError != "" {
			d = ps.LastError
		}
		add("error", "La stazione è spenta", d, "", "")
	} else if ps.Restarts > 2 {
		add("warning", "La regia si è riavviata più volte", ps.LastError, "log", "Vedi i log")
	}
	var songs, media int64
	db.Raw(`SELECT count(DISTINCT pm.media_id) FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE p.station_id = ? AND p.is_enabled AND p.type = 'default' AND NOT p.is_jingle`, st.ID).Scan(&songs)
	db.Model(&model.Media{}).Where("storage_id = ?", st.MediaStorageID).Count(&media)
	var pls []model.Playlist
	db.Preload("Schedule").Where("station_id = ? AND is_enabled", st.ID).Find(&pls)
	remote := false
	always := false
	for _, p := range pls {
		if p.Source == model.SourceRemote {
			remote = true
		}
		if len(p.Schedule) == 0 && p.Type == model.PlaylistDefault {
			var n int64
			db.Model(&model.PlaylistMedia{}).Where("playlist_id = ?", p.ID).Count(&n)
			if n > 0 || p.Source != model.SourceSongs {
				always = true
			}
		}
	}
	switch {
	case media == 0 && !remote:
		add("error", "Non c'è musica", "Carica qualche brano per far partire l'AutoDJ.", "musica", "Carica musica")
	case songs == 0 && !remote:
		add("error", "Le playlist sono vuote", "I brani ci sono, ma l'AutoDJ suona solo quelli inseriti in una playlist attiva.", "musica", "Assegna i brani")
	case songs > 0 && songs < 15:
		add("info", fmt.Sprintf("Solo %d brani in rotazione", songs), "Con pochi brani le ripetizioni sono inevitabili.", "musica", "Aggiungi musica")
	}
	if (songs > 0 || remote) && !always {
		if gap, ok := e.scheduleGap(pls); ok {
			add("warning", "C'è un buco nel palinsesto", "Dalle "+gap.Format("15:04 del 02/01")+" non è previsto niente e non c'è una playlist senza orario a coprire.", "palinsesto", "Apri il palinsesto")
		}
	}
	for _, p := range pls {
		if p.Source == model.SourceSongs {
			var n int64
			db.Model(&model.PlaylistMedia{}).Where("playlist_id = ?", p.ID).Count(&n)
			if n == 0 && len(p.Schedule) > 0 {
				add("warning", "La playlist «"+p.Name+"» è in palinsesto ma è vuota", "Al suo posto suonerà la rotazione generale.", "playlist", "Apri le playlist")
			}
		}
	}
	var mounts, visible int64
	db.Model(&model.Mount{}).Where("station_id = ?", st.ID).Count(&mounts)
	db.Model(&model.Mount{}).Where("station_id = ? AND is_visible", st.ID).Count(&visible)
	if mounts == 0 {
		add("error", "Nessun punto di ascolto", "Serve almeno un flusso a cui collegarsi.", "ascolto", "Aggiungi un flusso")
	} else if visible == 0 {
		add("warning", "Nessun flusso è visibile al pubblico", "La pagina pubblica non ha nulla da riprodurre.", "ascolto", "Apri i flussi")
	}
	var badN, unassigned int64
	db.Model(&model.UnprocessableMedia{}).Where("storage_id = ?", st.MediaStorageID).Count(&badN)
	if badN > 0 {
		add("warning", fmt.Sprintf("%d file non leggibili", badN), "Sono danneggiati o in un formato non supportato.", "musica?filtro=errori", "Vedi i file")
	}
	db.Raw(`SELECT count(*) FROM media m WHERE m.storage_id = ? AND NOT EXISTS (SELECT 1 FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE pm.media_id = m.id AND p.station_id = ?)`, st.MediaStorageID, st.ID).Scan(&unassigned)
	if unassigned > 0 && songs > 0 {
		add("info", fmt.Sprintf("%d brani fuori da ogni playlist", unassigned), "Non andranno mai in onda da soli.", "musica?filtro=senza-playlist", "Vedi i brani")
	}
	var hooks int64
	db.Model(&model.Webhook{}).Where("station_id = ? AND is_enabled AND last_error <> ''", st.ID).Count(&hooks)
	if hooks > 0 {
		add("warning", fmt.Sprintf("%d integrazioni non funzionano", hooks), "L'ultimo invio ha dato errore.", "integrazioni", "Vedi le integrazioni")
	}
	var l model.StorageLocation
	hasStore := db.First(&l, st.MediaStorageID).Error == nil
	if hasStore && l.Adapter != "local" {
		if d, err := e.app.Driver(l.ID); err != nil || storage.Down(d) {
			add("error", "L'archivio della musica non risponde", "Intanto suonano i brani già scaricati. Controlla «"+l.Name+"».", "/sistema/archivi", "Vedi gli archivi")
		}
	}
	if hasStore && l.QuotaBytes > 0 && l.UsedBytes > l.QuotaBytes*9/10 {
		add("warning", "Lo spazio per la musica è quasi finito", fmt.Sprintf("Usato il %d%%.", l.UsedBytes*100/l.QuotaBytes), "musica", "Libera spazio")
	}
	e.mu.Lock()
	silent := e.silent
	e.mu.Unlock()
	if silent && ps.Running {
		add("error", "Silenzio in onda", "Da diversi secondi non esce audio.", "coda", "Controlla la coda")
	}
	if e.app.Settings().BaseURL == "" {
		add("info", "Manca l'indirizzo pubblico", "Serve per i link condivisi, i podcast e le email.", "/sistema", "Impostalo")
	}
	return out
}

// scheduleGap cerca nella prossima settimana un momento senza nulla in programma.
func (e *Engine) scheduleGap(pls []model.Playlist) (time.Time, bool) {
	now := time.Now().In(e.loc()).Truncate(time.Minute)
	end := now.AddDate(0, 0, 7)
	var slots []schedule.Slot
	for _, p := range pls {
		if p.Type == model.PlaylistDefault {
			slots = append(slots, schedule.Between(p.Schedule, now, end)...)
		}
	}
	cur := now
	for moved := true; moved && cur.Before(end); {
		moved = false
		for _, s := range slots {
			if !s.Start.After(cur) && s.End.After(cur) {
				cur, moved = s.End, true
			}
		}
	}
	return cur, cur.Before(end)
}
