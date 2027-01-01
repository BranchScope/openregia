package core

import (
	"slices"
	"testing"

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
