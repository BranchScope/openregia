package core

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/schedule"
)

// Special periods: programming prepared now that begins on a date and goes away by itself. What is set up is never changed. Whoever reads the
// playlists, the clocks and the turns of the DJs gets them with the periods on top, for the moment they ask about: so the rehearsal and
// the calendar see the future, and there is nothing to put back when one is over.

const (
	seasonsMost = 60
	seasonLong  = 366 * 24 * time.Hour
)

// SeasonSpan gives the beginning and the end of a period.
func SeasonSpan(s *model.Season, loc *time.Location) (from, to time.Time, err error) {
	day := func(d string) time.Time {
		t, e := time.ParseInLocation("2006-01-02 15", d+" 12", loc)
		if e != nil {
			err = i18n.Err("choose_when_it_begins_and_when_it_ends")
		}
		return t
	}
	first, last := day(s.StartDate), day(s.EndDate)
	if err != nil {
		return from, to, err
	}
	if s.EndTime == 0 {
		last = last.AddDate(0, 0, 1)
	}
	from, to = schedule.At(first, s.StartTime), schedule.At(last, s.EndTime)
	switch {
	case !to.After(from):
		return from, to, i18n.Err("it_ends_before_it_begins")
	case to.Sub(from) > seasonLong+24*time.Hour:
		return from, to, i18n.Err("a_period_lasts_a_year_at_most")
	}
	return from, to, nil
}

// CheckSeason puts in order what somebody wrote, and takes away what is not there any more.
func (a *App) CheckSeason(st *model.Station, s *model.Season) error {
	if s.Name = strings.TrimSpace(s.Name); s.Name == "" || len([]rune(s.Name)) > 80 {
		return i18n.Err("give_the_period_a_name")
	}
	loc, err := time.LoadLocation(st.Timezone)
	if err != nil {
		loc = time.Local
	}
	for _, t := range []int{s.StartTime, s.EndTime} {
		if t < 0 || t/100 > 23 || t%100 > 59 {
			return i18n.Err("choose_when_it_begins_and_when_it_ends")
		}
	}
	if _, _, err := SeasonSpan(s, loc); err != nil {
		return err
	}
	var n int64
	if a.DB.Model(&model.Season{}).Where("station_id = ? AND id <> ?", st.ID, s.ID).Count(&n); n >= seasonsMost {
		return i18n.Err("too_many_items")
	}
	there := func(table any, also ...any) map[uint]bool {
		var ids []uint
		q := a.DB.Model(table).Where("station_id = ?", st.ID)
		if len(also) > 0 {
			q = q.Where(also[0], also[1:]...)
		}
		q.Pluck("id", &ids)
		m := map[uint]bool{}
		for _, id := range ids {
			m[id] = true
		}
		return m
	}
	pls, clocks, djs := there(&model.Playlist{}), there(&model.Clock{}), there(&model.Streamer{})
	music := there(&model.Playlist{}, "NOT is_jingle")
	s.Playlists = once(s.Playlists, pls, func(x model.SeasonPlaylist) uint { return x.PlaylistID })
	s.Clocks = once(s.Clocks, clocks, func(x model.SeasonClock) uint { return x.ClockID })
	s.DJs = once(s.DJs, djs, func(x model.SeasonDJ) uint { return x.StreamerID })
	if s.Quiet && !slices.ContainsFunc(s.Playlists, func(x model.SeasonPlaylist) bool { return x.On && music[x.PlaylistID] }) {
		return i18n.Err("turn_on_some_music_for_the_period")
	}
	for i := range s.Playlists {
		x := &s.Playlists[i]
		if x.Own = x.Own && x.On; !x.Own || x.Times == nil {
			x.Times = []model.ScheduleItem{}
		}
	}
	for i := range s.DJs {
		if x := &s.DJs[i]; !x.On || x.Times == nil {
			x.Times = []model.ScheduleItem{}
		}
	}
	return nil
}

