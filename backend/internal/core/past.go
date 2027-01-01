package core

import (
	"log/slog"
	"strings"
	"time"

	"openregia/internal/model"
	"openregia/internal/stream"
)

// PastView tells people how far back they can go.
type PastView struct {
	URL     string    `json:"url"`
	Minutes int       `json:"minutes"`
	Since   time.Time `json:"since"` // nothing is left from before
}

// keeping is the address of the station that remembers the last minutes.
type keeping struct {
	past    *stream.Past
	mount   *stream.Mount
	name    string
	minutes int
}

// syncPast starts or stops keeping the last minutes, as the station wants.
func (e *Engine) syncPast(st *model.Station, mounts []model.Mount) {
	var want keeping
	if st.IsEnabled && st.BackMinutes > 0 {
		for _, m := range mounts { // the main one first
			if stream.Rewindable(m.Format) {
				want = keeping{mount: e.app.Hub.Mount(st.ShortName + "/" + m.Name), name: m.Name, minutes: st.BackMinutes}
				break
			}
		}
	}
	e.pastMu.Lock()
	defer e.pastMu.Unlock()
	old := e.past.Load()
	if old != nil && old.mount == want.mount && old.minutes == want.minutes {
		return
	}
	if old != nil {
		e.past.Store(nil)
		old.past.Close(old.mount)
	}
	if want.mount == nil {
		return
	}
	p, err := want.mount.KeepPast(e.dir("past"), time.Duration(want.minutes)*time.Minute, e.returning())
	if err != nil {
		slog.Error("the last minutes of the station cannot be kept", "station", st.ShortName, "err", err)
		return
	}
	want.past = p
	e.past.Store(&want)
}

// returning tells whether the listeners of the station are still with the carrier: see comeback.
func (e *Engine) returning() bool {
	st := e.Current()
	c := e.app.stored[st.ShortName]
	return c != nil && !c.left() && st.IsEnabled && !e.app.Cfg.DisableEngines
}

// back is how far people can go back right now, or nil.
func (e *Engine) back(st *model.Station) *PastView {
	k := e.past.Load()
	if k == nil {
		return nil
	}
	since, ok := k.past.Since()
	if !ok {
		return nil
	}
	return &PastView{e.app.URL("/listen/" + st.ShortName + "/" + k.name), k.minutes, since}
}

// PastSongs are the tracks one can hear by going back, the last one first.
func (e *Engine) PastSongs() []SongView {
	return e.pastSongs.get(songsKept, func() ([]SongView, error) {
		out, st := []SongView{}, e.st.Load()
		if st.BackMinutes == 0 {
			return out, nil
		}
		var hs []model.SongHistory
		if err := e.app.DB.Where("station_id = ? AND visible AND started_at > ?", e.id, time.Now().Add(-time.Duration(st.BackMinutes)*time.Minute-time.Hour)).Order("started_at DESC").Limit(80).Find(&hs).Error; err != nil {
			return nil, err
		}
		media := e.app.covers(hs)
		for i := range hs {
			h := &hs[i]
			at := h.StartedAt
			out = append(out, SongView{SongID: h.SongID, Title: h.Title, Artist: h.Artist, Album: h.Album, Text: songText(h.Artist, h.Title), Art: e.app.artURL(st, media[deref(h.MediaID)]), StartedAt: &at, Duration: h.Duration})
		}
		return out, nil
	})
}

// covers reads what the page shows of the tracks that were played.
func (a *App) covers(hs []model.SongHistory) map[uint]*model.Media {
	var ids []uint
	for i := range hs {
		if hs[i].MediaID != nil {
			ids = append(ids, *hs[i].MediaID)
		}
	}
	out := map[uint]*model.Media{}
	if len(ids) == 0 {
		return out
	}
	var ms []model.Media
	a.DB.Select("id", "unique_id", "art_at", "artists").Where("id IN ?", ids).Find(&ms)
	for i := range ms {
		out[ms[i].ID] = &ms[i]
	}
	return out
}

// Aired are the tracks that went on air between two moments, the first one first. With a text, those where it is found, the
// last one first.
func (e *Engine) Aired(from, to time.Time, text string) ([]SongView, error) {
	st := e.st.Load()
	q := e.app.DB.Where("station_id = ? AND visible AND started_at >= ? AND started_at < ?", e.id, from, to)
	if text == "" {
		q = q.Order("started_at").Limit(2000)
	} else {
		for _, w := range strings.Fields(text) {
			q = q.Where("title || ' ' || artist || ' ' || album ILIKE ?", "%"+likeText.Replace(w)+"%")
		}
		q = q.Order("started_at DESC").Limit(60)
	}
	var hs []model.SongHistory
	if err := q.Find(&hs).Error; err != nil {
		return nil, err
	}
	media, play, out := e.app.covers(hs), e.app.replayable(st, hs), make([]SongView, 0, len(hs))
	for i := range hs {
		h := &hs[i]
		out = append(out, SongView{SongID: h.SongID, Title: h.Title, Artist: h.Artist, Album: h.Album, Text: songText(h.Artist, h.Title), Art: e.app.artURL(st, media[deref(h.MediaID)]),
			StartedAt: &h.StartedAt, Duration: h.Duration, Play: play[deref(h.MediaID)]})
	}
	return out, nil
}

// FirstAired is the oldest track that is remembered, not before a moment.
func (e *Engine) FirstAired(from time.Time) time.Time {
	var h model.SongHistory
	if r := e.app.DB.Select("started_at").Where("station_id = ? AND visible AND started_at >= ?", e.id, from).Order("started_at").Limit(1).Find(&h); r.Error != nil || r.RowsAffected == 0 {
		return time.Now()
	}
	return h.StartedAt
}
