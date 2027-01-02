package core

import (
	"slices"
	"strings"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// What people do to the queue: they add, move and remove tracks, or want one right now.

// PlayFirst puts the items at the top of the queue and, on request, skips the track on air.
// It is the only way for "play now", "play next" and interruptions.
func (e *Engine) PlayFirst(items []*model.QueueItem, skip bool) error {
	if !e.Running() {
		return i18n.Err("the_station_isnt_on_air")
	}
	e.mu.Lock()
	e.clearAuto(true)
	var minPos *int
	e.app.DB.Model(&model.QueueItem{}).Where("station_id = ?", e.id).Select("min(position)").Scan(&minPos)
	base := 1
	if minPos != nil {
		base = *minPos
	}
	for i, q := range items {
		q.StationID, q.Position, q.Manual, q.PlayAt = e.id, base-len(items)+i, true, time.Now()
		if err := e.app.DB.Create(q).Error; err != nil {
			e.mu.Unlock()
			return err
		}
	}
	e.fill()
	e.mu.Unlock()
	if _, err := e.command("openregia.refresh"); err != nil {
		return err
	}
	if skip {
		if !e.waitPrepared() {
			return i18n.Err("the_track_wasnt_prepared_in_time")
		}
		if c := e.away.Load(); c != nil {
			c.Hurry()
			if len(items) > 0 {
				go e.insist(c, items[0].ID)
			}
			return nil
		}
		if _, err := e.command("openregia.skip"); err != nil {
			return err
		}
	}
	e.app.Bus.Publish(e.id, "queue", nil, false)
	return nil
}

func (e *Engine) waitPrepared() bool {
	for range 40 {
		if s, err := e.command("openregia.prepared"); err == nil && strings.TrimSpace(s) != "0" {
			return true
		}
		time.Sleep(150 * time.Millisecond)
	}
	return false
}

func (e *Engine) Skip() error {
	if !e.Running() {
		return i18n.Err("the_station_isnt_on_air")
	}
	if e.isLive() {
		return i18n.Err("a_live_show_is_on_disconnect")
	}
	e.dropEarly()
	if !e.waitPrepared() {
		return i18n.Err("theres_no_next_track_ready_check")
	}
	if e.takeOver() {
		return nil
	}
	_, err := e.command("openregia.skip")
	return err
}

// takeOver is a skip for who is still hearing what was prepared before an update: the station begins with its next track.
func (e *Engine) takeOver() bool {
	c := e.away.Load()
	if c == nil {
		return false
	}
	c.Hurry()
	return true
}

// insist waits for a station that is coming back after an update. In the last moment it already has a track in hand, and begins with
// that one: who asked for another does not have to wait until it ends.
func (e *Engine) insist(c *comeback, item uint) {
	select {
	case <-c.open:
	case <-time.After(20 * time.Second):
		return
	case <-e.quit:
		return
	}
	time.Sleep(time.Second) // what begins leaves the queue
	var waits int64
	if e.app.DB.Model(&model.QueueItem{}).Where("id = ?", item).Count(&waits); waits > 0 && !e.isLive() {
		_, _ = e.command("openregia.skip")
	}
}

// dropEarly leaves out an announcement already prepared for later: skipping a track would make it tell the wrong time.
func (e *Engine) dropEarly() {
	var q model.QueueItem
	if e.app.DB.Where("station_id = ? AND sent AND announce_id IS NOT NULL AND play_at > ?", e.id, time.Now().Add(90*time.Second)).Order("position, id").First(&q).Error == nil {
		_ = e.QueueRemove(q.ID)
	}
}

// QueueRemove takes an item out of the queue, even if Liquidsoap already has it.
func (e *Engine) QueueRemove(id uint) error {
	e.mu.Lock()
	var q model.QueueItem
	if err := e.app.DB.Where("station_id = ?", e.id).First(&q, id).Error; err != nil {
		e.mu.Unlock()
		return err
	}
	// Whoever removes a track does not want it right back: it stays "played" for this round.
	e.app.DB.Delete(&q)
	if q.RequestID != nil {
		e.app.DB.Model(&model.SongRequest{}).Where("id = ?", *q.RequestID).Update("played_at", time.Now())
	}
	e.fill()
	e.mu.Unlock()
	if q.Sent {
		_, _ = e.command("openregia.refresh")
	}
	return nil
}

// QueueClear chooses the whole queue again. The tracks it had go to the end of the round: taken from where they were, they
// would be the very same ones.
func (e *Engine) QueueClear() {
	e.mu.Lock()
	for _, q := range e.rows() {
		if e.restore(q); q.Playlist != nil && q.Playlist.Order == model.OrderShuffle {
			e.app.DB.Exec(`UPDATE playlist_media SET shuffle_pos = 2000000000 + floor(random()*100000000)::int WHERE playlist_id = ? AND media_id = ?`, q.PlaylistID, q.MediaID)
		}
	}
	e.fill()
	e.mu.Unlock()
	_, _ = e.command("openregia.refresh")
}

func (e *Engine) QueueMove(ids []uint) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i, id := range ids {
		e.app.DB.Model(&model.QueueItem{}).Where("id = ? AND station_id = ? AND NOT sent", id, e.id).Updates(map[string]any{"position": i + 1, "manual": true})
	}
	e.fill()
}

