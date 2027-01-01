package core

import (
	"math"
	"slices"
	"testing"
	"time"

	"openregia/internal/model"
)

// A day of a station that plays something short after every track: what played this morning must still count tonight.
func TestHistoryOfABusyDay(t *testing.T) {
	a, e := trial(t)
	ms := e.music(t, 3, 180)
	ad := model.Campaign{StationID: e.id, Name: "Sponsor", IsEnabled: true, PerDay: 4, Spots: []uint{ms[1].ID}}
	often := model.Playlist{StationID: e.id, Name: "Every 20 hours", IsEnabled: true, Type: model.PlaylistPerMinutes, PerMinutes: 20 * 60, Source: model.SourceSongs}
	seldom := model.Playlist{StationID: e.id, Name: "Every 900 tracks", IsEnabled: true, Type: model.PlaylistPerSongs, PerSongs: 900, Source: model.SourceSongs}
	for _, x := range []any{&ad, &often, &seldom} {
		if err := a.DB.Create(x).Error; err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	var hist []model.SongHistory
	for at := now.Add(-60 * time.Hour); at.Before(now); at = at.Add(3 * time.Minute) { // 1,200 tracks, each with its jingle
		hist = append(hist, model.SongHistory{StationID: e.id, StartedAt: at, SongID: ms[0].SongID, Title: "x", Visible: true}, model.SongHistory{StationID: e.id, StartedAt: at.Add(170 * time.Second), Title: "jingle"})
	}
	for range ad.PerDay {
		hist = append(hist, model.SongHistory{StationID: e.id, StartedAt: now.Add(-20 * time.Hour), CampaignID: &ad.ID, Title: "ad"})
	}
	hist = append(hist, model.SongHistory{StationID: e.id, StartedAt: now.Add(-18 * time.Hour), PlaylistID: &often.ID, Title: "often", Visible: true},
		model.SongHistory{StationID: e.id, StartedAt: now.Add(-50 * time.Hour), PlaylistID: &seldom.ID, Title: "seldom", Visible: true})
	if err := a.DB.CreateInBatches(&hist, 500).Error; err != nil {
		t.Fatal(err)
	}
	p := e.planner([]*model.Playlist{&often, &seldom}, nil)
	n := 0
	for _, h := range p.recent {
		if h.Campaign == ad.ID {
			n++
		}
	}
	if n != ad.PerDay {
		t.Errorf("the sponsor played %d times today, the AutoDJ knows of %d", ad.PerDay, n)
	}
	if ok, why := p.due(&often, now); ok {
		t.Errorf("it played 18 hours ago and it should play every 20: %s", why)
	}
	if ok, why := p.due(&seldom, now); !ok {
		t.Errorf("1,000 tracks later, a playlist that plays every 900 is not due: %s", why)
	}
}

// A lineup every hour: once it has played, it waits its hour like any other playlist.
func TestLineupEveryHour(t *testing.T) {
	a, e := trial(t)
	ms := e.music(t, 40, 180)
	list := func(name string, from, n int) *model.Playlist {
		p := &model.Playlist{StationID: e.id, Name: name, IsEnabled: true, Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderShuffle, Weight: 3}
		if err := a.DB.Create(p).Error; err != nil {
			t.Fatal(err)
		}
		for i := range n {
			if err := a.DB.Create(&model.PlaylistMedia{PlaylistID: p.ID, MediaID: ms[from+i].ID, Position: i + 1, Pending: true}).Error; err != nil {
				t.Fatal(err)
			}
		}
		return p
	}
	list("Rotation", 0, 30)
	news := list("News", 30, 10)
	lineup := &model.Playlist{StationID: e.id, Name: "Lineup", IsEnabled: true, Type: model.PlaylistPerMinutes, PerMinutes: 60, Source: model.SourceGroup, Order: model.OrderShuffle, Weight: 3, Members: []model.GroupMember{{PlaylistID: news.ID, Count: 2}}}
	if err := a.DB.Create(lineup).Error; err != nil {
		t.Fatal(err)
	}
	var played []string
	for range 24 { // an hour and ten minutes of tracks, one at a time as they go on air
		e.locked(e.fill)
		q := e.rows()[0]
		played = append(played, q.Title)
		id := q.ID
		if err := a.DB.Create(&model.SongHistory{StationID: e.id, StartedAt: q.PlayAt, SongID: q.SongID, MediaID: q.MediaID, PlaylistID: q.PlaylistID, Title: q.Title, Visible: true}).Error; err != nil {
			t.Fatal(err)
		}
		a.DB.Model(&model.SongHistory{}).Where("station_id = ?", e.id).Update("started_at", modelExpr("started_at - interval '3 minutes'"))
		a.DB.Model(&model.QueueItem{}).Where("station_id = ?", e.id).Update("play_at", modelExpr("play_at - interval '3 minutes'"))
		a.DB.Delete(&model.QueueItem{}, id)
	}
	n := 0
	for _, x := range played {
		for _, m := range ms[30:] {
			if m.Title == x {
				n++
			}
		}
	}
	if n < 2 || n > 4 { // at the beginning, and again after an hour
		t.Errorf("%d tracks out of %d come from a lineup that plays 2 every hour: %q", n, len(played), played)
	}
}

// "Rebuild the queue" chooses other tracks: whoever presses it does not like the ones they see.
func TestQueueClearChoosesAgain(t *testing.T) {
	a, e := trial(t)
	ms := e.music(t, 60, 180)
	p := &model.Playlist{StationID: e.id, Name: "Rotation", IsEnabled: true, Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderShuffle, Weight: 3}
	a.DB.Create(p)
	for i, m := range ms {
		a.DB.Create(&model.PlaylistMedia{PlaylistID: p.ID, MediaID: m.ID, Position: i + 1, Pending: true, ShufflePos: (i * 7919) % 1000})
	}
	titles := func() (l []string) {
		for _, q := range e.rows() {
			l = append(l, q.Title)
		}
		return l
	}
	e.locked(e.fill)
	was := titles()
	e.QueueClear()
	now := titles()
	for _, x := range was {
		if slices.Contains(now, x) {
			t.Errorf("%q is still there: %q, then %q", x, was, now)
			break
		}
	}
	var left int64
	if a.DB.Model(&model.PlaylistMedia{}).Where("playlist_id = ? AND pending", p.ID).Count(&left); int(left) != len(ms)-len(now) {
		t.Errorf("%d tracks are still to be played in this round, out of %d, with %d in the queue", left, len(ms), len(now))
	}
}

// The first track of the queue starts when the crossfade begins, not when the one on air is over.
func TestWhenTheNextOneStarts(t *testing.T) {
	a, e := trial(t)
	ms := e.music(t, 10, 200)
	p := &model.Playlist{StationID: e.id, Name: "Rotation", IsEnabled: true, Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderSequential, Weight: 3}
	a.DB.Create(p)
	for i, m := range ms {
		a.DB.Create(&model.PlaylistMedia{PlaylistID: p.ID, MediaID: m.ID, Position: i + 1, Pending: true})
	}
	start := time.Now().Add(-time.Minute)
	e.locked(func() {
		e.now = &OnAir{Title: "x", StartedAt: start, Duration: 180}
		e.fill()
	})
	cross := e.overlap()
	for i, q := range e.rows() {
		if want := start.Add(180*time.Second - cross + time.Duration(i)*(200*time.Second-cross)); cross == 0 || q.PlayAt.Sub(want).Abs() > time.Second {
			t.Errorf("number %d at %v instead of %v", i+1, q.PlayAt.Sub(start), want.Sub(start))
		}
	}
	rows := e.rows()
	a.DB.Model(&rows[0]).Updates(map[string]any{"is_jingle": true, "duration": 10})
	e.locked(func() { // a jingle is not eaten by the crossfade: what comes after it waits for its end
		e.now.Jingle = true
		e.fill()
	})
	rows = e.rows()
	for i, want := range []float64{180 - .6, 180 - .6 + 10 - .6, 180 - .6 + 10 - .6 + 200 - cross.Seconds()} {
		if got := rows[i].PlayAt.Sub(start).Seconds(); math.Abs(got-want) > 1 {
			t.Errorf("after a jingle, number %d at %.1f instead of %.1f", i+1, got, want)
		}
	}
	e.locked(func() { // almost over: never in the past
		e.now.StartedAt = time.Now().Add(-179 * time.Second)
		e.fill()
	})
	if q := e.rows()[0]; time.Since(q.PlayAt) > time.Second {
		t.Errorf("the next one started %v ago", time.Since(q.PlayAt))
	}
}
