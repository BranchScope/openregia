package core

import (
	"errors"
	"math"
	"testing"
	"time"

	"openregia/internal/audio"
	"openregia/internal/model"
)

// talkWith makes the measures of somebody who reads for so many minutes, with pauses of 2 seconds at these seconds.
func talkWith(minutes int, pauses ...float64) []float32 {
	l := make([]float32, minutes*60*audio.Loudness)
	for i := range l {
		l[i] = 2500 + 1500*float32(math.Sin(float64(i)/7))
		if i%430 < 25 { // a breath
			l[i] = 200
		}
	}
	for _, p := range pauses {
		for i := int(p * audio.Loudness); i < int((p+2)*audio.Loudness); i++ {
			l[i] = 12
		}
	}
	return l
}

func TestSerialCuts(t *testing.T) {
	// An hour and a half that should become three parts: there is a real pause near each third, and others where nobody needs them.
	pauses := []float64{400, 1710, 2600, 3655, 4700}
	loud := talkWith(90, pauses...)
	s := &model.Serial{Length: 5400, Minutes: 30, Quiet: keptQuiet(quietPoints(loud), 5400)}
	p := SerialDivide(s)
	if len(p) != 3 {
		t.Fatalf("%d parts, not 3: %v", len(p), p)
	}
	for i, want := range []float64{1711, 3656} {
		if math.Abs(p[i].To-want) > 1 || p[i].To != p[i+1].From {
			t.Errorf("part %d ends at %.1f, not in the pause at %.0f", i+1, p[i].To, want)
		}
	}
	if p[0].From != 0 || p[2].To != 5400 {
		t.Error("something is missing at the ends")
	}
	// A part lasts more or less what was asked, whatever that is.
	for _, m := range []int{5, 10, 20, 45} {
		s.Minutes = m
		for i, x := range SerialDivide(s) {
			if long := (x.To - x.From) / 60; long < float64(m)*0.5 || long > float64(m)*1.7 {
				t.Errorf("of %d minutes: part %d lasts %.1f", m, i+1, long)
			}
		}
	}
	// Music without a pause can be divided too.
	s = &model.Serial{Length: 3600, Minutes: 20, Quiet: keptQuiet(quietPoints(talkWith(60)), 3600)}
	if n := len(SerialDivide(s)); n != 3 {
		t.Errorf("an hour without pauses: %d parts", n)
	}
	// Something short stays whole.
	s = &model.Serial{Length: 1000, Minutes: 30, Quiet: keptQuiet(quietPoints(talkWith(16)), 1000)}
	if n := len(SerialDivide(s)); n != 1 {
		t.Errorf("a quarter of an hour: %d parts", n)
	}
}

func TestSerialChapters(t *testing.T) {
	marks := []model.SerialMark{{At: 0, Title: "One"}, {At: 600, Title: "Two"}, {At: 1750, Title: "Three"}, {At: 2300, Title: "Four"}, {At: 3500, Title: "Five"}}
	s := &model.Serial{Length: 5400, Minutes: 30, Marks: marks, Quiet: [][2]float64{{1700, 0.1}, {3600, 0.1}, {4400, 0.1}}}
	p := SerialDivide(s)
	if len(p) != 3 || p[1].From != 1750 || p[1].Title != "Three" || p[2].From != 3500 || p[0].Title != "One" {
		t.Errorf("it cuts at the chapters: %v", p)
	}
	s.Chapters = true
	if p = SerialDivide(s); len(p) != 5 || p[4].Title != "Five" || p[4].To != 5400 {
		t.Errorf("a chapter a day: %v", p)
	}
}

func TestReached(t *testing.T) {
	s := &model.Serial{Next: 1, Lead: 10, FileLength: 1810, Parts: []model.SerialPart{{To: 1700}, {From: 1700, To: 3500}, {From: 3500, To: 5000}}, Quiet: [][2]float64{{2280, 0}, {2000, 0}, {2990, 0}}}
	s.Quiet[0], s.Quiet[1] = s.Quiet[1], s.Quiet[0]
	for _, x := range []struct {
		heard float64
		next  int
		at    float64
	}{{1810, 2, 0}, {1795, 2, 0}, {605, 1, 580}, {900, 1, 884}, {12, 1, 0}, {3, 1, 0}} {
		if n, at := reached(s, x.heard); n != x.next || math.Abs(at-x.at) > 0.01 {
			t.Errorf("%.0f seconds heard: part %d from %.1f, not %d from %.1f", x.heard, n, at, x.next, x.at)
		}
	}
	s.At = 600 // it had stopped already: now only the rest is in the file
	if n, at := reached(s, 14); n != 1 || at != 600 {
		t.Errorf("it never goes back: %d %.1f", n, at)
	}
	s.Next, s.At, s.FileLength = 2, 0, 1510
	if n, _ := reached(s, 1510); n != 3 {
		t.Error("the last one")
	}
}

func TestSerialTimes(t *testing.T) {
	now := time.Date(2027, 1, 6, 21, 30, 0, 0, time.UTC) // a Wednesday
	s := &model.Serial{Time: 2100, Days: []int{1, 3}}
	l := serialTimes(s, now, 3)
	if len(l) != 3 || l[0].Day() != 11 || l[1].Day() != 13 || l[2].Day() != 18 {
		t.Errorf("Mondays and Wednesdays: %v", l)
	}
	s.Days, s.Begins = nil, "2027-02-01"
	if l = serialTimes(s, now, 2); len(l) != 2 || l[0].Month() != 2 || l[0].Day() != 1 || l[0].Hour() != 21 || l[1].Day() != 2 {
		t.Errorf("from the first of February: %v", l)
	}
	if serialTimes(s, now, 0) != nil {
		t.Error("nothing is left")
	}
}

