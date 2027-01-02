package core

import (
	"cmp"
	"slices"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/schedule"
)

// The clock of the radio: a typical hour, drawn once and given to the hours of the week.

const (
	clockLate = 15 * time.Minute // after this a moment is lost: the news of half past are no good at ten to
	clockRoom = 12 * time.Minute // how far ahead a track is chosen by its length, to arrive on time
)

// clockHour is an hour that has a clock.
type clockHour struct {
	*model.Clock
	start time.Time
}

// hourOf gives the beginning of the hour. It goes back from the instant, because the time alone does not tell which of the
// two hours from two to three it is, when summer time ends.
func hourOf(t time.Time) time.Time {
	return t.Add(-time.Duration(t.Minute())*time.Minute - time.Duration(t.Second())*time.Second - time.Duration(t.Nanosecond()))
}

// clockAt finds the clock of the hour that holds an instant. When two of them ask for the same hour, the first one wins.
// An experiment puts another one in its place on its days.
func clockAt(clocks []*model.Clock, x *model.Swap, local time.Time) (clockHour, bool) {
	day := -1
	if x != nil && x.Kind == model.SwapClock {
		day = x.Day(local)
	}
	n := (schedule.Weekday(local)-1)*24 + local.Hour()
	for _, c := range clocks { // one that is there for a special period comes before those of every week
		if _, special := c.IsOn(local); special && slices.Contains(c.Hours, n) {
			return clockHour{c, hourOf(local)}, true
		}
	}
	for _, c := range clocks {
		on, _ := c.IsOn(local)
		if day >= 0 && x.A == 0 && c.ID == x.B {
			on = x.HasB(day)
		}
		if !on || !slices.Contains(c.Hours, n) {
			continue
		}
		if day >= 0 && c.ID == x.A && x.HasB(day) {
			if i := slices.IndexFunc(clocks, func(o *model.Clock) bool { return o.ID == x.B }); i >= 0 {
				c = clocks[i]
			}
		}
		return clockHour{c, hourOf(local)}, true
	}
	return clockHour{}, false
}

func (h clockHour) due(s model.ClockSlot) time.Time {
	return h.start.Add(time.Duration(s.At) * time.Minute)
}

// clockSlots tells which moment of the clock has come and is still to be played, and what goes on until the next one.
func (p *planner) clockSlots(at time.Time) (now, on *model.ClockSlot, due time.Time) {
	local := at.In(p.loc)
	used := map[int]bool{} // each play is good for one moment only
	for _, back := range []time.Duration{time.Hour, 0} {
		h, ok := clockAt(p.clocks, p.swap, local.Add(-back))
		if !ok {
			continue
		}
		for i := range h.Slots {
			s := &h.Slots[i]
			d := h.due(*s)
			if d.After(local) {
				break
			}
			if s.Count == 0 {
				if back == 0 {
					on = s
				}
				continue
			}
			if !p.answered(s, d, used) && local.Sub(d) < clockLate && now == nil {
				now, due = s, d
			}
		}
	}
	return now, on, due
}

// answered tells whether what a moment asks for has played, and takes those plays for it.
func (p *planner) answered(s *model.ClockSlot, due time.Time, used map[int]bool) bool {
	ids := p.both(s.PlaylistID)
	group := false
	if pl := p.playlist(s.PlaylistID); pl != nil && pl.Source == model.SourceGroup { // a lineup leaves the names of its playlists
		group = true
		for _, m := range pl.Members {
			ids = append(ids, p.both(m.PlaylistID)...)
		}
	}
	first := len(p.recent)
	for i, h := range p.recent {
		if h.At.Before(due.Add(-time.Second)) {
			first = i
			break
		}
	}
	n := 0
	for i := first - 1; i >= 0 && (n < s.Count || group); i-- {
		h := p.recent[i]
		if h.At.Sub(due) >= clockLate+clockRoom {
			break
		}
		if !used[i] && (s.Do == model.ClockAnnounce && h.Announce == s.AnnounceID || s.Do == model.ClockPlaylist && h.PlaylistID != 0 && slices.Contains(ids, h.PlaylistID)) {
			used[i] = true
			n++
		}
	}
	return n >= s.Count || group && n > 0
}

// both adds the other playlist of an experiment: on its days it plays in the place of the first.
func (p *planner) both(id uint) []uint {
	if x := p.swap; x != nil && x.Kind == model.SwapPlaylist && id == x.A {
		return []uint{x.A, x.B}
	}
	return []uint{id}
}

// playlist finds one that can play now, or who stands in for it.
func (p *planner) playlist(id uint) *model.Playlist {
	if x := p.swap; x != nil && x.Kind == model.SwapPlaylist && id == x.A && !slices.ContainsFunc(p.pls, func(x *model.Playlist) bool { return x.ID == id }) {
		id = x.B
	}
	if i := slices.IndexFunc(p.pls, func(x *model.Playlist) bool { return x.ID == id }); i >= 0 {
		return p.pls[i]
	}
	return nil
}

