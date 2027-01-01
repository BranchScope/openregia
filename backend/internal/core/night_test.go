package core

import (
	"testing"
	"time"
)

func TestByItself(t *testing.T) {
	news := []News{{Version: "2.0.0"}, {Version: "1.15.0"}, {Version: "1.14.2"}, {Version: "1.14.1"}, {Version: "1.13.9"}}
	for _, x := range []struct {
		now, mode string
		refused   []string
		want      string
	}{
		{"1.14.0", "", nil, ""},
		{"1.14.0", "fixes", nil, "1.14.2"},
		{"1.14.0", "all", nil, "1.15.0"},
		{"1.14.0", "all", []string{"1.15.0"}, "1.14.2"},
		{"1.14.0", "fixes", []string{"1.14.2", "1.14.1"}, ""},
		{"1.1.0", "fixes", nil, ""}, // 1.1 is not 1.14
		{"1.14.2", "fixes", nil, ""},
		{"dev", "all", nil, ""},
	} {
		if got := byItself(x.now, x.mode, news, x.refused); got != x.want {
			t.Errorf("%s %q without %v: %q instead of %q", x.now, x.mode, x.refused, got, x.want)
		}
	}
}

func TestQuietHour(t *testing.T) {
	var people [24]float64
	for h := range people {
		people[h] = 100
	}
	people[4], people[3], people[23] = 1, 2, 50
	for _, x := range []struct {
		now      string
		from, to int
		want     string
	}{
		{"01 14:00", 2, 6, "02 04:03"},
		{"01 01:00", 2, 6, "01 04:03"},
		{"01 04:20", 2, 6, "01 04:03"}, // it is now
		{"01 04:58", 2, 6, "01 05:03"}, // that hour was not good: the best of what is left
		{"01 05:58", 2, 6, "02 04:03"},
		{"01 12:00", 23, 3, "01 23:03"}, // across midnight
		{"01 23:58", 23, 3, "02 00:03"},
		{"01 12:00", 23, 5, "02 04:03"},
		{"01 12:00", 0, 0, "02 04:03"}, // the whole day
	} {
		now, _ := time.Parse("2006-01-02 15:04", "2027-06-"+x.now)
		if got := quietHour(now, x.from, x.to, people).Format("02 15:04"); got != x.want {
			t.Errorf("%s between %d and %d: %s instead of %s", x.now, x.from, x.to, got, x.want)
		}
	}
}
