package core

import (
	"fmt"
	"math/rand"
	"slices"
	"testing"
	"time"

	"openregia/internal/model"
)

// inSlot is the clock on the wall: whether a slot is open at a moment, worked out without the code of the schedule.
func inSlot(s model.ScheduleItem, at time.Time) bool {
	hm, day := at.Hour()*100+at.Minute(), at
	from, to := s.StartTime, s.EndTime
	if from > to {
		if hm < to { // it began yesterday
			day = time.Date(at.Year(), at.Month(), at.Day()-1, 12, 0, 0, 0, at.Location())
		} else if hm < from {
			return false
		}
	} else if hm < from || hm >= to {
		return false
	}
	w := int(day.Weekday())
	if w == 0 {
		w = 7
	}
	k := day.Format("2006-01-02")
	return (len(s.Days) == 0 || slices.Contains(s.Days, w)) && (s.StartDate == "" || k >= s.StartDate) && (s.EndDate == "" || k <= s.EndDate)
}

// Whole weeks of stations made at random, also where the hour changes: no silence, every show in its hours and only there, the
// jingles when they are due, nothing twice in a row.
func TestWholeWeeks(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	for seed := range int64(20) {
		r := rand.New(rand.NewSource(seed))
		from := time.Date(2026, []time.Month{3, 10, 6}[seed%3], []int{27, 23, 1}[seed%3], r.Intn(24), 0, 0, 0, rome)
		lists, pls, id := map[uint][]*draftRow{}, []*model.Playlist{}, uint(0)
		add := func(typ string, tracks int, length float64) *model.Playlist {
			p := pl(uint(len(pls)+1), typ)
			p.Order = []string{model.OrderShuffle, model.OrderShuffle, model.OrderSequential, model.OrderRandom}[r.Intn(4)]
			p.Weight = 1 + r.Intn(5)
			for range tracks {
				id++
				lists[p.ID] = append(lists[p.ID], &draftRow{Pending: true, Position: int(id), ShufflePos: r.Int(), Item: plItem{RowID: id, MediaID: id, SongID: fmt.Sprint("s", id), Title: fmt.Sprint("T", id), Artist: fmt.Sprint("A", r.Intn(60)), Length: length * (0.6 + 0.8*r.Float64()), Energy: -1}})
			}
			pls = append(pls, p)
			return p
		}
		for range 1 + r.Intn(3) {
			add(model.PlaylistDefault, 40+r.Intn(60), 200)
		}
		var shows []*model.Playlist
		for range r.Intn(4) {
			p := add(model.PlaylistDefault, 20+r.Intn(40), 200)
			for range 1 + r.Intn(2) {
				s := model.ScheduleItem{StartTime: r.Intn(24)*100 + 15*r.Intn(4), EndTime: r.Intn(24)*100 + 15*r.Intn(4)}
				if s.StartTime == s.EndTime {
					s.EndTime = (s.StartTime + 200) % 2400
				}
				for d := 1; d <= 7; d++ {
					if r.Intn(3) > 0 {
						s.Days = append(s.Days, d)
					}
				}
				if r.Intn(4) == 0 {
					s.StartDate = from.AddDate(0, 0, 2).Format("2006-01-02")
				}
				p.Schedule = append(p.Schedule, s)
			}
			shows = append(shows, p)
		}
		var jingle *model.Playlist
		switch r.Intn(4) {
		case 0:
			jingle = add(model.PlaylistPerSongs, 3, 10)
			jingle.PerSongs = 1 + r.Intn(5)
		case 1:
			jingle = add(model.PlaylistPerMinutes, 3, 10)
			jingle.PerMinutes = 10 + r.Intn(40)
		case 2:
			jingle = add(model.PlaylistPerHour, 3, 10)
			jingle.PerHourMinute = r.Intn(60)
		}
		if jingle != nil {
			jingle.IsJingle = r.Intn(2) == 0
		}
		p, d := station(from, nil, lists, pls...)
		p.rnd, d.rnd, p.loc, p.dup = rand.New(rand.NewSource(seed+1)), rand.New(rand.NewSource(seed+2)), rome, 90*time.Minute
		l := playDays(t, p, d, from, 9)
		name := fmt.Sprintf("seed %d from %s", seed, from.Format("2006-01-02 15:04"))
		var was *onAirTrack
		songs, last, hours := 0, time.Time{}, map[int64]int{}
		for i := range l {
			x := &l[i]
			local := x.At.In(rome)
			if jingle != nil && x.PlaylistID == jingle.ID {
				if i == 0 { // the one of before the beginning
					continue
				}
				switch jingle.Type {
				case model.PlaylistPerSongs:
					if songs != jingle.PerSongs {
						t.Errorf("%s: a jingle after %d tracks instead of %d, at %s", name, songs, jingle.PerSongs, local)
					}
				case model.PlaylistPerMinutes:
					if gap := x.At.Sub(last); !last.IsZero() && (gap < time.Duration(jingle.PerMinutes)*time.Minute || gap > time.Duration(jingle.PerMinutes+5)*time.Minute) {
						t.Errorf("%s: a jingle after %s instead of %d minutes, at %s", name, gap, jingle.PerMinutes, local)
					}
				case model.PlaylistPerHour:
					late := ((local.Minute()-jingle.PerHourMinute+60)%60)*60 + local.Second()
					if late > 300 {
						t.Errorf("%s: the jingle of the minute %d at %s", name, jingle.PerHourMinute, local)
					}
					hours[x.At.Add(-time.Duration(jingle.PerHourMinute)*time.Minute).Unix()/3600]++
				}
				if songs, last = 0, x.At; !jingle.IsJingle { // it counts as a track
					was = x
				}
				continue
			}
			songs++
			open, twice := false, local.Month() == 10 && local.Day() == 25 && local.Hour() == 2
			for _, s := range shows {
				in := slices.ContainsFunc(s.Schedule, func(it model.ScheduleItem) bool { return inSlot(it, local) })
				if open = open || in; x.PlaylistID == s.ID && !in && !twice {
					t.Errorf("%s: the show %d out of its hours, at %s %v", name, s.ID, local, s.Schedule)
				}
			}
			if open && !twice && !slices.ContainsFunc(shows, func(s *model.Playlist) bool { return s.ID == x.PlaylistID }) {
				t.Errorf("%s: music of every day in the hours of a show, at %s", name, local)
			}
			if was != nil && was.SongID == x.SongID {
				t.Errorf("%s: %s twice in a row, at %s", name, x.SongID, local)
			}
			if was != nil && was.Artists[0] == x.Artists[0] && slices.IndexFunc(pls, func(p *model.Playlist) bool { return p.ID == x.PlaylistID && p.Order == model.OrderShuffle }) >= 0 {
				t.Errorf("%s: %s twice in a row, at %s, playlist %d", name, x.Artists[0], local, x.PlaylistID)
			}
			was = x
		}
		if jingle != nil && jingle.Type == model.PlaylistPerHour {
			a, b := int64(1<<62), int64(0)
			for h := range hours {
				a, b = min(a, h), max(b, h)
			}
			for h := a; h <= b; h++ {
				if hours[h] != 1 {
					t.Errorf("%s: the jingle of the hour %d times at %s", name, hours[h], time.Unix(h*3600+int64(jingle.PerHourMinute)*60, 0).In(rome))
				}
			}
			if int(b-a) < 9*24-4 {
				t.Errorf("%s: jingles only for %d hours", name, b-a+1)
			}
		}
	}
}

