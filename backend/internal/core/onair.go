package core

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"openregia/internal/model"
)

// feedback receives from Liquidsoap the metadata of what is really playing.
func (e *Engine) feedback(body []byte) {
	m := tags(body)
	if e.isLive() { // during a live show the DJ is in charge
		return
	}
	e.mu.Lock()
	var o *OnAir
	shared := false
	if s := m["openregia_qid"]; s != "" {
		n, _ := strconv.ParseUint(s, 10, 64)
		qid := uint(n)
		if e.now != nil && e.now.QID == qid {
			e.mu.Unlock()
			return
		}
		if qid != 0 && qid == e.held && e.paused != nil {
			e.mu.Unlock()
			e.goOn(qid)
			return
		}
		if qid != 0 && qid == e.held { // tail of the interrupted track: it arrives right after the next one
			e.held = 0
			e.mu.Unlock()
			time.AfterFunc(2*time.Second, func() {
				e.mu.Lock()
				idle := e.now == nil
				e.mu.Unlock()
				if idle {
					e.feedback(body)
				}
			})
			return
		}
		e.held, e.paused = 0, nil
		q, ok := e.sent[qid]
		if !ok && e.app.DB.First(&q, qid).Error != nil {
			q = model.QueueItem{ID: qid, Title: m["title"], Artist: m["artist"], Album: m["album"]}
		}
		e.airs(q, time.Time{})
	} else {
		if m["title"] == "" && m["artist"] == "" {
			e.mu.Unlock()
			return
		}
		if m["artist"] == "" { // that is how radios say what they play, all in one line
			if a, t, ok := strings.Cut(m["title"], " - "); ok && strings.TrimSpace(a) != "" && strings.TrimSpace(t) != "" {
				m["artist"], m["title"] = strings.TrimSpace(a), strings.TrimSpace(t)
			}
		}
		if e.now != nil && e.now.QID == 0 && e.now.Title == m["title"] && e.now.Artist == m["artist"] {
			e.mu.Unlock()
			return
		}
		o = &OnAir{Title: m["title"], Artist: m["artist"], Album: m["album"], SongID: SongID(m["artist"], m["title"])}
		if e.remoteOn != 0 {
			id := e.remoteOn
			o.PlaylistID = &id
		}
		shared = true
	}
	if o != nil {
		if t := e.sharedCalled(); shared && t != nil {
			o.PlaylistName = t.Name + " (" + t.From + ")"
		}
		e.startSong(o)
	}
	e.fill()
	e.mu.Unlock()
	e.announceSong()
}

// airs puts on air an item of the queue, from now or from a moment of a while ago. With e.mu held.
func (e *Engine) airs(q model.QueueItem, at time.Time) {
	e.endLocal()
	e.beginLocal(q.ID)
	o := &OnAir{QID: q.ID, SongID: q.SongID, MediaID: q.MediaID, Title: q.Title, Artist: q.Artist, Album: q.Album, PlaylistID: q.PlaylistID,
		RequestID: q.RequestID, CampaignID: q.CampaignID, AnnounceID: q.AnnounceID, Host: q.Host, Duration: q.Duration, Jingle: q.IsJingle, StartedAt: at}
	e.block = q.Block
	// An item handed over before this one but never played becomes available again.
	for _, r := range e.rows() {
		if r.Sent && r.ID != q.ID && r.SentAt != nil && q.SentAt != nil && r.SentAt.Before(*q.SentAt) {
			if r.Manual {
				e.app.DB.Model(&r).UpdateColumn("sent", false)
			} else {
				e.restore(r)
			}
		}
	}
	e.app.DB.Delete(&model.QueueItem{}, q.ID)
	if q.RequestID != nil {
		e.app.DB.Model(&model.SongRequest{}).Where("id = ?", *q.RequestID).Update("played_at", time.Now())
		o.Dedication = e.dedicationOf(*q.RequestID)
	}
	if q.Prepared {
		e.openShow(o)
	}
	e.startSong(o)
}

// tags reads what Liquidsoap knows about a track: a list of pairs, or an object.
func tags(body []byte) map[string]string {
	m := map[string]string{}
	var pairs [][2]string
	if json.Unmarshal(body, &pairs) == nil {
		for _, p := range pairs {
			m[p[0]] = p[1]
		}
	} else {
		_ = json.Unmarshal(body, &m)
	}
	return m
}

