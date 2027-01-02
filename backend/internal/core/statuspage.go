package core

import (
	"cmp"
	"context"
	"encoding/xml"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"openregia/internal/eye"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/schedule"
	"openregia/internal/video"
)

// How the station is doing, for everybody: whether it is on air, whether there is sound, the video, the page, and what stopped in the
// last ninety days. Every five seconds it looks at what the program knows already. What nobody was looking at is not known, and the
// page says so.

const (
	StatusDays  = 90
	statusLeast = 20 * time.Second // what lasts less is not counted: a restart to change a setting
	statusMark  = 30 * time.Second // how often it is written that somebody was looking: after a fall, the beginning is known to within this
	statusLost  = 2 * time.Minute  // the computer was asleep: what happened meanwhile is not known
	statusFresh = 5 * time.Second
	statusEarly = 10 * time.Minute // works that begin a little before their time are planned all the same
)

// StatusParts are the things the page speaks of, from the most important.
var StatusParts = []string{"air", "sound", "video", "page"}

const (
	statusSeen = "watch"
	watchOff   = "off"  // the page was turned off, or this is the copy of another moment: what came after is not known
	watchLeft  = "left" // OpenRegia was closed, and did not fall. After it, its version
)

type statusDesk struct {
	mu    sync.Mutex
	of    map[uint]*statusWatch
	pages map[uint]*StatusView
	works kept[map[uint][]model.StatusWork]
	eyes  kept[[]model.Eye]
}

// statusWatch is what is known now of a station.
type statusWatch struct {
	watch   *model.StatusStop
	open    map[string]*model.StatusStop // what does not work
	maybe   map[string]time.Time         // since when, before it is long enough to count
	ended   map[string]time.Time         // the last one of each
	unsaved []*model.StatusStop
	marked  time.Time
}

// condition is how one thing is doing.
type condition struct {
	down bool
	from time.Time // zero: from now
	why  string
}

// WorksChanged makes it read again what is planned.
func (a *App) WorksChanged() { a.status.works.forget() }

func (a *App) anyStatus() bool {
	return slices.ContainsFunc(a.Engines(), func(e *Engine) bool { return e.Current().Status.On })
}

// ---------------------------------------------------------------- what it sees

// step takes note of how things are at a moment. What is not in now has nothing to say: with the station off, there is no sound to miss.
func (s *statusWatch) step(at time.Time, now map[string]condition, works []model.StatusWork) {
	for _, part := range StatusParts {
		c, o := now[part], s.open[part]
		if o != nil && (!c.down || o.Why != "planned" && (o.Why == "chosen") != (c.why == "chosen")) { // somebody turned off what was broken, or the other way around
			end := at
			o.Ends, s.ended[part] = &end, end
			delete(s.open, part)
			s.save(o)
			o = nil
		}
		if !c.down {
			delete(s.maybe, part)
			continue
		}
		if o != nil {
			continue
		}
		from, waiting := s.maybe[part]
		if !waiting {
			from = at
			if !c.from.IsZero() && c.from.Before(at) {
				from = c.from
			}
			for _, least := range []time.Time{s.watch.Begins, s.ended[part]} { // the same time is not counted twice
				if from.Before(least) {
					from = least
				}
			}
			s.maybe[part] = from
		}
		if at.Sub(from) >= statusLeast {
			delete(s.maybe, part)
			s.begin(part, from, c.why, works)
		}
	}
	s.watch.Ends = &at
}

func (s *statusWatch) begin(part string, from time.Time, why string, works []model.StatusWork) *model.StatusStop {
	if slices.ContainsFunc(works, func(w model.StatusWork) bool {
		return slices.Contains(w.Parts, part) && !from.Before(w.Begins.Add(-statusEarly)) && from.Before(w.Ends)
	}) {
		why = "planned"
	}
	o := &model.StatusStop{StationID: s.watch.StationID, What: part, Begins: from, Why: why}
	s.open[part] = o
	s.save(o)
	return o
}

