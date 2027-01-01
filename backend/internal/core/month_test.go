package core

import (
	"testing"
	"time"

	"openregia/internal/model"
)

func TestMonthSpan(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Skip(err)
	}
	now := time.Date(2026, 4, 10, 15, 0, 0, 0, rome)
	from, to, over, err := monthSpan("2026-03", now)
	if err != nil || !over || to.Sub(from) != 31*24*time.Hour-time.Hour { // the clocks change on the 29th
		t.Errorf("March: %v %v %v %v", from, to, over, err)
	}
	if from, to, over, err = monthSpan("2026-04", now); err != nil || over || !to.Equal(now) || from.Day() != 1 {
		t.Errorf("the month in progress: %v %v %v %v", from, to, over, err)
	}
	for _, m := range []string{"2026-05", "2026-13", "", "april"} {
		if _, _, _, err := monthSpan(m, now); err == nil {
			t.Errorf("%q was taken", m)
		}
	}
}

func TestMonthDue(t *testing.T) {
	for _, x := range []struct {
		now    time.Time
		month  string
		passed bool
	}{
		{time.Date(2027, 1, 1, 7, 59, 0, 0, time.UTC), "2026-12", false},
		{time.Date(2027, 1, 1, 8, 0, 0, 0, time.UTC), "2026-12", true},
		{time.Date(2027, 1, 31, 23, 0, 0, 0, time.UTC), "2026-12", true},
		{time.Date(2027, 3, 31, 12, 0, 0, 0, time.UTC), "2027-02", true}, // not every month has a 31st
	} {
		if m, due := monthDue(x.now); m != x.month || !x.now.Before(due) != x.passed {
			t.Errorf("%v: %s, %v", x.now, m, due)
		}
	}
}

func TestMonthRetry(t *testing.T) {
	at, before := time.Date(2027, 1, 1, 8, 0, 0, 0, time.UTC), time.Duration(0)
	if !retryAt(&model.MonthSent{}).IsZero() {
		t.Error("what was never tried waits")
	}
	total := time.Duration(0)
	for n := 1; n < monthTries; n++ {
		w := retryAt(&model.MonthSent{TriedAt: &at, Tries: n}).Sub(at)
		if w < before || w < 10*time.Minute || w > 6*time.Hour {
			t.Errorf("after %d tries it waits %v", n, w)
		}
		before = w
		total += w
	}
	if total < 30*time.Hour {
		t.Errorf("it gives up after %v", total)
	}
}

func TestFigure(t *testing.T) {
	for _, x := range []struct {
		lang string
		n    float64
		want string
	}{{"en", 0, "0"}, {"en", 1.25, "1.2"}, {"en", 9.96, "10"}, {"en", 999.6, "1000"}, {"en", 12345.4, "12,345"}, {"en", 1234567, "1,234,567"}} {
		if s := figure(x.lang, x.n); s != x.want {
			t.Errorf("%v in %s: %q, not %q", x.n, x.lang, s, x.want)
		}
	}
}
