package core

import (
	"math"
	"math/rand"
	"slices"
	"testing"
	"time"

	"openregia/internal/model"
)

func TestSwapDays(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Skip(err)
	}
	x := &model.Swap{Kind: model.SwapJingle, A: 1, B: 2, Start: "2026-10-20", Days: 14} // summer time ends on the 25th
	at := func(s string) time.Time { v, _ := time.ParseInLocation("2006-01-02 15:04", s, rome); return v }
	for when, want := range map[string]uint{"2026-10-19 23:59": 1, "2026-10-20 00:00": 1, "2026-10-20 23:59": 1, "2026-10-21 00:00": 2, "2026-10-25 23:30": 2, "2026-10-26 00:10": 1, "2026-11-02 23:59": 2, "2026-11-03 00:00": 1} {
		if got := x.Turn(model.SwapJingle, 1, at(when)); got != want {
			t.Errorf("%s: %d", when, got)
		}
	}
	if x.Turn(model.SwapJingle, 2, at("2026-10-20 10:00")) != 1 || x.Turn(model.SwapJingle, 2, at("2026-10-19 10:00")) != 2 || x.Turn(model.SwapJingle, 3, at("2026-10-21 10:00")) != 3 || x.Turn(model.SwapClock, 1, at("2026-10-21 10:00")) != 1 {
		t.Error("the wrong jingle")
	}
	if (*model.Swap)(nil).Turn(model.SwapJingle, 5, at("2026-10-21 10:00")) != 5 || (*model.Swap)(nil).Day(at("2026-10-21 10:00")) != -1 {
		t.Error("without an experiment nothing changes")
	}
	var each [2][8]int // each weekday as many times in both
	for d := range 14 {
		i := 0
		if x.HasB(d) {
			i = 1
		}
		each[i][int(at("2026-10-20 12:00").AddDate(0, 0, d).Weekday())]++
	}
	for d := range 7 {
		if each[0][d] != 1 || each[1][d] != 1 {
			t.Error("weekdays", each)
		}
	}
}

func TestSwapClocks(t *testing.T) {
	all := make([]int, 168)
	for i := range all {
		all[i] = i
	}
	a, b := &model.Clock{ID: 1, IsEnabled: true, Hours: all}, &model.Clock{ID: 2, Hours: []int{}}
	day := func(n int) time.Time { return time.Date(2026, 12, 7+n, 10, 0, 0, 0, time.UTC) }
	x := &model.Swap{Kind: model.SwapClock, A: 1, B: 2, Start: "2026-12-07", Days: 14, BFirst: true}
	who := func(l []*model.Clock, x *model.Swap, n int) uint {
		if h, ok := clockAt(l, x, day(n)); ok {
			return h.ID
		}
		return 0
	}
	l := []*model.Clock{a, b}
	if who(l, x, 0) != 2 || who(l, x, 1) != 1 || who(l, x, 14) != 1 || who(l, x, -1) != 1 || who(l, nil, 0) != 1 || who([]*model.Clock{a}, x, 0) != 1 {
		t.Error("the clock of the day is not the right one")
	}
	b.Hours = all // against nothing: it is off, and plays on its days only
	x.A = 0
	if l = []*model.Clock{b}; who(l, x, 0) != 2 || who(l, x, 1) != 0 || who(l, x, 15) != 0 {
		t.Error("with nothing on the other side")
	}
	if b.IsEnabled = true; who(l, x, 0) != 2 || who(l, x, 1) != 0 || who(l, x, 15) != 2 {
		t.Error("a clock that is on leaves the days of nothing")
	}
}

func TestSwapPlaylists(t *testing.T) {
	a, b, c := &model.Playlist{ID: 1, IsEnabled: true, Weight: 7, Type: model.PlaylistPerSongs, PerSongs: 4, Schedule: []model.ScheduleItem{{StartTime: 800}}}, &model.Playlist{ID: 2, Weight: 1, Type: model.PlaylistDefault}, &model.Playlist{ID: 3, IsEnabled: true}
	x := &model.Swap{Kind: model.SwapPlaylist, A: 1, B: 2, Start: "2026-12-07", Days: 14}
	l := standIn([]*model.Playlist{a, b, c}, x)
	ids := func(n int) (out []uint) {
		for _, p := range todays(l, x, time.Date(2026, 12, 7+n, 10, 0, 0, 0, time.UTC)) {
			out = append(out, p.ID)
		}
		return out
	}
	if !slices.Equal(ids(0), []uint{1, 3}) || !slices.Equal(ids(1), []uint{2, 3}) || !slices.Equal(ids(14), []uint{1, 3}) || !slices.Equal(ids(-1), []uint{1, 3}) {
		t.Error(ids(0), ids(1), ids(14), ids(-1))
	}
	if b.Weight != 7 || b.PerSongs != 4 || len(b.Schedule) != 1 || !b.IsEnabled {
		t.Error("the second one does not have the place of the first", b)
	}
	p := &planner{all: l, swap: x, loc: time.UTC}
	if p.turn(time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)); p.playlist(1) != b || p.playlist(3) != c {
		t.Error("a clock that asks for the first must find the second")
	}
	a.IsEnabled, b.IsEnabled = false, false
	if l = standIn([]*model.Playlist{b, c}, x); len(l) != 1 || l[0] != c {
		t.Error("without the first the second has no place")
	}
}