func (s *statusWatch) save(o *model.StatusStop) {
	if !slices.Contains(s.unsaved, o) {
		s.unsaved = append(s.unsaved, o)
	}
}

// conditions is how the things of a station are now.
func (e *Engine) conditions(now time.Time, seen []model.Eye) map[string]condition {
	st := e.Current()
	on, p := e.onTheAir(), e.Status()
	out := map[string]condition{"air": {down: !on}, "page": {}}
	if !on && (!p.Wanted || !st.IsEnabled) {
		out["air"] = condition{down: true, why: "chosen"}
	}
	for _, x := range seen { // a computer of theirs, somewhere else
		if x.StationID != e.id || x.State.Told == "" || x.SeenAt == nil || now.Sub(*x.SeenAt) > statusEarly {
			continue
		}
		c := condition{down: true, from: x.State.From, why: "outside"}
		switch x.State.What {
		case eye.Gone, eye.Cert, eye.Page:
			out["page"] = c
		case eye.Stream, eye.Still:
			if on {
				out["air"] = c
			}
		}
	}
	if !on {
		return out
	}
	if secs := st.Broadcast.SilenceSeconds; secs > 0 {
		e.mu.Lock()
		silent := e.silent
		e.mu.Unlock()
		out["sound"] = condition{down: silent && e.away.Load() == nil, from: now.Add(-time.Duration(secs * float64(time.Second)))}
	}
	if lives := e.Lives(); len(lives) > 0 {
		states, _ := e.VideoStates()
		down := slices.ContainsFunc(lives, func(l model.LiveVideo) bool { return states[utoa(l.ID)].Status != video.OnAir })
		out["video"] = condition{down: down && e.away.Load() == nil}
	}
	for _, h := range st.Status.Hide {
		delete(out, h)
	}
	return out
}

// watchStatus looks at all the stations that have the page.
func (a *App) watchStatus() {
	d := &a.status
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.of) == 0 && !a.anyStatus() || a.ctx.Err() != nil {
		return
	}
	now := time.Now().Round(0) // the time of the wall: the other one stands still while a computer sleeps
	all := d.works.get(time.Hour, func() (map[uint][]model.StatusWork, error) {
		var l []model.StatusWork
		err := a.statusDB(func(db *gorm.DB) error { return db.Where("ends > ?", now.Add(-time.Hour)).Find(&l).Error })
		out := map[uint][]model.StatusWork{}
		for _, w := range l {
			out[w.StationID] = append(out[w.StationID], w)
		}
		return out, err
	})
	eyes := d.eyes.get(30*time.Second, func() (l []model.Eye, err error) {
		return l, a.statusDB(func(db *gorm.DB) error { return db.Where("is_enabled AND address = ''").Find(&l).Error })
	})
	l := a.Engines()
	for _, e := range l {
		s := d.of[e.id]
		if !e.Current().Status.On {
			if s != nil {
				a.leaveStatus(e.id, watchOff)
			}
			continue
		}
		if s == nil {
			if s = a.openStatus(e, now, false); s == nil {
				continue
			}
		}
		if gap := now.Sub(*s.watch.Ends); gap > statusLost || gap < -statusLost { // it slept, or its clock has been put right
			a.leaveStatus(e.id, watchOff)
			if s = a.openStatus(e, now, false); s == nil {
				continue
			}
		}
		s.step(now, e.conditions(now, eyes), all[e.id])
		a.saveStatus(s, now)
	}
	for id := range d.of {
		if !slices.ContainsFunc(l, func(e *Engine) bool { return e.id == id }) {
			delete(d.of, id)
			delete(d.pages, id)
		}
	}
}

// statusDB asks the database without waiting for it: what there is to write stays in memory until it is back.
func (a *App) statusDB(f func(*gorm.DB) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return f(a.DB.WithContext(ctx))
}

