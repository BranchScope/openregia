package core

import (
	"testing"
	"time"

	"openregia/internal/model"
)

// What is older than the radio wants to keep goes away, whoever is still listening and the rest stay.
func TestCleanup(t *testing.T) {
	a, e := trial(t)
	if err := a.UpdateSettings(func(s *Settings) error { s.ListenerDays, s.HistoryDays = 30, 60; return nil }); err != nil {
		t.Fatal(err)
	}
	ago := func(days int) time.Time { return time.Now().AddDate(0, 0, -days) }
	for _, d := range []int{10, 29, 31, 59, 61, 400} {
		end := ago(d).Add(time.Minute)
		if err := a.DB.Create(&model.Listener{StationID: e.id, StartedAt: ago(d), EndedAt: &end}).Error; err != nil {
			t.Fatal(err)
		}
		if err := a.DB.Create(&model.SongHistory{StationID: e.id, StartedAt: ago(d), EndedAt: &end}).Error; err != nil {
			t.Fatal(err)
		}
	}
	a.DB.Create(&model.Listener{StationID: e.id, StartedAt: ago(90)})
	a.cleanup()
	var people, songs int64
	a.DB.Model(&model.Listener{}).Count(&people)
	a.DB.Model(&model.SongHistory{}).Count(&songs)
	if people != 3 || songs != 4 {
		t.Errorf("kept %d listeners and %d plays, not 3 and 4", people, songs)
	}
}
