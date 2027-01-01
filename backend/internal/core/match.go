package core

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm/clause"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/video"
)

// Live sports. What happens in a match is a list of steps, written at the desk or by a friend with a phone, and the score is always
// worked out from all of them: a step that arrives late, or twice, or is taken back, cannot leave it wrong. Times are those of the
// server, and the clock is told as "it said this at that moment": so it is the same everywhere. lib/match.ts does the same sums for
// who writes, also while they have no line.

const (
	matchStays  = 12 * time.Hour  // how long the result stays on the page
	matchInShow = 5 * time.Minute // and in the video
	matchNews   = 12 * time.Second
	matchSteps  = 3000
)

type matchNow struct {
	mu    sync.Mutex
	read  bool
	match *model.Match
	score Score
	bar   *video.Match
}

// Score is how a match stands.
type Score struct {
	Points  [2]int // in volleyball those of this set
	Sets    [2]int
	Past    [][2]int // the sets that were closed
	Apart   [2]int
	Period  int
	Clock   MatchClock
	Started bool
	Over    bool
	Goals   []Scored
	last    time.Time
}

// MatchClock counts from the beginning of the period: it said Ms at the moment At.
type MatchClock struct {
	Ms      int64
	At      time.Time
	Running bool
}

func (c MatchClock) at(t time.Time) int64 {
	if !c.Running || t.Before(c.At) {
		return c.Ms
	}
	return c.Ms + t.Sub(c.At).Milliseconds()
}

// Scored is one who scored.
type Scored struct {
	Op     string
	Team   int
	Points int
	Who    string
	Minute string
	At     time.Time
}

// FoldMatch works out how a match stands from its steps.
func FoldMatch(m *model.Match, steps []model.MatchStep) Score {
	steps = slices.Clone(steps)
	slices.SortStableFunc(steps, func(a, b model.MatchStep) int { return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.Op, b.Op)) })
	gone, who := map[string]bool{}, map[string]string{}
	for _, x := range steps {
		if x.Kind == "undo" {
			gone[x.Target] = true
		}
	}
	for _, x := range steps {
		if x.Kind == "who" && !gone[x.Op] {
			who[x.Target] = x.Who
		}
	}
	var s Score
	sets := m.Sport == "volleyball"
	closeSet := func() {
		if sets && s.Points != [2]int{} {
			s.Past = append(s.Past, s.Points)
			if s.Points[0] > s.Points[1] {
				s.Sets[0]++
			} else if s.Points[1] > s.Points[0] {
				s.Sets[1]++
			}
			s.Points = [2]int{}
		}
	}
	for _, x := range steps {
		if gone[x.Op] || x.Kind == "undo" || x.Kind == "who" {
			continue
		}
		s.Started = s.Started || x.Kind == "start" || x.Kind == "score" || x.Kind == "period"
		c := &s.Clock
		switch x.Kind {
		case "score":
			s.last = x.At
			if p := periodOf(m, s.Period); p.Apart {
				s.Apart[x.Team] += x.Points
			} else {
				s.Points[x.Team] += x.Points
				name := x.Who
				if w, ok := who[x.Op]; ok {
					name = w
				}
				s.Goals = append(s.Goals, Scored{x.Op, x.Team, x.Points, name, minuteOf(m, s.Period, c.at(x.At)), x.At})
			}
		case "start":
			if !c.Running {
				c.Running, c.At = true, x.At
			}
			s.Over = false
		case "stop":
			c.Ms, c.Running, c.At = c.at(x.At), false, x.At
		case "clock":
			c.Ms, c.At = x.Ms, x.At
		case "period":
			if x.Period != s.Period {
				closeSet()
				s.Period, s.Clock = x.Period, MatchClock{At: x.At}
			}
			s.Over = false
		case "end":
			closeSet()
			c.Ms, c.Running, c.At = c.at(x.At), false, x.At
			s.Over = true
		}
	}
	return s
}

func periodOf(m *model.Match, i int) model.Period {
	if i < 0 || i >= len(m.Periods) {
		return model.Period{}
	}
	return m.Periods[i]
}

// earlier is how long the periods that came before last, for a clock that goes on from one to the next.
func earlier(m *model.Match, i int) (ms int64) {
	for _, p := range m.Periods[:min(max(i, 0), len(m.Periods))] {
		ms += int64(p.Minutes) * 60_000
	}
	return ms
}

