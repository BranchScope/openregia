package schedule

import (
	"os"
	"os/exec"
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

// The night the clocks change: a show of the hour that is skipped begins when the clocks jump, one of the hour that happens twice
// begins the first time.
func TestTheNightTheClocksChange(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	for _, x := range []struct {
		day        string
		start, end int
		from, to   string
	}{
		{"2026-03-29", 215, 400, "01:00", "02:00"}, {"2026-03-29", 100, 230, "00:00", "01:00"}, {"2026-03-29", 200, 300, "01:00", "01:00"}, {"2026-03-29", 300, 500, "01:00", "03:00"},
		{"2026-10-25", 200, 300, "00:00", "02:00"}, {"2026-10-25", 230, 400, "00:30", "03:00"}, {"2026-10-25", 100, 200, "23:00", "00:00"}, {"2026-10-25", 300, 400, "02:00", "03:00"},
		{"2026-06-01", 200, 300, "00:00", "01:00"},
	} {
		day, _ := time.ParseInLocation("2006-01-02 15", x.day+" 12", rome)
		o, _ := OnDay(model.ScheduleItem{StartTime: x.start, EndTime: x.end}, day)
		if a, b := o.Start.UTC().Format("15:04"), o.End.UTC().Format("15:04"); a != x.from || b != x.to {
			t.Errorf("%s from %d to %d: from %s to %s UTC instead of %s and %s", x.day, x.start, x.end, a, b, x.from, x.to)
		}
	}
}

// Every quarter of an hour of the days around the changes, in zones with rules of their own (in some it is midnight that is
// skipped): it is the first moment at which the clock on the wall shows that hour, or a later one when it never shows it.
func TestEveryHourWhenTheClocksChange(t *testing.T) {
	onTheWall := func(x time.Time) time.Time {
		return time.Date(x.Year(), x.Month(), x.Day(), x.Hour(), x.Minute(), 0, 0, time.UTC)
	}
	for _, name := range []string{"Europe/Rome", "America/New_York", "America/Santiago", "America/Havana", "Atlantic/Azores", "Africa/Cairo", "Asia/Beirut", "Australia/Lord_Howe", "Pacific/Auckland", "America/St_Johns"} {
		loc, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, next := time.Date(2026, 1, 1, 0, 0, 0, 0, loc).ZoneBounds(); next.Year() < 2029; _, next = next.ZoneBounds() {
			for d := -1; d <= 1; d++ {
				noon := time.Date(next.Year(), next.Month(), next.Day()+d, 12, 0, 0, 0, loc)
				for m := 0; m < 1440; m += 15 {
					want := noon.Add(-30 * time.Hour)
					for onTheWall(want).Before(time.Date(noon.Year(), noon.Month(), noon.Day(), 0, m, 0, 0, time.UTC)) {
						want = want.Add(15 * time.Minute)
					}
					if got := At(noon, m/60*100+m%60); !got.Equal(want) {
						t.Errorf("%s, %s %02d:%02d: %v instead of %v", name, noon.Format("2006-01-02"), m/60, m%60, got, want)
					}
				}
			}
		}
	}
}

// Chrome calls India, Ukraine, Argentina and others with their old names, which the system in the image does not have.
func TestTheNamesThatBrowsersUse(t *testing.T) {
	if os.Getenv("GOROOT") != "/nowhere" { // Go has the old names, and is not in the image either: the test starts again without it
		cmd := exec.Command(os.Args[0], "-test.run=^TestTheNamesThatBrowsersUse$")
		cmd.Env = []string{"GOROOT=/nowhere"}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s", out)
		}
		return
	}
	for _, name := range []string{"Asia/Calcutta", "Asia/Katmandu", "Asia/Saigon", "Asia/Rangoon", "Europe/Kiev", "America/Buenos_Aires", "America/Indianapolis", "Atlantic/Faeroe", "US/Pacific"} {
		if _, err := time.LoadLocation(name); err != nil {
			t.Error(err)
		}
	}
}
