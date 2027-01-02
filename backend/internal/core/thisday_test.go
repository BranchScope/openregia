package core

import (
	"strings"
	"testing"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

func TestBackTo(t *testing.T) {
	d := func(s string) time.Time { x, _ := time.Parse(time.DateOnly, s); return x }
	for _, x := range []struct {
		day           string
		years, months int
		want          string
	}{{"2027-01-02", 1, 0, "2026-01-02"}, {"2028-02-29", 1, 0, "2027-02-28"}, {"2027-03-31", 0, 1, "2027-02-28"}, {"2027-01-15", 0, 3, "2026-10-15"}, {"2027-05-31", 0, 6, "2026-11-30"}} {
		if got := backTo(d(x.day), x.years, x.months).Format(time.DateOnly); got != x.want {
			t.Errorf("%s, %d years and %d months before: %s, not %s", x.day, x.years, x.months, got, x.want)
		}
	}
}

func TestAgo(t *testing.T) {
	now := time.Date(2027, 1, 2, 15, 0, 0, 0, time.UTC)
	for _, x := range []struct{ days, years, months int }{{365, 1, 0}, {362, 1, 0}, {368, 1, 0}, {731, 2, 0}, {184, 0, 6}, {31, 0, 1}, {3, 0, 1}} {
		if y, m := ago(now.AddDate(0, 0, -x.days), now); y != x.years || m != x.months {
			t.Errorf("%d days ago: %d years and %d months", x.days, y, m)
		}
	}
}

func TestPastLetter(t *testing.T) {
	i18n.Load("../../../locales")
	m := func(kind, who, title string) PastMoment {
		return PastMoment{Kind: kind, Who: who, Title: title, Hearts: 3}
	}
	l := pastLetter("en", &model.Station{Name: "Radio X"}, []PastDay{
		{Date: "2026-01-02", Moments: []PastMoment{m("clip", "Ann", "The dog"), m("loved", "Band", "Song"), m("first", "B", "C")}},
		{Date: "2025-01-02", Shows: []PastShow{{Who: "Bob"}}},
	})
	if n := strings.Count(l, "\n\n"); n != 3 || !strings.Contains(l, "2026. Ann: The dog") || !strings.Contains(l, "Band – Song") || !strings.Contains(l, "2025. ") || !strings.Contains(l, "Bob") {
		t.Errorf("%d lines: %s", n, l)
	}
}
