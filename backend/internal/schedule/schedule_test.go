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
	night := []model.ScheduleItem{{StartTime: 2200, EndTime: 200, Days: []int{5}}} // venerdì notte
	day := []model.ScheduleItem{{StartTime: 900, EndTime: 1200}}
	point := []model.ScheduleItem{{StartTime: 1800, EndTime: 1800}}
	dated := []model.ScheduleItem{{StartTime: 2300, EndTime: 100, StartDate: "2026-12-31", EndDate: "2026-12-31"}}
	cases := []struct {
		name  string
		items []model.ScheduleItem
		at    string
		want  bool
	}{
		{"venerdì sera", night, "2026-12-25 23:00", true},
		{"dopo mezzanotte è ancora il turno di venerdì", night, "2026-12-26 01:30", true},
		{"la notte prima non è venerdì", night, "2026-12-25 01:30", false},
		{"finita", night, "2026-12-26 02:00", false},
		{"inizio incluso", day, "2026-12-29 09:00", true},
		{"fine esclusa", day, "2026-12-29 12:00", false},
		{"orario singolo", point, "2026-12-29 18:05", true},
		{"orario singolo passato", point, "2026-12-29 18:20", false},
		{"capodanno a cavallo", dated, "2027-01-01 00:30", true},
		{"capodanno finito", dated, "2027-01-01 23:30", false},
	}
	for _, c := range cases {
		if got := Active(c.items, rome(t, c.at)); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestDST(t *testing.T) {
	// 28 marzo 2027: alle 2:00 si passa alle 3:00. Una fascia 1-4 dura due ore reali.
	o, ok := OnDay(model.ScheduleItem{StartTime: 100, EndTime: 400}, rome(t, "2027-03-28 12:00"))
	if !ok || o.End.Sub(o.Start) != 2*time.Hour {
		t.Fatalf("durata con ora legale: %v", o.End.Sub(o.Start))
	}
}

func TestBetween(t *testing.T) {
	items := []model.ScheduleItem{{StartTime: 2200, EndTime: 200}}
	got := Between(items, rome(t, "2026-12-29 00:00"), rome(t, "2026-12-30 00:00"))
	if len(got) != 2 { // quella iniziata la sera prima e quella della sera
		t.Fatalf("attese 2 fasce, trovate %d", len(got))
	}
}
