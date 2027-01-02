package api

import (
	"cmp"
	"fmt"
	"maps"
	"math/bits"
	"slices"
	"strings"
	"time"

	"openregia/internal/core"
)

// The listens of a long period are added up from its days: see core/days.go. What is counted here is people, each once.

// heads gives a number to every person of a period.
type heads map[uint64]int32

// of are the numbers of the people of a day.
func (h heads) of(d *core.Listened) []int32 {
	out := make([]int32, len(d.People))
	for i, p := range d.People {
		n, ok := h[p]
		if !ok {
			n = int32(len(h))
			h[p] = n
		}
		out[i] = n
	}
	return out
}

// ranking counts the listens of every name of a kind: a country, a program.
type ranking struct {
	row  map[string]int32
	rows []count
	// Almost everybody is always in the same place, with the same program: the first one is at hand, the others are in more.
	first []int32
	more  map[uint64]struct{}
}

func (r *ranking) add(name string, n int64, seconds float64) int32 {
	i, ok := r.row[name]
	if !ok {
		if r.row == nil {
			r.row, r.more = map[string]int32{}, map[uint64]struct{}{}
		}
		i = int32(len(r.rows))
		r.row[name] = i
		r.rows = append(r.rows, count{Name: name})
	}
	r.rows[i].N += n
	r.rows[i].Seconds += seconds
	return i
}

func (r *ranking) saw(i, who int32) {
	for int(who) >= len(r.first) {
		r.first = append(r.first, -1)
	}
	switch r.first[who] {
	case i:
		return
	case -1:
		r.first[who] = i
	default:
		k := uint64(i)<<32 | uint64(who)
		if _, ok := r.more[k]; ok {
			return
		}
		r.more[k] = struct{}{}
	}
	r.rows[i].Unique++
}

func (r *ranking) top(n int) []count {
	out := append([]count{}, r.rows...)
	slices.SortFunc(out, func(a, b count) int { return cmp.Or(cmp.Compare(b.Seconds, a.Seconds), cmp.Compare(a.Name, b.Name)) })
	return out[:min(n, len(out))]
}

// listens adds up a period: how many, of how many people, for how long. days are its days, each with its people and its time.
func (c *Ctx) listens(from, to time.Time) (n int64, people heads, seconds float64, days map[int64]count) {
	people, days = heads{}, map[int64]count{}
	first := true
	_ = c.App.Engine(c.Station.ID).EachListened(c.R.Context(), from, to, core.ListenedParts, func(d *core.Listened) {
		people.of(d)
		for i := range d.Parts {
			if n += d.Parts[i].Began; first {
				n += d.Parts[i].Carried
			}
		}
		first = false
		seconds += d.Seconds
		days[d.From.Unix()] = count{Unique: int64(len(d.People)), Seconds: d.Seconds}
	})
	return n, people, seconds, days
}

// stay is how many listens lasted up to so many minutes. 0: longer than all the others.
type stay struct {
	Upto int   `json:"upto"`
	N    int64 `json:"n"`
}

// audience are all the rankings of a period at once, and how long the listens last.
func (c *Ctx) audience(from, to time.Time) (by [6]ranking, stays []stay, typical float64, people heads, back map[int32]bool, err error) {
	people, back = heads{}, map[int32]bool{} // back: who was here before the period began
	lasted := map[int64]int64{}              // listens, by their length in seconds
	var total int64
	first := true
	err = c.App.Engine(c.Station.ID).EachListened(c.R.Context(), from, to, core.ListenedParts|core.ListenedSpans, func(d *core.Listened) {
		who := people.of(d)
		for i := range d.Parts {
			p := &d.Parts[i]
			n := p.Began
			if first {
				n += p.Carried
			}
			for k, name := range [6]string{p.Country, p.City, p.Client, p.OS, p.Device, p.Mount} {
				row := by[k].add(name, n, p.Seconds)
				for _, w := range p.Who {
					by[k].saw(row, who[w])
				}
			}
		}
		for _, s := range d.Spans {
			if s.Began || first {
				lasted[(s.End-s.At)/1000]++
				total++
			}
			if first && !s.Began {
				back[who[s.Who]] = true
			}
		}
		first = false
	})
	for _, m := range []int{1, 5, 15, 30, 60, 180, 0} {
		stays = append(stays, stay{Upto: m})
	}
	for l, n := range lasted {
		stays[slices.IndexFunc(stays, func(s stay) bool { return s.Upto == 0 || l < int64(s.Upto)*60 })].N += n
	}
	return by, stays, median(lasted, total), people, back, err
}