// The dates on the page are those when it really goes on air, also when a special period is in the middle.
func TestDBSerialDatesDuringASeason(t *testing.T) {
	a, e := trial(t)
	now := time.Now().In(e.Loc())
	day := func(n int) time.Time { return time.Date(now.Year(), now.Month(), now.Day()+n, 21, 0, 0, 0, e.Loc()) }
	pl := model.Playlist{StationID: e.id, Name: "The novel", IsEnabled: true, Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderSequential, Schedule: []model.ScheduleItem{{StartTime: 2100, EndTime: 2130, StartDate: day(1).Format(time.DateOnly), LoopOnce: true}}}
	if err := a.DB.Create(&pl).Error; err != nil {
		t.Fatal(err)
	}
	s := &model.Serial{StationID: e.id, PlaylistID: &pl.ID, Time: 2100, Begins: day(1).Format(time.DateOnly), Days: []int{}, IsOn: true, Parts: make([]model.SerialPart, 3)}
	quiet := model.Season{ID: 1, Quiet: true, From: day(2).Add(-12 * time.Hour), To: day(5).Add(-12 * time.Hour)} // days 2, 3 and 4
	late := model.Season{ID: 2, From: quiet.From, To: quiet.To, Playlists: []model.SeasonPlaylist{{PlaylistID: pl.ID, On: true, Own: true, Times: []model.ScheduleItem{{StartTime: 2300, EndTime: 2330, LoopOnce: true}}}}}
	for _, c := range []struct {
		why        string
		l          []model.Season
		next, last time.Time
	}{
		{"as usual", nil, day(1), day(3)},
		{"the usual music stops", []model.Season{quiet}, day(1), day(6)},
		{"at another time", []model.Season{late}, day(1), day(3).Add(2 * time.Hour)},
		{"over already", []model.Season{{ID: 3, Quiet: true, From: day(-9), To: day(-5)}}, day(1), day(3)},
	} {
		e.seasons.Store(&c.l)
		next, last := a.SerialDates(s)
		if next == nil || last == nil || !next.Equal(c.next) || !last.Equal(c.last) {
			t.Errorf("%s: %v – %v, want %v – %v", c.why, next, last, c.next, c.last)
		}
	}
}

// A period keeps a serial and a show in pieces on air. Once they have nothing more to play they are over, also for the period: without
// their times they would play at any hour, until it ends.
func TestDBNothingPlaysForeverInASeason(t *testing.T) {
	a, e := trial(t)
	a.DB.Where("station_id = ?", e.id).Delete(&model.Playlist{})
	ms := e.music(t, 2, 1500)
	now := time.Now()
	day := now.In(e.Loc()).AddDate(0, 0, 1).Format(time.DateOnly)
	list := func(name string, m model.Media, end string) *model.Playlist {
		p := &model.Playlist{StationID: e.id, Name: name, IsEnabled: true, Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderSequential, Weight: 25, Interrupt: true, Schedule: []model.ScheduleItem{{StartTime: 2100, EndTime: 2130, StartDate: day, EndDate: end, LoopOnce: true}}}
		if err := a.DB.Create(p).Error; err != nil {
			t.Fatal(err)
		}
		if err := a.DB.Create(&model.PlaylistMedia{PlaylistID: p.ID, MediaID: m.ID, Position: 1, Pending: true}).Error; err != nil {
			t.Fatal(err)
		}
		return p
	}
	novel, pieces := list("The novel", ms[0], ""), list("In pieces", ms[1], day)
	s := &model.Serial{StationID: e.id, Title: "The novel", PlaylistID: &novel.ID, FileID: &ms[0].ID, Time: 2100, Begins: day, Days: []int{}, IsOn: true, State: "ready", Parts: make([]model.SerialPart, 3)}
	at := now.AddDate(0, 0, 1)
	p := &model.PreparedShow{StationID: e.id, Title: "In pieces", PlaylistID: &pieces.ID, MediaID: &ms[1].ID, AirAt: &at}
	for _, x := range []any{s, p} {
		if err := a.DB.Create(x).Error; err != nil {
			t.Fatal(err)
		}
	}
	on := func(id uint) model.SeasonPlaylist { return model.SeasonPlaylist{PlaylistID: id, On: true} }
	l := []model.Season{{ID: 1, Quiet: true, From: now.Add(-time.Hour), To: now.AddDate(0, 0, 20), Playlists: []model.SeasonPlaylist{on(novel.ID), on(pieces.ID)}}}
	e.seasons.Store(&l)
	known := func() (n int) {
		pls, err := e.readPlaylists()
		if err != nil {
			t.Fatal(err)
		}
		pl := e.planner(pls, nil)
		pl.turn(now)
		for _, k := range pl.next(now) {
			t.Errorf("%q plays at an hour that is not its own", k.Playlist.Name)
		}
		return len(pls)
	}
	if n := known(); n != 2 {
		t.Errorf("the AutoDJ knows %d of the two that are to come", n)
	}
	s.Next, s.IsOn, p.AirAt = 3, false, nil // the last part has been heard, and the show was taken off
	a.DB.Model(s).Select("Next", "IsOn").Updates(s)
	a.DB.Model(p).Select("AirAt").Updates(p)
	if err := errors.Join(a.airSerial(s), a.AirShow(p)); err != nil {
		t.Fatal(err)
	}
	known()
	e.markPlaylists(now)
	var n int64
	if a.DB.Model(&model.Playlist{}).Where("station_id = ? AND season_on", e.id).Count(&n); n > 0 {
		t.Errorf("%d of them still count as on air", n)
	}
}