// clockSays tells whether an announcement has its moments in the clock of this hour: its own minute does not count there.
func (p *planner) clockSays(id uint, local time.Time) bool {
	h, ok := clockAt(p.clocks, p.swap, local)
	return ok && slices.ContainsFunc(h.Slots, func(s model.ClockSlot) bool { return s.Do == model.ClockAnnounce && s.AnnounceID == id })
}

// fromSlot plays what a slot of the clock asks for.
func (p *planner) fromSlot(s *model.ClockSlot, at time.Time) []pick {
	why := i18n.Note("clock_of_the_radio_at_minute", "minute", s.At)
	if s.Do == model.ClockAnnounce {
		for _, a := range p.announce {
			if a.ID == s.AnnounceID {
				return []pick{{Playlist: &model.Playlist{IsJingle: true}, Announce: a, Slot: s, Log: []string{why}}}
			}
		}
		return nil
	}
	pl := p.playlist(s.PlaylistID)
	if s.Do != model.ClockPlaylist || pl == nil || pl.Source == model.SourceRemote && pl.RemoteType != "playlist" {
		return nil
	}
	out := p.fromPlaylist(pl, at, 0)
	for i := range out {
		out[i].Slot = s
		out[i].Log = append([]string{i18n.Note("playlist_name_why", "name", pl.Name, "why", why)}, out[i].Log...)
	}
	return out
}

// room is the time left before something that starts on the dot. Zero: nothing near.
func (p *planner) room(at time.Time) time.Duration {
	local := at.In(p.loc)
	for _, ahead := range []time.Duration{0, time.Hour} {
		h, ok := clockAt(p.clocks, p.swap, hourOf(local).Add(ahead))
		if !ok {
			continue
		}
		for _, s := range h.Slots {
			if d := h.due(s).Sub(local); s.Sharp && d > 0 {
				if d > clockRoom {
					return 0
				}
				return d
			}
		}
	}
	return 0
}

// clockFirst tells whether a listener's request has to wait: a moment of the clock has come, or one on the dot would cut the song.
func (p *planner) clockFirst(length float64, at time.Time) bool {
	if now, _, _ := p.clockSlots(at); now != nil {
		return true
	}
	room := p.room(at).Seconds()
	return room > 0 && length > room+10 && length < clockRoom.Seconds()
}

// fits orders the tracks so that the one on air before a precise moment ends near it: close enough to fade, or early enough
// to leave room for another one. Among equals the order stays.
func fits(list []plItem, room time.Duration) []plItem {
	cost := func(it plItem) float64 {
		left := room.Seconds() - it.Length
		switch {
		case it.Length <= 0:
			return 500
		case left < -10:
			return 1000 - left
		case left < 25:
			return max(left, -left)
		case left < 120:
			return 200 + left
		}
		return 100
	}
	out := slices.Clone(list)
	slices.SortStableFunc(out, func(a, b plItem) int { return cmp.Compare(cost(a), cost(b)) })
	return out
}

// clocksNow are those of the station, kept in memory: the clock is looked at every second.
func (e *Engine) clocksNow() []*model.Clock {
	return e.clocks.get(planKept, func() (l []*model.Clock, err error) {
		return e.clocksIn(e.Seasons())
	})
}

func (e *Engine) clocksIn(seasons []model.Season) (l []*model.Clock, err error) {
	_, also := waking(seasons, time.Now())
	if x := e.swap(); x != nil && x.Kind == model.SwapClock { // the second clock of an experiment may be turned off
		also = append(also, x.B)
	}
	err = e.app.DB.Where("station_id = ? AND (is_enabled OR id IN ?)", e.id, also).Order("id").Find(&l).Error
	for _, c := range l {
		wearClock(c, seasons)
	}
	return l, err
}

// sharp finds the moment of the clock that has just come and does not wait for the end of the track. With e.mu held.
func (e *Engine) sharp(local time.Time) *model.ClockSlot {
	h, ok := clockAt(e.clocksNow(), e.swap(), local)
	if !ok {
		return nil
	}
	for i := range h.Slots {
		s := &h.Slots[i]
		if d := h.due(*s); s.Sharp && !local.Before(d) && local.Sub(d) < cutWithin && !e.struck.Equal(d) {
			e.struck = d
			return s
		}
	}
	return nil
}

// strike prepares what the clock wants on the dot. With e.mu held.
func (e *Engine) strike(s *model.ClockSlot, now time.Time) (first []*model.QueueItem, refresh bool) {
	if s.Do == model.ClockPlaylist {
		if pl := e.planner(e.playlists(), nil).playlist(s.PlaylistID); pl != nil {
			return e.interruption(pl, now)
		}
	}
	refresh = e.clearAuto(true)
	var a model.Announcement
	if s.Do == model.ClockAnnounce && e.app.DB.Where("station_id = ? AND is_enabled", e.id).First(&a, s.AnnounceID).Error == nil {
		q := announceItem(&a)
		q.Manual, q.Log = true, []string{i18n.Note("clock_of_the_radio_at_minute", "minute", s.At)}
		return []*model.QueueItem{q}, refresh
	}
	e.fill()
	return nil, refresh
}

func announceItem(a *model.Announcement) *model.QueueItem {
	return &model.QueueItem{AnnounceID: &a.ID, Title: a.Name, Duration: 8, IsJingle: true}
}
