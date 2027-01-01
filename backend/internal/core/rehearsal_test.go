package core

import (
	"testing"
	"time"

	"openregia/internal/model"
)

// A track heard just before the time people ask about comes back too soon, like one heard during it.
func TestRehearsalRemembersBefore(t *testing.T) {
	from := at("2026-12-29 10:00")
	r := &rehearsal{p: &planner{dup: 2 * time.Hour, recent: []played{{SongID: SongID("Mina", "Città vuota"), Artists: []string{"Mina"}, At: from.Add(-90 * time.Minute)}}},
		out: &Rehearsal{From: from, To: from.Add(time.Hour), Items: []Rehearsed{{At: from.Add(5 * time.Minute), Kind: "track", MediaID: 1, Title: "Città vuota", Artist: "Mina", Seconds: 180}}}}
	r.lookAtTheTracks()
	if len(r.out.Remarks) != 1 || r.out.Remarks[0].Kind != "repeat" {
		t.Errorf("%+v", r.out.Remarks)
	}
}

// A rehearsal of a whole day on a busy station: the sponsor plays as many times as it bought.
func TestRehearsalSponsors(t *testing.T) {
	a, e := trial(t)
	ms := e.music(t, 200, 100)
	list := func(from, to int, p *model.Playlist) {
		p.StationID, p.IsEnabled, p.Source, p.Weight = e.id, true, model.SourceSongs, 3
		a.DB.Create(p)
		for i, m := range ms[from:to] {
			a.DB.Create(&model.PlaylistMedia{PlaylistID: p.ID, MediaID: m.ID, Position: i + 1, Pending: true})
		}
	}
	list(0, 190, &model.Playlist{Name: "Rotation", Type: model.PlaylistDefault, Order: model.OrderShuffle})
	list(190, 199, &model.Playlist{Name: "Jingles", Type: model.PlaylistPerSongs, PerSongs: 1, IsJingle: true, Order: model.OrderShuffle})
	a.DB.Model(&model.Media{}).Where("id IN (SELECT media_id FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE p.is_jingle)").Update("length", 8)
	a.DB.Create(&model.Campaign{StationID: e.id, Name: "Sponsor", IsEnabled: true, PerDay: 6, Spots: []uint{ms[199].ID}})
	day := time.Now().In(e.Loc())
	day = time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, e.Loc())
	r, err := e.Rehearse(t.Context(), day, day.Add(24*time.Hour-time.Second))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, x := range r.Items {
		if x.Kind == "sponsor" {
			n++
		}
	}
	if n != 6 {
		t.Errorf("the sponsor bought 6 plays and has %d, among %d things on air", n, len(r.Items))
	}
}
