package core

import (
	"fmt"
	"math"
	"math/rand"
	"slices"
	"testing"
	"time"

	"openregia/internal/model"
)

// playDays plays a station for some days on a copy of its playlists, as the dress rehearsal does, and returns what went on air.
type onAirTrack struct {
	played
	media uint
	item  plItem
}

func playDays(t *testing.T, p *planner, d *drafted, from time.Time, n int) (out []onAirTrack) {
	t.Helper()
	p.items = d
	for at := from; at.Before(from.AddDate(0, 0, n)); {
		p.starved = nil
		picks := p.next(at)
		if len(picks) == 0 {
			t.Fatal("silence at", at)
		}
		for _, k := range picks {
			if !k.Again && k.Playlist.Order != model.OrderRandom {
				d.take(k.Playlist, k.Item.RowID)
			}
			if p.remember(k.Playlist, k.Item, at); k.Campaign != nil {
				p.recent[0].Campaign = k.Campaign.ID
			}
			out = append(out, onAirTrack{p.recent[0], k.Item.MediaID, k.Item})
			at = at.Add(time.Duration(k.Item.Length * float64(time.Second)))
		}
		for n := len(p.recent); n > 0 && at.Sub(p.recent[n-1].At) > 26*time.Hour; n-- {
			p.recent = p.recent[:n-1]
		}
	}
	return
}

// library makes a playlist: some tracks of each age, in weeks.
func library(from uint, now time.Time, ages map[int]int) (rows []*draftRow) {
	id := from
	keys := []int{}
	for w := range ages {
		keys = append(keys, w)
	}
	slices.Sort(keys)
	for _, w := range keys {
		for range ages[w] {
			id++
			rows = append(rows, &draftRow{Pending: true, ShufflePos: int(id*7919) % 10007, Item: plItem{RowID: id, MediaID: id, SongID: fmt.Sprint("s", id), Title: fmt.Sprint("T", id), Artist: fmt.Sprint("A", id%97), Length: 210,
				Since: now.AddDate(0, 0, -7*w-1), Energy: -1}})
		}
	}
	return
}

func aged(groups []model.RotationGroup, pls map[uint][]*draftRow, now time.Time) *aging {
	a := &aging{groups: groups, since: map[string]time.Time{}, classic: map[uint]bool{}, played: map[string]time.Time{}}
	for id, rows := range pls {
		for _, r := range rows {
			if r.Item.Since.After(a.old(now)) {
				a.rows = append(a.rows, agingRow{Item: r.Item, PlaylistID: id})
				a.since[r.Item.SongID] = r.Item.Since
			} else {
				a.classic[id] = true
			}
		}
	}
	return a
}

func station(now time.Time, groups []model.RotationGroup, lists map[uint][]*draftRow, pls ...*model.Playlist) (*planner, *drafted) {
	rnd := rand.New(rand.NewSource(3))
	p := newPlanner(&memItems{}, pls...)
	d := &drafted{rows: lists, byID: map[uint]*draftRow{}, rnd: rnd}
	for id, rows := range lists {
		for _, r := range rows {
			r.PlaylistID, d.byID[r.Item.RowID] = id, r
		}
	}
	for _, pl := range pls {
		d.sort(pl)
	}
	if groups != nil {
		p.aging = aged(groups, lists, now)
	}
	return p, d
}

func shuffledList(id uint) *model.Playlist {
	x := pl(id, model.PlaylistDefault)
	x.Order = model.OrderShuffle
	return x
}

var bigStation = []model.RotationGroup{{Weeks: 4, PerDay: 5}, {Weeks: 8, PerDay: 2}}

func perDay(l []onAirTrack, n int, of func(onAirTrack) int) map[int]float64 {
	plays, tracks := map[int]float64{}, map[int]map[uint]bool{}
	for _, x := range l {
		g := of(x)
		if tracks[g] == nil {
			tracks[g] = map[uint]bool{}
		}
		plays[g]++
		tracks[g][x.media] = true
	}
	for g := range plays {
		plays[g] /= float64(len(tracks[g]) * n)
	}
	return plays
}

