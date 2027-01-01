package core

import (
	"testing"
	"time"
)

func TestNumbersSpan(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	now := time.Date(2027, 4, 10, 15, 0, 0, 0, rome) // the clocks changed on March 28
	for _, c := range []struct {
		name  string
		began time.Time
		kept  int
		from  string
		days  int
	}{
		{"thirty days that are over", now.AddDate(-1, 0, 0), 0, "2027-03-11", 30},
		{"only what is remembered", now.AddDate(-1, 0, 0), 8, "2027-04-03", 7},
		{"a station of last week, without the day it began", now.AddDate(0, 0, -7), 90, "2027-04-04", 6},
		{"a station that nobody heard yet", time.Time{}, 0, "2027-04-10", 0},
		{"a station of this morning", now.Add(-5 * time.Hour), 0, "2027-04-10", 0},
	} {
		from, to, days := numbersSpan(now, c.began, c.kept)
		if from.Format("2006-01-02") != c.from || days != c.days || to.Format("2006-01-02 15:04") != "2027-04-10 00:00" {
			t.Errorf("%s: %v %v %d", c.name, from, to, days)
		}
	}
}
