package core

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"sync"
	"time"

	"openregia/internal/flv"
	"openregia/internal/i18n"
	"openregia/internal/video"
)

// The graphics card of this server, when it has one, makes the live videos. The container sees it after ./openregia.sh card on. Nothing
// is tried until somebody turns it on in the panel, and then a second of video says whether it works: see video/card.go.

type gpu struct {
	trying sync.Mutex

	mu       sync.Mutex
	works    *video.Hardware // nil: it is off, or it does not work
	why      string          // what the last one that failed said
	failedAt *time.Time
}

func (c *gpu) ready() *video.Hardware { c.mu.Lock(); defer c.mu.Unlock(); return c.works }

func (c *gpu) failed(why string) {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.why, c.failedAt = Clip(why, 300), &now
}

// errNoCard says what to do about it.
var errNoCard = i18n.Err("no_graphics_card_works_here")

// findCard tries the card of the server.
func (a *App) findCard(ctx context.Context) error {
	c := &a.gpu
	c.trying.Lock()
	defer c.trying.Unlock()
	if c.ready() != nil {
		return nil
	}
	h := video.Hardware{}
	if video.CardInside() {
		h = video.Find(ctx, nil, func(error) {})
	}
	if !h.Real() {
		return errNoCard
	}
	slog.Info("the graphics card of the server works", "card", h.Card, "codec", h.Codec, "newer", h.Newer)
	c.mu.Lock()
	c.works, c.why, c.failedAt = &h, "", nil
	c.mu.Unlock()
	return nil
}

// UseCard turns the card on, if it works, or off.
func (a *App) UseCard(ctx context.Context, on bool) error {
	if on {
		if err := a.findCard(ctx); err != nil {
			return err
		}
	} else {
		a.gpu.mu.Lock()
		a.gpu.works = nil
		a.gpu.mu.Unlock()
	}
	if err := a.UpdateSettings(func(s *Settings) error { s.VideoCard = on; return nil }); err != nil {
		return err
	}
	for _, e := range a.Engines() {
		e.syncVideo()
	}
	return nil
}

// tendCard looks for the card when OpenRegia starts, and every now and then if it did not answer.
func (a *App) tendCard() {
	if !a.Settings().VideoCard || a.gpu.ready() != nil {
		return
	}
	if err := a.findCard(a.ctx); err != nil {
		slog.Warn("the graphics card of the server does not answer: the processor makes the videos")
		a.gpu.failed("")
	}
}

// withCard gives the videos of the station to the card, or takes them away. With vmu held.
func (e *Engine) withCard(v *video.Engine, busy bool) {
	h, f := e.app.gpu.ready(), v.Helper()
	switch {
	case h != nil && busy && f == nil:
		go e.safely(func() {
			if err := v.UseCard(context.Background(), *h, e.app.gpu.failed); errors.Is(err, context.Canceled) || errors.Is(err, video.ErrBusy) {
				return
			} else if err != nil {
				slog.Warn("the graphics card of the server", "station", e.id, "err", err)
			}
		})
	case f != nil && f.Here && (h == nil || !busy):
		f.Dismiss()
	}
}

// ServerCard is what the page of the live videos says about it.
type ServerCard struct {
	Seen     bool       `json:"seen"` // there seems to be one
	On       bool       `json:"on"`
	Works    bool       `json:"works"`
	Card     string     `json:"card"`
	Newer    []string   `json:"newer"` // hevc, av1: what it can make besides H.264
	Makes    []string   `json:"makes"` // the videos of this station that it is making
	FailedAt *time.Time `json:"failed_at"`
	Why      string     `json:"why"`
}

func (e *Engine) ServerCard() ServerCard {
	c := &e.app.gpu
	out := ServerCard{On: e.app.Settings().VideoCard, Newer: []string{}, Makes: []string{}}
	out.Seen = out.On || video.CardInside()
	c.mu.Lock()
	if c.works != nil {
		out.Works, out.Card, out.Newer = true, c.works.Card, slices.Sorted(maps.Keys(c.works.Newer))
	}
	out.FailedAt, out.Why = c.failedAt, c.why
	c.mu.Unlock()
	if v := e.video.Load(); v != nil {
		if f := v.Helper(); f != nil && f.Here {
			out.Makes = madeElsewhere(v)
		}
	}
	return out
}

// madeElsewhere names the videos that this server does not encode with its processor.
func madeElsewhere(v *video.Engine) []string {
	out := []string{}
	for _, x := range v.Encoders() {
		if x.By == "" {
			continue
		}
		name := strconv.Itoa(min(x.Quality.Size.W, x.Quality.Size.H)) + "p" + strconv.Itoa(x.Quality.FPS())
		if x.Quality.Codec != "" {
			name += " " + flv.Names[x.Quality.Codec]
		}
		out = append(out, name)
	}
	return out
}
