package core

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/liq"
	"openregia/internal/model"
	"openregia/internal/storage"
)

// How the next track reaches Liquidsoap: it asks for one, and says what is really playing.

// next hands Liquidsoap the address of the next track. Files on a remote storage are
// downloaded without keeping the station locked, and with a time limit.
func (e *Engine) next() string {
	if c := e.away.Load(); c != nil {
		if uri := c.first(); uri != "" {
			return uri
		}
	}
	if uri := e.firstTrack(); uri != "" {
		return uri
	}
	if !e.app.behind() {
		if uri := e.queued(); uri != "" || !e.app.behind() {
			return uri
		}
	}
	return e.spareTrack()
}

// queued is the next track of the queue.
func (e *Engine) queued() string {
	if e.dry.Load() > 10 && time.Since(time.UnixMilli(e.dryAt.Load())) < 2*time.Second {
		return "" // a station with nothing to play is asked several times a second: it does not look through everything each time
	}
	skip := []uint{0}
	warned := false
	for limit, tries := time.Now().Add(35*time.Second), 0; tries < 10 && time.Now().Before(limit) && !e.app.behind(); tries++ {
		var q model.QueueItem
		var m *model.Media
		var d storage.Driver
		var err error
		found := false
		e.locked(func() {
			e.fillPast(skip)
			if found = e.app.DB.Where("station_id = ? AND NOT sent AND id NOT IN ?", e.id, skip).Order("position, id").First(&q).Error == nil; found {
				m, d, err = e.source(&q)
			}
		})
		if !found {
			break
		}
		var file string
		if err == nil && spoken(&q) {
			if m, file, err = e.said(&q); err == nil {
				q.Duration = m.Length
			}
		}
		if err == nil && d != nil {
			if file, err = fetch(d, m.Path, min(25*time.Second, time.Until(limit))); errors.Is(err, errSlowFetch) {
				skip = append(skip, q.ID) // it will arrive: meanwhile the next one plays
				continue
			}
		}
		down := errors.Is(err, storage.ErrDown)
		if down && (q.Manual || q.RequestID != nil) { // somebody asked for it: it waits for the storage to come back
			skip, warned = append(skip, q.ID), true
			tries--
			continue
		}
		if err != nil && !warned {
			slog.Warn("track skipped", "station", e.id, "title", q.Title, "err", err)
			warned = true
		}
		if err == nil && m != nil {
			m, file = e.localSpot(&q, m, file)
		}
		var uri string
		e.locked(func() {
			if e.app.DB.Where("NOT sent").First(&model.QueueItem{}, q.ID).Error != nil {
				return // the queue changed in the meantime, or the database is away
			}
			if err != nil {
				e.logf("Track skipped: %s – %s (%v)", q.Artist, q.Title, err)
				e.app.DB.Delete(&q)
				if down && q.PlaylistID != nil && q.MediaID != nil {
					if e.unheard == nil {
						e.unheard = map[[2]uint]bool{}
					}
					e.unheard[[2]uint{*q.PlaylistID, *q.MediaID}] = true
				}
				if q.RequestID != nil {
					e.app.DB.Model(&model.SongRequest{}).Where("id = ?", *q.RequestID).Update("played_at", time.Now())
				}
				skip = append(skip, q.ID)
				return
			}
			if len(e.unheard) > 0 && d != nil && !storage.Down(d) { // it is back: what could not play has still to
				for x := range e.unheard {
					e.app.DB.Model(&model.PlaylistMedia{}).Where("playlist_id = ? AND media_id = ?", x[0], x[1]).Update("pending", true)
				}
				e.unheard = nil
				if e.clearAuto(false); !q.Manual {
					return
				}
			}
			uri = e.annotate(&q, m, file)
			e.app.DB.Model(&q).Updates(map[string]any{"sent": true, "sent_at": time.Now(), "duration": q.Duration})
			e.handed(q)
		})
		if uri != "" {
			e.dry.Store(0)
			go readAhead(file)
			go e.safely(e.warm)
			return uri
		}
	}
	if warned && !e.app.behind() {
		time.Sleep(4 * time.Second) // nothing to play: Liquidsoap asks again right away, better not to insist
	}
	e.dry.Add(1)
	e.dryAt.Store(time.Now().UnixMilli())
	return ""
}

// handed remembers what Liquidsoap has been given. The latest ones are enough. With e.mu held.
func (e *Engine) handed(q model.QueueItem) {
	q.Sent = true
	e.sent[q.ID] = q
	for id := range e.sent {
		if older(id, q.ID) {
			delete(e.sent, id)
		}
	}
}

// older tells that an item was handed over long before another. The spare ones have numbers of their own.
func older(id, now uint) bool { return id+40 < now && (id < spareIDs) == (now < spareIDs) }

var errSlowFetch = errors.New("slow download")

// fetch waits for the local copy for at most t; the download goes on anyway.
func fetch(d storage.Driver, p string, t time.Duration) (string, error) {
	if d.IsLocal() {
		return d.Local(p)
	}
	type res struct {
		p   string
		err error
	}
	c := make(chan res, 1)
	go func() { p, err := d.Local(p); c <- res{p, err} }()
	select {
	case r := <-c:
		return r.p, r.err
	case <-time.After(t):
		return "", errSlowFetch
	}
}

