// Package schedule works out when a time slot is active.
//
// Rules: times are in the station's time zone; a slot that ends before it starts crosses
// midnight and belongs to the day it begins on; start equal to end means "start at that
// time, just once".
package schedule

import (
	"slices"
	"sort"
	"time"
	_ "time/tzdata" // the system in the image knows only the newest name of a zone, and browsers use the old ones too: Asia/Calcutta, Europe/Kiev

	"openregia/internal/model"
)

// PointWindow is the margin within which a "single time" slot can start.
const PointWindow = 15 * time.Minute

type Occurrence struct {
	Start, End time.Time
	Point      bool
}

// At is an hour (HHMM) of a day. When the clocks change, an hour that is skipped is the moment of the change, and one that happens
// twice is the first of the two.
func At(day time.Time, hhmm int) time.Time {
	wall := time.Date(day.Year(), day.Month(), day.Day(), hhmm/100, hhmm%100, 0, 0, time.UTC)
	t := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), 0, 0, day.Location())
	from, to := t.ZoneBounds()
	switch got := time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, time.UTC); { // with its day: in Chile it is midnight that is skipped
	case got.After(wall):
		return from
	case got.Before(wall):
		return to
	case from.IsZero():
		return t
	}
	_, was := from.Add(-time.Second).Zone()
	_, is := t.Zone()
	if first := t.Add(-time.Duration(was-is) * time.Second); was > is && first.Before(from) {
		return first
	}
	return t
}

// Weekday returns 1=Monday … 7=Sunday.
func Weekday(t time.Time) int {
	if d := int(t.Weekday()); d != 0 {
		return d
	}
	return 7
}

// OnDay returns the slot that begins on the given day, if any.
func OnDay(it model.ScheduleItem, day time.Time) (Occurrence, bool) {
	if len(it.Days) > 0 && !slices.Contains(it.Days, Weekday(day)) {
		return Occurrence{}, false
	}
	key := day.Format("2006-01-02")
	if (it.StartDate != "" && key < it.StartDate) || (it.EndDate != "" && key > it.EndDate) {
		return Occurrence{}, false
	}
	s := At(day, it.StartTime)
	if it.StartTime == it.EndTime {
		return Occurrence{Start: s, End: s.Add(PointWindow), Point: true}, true
	}
	endDay := day
	if it.EndTime < it.StartTime {
		endDay = day.AddDate(0, 0, 1)
	}
	return Occurrence{Start: s, End: At(endDay, it.EndTime)}, true
}

// Current returns the slot active at the instant now.
func Current(items []model.ScheduleItem, now time.Time) (model.ScheduleItem, Occurrence, bool) {
	noon := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, now.Location())
	for _, it := range items {
		for _, d := range []int{0, -1} {
			if o, ok := OnDay(it, noon.AddDate(0, 0, d)); ok && !now.Before(o.Start) && now.Before(o.End) {
				return it, o, true
			}
		}
	}
	return model.ScheduleItem{}, Occurrence{}, false
}

func Active(items []model.ScheduleItem, now time.Time) bool {
	_, _, ok := Current(items, now)
	return ok
}

type Slot struct {
	Item model.ScheduleItem
	Occurrence
}

// Between lists every slot that touches the interval [from, to).
func Between(items []model.ScheduleItem, from, to time.Time) []Slot {
	var out []Slot
	day := time.Date(from.Year(), from.Month(), from.Day(), 12, 0, 0, 0, from.Location()).AddDate(0, 0, -1)
	for ; day.Before(to.AddDate(0, 0, 1)); day = day.AddDate(0, 0, 1) {
		for _, it := range items {
			if o, ok := OnDay(it, day); ok && o.End.After(from) && o.Start.Before(to) {
				out = append(out, Slot{it, o})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out
}