func once[T any](l []T, there map[uint]bool, id func(T) uint) []T {
	seen, out := map[uint]bool{}, []T{}
	for _, x := range l {
		if k := id(x); there[k] && !seen[k] {
			seen[k] = true
			out = append(out, x)
		}
	}
	return out
}

// readSeasons are those of a station that are ready, the first to begin first.
func (a *App) readSeasons(station uint, loc *time.Location) (out []model.Season) {
	var l []model.Season
	a.DB.Where("station_id = ? AND is_enabled", station).Find(&l)
	for _, s := range l {
		var err error
		if s.From, s.To, err = SeasonSpan(&s, loc); err == nil {
			out = append(out, s)
		}
	}
	sortSeasons(out)
	return out
}

func sortSeasons(l []model.Season) {
	slices.SortStableFunc(l, func(a, b model.Season) int { return cmp.Or(a.From.Compare(b.From), cmp.Compare(a.ID, b.ID)) })
}

// Seasons are kept with the station: where there are none, nobody asks for them.
func (e *Engine) Seasons() []model.Season {
	if l := e.seasons.Load(); l != nil {
		return *l
	}
	return nil
}

// SeasonsAt are the periods that hold at a moment, the one that decides last.
func (e *Engine) SeasonsAt(at time.Time) (out []model.Season) {
	for _, s := range e.Seasons() {
		if !at.Before(s.From) && at.Before(s.To) {
			out = append(out, s)
		}
	}
	return out
}

// SeasonState tells where a period is: draft, coming, on, over.
func SeasonState(s *model.Season, now time.Time) string {
	switch {
	case !now.Before(s.To):
		return "over"
	case !s.IsEnabled:
		return "draft"
	case now.Before(s.From):
		return "coming"
	}
	return "on"
}

// waking are the playlists or the clocks that a period still to end turns on: they have to be read too, even when they are off.
func waking(l []model.Season, now time.Time) (pls, clocks []uint) {
	pls, clocks = []uint{0}, []uint{0}
	for _, s := range l {
		if !s.To.After(now) {
			continue
		}
		for _, x := range s.Playlists {
			if x.On {
				pls = append(pls, x.PlaylistID)
			}
		}
		for _, x := range s.Clocks {
			if x.On {
				clocks = append(clocks, x.ClockID)
			}
		}
	}
	return pls, clocks
}

// wearPlaylist gives a playlist what the periods say of it. Without any it stays as it is.
func wearPlaylist(p *model.Playlist, l []model.Season) {
	var spans []model.Span
	for _, s := range l {
		i := slices.IndexFunc(s.Playlists, func(x model.SeasonPlaylist) bool { return x.PlaylistID == p.ID })
		if i >= 0 {
			x := s.Playlists[i]
			spans = append(spans, model.Span{Season: s.ID, From: s.From, To: s.To, On: x.On, Own: x.On && x.Own, Times: x.Times})
		} else if s.Quiet && !p.IsJingle && !onDates(p) {
			spans = append(spans, model.Span{Season: s.ID, From: s.From, To: s.To})
		}
	}
	if spans != nil {
		p.Worn = &model.Worn{On: p.IsEnabled, Times: p.Schedule, Spans: spans}
	}
}

// spent are the playlists of serials and of shows in pieces that have nothing to play now. They are turned off and have no times:
// a period that keeps them on air would send them at any hour, until it ends.
func (e *Engine) spent() (ids []uint) {
	e.app.DB.Raw(`SELECT playlist_id FROM serials WHERE station_id = ? AND playlist_id IS NOT NULL AND (NOT is_on OR state <> 'ready')
		UNION SELECT playlist_id FROM prepared_shows WHERE station_id = ? AND playlist_id IS NOT NULL AND (air_at IS NULL OR media_id IS NULL)`, e.id, e.id).Scan(&ids)
	return
}

