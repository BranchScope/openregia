package core

import (
	"maps"
	"strings"
	"testing"
	"time"
)

func TestTrialDue(t *testing.T) {
	now := time.Date(2026, 12, 31, 4, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	const day = 24 * time.Hour
	for _, x := range []struct {
		name       string
		last, made time.Time
		want       bool
	}{
		{"no backup yet", time.Time{}, time.Time{}, false},
		{"the first one, right after it", time.Time{}, ago(5 * time.Minute), false},
		{"the first one", time.Time{}, ago(30 * time.Minute), true},
		{"the first one, in the middle of the day", time.Time{}, ago(10 * time.Hour), false},
		{"yesterday", ago(day), ago(30 * time.Minute), false},
		{"a week ago, a little later in the night", ago(7*day - 20*time.Minute), ago(30 * time.Minute), true},
		{"a week ago, but it is day", ago(8 * day), ago(12 * time.Hour), false},
		{"too long ago: at any hour", ago(11 * day), ago(12 * time.Hour), true},
		{"too long ago, but a backup is about to come", ago(11 * day), ago(5 * time.Minute), false},
	} {
		if got := trialDue(now, x.last, x.made); got != x.want {
			t.Errorf("%s: %v", x.name, got)
		}
	}
}

func TestCopied(t *testing.T) {
	c := copied{rows: map[string]int{}}
	var b strings.Builder
	dump := "CREATE TABLE public.users (\n);\nCOPY public.users (id, name) FROM stdin;\n1\tCOPY public.none (x) FROM stdin;\n2\t" + strings.Repeat("long ", 30000) + "\n\\.\n\nCOPY public.\"order\" (id) FROM stdin;\n\\.\nSELECT 1;\n"
	if err := onlySQL(&b, strings.NewReader(dump), c.line); err != nil {
		t.Fatal(err)
	}
	if want := map[string]int{"users": 2, "order": 0}; !maps.Equal(c.rows, want) {
		t.Errorf("%v instead of %v", c.rows, want)
	}
}