// minuteOf is the minute of a goal as people say it: 23', or 45+2'.
func minuteOf(m *model.Match, period int, ms int64) string {
	if !m.Timed || m.Down {
		return ""
	}
	n, b := ms/60_000+1, earlier(m, period)/60_000
	if l := int64(periodOf(m, period).Minutes); l > 0 && n > l {
		return fmt.Sprintf("%d+%d'", b+l, n-l)
	}
	return fmt.Sprintf("%d'", b+n)
}

// Text is the score in one line, for the lists.
func (s Score) Text(m *model.Match) string {
	if !s.Started {
		return ""
	}
	p := s.Points
	if m.Sport == "volleyball" {
		p = s.Sets
	}
	out := fmt.Sprintf("%d – %d", p[0], p[1])
	if s.Apart != [2]int{} {
		out += fmt.Sprintf(" (%d – %d)", s.Apart[0], s.Apart[1])
	}
	if m.Sport == "volleyball" && len(s.Past) > 0 {
		var l []string
		for _, x := range s.Past {
			l = append(l, fmt.Sprintf("%d-%d", x[0], x[1]))
		}
		out += " (" + strings.Join(l, ", ") + ")"
	}
	return out
}

// Scorers are the names of one side, each once: "Rossi 23', 67'" or, where one scores many times, "Rossi 12".
func (s Score) Scorers(m *model.Match, team int) (out []string) {
	type one struct {
		name    string
		points  int
		minutes []string
	}
	var l []*one
	for _, g := range s.Goals {
		if g.Team != team || g.Who == "" || m.Sport == "volleyball" {
			continue
		}
		i := slices.IndexFunc(l, func(x *one) bool { return strings.EqualFold(x.name, g.Who) })
		if i < 0 {
			i, l = len(l), append(l, &one{name: g.Who})
		}
		l[i].points += g.Points
		if g.Minute != "" {
			l[i].minutes = append(l[i].minutes, g.Minute)
		}
	}
	many := m.Sport == "basketball"
	if many {
		slices.SortStableFunc(l, func(a, b *one) int { return b.points - a.points })
	}
	for _, x := range l {
		switch {
		case many:
			out = append(out, x.name+" "+strconv.Itoa(x.points))
		case len(x.minutes) > 0:
			out = append(out, x.name+" "+strings.Join(x.minutes, ", "))
		default:
			out = append(out, x.name)
		}
	}
	return out
}

// PublicMatch is what the listeners see.
type PublicMatch struct {
	ID      uint         `json:"id"`
	Sport   string       `json:"sport"`
	Home    string       `json:"home"`
	Away    string       `json:"away"`
	Score   [2]int       `json:"score"`
	Set     *[2]int      `json:"set,omitempty"`   // the points of the set that is being played
	Past    [][2]int     `json:"past,omitempty"`  // and of the others
	Apart   *[2]int      `json:"apart,omitempty"` // the penalties
	Period  string       `json:"period"`
	Clock   *ClockView   `json:"clock,omitempty"`
	Scorers [2][]string  `json:"scorers"`
	Started bool         `json:"started"`
	Over    bool         `json:"over"`
	Last    *PublicScore `json:"last,omitempty"`
}

// PublicScore is the last one who scored.
type PublicScore struct {
	Team int    `json:"team"`
	Who  string `json:"who"`
	At   int64  `json:"at"`
}

// ClockView is a clock that whoever reads it can go on with: see video.MatchClock, which is the same.
type ClockView = video.MatchClock

func viewClock(m *model.Match, s Score) *ClockView {
	if !m.Timed || !s.Started || s.Over || periodOf(m, s.Period).Apart {
		return nil
	}
	v := &ClockView{Ms: s.Clock.Ms, At: s.Clock.At.UnixMilli(), Running: s.Clock.Running, Down: m.Down, Length: int64(periodOf(m, s.Period).Minutes) * 60_000}
	if !m.Down {
		v.Base = earlier(m, s.Period)
	}
	return v
}

func viewMatch(m *model.Match, s Score) *PublicMatch {
	v := &PublicMatch{ID: m.ID, Sport: m.Sport, Home: m.Home, Away: m.Away, Score: s.Points, Period: periodOf(m, s.Period).Name, Clock: viewClock(m, s), Started: s.Started, Over: s.Over}
	if m.Sport == "volleyball" {
		if v.Score, v.Past = s.Sets, s.Past; !s.Over {
			v.Set = &s.Points
		}
	}
	if s.Apart != [2]int{} || periodOf(m, s.Period).Apart {
		v.Apart = &s.Apart
	}
	for i := range 2 {
		v.Scorers[i] = s.Scorers(m, i)
		if v.Scorers[i] == nil {
			v.Scorers[i] = []string{}
		}
	}
	if n := len(s.Goals); n > 0 {
		g := s.Goals[n-1]
		v.Last = &PublicScore{g.Team, g.Who, g.At.UnixMilli()}
	}
	return v
}