// onDates tells whether a playlist is only for single days somebody chose, as a show recorded in pieces is: that is not the usual music.
func onDates(p *model.Playlist) bool {
	return len(p.Schedule) > 0 && !slices.ContainsFunc(p.Schedule, func(t model.ScheduleItem) bool { return t.StartDate == "" || t.StartDate != t.EndDate })
}

func wearClock(c *model.Clock, l []model.Season) {
	var spans []model.Span
	for _, s := range l {
		if i := slices.IndexFunc(s.Clocks, func(x model.SeasonClock) bool { return x.ClockID == c.ID }); i >= 0 {
			spans = append(spans, model.Span{Season: s.ID, From: s.From, To: s.To, On: s.Clocks[i].On})
		}
	}
	if spans != nil {
		c.Worn = &model.Worn{On: c.IsEnabled, Spans: spans}
	}
}

// wornDJ is what the periods say of the turns of a DJ. nil: nothing.
func wornDJ(d *model.Streamer, l []model.Season) *model.Worn {
	var spans []model.Span
	for _, s := range l {
		if i := slices.IndexFunc(s.DJs, func(x model.SeasonDJ) bool { return x.StreamerID == d.ID }); i >= 0 {
			// The night of an event is not a turn of the week: it stays where it is.
			times := slices.Clone(s.DJs[i].Times)
			for _, t := range d.Schedule {
				if t.EventID != nil {
					times = append(times, t)
				}
			}
			spans = append(spans, model.Span{Season: s.ID, From: s.From, To: s.To, On: true, Own: true, Times: times})
		}
	}
	if spans == nil {
		return nil
	}
	return &model.Worn{On: true, Times: d.Schedule, Spans: spans}
}

// dressed makes the playlists what they are at a moment, and leaves out those that are off.
func dressed(pls []*model.Playlist, at time.Time) []*model.Playlist {
	if !slices.ContainsFunc(pls, func(p *model.Playlist) bool { return p.Worn != nil }) {
		return pls
	}
	out := make([]*model.Playlist, 0, len(pls))
	for _, p := range pls {
		if p.Dress(at); p.IsEnabled || p.Worn == nil {
			out = append(out, p)
		}
	}
	return out
}

// SeasonSlot is a time of something, with what the periods make of it.
type SeasonSlot struct {
	schedule.Slot
	On bool // otherwise it is off as usual
	By uint // the period that gave it these times. 0: the usual ones
}

// slotsBetween lists the times that touch a stretch. One that a period begins or ends in the middle of is as long as it will really be.
func slotsBetween(on bool, times []model.ScheduleItem, w *model.Worn, from, to time.Time) (out []SeasonSlot) {
	add := func(l model.Look, a, b time.Time) {
		by := uint(0)
		if l.TimeBy >= 0 {
			by = w.Spans[l.TimeBy].Season
		}
		for _, s := range schedule.Between(l.Times, a, b) {
			if s.Point && (s.Start.Before(a) && !a.Equal(from) || !s.Start.Before(b) && !b.Equal(to)) {
				continue
			}
			if !a.Equal(from) && s.Start.Before(a) {
				s.Start = a
			}
			if !b.Equal(to) && s.End.After(b) && !s.Point {
				s.End = b
			}
			out = append(out, SeasonSlot{s, l.On, by})
		}
	}
	if w == nil {
		add(model.Look{On: on, Times: times, TimeBy: -1}, from, to)
		return out
	}
	edges := []time.Time{from, to}
	for _, s := range w.Spans {
		for _, t := range []time.Time{s.From, s.To} {
			if t = t.In(from.Location()); t.After(from) && t.Before(to) {
				edges = append(edges, t)
			}
		}
	}
	slices.SortFunc(edges, time.Time.Compare)
	begin, look := from, w.At(from)
	for _, t := range edges[1:] {
		next := w.At(t)
		if t.Equal(to) || next.On != look.On || next.TimeBy != look.TimeBy || !look.On && (next.By < 0) != (look.By < 0) {
			if look.On || look.By < 0 { // what a period turns off is not there
				add(look, begin, t)
			}
			begin, look = t, next
		}
	}
	slices.SortStableFunc(out, func(a, b SeasonSlot) int { return a.Start.Compare(b.Start) })
	return out
}