func (a *App) saveStatus(s *statusWatch, now time.Time) {
	for len(s.unsaved) > 0 {
		o := s.unsaved[0]
		if err := a.statusDB(func(db *gorm.DB) error {
			if o.ID > 0 {
				return db.Model(o).Select("ends", "why").Updates(o).Error
			}
			return db.Create(o).Error
		}); err != nil {
			return
		}
		s.unsaved = s.unsaved[1:]
		delete(a.status.pages, o.StationID)
	}
	if now.Sub(s.marked) < statusMark {
		return
	}
	if a.statusDB(func(db *gorm.DB) error { return db.Model(s.watch).Select("ends", "why").Updates(s.watch).Error }) == nil {
		s.marked = now
	}
}

// openStatus begins to look at a station, from where it had stopped. started: the program has just begun, and was not there in between.
func (a *App) openStatus(e *Engine, now time.Time, started bool) *statusWatch {
	var l []model.StatusStop
	if err := a.statusDB(func(db *gorm.DB) error {
		return db.Where("station_id = ? AND (what = ? OR ends IS NULL)", e.id, statusSeen).Order("begins").Find(&l).Error
	}); err != nil {
		return nil
	}
	s := &statusWatch{open: map[string]*model.StatusStop{}, maybe: map[string]time.Time{}, ended: map[string]time.Time{}}
	var last *model.StatusStop
	for i := range l {
		if l[i].What == statusSeen {
			last = &l[i]
		}
	}
	goes := last != nil && started && last.Why != watchOff && last.Ends != nil && !last.Ends.After(now)
	for i := range l {
		if o := &l[i]; o.What != statusSeen {
			if goes {
				s.open[o.What] = o
			} else { // nobody was there to see its end
				end := o.Begins
				if last != nil && last.Ends != nil && last.Ends.After(end) {
					end = *last.Ends
				}
				o.Ends = &end
				s.save(o)
			}
		}
	}
	if goes {
		s.watch = last
		a.bridge(s, e.Station(), now)
	} else {
		end := now
		s.watch = &model.StatusStop{StationID: e.id, What: statusSeen, Begins: now, Ends: &end}
		s.save(s.watch)
	}
	if a.status.of == nil {
		a.status.of = map[uint]*statusWatch{}
	}
	a.status.of[e.id] = s
	a.saveStatus(s, now)
	return s
}

// bridge writes down the time in which OpenRegia was not there. The page was not there either; the sound was, if the carrier had it.
func (a *App) bridge(s *statusWatch, st model.Station, now time.Time) {
	from, left := *s.watch.Ends, s.watch.Why
	var ended struct{ Last *time.Time } // it was still looking then, even if it had not written so
	_ = a.statusDB(func(db *gorm.DB) error {
		return db.Model(&model.StatusStop{}).Select("max(ends) AS last").Where("station_id = ? AND what <> ?", st.ID, statusSeen).Scan(&ended).Error
	})
	if ended.Last != nil && ended.Last.After(from) && ended.Last.Before(now) {
		from = *ended.Last
	}
	s.watch.Why, s.watch.Ends = "", &now
	if now.Sub(from) < statusLeast {
		return
	}
	why := ""
	if version, ok := strings.CutPrefix(left, watchLeft); ok {
		why = "restart"
		if strings.TrimSpace(version) != Version {
			why = "update"
		}
	}
	if a.StandbyAddress() != "" {
		why = "spare"
	}
	var works []model.StatusWork
	_ = a.statusDB(func(db *gorm.DB) error {
		return db.Where("station_id = ? AND ends > ?", st.ID, from).Find(&works).Error
	})
	if s.open["page"] == nil {
		s.begin("page", from, why, works)
	}
	if _, heard := a.stored[st.ShortName]; !heard && st.IsEnabled && s.open["air"] == nil {
		s.begin("air", from, why, works)
	}
}

