package core

import "time"

// ListenSpan è l'intervallo in cui un ascoltatore è rimasto collegato. L'espressione
// deve restare uguale a quella dell'indice idx_listeners_span, che la rende veloce.
func ListenSpan(t string) string {
	return "tstzrange(" + t + ".started_at, CASE WHEN " + t + ".ended_at > " + t + ".started_at THEN " + t + ".ended_at WHEN " + t + ".ended_at IS NOT NULL THEN " + t + ".started_at END)"
}

// FillListened calcola quanto è stato ascoltato ogni brano finito: per ogni ascoltatore, i
// secondi in cui era collegato mentre il brano era in onda. Vale anche per i brani trasmessi
// prima che questo conto esistesse. Con le statistiche ridotte al solo conteggio gli ascolti
// non si salvano, quindi si usa la media fra gli ascoltatori all'inizio e alla fine.
func (a *App) FillListened() {
	q := `UPDATE song_histories h SET listen_seconds = coalesce((SELECT sum(extract(epoch FROM LEAST(coalesce(l.ended_at, now()), h.ended_at) - GREATEST(l.started_at, h.started_at)))
			FROM listeners l WHERE l.station_id = h.station_id AND l.device <> 'bot' AND ` + ListenSpan("l") + ` && tstzrange(h.started_at, h.ended_at)), 0)`
	if a.Settings().AnalyticsLevel == "none" {
		q = `UPDATE song_histories h SET listen_seconds = (h.listeners_start + h.listeners_end) / 2.0 * extract(epoch FROM h.ended_at - h.started_at)`
	}
	// Qualche secondo di margine: chi si scollega insieme alla fine del brano viene registrato poco dopo.
	q += ` WHERE h.id IN (SELECT id FROM song_histories WHERE listen_seconds IS NULL AND ended_at >= started_at AND ended_at < ? ORDER BY id LIMIT 2000)`
	for range 500 {
		if r := a.DB.Exec(q, time.Now().Add(-3*time.Second)); r.Error != nil || r.RowsAffected < 2000 || a.ctx.Err() != nil {
			return
		}
	}
}
