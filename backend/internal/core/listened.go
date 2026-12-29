package core

import "time"

// ListenSpan is the interval in which a listener was connected. The expression must stay
// identical to the one of the idx_listeners_span index, which makes it fast.
func ListenSpan(t string) string {
	return "tstzrange(" + t + ".started_at, CASE WHEN " + t + ".ended_at > " + t + ".started_at THEN " + t + ".ended_at WHEN " + t + ".ended_at IS NOT NULL THEN " + t + ".started_at END)"
}

// FillListened works out how much each finished track was listened to: for every listener, the
// seconds they were connected while the track was on air. It also covers tracks that aired
// before this count existed. When statistics only keep the number of listeners, single
// listens are not saved, so the average between listeners at the start and at the end is used.
func (a *App) FillListened() {
	q := `UPDATE song_histories h SET listen_seconds = coalesce((SELECT sum(extract(epoch FROM LEAST(coalesce(l.ended_at, now()), h.ended_at) - GREATEST(l.started_at, h.started_at)))
			FROM listeners l WHERE l.station_id = h.station_id AND l.device <> 'bot' AND ` + ListenSpan("l") + ` && tstzrange(h.started_at, h.ended_at)), 0)`
	if a.Settings().AnalyticsLevel == "none" {
		q = `UPDATE song_histories h SET listen_seconds = (h.listeners_start + h.listeners_end) / 2.0 * extract(epoch FROM h.ended_at - h.started_at)`
	}
	// A few seconds of margin: whoever disconnects right at the end of the track is recorded shortly after.
	q += ` WHERE h.id IN (SELECT id FROM song_histories WHERE listen_seconds IS NULL AND ended_at >= started_at AND ended_at < ? ORDER BY id LIMIT 2000)`
	for range 500 {
		if r := a.DB.Exec(q, time.Now().Add(-3*time.Second)); r.Error != nil || r.RowsAffected < 2000 || a.ctx.Err() != nil {
			return
		}
	}
}