// PlaylistSlots are the times of a playlist. Before asking, its station has to have put the periods on it: see Wear.
func PlaylistSlots(p *model.Playlist, from, to time.Time) []SeasonSlot {
	if p.Worn != nil {
		return slotsBetween(false, nil, p.Worn, from, to)
	}
	return slotsBetween(p.IsEnabled, p.Schedule, nil, from, to)
}

// DJSlots are the turns of a DJ between two moments.
func DJSlots(d *model.Streamer, l []model.Season, from, to time.Time) []schedule.Slot {
	w := wornDJ(d, l)
	if w == nil {
		return schedule.Between(d.Schedule, from, to)
	}
	return onlyOn(slotsBetween(true, nil, w, from, to))
}

// lookOf is what a playlist is at a moment, without making it so.
func lookOf(p *model.Playlist, at time.Time) (on bool, times []model.ScheduleItem) {
	if p.Worn == nil {
		return p.IsEnabled, p.Schedule
	}
	l := p.Worn.At(at)
	return l.On, l.Times
}

// onTimes are the stretches in which a playlist can play, as the periods want it. One without times can always play while it is on.
func onTimes(p *model.Playlist, from, to time.Time) (out []schedule.Slot) {
	for a := from; a.Before(to); {
		b := to
		if p.Worn != nil {
			for _, s := range p.Worn.Spans {
				for _, t := range []time.Time{s.From, s.To} {
					if t.After(a) && t.Before(b) {
						b = t.In(from.Location())
					}
				}
			}
		}
		if on, times := lookOf(p, a); on && len(times) == 0 {
			out = append(out, schedule.Slot{Start: a, End: b})
		} else if on {
			for _, s := range schedule.Between(times, a, b) {
				if s.Start.Before(a) {
					s.Start = a
				}
				if s.End.After(b) {
					s.End = b
				}
				out = append(out, s)
			}
		}
		a = b
	}
	return out
}

// onlyOn leaves those when it really plays.
func onlyOn(l []SeasonSlot) (out []schedule.Slot) {
	for _, s := range l {
		if s.On {
			out = append(out, s.Slot)
		}
	}
	return out
}

// Wear puts the periods on the playlists of this station.
func (e *Engine) Wear(pls []*model.Playlist) {
	if l := e.Seasons(); len(l) > 0 {
		for _, p := range pls {
			wearPlaylist(p, l)
		}
	}
}

// listSlots are the times when some playlists play.
func (e *Engine) listSlots(ids []uint, from, to time.Time) (out []schedule.Slot) {
	if len(ids) == 0 {
		return nil
	}
	q := e.app.DB.Preload("Schedule").Where("station_id = ? AND id IN ?", e.id, ids).Order("id")
	l := e.Seasons()
	if len(l) == 0 {
		q = q.Where("is_enabled")
	}
	var pls []*model.Playlist
	q.Find(&pls)
	for _, p := range pls {
		wearPlaylist(p, l)
		out = append(out, onlyOn(PlaylistSlots(p, from, to))...)
	}
	return out
}

// Look is the page of the station now: the theme of a period takes the place of the usual one.
func (e *Engine) PageLook(b model.Branding) model.Branding {
	for _, s := range e.SeasonsAt(time.Now()) {
		if s.Theme == "classic" {
			b.Theme = ""
		} else if s.Theme != "" {
			b.Theme = s.Theme
		}
	}
	return b
}

// SeasonNow is a period that holds now, and what it touches.
type SeasonNow struct {
	ID    uint      `json:"id"`
	Name  string    `json:"name"`
	Color string    `json:"color"`
	To    time.Time `json:"to"`
	Parts []string  `json:"parts"`
}

