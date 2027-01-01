package core

import (
	"fmt"
	"math/rand"
	"slices"
	"testing"
	"time"

	"openregia/internal/model"
)

type memItems struct {
	all     map[uint][]plItem
	pending map[uint][]plItem
	resets  int
}

func (m *memItems) Pending(pl *model.Playlist, n int, w want) (out []plItem) {
	for _, it := range m.pending[pl.ID] {
		if w.fits(it) {
			out = append(out, it)
		}
	}
	return
}
func (m *memItems) Return(pl *model.Playlist, w want) (any bool) {
	for _, it := range m.all[pl.ID] {
		if w.fits(it) && !slices.ContainsFunc(m.pending[pl.ID], func(x plItem) bool { return x.RowID == it.RowID }) {
			m.pending[pl.ID], any = append(m.pending[pl.ID], it), true
		}
	}
	return
}
func (m *memItems) Reset(pl *model.Playlist, _ time.Time) {
	m.resets++
	m.pending[pl.ID] = append([]plItem(nil), m.all[pl.ID]...)
}
func (m *memItems) Pass(pl *model.Playlist, it plItem) { m.take(pl.ID, it.MediaID) }
func (m *memItems) take(pl uint, media uint) {
	for i, x := range m.pending[pl] {
		if x.MediaID == media {
			m.pending[pl] = append(m.pending[pl][:i:i], m.pending[pl][i+1:]...)
			return
		}
	}
}

func songs(from, n int) []plItem {
	var out []plItem
	for i := from; i < from+n; i++ {
		out = append(out, plItem{RowID: uint(i), MediaID: uint(i), SongID: fmt.Sprint("s", i), Title: fmt.Sprint("T", i), Artist: fmt.Sprint("A", i)})
	}
	return out
}

func newPlanner(it *memItems, pls ...*model.Playlist) *planner {
	loc, _ := time.LoadLocation("Europe/Rome")
	it.pending = map[uint][]plItem{}
	return &planner{pls: pls, items: it, rnd: rand.New(rand.NewSource(1)), dup: 2 * time.Hour, loc: loc}
}

// play simulates the broadcast and returns the names of the playlists used.
func play(p *planner, it *memItems, at time.Time, n int, step time.Duration) (ids []uint, media []uint) {
	for len(ids) < n {
		p.starved = nil
		out := p.next(at)
		if len(out) == 0 {
			ids, media = append(ids, 0), append(media, 0)
			at = at.Add(step)
			continue
		}
		for _, k := range out {
			it.take(k.Playlist.ID, k.Item.MediaID)
			p.remember(k.Playlist, k.Item, at)
			ids, media = append(ids, k.Playlist.ID), append(media, k.Item.MediaID)
			at = at.Add(step)
		}
	}
	return
}

func at(s string) time.Time {
	loc, _ := time.LoadLocation("Europe/Rome")
	t, _ := time.ParseInLocation("2006-01-02 15:04", s, loc)
	return t
}

func pl(id uint, typ string) *model.Playlist {
	return &model.Playlist{ID: id, Name: fmt.Sprint("P", id), IsEnabled: true, Type: typ, Source: "songs", Order: "sequential", Weight: 3, AvoidDuplicates: true}
}

// Every track must play once before any repeats (AzuraCast #8209).
func TestShufflePlaysEverySong(t *testing.T) {
	it := &memItems{all: map[uint][]plItem{1: songs(1, 30)}}
	p1 := pl(1, "default")
	p1.Order = "shuffle"
	_, media := play(newPlanner(it, p1), it, at("2026-12-29 10:00"), 30, 3*time.Minute)
	seen := map[uint]bool{}
	for _, m := range media {
		if seen[m] {
			t.Fatalf("track %d repeated: %v", m, media)
		}
		seen[m] = true
	}
}

// A jingle "every 3 tracks" must come back forever, not just once (#8778).
func TestJingleEveryThreeSongs(t *testing.T) {
	it := &memItems{all: map[uint][]plItem{1: songs(1, 50), 2: songs(100, 2)}}
	j := pl(2, "per_songs")
	j.PerSongs, j.IsJingle = 3, true
	ids, _ := play(newPlanner(it, pl(1, "default"), j), it, at("2026-12-29 10:00"), 20, 3*time.Minute)
	gap, jingles := 0, 0
	for _, id := range ids[1:] {
		if id == 2 {
			if jingles > 0 && gap != 3 {
				t.Fatalf("interval %d: %v", gap, ids)
			}
			jingles++
			gap = 0
		} else {
			gap++
		}
	}
	if jingles < 4 {
		t.Fatalf("too few jingles: %v", ids)
	}
}

