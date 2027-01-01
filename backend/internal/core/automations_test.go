package core

import (
	"testing"
	"time"

	"openregia/internal/model"
)

// A minute can pass without anybody looking: an update, a slow database. What had to start in it starts late, and only once.
func TestLastClock(t *testing.T) {
	day := func(s string) time.Time { at, _ := time.Parse("2006-01-02 15:04:05", s); return at }
	x := model.Automation{Clock: 1830}
	for _, c := range []struct {
		now, after string
		days       []int
		want       string
	}{
		{"2027-01-01 18:30:40", "2027-01-01 18:29:40", nil, "2027-01-01 18:30:00"},
		{"2027-01-01 18:32:10", "2027-01-01 18:29:40", nil, "2027-01-01 18:30:00"}, // two minutes skipped
		{"2027-01-01 18:31:40", "2027-01-01 18:30:40", nil, ""},                    // it has already started
		{"2027-01-01 18:29:59", "2027-01-01 18:28:59", nil, ""},
		{"2027-01-01 18:30:40", "2027-01-01 18:29:40", []int{5}, "2027-01-01 18:30:00"}, // a Friday
		{"2027-01-01 18:30:40", "2027-01-01 18:29:40", []int{6, 7}, ""},
	} {
		x.Days = c.days
		if got := lastClock(&x, day(c.now), day(c.after)); got != day(c.want) {
			t.Errorf("%s after %s %v: %v", c.now, c.after, c.days, got)
		}
	}
	x.Clock = 2359 // over midnight it was still yesterday
	if x.Days = []int{5}; lastClock(&x, day("2027-01-02 00:00:30"), day("2027-01-01 23:58:30")) != day("2027-01-01 23:59:00") {
		t.Error("over midnight")
	}
}

// On the two nights in which the clocks change, what is due every day at that hour happens all the same, and once.
func TestClocksChange(t *testing.T) {
	for _, c := range []struct {
		zone, from string
		clock      int
		want       string
	}{
		{"Europe/Rome", "2027-03-27 23:00", 230, "2027-03-28T03:00:00+02:00"}, // half past two does not exist
		{"Europe/Rome", "2027-03-27 23:00", 200, "2027-03-28T03:00:00+02:00"},
		{"Europe/Rome", "2027-03-27 23:00", 300, "2027-03-28T03:00:00+02:00"},
		{"Europe/Rome", "2027-10-30 23:00", 230, "2027-10-31T02:30:00+02:00"}, // it comes twice
		{"Europe/Rome", "2027-10-30 23:00", 300, "2027-10-31T03:00:00+01:00"},
		{"America/New_York", "2027-03-13 22:00", 215, "2027-03-14T03:00:00-04:00"},
		{"America/New_York", "2027-11-06 22:00", 115, "2027-11-07T01:15:00-04:00"},
		{"Australia/Lord_Howe", "2027-04-03 22:00", 145, "2027-04-04T01:45:00+11:00"}, // half an hour
		{"Asia/Tokyo", "2027-03-27 23:00", 230, "2027-03-28T02:30:00+09:00"},
	} {
		loc, err := time.LoadLocation(c.zone)
		if err != nil {
			t.Fatal(err)
		}
		from, _ := time.ParseInLocation("2006-01-02 15:04", c.from, loc)
		x := model.Automation{Clock: c.clock, Days: []int{7}}
		var got []string
		for now := from; now.Before(from.Add(10 * time.Hour)); now = now.Add(time.Minute) { // as runClocks does
			if at := lastClock(&x, now.Add(20*time.Second), now.Add(-40*time.Second)); !at.IsZero() {
				got = append(got, at.Format(time.RFC3339))
			}
		}
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("%s %04d: %v, want %s", c.zone, c.clock, got, c.want)
		}
	}
}
