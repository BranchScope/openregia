package core

import (
	"slices"
	"testing"
	"time"
)

func TestYearSpan(t *testing.T) {
	loc := rome(t)
	now := time.Date(2027, 1, 2, 10, 0, 0, 0, loc)
	from, to, over, err := yearSpan(2026, now)
	if err != nil || !over || from.Format(time.RFC3339) != "2026-01-01T00:00:00+01:00" || to.Format(time.RFC3339) != "2027-01-01T00:00:00+01:00" {
		t.Errorf("2026: %v %v %v %v", from, to, over, err)
	}
	if _, to, over, err := yearSpan(2027, now); err != nil || over || !to.Equal(now) {
		t.Errorf("the one in progress ends now: %v %v %v", to, over, err)
	}
	for _, y := range []int{2028, 0, -5, 1999} {
		if _, _, _, err := yearSpan(y, now); err == nil {
			t.Errorf("%d should not be told", y)
		}
	}
}

func TestYearAdd(t *testing.T) {
	y := &Year{}
	y.add([]yearHour{{"2026-01-01", 2, 7200}, {"2026-01-01", 20, 100}, {"2026-07-04", 1, 600}, {"2026-07-04", 21, 9000}, {"2026-07-05", 21, 9000}, {"2026-13-05", 21, 9000}})
	if y.Seconds != 25900 || y.Months[0] != 7300 || y.Months[6] != 18600 || y.Hours[21] != 18000 {
		t.Errorf("sums: %+v", y)
	}
	if y.Day == nil || *y.Day != (YearDay{"2026-07-04", 9600}) || y.Night == nil || *y.Night != (YearDay{"2026-01-01", 7200}) || y.Nights != 7800 {
		t.Errorf("day %v, night %v, nights %v", y.Day, y.Night, y.Nights)
	}
	y = &Year{}
	if y.add(nil); y.Day != nil || y.Night != nil {
		t.Error("nobody listened: there is no best day")
	}
}

// What a station hides is not in the answer, in any other form either.
func TestYearShown(t *testing.T) {
	id := uint(7)
	whole := Year{Year: 2026, Seconds: 1000, Months: []float64{1000, 500}, Hours: []float64{250, 1000}, Day: &YearDay{"2026-07-04", 900}, Nights: 300, Night: &YearDay{"2026-01-01", 300}, Peak: 9, Plays: 50, Hearts: 4,
		Shows: []MonthShow{{Name: "Morning", Seconds: 800}}, Tracks: []MonthTrack{{MediaID: &id, Title: "Song", Plays: 3, Seconds: 700}}, Loved: []YearSong{{Title: "Song", Hearts: 4}}, First: &YearSong{Title: "First"}}
	s := whole.Shown(nil)
	if s.Seconds != 1000 || s.Tracks[0].MediaID != nil {
		t.Errorf("nothing hidden: %+v", s)
	}
	whole.Tracks[0].MediaID = &id
	s = whole.Shown([]string{"hours"})
	if s.Seconds != 0 || s.Day.Seconds != 0 || s.Night.Seconds != 0 || s.Nights != 0 || s.Shows[0].Seconds != 0 || s.Tracks[0].Seconds != 0 || !slices.Equal(s.Months, []float64{1, .5}) || !slices.Equal(s.Hours, []float64{.25, 1}) {
		t.Errorf("the hours can still be read: %+v", s)
	}
	if whole.Day.Seconds != 900 || whole.Shows[0].Seconds != 800 || whole.Tracks[0].Seconds != 700 || whole.Months[0] != 1000 {
		t.Errorf("what the station sees has changed: %+v", whole)
	}
	s = whole.Shown(YearParts)
	if s.Day != nil || s.Night != nil || s.Months != nil || s.Hours != nil || s.Shows != nil || s.Tracks != nil || s.Loved != nil || s.First != nil || s.Peak+s.Plays+s.Hearts != 0 {
		t.Errorf("everything hidden: %+v", s)
	}
}