// statusBegins is for when the program begins, before the stations do.
func (a *App) statusBegins() {
	if a.Passive() || !a.anyStatus() {
		return
	}
	a.status.mu.Lock()
	defer a.status.mu.Unlock()
	now := time.Now().Round(0)
	for _, e := range a.Engines() {
		if e.Current().Status.On && a.openStatus(e, now, true) == nil {
			slog.Warn("the page with the state of the station starts again from now", "station", e.id)
		}
	}
}

// leaveStatus stops looking at a station. With the lock held.
func (a *App) leaveStatus(id uint, why string) {
	s := a.status.of[id]
	if s == nil {
		return
	}
	now := time.Now().Round(0)
	if why == watchOff {
		if gap := now.Sub(*s.watch.Ends); gap > statusLost || gap < 0 {
			now = *s.watch.Ends
		}
		for _, o := range s.open {
			o.Ends = &now
			s.save(o)
		}
	}
	s.watch.Ends, s.watch.Why, s.marked = &now, why, time.Time{}
	a.saveStatus(s, now.Add(statusMark))
	delete(a.status.of, id)
	delete(a.status.pages, id)
}

// StatusTurned applies at once what was changed in the page of a station.
func (a *App) StatusTurned(e *Engine) {
	if !e.Current().Status.On {
		a.status.mu.Lock()
		a.leaveStatus(e.id, watchOff)
		a.status.mu.Unlock()
		return
	}
	a.watchStatus()
	a.status.mu.Lock()
	delete(a.status.pages, e.id)
	a.status.mu.Unlock()
}

// statusLeaves is for when the program is being closed.
func (a *App) statusLeaves() {
	a.status.mu.Lock()
	defer a.status.mu.Unlock()
	for id := range maps.Clone(a.status.of) {
		a.leaveStatus(id, watchLeft+" "+Version)
	}
}

// statusUnknown is for a database that comes from another moment, or from another server: nobody was looking since then.
func (a *App) statusUnknown() {
	a.status.mu.Lock()
	defer a.status.mu.Unlock()
	a.DB.Exec("UPDATE status_stops SET why = ? WHERE what = ?", watchOff, statusSeen)
	a.status.of, a.status.pages = nil, nil
	a.WorksChanged()
}

// tidyStatus deletes what the page does not show any more.
func (a *App) tidyStatus() {
	old := time.Now().AddDate(0, 0, -StatusDays-10)
	a.DB.Where("ends < ?", old).Delete(&model.StatusStop{})
	a.DB.Where("ends < ?", old).Delete(&model.StatusWork{})
}

// ---------------------------------------------------------------- what the page says

// StatusView is what everybody reads.
type StatusView struct {
	Name   string             `json:"name"`
	State  string             `json:"state"` // ok, fault, off: by choice, work: as planned
	Since  *time.Time         `json:"since"` // of the state, when it is not ok
	From   *time.Time         `json:"from"`  // since when it is counted
	Days   []string           `json:"days"`
	Parts  []StatusPart       `json:"parts"`
	Stops  []model.StatusStop `json:"stops"` // from the last one. Not those that were chosen
	Chosen struct {
		Times   int `json:"times"`
		Seconds int `json:"seconds"`
	} `json:"chosen"` // how often, and for how long, the station was off because it wanted to
	Works  []model.StatusWork `json:"works"`
	Line   string             `json:"line"`
	LineAt *time.Time         `json:"line_at"`
	Spare  bool               `json:"spare"` // another server is ready to take the place of this one
	Zone   string             `json:"zone"`

	at time.Time
}

type StatusPart struct {
	What    string     `json:"what"`
	State   string     `json:"state"` // ok, fault, off, work, with: the station is off, and this with it
	Since   *time.Time `json:"since"`
	Why     string     `json:"why"`
	Down    []int      `json:"down"`  // seconds of each day in which it did not work. -1: nobody was looking
	Aside   []int      `json:"aside"` // those that were planned, or chosen
	Stopped int        `json:"stopped"`
}

func overlap(a, b, from, to time.Time) time.Duration {
	if a.Before(from) {
		a = from
	}
	if b.After(to) {
		b = to
	}
	return max(b.Sub(a), 0)
}

