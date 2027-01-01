package core

import (
	"math/rand"
	"slices"
	"testing"
	"time"

	"openregia/internal/model"
)

// shuffled plays like the database does: a new order at every round, or at every track when the order is random.
type shuffled struct {
	all, left []plItem
	rnd       *rand.Rand
}

func (s *shuffled) Return(*model.Playlist, want) bool { return false }
func (s *shuffled) Pending(pl *model.Playlist, _ int, _ want) []plItem {
	if pl.Order == model.OrderRandom {
		s.Reset(pl, time.Time{})
	}
	return slices.Clone(s.left)
}
func (s *shuffled) Reset(*model.Playlist, time.Time) {
	s.left = slices.Clone(s.all)
	s.rnd.Shuffle(len(s.left), func(i, j int) { s.left[i], s.left[j] = s.left[j], s.left[i] })
}
func (s *shuffled) Pass(_ *model.Playlist, it plItem) {
	s.left = slices.DeleteFunc(s.left, func(x plItem) bool { return x.MediaID == it.MediaID })
}

func TestVotes(t *testing.T) {
	count := func(order string, weight float64) map[uint]int {
		music := pl(1, "default")
		music.Order = order
		p := newPlanner(&memItems{}, music)
		it := &shuffled{all: songs(1, 40), rnd: p.rnd}
		p.items = it
		p.dup = 30 * time.Minute
		p.weight, p.votes = weight, map[string]float64{"s1": 0.8, "s2": -0.8}
		n := map[uint]int{}
		now := at("2026-01-05 08:00")
		for range 4000 {
			k := p.next(now)[0]
			it.Pass(music, k.Item)
			if k.Again {
				i := p.rnd.Intn(len(it.left) + 1)
				it.left = slices.Insert(it.left, i, k.Item)
			}
			p.remember(music, k.Item, now)
			p.recent = p.recent[:min(len(p.recent), 100)]
			n[k.Item.MediaID]++
			now = now.Add(4 * time.Minute)
		}
		return n
	}
	for _, order := range []string{"shuffle", "random"} {
		if n := count(order, 0); order == "shuffle" && (n[1] != 100 || n[2] != 100) {
			t.Errorf("%s, votes do not count: %d and %d plays of 100", order, n[1], n[2])
		}
		n := count(order, 1)
		t.Logf("%s: liked %d, others %d, disliked %d", order, n[1], n[3], n[2])
		if n[1] < n[3]*13/10 || n[1] > n[3]*4 {
			t.Errorf("%s: a liked track plays %d times, the others %d", order, n[1], n[3])
		}
		if n[2] > n[3]*8/10 || n[2] < n[3]/10 {
			t.Errorf("%s: a disliked track plays %d times, the others %d", order, n[2], n[3])
		}
	}
}

func TestCampaigns(t *testing.T) {
	ad := func(id uint, sector string, day, from, to int) *campaign {
		return &campaign{Campaign: &model.Campaign{ID: id, Name: "C", Sector: sector, PerDay: day, StartTime: from, EndTime: to, IsEnabled: true}, spots: songs(int(id)*1000, 2)}
	}
	it := &memItems{all: map[uint][]plItem{1: songs(1, 300)}}
	p := newPlanner(it, pl(1, "default"))
	p.adsGap = 30 * time.Minute
	p.ads = []*campaign{ad(1, "Cars", 8, 800, 2000), ad(2, "cars ", 8, 800, 2000), ad(3, "", 3, 0, 0), ad(4, "Food", 5, 2200, 200)}
	p.ads[3].StartDate = "2026-01-05"
	type play struct {
		id    uint
		media uint
		at    time.Time
	}
	var ads []play
	now, end, musicBetween := at("2026-01-05 00:00"), at("2026-01-06 00:00"), true
	for now.Before(end) {
		out := p.next(now)
		k := out[0]
		if k.Campaign == nil {
			it.take(1, k.Item.MediaID)
			musicBetween = true
		} else {
			if !musicBetween {
				t.Errorf("two ads in a row at %s", now)
			}
			musicBetween = false
			ads = append(ads, play{k.Campaign.ID, k.Item.MediaID, now})
		}
		p.remember(k.Playlist, k.Item, now)
		if k.Campaign != nil {
			p.recent[0].Campaign = k.Campaign.ID
			now = now.Add(30 * time.Second)
		} else {
			now = now.Add(4 * time.Minute)
		}
	}
	n, spots, last := map[uint]int{}, map[uint]int{}, time.Time{}
	for _, a := range ads {
		n[a.id]++
		spots[a.media]++
		h := a.at.Hour()
		if a.id < 3 {
			if h < 8 || h >= 20 {
				t.Errorf("campaign %d plays at %s", a.id, a.at)
			}
			if !last.IsZero() && a.at.Sub(last) < 30*time.Minute {
				t.Errorf("two competitors %s apart", a.at.Sub(last))
			}
			last = a.at
		}
		if a.id == 4 && h < 22 {
			t.Errorf("the night campaign plays at %s", a.at)
		}
	}
	if n[1] != 8 || n[2] != 8 || n[3] != 3 || n[4] < 2 {
		t.Errorf("plays: %v", n)
	}
	if spots[1000] != 4 || spots[1001] != 4 {
		t.Errorf("the recordings do not take turns: %v", spots)
	}
}

func TestAnnouncements(t *testing.T) {
	it := &memItems{all: map[uint][]plItem{1: songs(1, 300)}}
	p := newPlanner(it, pl(1, "default"))
	p.announce = []*model.Announcement{{ID: 7, Minute: 0, StartTime: 700, EndTime: 1000}}
	said := []string{}
	for now := at("2026-01-05 05:58"); now.Before(at("2026-01-05 12:00")); {
		k := p.next(now)[0]
		p.remember(k.Playlist, k.Item, now)
		if k.Announce != nil {
			p.recent[0].Announce = k.Announce.ID
			said = append(said, now.Format("15:04"))
			now = now.Add(8 * time.Second)
			continue
		}
		it.take(1, k.Item.MediaID)
		now = now.Add(4 * time.Minute)
	}
	if len(said) != 3 {
		t.Errorf("said at %v", said)
	}
	t.Log(said)
}

// In Chile the clocks go forward at midnight: the day before still ends then, and the day itself does not begin in April.
func TestAllDayWhenMidnightIsSkipped(t *testing.T) {
	loc, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct{ at, from, to string }{
		{"2026-09-05 23:30", "2026-09-05 00:00", "2026-09-06 01:00"},
		{"2026-09-06 01:10", "2026-09-06 01:00", "2026-09-07 00:00"},
		{"2026-09-06 23:30", "2026-09-06 01:00", "2026-09-07 00:00"},
	} {
		at, _ := time.ParseInLocation("2006-01-02 15:04", x.at, loc)
		o, ok := hoursAt(0, 0, nil, "", "", at)
		if a, b := o.Start.Format("2006-01-02 15:04"), o.End.Format("2006-01-02 15:04"); !ok || a != x.from || b != x.to {
			t.Errorf("at %s: %v, from %s to %s instead of %s and %s", x.at, ok, a, b, x.from, x.to)
		}
	}
}
