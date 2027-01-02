package core

import (
	"cmp"
	"slices"
	"sync"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/schedule"
)

// The seasons of a show: its episodes have a number, and between a season and the next one the show is on a break. A break lies on top of
// the usual programming just as a special period does (see season.go): it reads the same way, and there is nothing to put back when it is
// over. People never read "season" for a special period, nor the other way around.

const (
	showSeasonsMost = 100
	shortestEpisode = 5 * time.Minute // a live shorter than this was a test
	sameEpisode     = 3 * time.Hour   // coming back within this is still the same episode
)

// showBreak is a show that is not there from a moment to another.
type showBreak struct {
	Show     uint
	Name     string
	From, To time.Time
	Never    bool      // it has never begun
	Back     time.Time // the first day of the next season. Zero: to be decided
	Season   int
	Filler   uint // the playlist that plays at its times
	Times    []model.ScheduleItem
}

// CheckShowSeasons puts the seasons of a show in order, and says what is wrong with them.
func CheckShowSeasons(l []model.ShowSeason) ([]model.ShowSeason, error) {
	if len(l) > showSeasonsMost {
		return nil, i18n.Err("too_many_items")
	}
	out := slices.Clone(l)
	seen := map[int]bool{}
	for i := range out {
		s := &out[i]
		if _, err := time.Parse(time.DateOnly, s.From); err != nil {
			return nil, i18n.Err("say_when_each_season_begins")
		}
		if _, err := time.Parse(time.DateOnly, s.To); err != nil && s.To != "" || s.To != "" && s.To < s.From {
			return nil, i18n.Err("season_n_ends_before_it_begins", "n", s.Number)
		}
		if s.Number < 1 || s.Number > 9999 || seen[s.Number] {
			return nil, i18n.Err("each_season_has_its_own_number")
		}
		seen[s.Number], s.First = true, min(max(s.First, 1), 99999)
	}
	slices.SortFunc(out, func(a, b model.ShowSeason) int { return cmp.Compare(a.From, b.From) })
	for i := 1; i < len(out); i++ {
		if out[i-1].To == "" {
			out[i-1].To = dayBefore(out[i].From) // it lasts until the next one, without a break
		}
		if out[i].From <= out[i-1].To {
			return nil, i18n.Err("seasons_a_and_b_overlap", "a", out[i-1].Number, "b", out[i].Number)
		}
	}
	return out, nil
}

func dayBefore(d string) string {
	t, _ := time.Parse(time.DateOnly, d)
	return t.AddDate(0, 0, -1).Format(time.DateOnly)
}

// breaksOf works out when a show is not there. A time that goes past midnight is never cut in half.
func breaksOf(sh *model.Show, times []model.ScheduleItem, loc *time.Location) (out []showBreak) {
	day := func(d string, more int) time.Time {
		t, _ := time.ParseInLocation("2006-01-02 15", d+" 12", loc)
		at := schedule.At(t.AddDate(0, 0, more), 0)
		for _, s := range schedule.Between(times, at, at.Add(time.Second)) {
			if !s.Point && s.Start.Before(at) && s.End.After(at) {
				at = s.End
			}
		}
		return at
	}
	b := showBreak{Show: sh.ID, Name: sh.Name, Filler: sh.BreakPlaylist, Times: times, Never: true}
	for _, s := range sh.Seasons {
		b.To, b.Season = day(s.From, 0), s.Number
		t, _ := time.ParseInLocation("2006-01-02 15", s.From+" 12", loc)
		if b.Back = schedule.At(t, 0); b.To.After(b.From) {
			out = append(out, b)
		}
		if b.Never = false; s.To == "" {
			return out
		}
		b.From = day(s.To, 1)
	}
	if len(sh.Seasons) > 0 {
		b.Back, b.Season, b.To = time.Time{}, 0, b.From.AddDate(50, 0, 0)
		out = append(out, b)
	}
	return out
}