func noFault(why string) bool { return why == "chosen" || why == "planned" }

// statusView puts the rows together. Those without an end go on.
func statusView(rows []model.StatusStop, parts []string, now time.Time) *StatusView {
	v := &StatusView{State: "ok", Stops: []model.StatusStop{}, Works: []model.StatusWork{}, Days: []string{}, Parts: []StatusPart{}, at: now}
	end := func(o *model.StatusStop) time.Time {
		if o.Ends == nil {
			return now
		}
		return *o.Ends
	}
	first := schedule.At(now, 0).AddDate(0, 0, 1-StatusDays)
	days := make([][2]time.Time, StatusDays)
	known := make([]bool, StatusDays)
	for i := range days {
		days[i] = [2]time.Time{first.AddDate(0, 0, i), first.AddDate(0, 0, i+1)}
		v.Days = append(v.Days, days[i][0].Format("2006-01-02"))
		for j := range rows {
			if o := &rows[j]; o.What == statusSeen && o.Begins.Before(days[i][1]) && !end(o).Before(days[i][0]) {
				known[i] = true
			}
		}
	}
	for i := range rows {
		o := &rows[i]
		switch {
		case o.What == statusSeen:
			if at := o.Begins; v.From == nil || at.Before(*v.From) {
				if at.Before(first) {
					at = first
				}
				v.From = &at
			}
		case !end(o).After(first) || !slices.Contains(parts, o.What):
		case o.Why == "chosen":
			v.Chosen.Times++
			v.Chosen.Seconds += int(overlap(o.Begins, end(o), first, now).Seconds())
		default:
			v.Stops = append(v.Stops, *o)
		}
	}
	slices.SortStableFunc(v.Stops, func(a, b model.StatusStop) int { return b.Begins.Compare(a.Begins) })
	states := map[string]string{}
	for _, what := range parts {
		p := StatusPart{What: what, State: "ok", Down: make([]int, StatusDays), Aside: make([]int, StatusDays)}
		for i := range rows {
			o := &rows[i]
			if o.What != what {
				continue
			}
			for j, d := range days {
				n := int(overlap(o.Begins, end(o), d[0], d[1]).Seconds())
				if noFault(o.Why) {
					p.Aside[j] += n
				} else {
					p.Down[j] += n
					p.Stopped += n
				}
			}
			if o.Ends == nil {
				p.Since, p.Why = &o.Begins, o.Why
				p.State = map[string]string{"chosen": "off", "planned": "work"}[o.Why]
				p.State = cmp.Or(p.State, "fault")
			}
		}
		for j := range days {
			if !known[j] && p.Down[j]+p.Aside[j] == 0 {
				p.Down[j] = -1
			}
		}
		if (what == "sound" || what == "video") && states["air"] != "" && states["air"] != "ok" {
			p.State, p.Since, p.Why = "with", nil, ""
		}
		states[what] = p.State
		v.Parts = append(v.Parts, p)
	}
	for _, want := range []string{"fault", "work", "off"} { // the worst one is that of the page
		if i := slices.IndexFunc(v.Parts, func(p StatusPart) bool { return p.State == want }); i >= 0 {
			v.State, v.Since = want, v.Parts[i].Since
			break
		}
	}
	return v
}

// StatusParts are those the page of a station speaks of: what it does not have, or does not want to say, is not there.
func (e *Engine) StatusParts() []string {
	st := e.Current()
	return slices.DeleteFunc(slices.Clone(StatusParts), func(p string) bool {
		return slices.Contains(st.Status.Hide, p) || p == "sound" && st.Broadcast.SilenceSeconds <= 0 || p == "video" && len(e.Lives()) == 0
	})
}