// Match is the one that people see, nil without.
func (e *Engine) Match() (*model.Match, Score) {
	z := &e.match
	z.mu.Lock()
	defer z.mu.Unlock()
	if !z.read {
		var m model.Match
		r := e.app.DB.Where("station_id = ? AND is_on", e.id).Order("id DESC").Limit(1).Find(&m)
		if r.Error != nil {
			return nil, Score{}
		}
		z.read, z.match = true, nil
		if r.RowsAffected > 0 {
			z.match, z.score = &m, e.app.MatchScore(&m)
		}
	}
	if z.match != nil && z.match.OverAt != nil && time.Since(*z.match.OverAt) > matchStays {
		return nil, Score{}
	}
	return z.match, z.score
}

// MatchScore reads how a match stands.
func (a *App) MatchScore(m *model.Match) Score { return FoldMatch(m, a.MatchSteps(m)) }

func (a *App) MatchSteps(m *model.Match) []model.MatchStep {
	out := []model.MatchStep{}
	a.DB.Where("match_id = ?", m.ID).Order("at, op").Find(&out)
	return out
}

// PublicMatch is nil when the page does not show one.
func (e *Engine) PublicMatch() *PublicMatch {
	m, s := e.Match()
	if m == nil || !m.Page {
		return nil
	}
	return viewMatch(m, s)
}

// MatchBar is what goes in the video. The same one comes back until something changes.
func (e *Engine) MatchBar(now time.Time) *video.Match {
	m, s := e.Match()
	z := &e.match
	z.mu.Lock()
	defer z.mu.Unlock()
	if m == nil || !m.Video || m.OverAt != nil && now.Sub(*m.OverAt) > matchInShow {
		z.bar = nil
		return nil
	}
	v := viewMatch(m, s)
	b := video.Match{Home: v.Home, Away: v.Away, Score: [2]string{strconv.Itoa(v.Score[0]), strconv.Itoa(v.Score[1])}, Period: v.Period}
	if v.Clock != nil {
		b.Clock, b.Timed = *v.Clock, true
	}
	switch {
	case v.Over:
		b.Period = e.app.T("final_score")
	case !v.Started:
		b.Period = ""
	}
	if v.Set != nil {
		b.Small = [2]string{strconv.Itoa(v.Set[0]), strconv.Itoa(v.Set[1])}
	} else if v.Apart != nil {
		b.Small = [2]string{strconv.Itoa(v.Apart[0]), strconv.Itoa(v.Apart[1])}
	}
	if l := v.Last; l != nil && l.Who != "" && !v.Over && m.Sport != "volleyball" && now.Sub(s.last) < matchNews {
		b.Line = l.Who + " (" + []string{v.Home, v.Away}[l.Team] + ")"
		if g := s.Goals[len(s.Goals)-1]; g.Minute != "" {
			b.Line = l.Who + " " + g.Minute + " (" + []string{v.Home, v.Away}[l.Team] + ")"
		}
	} else if v.Over || v.Clock != nil && !v.Clock.Running { // in the breaks there is time to read
		var l []string
		for i := range 2 {
			if n := v.Scorers[i]; len(n) > 0 {
				l = append(l, []string{v.Home, v.Away}[i]+": "+strings.Join(n, " · "))
			}
		}
		b.Line = strings.Join(l, "   ")
	}
	if z.bar == nil || *z.bar != b {
		z.bar = &b
	}
	return z.bar
}

// MatchChanged tells everybody.
func (e *Engine) MatchChanged() {
	e.match.mu.Lock()
	e.match.read = false
	e.match.mu.Unlock()
	e.app.Bus.Publish(e.id, "match", e.PublicMatch(), true)
	e.app.Bus.Publish(e.id, "matches", nil, false)
	e.RefreshVideo()
}

// Sports are those with rules of their own.
var Sports = []string{"football", "basketball", "volleyball", "other"}

