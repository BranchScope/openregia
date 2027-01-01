package core

import (
	"math/rand"
	"reflect"
	"testing"
	"time"

	"openregia/internal/model"
)

func TestFoldMatch(t *testing.T) {
	t0 := time.Date(2026, 5, 3, 15, 0, 0, 0, time.UTC)
	n := 0
	step := func(at time.Duration, kind string, f func(*model.MatchStep)) model.MatchStep {
		n++
		x := model.MatchStep{ID: uint(n), Op: string(rune('a'+n)) + "-operation", Kind: kind, Points: 1, At: t0.Add(at)}
		if f != nil {
			f(&x)
		}
		return x
	}
	m := &model.Match{Sport: "football", Timed: true, Periods: []model.Period{{Name: "1", Minutes: 45}, {Name: "2", Minutes: 45}, {Name: "P", Apart: true}}}
	away := func(x *model.MatchStep) { x.Team = 1 }
	goal := step(23*time.Minute-10*time.Second, "score", func(x *model.MatchStep) { x.Who = "Rossi" })
	wrong := step(30*time.Minute, "score", away)
	late := step(46*time.Minute+30*time.Second, "score", away)
	l := []model.MatchStep{
		step(0, "start", nil), goal, wrong, step(30*time.Minute+5*time.Second, "undo", func(x *model.MatchStep) { x.Target = wrong.Op }), late,
		step(47*time.Minute, "stop", nil), step(48*time.Minute, "who", func(x *model.MatchStep) { x.Target, x.Who = late.Op, "Bianchi" }),
		step(60*time.Minute, "period", func(x *model.MatchStep) { x.Period = 1 }), step(61*time.Minute, "start", nil), step(66*time.Minute, "score", func(x *model.MatchStep) { x.Who = "rossi" }),
	}
	s := FoldMatch(m, l)
	if s.Points != [2]int{2, 1} || s.Clock.at(t0.Add(71*time.Minute)) != 10*60_000 || s.Text(m) != "2 – 1" {
		t.Errorf("%+v", s)
	}
	if a, b := s.Scorers(m, 0), s.Scorers(m, 1); !reflect.DeepEqual(a, []string{"Rossi 23', 51'"}) || !reflect.DeepEqual(b, []string{"Bianchi 45+2'"}) {
		t.Errorf("who scored: %q %q", a, b)
	}
	for range 50 { // the phone had no line: they come in any order
		rand.Shuffle(len(l), func(i, j int) { l[i], l[j] = l[j], l[i] })
		if !reflect.DeepEqual(FoldMatch(m, l), s) {
			t.Fatal("the order in which they arrive changes the result")
		}
	}
	l = append(l, step(106*time.Minute, "period", func(x *model.MatchStep) { x.Period = 2 }), step(107*time.Minute, "score", nil), step(108*time.Minute, "score", away), step(109*time.Minute, "score", nil), step(110*time.Minute, "end", nil))
	if s = FoldMatch(m, l); s.Text(m) != "2 – 1 (2 – 1)" || !s.Over || len(s.Scorers(m, 0)) != 1 {
		t.Errorf("with the penalties: %q %+v", s.Text(m), s)
	}

	v := &model.Match{Sport: "volleyball", Periods: []model.Period{{Name: "1"}, {Name: "2"}, {Name: "3"}}}
	l = nil
	for i, set := range [][2]int{{25, 20}, {23, 25}, {2, 1}} {
		if i > 0 {
			l = append(l, step(time.Duration(i)*time.Hour, "period", func(x *model.MatchStep) { x.Period = i }))
		}
		for team, p := range set {
			for k := range p {
				l = append(l, step(time.Duration(i)*time.Hour+time.Duration(k+1)*time.Second, "score", func(x *model.MatchStep) { x.Team, x.Op = team, x.Op+string(rune('0'+team)) }))
			}
		}
	}
	if s = FoldMatch(v, l); s.Sets != [2]int{1, 1} || s.Points != [2]int{2, 1} || s.Text(v) != "1 – 1 (25-20, 23-25)" {
		t.Errorf("%q %+v", s.Text(v), s)
	}
	b := &model.Match{Sport: "basketball", Timed: true, Down: true, Periods: []model.Period{{Name: "1", Minutes: 10}}}
	l = []model.MatchStep{step(0, "start", nil), step(time.Minute, "score", func(x *model.MatchStep) { x.Points, x.Who = 2, "Ann" }), step(2*time.Minute, "score", func(x *model.MatchStep) { x.Points, x.Who = 3, "Bea" }), step(3*time.Minute, "score", func(x *model.MatchStep) { x.Points, x.Who = 2, "Ann" })}
	if s = FoldMatch(b, l); !reflect.DeepEqual(s.Scorers(b, 0), []string{"Ann 4", "Bea 3"}) || viewClock(b, s).Says(t0.Add(4*time.Minute)) != "06:00" {
		t.Errorf("%+v %q", s, s.Scorers(b, 0))
	}
}
