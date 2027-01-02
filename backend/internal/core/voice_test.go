package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

func TestWordsSaid(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "it.json"), []byte(`{"texts":{"it_is_hour_minute":"Sono le {hour} e {minute}."}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	i18n.Load(dir)
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	old := weatherAddress
	weatherAddress = srv.URL
	defer func() { weatherAddress = old }()
	a := &App{appState: &appState{}}
	a.weathers.seen = map[string]weather{"?lat=41.10&lon=16.90": {Degrees: 14, Sky: skyID("clearsky_day"), at: time.Now()}, "?lat=59.90&lon=10.70": {Degrees: -3, Sky: skyID("clearsky_day"), at: time.Now()}}
	e := &Engine{app: a}
	e.st.Store(&model.Station{Name: "Radio Lina", Timezone: "UTC"})
	bari, oslo, lost := model.Place{Name: "Bari", Lat: 41.1, Lon: 16.9}, model.Place{Name: "Oslo", Lat: 59.9, Lon: 10.7}, model.Place{Name: "Atlantis"}
	at := time.Date(2026, 12, 30, 15, 5, 0, 0, time.UTC)
	for _, x := range []struct {
		text   string
		cities []model.Place
		want   string
	}{
		{"{station}. {time} A {city} ci sono {degrees} gradi. Buon ascolto!", []model.Place{bari}, "Radio Lina. Sono le 15 e 5. A Bari ci sono 14 gradi. Buon ascolto!"},
		{"{station}. {time} A {city} ci sono {degrees} gradi. Buon ascolto!", []model.Place{bari, lost, oslo}, "Radio Lina. Sono le 15 e 5. A Bari ci sono 14 gradi. A Oslo ci sono -3 gradi. Buon ascolto!"},
		{"{time} A {city} {degrees} gradi", []model.Place{bari, oslo}, "Sono le 15 e 5. A Bari 14 gradi A Oslo -3 gradi"},
		{"{time} Siamo a {city}. Fuori {degrees} gradi.", []model.Place{lost}, "Sono le 15 e 5."},
		{"Un saluto a {city}!", []model.Place{lost}, "Un saluto a Atlantis!"},
		{"{degrees} gradi.", nil, ""},
	} {
		if got := e.Words(context.Background(), &model.Announcement{Voice: "it_IT-paola-medium", Text: x.text, Cities: x.cities}, at); got != x.want {
			t.Errorf("%q instead of %q", got, x.want)
		}
	}
	if got := e.Words(context.Background(), &model.Announcement{Voice: "it_IT-paola-medium", Text: "A {city} {degrees}.", City: "Bari", Lat: 41.1, Lon: 16.9}, at); got != "A Bari 14." {
		t.Error("the only city of an older version:", got)
	}
}

// A weather service that does not answer takes away the weather, not the whole announcement: the queue waits for a voice for
// speakIn at most, and it has to be made too.
func TestWeatherThatHangs(t *testing.T) {
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-stop }))
	defer srv.Close()
	defer close(stop)
	old := weatherAddress
	weatherAddress = srv.URL
	defer func() { weatherAddress = old }()
	e := &Engine{app: Bare(Config{})}
	e.st.Store(&model.Station{Name: "Radio Lina", Timezone: "UTC"})
	var cities []model.Place
	for i := range 5 {
		cities = append(cities, model.Place{Name: "City", Lat: float64(40 + i), Lon: 10})
	}
	start := time.Now()
	got := e.Words(context.Background(), &model.Announcement{Voice: "it_IT-paola-medium", Text: "{station}. A {city} ci sono {degrees} gradi.", Cities: cities}, start)
	if took := time.Since(start); got != "Radio Lina." || took > speakIn/2 {
		t.Errorf("%q after %v", got, took.Round(time.Second))
	}
}