func TestNewMusicPlaysMoreThenLess(t *testing.T) {
	now := at("2026-03-02 00:00")
	list := library(0, now, map[int]int{0: 12, 6: 20, 50: 600})
	p, d := station(now, bigStation, map[uint][]*draftRow{1: list}, shuffledList(1))
	l := playDays(t, p, d, now, 5)
	n := perDay(l, 5, func(x onAirTrack) int { return groupAt(bigStation, x.item.Since, now) })
	t.Logf("%d tracks: new %.2f a day, less often %.2f, classics %.2f", len(l), n[0], n[1], n[-1])
	if math.Abs(n[0]-5) > 0.5 || math.Abs(n[1]-2) > 0.3 || n[-1] > 1 {
		t.Errorf("new %.2f times a day, less often %.2f, classics %.2f", n[0], n[1], n[-1])
	}
	// Spread over the day, and never the same artist twice in a row.
	last := map[uint]time.Time{}
	for i, x := range l {
		if i > 0 && l[i-1].Artists[0] == x.Artists[0] {
			t.Errorf("%s twice in a row at %s", x.Artists[0], x.At)
		}
		if was, ok := last[x.media]; ok && groupAt(bigStation, x.item.Since, now) == 0 && x.At.Sub(was) < 2*time.Hour+30*time.Minute {
			t.Errorf("track %d again after %s", x.media, x.At.Sub(was))
		}
		last[x.media] = x.At
	}
}

// Whatever the number of new tracks, the classics keep a quarter of the time, and the new ones share the rest.
func TestTooManyNewTracksLeaveRoomForTheClassics(t *testing.T) {
	now := at("2026-03-02 00:00")
	p, d := station(now, bigStation, map[uint][]*draftRow{1: library(0, now, map[int]int{0: 300, 50: 200})}, shuffledList(1))
	if _, slower := p.aging.paces(now); slower < 4 || slower > 6 {
		t.Errorf("%.1f times slower", slower)
	}
	l := playDays(t, p, d, now, 4)
	classics, plays := 0, map[uint]int{}
	for _, x := range l {
		if groupAt(bigStation, x.item.Since, now) < 0 {
			classics++
		} else {
			plays[x.media]++
		}
	}
	if share := float64(classics) / float64(len(l)); share < 0.22 || share > 0.35 {
		t.Errorf("classics %.0f%% of the time", share*100)
	}
	least, most := 99, 0
	for _, n := range plays {
		least, most = min(least, n), max(most, n)
	}
	if len(plays) != 300 || most-least > 2 {
		t.Errorf("%d new tracks on air, from %d to %d times", len(plays), least, most)
	}
}

// A library where everything is new, and one where nothing is: no silence, no favorites.
func TestOnlyNewOrOnlyClassics(t *testing.T) {
	now := at("2026-03-02 00:00")
	for _, ages := range []map[int]int{{0: 60}, {0: 3}, {90: 60}} {
		p, d := station(now, bigStation, map[uint][]*draftRow{1: library(0, now, ages)}, shuffledList(1))
		l := playDays(t, p, d, now, 2)
		n := map[uint]int{}
		for _, x := range l {
			n[x.media]++
		}
		least, most := 9999, 0
		for _, v := range n {
			least, most = min(least, v), max(most, v)
		}
		if len(n) < 60 && ages[0] != 3 || most > least*3/2+2 {
			t.Errorf("%v: %d tracks, from %d to %d times", ages, len(n), least, most)
		}
	}
}

