package schedule

import (
	"testing"
	"time"

	"openregia/internal/model"
)

func rome(t *testing.T, s string) time.Time {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestActive(t *testing.T) {
	night := []model.ScheduleItem{{StartTime: 2200, EndTime: 200, Days: []int{5}}} // Friday night
	day := []model.ScheduleItem{{StartTime: 900, EndTime: 1200}}
	point := []model.ScheduleItem{{StartTime: 1800, EndTime: 1800}}
	dated := []model.ScheduleItem{{StartTime: 2300, EndTime: 100, StartDate: "2026-12-31", EndDate: "2026-12-31"}}
	cases := []struct {
		name  string
		items []model.ScheduleItem
		at    string
		want  bool
	}{
		{"friday evening", night, "2026-12-25 23:00", true},
		{"after midnight it is still friday's slot", night, "2026-12-26 01:30", true},
		{"the night before is not friday", night, "2026-12-25 01:30", false},
		{"over", night, "2026-12-26 02:00", false},
		{"start included", day, "2026-12-29 09:00", true},
		{"end excluded", day, "2026-12-29 12:00", false},
		{"single time", point, "2026-12-29 18:05", true},
		{"single time already past", point, "2026-12-29 18:20", false},
		{"across New Year's Eve", dated, "2027-01-01 00:30", true},
		{"New Year's Eve over", dated, "2027-01-01 23:30", false},
	}
	for _, c := range cases {
		if got := Active(c.items, rome(t, c.at)); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestDST(t *testing.T) {
	// March 28, 2027: at 2:00 the clock moves to 3:00. A 1-4 slot lasts two real hours.
	o, ok := OnDay(model.ScheduleItem{StartTime: 100, EndTime: 400}, rome(t, "2027-03-28 12:00"))
	if !ok || o.End.Sub(o.Start) != 2*time.Hour {
		t.Fatalf("length with daylight saving time: %v", o.End.Sub(o.Start))
	}
}

func TestBetween(t *testing.T) {
	items := []model.ScheduleItem{{StartTime: 2200, EndTime: 200}}
	got := Between(items, rome(t, "2026-12-29 00:00"), rome(t, "2026-12-30 00:00"))
	if len(got) != 2 { // the one started the evening before and the evening's one
		t.Fatalf("expected 2 slots, got %d", len(got))
	}
}