// readBreaks gives the breaks of the shows, and what they turn off. A playlist or a DJ that also belongs to a show that goes on stays.
func (a *App) readBreaks(station uint, loc *time.Location) (breaks []showBreak, off []model.Season) {
	var shows []model.Show
	a.DB.Where("station_id = ? AND coalesce(seasons, 'null') NOT IN ('null', '[]')", station).Order("id").Find(&shows)
	if len(shows) == 0 {
		return nil, nil
	}
	var all []model.Show
	a.DB.Select("id", "playlists", "streamers").Where("station_id = ?", station).Find(&all)
	var pls []model.Playlist
	var djs []model.Streamer
	a.DB.Preload("Schedule").Where("station_id = ? AND is_enabled", station).Find(&pls)
	a.DB.Preload("Schedule", "event_id IS NULL").Where("station_id = ? AND is_active", station).Find(&djs)
	type stop struct {
		showBreak
		sh *model.Show
	}
	var stops []stop
	for i := range shows {
		sh := &shows[i]
		var times []model.ScheduleItem
		for _, p := range pls {
			if slices.Contains(sh.Playlists, p.ID) {
				times = append(times, p.Schedule...)
			}
		}
		for _, d := range djs {
			if slices.Contains(sh.Streamers, d.ID) {
				times = append(times, d.Schedule...)
			}
		}
		for _, b := range breaksOf(sh, times, loc) {
			stops, breaks = append(stops, stop{b, sh}), append(breaks, b)
		}
	}
	// busy tells whether another show needs it while this one is on a break.
	busy := func(s stop, has func(*model.Show) bool) bool {
		return slices.ContainsFunc(all, func(o model.Show) bool {
			return o.ID != s.Show && has(&o) && !slices.ContainsFunc(stops, func(x stop) bool { return x.Show == o.ID && x.From.Before(s.To) && s.From.Before(x.To) })
		})
	}
	for _, s := range stops {
		x := model.Season{Show: s.Show, Name: s.Name, From: s.From, To: s.To}
		for _, id := range s.sh.Playlists {
			if !busy(s, func(o *model.Show) bool { return slices.Contains(o.Playlists, id) }) {
				x.Playlists = append(x.Playlists, model.SeasonPlaylist{PlaylistID: id})
			}
		}
		for _, id := range s.sh.Streamers {
			if !busy(s, func(o *model.Show) bool { return slices.Contains(o.Streamers, id) }) {
				x.DJs = append(x.DJs, model.SeasonDJ{StreamerID: id})
			}
		}
		off = append(off, x)
	}
	return breaks, off
}

// readPeriods keeps in memory everything that lies on top of the usual programming.
func (e *Engine) readPeriods() {
	l := e.app.readSeasons(e.id, e.Loc())
	breaks, off := e.app.readBreaks(e.id, e.Loc())
	l = append(l, off...)
	sortSeasons(l)
	e.breaks.Store(&breaks)
	e.seasons.Store(&l)
}

func (e *Engine) showBreaks() []showBreak {
	if l := e.breaks.Load(); l != nil {
		return *l
	}
	return nil
}

// ShowBreak tells whether a show is on a break, and when it comes back.
func (e *Engine) ShowBreak(id uint, now time.Time) *model.ShowBreak {
	for _, b := range e.showBreaks() {
		if b.Show != id || now.Before(b.From) || !now.Before(b.To) {
			continue
		}
		out := &model.ShowBreak{Season: b.Season}
		if !b.Never {
			out.From = &b.From
		}
		if !b.Back.IsZero() {
			out.Back = &b.Back
			if l := timesIn(b.Times, b.To, b.To.AddDate(0, 0, 14)); len(l) > 0 {
				out.Back, out.Timed = &l[0].Start, true
			}
		}
		return out
	}
	return nil
}

func timesIn(l []model.ScheduleItem, from, to time.Time) (out []schedule.Slot) {
	for _, s := range schedule.Between(l, from, to) {
		if !s.Point && !s.Start.Before(from) {
			out = append(out, s)
		}
	}
	return out
}

// BreakSlot is a time that a show would have had.
type BreakSlot struct {
	Show       uint
	Name       string
	Start, End time.Time
	Back       *time.Time
}

func (e *Engine) BreakSlots(from, to time.Time) (out []BreakSlot) {
	for _, b := range e.showBreaks() {
		if !b.From.Before(to) || !b.To.After(from) {
			continue
		}
		var back *time.Time
		if !b.Back.IsZero() {
			back = &b.Back
		}
		for _, s := range timesIn(b.Times, b.From, b.To) {
			if s.End.After(from) && s.Start.Before(to) {
				out = append(out, BreakSlot{b.Show, b.Name, s.Start, s.End, back})
			}
			if !s.Start.Before(to) {
				break
			}
		}
	}
	return out
}

// ---------------------------------------------------------------- what plays instead

// cover is a playlist that takes the place of somebody who is not there.
type cover struct {
	pl  *model.Playlist
	on  func(at time.Time) (since time.Time, ok bool)
	why string
}

// coverIDs are the playlists that cover somebody now or later.
func (e *Engine) coverIDs() (ids []uint) {
	for _, b := range e.showBreaks() {
		if b.Filler != 0 && b.To.After(time.Now()) {
			ids = append(ids, b.Filler)
		}
	}
	if r := e.planB.run.Load(); r != nil && r.PlaylistID != 0 {
		ids = append(ids, r.PlaylistID)
	}
	return ids
}

