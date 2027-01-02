package core

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

func TestPosterKey(t *testing.T) {
	for key, want := range map[string]bool{"show-3": true, "episode-12": true, "guest-1": true, "usual-0": false, "show-0": false, "show-": false, "show": false, "show--1": false, "film-3": false, "show-99999999999": false, "": false} {
		if _, _, ok := PosterKey(key); ok != want {
			t.Errorf("%q: %v", key, ok)
		}
	}
}

func TestTheDay(t *testing.T) {
	dir := t.TempDir()
	for lang, texts := range map[string]string{"en": `"day_at_time":"{day}, {time}","weekday_and_day":"{weekday}, {day}","friday":"Friday","day_in_january":"January {day}"`, "it": `"day_at_time":"{day}, {time}","weekday_and_day":"{weekday} {day}","friday":"venerdì","day_in_january":"{day} gennaio"`} {
		if err := os.WriteFile(filepath.Join(dir, lang+".json"), []byte(`{"texts":{`+texts+`}}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	i18n.Load(dir)
	at := time.Date(2026, 1, 9, 21, 0, 0, 0, time.UTC)
	for lang, want := range map[string]string{"en": "Friday, January 9, 9:00 PM", "it": "Venerdì 9 gennaio, 21:00"} {
		if s := theDay(lang, at); s != want {
			t.Errorf("%s: %q", lang, s)
		}
	}
}

// What is corrected stays, and the rest goes on following the show.
func TestFinish(t *testing.T) {
	a := Bare(Config{DataDir: t.TempDir()})
	a.settings.Store(&Settings{BaseURL: "https://radio.example.com"})
	st := model.Station{ID: 1, Name: "Demo Radio", ShortName: "demo", EnablePublicPage: true}
	fresh := func() *Placard {
		return &Placard{Key: "show-3", Kind: "show", Usual: PosterSays{Title: "Late Shift", Line: "Anna", When: "Today, 9:00 PM"}}
	}
	p := a.finish(fresh(), &st, nil, "en")
	if p.PosterSays != p.Usual || p.Style != "split" || p.Logo || p.Own != nil || p.Photo {
		t.Errorf("without corrections: %+v", p)
	}
	if want := "Late Shift\nToday, 9:00 PM\nAnna\nhttps://radio.example.com/demo"; p.Caption != want {
		t.Errorf("caption: %q", p.Caption)
	}
	st.Branding.Logo = "x"
	rows := map[string]*model.Poster{"usual-0": {Style: "full", Logo: new(true)}, "show-3": {ID: 9, Title: "Late Shift, live", ArtAt: 5}}
	q := a.finish(fresh(), &st, rows, "en")
	if q.Title != "Late Shift, live" || q.Line != "Anna" || q.Style != "full" || !q.Logo || !q.Photo || q.picture != a.PosterArt(9) || q.Version == p.Version {
		t.Errorf("with corrections: %+v", q)
	}
	rows["show-3"].Logo = new(false)
	if r := a.finish(fresh(), &st, rows, "en"); r.Logo {
		t.Error("the logo was taken away from this one")
	}
	was := q.Version
	if q.Try(PosterSays{Title: "Another\nname", Style: "words", Logo: true}); q.Title != "Another name" || q.Version == was {
		t.Errorf("tried: %+v", q)
	}
}
