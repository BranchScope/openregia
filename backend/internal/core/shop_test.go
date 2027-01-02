package core

import (
	"testing"
	"time"

	"openregia/internal/model"
)

func TestShopHours(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	at := func(d, h, m int) time.Time { return time.Date(2027, 3, d, h, m, 0, 0, rome) } // 1 March 2027 is a Monday, 28 the day the clocks change
	week := []model.ShopHours{{Days: []int{1, 2, 3, 4, 5}, From: 900, To: 1300}, {Days: []int{1, 2, 3, 4, 5}, From: 1300, To: 1900}, {Days: []int{6}, From: 2200, To: 200}}
	for _, x := range []struct {
		now          time.Time
		open         bool
		since, until time.Time
	}{
		{at(1, 8, 59), false, at(-0, 2, 0), at(1, 9, 0)},
		{at(1, 9, 0), true, at(1, 9, 0), at(1, 19, 0)}, // two stretches that touch are one
		{at(1, 19, 0), false, at(1, 19, 0), at(2, 9, 0)},
		{at(7, 1, 30), true, at(6, 22, 0), at(7, 2, 0)}, // Sunday night, from Saturday evening
		{at(7, 2, 0), false, at(7, 2, 0), at(8, 9, 0)},
		{at(28, 1, 59), true, at(27, 22, 0), at(28, 3, 0)}, // two o'clock does not exist that night
	} {
		open, since, until := shopOpen(week, x.now)
		if open != x.open || !until.Equal(x.until) || x.now.Day() != 1 && !since.Equal(x.since) {
			t.Errorf("%v: open %v since %v until %v", x.now, open, since, until)
		}
	}
	if open, _, until := shopOpen(nil, at(1, 3, 0)); !open || !until.IsZero() {
		t.Error("without hours it always plays")
	}
	if open, _, until := shopOpen([]model.ShopHours{{From: 800, To: 800}}, at(1, 3, 0)); !open || until.Before(at(8, 0, 0)) {
		t.Error("the same hour twice is all day", open, until)
	}
}

func TestSayTimes(t *testing.T) {
	day := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	count := func(s model.ShopSay, from, to time.Time) int { return len(sayTimes(&s, from, to)) }
	next := day.AddDate(0, 0, 1)
	for name, x := range map[string]struct{ got, want int }{
		"at its hours":                  {count(model.ShopSay{At: []int{1000, 1730}}, day, next), 2},
		"only on its days":              {count(model.ShopSay{At: []int{1000}, Days: []int{2}}, day, next), 0},
		"every twenty minutes, all day": {count(model.ShopSay{Every: 20}, day, next), 72},
		"from nine to eleven":           {count(model.ShopSay{Every: 30, From: 900, To: 1100}, day, next), 4},
		"over midnight":                 {count(model.ShopSay{Every: 60, From: 2200, To: 200, Days: []int{1}}, day, next.Add(6*time.Hour)), 4},
		"too often":                     {count(model.ShopSay{Every: 1}, day, next), 0},
	} {
		if x.got != x.want {
			t.Errorf("%s: %d, not %d", name, x.got, x.want)
		}
	}
}

func TestShopSilent(t *testing.T) {
	now := time.Date(2027, 3, 1, 10, 0, 0, 0, time.UTC)
	ago := func(m int) *time.Time { x := now.Add(-time.Duration(m) * time.Minute); return &x }
	hours := []model.ShopHours{{From: 900, To: 1900}}
	for name, x := range map[string]struct {
		p    model.ShopPlace
		from *time.Time
		want bool
	}{
		"never opened":                   {model.ShopPlace{Silent: 10}, ago(900), false},
		"opened, and it never played":    {model.ShopPlace{Silent: 10, SeenAt: ago(11)}, ago(900), true},
		"it plays":                       {model.ShopPlace{Silent: 10, SeenAt: ago(0), PlayedAt: ago(0)}, ago(900), false},
		"for nine minutes":               {model.ShopPlace{Silent: 10, SeenAt: ago(0), PlayedAt: ago(9)}, ago(900), false},
		"for ten minutes":                {model.ShopPlace{Silent: 10, SeenAt: ago(0), PlayedAt: ago(10)}, ago(900), true},
		"it opened an hour ago":          {model.ShopPlace{Silent: 61, SeenAt: ago(700), PlayedAt: ago(700), Hours: hours}, ago(900), false},
		"since it opened":                {model.ShopPlace{Silent: 60, SeenAt: ago(700), PlayedAt: ago(700), Hours: hours}, ago(900), true},
		"the station came back just now": {model.ShopPlace{Silent: 10, SeenAt: ago(700), PlayedAt: ago(700)}, ago(3), false},
		"nobody wants to know":           {model.ShopPlace{SeenAt: ago(700), PlayedAt: ago(700)}, ago(900), false},
		"it is closed":                   {model.ShopPlace{Silent: 10, SeenAt: ago(700), PlayedAt: ago(700), Hours: []model.ShopHours{{From: 1100, To: 1200}}}, ago(900), false},
	} {
		if _, got := shopSilent(&x.p, now, *x.from); got != x.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	if s, v := shopState([]ShopReport{{State: "hand"}, {State: "on", Volume: .4}}); s != "on" || v != .4 {
		t.Error("one that plays is enough", s, v)
	}
	if s, _ := shopState([]ShopReport{{State: "on"}}); s != "mute" {
		t.Error("at volume zero it does not play", s)
	}
}