// goOn puts back the track that a live show interrupted, from where it was. With 0 it does so only if nothing else is on.
func (e *Engine) goOn(qid uint) {
	e.mu.Lock()
	o := e.paused
	if o == nil || qid == 0 && (e.now != nil || e.isLive()) {
		e.mu.Unlock()
		return
	}
	e.endSong(time.Now())
	o.StartedAt = o.StartedAt.Add(time.Since(e.pausedAt))
	if o.Show != nil {
		o.Show.Begun, o.Show.told = o.Show.Begun.Add(time.Since(e.pausedAt)), 0
	}
	// As if it had started later: otherwise the time of the show would count for the track too, and be listened to twice.
	e.app.DB.Model(&model.SongHistory{}).Where("id = ?", o.HistoryID).Updates(map[string]any{"started_at": o.StartedAt, "ended_at": nil, "listen_seconds": nil})
	e.held, e.paused, e.now = 0, nil, o
	if !o.Jingle {
		e.visible = o
	}
	e.fill()
	e.mu.Unlock()
	e.announceSong()
}

func (e *Engine) announceSong() {
	np := e.publish()
	e.app.Bus.Publish(e.id, "queue", nil, false)
	e.mu.Lock()
	jingle := e.now != nil && e.now.Jingle
	live := e.now != nil && e.now.Live
	e.mu.Unlock()
	if jingle {
		return
	}
	e.app.Fire(e.id, "song_changed", np)
	if live {
		e.app.Fire(e.id, "song_changed_live", np)
	}
}

// startSong closes the previous track and opens the new one. With e.mu held.
func (e *Engine) startSong(o *OnAir) {
	if o.StartedAt.IsZero() {
		o.StartedAt = time.Now()
	}
	e.endSong(o.StartedAt)
	c, _ := e.app.Hub.Count(e.id)
	from := o.PlaylistName // of another radio
	if o.PlaylistID != nil {
		var p model.Playlist
		if e.app.DB.Select("name").First(&p, *o.PlaylistID).Error == nil {
			o.PlaylistName = p.Name
		} else {
			o.PlaylistID = nil
		}
	}
	if o.PlaylistID != nil { // its name is known
		from = ""
	}
	h := &model.SongHistory{StationID: e.id, StartedAt: o.StartedAt, SongID: o.SongID, MediaID: o.MediaID, PlaylistID: o.PlaylistID, StreamerID: o.StreamerID, RequestID: o.RequestID, CampaignID: o.CampaignID, AnnounceID: o.AnnounceID, Host: o.Host,
		Title: o.Title, Artist: o.Artist, Album: o.Album, Duration: o.Duration, Relayed: from, ListenersStart: c.Total, Unique: c.Unique, Visible: !o.Jingle && (o.Show == nil || o.MediaID != nil)}
	e.app.DB.Create(h)
	o.HistoryID = h.ID
	e.now = o
	if !o.Jingle {
		e.visible = o
	}
}

func (e *Engine) endSong(now time.Time) {
	if e.now == nil {
		return
	}
	if e.now.QID == e.airingID {
		e.endLocal()
	}
	c, _ := e.app.Hub.Count(e.id)
	var h model.SongHistory
	if e.app.DB.First(&h, e.now.HistoryID).Error == nil {
		if d := now.Sub(h.StartedAt); d < 2*time.Second && d.Seconds() < h.Duration/2 && !e.now.Live { // skipped before it even started
			e.app.DB.Delete(&h)
			e.now = nil
			return
		}
		e.app.DB.Model(&h).Updates(map[string]any{"ended_at": now, "listeners_end": c.Total, "delta": c.Total - h.ListenersStart})
	}
	e.now = nil
}

func (e *Engine) closeSong() { e.mu.Lock(); e.endSong(time.Now()); e.visible = nil; e.mu.Unlock() }

// OnAirNow returns what is really playing, jingles included (management area only).
func (e *Engine) OnAirNow() *OnAir {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.now == nil {
		return nil
	}
	c := *e.now
	return &c
}
