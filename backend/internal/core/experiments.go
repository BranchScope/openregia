package core

import (
	"log/slog"
	"math"
	"math/rand"
	"slices"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/schedule"
)

// Experiments: two clocks, two playlists or two jingles on alternate days, and in the end which one kept more people. In two weeks each
// weekday has both, so a Monday is compared with a Monday. What is set up is never changed: see model.Swap.

const (
	trialPairs  = 6                // days of one version next to the same days of the other: with fewer, chance can do anything
	trialLeft   = 50               // people who left, for each version
	trialSure   = .05              // how often chance alone may make a difference like the one seen
	trialJingle = 3 * time.Minute  // whoever leaves because of a jingle leaves by then
	trialSettle = 10 * time.Minute // after midnight: who was listening then has to be written down
)

func (e *Engine) swap() *model.Swap { return e.st.Load().Swap }

// standIn gives the second playlist the place of the first: the same hours, the same turn.
func standIn(pls []*model.Playlist, x *model.Swap) []*model.Playlist {
	off := func(p *model.Playlist) bool { return !p.IsEnabled && p.Worn == nil }
	a := slices.IndexFunc(pls, func(p *model.Playlist) bool { return p.ID == x.A && !off(p) })
	b := slices.IndexFunc(pls, func(p *model.Playlist) bool { return p.ID == x.B })
	if a < 0 || b < 0 {
		return slices.DeleteFunc(pls, off)
	}
	p, q := pls[a], pls[b]
	q.IsEnabled, q.Schedule, q.Worn = p.IsEnabled, p.Schedule, p.Worn // in a special period they do the same
	q.Type, q.Weight, q.PerSongs, q.PerMinutes, q.PerHourMinute, q.IsJingle, q.Interrupt = p.Type, p.Weight, p.PerSongs, p.PerMinutes, p.PerHourMinute, p.IsJingle, p.Interrupt
	return pls
}

// todays makes the playlists what they are at a moment, and leaves out the one of an experiment that is not of that day.
func todays(pls []*model.Playlist, x *model.Swap, local time.Time) []*model.Playlist {
	pls = dressed(pls, local)
	if x == nil || x.Kind != model.SwapPlaylist {
		return pls
	}
	if d := x.Day(local); d >= 0 && x.HasB(d) && slices.ContainsFunc(pls, func(p *model.Playlist) bool { return p.ID == x.B }) {
		return without(pls, x.A)
	}
	return without(pls, x.B)
}

// turnMedia reads the jingle that plays instead of another one. If it is not there any more, the other one plays.
func (e *Engine) turnMedia(id uint, at time.Time, m *model.Media) error {
	if other := e.swap().Turn(model.SwapJingle, id, at.In(e.Loc())); other != id && e.app.DB.First(m, other).Error == nil {
		return nil
	}
	*m = model.Media{}
	return e.app.DB.First(m, id).Error
}