// The weeks go by: a track moves on by itself, also in a rehearsal of the days to come.
func TestTracksChangeGroupByThemselves(t *testing.T) {
	groups := []model.RotationGroup{{Weeks: 1, PerDay: 6}, {Weeks: 1, PerDay: 2}}
	since := at("2026-03-02 10:00")
	for day, want := range map[int]int{0: 0, 6: 0, 7: 1, 13: 1, 14: -1, 400: -1} {
		if g := groupAt(groups, since, since.AddDate(0, 0, day)); g != want {
			t.Errorf("after %d days: group %d", day, g)
		}
	}
	now := at("2026-03-02 00:00")
	list := library(0, now, map[int]int{0: 5, 50: 400})
	for _, r := range list[:5] {
		r.Item.Since = now.AddDate(0, 0, -5) // two days as new, then a week less often
	}
	p, d := station(now, groups, map[uint][]*draftRow{1: list}, shuffledList(1))
	l := playDays(t, p, d, now, 12)
	n := make([]int, 12)
	for _, x := range l {
		if x.media <= 5 {
			n[int(x.At.Sub(now)/(24*time.Hour))]++
		}
	}
	t.Log("plays of the five tracks, day by day:", n)
	if last := n[9] + n[10] + n[11]; n[1] < 26 || n[4] > 14 || n[4] < 7 || last > 20 { // as classics they play once a day, like the other four hundred
		t.Error("plays of the five tracks, day by day:", n)
	}
}

// New tracks in a playlist of their own, the classics in another: the weights share out what is left.
func TestNewTracksInAPlaylistOfTheirOwn(t *testing.T) {
	now := at("2026-03-02 00:00")
	a, b, c := shuffledList(1), shuffledList(2), shuffledList(3)
	b.Weight, c.Weight = 6, 2
	p, d := station(now, bigStation, map[uint][]*draftRow{1: library(0, now, map[int]int{1: 10}), 2: library(1000, now, map[int]int{60: 300}), 3: library(2000, now, map[int]int{60: 300})}, a, b, c)
	l := playDays(t, p, d, now, 4)
	n := map[uint]int{}
	for _, x := range l {
		n[x.PlaylistID]++
	}
	if each := float64(n[1]) / 40; math.Abs(each-5) > 0.5 {
		t.Errorf("new tracks %.1f times a day", each)
	}
	if r := float64(n[2]) / float64(n[3]); r < 2.2 || r > 4 {
		t.Errorf("weights 6 and 2, plays %d and %d", n[2], n[3])
	}
}

// The jingle every three tracks, the show on the hour and the list in order do not know that the tracks have an age.
func TestTheRotationLeavesTheRestAlone(t *testing.T) {
	now := at("2026-03-02 00:00")
	all, jingle, show := shuffledList(1), pl(2, model.PlaylistPerSongs), pl(3, model.PlaylistDefault)
	jingle.PerSongs, jingle.IsJingle = 3, true
	show.Schedule = []model.ScheduleItem{{StartTime: 1000, EndTime: 1100}}
	j := library(5000, now, map[int]int{0: 2})
	for i := range j {
		j[i].Item.Length = 8
	}
	s := library(6000, now, map[int]int{0: 40})
	for i := range s {
		s[i].Position = i
	}
	p, d := station(now, bigStation, map[uint][]*draftRow{1: library(0, now, map[int]int{0: 10, 50: 300}), 2: j, 3: s}, all, jingle, show)
	p.aging.rows = slices.DeleteFunc(p.aging.rows, func(r agingRow) bool { return r.PlaylistID != 1 }) // as agingOf does
	gap, last := 0, uint(0)
	for _, x := range playDays(t, p, d, now, 1) {
		if h := x.At.In(p.loc).Hour(); x.PlaylistID == 3 && h != 10 || x.PlaylistID == 1 && h == 10 {
			t.Errorf("playlist %d at %s", x.PlaylistID, x.At)
		}
		if x.PlaylistID == 3 {
			if x.media <= last {
				t.Errorf("out of order: %d after %d", x.media, last)
			}
			last = x.media
		}
		if x.Jingle {
			if gap > 3 {
				t.Errorf("%d tracks without a jingle before %s", gap, x.At)
			}
			gap = 0
		} else {
			gap++
		}
	}
}