// covers are read with the playlists of the station. Without any, nothing is asked to the database.
func (e *Engine) covers(pls []*model.Playlist) (out []cover) {
	ids := e.coverIDs()
	if len(ids) == 0 {
		return nil
	}
	find := map[uint]*model.Playlist{}
	for _, p := range pls {
		find[p.ID] = p
	}
	if ids = slices.DeleteFunc(ids, func(id uint) bool { return find[id] != nil }); len(ids) > 0 { // one that is off the rest of the time
		var more []*model.Playlist
		e.app.DB.Preload("Schedule").Where("station_id = ? AND id IN ?", e.id, ids).Find(&more)
		for _, p := range more {
			find[p.ID] = p
		}
	}
	if r := e.planB.run.Load(); r != nil && find[r.PlaylistID] != nil {
		out = append(out, cover{find[r.PlaylistID], func(at time.Time) (time.Time, bool) { return r.StartedAt, !at.Before(r.StartedAt) && at.Before(r.End) }, i18n.Note("the_host_is_not_there")})
	}
	for _, b := range e.showBreaks() {
		if pl := find[b.Filler]; pl != nil && b.Filler != 0 {
			out = append(out, cover{pl, b.at, i18n.Note("in_place_of_name_which_is_on_a_break", "name", b.Name)})
		}
	}
	return out
}

// at tells whether it would have been on air.
func (b *showBreak) at(at time.Time) (time.Time, bool) {
	if at.Before(b.From) || !at.Before(b.To) {
		return time.Time{}, false
	}
	_, o, ok := schedule.Current(b.Times, at.In(b.From.Location()))
	return o.Start, ok && !o.Point
}

// covered is the turn of a playlist that stands in for somebody.
func (p *planner) covered(at time.Time) []pick {
	for _, c := range p.covers {
		if _, ok := c.on(at); !ok {
			continue
		}
		if out := p.fromPlaylist(c.pl, at, 0); len(out) > 0 {
			for i := range out {
				out[i].Log = append([]string{i18n.Note("playlist_name_why", "name", c.pl.Name, "why", c.why)}, out[i].Log...)
			}
			return out
		}
	}
	return nil
}

// coverKeys say who is being covered now: when it changes, the queue is made again.
func (e *Engine) coverKeys(now time.Time) (out []string) {
	if r := e.planB.run.Load(); r != nil && r.PlaylistID != 0 {
		out = append(out, "plan "+utoa(r.ID))
	}
	for _, b := range e.showBreaks() {
		if b.Filler == 0 {
			continue
		}
		if since, ok := b.at(now); ok {
			out = append(out, "cover "+utoa(b.Show)+"@"+since.Format(time.RFC3339))
		}
	}
	return out
}

// ---------------------------------------------------------------- it starts again

// tellReturns tells who follows a show that it starts again: in the morning of that day, or the evening before when it is a morning show.
func (a *App) tellReturns() {
	for _, e := range a.Engines() {
		for _, b := range e.showBreaks() {
			if now := time.Now(); !b.Back.IsZero() && now.After(b.Back.AddDate(0, 0, -1)) && now.Before(b.Back.AddDate(0, 0, 7)) {
				a.tellReturn(e, &b, now)
			}
		}
	}
}

// returnTold gives the first time after a break, and when to talk about it.
func returnTold(b *showBreak) (first, tell time.Time) {
	day := b.Back
	if l := timesIn(b.Times, b.To, b.To.AddDate(0, 0, 14)); len(l) > 0 {
		first = l[0].Start
		if first.Before(b.Back.Add(36*time.Hour)) && first.Hour() < 12 && first.YearDay() == b.Back.YearDay() {
			day = b.Back.AddDate(0, 0, -1)
			return first, schedule.At(day.Add(12*time.Hour), 1900)
		}
	}
	return first, schedule.At(day.Add(12*time.Hour), 900)
}

func (a *App) tellReturn(e *Engine, b *showBreak, now time.Time) {
	first, tell := returnTold(b)
	if now.Before(tell) || !first.IsZero() && !now.Before(first) {
		return
	}
	day := b.Back.Format(time.DateOnly)
	if r := a.DB.Model(&model.Show{}).Where("id = ? AND coalesce(returned_for, '') <> ?", b.Show, day).UpdateColumn("returned_for", day); r.Error != nil || r.RowsAffected == 0 {
		return
	}
	var sh model.Show
	st := e.Station()
	if a.DB.First(&sh, b.Show).Error != nil || !sh.IsEnabled || !sh.Alerts || !st.EnablePublicPage || first.IsZero() && now.After(b.Back.AddDate(0, 0, 1)) {
		return
	}
	id := utoa(sh.ID)
	go func() {
		defer caught("push")
		a.tell(st.ID, followsShow, sh.ID, func(lang string) PushMessage {
			body := i18n.T(lang, "it_starts_again_today")
			if b.Never {
				body = i18n.T(lang, "it_starts_today")
			}
			if !first.IsZero() {
				what := i18n.Key("it_starts_again_when")
				if b.Never {
					what = i18n.Key("it_starts_when")
				}
				body = i18n.T(lang, what, "when", EventLine(&model.Event{StartsAt: first}, lang, e.Loc(), now))
			}
			return PushMessage{Title: sh.Name, Body: body, Icon: "/api/public/" + st.ShortName + "/shows/" + id + "/art.jpg", URL: "/" + st.ShortName + "/show/" + id, Tag: "show-" + id, Life: 12 * time.Hour}
		})
	}()
}