func (e *Engine) Queue() []model.QueueItem {
	e.mu.Lock()
	if e.Running() {
		e.fill()
	}
	q := e.rows()
	e.mu.Unlock()
	for i := range q {
		if q[i].Playlist != nil {
			q[i].Source = q[i].Playlist.Name
		}
	}
	return q
}

// QueueAfter puts a recorded link right after a track of the queue. The tracks around it do not change any more: the
// words are about them.
func (e *Engine) QueueAfter(m *model.Media, id uint) error {
	e.mu.Lock()
	rows := e.rows()
	at := slices.IndexFunc(rows, func(r model.QueueItem) bool { return r.ID == id })
	if at < 0 {
		e.mu.Unlock()
		return i18n.Err("that_track_is_no_longer_in_the_queue")
	}
	q := e.itemFor(m, nil)
	q.StationID, q.Position, q.Manual, q.IsJingle, q.PlayAt, q.Log = e.id, rows[at].Position+1, true, true, time.Now(), []string{i18n.Note("a_link_recorded_for_this_point")}
	recall := false
	for i, r := range rows {
		up := map[string]any{}
		if i > at {
			up["position"] = r.Position + 1 + i - at
		}
		if i <= at+1 {
			up["manual"] = true
		}
		if r.Sent && i > at { // already loaded: it goes back, or it would play before the link
			recall = true
		}
		if len(up) > 0 {
			e.app.DB.Model(&model.QueueItem{}).Where("id = ?", r.ID).Updates(up)
		}
	}
	err := e.app.DB.Create(q).Error
	if recall {
		e.app.DB.Model(&model.QueueItem{}).Where("station_id = ? AND sent", e.id).UpdateColumn("sent", false)
	}
	e.fill()
	e.mu.Unlock()
	if recall {
		_, _ = e.command("openregia.refresh")
	}
	e.app.Bus.Publish(e.id, "queue", nil, false)
	return err
}

func (e *Engine) QueueMedia(m *model.Media, how string) error {
	q := e.itemFor(m, nil)
	switch how {
	case "now":
		q.Log = []string{i18n.Note("chosen_by_hand_right_away")}
		return e.PlayFirst([]*model.QueueItem{q}, !e.isLive())
	case "next":
		q.Log = []string{i18n.Note("chosen_by_hand_next_track")}
		return e.PlayFirst([]*model.QueueItem{q}, false)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	pos := 0
	rows := e.rows()
	for _, r := range rows { // after the other manual choices, before the automatic ones
		if (r.Manual || r.Sent) && r.Position > pos {
			pos = r.Position
		}
	}
	e.app.DB.Model(&model.QueueItem{}).Where("station_id = ? AND position > ?", e.id, pos).Update("position", modelExpr("position + 1"))
	q.StationID, q.Position, q.Manual, q.PlayAt, q.Log = e.id, pos+1, true, time.Now(), []string{i18n.Note("added_to_the_queue_by_hand")}
	err := e.app.DB.Create(q).Error
	e.fill()
	return err
}