func TestNotTooMuchAlike(t *testing.T) {
	p := &planner{recent: []played{{Jingle: true}, {Artists: []string{"Ann"}, Title: "Sea (Live)", BPM: 120, Key: "Am", Energy: 60}}}
	for _, x := range []struct {
		it    plItem
		mixes bool
		close bool
	}{
		{plItem{Artist: "Bob", Title: "Sky", BPM: 121, Key: "Am", Energy: 62}, false, true},
		{plItem{Artist: "Bob", Title: "Sky", BPM: 121, Key: "Am", Energy: 62}, true, false},
		{plItem{Artist: "Bob", Title: "Sky", BPM: 121, Key: "Am", Energy: 80}, false, false},
		{plItem{Artist: "Bob", Title: "Sky", BPM: 121, Key: "F#", Energy: 62}, false, false},
		{plItem{Artist: "Bob", Title: "Sky", BPM: 100, Key: "Am", Energy: 62}, false, false},
		{plItem{Artist: "Bob", Title: "Sky", BPM: 121, Key: "Am", Energy: -1}, false, false},
		{plItem{Artist: "Bob", Title: "Sea [Remix]", Energy: -1}, true, true},
		{plItem{Artist: "ann ", Title: "Sky", Energy: -1}, false, true},
		{plItem{Artist: "Bob & Ann", Artists: []string{"Bob", "Ann"}, Title: "Sky", Energy: -1}, false, true},
	} {
		if got := p.tooClose(x.it, x.mixes); got != x.close {
			t.Errorf("%+v, mixes %t: %t", x.it, x.mixes, got)
		}
	}
}

func TestTheMusicFollowsTheCurve(t *testing.T) {
	now := at("2026-03-02 00:00")
	list := library(0, now, map[int]int{50: 400})
	ranks := make([]float64, 101)
	rnd := rand.New(rand.NewSource(5))
	for i := range ranks {
		ranks[i] = 10 + float64(i)*0.8
	}
	for _, r := range list {
		r.Item.Energy = 10 + rnd.Float64()*80
	}
	week := FlatDays(50)
	for h := range 24 {
		week[0][h], week[1][h] = 15, 85
		if h >= 12 {
			week[0][h] = 85
		}
	}
	for _, rotation := range [][]model.RotationGroup{nil, bigStation} {
		p, d := station(now, rotation, map[uint][]*draftRow{1: list}, shuffledList(1))
		p.mood = &mood{week, ranks, p.loc}
		l := playDays(t, p, d, now, 2)
		far, seen := 0.0, map[uint]time.Time{}
		for _, x := range l {
			far += math.Abs(p.mood.rank(x.item.Energy) - p.mood.target(x.At))
			if was, ok := seen[x.media]; ok && x.At.Sub(was) < p.dup {
				t.Errorf("track %d again after %s", x.media, x.At.Sub(was))
			}
			seen[x.media] = x.At
		}
		far /= float64(len(l))
		t.Logf("%.1f points from the curve on average, %d tracks of 400 on air", far, len(seen))
		if far > 9 {
			t.Errorf("%.1f points from the curve on average", far)
		}
		if len(seen) < 200 {
			t.Errorf("only %d tracks", len(seen))
		}
	}
}

// A curve that asks for what is not there gets the nearest, and the other rules come first.
func TestACurveNobodyCanFollow(t *testing.T) {
	now := at("2026-03-02 00:00")
	list := library(0, now, map[int]int{50: 40})
	for i, r := range list {
		r.Item.Energy = 20 + float64(i%5)
	}
	ranks := make([]float64, 101)
	for i := range ranks {
		ranks[i] = float64(i)
	}
	p, d := station(now, nil, map[uint][]*draftRow{1: list}, shuffledList(1))
	p.mood = &mood{FlatDays(95), ranks, p.loc}
	n := map[uint]int{}
	last := map[uint]time.Time{}
	for _, x := range playDays(t, p, d, now, 1) {
		n[x.media]++
		if was, ok := last[x.media]; ok && x.At.Sub(was) < time.Hour {
			t.Errorf("track %d again after %s", x.media, x.At.Sub(was))
		}
		last[x.media] = x.At
	}
	if len(n) != 40 {
		t.Errorf("%d tracks of 40", len(n))
	}
}