// median is the length in the middle, when there are so many of each.
func median(lasted map[int64]int64, total int64) float64 {
	lengths := slices.Sorted(maps.Keys(lasted))
	at := func(place int64) int64 {
		for _, l := range lengths {
			if place -= lasted[l]; place < 0 {
				return l
			}
		}
		return 0
	}
	return float64(at((total-1)/2)+at(total/2)) / 2
}

// returned counts who had already listened before the period began.
func (c *Ctx) returned(from time.Time, people heads, back map[int32]bool) int {
	var first *time.Time
	if c.DB.Raw("SELECT min(started_at) FROM listeners WHERE station_id = ?", c.Station.ID).Row().Scan(&first) == nil && first != nil && first.Before(from) {
		_ = c.App.Engine(c.Station.ID).EachListened(c.R.Context(), *first, from, 0, func(d *core.Listened) {
			for _, p := range d.People {
				if n, ok := people[p]; ok {
					back[n] = true
				}
			}
		})
	}
	return len(back)
}

// aired is a stretch of time in which something was on air.
type aired struct {
	Key      string
	From, To int64 // milliseconds
	last     int64 // the latest end up to here
}

// peopleOf counts how many different people heard each thing that was on air, in order of time. The database would have to join every
// listen with all the tracks heard in it, tens of millions of rows for a year of a busy station: here a listen only goes through those
// it met.
func (c *Ctx) peopleOf(air []aired, from, to time.Time) map[string]int {
	out := map[string]int{}
	if len(air) == 0 {
		return out
	}
	heard := make([]*[]uint64, len(air))
	sets := map[string]*[]uint64{} // one bit for each person
	for i := range air {
		if sets[air[i].Key] == nil {
			sets[air[i].Key] = new([]uint64)
		}
		heard[i] = sets[air[i].Key]
		air[i].last = max(air[i].To, air[max(i-1, 0)].last)
	}
	people, first := heads{}, true
	_ = c.App.Engine(c.Station.ID).EachListened(c.R.Context(), from, to, core.ListenedSpans, func(d *core.Listened) {
		who := people.of(d)
		for _, s := range d.Spans {
			if !s.Began && !first {
				continue // it was there the day before
			}
			w := who[s.Who]
			i, _ := slices.BinarySearchFunc(air, s.At, func(a aired, t int64) int { return cmp.Compare(a.last, t+1) })
			for ; i < len(air) && air[i].From < s.End; i++ {
				if air[i].To <= s.At {
					continue
				}
				set := heard[i]
				for int(w)/64 >= len(*set) {
					*set = append(*set, 0)
				}
				(*set)[w/64] |= 1 << (w % 64)
			}
		}
		first = false
	})
	for k, set := range sets {
		n := 0
		for _, b := range *set {
			n += bits.OnesCount64(b)
		}
		out[k] = n
	}
	return out
}

// place is a point of the map, with how many people listened from there.
type place struct {
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
	City    string  `json:"city"`
	Country string  `json:"country"`
	N       int64   `json:"n"`
}

// places are the points of the map, from the one with the most people.
func (c *Ctx) places(from, to time.Time) ([]place, error) {
	people, out := heads{}, []place{}
	var at ranking
	err := c.App.Engine(c.Station.ID).EachListened(c.R.Context(), from, to, core.ListenedParts, func(d *core.Listened) {
		who := people.of(d)
		for i := range d.Parts {
			p := &d.Parts[i]
			if p.Lat == 0 && p.Lon == 0 {
				continue
			}
			row := at.add(fmt.Sprint(p.Lat, " ", p.Lon), 0, 0)
			if int(row) == len(out) {
				out = append(out, place{Lat: float64(p.Lat) / 10, Lon: float64(p.Lon) / 10})
			}
			o := &out[row]
			city := strings.TrimSuffix(p.City, ", "+p.Country)
			o.City, o.Country = max(o.City, city), max(o.Country, p.Country)
			for _, w := range p.Who {
				at.saw(row, who[w])
			}
		}
	})
	for i := range out {
		out[i].N = at.rows[i].Unique
	}
	slices.SortFunc(out, func(a, b place) int {
		return cmp.Or(cmp.Compare(b.N, a.N), cmp.Compare(a.Lat, b.Lat), cmp.Compare(a.Lon, b.Lon))
	})
	return out, err
}
