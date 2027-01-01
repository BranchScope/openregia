package core

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"openregia/internal/model"
)

// "is" and "is not" are one the opposite of the other, also for a track with several genres or artists.
func TestSmartIsNot(t *testing.T) {
	a, e := trial(t)
	ms := e.music(t, 5, 200)
	for i, x := range []map[string]any{{"genre": "Jazz"}, {"genre": "Rock; Jazz", "artist": "Mina feat. Celentano"}, {"genre": "Rock", "artist": "Celentano"}, {"genre": ""}, {"genre": "Jazz Rock", "artist": "Celentano Tribute"}} {
		if err := a.DB.Model(&ms[i]).Updates(x).Error; err != nil {
			t.Fatal(err)
		}
	}
	st := e.st.Load()
	for _, x := range []struct {
		field, value string
		is           []uint
	}{{"genre", "jazz", []uint{ms[0].ID, ms[1].ID}}, {"artist", "Celentano", []uint{ms[1].ID, ms[2].ID}}} {
		find := func(op string) (ids []uint) {
			if err := a.smartQuery(st.ID, st.MediaStorageID, &model.SmartRules{Enabled: true, Rules: []model.SmartRule{{Field: x.field, Op: op, Value: x.value}}}).Order("m.id").Pluck("m.id", &ids).Error; err != nil {
				t.Fatal(err)
			}
			return ids
		}
		if got := find("is"); !slices.Equal(got, x.is) {
			t.Errorf("%s is %s: %v instead of %v", x.field, x.value, got, x.is)
		}
		var not []uint
		for _, m := range ms {
			if !slices.Contains(x.is, m.ID) {
				not = append(not, m.ID)
			}
		}
		if got := find("is_not"); !slices.Equal(got, not) {
			t.Errorf("%s is not %s: %v instead of %v", x.field, x.value, got, not)
		}
	}
}

// A playlist that keeps only some tracks keeps the ones its order says.
func TestSmartOrder(t *testing.T) {
	a, e := trial(t)
	ms, now := e.music(t, 6, 200), time.Now()
	other := uint(e.id + 1000)
	for i, m := range ms {
		a.DB.Model(&m).Update("uploaded_at", now.AddDate(0, 0, []int{-3, -1, -5, -2, -6, -4}[i]))
		for n := range []int{2, 0, 5, 1, 3, 4}[i] {
			a.DB.Create(&model.SongHistory{StationID: e.id, MediaID: &m.ID, SongID: m.SongID, StartedAt: now.Add(-time.Duration(n+1) * 24 * time.Hour)})
		}
		for n := range 10 - i { // another station, and months ago: they do not count
			a.DB.Create(&model.SongHistory{StationID: other, MediaID: &m.ID, SongID: m.SongID, StartedAt: now.Add(-time.Duration(n) * time.Hour)})
			a.DB.Create(&model.SongHistory{StationID: e.id, MediaID: &m.ID, SongID: m.SongID, StartedAt: now.AddDate(0, -3, -n)})
		}
		for n := range []int{0, 4, 1, 3, 2, 5}[i] {
			a.DB.Create(&model.SongVote{StationID: e.id, SongID: m.SongID, IPHash: fmt.Sprint(n), Value: 1, CreatedAt: now})
		}
	}
	st := e.st.Load()
	ask := func(r model.SmartRules) (got []int) {
		var ids []uint
		if err := a.smartQuery(st.ID, st.MediaStorageID, &r).Pluck("m.id", &ids).Error; err != nil {
			t.Fatal(err)
		}
		for _, id := range ids {
			got = append(got, slices.IndexFunc(ms, func(m model.Media) bool { return m.ID == id }))
		}
		return got
	}
	for sort, want := range map[string][]int{"newest": {1, 3, 0}, "oldest": {4, 2, 5}, "liked": {5, 1, 3}, "most_played": {2, 5, 4}, "least_played": {1, 3, 0}} {
		if got := ask(model.SmartRules{Enabled: true, Limit: 3, Sort: sort}); !slices.Equal(got, want) {
			t.Errorf("%s: %v instead of %v", sort, got, want)
		}
	}
	for field, want := range map[string][]int{"plays": {2, 4, 5}, "likes": {1, 3, 5}, "played": {1}} {
		v := "3"
		if field == "played" { // the days since the last time
			v = "80"
		}
		got := ask(model.SmartRules{Enabled: true, Rules: []model.SmartRule{{Field: field, Op: "at_least", Value: v}}})
		if slices.Sort(got); !slices.Equal(got, want) {
			t.Errorf("%s: %v instead of %v", field, got, want)
		}
	}
}
