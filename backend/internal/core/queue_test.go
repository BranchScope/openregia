package core

import (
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
