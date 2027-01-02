package core

import (
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/schedule"
)

// What the schedule wants, second by second.

// moment is what the schedule says about this second.
type moment struct {
	slots string           // the time slots that are on, to notice when one starts or ends
	cut   *model.Playlist  // its time has just come, and it does not wait for the end of the track
	relay *model.Playlist  // a stream from outside, which takes the place of the music
	slot  *model.ClockSlot // a moment of the clock that comes on the dot
}

const (
	planKept   = time.Minute            // how long the playlists stay in memory when nobody touches them
	planSettle = 700 * time.Millisecond // changes often come together: the queue is made again once
	cutWithin  = 30 * time.Second       // a playlist that interrupts is not late when the station comes back a little after
)

// MarkDirty signals that playlists or times have changed: the queue will be recalculated.
func (e *Engine) MarkDirty() {
	e.plan.forget()
	e.clocks.forget()
	e.joints.forget()
	e.mu.Lock()
	e.dirtyAt = time.Now()
	e.mu.Unlock()
}

// moment looks at the playlists. With e.mu held.
func (e *Engine) moment(now time.Time) (m moment) {
	local := now.In(e.Loc())
	var on []string
	hours := false // the relay has hours of its own: it wins over one that is always on
	for _, pl := range todays(e.plan.get(planKept, e.readPlaylists), e.swap(), local) {
		_, slot, active := schedule.Current(pl.Schedule, local)
		if active {
			on = append(on, fmt.Sprintf("%d@%d", pl.ID, slot.Start.Unix()))
		}
		always := len(pl.Schedule) == 0
		if pl.Source == model.SourceRemote && pl.RemoteType != "playlist" {
			if (active || always) && (m.relay == nil || !always && !hours || always != hours && pl.Weight > m.relay.Weight) {
				m.relay, hours = pl, !always
			}
			continue
		}
		if !pl.Interrupt {
			continue
		}
		var start time.Time
		switch {
		case pl.Type == model.PlaylistPerHour && (active || always):
			start = hourOf(local).Add(time.Duration(pl.PerHourMinute) * time.Minute)
		case pl.Type == model.PlaylistDefault && active:
			start = slot.Start
		}
		if !start.IsZero() && !local.Before(start) && local.Sub(start) < cutWithin && !e.fired[pl.ID].Equal(start) {
			e.fired[pl.ID] = start
			m.cut = pl
		}
	}
	if h, ok := clockAt(e.clocksNow(), e.swap(), local); ok {
		on = append(on, fmt.Sprintf("clock %d@%d", h.ID, h.start.Unix()))
		if m.cut == nil && m.relay == nil {
			m.slot = e.sharp(local)
		}
	}
	for _, s := range e.SeasonsAt(now) { // what was prepared for after it has to be chosen again
		on = append(on, fmt.Sprintf("period %d %d", s.ID, s.Show))
	}
	on = append(on, e.coverKeys(now)...)
	if x := e.swap(); x != nil { // at midnight the other one takes its place
		on = append(on, fmt.Sprintf("day %d", x.Day(local)))
	}
	sort.Strings(on)
	m.slots = strings.Join(on, ",") + " " // never empty: empty means that nobody has looked yet
	return m
}

// tick runs every second.
func (e *Engine) tick() {
	e.turnPiece(time.Now())
	var (
		first                  []*model.QueueItem
		from, to               uint // the relay on air before, and now
		refresh, live, changed bool
	)
	e.locked(func() {
		now := time.Now()
		if !e.dirtyAt.IsZero() && now.Sub(e.dirtyAt) > planSettle {
			e.dirtyAt, changed = time.Time{}, true
			e.plan.forget()
			e.clocks.forget() // somebody may have looked while the change was being written
		}
		m := e.moment(now)
		changed = changed || e.schedKey != "" && m.slots != e.schedKey
		e.schedKey = m.slots
		if m.relay != nil {
			to = m.relay.ID
		}
		from, e.remoteOn = e.remoteOn, to
		switch {
		case m.cut != nil:
			first, refresh = e.interruption(m.cut, now)
		case m.slot != nil:
			first, refresh = e.strike(m.slot, now)
		case changed:
			refresh = e.recalc(false)
		}
		live = e.isLive()
	})
	if from != to && !e.switchRemote(from, to) { // the audio engine is still starting: in a second again
		e.locked(func() {
			if e.remoteOn == to {
				e.remoteOn = from
			}
		})
	}
	if len(first) > 0 {
		if err := e.PlayFirst(first, !live && to == 0 && e.SharedOn() == nil); err != nil {
			slog.Warn("interruption failed", "station", e.id, "err", err)
		}
	} else if refresh {
		_, _ = e.command("openregia.refresh")
	}
	if changed {
		go e.safely(e.lookAhead)
	}
	if changed || len(first) > 0 {
		e.publish()
		e.app.Bus.Publish(e.id, "queue", nil, false)
	}
}

// interruption chooses what a playlist plays when it cuts in. With e.mu held.
func (e *Engine) interruption(pl *model.Playlist, now time.Time) (first []*model.QueueItem, refresh bool) {
	// The queue prepared in advance may already hold the tracks of this time slot: give them back first.
	refresh = e.clearAuto(true)
	p := e.planner(e.playlists(), e.rows())
	for _, k := range p.fromPlaylist(pl, now, 0) {
		var m model.Media
		if k.Item.MediaID == 0 || e.turnMedia(k.Item.MediaID, now, &m) != nil {
			continue
		}
		q := e.itemFor(&m, k.Playlist)
		q.Manual, q.Log = true, []string{i18n.Note("playlist_name_why", "name", pl.Name, "why", i18n.Note("interrupts_the_current_track"))}
		e.app.DB.Model(&model.PlaylistMedia{}).Where("id = ?", k.Item.RowID).Update("pending", false)
		first = append(first, q)
	}
	if len(first) == 0 {
		e.fill()
	}
	return first, refresh
}

// recalc generates the automatic choices again. The track already handed to Liquidsoap is
// withdrawn only if there is time to prepare another one. With e.mu held.
func (e *Engine) recalc(force bool) (refresh bool) {
	left := time.Until(e.currentEnd()) - e.overlap()
	recalled := e.clearAuto(force || left > 10*time.Second)
	e.fill()
	return recalled
}

// switchRemote goes from a relay to another one, or to the music. false: nobody was there to take the order.
func (e *Engine) switchRemote(from, to uint) bool {
	if to != 0 {
		if _, err := e.command(fmt.Sprintf("openregia.remote_%d_on", to)); err != nil {
			return false
		}
	}
	if from == 0 {
		return true
	}
	// The AutoDJ was stopped halfway through an old track: it starts again from one chosen now.
	e.locked(func() { e.recalc(true) })
	_, _ = e.command("openregia.refresh")
	e.waitPrepared()
	_, _ = e.command("openregia.skip")
	time.Sleep(300 * time.Millisecond)
	_, _ = e.command(fmt.Sprintf("openregia.remote_%d_off", from))
	return true
}