// StartExperiment begins at the next midnight.
func (a *App) StartExperiment(st *model.Station, x *model.Experiment) error {
	if a.Settings().AnalyticsLevel == "none" {
		return i18n.Err("an_experiment_needs_the_statistics")
	}
	e := a.Engine(st.ID)
	if e.swap() != nil {
		return i18n.Err("one_experiment_at_a_time")
	}
	w := &x.Swap
	if w.Days != 14 && w.Days != 28 && w.Days != 42 && w.Days != 56 {
		return i18n.Err("choose_from_two_to_eight_weeks")
	}
	if w.B == 0 || w.A == w.B || w.A == 0 && w.Kind != model.SwapClock {
		return i18n.Err("choose_two_different_things")
	}
	switch w.Kind {
	case model.SwapClock:
		var l []model.Clock
		a.DB.Where("station_id = ? AND id IN ?", st.ID, []uint{w.A, w.B}).Find(&l)
		for _, c := range l {
			if c.ID == w.B {
				x.BName = c.Name
			} else {
				x.AName = c.Name
			}
			if (c.ID == w.A || w.A == 0) && len(c.Hours) == 0 || c.ID == w.A && !c.IsEnabled {
				return i18n.Err("this_clock_is_off_or_empty")
			}
		}
	case model.SwapPlaylist:
		var l []model.Playlist
		a.DB.Where("station_id = ? AND id IN ?", st.ID, []uint{w.A, w.B}).Find(&l)
		for _, p := range l {
			switch {
			case p.Source == model.SourceRemote && p.RemoteType != "playlist":
				return i18n.Err("not_with_a_stream_from_outside")
			case p.ID == w.A && !p.IsEnabled:
				return i18n.Err("the_first_playlist_must_be_on")
			case p.ID == w.B && p.IsEnabled:
				return i18n.Err("the_second_playlist_must_be_off")
			case p.ID == w.A:
				x.AName = p.Name
			default:
				x.BName = p.Name
			}
		}
	case model.SwapJingle:
		var l []model.Media
		a.DB.Where("id IN ? AND id IN (SELECT m.media_id FROM playlist_media m JOIN playlists p ON p.id = m.playlist_id WHERE p.station_id = ? AND p.is_jingle)", []uint{w.A, w.B}, st.ID).Find(&l)
		for _, m := range l {
			if m.ID == w.A {
				x.AName = m.Title
			} else {
				x.BName = m.Title
			}
		}
	default:
		return i18n.Err("invalid_data")
	}
	if x.BName == "" || x.AName == "" && w.A != 0 {
		return i18n.Err("choose_two_different_things")
	}
	w.Start, w.BFirst = time.Now().In(e.Loc()).AddDate(0, 0, 1).Format(time.DateOnly), rand.Intn(2) == 0
	x.StationID, x.State, x.Results, x.CreatedAt, x.EndedAt = st.ID, "running", []model.ExperimentDay{}, time.Now(), nil
	if err := a.DB.Create(x).Error; err != nil {
		return err
	}
	w.ID = x.ID
	if err := a.DB.Model(x).Select("Swap").Updates(&model.Experiment{Swap: *w}).Error; err != nil {
		return err
	}
	return a.setSwap(e, w)
}

// setSwap writes with the program that was asked, so that it can be undone with the rest.
func (a *App) setSwap(e *Engine, x *model.Swap) error {
	if err := a.DB.Model(&model.Station{ID: e.id}).Select("Swap").Updates(&model.Station{Swap: x}).Error; err != nil {
		return err
	}
	e.Reload()
	e.MarkDirty()
	return nil
}

// EndExperiment gives the programme back as it was.
func (a *App) EndExperiment(x *model.Experiment, state string) error {
	e := a.Engine(x.StationID)
	if w := e.swap(); w != nil && w.ID == x.ID {
		if err := a.setSwap(e, nil); err != nil {
			return err
		}
	}
	if x.State != "running" {
		return nil
	}
	x.State, x.EndedAt = state, new(time.Now())
	return a.DB.Model(x).Select("State", "EndedAt").Updates(x).Error
}

// tendExperiments looks at the days that are over, and ends what has to end.
func (a *App) tendExperiments() {
	for _, e := range a.Engines() {
		w := e.swap()
		if w == nil {
			continue
		}
		var x model.Experiment
		if err := a.DB.Where("station_id = ?", e.id).Limit(1).Find(&x, w.ID).Error; err != nil {
			continue
		}
		if x.ID == 0 || x.State != "running" { // deleted, or its beginning was undone
			_ = a.setSwap(e, nil)
			continue
		}
		if err := e.Measure(&x); err != nil {
			slog.Warn("an experiment can't be measured", "station", e.id, "err", err)
			continue
		}
		start, _ := time.ParseInLocation(time.DateOnly, w.Start, e.Loc())
		switch now := time.Now(); {
		case now.After(start.AddDate(0, 0, w.Days).Add(trialSettle)):
			if a.EndExperiment(&x, "done") == nil {
				name := e.st.Load().Name
				a.Tell(e.id, "reports", func(lang string) string {
					return "🧪 " + i18n.T(lang, "the_experiment_is_over", "station", name, "name", x.Name)
				})
			}
		case !e.bothThere(w):
			if a.EndExperiment(&x, "stopped") == nil {
				a.Audit(nil, "update", "experiment", utoa(x.ID), x.Name, e.id, map[string]any{"state": "stopped"})
			}
		}
	}
}

// bothThere tells whether what is compared still exists.
func (e *Engine) bothThere(w *model.Swap) bool {
	table := map[string]any{model.SwapClock: &model.Clock{}, model.SwapPlaylist: &model.Playlist{}, model.SwapJingle: &model.Media{}}[w.Kind]
	ids, n := []uint{w.B}, int64(0)
	if w.A != 0 {
		ids = append(ids, w.A)
	}
	return e.app.DB.Model(table).Where("id IN ?", ids).Count(&n).Error != nil || int(n) == len(ids)
}