// StatusView is the page, made at most once every few seconds however many people open it: they come all together, when it stops.
func (e *Engine) StatusView() (*StatusView, error) {
	a := e.app
	a.status.mu.Lock()
	defer a.status.mu.Unlock()
	now := time.Now().Round(0)
	if v := a.status.pages[e.id]; v != nil && now.Sub(v.at) < statusFresh {
		return v, nil
	}
	loc, st := e.Loc(), e.Station()
	var rows []model.StatusStop
	var works []model.StatusWork
	err := a.statusDB(func(db *gorm.DB) error {
		if err := db.Where("station_id = ? AND (ends IS NULL OR ends > ?)", e.id, now.AddDate(0, 0, -StatusDays-1)).Order("begins").Find(&rows).Error; err != nil {
			return err
		}
		return db.Where("station_id = ? AND ends > ?", e.id, now).Order("begins").Find(&works).Error
	})
	if err != nil {
		if v := a.status.pages[e.id]; v != nil { // the database is not there: what was known a moment ago is better than nothing
			return v, nil
		}
		return nil, i18n.Err("the_radio_goes_on_but_its_database_does_not_answer")
	}
	if s := a.status.of[e.id]; s != nil {
		for i := range rows { // the mark in the database is a minute old
			if rows[i].ID == s.watch.ID {
				rows[i].Ends = &now
			}
		}
	}
	v := statusView(rows, e.StatusParts(), now.In(loc))
	v.Name, v.Line, v.LineAt, v.Spare, v.Zone = st.Name, st.Status.Line, st.Status.LineAt, a.StandbyAddress() != "", loc.String()
	v.Works = append(v.Works, works...)
	if v.State == "ok" && slices.ContainsFunc(works, func(w model.StatusWork) bool { return !now.Before(w.Begins) }) {
		v.State = "work"
	}
	if a.status.pages == nil {
		a.status.pages = map[uint]*StatusView{}
	}
	a.status.pages[e.id] = v
	return v, nil
}

// CheckStatus looks at what was typed in the page of the state.
func CheckStatus(x *model.StatusPage) error {
	x.Line = strings.TrimSpace(Clean(x.Line))
	if len([]rune(x.Line)) > 500 {
		return i18n.Err("the_text_is_too_long")
	}
	for _, h := range x.Hide {
		if h != "sound" && h != "video" {
			return i18n.Err("invalid_data")
		}
	}
	return nil
}

// CheckStatusWork looks at something planned.
func CheckStatusWork(w *model.StatusWork) error {
	w.Text = strings.TrimSpace(Clean(w.Text))
	w.Parts = slices.DeleteFunc(slices.Clone(StatusParts), func(p string) bool { return !slices.Contains(w.Parts, p) })
	switch {
	case w.Begins.IsZero() || !w.Ends.After(w.Begins):
		return i18n.Err("the_end_must_be_after_the_beginning")
	case w.Ends.Sub(w.Begins) > 14*24*time.Hour:
		return i18n.Err("planned_works_last_two_weeks_at_most")
	case len([]rune(w.Text)) > 500:
		return i18n.Err("the_text_is_too_long")
	}
	return nil
}

// SaveStatus changes the page of a station.
func (e *Engine) SaveStatus(db *gorm.DB, x model.StatusPage) error {
	old := e.Current().Status
	if err := CheckStatus(&x); err != nil {
		return err
	}
	if x.LineAt = old.LineAt; x.Line != old.Line {
		if x.LineAt = nil; x.Line != "" {
			now := time.Now()
			x.LineAt = &now
		}
	}
	if err := db.Model(&model.Station{ID: e.id}).Select("status").Updates(&model.Station{Status: x}).Error; err != nil {
		return err
	}
	e.Reload()
	e.app.StatusTurned(e)
	return nil
}

// ---------------------------------------------------------------- the feed

type atomFeed struct {
	XMLName xml.Name    `xml:"http://www.w3.org/2005/Atom feed"`
	Lang    string      `xml:"xml:lang,attr"`
	Title   string      `xml:"title"`
	ID      string      `xml:"id"`
	Updated string      `xml:"updated"`
	Author  string      `xml:"author>name"`
	Links   []atomLink  `xml:"link"`
	Entries []atomEntry `xml:"entry"`
}