func TestTheCurveBetweenTwoHours(t *testing.T) {
	week := FlatDays(20)
	week[0][23], week[1][0] = 40, 80
	m := &mood{days: week, loc: at("2026-03-02 00:00").Location(), ranks: []float64{}}
	for when, want := range map[string]float64{"2026-03-02 12:30": 20, "2026-03-02 23:00": 40, "2026-03-02 23:30": 60, "2026-03-03 00:00": 80, "2026-03-03 00:45": 35, "2026-03-08 23:59": 20} {
		if got := m.target(at(when)); math.Abs(got-want) > 0.01 {
			t.Errorf("%s: %.1f", when, got)
		}
	}
	m.ranks = nil
	for i := range 101 {
		m.ranks = append(m.ranks, float64(i/2)) // half of them twice
	}
	if r := m.rank(25); r != 50.5 {
		t.Error("in the middle:", r)
	}
	if m.rank(-5) != 0 || m.rank(99) != 100 {
		t.Error("outside:", m.rank(-5), m.rank(99))
	}
	if CheckEnergy(&model.EnergyCurve{Days: FlatDays(101)}) == nil || CheckEnergy(&model.EnergyCurve{Days: week[:6]}) == nil || CheckEnergy(&model.EnergyCurve{Days: week}) != nil {
		t.Error("which curves are good")
	}
}

func TestRotationStyles(t *testing.T) {
	for _, s := range RotationStyles {
		r := model.Rotation{Enabled: true, Groups: slices.Clone(s.Groups)}
		if err := CheckRotation(&r); err != nil || r.Style != s.Style {
			t.Errorf("%s: %v, %q", s.Style, err, r.Style)
		}
		r.Groups[0].PerDay++
		if _ = CheckRotation(&r); r.Style != "" {
			t.Errorf("%s with other numbers is %q", s.Style, r.Style)
		}
	}
	for _, g := range []model.RotationGroup{{Weeks: 0, PerDay: 1}, {Weeks: 1, PerDay: 0}, {Weeks: 1, PerDay: 25}, {Weeks: 105, PerDay: 1}} {
		if CheckRotation(&model.Rotation{Enabled: true, Groups: []model.RotationGroup{g}}) == nil {
			t.Errorf("%+v is fine", g)
		}
	}
	if CheckRotation(&model.Rotation{Enabled: true}) == nil || CheckRotation(&model.Rotation{}) != nil {
		t.Error("without groups")
	}
}

// A small station: eight artists, who are all on air every few minutes. The new tracks have to find their place all the same.
func TestNewMusicOfArtistsWhoAreAlwaysOn(t *testing.T) {
	now := time.Date(2026, 9, 14, 0, 0, 0, 0, time.UTC)
	rows := library(0, now, map[int]int{0: 6, 60: 24})
	for i, r := range rows {
		r.Item.Artist, r.Item.Length = fmt.Sprint("A", i%8), 45
	}
	lists := map[uint][]*draftRow{1: rows}
	p, d := station(now, bigStation, lists, shuffledList(1))
	p.dup = 2 * time.Hour
	l := playDays(t, p, d, now, 3)
	got := perDay(l, 3, func(x onAirTrack) int { return groupAt(bigStation, x.item.Since, now) })
	t.Logf("new %.2f a day, classics %.2f", got[0], got[-1])
	if got[0] < 4.2 || got[0] > 5.5 {
		t.Errorf("each new track plays %.2f times a day instead of 5", got[0])
	}
	for i := 1; i < len(l); i++ {
		if l[i].item.Artist == l[i-1].item.Artist {
			t.Fatalf("%s twice in a row, at %v", l[i].item.Artist, l[i].At)
		}
	}
}
