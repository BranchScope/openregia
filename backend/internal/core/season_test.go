package core

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

func rome(t *testing.T) *time.Location {
	loc, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestSeasonSpan(t *testing.T) {
	loc := rome(t)
	for _, c := range []struct {
		from     string
		at       int
		to       string
		till     int
		want, by string
	}{
		{"2026-12-08", 0, "2027-01-06", 0, "2026-12-08T00:00:00+01:00", "2027-01-07T00:00:00+01:00"}, // the last day is whole
		{"2026-12-08", 1800, "2026-12-08", 2330, "2026-12-08T18:00:00+01:00", "2026-12-08T23:30:00+01:00"},
		{"2027-03-27", 0, "2027-03-28", 0, "2027-03-27T00:00:00+01:00", "2027-03-29T00:00:00+02:00"},     // 47 hours
		{"2027-03-28", 230, "2027-03-28", 600, "2027-03-28T03:00:00+02:00", "2027-03-28T06:00:00+02:00"}, // half past two does not exist
		{"2026-12-08", 1800, "2026-12-08", 1700, "", ""},
		{"2026-12-08", 0, "2026-12-07", 0, "", ""},
		{"2026-12-08", 0, "2028-12-08", 0, "", ""},
		{"", 0, "2026-12-07", 0, "", ""},
		{"2026-02-31", 0, "2026-12-07", 0, "", ""},
	} {
		from, to, err := SeasonSpan(&model.Season{StartDate: c.from, StartTime: c.at, EndDate: c.to, EndTime: c.till}, loc)
		if (err == nil) != (c.want != "") || err == nil && (from.Format(time.RFC3339) != c.want || to.Format(time.RFC3339) != c.by) {
			t.Errorf("%s %d – %s %d: %s %s %v", c.from, c.at, c.to, c.till, from.Format(time.RFC3339), to.Format(time.RFC3339), err)
		}
	}
}

func period(t *testing.T, id uint, from, to string, s model.Season) model.Season {
	loc := rome(t)
	s.ID = id
	s.From, _ = time.ParseInLocation("2006-01-02 15:04", from, loc)
	s.To, _ = time.ParseInLocation("2006-01-02 15:04", to, loc)
	return s
}

// The programming during a period, and the same as before once it is over: even with one inside the other.
func TestSeasonComesAndGoes(t *testing.T) {
	loc := rome(t)
	evening := []model.ScheduleItem{{StartTime: 2000, EndTime: 2200}}
	l := []model.Season{
		period(t, 1, "2026-12-08 00:00", "2027-01-07 00:00", model.Season{Quiet: true, Playlists: []model.SeasonPlaylist{{PlaylistID: 2, On: true}, {PlaylistID: 3, On: true, Own: true, Times: []model.ScheduleItem{{StartTime: 1000, EndTime: 1200}}}}}),
		period(t, 2, "2026-12-31 20:00", "2027-01-01 06:00", model.Season{Playlists: []model.SeasonPlaylist{{PlaylistID: 2}, {PlaylistID: 4, On: true}}}),
	}
	read := func() []*model.Playlist {
		pls := []*model.Playlist{{ID: 1, IsEnabled: true}, {ID: 2}, {ID: 3, IsEnabled: true, Schedule: evening}, {ID: 4}, {ID: 5, IsEnabled: true, IsJingle: true}}
		for _, p := range pls {
			wearPlaylist(p, l)
		}
		return pls
	}
	kept := read()
	for _, c := range []struct{ at, want string }{
		{"2026-12-07 23:59", "1 3@2000 5"},
		{"2026-12-08 00:00", "2 3@1000 5"},
		{"2026-12-31 19:59", "2 3@1000 5"},
		{"2026-12-31 20:00", "3@1000 4 5"},
		{"2027-01-01 06:00", "2 3@1000 5"},
		{"2027-01-07 00:00", "1 3@2000 5"},
		{"2026-12-10 12:00", "2 3@1000 5"}, // and back, as a rehearsal does
	} {
		at, _ := time.ParseInLocation("2006-01-02 15:04", c.at, loc)
		for name, pls := range map[string][]*model.Playlist{"new": read(), "the same ones": kept} {
			var got []string
			for _, p := range todays(pls, nil, at) {
				if s := fmt.Sprint(p.ID); len(p.Schedule) > 0 {
					got = append(got, s+"@"+fmt.Sprint(p.Schedule[0].StartTime))
				} else {
					got = append(got, s)
				}
			}
			if strings.Join(got, " ") != c.want {
				t.Errorf("%s, %s: got %v, want %s", c.at, name, got, c.want)
			}
		}
	}
	if pls := []*model.Playlist{{ID: 1, IsEnabled: true}}; &dressed(pls, time.Now())[0] != &pls[0] {
		t.Error("without periods nothing should be copied")
	}
}

// What somebody put on a date of its own, such as a show recorded in pieces, is not the usual music: it goes on air also when that stops.
func TestSeasonLeavesDates(t *testing.T) {
	day := func(from, to string) []model.ScheduleItem {
		return []model.ScheduleItem{{StartTime: 2100, EndTime: 2200, StartDate: from, EndDate: to, LoopOnce: true}}
	}
	l := []model.Season{period(t, 1, "2026-12-08 00:00", "2027-01-07 00:00", model.Season{Quiet: true, Playlists: []model.SeasonPlaylist{{PlaylistID: 2, On: true}, {PlaylistID: 5}}})}
	at, _ := time.ParseInLocation("2006-01-02 15:04", "2026-12-20 21:10", rome(t))
	for _, c := range []struct {
		why  string
		p    model.Playlist
		want bool
	}{
		{"the usual music", model.Playlist{ID: 1}, false},
		{"on one date", model.Playlist{ID: 3, Schedule: day("2026-12-20", "2026-12-20")}, true},
		{"on one date, and every week", model.Playlist{ID: 4, Schedule: append(day("2026-12-20", "2026-12-20"), model.ScheduleItem{StartTime: 2000, EndTime: 2200})}, false},
		{"turned off by name", model.Playlist{ID: 5, Schedule: day("2026-12-20", "2026-12-20")}, false},
		{"for months", model.Playlist{ID: 6, Schedule: day("2026-10-01", "2026-12-31")}, false},
	} {
		p := c.p
		p.IsEnabled = true
		if wearPlaylist(&p, l); (len(todays([]*model.Playlist{&p}, nil, at)) == 1) != c.want {
			t.Errorf("%s: on air %v, want %v", c.why, !c.want, c.want)
		}
	}
}

func TestSeasonClocks(t *testing.T) {
	all := make([]int, 168)
	for i := range all {
		all[i] = i
	}
	clocks := []*model.Clock{{ID: 1, Hours: all, IsEnabled: true}, {ID: 2, Hours: []int{10}}, {ID: 3, Hours: []int{11}, IsEnabled: true}}
	l := []model.Season{period(t, 1, "2026-12-07 00:00", "2026-12-08 00:00", model.Season{Clocks: []model.SeasonClock{{ClockID: 2, On: true}, {ClockID: 3}}})}
	for _, c := range clocks {
		wearClock(c, l)
	}
	for when, want := range map[string]uint{"2026-12-07 10:20": 2, "2026-12-07 11:20": 1, "2026-12-14 10:20": 1} { // Mondays
		at, _ := time.ParseInLocation("2006-01-02 15:04", when, rome(t))
		if h, ok := clockAt(clocks, nil, at); !ok || h.ID != want {
			t.Errorf("%s: clock %v, want %d", when, h.Clock, want)
		}
	}
}

// What the calendar shows: the times are cut where the period begins and ends.
func TestSeasonSlots(t *testing.T) {
	loc := rome(t)
	at := func(s string) time.Time { x, _ := time.ParseInLocation("2006-01-02 15:04", s, loc); return x }
	show := func(l []SeasonSlot) (out []string) {
		for _, s := range l {
			x := s.Start.Format("02 15:04") + "-" + s.End.Format("02 15:04")
			if !s.On {
				x += " off"
			}
			out = append(out, x)
		}
		return out
	}
	night := []model.ScheduleItem{{StartTime: 2200, EndTime: 200}}
	p := &model.Playlist{ID: 1, IsEnabled: true, Schedule: night}
	l := []model.Season{period(t, 1, "2026-12-08 00:00", "2026-12-09 23:00", model.Season{Playlists: []model.SeasonPlaylist{{PlaylistID: 1}}})}
	wearPlaylist(p, l)
	if got, want := show(PlaylistSlots(p, at("2026-12-07 12:00"), at("2026-12-11 12:00"))), []string{"07 22:00-08 00:00", "09 23:00-10 02:00", "10 22:00-11 02:00"}; !slices.Equal(got, want) {
		t.Errorf("turned off: %v, want %v", got, want)
	}
	p = &model.Playlist{ID: 1, Schedule: night}
	l = []model.Season{period(t, 1, "2026-12-08 00:00", "2026-12-09 00:00", model.Season{Playlists: []model.SeasonPlaylist{{PlaylistID: 1, On: true, Own: true, Times: []model.ScheduleItem{{StartTime: 800, EndTime: 900}}}}})}
	wearPlaylist(p, l)
	if got, want := show(PlaylistSlots(p, at("2026-12-07 12:00"), at("2026-12-09 12:00"))), []string{"07 22:00-08 00:00 off", "08 08:00-08 09:00", "09 00:00-09 02:00 off"}; !slices.Equal(got, want) {
		t.Errorf("turned on: %v, want %v", got, want)
	}
	// A period that says nothing of the times does not cut what goes on.
	p = &model.Playlist{ID: 1, IsEnabled: true, Schedule: night}
	l = []model.Season{period(t, 1, "2026-12-08 00:00", "2026-12-09 00:00", model.Season{Playlists: []model.SeasonPlaylist{{PlaylistID: 1, On: true}}})}
	wearPlaylist(p, l)
	if got, want := show(PlaylistSlots(p, at("2026-12-07 12:00"), at("2026-12-08 12:00"))), []string{"07 22:00-08 02:00"}; !slices.Equal(got, want) {
		t.Errorf("as usual: %v, want %v", got, want)
	}
	event := uint(7)
	d := &model.Streamer{ID: 3, Schedule: []model.ScheduleItem{{StartTime: 2100, EndTime: 2200}, {StartTime: 1500, EndTime: 1600, StartDate: "2026-12-08", EndDate: "2026-12-08", EventID: &event}}}
	l = []model.Season{period(t, 1, "2026-12-08 00:00", "2026-12-09 00:00", model.Season{DJs: []model.SeasonDJ{{StreamerID: 3}}})}
	var got []string
	for _, s := range DJSlots(d, l, at("2026-12-07 12:00"), at("2026-12-10 12:00")) {
		got = append(got, s.Start.Format("02 15:04"))
	}
	if want := []string{"07 21:00", "08 15:00", "09 21:00"}; !slices.Equal(got, want) { // the turn is off, the event is not
		t.Errorf("turns: %v, want %v", got, want)
	}
}

// The check-up looks at the coming week as it will be: a period that leaves hours without music is told before, and one that is about to end does not worry anybody.
func TestDBGapsDuringASeason(t *testing.T) {
	a, e := trial(t)
	now := time.Now().In(e.Loc()).Truncate(time.Hour)
	clock := func(h int) int { return now.Add(time.Duration(h)*time.Hour).Hour() * 100 }
	ms := e.music(t, 20, 200)
	list := func(name string, on bool, times ...model.ScheduleItem) uint {
		p := &model.Playlist{StationID: e.id, Name: name, IsEnabled: on, Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderShuffle, Schedule: times}
		if err := a.DB.Create(p).Error; err != nil {
			t.Fatal(err)
		}
		for _, m := range ms {
			if err := a.DB.Create(&model.PlaylistMedia{PlaylistID: p.ID, MediaID: m.ID}).Error; err != nil {
				t.Fatal(err)
			}
		}
		return p.ID
	}
	a.DB.Where("station_id = ?", e.id).Delete(&model.Playlist{})
	list("Usual", true)
	feast := list("Feast", false)
	some := []model.ScheduleItem{{StartTime: clock(-1), EndTime: clock(3)}}
	quiet := func(from, to time.Time, own bool) []model.Season {
		x := model.SeasonPlaylist{PlaylistID: feast, On: true, Own: own}
		if own {
			x.Times = some
		}
		return []model.Season{{ID: 1, Quiet: true, From: from, To: to, Playlists: []model.SeasonPlaylist{x}}}
	}
	for _, c := range []struct {
		why string
		l   []model.Season
		gap bool
	}{
		{"no period", nil, false},
		{"one that is about to end", quiet(now.Add(-24*time.Hour), now.Add(2*time.Hour), true), false},
		{"one tomorrow, with music all the time", quiet(now.Add(24*time.Hour), now.Add(72*time.Hour), false), false},
		{"one tomorrow, with music for four hours a day", quiet(now.Add(24*time.Hour), now.Add(72*time.Hour), true), true},
		{"the same, next month", quiet(now.Add(24*30*time.Hour), now.Add(24*33*time.Hour), true), false},
	} {
		e.seasons.Store(&c.l)
		e.markPlaylists(time.Now())
		got := slices.ContainsFunc(e.Health(), func(x Check) bool { return x.Title == i18n.Note("theres_a_gap_in_the_schedule") })
		if got != c.gap {
			t.Errorf("%s: a gap %v, want %v", c.why, got, c.gap)
		}
	}
}