// ---------------------------------------------------------------- the number of the episode

var numbering sync.Mutex // two recordings that end together are not the same episode

// seasonAt is the season of a show on a day. nil: none, or a break.
func seasonAt(sh *model.Show, at time.Time) *model.ShowSeason {
	day := at.Format(time.DateOnly)
	for i := range sh.Seasons {
		if s := &sh.Seasons[i]; day >= s.From && (s.To == "" || day <= s.To) {
			return s
		}
	}
	return nil
}

// nextNumber is the one of the episode after the last, among the shows that were live and the podcast.
func (a *App) nextNumber(sh *model.Show, s *model.ShowSeason) int {
	var last int
	a.DB.Raw(`SELECT greatest((SELECT max(number) FROM live_sessions WHERE station_id = ? AND streamer_id IN ? AND season = ?), (SELECT max(number) FROM episodes WHERE podcast_id = ? AND season = ?), 0)`,
		sh.StationID, append(slices.Clone(sh.Streamers), 0), s.Number, deref(sh.PodcastID), s.Number).Scan(&last)
	return max(last+1, s.First)
}

// numberLive gives a show that was live its season and its number, once.
func (a *App) numberLive(sh *model.Show, l *model.LiveSession) {
	s := seasonAt(sh, l.StartedAt.In(a.Engine(sh.StationID).Loc()))
	if s == nil || l.EndedAt == nil || l.EndedAt.Sub(l.StartedAt) < shortestEpisode {
		return
	}
	numbering.Lock()
	defer numbering.Unlock()
	var now, near model.LiveSession
	if a.DB.Select("id", "season", "number").First(&now, l.ID).Error != nil {
		return
	}
	if l.Season, l.Number = now.Season, now.Number; l.Number != 0 {
		return
	}
	l.Season = s.Number
	if a.DB.Where("station_id = ? AND streamer_id IN ? AND id <> ? AND season = ? AND number > 0 AND ended_at BETWEEN ? AND ?", sh.StationID, sh.Streamers, l.ID, s.Number, l.StartedAt.Add(-sameEpisode), l.StartedAt).
		Order("ended_at DESC").Limit(1).Find(&near); near.ID != 0 {
		l.Number = near.Number
	} else {
		l.Number = a.nextNumber(sh, s)
	}
	a.DB.Model(&model.LiveSession{}).Where("id = ?", l.ID).Updates(map[string]any{"season": l.Season, "number": l.Number})
}

// showOf is the show of somebody who was live. nil: none.
func (a *App) showOf(l *model.LiveSession) *model.Show {
	var list []model.Show
	a.DB.Where("station_id = ? AND streamers @> ?::jsonb", l.StationID, "["+utoa(l.StreamerID)+"]").Order("NOT is_enabled, id").Limit(1).Find(&list)
	if len(list) == 0 {
		return nil
	}
	return &list[0]
}

// showOver runs when a live has ended for good.
func (e *Engine) showOver(l *model.LiveSession) {
	if sh := e.app.showOf(l); sh != nil && len(sh.Seasons) > 0 {
		e.app.numberLive(sh, l)
	}
}

// numberEpisode is for the podcasts that make their episodes from a playlist.
func (a *App) numberEpisode(p *model.Podcast, e *model.Episode) {
	var l []model.Show
	a.DB.Where("station_id = ? AND podcast_id = ? AND coalesce(seasons, 'null') NOT IN ('null', '[]')", p.StationID, p.ID).Order("id").Limit(1).Find(&l)
	if len(l) == 0 {
		return
	}
	if s := seasonAt(&l[0], time.Now().In(a.Engine(p.StationID).Loc())); s != nil {
		e.Season, e.Number = s.Number, a.nextNumber(&l[0], s)
	}
}

// withCovers adds the playlists that stand in for somebody to those of every day: the rehearsal copies them all.
func (p *planner) withCovers() []*model.Playlist {
	out := slices.Clone(p.all)
	for _, c := range p.covers {
		if !slices.Contains(out, c.pl) {
			out = append(out, c.pl)
		}
	}
	return out
}

// ShowSeasonAt is the number of the season going on. 0: none.
func ShowSeasonAt(sh *model.Show, at time.Time) int {
	if s := seasonAt(sh, at); s != nil {
		return s.Number
	}
	return 0
}
