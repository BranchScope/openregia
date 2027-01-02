package core

import (
	"testing"
	"time"

	"openregia/internal/model"
)

func TestStatusSteps(t *testing.T) {
	zero := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	at := func(s int) time.Time { return zero.Add(time.Duration(s) * time.Second) }
	begin := func() *statusWatch {
		return &statusWatch{watch: &model.StatusStop{StationID: 1, What: statusSeen, Begins: zero}, open: map[string]*model.StatusStop{}, maybe: map[string]time.Time{}, ended: map[string]time.Time{}}
	}
	off, chosen, ok := map[string]condition{"air": {down: true}}, map[string]condition{"air": {down: true, why: "chosen"}}, map[string]condition{"air": {}}

	s := begin()
	s.step(at(5), off, nil)
	s.step(at(20), ok, nil)
	if len(s.unsaved) != 0 {
		t.Fatal("15 seconds are not counted")
	}
	s.step(at(30), off, nil)
	s.step(at(45), off, nil)
	s.step(at(50), off, nil)
	o := s.open["air"]
	if o == nil || !o.Begins.Equal(at(30)) || o.Why != "" {
		t.Fatalf("it begins when it was first seen: %+v", o)
	}
	s.step(at(90), ok, nil)
	if o.Ends == nil || !o.Ends.Equal(at(90)) || len(s.open) != 0 || len(s.unsaved) != 1 || !s.watch.Ends.Equal(at(90)) {
		t.Fatalf("and ends when it is back: %+v", o)
	}

	// Somebody turns off what was broken: from there on it is a choice.
	s = begin()
	s.step(at(0), off, nil)
	s.step(at(30), off, nil)
	s.step(at(60), chosen, nil)
	s.step(at(80), chosen, nil)
	if l := s.unsaved; len(l) != 2 || !l[0].Ends.Equal(at(60)) || l[1].Why != "chosen" || !l[1].Begins.Equal(at(60)) {
		t.Fatalf("broken, then off: %+v", l)
	}

	// The alarm knows when the silence began, but not before the station was back, nor before anybody was looking.
	s = begin()
	s.step(at(5), map[string]condition{"sound": {down: true, from: at(-25)}}, nil)
	s.step(at(20), map[string]condition{"sound": {down: true, from: at(0)}}, nil)
	if o := s.open["sound"]; o == nil || !o.Begins.Equal(zero) {
		t.Fatalf("not before the beginning: %+v", o)
	}
	s.step(at(40), map[string]condition{}, nil) // the station is off: there is no sound to miss
	s.step(at(45), map[string]condition{"sound": {down: true, from: at(25)}}, nil)
	s.step(at(61), map[string]condition{"sound": {down: true, from: at(41)}}, nil)
	if o := s.open["sound"]; o == nil || !o.Begins.Equal(at(40)) {
		t.Fatalf("the same time is not counted twice: %+v", o)
	}

	// What was planned is planned whoever turns it off, for the parts that were told.
	works := []model.StatusWork{{Begins: at(60), Ends: at(600), Parts: []string{"air"}}}
	s = begin()
	s.step(at(50), map[string]condition{"air": {down: true, why: "chosen"}, "page": {down: true, why: "outside"}}, works)
	s.step(at(70), map[string]condition{"air": {down: true, why: "chosen"}, "page": {down: true, why: "outside"}}, works)
	s.step(at(75), map[string]condition{"air": {down: true}, "page": {down: true, why: "outside"}}, works)
	if len(s.unsaved) != 2 || s.open["air"].Why != "planned" || s.open["page"].Why != "outside" {
		t.Fatalf("planned: %+v", s.unsaved)
	}
}

func TestStatusView(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	now := time.Date(2026, 5, 4, 12, 0, 0, 0, rome)
	day := func(back, hour, minute int) time.Time { return time.Date(2026, 5, 4-back, hour, minute, 0, 0, rome) }
	to := func(t time.Time) *time.Time { return &t }
	rows := []model.StatusStop{
		{ID: 1, What: statusSeen, Begins: day(10, 9, 0), Ends: to(day(6, 9, 0)), Why: watchOff},
		{ID: 2, What: statusSeen, Begins: day(3, 9, 0), Ends: &now},
		{ID: 3, What: "air", Begins: day(8, 23, 50), Ends: to(day(7, 0, 20))},                 // across midnight
		{ID: 4, What: "air", Begins: day(2, 1, 0), Ends: to(day(2, 6, 0)), Why: "chosen"},     // off at night
		{ID: 5, What: "page", Begins: day(1, 10, 0), Ends: to(day(1, 10, 5)), Why: "planned"}, // told before
		{ID: 6, What: "sound", Begins: day(0, 11, 50)},
		{ID: 7, What: "video", Begins: day(0, 11, 0)}, // the page does not speak of it
	}
	v := statusView(rows, []string{"air", "sound", "page"}, now)
	air, sound, page := v.Parts[0], v.Parts[1], v.Parts[2]
	n := func(back int) int { return StatusDays - 1 - back }
	if v.Days[n(0)] != "2026-05-04" || len(v.Days) != StatusDays || v.Days[0] != "2026-02-04" {
		t.Fatal(v.Days[0], v.Days[n(0)])
	}
	if air.Down[n(8)] != 600 || air.Down[n(7)] != 1200 || air.Stopped != 1800 || air.Aside[n(2)] != 5*3600 || air.Down[n(2)] != 0 {
		t.Fatalf("air: %v %v", air.Down, air.Aside)
	}
	for back, want := range map[int]int{0: 0, 3: 0, 4: -1, 5: -1, 6: 0, 10: 0, 11: -1, 89: -1} {
		if air.Down[n(back)] != want {
			t.Errorf("%d days ago: %d, not %d", back, air.Down[n(back)], want)
		}
	}
	if v.State != "fault" || !v.Since.Equal(day(0, 11, 50)) || sound.State != "fault" || sound.Down[n(0)] != 600 || page.State != "ok" || page.Aside[n(1)] != 300 {
		t.Fatalf("now: %+v", v)
	}
	if len(v.Stops) != 3 || v.Stops[0].ID != 6 || v.Chosen.Times != 1 || v.Chosen.Seconds != 5*3600 || !v.From.Equal(day(10, 9, 0)) {
		t.Fatalf("the list: %+v %+v", v.Stops, v.Chosen)
	}
	v = statusView(append(rows, model.StatusStop{ID: 8, What: "air", Begins: day(0, 11, 55), Why: "chosen"}), []string{"air", "sound"}, now)
	if v.State != "off" || v.Parts[0].State != "off" || v.Parts[1].State != "with" {
		t.Fatalf("off because it wants to be: %+v", v)
	}
}