// warm downloads in advance the next tracks that live on remote storage.
func (e *Engine) warm() {
	if !e.warming.TryLock() {
		return
	}
	defer e.warming.Unlock()
	var ms []model.Media
	e.app.DB.Raw("SELECT m.* FROM queue_items q JOIN media m ON m.id = q.media_id WHERE q.station_id = ? AND NOT q.sent ORDER BY q.position, q.id LIMIT 10", e.id).Scan(&ms)
	for _, m := range ms {
		if d, err := e.app.Driver(m.StorageID); err == nil && !d.IsLocal() {
			_, _ = d.Local(m.Path)
		}
	}
}

// source finds the track and the storage of a queue item (neither, for external addresses).
func (e *Engine) source(q *model.QueueItem) (*model.Media, storage.Driver, error) {
	if q.MediaID == nil {
		if spoken(q) {
			return nil, nil, nil
		}
		if q.URI == "" {
			return nil, nil, errors.New("item without audio")
		}
		return nil, nil, nil
	}
	var m model.Media
	if err := e.app.DB.First(&m, *q.MediaID).Error; err != nil {
		return nil, nil, err
	}
	d, err := e.app.Driver(m.StorageID)
	return &m, d, err
}

// annotate prepares the address for Liquidsoap with title, cue points, fades and volume.
func (e *Engine) annotate(q *model.QueueItem, m *model.Media, file string) string {
	meta := [][2]string{{"openregia_qid", strconv.FormatUint(uint64(q.ID), 10)}, {"title", q.Title}, {"artist", q.Artist}, {"album", q.Album}}
	if q.IsJingle {
		meta = append(meta, [2]string{"openregia_jingle", "1"})
	}
	if m == nil {
		return liq.Annotate(meta, q.URI)
	}
	b := e.st.Load().Broadcast
	in, out := cues(m, b)
	j := e.mixFor(q, m, in, out)
	if j.long != nil || j.after != nil {
		q.Duration = j.out - j.in
	}
	sound, long := j.sound(m, b, q.IsJingle)
	if e.spans == nil || len(e.spans) > 60 {
		old := e.spans
		e.spans = map[uint]span{}
		for id, s := range old { // the one on air has to be there
			if !older(id, q.ID) {
				e.spans[id] = s
			}
		}
	}
	e.spans[q.ID] = span{j.in, j.out, file, m, long}
	return liq.Annotate(append(meta, sound...), file)
}

// gain works out the volume correction toward the target, without exceeding the maximum peak.
func gain(m *model.Media, b model.BroadcastConfig) (float64, bool) {
	if m.Amplify != nil {
		return *m.Amplify, true
	}
	if !b.LoudnessEnabled || m.Loudness == nil {
		return 0, false
	}
	g := b.LoudnessTarget - *m.Loudness
	if m.TruePeak != nil && g > 0 {
		g = min(g, max(0, -1-*m.TruePeak))
	}
	return max(-20, min(g, 12)), true
}

func (a *App) InternalHandler() http.Handler {
	mux := http.NewServeMux()
	h := func(fn func(e *Engine, body []byte) string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var id uint
			fmt.Sscan(r.PathValue("id"), &id)
			a.emu.RLock()
			e := a.engines[id]
			a.emu.RUnlock()
			if e == nil || !eq(r.Header.Get("X-OpenRegia-Key"), e.Station().ApiSecret) {
				http.Error(w, "no", http.StatusForbidden)
				return
			}
			b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
			if e.gone.Load() { // its listeners are hearing something else: what it does from here on belongs to nobody
				return
			}
			io.WriteString(w, fn(e, b))
		}
	}
	mux.HandleFunc("POST /internal/{id}/next", h(func(e *Engine, _ []byte) string { return e.next() }))
	mux.HandleFunc("POST /internal/{id}/feedback", h(func(e *Engine, b []byte) string { e.feedback(b); return "ok" }))
	mux.HandleFunc("POST /internal/{id}/silence", h(func(e *Engine, b []byte) string { e.silence(bytes.Contains(b, []byte("true"))); return "ok" }))
	return mux
}

func (e *Engine) silence(on bool) {
	e.mu.Lock()
	was := e.silent
	e.silent = on
	skip := e.st.Load().Broadcast.SilenceSkip && on
	secs := e.st.Load().Broadcast.SilenceSeconds
	e.mu.Unlock()
	if was == on {
		return
	}
	e.app.Bus.Publish(e.id, "silence", map[string]any{"on": on}, false)
	go e.safely(func() { e.shiftTrouble(TroubleSilence, "", on) })
	if on {
		e.logf("Silence on air for more than %.0f seconds", secs)
		e.app.Fire(e.id, "silence", nil)
		e.app.Tell(e.id, "broadcast", func(l string) string { return "🔇 " + e.Station().Name + ": " + i18n.T(l, "silence_on_air") })
		if skip && !e.isLive() {
			_ = e.Skip()
		}
	} else {
		e.app.Fire(e.id, "silence_end", nil)
		e.app.Tell(e.id, "broadcast", func(l string) string { return "✅ " + e.Station().Name + ": " + i18n.T(l, "the_sound_is_back") })
	}
}