// CheckMatch puts one in order.
func CheckMatch(m *model.Match) error {
	m.Home, m.Away = Clip(OneLine(m.Home), 30), Clip(OneLine(m.Away), 30)
	if m.Home == "" || m.Away == "" {
		return i18n.Err("write_the_two_teams")
	}
	if !slices.Contains(Sports, m.Sport) {
		m.Sport = "other"
	}
	if m.Sport == "volleyball" {
		m.Timed = false
	}
	list := []model.Period{}
	for _, p := range m.Periods {
		if p.Name = Clip(OneLine(p.Name), 30); p.Name != "" && len(list) < 20 {
			p.Minutes = min(max(p.Minutes, 0), 180)
			list = append(list, p)
		}
	}
	if len(list) == 0 {
		return i18n.Err("write_at_least_one_period")
	}
	m.Periods = list
	if m.Key == "" {
		m.Key = Token(18)
	}
	m.KeyHash = HashToken(m.Key)
	return nil
}

// MatchOp is a step as it arrives: Ago is how long ago it happened, because the line can be down for a while.
type MatchOp struct {
	model.MatchStep
	Ago int64 `json:"ago"` // ms
}

// WriteMatch adds what happened. What is already there is left as it is, so whoever had no answer can send it again.
func (e *Engine) WriteMatch(m *model.Match, by string, ops []MatchOp) error {
	if len(ops) == 0 {
		return nil
	}
	var n int64
	e.app.DB.Model(&model.MatchStep{}).Where("match_id = ?", m.ID).Count(&n)
	if n+int64(len(ops)) > matchSteps {
		return i18n.Err("too_many_things_happened_in_this_match")
	}
	now := time.Now()
	list := []model.MatchStep{}
	for _, o := range ops {
		x := o.MatchStep
		x.ID, x.StationID, x.MatchID, x.By = 0, m.StationID, m.ID, by
		x.At = now.Add(-time.Duration(min(max(o.Ago, 0), 6*3600_000)) * time.Millisecond).UTC().Truncate(time.Microsecond)
		x.Who, x.Team, x.Points = Clip(OneLine(x.Who), 40), min(max(x.Team, 0), 1), min(max(x.Points, 1), 9)
		x.Period, x.Ms = min(max(x.Period, 0), len(m.Periods)-1), min(max(x.Ms, 0), 6*3600_000)
		if len(x.Op) < 8 || len(x.Op) > 40 || len(x.Target) > 40 || !slices.Contains([]string{"score", "who", "start", "stop", "clock", "period", "end", "undo"}, x.Kind) || (x.Kind == "undo" || x.Kind == "who") && x.Target == "" {
			return i18n.Err("this_step_of_the_match_is_not_right")
		}
		list = append(list, x)
	}
	slices.SortFunc(list, func(a, b model.MatchStep) int { return strings.Compare(a.Op, b.Op) }) // the same order for everybody: two who send the same things would wait for each other
	if err := e.app.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&list).Error; err != nil {
		return err
	}
	return e.countMatch(m)
}

// countMatch writes down how a match stands, for the lists, and tells everybody.
func (e *Engine) countMatch(m *model.Match) error {
	e.match.mu.Lock() // one at a time: two who write together must not leave the older score
	s := e.app.MatchScore(m)
	set := map[string]any{"score": s.Text(m), "over_at": nil}
	if s.Over {
		set["over_at"] = s.Clock.At
	}
	if l := e.Live(); l != nil && m.SessionID == 0 && m.IsOn {
		set["session_id"] = l.SessionID
	}
	err := e.app.DB.Model(&model.Match{}).Where("id = ?", m.ID).Updates(set).Error
	e.match.mu.Unlock()
	if err == nil {
		e.MatchChanged()
	}
	return err
}

// MatchOf finds the match of who keeps the score from a phone.
func (e *Engine) MatchOf(key string) (*model.Match, error) {
	var m model.Match
	if key == "" || e.app.DB.Where("station_id = ? AND key_hash = ?", e.id, HashToken(key)).Limit(1).Find(&m).RowsAffected == 0 {
		return nil, i18n.Err("this_invitation_is_no_longer_valid")
	}
	return &m, nil
}

// MatchesOf says which match each live show told.
func (a *App) MatchesOf(list []model.LiveSession) {
	ids := []uint{0}
	for _, l := range list {
		ids = append(ids, l.ID)
	}
	var ms []model.Match
	a.DB.Where("session_id IN ? AND session_id > 0 AND score <> ''", ids).Order("id").Find(&ms)
	for i := range list {
		for _, m := range ms {
			if m.SessionID == list[i].ID {
				list[i].Matches = append(list[i].Matches, m.Home+" "+m.Score+" "+m.Away)
			}
		}
	}
}
