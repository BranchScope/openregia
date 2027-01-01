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
