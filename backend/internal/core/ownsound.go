package core

import (
	"math"
	"strconv"
	"strings"

	"openregia/internal/liq"
	"openregia/internal/model"
	"openregia/internal/stream"
)

// The sounds set by ear: that of the station, and those of the addresses that have one of their own. See liq/ear.go and stream/own.go.

// syncOwns prepares the sounds of the addresses that are encoded here. Each is made only while somebody listens.
func (e *Engine) syncOwns(st *model.Station, mounts []model.Mount) {
	was, now := e.owns.Load(), map[string]*stream.Own{}
	for _, o := range liq.Owns(st, mounts) {
		if !o.Rests {
			continue
		}
		if was != nil && (*was)[o.ID] != nil {
			now[o.ID] = (*was)[o.ID]
			continue
		}
		ask := func(what string) (string, error) { return e.command("openregia.own_" + o.ID + "_" + what) }
		now[o.ID] = &stream.Own{Name: o.ID,
			On:  func() bool { s, err := ask("on"); return err == nil && strings.Contains(s, "OK") },
			Off: func() { _, _ = ask("off") },
			After: func() (int64, bool) {
				s, err := ask("at")
				v, bad := strconv.ParseFloat(strings.TrimSpace(s), 64)
				return int64(math.Round(v * float64(e.hz().Num()))), err == nil && bad == nil
			}}
	}
	e.owns.Store(&now)
}

// own is the sound of an address, or nil: that of the station.
func (e *Engine) own(id string) *stream.Own {
	if l := e.owns.Load(); l != nil {
		return (*l)[id]
	}
	return nil
}

func mountID(m *model.Mount) string { return strconv.FormatUint(uint64(m.ID), 10) }

// ears are the commands that give Liquidsoap the numbers of the sounds, as they are saved.
func (e *Engine) ears() map[string]string {
	st, out := e.Current(), map[string]string{}
	b := &st.Broadcast
	if b.Processing == "ear" {
		out[liq.EarStation] = liq.EarCommand(liq.EarStation, b.Ear, b)
	}
	for _, o := range liq.Owns(st, e.Mounts()) {
		if !o.Plain {
			out[o.ID] = liq.EarCommand(o.ID, o.Ear, b)
		}
	}
	return out
}

// tellEars gives Liquidsoap the numbers that have changed: they are heard at once, and it does not have to start again.
func (e *Engine) tellEars() {
	e.earMu.Lock()
	defer e.earMu.Unlock()
	changed := false
	for id, c := range e.ears() {
		if e.told == nil || e.told[id] == c { // it is not on yet, or knows
			continue
		}
		if s, err := e.command(c); err != nil { // in a moment
			return
		} else if strings.Contains(s, "OK") || strings.Contains(s, "NO") { // it does not have this sound yet: it will when it starts again
			e.told[id], changed = c, true
		}
	}
	if changed { // the ads for each area are made in advance, with these numbers
		go e.safely(e.readyLocal)
	}
}