type onAir struct{ from, to time.Time }

// Measure writes down the days that are over.
func (e *Engine) Measure(x *model.Experiment) error {
	w := &x.Swap
	start, err := time.ParseInLocation(time.DateOnly, w.Start, e.Loc())
	if err != nil {
		return err
	}
	fresh := false
	for n := len(x.Results); n < w.Days; n++ {
		day, next := start.AddDate(0, 0, n), start.AddDate(0, 0, n+1)
		if time.Now().Before(next.Add(trialSettle)) || x.EndedAt != nil && x.EndedAt.Before(next) {
			break
		}
		d, err := e.stayed(w, day, next)
		if err != nil {
			return err
		}
		d.Day, d.B = n, w.HasB(n)
		x.Results, fresh = append(x.Results, d), true
	}
	if !fresh {
		return nil
	}
	return e.app.DB.Model(x).Select("Results").Updates(x).Error
}

// touched are the moments of a day when what is compared was on. What a special period took away was not.
func (e *Engine) touched(w *model.Swap, day, next time.Time) (out []onAir, err error) {
	switch w.Kind {
	case model.SwapClock:
		var clocks []*model.Clock
		if err := e.app.DB.Where("station_id = ?", e.id).Order("id").Find(&clocks).Error; err != nil {
			return nil, err
		}
		for _, c := range clocks {
			wearClock(c, e.Seasons())
		}
		id := w.A
		if id == 0 {
			id = w.B
		}
		for t := day; t.Before(next); t = t.Add(time.Hour) {
			n, mine, other := (schedule.Weekday(t)-1)*24+t.Hour(), false, false
			for _, c := range clocks {
				if !slices.Contains(c.Hours, n) {
					continue
				}
				on, special := c.IsOn(t)
				mine, other = mine || c.ID == id && (on || c.Worn == nil || w.A == 0), other || special // one of a period comes before both
			}
			if mine && !other {
				out = append(out, onAir{t, t.Add(time.Hour)})
			}
		}
	case model.SwapPlaylist:
		var p model.Playlist
		if err := e.app.DB.Preload("Schedule").Limit(1).Find(&p, w.A).Error; err != nil {
			return nil, err
		}
		p.IsEnabled = true // whoever turned it off did so after the day was over
		wearPlaylist(&p, e.Seasons())
		for from := day; from.Before(next); {
			to := next
			if p.Worn != nil {
				for _, s := range p.Worn.Spans {
					for _, t := range []time.Time{s.From, s.To} {
						if t.After(from) && t.Before(to) {
							to = t.In(day.Location())
						}
					}
				}
			}
			if on, times := lookOf(&p, from); on && len(times) == 0 {
				out = append(out, onAir{from, to})
			} else if on {
				for _, s := range schedule.Between(times, from, to) {
					if s.Start.Before(from) {
						s.Start = from
					}
					if s.End.After(to) {
						s.End = to
					}
					out = append(out, onAir{s.Start, s.End})
				}
			}
			from = to
		}
	default:
		var at []time.Time
		if err := e.app.DB.Model(&model.SongHistory{}).Where("station_id = ? AND media_id IN ? AND started_at >= ? AND started_at < ?", e.id, []uint{w.A, w.B}, day, next).Order("started_at").Pluck("started_at", &at).Error; err != nil {
			return nil, err
		}
		for _, t := range at {
			out = append(out, onAir{t, t.Add(trialJingle)})
		}
	}
	return out, nil
}

// stayed counts who was listening and who left while it was on. The live shows do not count: there the DJ is on, not the programme.
func (e *Engine) stayed(w *model.Swap, day, next time.Time) (d model.ExperimentDay, err error) {
	on, err := e.touched(w, day, next)
	if err != nil || len(on) == 0 {
		return d, err
	}
	var lives []model.LiveSession
	if err := e.app.DB.Select("started_at", "ended_at").Where("station_id = ? AND started_at < ? AND (ended_at IS NULL OR ended_at > ?)", e.id, next, day).Find(&lives).Error; err != nil {
		return d, err
	}
	f, err := e.flowOf(day, next)
	if err != nil {
		return d, err
	}
	for m := range f.Here {
		t := day.Add(time.Duration(m)*time.Minute + 30*time.Second)
		if !slices.ContainsFunc(on, func(s onAir) bool { return !t.Before(s.from) && t.Before(s.to) }) || slices.Contains(f.All, m) ||
			slices.ContainsFunc(lives, func(l model.LiveSession) bool {
				return !t.Before(l.StartedAt) && (l.EndedAt == nil || t.Before(*l.EndedAt))
			}) {
			continue
		}
		d.Minutes++
		d.Hours += f.Here[m] / 60
		d.Left += f.Out[m]
	}
	return d, nil
}

