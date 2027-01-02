package core

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"time"

	"openregia/internal/carry"
	"openregia/internal/guard"
	"openregia/internal/model"
	"openregia/internal/stream"
)

// What the carrier has to know for when this program is not there: which stations are on air, what they play meanwhile (see spare.go)
// and what the page says (see notice.go). If this program falls nobody has the time to tell, so it is told before.

const (
	comesOn  = 90 * time.Second // after this long a station that was on air before is not coming back
	goesOff  = time.Minute      // it may be starting again
	watching = 200 * time.Millisecond
)

// airSign is what the carrier knows of a station.
type airSign struct {
	to   *carry.Doors // who was told. nil: nobody yet
	on   bool
	last time.Time // it was on air
}

// onAirNow tells whether who listens can be sent here.
func (e *Engine) onAirNow() bool {
	st := e.Current()
	if !st.IsEnabled || e.away.Load() != nil {
		return false
	}
	return e.nap.Load() != nil || e.master() != nil && e.rising.Load() == nil
}

// tellAir tells the carrier when a station goes on air, or is off for good.
func (e *Engine) tellAir() {
	d := e.app.doors.Load()
	if d == nil || e.gone.Load() || e.app.ctx.Err() != nil {
		return
	}
	e.signMu.Lock()
	defer e.signMu.Unlock()
	a := &e.sign
	now := time.Now()
	on := e.onAirNow()
	if on {
		a.last = now
	}
	if a.to == d && a.on == on {
		return
	}
	if !on && e.Current().IsEnabled { // it may still come: meanwhile who waits for it hears the waiting music
		since, most := e.app.Started, comesOn
		if !a.last.IsZero() {
			since, most = a.last, goesOff
		}
		if now.Sub(since) < most {
			return
		}
	}
	if d.Sounds(e.Current().ShortName, on) == nil {
		a.to, a.on = d, on
	}
}

// watchAir is for the first moments, when people are waiting for every station.
func (a *App) watchAir() {
	t := time.NewTicker(watching)
	defer t.Stop()
	for time.Since(a.Started) < comesOn+5*time.Second {
		waiting := false
		for _, e := range a.Engines() {
			e.safely(e.tellAir)
			e.signMu.Lock()
			waiting = waiting || e.sign.to == nil
			e.signMu.Unlock()
		}
		if !waiting {
			return
		}
		select {
		case <-a.ctx.Done():
			return
		case <-t.C:
		}
	}
}

// engineOf finds a station by the first part of its addresses.
func (a *App) engineOf(short string) *Engine {
	for _, e := range a.Engines() {
		if e.Current().ShortName == short {
			return e
		}
	}
	return nil
}

// asks reads what a new listener wanted from the carrier, and whether they can have it. nil: they cannot.
func (a *App) asks(station uint, l carry.Listener, conn net.Conn) *stream.Guest {
	r, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(l.Asked)))
	if err != nil {
		return nil
	}
	from := conn.RemoteAddr()
	if from == nil { // they have left meanwhile
		return nil
	}
	r.RemoteAddr = from.String()
	g := stream.Guest{IP: a.ClientIP(r), Agent: r.UserAgent(), Tag: r.URL.Query().Get("tag"), Started: l.Since}
	if a.allowListener(station, g.IP, g.Agent) != nil {
		return nil
	}
	return &g
}

// longest is how long a listener can still stay. Zero: as long as they like.
func longest(x *model.Mount, since time.Time) time.Duration {
	if x == nil || x.MaxListenerHours <= 0 {
		return 0
	}
	return max(time.Until(since.Add(time.Duration(x.MaxListenerHours)*time.Hour)), time.Second)
}

// welcomeSpare looks after who was hearing the waiting music: nothing of theirs was prepared here, and they begin from now.
func (a *App) welcomeSpare(l carry.Listener, conn net.Conn) {
	e, m := a.engineOf(l.Station), a.Hub.Mount(l.Mount)
	if e == nil || m == nil || !e.onAirNow() {
		conn.Close()
		return
	}
	var g *stream.Guest
	if l.New {
		g = a.asks(e.id, l, conn)
	} else if g = new(stream.Guest); json.Unmarshal(l.Note, g) != nil {
		g = nil
	}
	if g == nil {
		conn.Close()
		return
	}
	go func() {
		defer guard.Catch("a listener who comes back", conn)
		e.Arouse(a.ctx, true)
		start := int64(0)
		if x := e.master(); x != nil {
			start = x.Until()
		}
		a.Hub.Adopt(m, *g, l, conn, stream.Return{Start: start, Since: time.Now(), Most: longest(e.Mount(strings.TrimPrefix(l.Mount, l.Station+"/")), g.Started), Joined: func() {}})
	}()
}

// WhileHere gives a channel of live updates an end, when this program is about to leave: the page opens it again by itself.
func (a *App) WhileHere(r *http.Request) (*http.Request, func()) {
	ctx, end := context.WithCancel(r.Context())
	stop := context.AfterFunc(a.ctx, end)
	return r.WithContext(ctx), func() { stop(); end() }
}

// tellPages tells the pages that are open. soon: an update is coming. now: it is here.
func (a *App) tellPages(state string) {
	for _, e := range a.Engines() {
		a.Bus.Publish(e.id, "away", map[string]string{"state": state}, true)
	}
}

const soonFile = "soon" // the new version leaves it for the one on air: see Prepare

// lookAhead tells who is in the control panel that an update is about to begin.
func (a *App) lookAhead() {
	if is := fresh(soonFile, 20*time.Second); a.soon.Swap(is) != is && is {
		a.tellPages("soon")
	}
}

const startsIn = 20 * time.Second

// WaitForAir holds who wants to listen in the moments after the start: the door is open before the stations are on air, and many
// players stop for good when they are told that there is nothing. The control panel waits less, or it would say that the station is off.
func (a *App) WaitForAir(r *http.Request, st *model.Station, most time.Duration) {
	if st == nil || !st.IsEnabled || a.Cfg.DisableEngines || time.Since(a.Started) > most || r.Method == http.MethodOptions || a.Passive() {
		return
	}
	for e := a.Engine(st.ID); !e.ready() && time.Since(a.Started) < most; {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// ready tells whether all that a station promises has a sound by now. While the carrier still goes on for it, it has one.
func (e *Engine) ready() bool {
	if !e.Status().Running {
		return false
	}
	return e.nap.Load() != nil || (e.away.Load() != nil || e.master() != nil) && (!e.Current().EnableHLS || e.hls.Load() != nil)
}
