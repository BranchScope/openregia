package core

import (
	"testing"
	"time"

	"openregia/internal/model"
)

func TestCastTimes(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Skip(err)
	}
	c := &model.Newscast{Times: []int{1830, 730, 1230}, Days: []int{1, 2, 3, 4, 5}}
	at := func(s string) time.Time {
		x, err := time.ParseInLocation("2006-01-02 15:04", s, rome)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	same := func(what string, got []time.Time, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: %v, not %v", what, got, want)
		}
		for i := range want {
			if !got[i].Equal(at(want[i])) {
				t.Fatalf("%s: %v, not %v", what, got, want)
			}
		}
	}
	friday := at("2027-01-08 12:25")
	same("the next minutes", castTimes(c, friday, friday.Add(10*time.Minute)), "2027-01-08 12:30")
	same("a weekend without news", castTimes(c, friday.Add(time.Hour), friday.AddDate(0, 0, 3)), "2027-01-08 18:30", "2027-01-11 07:30")
	// The clocks change on the night of March 28: half past seven is still half past seven.
	c.Days = nil
	same("the day the clocks change", castTimes(c, at("2027-03-27 23:00"), at("2027-03-28 09:00")), "2027-03-28 07:30")
	c.Times = []int{5}
	same("just after midnight", castTimes(c, at("2027-01-08 23:58"), at("2027-01-09 00:08")), "2027-01-09 00:05")
}

func TestCastDue(t *testing.T) {
	noon := time.Date(2027, 1, 8, 12, 0, 0, 0, time.UTC)
	c := &model.Newscast{Times: []int{1200}}
	for _, x := range []struct {
		after time.Duration
		last  time.Duration // from noon. 0: never
		due   bool
	}{{-time.Minute, 0, false}, {0, 0, true}, {9 * time.Minute, 0, true}, {11 * time.Minute, 0, false}, {time.Minute, time.Nanosecond, false}, {time.Minute, -24 * time.Hour, true}} {
		c.LastAt = nil
		if x.last != 0 {
			c.LastAt = new(noon.Add(x.last))
		}
		if _, ok := castDue(c, noon.Add(x.after)); ok != x.due {
			t.Errorf("%v after noon, last %v: %v", x.after, x.last, ok)
		}
	}
}

func TestTakeHolds(t *testing.T) {
	at := time.Date(2027, 1, 8, 12, 0, 0, 0, time.UTC)
	read := &model.NewsTake{News: []model.NewsRead{{ID: 1, Text: "The bridge is open."}, {ID: 2, Text: "Snow tonight."}}}
	now := func(change func(l []model.NewsItem) []model.NewsItem) bool {
		return takeHolds(read, change([]model.NewsItem{{ID: 1, Text: "The bridge is open."}, {ID: 2, Text: "Snow tonight.", ExpiresAt: new(at.Add(time.Hour))}, {ID: 3, Text: "Later."}}), at)
	}
	if !now(func(l []model.NewsItem) []model.NewsItem { return l }) {
		t.Error("a news that came later does not spoil what was read")
	}
	if now(func(l []model.NewsItem) []model.NewsItem { return l[1:] }) {
		t.Error("a news was taken away after it was read")
	}
	if now(func(l []model.NewsItem) []model.NewsItem { l[0].Text = "The bridge is closed."; return l }) {
		t.Error("a news was corrected after it was read")
	}
	if now(func(l []model.NewsItem) []model.NewsItem { l[1].ExpiresAt = new(at); return l }) {
		t.Error("a news expires before the newscast")
	}
}