// TrialAnswer is what an experiment says in the end.
type TrialAnswer struct {
	Says   string       `json:"says"` // wait, few, chance, a, b
	P      float64      `json:"p"`    // how often chance alone makes a difference like this, or a bigger one
	Sees   float64      `json:"sees"` // the smallest difference that these numbers could have shown, as a part of the whole
	Pairs  int          `json:"pairs"`
	Needed int          `json:"needed"` // pairs
	Least  int          `json:"least"`  // people who left, for each one
	Done   int          `json:"done"`   // days
	Each   [2]TrialSide `json:"each"`
}

// TrialSide is how one of the two went.
type TrialSide struct {
	Days   int     `json:"days"`
	Hours  float64 `json:"hours"`
	Left   int     `json:"left"`
	Leave  float64 `json:"leave"`  // of a hundred people, how many leave in an hour
	People float64 `json:"people"` // on average
}

// Judge compares each day with the same weekday of the week beside it. If the two versions were the same, which of the two days is called
// A would not matter: so it changes the names in every way, and counts how often the difference is as big as the real one.
func Judge(x *model.Experiment) *TrialAnswer {
	v := &TrialAnswer{Says: "wait", Needed: trialPairs, Least: trialLeft, Done: len(x.Results)}
	if x.State == "running" { // whoever looks every day, and stops when they like what they see, always finds something
		return v
	}
	minutes := [2]int{}
	for _, d := range x.Results {
		i := 0
		if d.B {
			i = 1
		}
		if s := &v.Each[i]; d.Hours > 0 {
			s.Days++
			s.Hours += d.Hours
			s.Left += d.Left
			minutes[i] += d.Minutes
		}
	}
	for i := range v.Each {
		if s := &v.Each[i]; s.Hours > 0 {
			s.Leave, s.People = float64(s.Left)/s.Hours*100, s.Hours*60/float64(minutes[i])
		}
	}
	var diffs []float64
	weight := 0.
	for i, d := range x.Results {
		if i%14 > 6 || i+7 >= len(x.Results) {
			continue
		}
		a, b := d, x.Results[i+7]
		if a.B {
			a, b = b, a
		}
		if a.Hours > 0 && b.Hours > 0 {
			w := a.Hours * b.Hours / (a.Hours + b.Hours) // a day with many people says more
			diffs = append(diffs, w*(float64(b.Left)/b.Hours-float64(a.Left)/a.Hours))
			weight += w
		}
	}
	v.Pairs = len(diffs)
	if v.Pairs < trialPairs || min(v.Each[0].Left, v.Each[1].Left) < trialLeft {
		v.Says = "few"
		return v
	}
	sum, wide := 0., 0.
	for _, d := range diffs {
		sum += d
		wide += d * d
	}
	v.P = chance(diffs, math.Abs(sum))
	v.Sees = 2.8 * math.Sqrt(max(wide-sum*sum/float64(len(diffs)), 0)) / weight / (float64(v.Each[0].Left+v.Each[1].Left) / (v.Each[0].Hours + v.Each[1].Hours))
	switch {
	case v.P >= trialSure:
		v.Says = "chance"
	case sum > 0: // more people leave with B
		v.Says = "a"
	default:
		v.Says = "b"
	}
	return v
}

// chance tells how often the sum is at least that far from zero when every sign is thrown like a coin: all the ways when they are few,
// many at random otherwise, always the same ones so that the answer does not change from one look to the next.
func chance(diffs []float64, far float64) float64 {
	n, hits := 1<<len(diffs), 0
	all := len(diffs) <= 14
	if !all {
		n = 20000
	}
	r := rand.New(rand.NewSource(16))
	for k := range n {
		if !all {
			k = r.Intn(1 << len(diffs))
		}
		s := 0.
		for i, d := range diffs {
			if k>>i&1 == 1 {
				d = -d
			}
			s += d
		}
		if math.Abs(s) >= far*(1-1e-9) {
			hits++
		}
	}
	if all {
		return float64(hits) / float64(n)
	}
	return float64(hits+1) / float64(n+1)
}
