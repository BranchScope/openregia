package core

import (
	"sync"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/video"
)

// What the video shows over the picture, one thing at a time: a comment chosen by whoever is live, thanks to who gave something,
// the question of a quiz, the words of who asked for the track.

const dedicationShown = 25 * time.Second

type card struct {
	mu sync.Mutex

	sent  *video.Comment
	bar   *video.Goal // sent
	match *video.Match
	shown *video.Comment
}

// Dedication are the words of who asked for a track, approved by the station.
type Dedication struct {
	From string `json:"from"`
	Text string `json:"text"`
}

// Comment is what the video is showing now, if anything.
func (e *Engine) Comment() *video.Comment {
	c := e.chosen()
	if c == nil {
		c = e.thanksCard(time.Now())
	}
	if c == nil {
		c = e.quizCard(time.Now())
	}
	if c == nil {
		c = e.dedicationCard()
	}
	k := &e.card
	k.mu.Lock()
	defer k.mu.Unlock()
	if c == nil {
		k.shown = nil
	} else if k.shown == nil || *k.shown != *c {
		k.shown = c
	}
	return k.shown
}

// freshCards draws the video again when one of them appears or goes away by itself. It runs every few seconds.
func (a *App) freshCards() {
	for _, e := range a.running() {
		if e.video.Load() == nil {
			continue
		}
		c, g, m := e.Comment(), e.GoalBar(time.Now()), e.MatchBar(time.Now())
		e.card.mu.Lock()
		same := c == e.card.sent && g == e.card.bar && m == e.card.match
		e.card.sent, e.card.bar, e.card.match = c, g, m
		e.card.mu.Unlock()
		if !same {
			e.RefreshVideo()
		}
	}
}

func (e *Engine) dedicationCard() *video.Comment {
	e.mu.Lock()
	defer e.mu.Unlock()
	if o := e.now; o != nil && o.Dedication != nil && time.Since(o.StartedAt) < dedicationShown {
		return &video.Comment{Author: dedicatedBy(e.app, o.Dedication), Text: o.Dedication.Text}
	}
	return nil
}

func dedicatedBy(a *App, d *Dedication) string {
	if d.From == "" {
		return a.T("a_dedication")
	}
	return a.T("a_dedication_from_name", "name", d.From)
}

// dedicationOf reads the words that came with a request, when everybody may read them.
func (e *Engine) dedicationOf(request uint) *Dedication {
	if !e.st.Load().Dedications {
		return nil
	}
	var r model.SongRequest
	if e.app.DB.Limit(1).Find(&r, request).RowsAffected == 0 || r.Approved == nil || !*r.Approved || r.Message == "" {
		return nil
	}
	return &Dedication{From: r.Name, Text: r.Message}
}

// AcceptRequest lets a track that a listener asked for join the queue. Without it, it never does.
func (e *Engine) AcceptRequest(id uint) error {
	r := e.app.DB.Model(&model.SongRequest{}).Where("station_id = ? AND id = ? AND played_at IS NULL", e.id, id).Update("accepted", true)
	if r.Error != nil {
		return r.Error
	}
	e.MarkDirty()
	e.app.Bus.Publish(e.id, "request", nil, false)
	return nil
}

// ApproveDedication decides whether everybody can read what came with a request.
func (e *Engine) ApproveDedication(id uint, yes bool) error {
	r := e.app.DB.Model(&model.SongRequest{}).Where("station_id = ? AND id = ? AND message <> ''", e.id, id).Update("approved", yes)
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected == 0 {
		return i18n.Err("that_dedication_is_no_longer_there")
	}
	d, on := e.dedicationOf(id), false
	e.locked(func() {
		if e.now != nil && e.now.RequestID != nil && *e.now.RequestID == id { // it is on air right now
			e.now.Dedication, on = d, true
		}
	})
	if on {
		e.announceSong()
	}
	e.app.Bus.Publish(e.id, "request", nil, false)
	return nil
}
