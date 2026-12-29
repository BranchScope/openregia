// Package schedule calcola quando una fascia oraria è attiva.
//
// Regole: gli orari sono nel fuso della stazione; una fascia che finisce prima
// di iniziare attraversa la mezzanotte e appartiene al giorno in cui comincia;
// inizio uguale a fine significa "parti a quell'ora, una volta sola".
package schedule

import (
	"slices"
	"sort"
	"time"

	"openregia/internal/model"
)

// PointWindow è il margine entro cui una fascia "a orario singolo" può partire.
const PointWindow = 15 * time.Minute

type Occurrence struct {
	Start, End time.Time
	Point      bool
}

func at(day time.Time, hhmm int) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), hhmm/100, hhmm%100, 0, 0, day.Location())
}

// Weekday restituisce 1=lunedì … 7=domenica.
func Weekday(t time.Time) int {
	if d := int(t.Weekday()); d != 0 {
		return d
	}
	return 7
}

// OnDay restituisce la fascia che comincia nel giorno indicato, se prevista.
func OnDay(it model.ScheduleItem, day time.Time) (Occurrence, bool) {
	if len(it.Days) > 0 && !slices.Contains(it.Days, Weekday(day)) {
		return Occurrence{}, false
	}
	key := day.Format("2006-01-02")
	if (it.StartDate != "" && key < it.StartDate) || (it.EndDate != "" && key > it.EndDate) {
		return Occurrence{}, false
	}
	s := at(day, it.StartTime)
	if it.StartTime == it.EndTime {
		return Occurrence{Start: s, End: s.Add(PointWindow), Point: true}, true
	}
	endDay := day
	if it.EndTime < it.StartTime {
		endDay = day.AddDate(0, 0, 1)
	}
	return Occurrence{Start: s, End: at(endDay, it.EndTime)}, true
}

// Current restituisce la fascia attiva all'istante now.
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

// Between elenca tutte le fasce che toccano l'intervallo [from, to).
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
