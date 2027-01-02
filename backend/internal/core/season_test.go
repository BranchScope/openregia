package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

func rome(t *testing.T) *time.Location {
	loc, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestSeasonSpan(t *testing.T) {
	loc := rome(t)
	for _, c := range []struct {
		from     string
		at       int
		to       string
		till     int
		want, by string
	}{
		{"2026-12-08", 0, "2027-01-06", 0, "2026-12-08T00:00:00+01:00", "2027-01-07T00:00:00+01:00"}, // the last day is whole
		{"2026-12-08", 1800, "2026-12-08", 2330, "2026-12-08T18:00:00+01:00", "2026-12-08T23:30:00+01:00"},
		{"2027-03-27", 0, "2027-03-28", 0, "2027-03-27T00:00:00+01:00", "2027-03-29T00:00:00+02:00"},     // 47 hours
		{"2027-03-28", 230, "2027-03-28", 600, "2027-03-28T03:00:00+02:00", "2027-03-28T06:00:00+02:00"}, // half past two does not exist
		{"2026-12-08", 1800, "2026-12-08", 1700, "", ""},
		{"2026-12-08", 0, "2026-12-07", 0, "", ""},
		{"2026-12-08", 0, "2028-12-08", 0, "", ""},
		{"", 0, "2026-12-07", 0, "", ""},
		{"2026-02-31", 0, "2026-12-07", 0, "", ""},
	} {
		from, to, err := SeasonSpan(&model.Season{StartDate: c.from, StartTime: c.at, EndDate: c.to, EndTime: c.till}, loc)
		if (err == nil) != (c.want != "") || err == nil && (from.Format(time.RFC3339) != c.want || to.Format(time.RFC3339) != c.by) {
			t.Errorf("%s %d – %s %d: %s %s %v", c.from, c.at, c.to, c.till, from.Format(time.RFC3339), to.Format(time.RFC3339), err)
		}
	}
}

func period(t *testing.T, id uint, from, to string, s model.Season) model.Season {
	loc := rome(t)
	s.ID = id
	s.From, _ = time.ParseInLocation("2006-01-02 15:04", from, loc)
	s.To, _ = time.ParseInLocation("2006-01-02 15:04", to, loc)
	return s
}

// The programming during a period, and the same as before once it is over: even with one inside the other.
func TestSeasonComesAndGoes(t *testing.T) {
	loc := rome(t)
	evening := []model.ScheduleItem{{StartTime: 2000, EndTime: 2200}}
	l := []model.Season{
		period(t, 1, "2026-12-08 00:00", "2027-01-07 00:00", model.Season{Quiet: true, Playlists: []model.SeasonPlaylist{{PlaylistID: 2, On: true}, {PlaylistID: 3, On: true, Own: true, Times: []model.ScheduleItem{{StartTime: 1000, EndTime: 1200}}}}}),
		period(t, 2, "2026-12-31 20:00", "2027-01-01 06:00", model.Season{Playlists: []model.SeasonPlaylist{{PlaylistID: 2}, {PlaylistID: 4, On: true}}}),
	}
	read := func() []*model.Playlist {
		pls := []*model.Playlist{{ID: 1, IsEnabled: true}, {ID: 2}, {ID: 3, IsEnabled: true, Schedule: evening}, {ID: 4}, {ID: 5, IsEnabled: true, IsJingle: true}}
		for _, p := range pls {
			wearPlaylist(p, l)
		}
		return pls
	}
	kept := read()
	for _, c := range []struct{ at, want string }{
		{"2026-12-07 23:59", "1 3@2000 5"},
		{"2026-12-08 00:00", "2 3@1000 5"},
		{"2026-12-31 19:59", "2 3@1000 5"},
		{"2026-12-31 20:00", "3@1000 4 5"},
		{"2027-01-01 06:00", "2 3@1000 5"},
		{"2027-01-07 00:00", "1 3@2000 5"},
		{"2026-12-10 12:00", "2 3@1000 5"}, // and back, as a rehearsal does
	} {
		at, _ := time.ParseInLocation("2006-01-02 15:04", c.at, loc)
		for name, pls := range map[string][]*model.Playlist{"new": read(), "the same ones": kept} {
			var got []string
			for _, p := range todays(pls, nil, at) {
				if s := fmt.Sprint(p.ID); len(p.Schedule) > 0 {
					got = append(got, s+"@"+fmt.Sprint(p.Schedule[0].StartTime))
				} else {
					got = append(got, s)
				}
			}
			if strings.Join(got, " ") != c.want {
				t.Errorf("%s, %s: got %v, want %s", c.at, name, got, c.want)
			}
		}
	}
	if pls := []*model.Playlist{{ID: 1, IsEnabled: true}}; &dressed(pls, time.Now())[0] != &pls[0] {
		t.Error("without periods nothing should be copied")
	}
}

// What somebody put on a date of its own, such as a show recorded in pieces, is not the usual music: it goes on air also when that stops.
func TestSeasonLeavesDates(t *testing.T) {
	day := func(from, to string) []model.ScheduleItem {
		return []model.ScheduleItem{{StartTime: 2100, EndTime: 2200, StartDate: from, EndDate: to, LoopOnce: true}}
	}
	l := []model.Season{period(t, 1, "2026-12-08 00:00", "2027-01-07 00:00", model.Season{Quiet: true, Playlists: []model.SeasonPlaylist{{PlaylistID: 2, On: true}, {PlaylistID: 5}}})}
	at, _ := time.ParseInLocation("2006-01-02 15:04", "2026-12-20 21:10", rome(t))
	for _, c := range []struct {
		why  string
		p    model.Playlist
		want bool
	}{
		{"the usual music", model.Playlist{ID: 1}, false},
		{"on one date", model.Playlist{ID: 3, Schedule: day("2026-12-20", "2026-12-20")}, true},
		{"on one date, and every week", model.Playlist{ID: 4, Schedule: append(day("2026-12-20", "2026-12-20"), model.ScheduleItem{StartTime: 2000, EndTime: 2200})}, false},
		{"turned off by name", model.Playlist{ID: 5, Schedule: day("2026-12-20", "2026-12-20")}, false},
		{"for months", model.Playlist{ID: 6, Schedule: day("2026-10-01", "2026-12-31")}, false},
	} {
		p := c.p
		p.IsEnabled = true
		if wearPlaylist(&p, l); (len(todays([]*model.Playlist{&p}, nil, at)) == 1) != c.want {
			t.Errorf("%s: on air %v, want %v", c.why, !c.want, c.want)
		}
	}
}

func TestSeasonClocks(t *testing.T) {
	all := make([]int, 168)
	for i := range all {
		all[i] = i
	}
	clocks := []*model.Clock{{ID: 1, Hours: all, IsEnabled: true}, {ID: 2, Hours: []int{10}}, {ID: 3, Hours: []int{11}, IsEnabled: true}}
	l := []model.Season{period(t, 1, "2026-12-07 00:00", "2026-12-08 00:00", model.Season{Clocks: []model.SeasonClock{{ClockID: 2, On: true}, {ClockID: 3}}})}
	for _, c := range clocks {
		wearClock(c, l)
	}
	for when, want := range map[string]uint{"2026-12-07 10:20": 2, "2026-12-07 11:20": 1, "2026-12-14 10:20": 1} { // Mondays
		at, _ := time.ParseInLocation("2006-01-02 15:04", when, rome(t))
		if h, ok := clockAt(clocks, nil, at); !ok || h.ID != want {
			t.Errorf("%s: clock %v, want %d", when, h.Clock, want)
		}
	}
}

// What the calendar shows: the times are cut where the period begins and ends.
func TestSeasonSlots(t *testing.T) {
	loc := rome(t)
	at := func(s string) time.Time { x, _ := time.ParseInLocation("2006-01-02 15:04", s, loc); return x }
	show := func(l []SeasonSlot) (out []string) {
		for _, s := range l {
			x := s.Start.Format("02 15:04") + "-" + s.End.Format("02 15:04")
			if !s.On {
				x += " off"
			}
			out = append(out, x)
		}
		return out
	}
	night := []model.ScheduleItem{{StartTime: 2200, EndTime: 200}}
	p := &model.Playlist{ID: 1, IsEnabled: true, Schedule: night}
	l := []model.Season{period(t, 1, "2026-12-08 00:00", "2026-12-09 23:00", model.Season{Playlists: []model.SeasonPlaylist{{PlaylistID: 1}}})}
	wearPlaylist(p, l)
	if got, want := show(PlaylistSlots(p, at("2026-12-07 12:00"), at("2026-12-11 12:00"))), []string{"07 22:00-08 00:00", "09 23:00-10 02:00", "10 22:00-11 02:00"}; !slices.Equal(got, want) {
		t.Errorf("turned off: %v, want %v", got, want)
	}
	p = &model.Playlist{ID: 1, Schedule: night}
	l = []model.Season{period(t, 1, "2026-12-08 00:00", "2026-12-09 00:00", model.Season{Playlists: []model.SeasonPlaylist{{PlaylistID: 1, On: true, Own: true, Times: []model.ScheduleItem{{StartTime: 800, EndTime: 900}}}}})}
	wearPlaylist(p, l)
	if got, want := show(PlaylistSlots(p, at("2026-12-07 12:00"), at("2026-12-09 12:00"))), []string{"07 22:00-08 00:00 off", "08 08:00-08 09:00", "09 00:00-09 02:00 off"}; !slices.Equal(got, want) {
		t.Errorf("turned on: %v, want %v", got, want)
	}
	// A period that says nothing of the times does not cut what goes on.
	p = &model.Playlist{ID: 1, IsEnabled: true, Schedule: night}
	l = []model.Season{period(t, 1, "2026-12-08 00:00", "2026-12-09 00:00", model.Season{Playlists: []model.SeasonPlaylist{{PlaylistID: 1, On: true}}})}
	wearPlaylist(p, l)
	if got, want := show(PlaylistSlots(p, at("2026-12-07 12:00"), at("2026-12-08 12:00"))), []string{"07 22:00-08 02:00"}; !slices.Equal(got, want) {
		t.Errorf("as usual: %v, want %v", got, want)
	}
	event := uint(7)
	d := &model.Streamer{ID: 3, Schedule: []model.ScheduleItem{{StartTime: 2100, EndTime: 2200}, {StartTime: 1500, EndTime: 1600, StartDate: "2026-12-08", EndDate: "2026-12-08", EventID: &event}}}
	l = []model.Season{period(t, 1, "2026-12-08 00:00", "2026-12-09 00:00", model.Season{DJs: []model.SeasonDJ{{StreamerID: 3}}})}
	var got []string
	for _, s := range DJSlots(d, l, at("2026-12-07 12:00"), at("2026-12-10 12:00")) {
		got = append(got, s.Start.Format("02 15:04"))
	}
	if want := []string{"07 21:00", "08 15:00", "09 21:00"}; !slices.Equal(got, want) { // the turn is off, the event is not
		t.Errorf("turns: %v, want %v", got, want)
	}
}

// The check-up looks at the coming week as it will be: a period that leaves hours without music is told before, and one that is about to end does not worry anybody.
func TestDBGapsDuringASeason(t *testing.T) {
	a, e := trial(t)
	now := time.Now().In(e.Loc()).Truncate(time.Hour)
	clock := func(h int) int { return now.Add(time.Duration(h)*time.Hour).Hour() * 100 }
	ms := e.music(t, 20, 200)
	list := func(name string, on bool, times ...model.ScheduleItem) uint {
		p := &model.Playlist{StationID: e.id, Name: name, IsEnabled: on, Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderShuffle, Schedule: times}
		if err := a.DB.Create(p).Error; err != nil {
			t.Fatal(err)
		}
		for _, m := range ms {
			if err := a.DB.Create(&model.PlaylistMedia{PlaylistID: p.ID, MediaID: m.ID}).Error; err != nil {
				t.Fatal(err)
			}
		}
		return p.ID
	}
	a.DB.Where("station_id = ?", e.id).Delete(&model.Playlist{})
	list("Usual", true)
	feast := list("Feast", false)
	some := []model.ScheduleItem{{StartTime: clock(-1), EndTime: clock(3)}}
	quiet := func(from, to time.Time, own bool) []model.Season {
		x := model.SeasonPlaylist{PlaylistID: feast, On: true, Own: own}
		if own {
			x.Times = some
		}
		return []model.Season{{ID: 1, Quiet: true, From: from, To: to, Playlists: []model.SeasonPlaylist{x}}}
	}
	for _, c := range []struct {
		why string
		l   []model.Season
		gap bool
	}{
		{"no period", nil, false},
		{"one that is about to end", quiet(now.Add(-24*time.Hour), now.Add(2*time.Hour), true), false},
		{"one tomorrow, with music all the time", quiet(now.Add(24*time.Hour), now.Add(72*time.Hour), false), false},
		{"one tomorrow, with music for four hours a day", quiet(now.Add(24*time.Hour), now.Add(72*time.Hour), true), true},
		{"the same, next month", quiet(now.Add(24*30*time.Hour), now.Add(24*33*time.Hour), true), false},
	} {
		e.seasons.Store(&c.l)
		e.markPlaylists(time.Now())
		got := slices.ContainsFunc(e.Health(), func(x Check) bool { return x.Title == i18n.Note("theres_a_gap_in_the_schedule") })
		if got != c.gap {
			t.Errorf("%s: a gap %v, want %v", c.why, got, c.gap)
		}
	}
}

// What plays outside the schedule keeps to the period too: the tracks the listeners vote for, and those that play by themselves if all the rest fails.
func TestDBSeasonOutsideTheSchedule(t *testing.T) {
	a, e := trial(t)
	a.DB.Where("station_id = ?", e.id).Delete(&model.Playlist{})
	ms := e.music(t, 20, 200)
	usual := &model.Playlist{StationID: e.id, Name: "Usual", IsEnabled: true, InRequests: true, Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderShuffle}
	feast := &model.Playlist{StationID: e.id, Name: "Feast", Mix: true, InRequests: true, Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderShuffle}
	web := &model.Playlist{StationID: e.id, Name: "From outside", Type: model.PlaylistDefault, Source: model.SourceRemote, RemoteURL: "http://example.com/live", RemoteType: "stream"}
	for _, p := range []*model.Playlist{usual, feast, web} {
		if err := a.DB.Create(p).Error; err != nil {
			t.Fatal(err)
		}
	}
	a.DB.Model(&model.Playlist{}).Where("id IN ?", []uint{feast.ID, web.ID}).Update("is_enabled", false)
	root := a.Path("media", "trial")
	a.DB.Model(&model.StorageLocation{}).Where("id = ?", e.st.Load().MediaStorageID).Updates(map[string]any{"adapter": "local", "path": root})
	a.Store.Forget(e.st.Load().MediaStorageID)
	of := map[uint]string{}
	for i, m := range ms {
		p := usual
		if i >= 10 {
			p = feast
		}
		of[m.ID] = p.Name
		if err := errors.Join(a.DB.Create(&model.PlaylistMedia{PlaylistID: p.ID, MediaID: m.ID}).Error, os.MkdirAll(filepath.Dir(filepath.Join(root, m.Path)), 0o755), os.WriteFile(filepath.Join(root, m.Path), []byte(p.Name), 0o644), os.MkdirAll(e.dir(), 0o755)); err != nil {
			t.Fatal(err)
		}
	}
	a.DB.Model(&model.Media{}).Where("id > 0").Update("analyzed", true)
	a.DB.Exec(`UPDATE stations SET rotation = '{"enabled":true}' WHERE id = ?`, e.id)
	now := time.Now()
	quiet := func(id uint) []model.Season {
		return []model.Season{{ID: 1, Quiet: true, From: now.Add(-time.Hour), To: now.Add(time.Hour), Playlists: []model.SeasonPlaylist{{PlaylistID: id, On: true}}}}
	}
	for _, c := range []struct {
		why        string
		l          []model.Season
		vote, rest string
	}{
		{"as usual", nil, "Usual", "Usual"},
		{"only the music of the period", quiet(feast.ID), "Feast", "Feast"},
		{"only a stream from outside", quiet(web.ID), "", "Usual"}, // better the usual music than silence
	} {
		e.seasons.Store(&c.l)
		e.markPlaylists(now)
		got := map[string]bool{}
		for _, x := range e.candidates(&model.NextVote{Choices: 4}, &OnAir{}) {
			got[of[x.MediaID]] = true
		}
		if c.vote == "" && len(got) > 0 || c.vote != "" && (len(got) != 1 || !got[c.vote]) {
			t.Errorf("%s: the vote is among %v, want %q", c.why, got, c.vote)
		}
		e.writeEmergency()
		for range 5 {
			if x := of[e.coverTrack(60).ID]; x != c.rest {
				t.Errorf("%s: what covers a live is from %q, want %q", c.why, x, c.rest)
			}
		}
		var heard, beat int64
		a.DB.Raw("SELECT count(*) FROM media m WHERE "+needEnergy+" AND m.id > ?", ms[9].ID).Scan(&heard)
		a.DB.Raw("SELECT count(*) FROM media m WHERE " + needTempo).Scan(&beat)
		if want := int64(10); c.vote == "Feast" && (heard != want || beat != want) || c.vote != "Feast" && heard+beat > 0 {
			t.Errorf("%s: of the music of the period %d tracks have their energy measured and %d their tempo", c.why, heard, beat)
		}
		b, _ := os.ReadFile(e.dir("emergency.m3u"))
		got = map[string]bool{}
		for _, f := range strings.Split(strings.TrimSpace(string(b)), "\n")[1:] {
			name, _ := os.ReadFile(f)
			got[string(name)] = true
		}
		if len(got) != 1 || !got[c.rest] {
			t.Errorf("%s: if all the rest fails it plays %v, want %q", c.why, got, c.rest)
		}
	}
}

// With the rotation by age on, a playlist that is off as a rule still has its music when a period or an experiment puts it on air.
func TestDBRotationWithAPlaylistThatIsUsuallyOff(t *testing.T) {
	a, e := trial(t)
	a.DB.Where("station_id = ?", e.id).Delete(&model.Playlist{})
	ms := e.music(t, 60, 200)
	a.DB.Model(&model.Media{}).Where("id > 0").Update("uploaded_at", time.Now().AddDate(-2, 0, 0)) // all classics
	a.DB.Model(&model.Media{}).Where("id IN ?", []uint{ms[0].ID, ms[30].ID}).Update("uploaded_at", time.Now().AddDate(0, 0, -3))
	list := func(name string, on bool, from int) *model.Playlist {
		p := &model.Playlist{StationID: e.id, Name: name, IsEnabled: true, Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderShuffle, Weight: 3}
		if err := a.DB.Create(p).Error; err != nil {
			t.Fatal(err)
		}
		if !on {
			a.DB.Model(p).Update("is_enabled", false)
		}
		for i := range 30 {
			if err := a.DB.Create(&model.PlaylistMedia{PlaylistID: p.ID, MediaID: ms[from+i].ID, Position: i + 1, Pending: true}).Error; err != nil {
				t.Fatal(err)
			}
		}
		return p
	}
	usual, other := list("Usual", true, 0), list("Other", false, 30)
	now := time.Now()
	for _, c := range []struct {
		why  string
		l    []model.Season
		swap *model.Swap
		want uint
	}{
		{"as usual", nil, nil, usual.ID},
		{"a period", []model.Season{{ID: 1, Quiet: true, From: now.Add(-time.Hour), To: now.Add(24 * time.Hour), Playlists: []model.SeasonPlaylist{{PlaylistID: other.ID, On: true}}}}, nil, other.ID},
		{"an experiment", nil, &model.Swap{ID: 1, Kind: model.SwapPlaylist, A: usual.ID, B: other.ID, Start: now.In(e.Loc()).Format(time.DateOnly), Days: 2, BFirst: true}, other.ID},
	} {
		e.seasons.Store(&c.l)
		st := *e.st.Load()
		st.Rotation, st.Swap = RotationStyles[0], c.swap
		st.Rotation.Enabled = true
		e.st.Store(&st)
		pls, err := e.readPlaylists()
		if err != nil {
			t.Fatal(err)
		}
		p := e.planner(pls, nil)
		for i := range 12 {
			at := now.Add(time.Duration(i) * 200 * time.Second)
			p.turn(at)
			p.starved = nil
			got := p.next(at)
			if len(got) == 0 {
				t.Errorf("%s: nothing to play at the track number %d", c.why, i+1)
				break
			}
			if got[0].Playlist.ID != c.want {
				t.Errorf("%s: it plays from %q", c.why, got[0].Playlist.Name)
				break
			}
			p.remember(got[0].Playlist, got[0].Item, at)
		}
	}
	// Tried in advance: now there is only the music of a period, in three days the usual one comes back, and then there is another period.
	st := *e.st.Load()
	st.Swap = nil
	e.st.Store(&st)
	day := 24 * time.Hour
	l := []model.Season{{ID: 1, Quiet: true, From: now.Add(-day), To: now.Add(3 * day), Playlists: []model.SeasonPlaylist{{PlaylistID: other.ID, On: true}}},
		{ID: 2, Quiet: true, From: now.Add(6 * day), To: now.Add(9 * day), Playlists: []model.SeasonPlaylist{{PlaylistID: other.ID, On: true}}}}
	e.seasons.Store(&l)
	for d, want := range map[int]string{1: "Other", 4: "Usual", 7: "Other"} {
		from := now.Add(time.Duration(d) * day)
		r, err := e.Rehearse(t.Context(), from, from.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, x := range r.Items {
			if x.Playlist == want {
				n++
			}
		}
		if n < 10 || n < len(r.Items)-1 {
			t.Errorf("in %d days it would play %d things, and %d are from %q", d, len(r.Items), n, want)
		}
	}
}