func (e *Engine) SeasonsNow() []SeasonNow {
	out := []SeasonNow{}
	for _, s := range e.SeasonsAt(time.Now()) {
		if s.Show != 0 {
			continue
		}
		x := SeasonNow{s.ID, s.Name, s.Color, s.To, []string{}}
		for part, on := range map[string]bool{"playlists": len(s.Playlists) > 0 || s.Quiet, "clocks": len(s.Clocks) > 0, "djs": len(s.DJs) > 0, "theme": s.Theme != ""} {
			if on {
				x.Parts = append(x.Parts, part)
			}
		}
		slices.Sort(x.Parts)
		out = append(out, x)
	}
	return out
}

// SeasonsChanged is called when somebody touches them.
func (e *Engine) SeasonsChanged() {
	e.Reload()
	e.MarkDirty()
	e.tendSeasons(time.Now())
}

// tendSeasons tells who begins and who ends. What is on air changes by itself: see moment.
func (a *App) tendSeasons() {
	for _, e := range a.Engines() {
		if now := time.Now(); slices.ContainsFunc(e.Seasons(), func(s model.Season) bool { return s.To.After(now) || s.Told == "on" }) {
			e.tendSeasons(now)
		}
	}
}

func (e *Engine) tendSeasons(now time.Time) {
	e.seasonMu.Lock()
	defer e.seasonMu.Unlock()
	if len(e.showBreaks()) > 0 { // the times of a show may have changed meanwhile
		e.readPeriods()
	}
	e.markPlaylists(now)
	e.app.DB.Model(&model.Season{}).Where("station_id = ? AND NOT is_enabled AND told = 'on'", e.id).Update("told", "")
	news := false
	for _, s := range e.Seasons() {
		if s.Show != 0 {
			continue
		}
		state := SeasonState(&s, now)
		if state == "coming" {
			state = ""
		}
		if state == s.Told {
			continue
		}
		// One that was over before anybody noticed, or whose dates were moved, has nothing to tell.
		tell := state == "on" && s.Told == "" || state == "over" && s.Told == "on"
		if e.app.DB.Model(&model.Season{}).Where("id = ? AND told = ?", s.ID, s.Told).UpdateColumn("told", state).RowsAffected == 0 {
			continue
		}
		news = true
		if !tell || now.Sub(s.To) > 24*time.Hour {
			continue
		}
		what, text := i18n.Key("period_name_began"), i18n.Key("period_name_began_on_station")
		if state == "over" {
			what, text = i18n.Key("period_name_is_over"), i18n.Key("period_name_is_over_on_station")
		}
		e.app.Audit(nil, "update", "period_of_programming", utoa(s.ID), i18n.Note(what, "name", s.Name), e.id, nil)
		station := e.st.Load().Name
		e.app.Tell(e.id, "reports", func(lang string) string {
			return "📅 " + i18n.T(lang, text, "name", s.Name, "station", station)
		})
	}
	if news {
		e.readPeriods()
		e.app.Bus.Publish(e.id, "page", nil, true)
		e.app.Bus.Publish(e.id, "seasons", nil, false)
	}
}

// markPlaylists writes what the periods say now, for the queries that look for the music people can ask for.
func (e *Engine) markPlaylists(now time.Time) {
	var pls []*model.Playlist
	if e.app.DB.Preload("Schedule").Select("id", "is_enabled", "is_jingle", "season_on").Where("station_id = ?", e.id).Find(&pls).Error != nil {
		return
	}
	spent := e.spent()
	for _, p := range pls {
		var on *bool
		if p.IsEnabled || !slices.Contains(spent, p.ID) {
			wearPlaylist(p, e.Seasons())
		}
		if p.Worn != nil {
			if l := p.Worn.At(now); l.By >= 0 {
				on = &l.On
			}
		}
		if (on == nil) != (p.SeasonOn == nil) || on != nil && *on != *p.SeasonOn {
			e.app.DB.Model(&model.Playlist{}).Where("id = ?", p.ID).UpdateColumn("season_on", on)
		}
	}
}