func TestScheduledWinsAndLoopOnce(t *testing.T) {
	it := &memItems{all: map[uint][]plItem{1: songs(1, 50), 2: songs(100, 3)}}
	show := pl(2, "default")
	show.Schedule = []model.ScheduleItem{{StartTime: 1000, EndTime: 1100, LoopOnce: true}}
	ids, media := play(newPlanner(it, pl(1, "default"), show), it, at("2026-12-29 09:54"), 8, 3*time.Minute)
	want := []uint{1, 1, 2, 2, 2, 1, 1, 1}
	if fmt.Sprint(ids) != fmt.Sprint(want) {
		t.Fatalf("got %v want %v (%v)", ids, want, media)
	}
}

// The block of a lineup is always contiguous (#8746, #8771).
func TestGroupIsContiguous(t *testing.T) {
	it := &memItems{all: map[uint][]plItem{1: songs(1, 50), 2: songs(100, 20), 3: songs(200, 20)}}
	g := pl(9, "per_songs")
	g.Source, g.PerSongs = "group", 4
	g.Members = []model.GroupMember{{PlaylistID: 3, Count: 1}, {PlaylistID: 2, Count: 2}}
	ids, _ := play(newPlanner(it, pl(1, "default"), pl(2, "default"), pl(3, "default"), g), it, at("2026-12-29 10:00"), 24, 3*time.Minute)
	blocks := 0
	for i, id := range ids {
		if id == 3 {
			if i+2 < len(ids) && (ids[i+1] != 2 || ids[i+2] != 2) {
				t.Fatalf("block split: %v", ids)
			}
			blocks++
		}
	}
	if blocks < 2 {
		t.Fatalf("lineup not repeated: %v", ids)
	}
}

func TestPerHour(t *testing.T) {
	it := &memItems{all: map[uint][]plItem{1: songs(1, 50), 2: songs(100, 2)}}
	h := pl(2, "per_hour")
	h.PerHourMinute = 30
	ids, _ := play(newPlanner(it, pl(1, "default"), h), it, at("2026-12-29 10:20"), 30, 4*time.Minute)
	n := 0
	for _, id := range ids {
		if id == 2 {
			n++
		}
	}
	if n != 2 { // 10:30 and 11:30 in two hours
		t.Fatalf("time signals: %d %v", n, ids)
	}
}

func TestNeverStuckWithFewSongs(t *testing.T) {
	it := &memItems{all: map[uint][]plItem{1: songs(1, 2)}}
	p1 := pl(1, "default")
	p1.Order = "shuffle"
	ids, _ := play(newPlanner(it, p1), it, at("2026-12-29 10:00"), 10, time.Minute)
	for _, id := range ids {
		if id == 0 {
			t.Fatal("silence with tracks available")
		}
	}
}

// An empty playlist requested outside the normal round (a timed break) must not stop the program.
func TestInterruptEmptyPlaylist(t *testing.T) {
	pl := &model.Playlist{ID: 7, Name: "Break", Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderShuffle, IsEnabled: true, Interrupt: true}
	p := newPlanner(&memItems{}, pl)
	if got := p.fromPlaylist(pl, time.Now(), 0); len(got) != 0 {
		t.Fatalf("expected no choice, got %d", len(got))
	}
}

func TestLineupOnce(t *testing.T) {
	for name, slot := range map[string]model.ScheduleItem{"single time": {StartTime: 1000, EndTime: 1000}, "once in a slot": {StartTime: 1000, EndTime: 1100, LoopOnce: true}} {
		it := &memItems{all: map[uint][]plItem{1: songs(1, 50), 2: songs(100, 30), 3: songs(200, 30)}}
		g := pl(9, "default")
		g.Source, g.Members, g.Schedule = "group", []model.GroupMember{{PlaylistID: 2, Count: 2}, {PlaylistID: 3, Count: 1}}, []model.ScheduleItem{slot}
		ids, _ := play(newPlanner(it, pl(1, "default"), pl(2, "default"), pl(3, "default"), g), it, at("2026-12-29 09:57"), 9, 3*time.Minute)
		if fmt.Sprint(ids) != "[1 2 2 3 1 1 1 1 1]" {
			t.Errorf("%s: %v", name, ids)
		}
	}
}

// The music of a lineup that is over plays by itself, when the station has nothing else.
func TestNoSilenceAfterLineup(t *testing.T) {
	it := &memItems{all: map[uint][]plItem{1: songs(1, 50), 2: songs(100, 30)}}
	g := pl(9, "default")
	g.Source, g.Members, g.Schedule = "group", []model.GroupMember{{PlaylistID: 1, Count: 2}}, []model.ScheduleItem{{StartTime: 1000, EndTime: 1100}}
	ids, _ := play(newPlanner(it, pl(1, "default"), g), it, at("2026-12-29 10:52"), 8, 3*time.Minute)
	if slices.Contains(ids, 0) {
		t.Errorf("silence: %v", ids)
	}
	ids, _ = play(newPlanner(it, pl(1, "default"), pl(2, "default"), g), it, at("2026-12-29 11:00"), 8, 3*time.Minute)
	if slices.Contains(ids, 1) {
		t.Errorf("it plays by itself while there is other music: %v", ids)
	}
}
