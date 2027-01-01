package core

import (
	"slices"
	"testing"
	"time"

	"openregia/internal/model"
)

func allWeek() (h []int) {
	for i := range 168 {
		h = append(h, i)
	}
	return h
}

func onClock(slots ...model.ClockSlot) []*model.Clock {
	return []*model.Clock{{ID: 1, IsEnabled: true, Hours: allWeek(), Slots: slots}}
}

func TestClockOrder(t *testing.T) {
	it := &memItems{all: map[uint][]plItem{1: songs(1, 60), 2: songs(100, 5), 3: songs(200, 20), 4: songs(300, 30)}}
	p := newPlanner(it, pl(1, "default"), pl(2, "default"), pl(3, "default"), pl(4, "default"))
	p.pls[1].Type, p.pls[2].Type, p.pls[3].Type = "advanced", "advanced", "advanced" // only the clock calls them
	p.clocks = onClock(
		model.ClockSlot{At: 0, Do: "playlist", PlaylistID: 2, Count: 1},
		model.ClockSlot{At: 2, Do: "playlist", PlaylistID: 3, Count: 2},
		model.ClockSlot{At: 20, Do: "playlist", PlaylistID: 4},
		model.ClockSlot{At: 40, Do: "rotation"},
	)
	ids, _ := play(p, it, at("2026-12-30 10:00"), 16, 4*time.Minute)
	// 00 the jingle, 04 and 08 two hits, 12 and 16 the rotation, then the fourth playlist up to 40, and the rotation again
	want := []uint{2, 3, 3, 1, 1, 4, 4, 4, 4, 4, 1, 1, 1, 1, 1, 2}
	if !slices.Equal(ids, want) {
		t.Errorf("got  %v\nwant %v", ids, want)
	}
}

func TestClockCountsOnce(t *testing.T) {
	it := &memItems{all: map[uint][]plItem{1: songs(1, 60), 2: songs(100, 9)}}
	p := newPlanner(it, pl(1, "default"), pl(2, "advanced"))
	p.clocks = onClock(model.ClockSlot{At: 2, Do: "playlist", PlaylistID: 2, Count: 1}, model.ClockSlot{At: 5, Do: "playlist", PlaylistID: 2, Count: 1})
	ids, _ := play(p, it, at("2026-12-30 10:06"), 4, 3*time.Minute)
	if !slices.Equal(ids, []uint{2, 2, 1, 1}) { // both moments have come: two plays, not one for both
		t.Errorf("got %v", ids)
	}
	ids, _ = play(p, it, at("2026-12-30 11:25"), 2, 3*time.Minute)
	if !slices.Equal(ids, []uint{1, 1}) { // too late for this hour
		t.Errorf("late: got %v", ids)
	}
}

func TestClockAnnouncement(t *testing.T) {
	it := &memItems{all: map[uint][]plItem{1: songs(1, 60)}}
	p := newPlanner(it, pl(1, "default"))
	p.announce = []*model.Announcement{{ID: 7, Name: "News", Minute: 10, IsEnabled: true}}
	p.clocks = onClock(model.ClockSlot{At: 30, Do: "announcement", AnnounceID: 7, Count: 1})
	if k := p.next(at("2026-12-30 10:11")); k[0].Announce != nil {
		t.Error("its own minute should not count where the clock already has it")
	}
	k := p.next(at("2026-12-30 10:31"))
	if k[0].Announce == nil {
		t.Fatal("the news did not come at half past")
	}
	p.recent = append([]played{{Announce: 7, At: at("2026-12-30 10:31"), Jingle: true}}, p.recent...)
	if k := p.next(at("2026-12-30 10:32")); k[0].Announce != nil {
		t.Error("the news came twice")
	}
}

func TestClockBeforeRequests(t *testing.T) {
	it := &memItems{all: map[uint][]plItem{1: songs(1, 60), 2: songs(100, 9)}}
	p := newPlanner(it, pl(1, "default"), pl(2, "advanced"))
	p.clocks = onClock(model.ClockSlot{At: 2, Do: "playlist", PlaylistID: 2, Count: 1}, model.ClockSlot{At: 30, Do: "playlist", PlaylistID: 2, Count: 1, Sharp: true})
	for _, x := range []struct {
		when   string
		length float64
		wait   bool
	}{
		{"10:01", 200, false}, // nothing asked for yet
		{"10:03", 200, true},  // the moment has come
		{"10:18", 200, false}, // too late for it, and the next one is far
		{"10:24", 200, false}, // it ends in time
		{"10:27", 200, true},  // it would be cut
		{"10:27", 900, false}, // too long to fit anywhere: better cut than never
		{"10:46", 200, false},
	} {
		if got := p.clockFirst(x.length, at("2026-12-30 "+x.when)); got != x.wait {
			t.Errorf("%s, a song of %v seconds: waits %v", x.when, x.length, got)
		}
	}
}

func TestFits(t *testing.T) {
	l := []plItem{{RowID: 1, Length: 200}, {RowID: 2, Length: 245}, {RowID: 3, Length: 290}, {RowID: 4, Length: 120}}
	if got := fits(l, 4*time.Minute)[0].RowID; got != 2 {
		t.Errorf("four minutes left: got track %d", got)
	}
	if got := fits(l, 7*time.Minute)[0].RowID; got != 1 { // room for another one after it: the order stays
		t.Errorf("seven minutes left: got track %d", got)
	}
}

// When summer time ends, the hour from two to three happens twice: what plays every hour plays in both.
func TestHourThatHappensTwice(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	from := time.Date(2027, 10, 31, 0, 30, 0, 0, rome) // at 3:00 it is 2:00 again
	for name, set := range map[string]func(*planner){
		"announcement": func(p *planner) { p.announce = []*model.Announcement{{ID: 7, Minute: 10}} },
		"playlist": func(p *planner) {
			x := pl(2, "per_hour")
			x.PerHourMinute = 10
			p.pls = append(p.pls, x)
		},
		"clock": func(p *planner) {
			p.pls = append(p.pls, pl(2, "advanced"))
			p.clocks = onClock(model.ClockSlot{At: 10, Do: "playlist", PlaylistID: 2, Count: 1})
		},
	} {
		it := &memItems{all: map[uint][]plItem{1: songs(1, 300), 2: songs(400, 30)}}
		p := newPlanner(it, pl(1, "default"))
		set(p)
		var when []string
		for now := from; now.Before(from.Add(4 * time.Hour)); now = now.Add(4 * time.Minute) {
			k := p.next(now)[0]
			p.remember(k.Playlist, k.Item, now)
			if it.take(k.Playlist.ID, k.Item.MediaID); k.Announce != nil {
				p.recent[0].Announce = k.Announce.ID
			}
			if k.Announce != nil || k.Playlist.ID == 2 {
				when = append(when, now.Format("15:04 MST"))
			}
		}
		if want := []string{"01:10 CEST", "02:10 CEST", "02:10 CET", "03:10 CET"}; !slices.Equal(when, want) {
			t.Errorf("%s: %v instead of %v", name, when, want)
		}
	}
}