// A year of stations where nothing differs, and of others where something does.
func TestAnswer(t *testing.T) {
	r := rand.New(rand.NewSource(8))
	run := func(weeks int, people, better float64) string {
		x := &model.Experiment{State: "done", Swap: model.Swap{Days: weeks * 7, BFirst: r.Intn(2) == 0}}
		trend := r.NormFloat64() * .004 // the station gets a bit better, or worse, day after day
		for d := range x.Swap.Days {
			hours := people * 12 * math.Exp(r.NormFloat64()*.25) * []float64{1, 1, 1, 1.1, 1.2, .8, .7}[d%7]
			leave := .9 * math.Exp(r.NormFloat64()*.12+trend*float64(d)) * []float64{1, 1, 1, 1, 1.1, 1.3, 1.3}[d%7] // weekends are restless
			if x.Swap.HasB(d) {
				leave *= 1 - better
			}
			left := hours * leave
			x.Results = append(x.Results, model.ExperimentDay{Day: d, B: x.Swap.HasB(d), Hours: hours, Left: max(0, int(left+r.NormFloat64()*math.Sqrt(left)+.5)), Minutes: 720})
		}
		return Judge(x).Says
	}
	share := func(weeks int, people, better float64) (real, wrong float64) {
		const n = 600
		for range n {
			switch run(weeks, people, better) {
			case "b":
				real++
			case "a":
				wrong++
			}
		}
		return real / n * 100, wrong / n * 100
	}
	for _, c := range []struct {
		weeks          int
		people, better float64
		least, most    float64 // of those that say that B is better
	}{{2, 30, 0, 0, 5}, {4, 30, 0, 0, 5}, {8, 30, 0, 0, 5}, {2, 30, .15, 10, 100}, {2, 30, .3, 70, 100}, {4, 30, .15, 40, 100}, {8, 30, .15, 80, 100}, {4, 150, .1, 25, 100}, {8, 150, .1, 50, 100}} {
		b, a := share(c.weeks, c.people, c.better)
		t.Logf("%d weeks, %3.0f people, %2.0f%% fewer leave: B is better %4.1f%%, A is better %4.1f%%", c.weeks, c.people, c.better*100, b, a)
		if b < c.least || b > c.most || a > 5 || c.better == 0 && a+b > 7.5 {
			t.Error("out of what it should be")
		}
	}
	if got := run(2, .3, .5); got != "few" {
		t.Error("with nobody it says", got)
	}
	x := &model.Experiment{State: "running", Results: []model.ExperimentDay{{Hours: 9, Left: 9, Minutes: 9}}}
	if v := Judge(x); v.Says != "wait" || v.Each[0].Hours != 0 {
		t.Error("it must not say who is ahead before the end")
	}
}

// What a special period takes away is not compared: neither of the two was on air.
func TestDBExperimentDuringASeason(t *testing.T) {
	a, e := trial(t)
	loc := rome(t)
	every := make([]int, 168)
	for i := range every {
		every[i] = i
	}
	pl := model.Playlist{StationID: e.id, Name: "A", IsEnabled: true, Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderShuffle}
	evening := model.Playlist{StationID: e.id, Name: "Evening", IsEnabled: true, Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderShuffle, Schedule: []model.ScheduleItem{{StartTime: 2000, EndTime: 2200}}}
	c, feast := model.Clock{StationID: e.id, Name: "A", Hours: every, IsEnabled: true}, model.Clock{StationID: e.id, Name: "Feast", Hours: every}
	for _, x := range []any{&pl, &evening, &c, &feast} {
		if err := a.DB.Create(x).Error; err != nil {
			t.Fatal(err)
		}
	}
	on := period(t, 1, "2026-12-08 00:00", "2026-12-09 18:00", model.Season{Quiet: true, Playlists: []model.SeasonPlaylist{{PlaylistID: evening.ID, On: true, Own: true, Times: []model.ScheduleItem{{StartTime: 800, EndTime: 900}}}}, Clocks: []model.SeasonClock{{ClockID: feast.ID, On: true}}})
	e.seasons.Store(&[]model.Season{on})
	for _, x := range []struct {
		kind string
		id   uint
		want [3]float64 // hours on 7, 8 and 9 December
	}{{model.SwapPlaylist, pl.ID, [3]float64{24, 0, 6}}, {model.SwapPlaylist, evening.ID, [3]float64{2, 1, 3}}, {model.SwapClock, c.ID, [3]float64{24, 0, 6}}} {
		for i, want := range x.want {
			day := time.Date(2026, 12, 7+i, 0, 0, 0, 0, loc)
			l, err := e.touched(&model.Swap{Kind: x.kind, A: x.id, B: 999, Start: "2026-12-07", Days: 14}, day, day.AddDate(0, 0, 1))
			got := 0.
			for _, s := range l {
				got += s.to.Sub(s.from).Hours()
			}
			if err != nil || got != want {
				t.Errorf("%s %d, %s: %g hours, want %g (%v)", x.kind, x.id, day.Format("2 January"), got, want, err)
			}
		}
	}
}
