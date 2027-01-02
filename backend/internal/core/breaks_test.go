package core

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

func TestShowSeasonsInOrder(t *testing.T) {
	for _, c := range []struct {
		in   []model.ShowSeason
		want string
	}{
		{[]model.ShowSeason{{Number: 2, From: "2027-09-15"}, {Number: 1, From: "2026-09-10", To: "2027-06-30", First: 4}}, "1 2026-09-10 2027-06-30 4, 2 2027-09-15  1"},
		{[]model.ShowSeason{{Number: 1, From: "2026-09-10"}, {Number: 2, From: "2027-01-01"}}, "1 2026-09-10 2026-12-31 1, 2 2027-01-01  1"}, // no break between the two
		{[]model.ShowSeason{{Number: 1, From: ""}}, "say_when_each_season_begins"},
		{[]model.ShowSeason{{Number: 1, From: "2026-09-10", To: "2026-09-09"}}, "season_n_ends_before_it_begins"},
		{[]model.ShowSeason{{Number: 1, From: "2026-09-10", To: "soon"}}, "season_n_ends_before_it_begins"},
		{[]model.ShowSeason{{Number: 1, From: "2026-09-10", To: "2026-09-20"}, {Number: 1, From: "2026-10-10"}}, "each_season_has_its_own_number"},
		{[]model.ShowSeason{{Number: 0, From: "2026-09-10"}}, "each_season_has_its_own_number"},
		{[]model.ShowSeason{{Number: 1, From: "2026-09-10", To: "2026-10-20"}, {Number: 2, From: "2026-10-20"}}, "seasons_a_and_b_overlap"},
	} {
		l, err := CheckShowSeasons(c.in)
		var got []string
		for _, s := range l {
			got = append(got, fmt.Sprintf("%d %s %s %d", s.Number, s.From, s.To, s.First))
		}
		if err != nil {
			got = []string{idOf(err)}
		}
		if s := strings.Join(got, ", "); s != c.want {
			t.Errorf("%v: %s", c.in, s)
		}
	}
}

func idOf(err error) string {
	if m, ok := err.(*i18n.Message); ok {
		return m.ID
	}
	return ""
}

// A break begins after the last time of a season, even when this goes past midnight, and ends with the first day of the next one.
func TestBreaksOfAShow(t *testing.T) {
	loc := rome(t)
	sh := &model.Show{ID: 7, Seasons: []model.ShowSeason{{Number: 1, From: "2026-09-10", To: "2027-06-30"}, {Number: 2, From: "2027-09-15", To: "2027-12-31"}}}
	night := []model.ScheduleItem{{StartTime: 2300, EndTime: 100}}
	l := breaksOf(sh, night, loc)
	var got []string
	for _, b := range l {
		got = append(got, fmt.Sprintf("%s %s %v %d", b.From.Format("2006-01-02T15:04"), b.To.Format("2006-01-02T15:04"), b.Never, b.Season))
	}
	want := "0001-01-01T00:00 2026-09-10T01:00 true 1, 2027-07-01T01:00 2027-09-15T01:00 false 2, 2028-01-01T01:00 2078-01-01T01:00 false 0"
	if s := strings.Join(got, ", "); s != want {
		t.Errorf("%s", s)
	}
	at := func(s string) time.Time { v, _ := time.ParseInLocation("2006-01-02 15:04", s, loc); return v }
	for s, on := range map[string]bool{"2027-06-30 23:30": false, "2027-07-01 00:30": false, "2027-07-01 23:30": true, "2027-07-02 00:59": true, "2027-07-02 12:00": false, "2027-09-15 00:30": true, "2027-09-15 23:30": false} {
		if _, ok := l[1].at(at(s)); ok != on {
			t.Errorf("%s: in the place of the show: %v", s, ok)
		}
	}
	if got := breaksOf(&model.Show{Seasons: []model.ShowSeason{{Number: 1, From: "2026-09-10"}}}, nil, loc); len(got) != 1 {
		t.Errorf("a season without an end has a break: %v", got)
	}
}

func TestWhenToTellThatItStartsAgain(t *testing.T) {
	loc := rome(t)
	for _, c := range []struct {
		times       []model.ScheduleItem
		first, tell string
	}{
		{[]model.ScheduleItem{{StartTime: 2100, EndTime: 2300}}, "2027-09-15 21:00", "2027-09-15 09:00"},
		{[]model.ScheduleItem{{StartTime: 700, EndTime: 900}}, "2027-09-15 07:00", "2027-09-14 19:00"},
		{[]model.ScheduleItem{{StartTime: 2100, EndTime: 2300, Days: []int{5}}}, "2027-09-17 21:00", "2027-09-15 09:00"}, // it begins on Wednesday, and it is on Friday
		{nil, "", "2027-09-15 09:00"},
	} {
		sh := &model.Show{Seasons: []model.ShowSeason{{Number: 1, From: "2026-09-10", To: "2027-06-30"}, {Number: 2, From: "2027-09-15"}}}
		b := breaksOf(sh, c.times, loc)[1]
		first, tell := returnTold(&b)
		f := ""
		if !first.IsZero() {
			f = first.Format("2006-01-02 15:04")
		}
		if g := tell.Format("2006-01-02 15:04"); f != c.first || g != c.tell {
			t.Errorf("%v: %s, told at %s", c.times, f, g)
		}
	}
}