// The ads people paid for play as many times as agreed, in their hours, and what a clock asks for comes at its minute.
func TestWeeksOfAdsAndClocks(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	for seed := range int64(20) {
		r := rand.New(rand.NewSource(seed))
		from := time.Date(2026, []time.Month{3, 10, 6}[seed%3], []int{27, 23, 1}[seed%3], 0, 0, 0, 0, rome)
		lists, pls, id := map[uint][]*draftRow{}, []*model.Playlist{}, uint(0)
		add := func(typ string, tracks int, length float64) *model.Playlist {
			p := pl(uint(len(pls)+1), typ)
			p.Order = model.OrderShuffle
			for range tracks {
				id++
				lists[p.ID] = append(lists[p.ID], &draftRow{Pending: true, ShufflePos: r.Int(), Item: plItem{RowID: id, MediaID: id, SongID: fmt.Sprint("s", id), Title: fmt.Sprint("T", id), Artist: fmt.Sprint("A", r.Intn(60)), Length: length * (0.6 + 0.8*r.Float64()), Energy: -1}})
			}
			pls = append(pls, p)
			return p
		}
		add(model.PlaylistDefault, 120, 200)
		var clocks []*model.Clock
		if r.Intn(2) == 0 {
			c := &model.Clock{ID: 1, IsEnabled: true}
			for h := range 168 {
				if r.Intn(3) > 0 {
					c.Hours = append(c.Hours, h)
				}
			}
			for m := r.Intn(8); m < 60; m += 12 + r.Intn(20) {
				s := model.ClockSlot{At: m, Do: model.ClockPlaylist, Sharp: r.Intn(4) == 0}
				switch r.Intn(3) {
				case 0:
					s.PlaylistID, s.Count = add(model.PlaylistAdvanced, 6, 20).ID, 1+r.Intn(2)
				case 1:
					s.PlaylistID = add(model.PlaylistAdvanced, 60, 200).ID
				default:
					s.Do, s.Sharp = model.ClockRotation, false
				}
				c.Slots = append(c.Slots, s)
			}
			clocks = append(clocks, c)
		}
		var ads []*campaign
		for i := range 1 + r.Intn(4) {
			c := &model.Campaign{ID: uint(i + 1), Name: fmt.Sprint("C", i), IsEnabled: true, PerDay: 1 + r.Intn(12), StartTime: r.Intn(24) * 100}
			c.EndTime = (c.StartTime + 100*max(2+r.Intn(20), (c.PerDay+3)/4)) % 2400
			for d := 1; d <= 7; d++ {
				if r.Intn(3) > 0 {
					c.Days = append(c.Days, d)
				}
			}
			if r.Intn(3) == 0 && c.PerDay <= 6 { // two of the same kind keep their distance: with many in a few hours some have no room
				c.Sector = "Cars"
			}
			ads = append(ads, &campaign{Campaign: c, spots: []plItem{{MediaID: 9001, SongID: "ad", Length: 20}}})
		}
		p, d := station(from, nil, lists, pls...)
		p.rnd, d.rnd, p.loc, p.dup, p.clocks, p.ads, p.adsGap = rand.New(rand.NewSource(seed+1)), rand.New(rand.NewSource(seed+2)), rome, 90*time.Minute, clocks, ads, 15*time.Minute
		l := playDays(t, p, d, from, 9)
		name := fmt.Sprintf("seed %d from %s", seed, from.Format("2006-01-02"))
		for _, c := range ads {
			s := model.ScheduleItem{StartTime: c.StartTime, EndTime: c.EndTime, Days: c.Days}
			plays := map[string]int{}
			for _, x := range l {
				if x.Campaign != c.ID {
					continue
				}
				local := x.At.In(rome)
				day := local
				if c.StartTime > c.EndTime && local.Hour()*100 < c.EndTime {
					day = local.AddDate(0, 0, -1)
				}
				if plays[day.Format("2006-01-02")]++; !inSlot(s, local) && !(c.StartTime == c.EndTime) && local.Hour() != 2 {
					t.Errorf("%s: the ad %d out of its hours at %s: from %d to %d %v", name, c.ID, local, c.StartTime, c.EndTime, c.Days)
				}
			}
			for n := range 7 {
				day := from.AddDate(0, 0, n+1)
				want := 0
				if len(c.Days) == 0 || slices.Contains(c.Days, (int(day.Weekday())+6)%7+1) {
					want = c.PerDay
				}
				if got := plays[day.Format("2006-01-02")]; got != want {
					t.Errorf("%s: the ad %d played %d times instead of %d on %s: from %d to %d, %d ads, clock %v", name, c.ID, got, want, day.Format("Mon 2006-01-02"), c.StartTime, c.EndTime, len(ads), clocks != nil)
				}
			}
		}
		for _, c := range clocks {
			for _, s := range c.Slots {
				if s.Count == 0 {
					continue
				}
				asked, got := 0, 0
				for h := from.Add(time.Hour); h.Before(from.AddDate(0, 0, 8)); h = h.Add(time.Hour) {
					local := h.In(rome)
					if !slices.Contains(c.Hours, (int(local.Weekday())+6)%7*24+local.Hour()) {
						continue
					}
					asked += s.Count
					due, n := h.Add(time.Duration(s.At)*time.Minute), 0
					for _, x := range l {
						if x.PlaylistID == s.PlaylistID && !x.At.Before(due) && x.At.Before(due.Add(time.Hour)) {
							n++
						}
					}
					if got += n; n != s.Count {
						t.Errorf("%s: %d tracks instead of %d at the minute %d, %s", name, n, s.Count, s.At, local)
					}
				}
			}
		}
	}
}