type atomEntry struct {
	Title   string    `xml:"title"`
	ID      string    `xml:"id"`
	Updated string    `xml:"updated"`
	Link    *atomLink `xml:"link"`
	Content string    `xml:"content"`

	at time.Time
}

var statusTold = map[string][2]string{ // while it goes on, and after
	"air":   {i18n.Key("the_station_is_not_on_air"), i18n.Key("the_station_was_not_on_air")},
	"sound": {i18n.Key("there_is_no_sound"), i18n.Key("there_was_no_sound")},
	"video": {i18n.Key("the_live_video_is_not_working"), i18n.Key("the_live_video_was_not_working")},
	"page":  {i18n.Key("the_page_does_not_open"), i18n.Key("the_page_did_not_open")},
}

var statusWhy = map[string]string{"planned": i18n.Key("it_was_planned"), "update": i18n.Key("it_was_an_update"), "restart": i18n.Key("the_server_was_turned_off_and_on"), "spare": i18n.Key("another_server_was_ready"), "outside": i18n.Key("it_was_seen_from_outside")}

// StatusFeed is for who wants to follow without looking at the page. base is the address of this server.
func (e *Engine) StatusFeed(base string) ([]byte, error) {
	v, err := e.StatusView()
	if err != nil {
		return nil, err
	}
	lang, loc, page := e.app.Settings().Locale, e.Loc(), base+"/"+e.Current().ShortName+"/status"
	when := func(t time.Time) string {
		return i18n.T(lang, "day_at_time", "day", t.In(loc).Format("2006-01-02"), "time", i18n.Clock(t.In(loc)))
	}
	l := []atomEntry{}
	add := func(id, title string, at time.Time, words ...string) {
		words = slices.DeleteFunc(words, func(s string) bool { return s == "" })
		l = append(l, atomEntry{title, page + "#" + id, at.UTC().Format(time.RFC3339), &atomLink{Href: page, Rel: "alternate", Type: "text/html"}, strings.Join(words, " "), at})
	}
	for _, o := range v.Stops {
		told, time_, at := statusTold[o.What][0], i18n.T(lang, "since_time", "time", when(o.Begins)), o.Begins
		if o.Ends != nil {
			told, time_, at = statusTold[o.What][1], i18n.T(lang, "from_time_to_time", "from", when(o.Begins), "to", when(*o.Ends)), *o.Ends
		}
		why := ""
		if k := statusWhy[o.Why]; k != "" {
			why = i18n.T(lang, k)
		}
		add("stop-"+utoa(o.ID), i18n.T(lang, told), at, time_, why, o.Note)
	}
	for _, w := range v.Works {
		add("work-"+utoa(w.ID), i18n.T(lang, "planned_maintenance"), w.CreatedAt, i18n.T(lang, "from_time_to_time", "from", when(w.Begins), "to", when(w.Ends)), w.Text)
	}
	if v.Line != "" && v.LineAt != nil {
		add("line-"+strconv.FormatInt(v.LineAt.Unix(), 10), i18n.T(lang, "from_the_station"), *v.LineAt, v.Line)
	}
	slices.SortStableFunc(l, func(a, b atomEntry) int { return b.at.Compare(a.at) })
	l = l[:min(len(l), 50)]
	updated := v.at
	if v.From != nil {
		updated = *v.From
	}
	if len(l) > 0 {
		updated = l[0].at
	}
	b, err := xml.MarshalIndent(atomFeed{Lang: lang, Title: i18n.T(lang, "how_name_is_doing", "name", v.Name), ID: page, Updated: updated.UTC().Format(time.RFC3339), Author: v.Name, Entries: l,
		Links: []atomLink{{Href: page, Rel: "alternate", Type: "text/html"}, {Href: base + "/api/public/" + e.Current().ShortName + "/status/feed", Rel: "self", Type: "application/atom+xml"}}}, "", " ")
	return append([]byte(xml.Header), b...), err
}
