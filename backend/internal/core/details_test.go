package core

import (
	"encoding/json"
	"slices"
	"testing"

	"openregia/internal/model"
)

// A search for a name gives concerts, collections and other songs along with the recording one is after.
func TestChoose(t *testing.T) {
	var list []mbCandidate
	const found = `[
		{"id":"concert","score":100,"title":"Blue Window","length":214000,"first-release-date":"1990-05-01","disambiguation":"live, 1990-05-01: Somewhere","artist-credit":[{"name":"The Made Up"}],"releases":[{"id":"1","title":"Somewhere","status":"Official","release-group":{"primary-type":"Album","secondary-types":["Live"]}}]},
		{"id":"long","score":100,"title":"Blue Window","length":402000,"first-release-date":"1989","artist-credit":[{"name":"The Made Up"}],"releases":[{"id":"2","title":"Blue Window","status":"Official","release-group":{"primary-type":"Single"}}]},
		{"id":"best of","score":100,"title":"Blue Window","length":213000,"first-release-date":"1999-11","artist-credit":[{"name":"The Made Up"}],"releases":[{"id":"3","title":"Best of","status":"Official","release-group":{"primary-type":"Album","secondary-types":["Compilation"]}}]},
		{"id":"album","score":98,"title":"Blue Window","length":212000,"first-release-date":"1994-03-02","artist-credit":[{"name":"The Made Up"}],"releases":[{"id":"4","title":"Houses","status":"Official","date":"1994-03-02","release-group":{"primary-type":"Album"}}]},
		{"id":"someone","score":95,"title":"Blue Window","length":212000,"first-release-date":"1971","artist-credit":[{"name":"Another One"}],"releases":[{"id":"5","title":"Another","status":"Official","release-group":{"primary-type":"Album"}}]},
		{"id":"guests","score":90,"title":"Blue Window (remix)","length":212000,"first-release-date":"1993","artist-credit":[{"name":"The Made Up","joinphrase":" feat. "},{"name":"A Guest"}],"releases":[{"id":"6","title":"Blue Window","status":"Official","release-group":{"primary-type":"Single"}}]},
		{"id":"essentials","score":100,"title":"Lucky Day","length":369000,"first-release-date":"2018","artist-credit":[{"name":"The Made Up"}],"releases":[{"id":"8","title":"Essentials","status":"Official","release-group":{"primary-type":"Album","secondary-types":["Compilation"]}}]},
		{"id":"with a guest","score":57,"title":"Lucky Day","length":369000,"first-release-date":"2013-05-17","artist-credit":[{"name":"The Made Up","joinphrase":" feat. "},{"name":"A Singer","joinphrase":" & "},{"name":"A Guest"}],"releases":[{"id":"9","title":"Memories","status":"Official","release-group":{"primary-type":"Album"}}]},
		{"id":"old","score":100,"title":"Old Hit","length":200000,"first-release-date":"2010","artist-credit":[{"name":"The Made Up"}],"releases":[{"id":"7","title":"Top 1000","status":"Official","release-group":{"primary-type":"Other","secondary-types":["Compilation"]}}]}
	]`
	if err := json.Unmarshal([]byte(found), &list); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		m        model.Media
		id, year string
		sure     bool
	}{
		{model.Media{Title: "Blue Window", Artist: "The Made Up", Length: 211}, "album", "1994-03-02", true},
		{model.Media{Title: "Blue Window", Artist: "The Made Up", Length: 221}, "album", "1994-03-02", false},
		{model.Media{Title: "Blue Window", Artist: "The Made Up", Album: "Best of", Length: 213}, "best of", "1994-03-02", true},
		{model.Media{Title: "Blue Window (Live)", Artist: "The Made Up", Length: 214}, "concert", "1990-05-01", true},
		{model.Media{Title: "Blue Window (dal vivo)", Artist: "The Made Up", Length: 214}, "concert", "1990-05-01", true},
		{model.Media{Title: "Blue Window - Remastered 2009", Artist: "The Made Up", Length: 212}, "album", "1994-03-02", true},
		{model.Media{Title: "Lucky Day (feat. A Singer)", Artist: "The Made Up", Length: 369}, "with a guest", "2013-05-17", true},
		{model.Media{Title: "Blue Window (Remix)", Artist: "The Made Up feat. A Guest", Artists: []string{"The Made Up", "A Guest"}, Length: 212}, "guests", "1993", true},
		{model.Media{Title: "Blue Window", Artist: "The Made Up", Length: 300}, "", "", false},
		{model.Media{Title: "Old Hit", Artist: "The Made Up", Length: 200}, "old", "2010", false}, // only in a collection: who knows when it came out
		{model.Media{Title: "Blue Window", Artist: "Nobody", Length: 212}, "", "", false},
		{model.Media{Title: "Red Door", Artist: "The Made Up", Length: 212}, "", "", false},
	} {
		c, year, sure := choose(&x.m, list, nil)
		id := ""
		if c != nil {
			id = c.ID
		}
		if id != x.id || year != x.year || sure != x.sure {
			t.Errorf("%s, %s, %g s: got %q %q %v, want %q %q %v", x.m.Title, x.m.Artist, x.m.Length, id, year, sure, x.id, x.year, x.sure)
		}
	}
}

func TestGenreOf(t *testing.T) {
	g := func(l ...any) (out []mbGenre) {
		for i := 0; i < len(l); i += 2 {
			out = append(out, mbGenre{l[i].(string), l[i+1].(int)})
		}
		return
	}
	used := map[string]string{"pop": "POP", "rock": "Rock"}
	for _, x := range []struct {
		lists [][]mbGenre
		want  string
	}{
		{[][]mbGenre{g("art rock", 9, "rock", 5, "pop", 1)}, "Rock"},
		{[][]mbGenre{g("art rock", 9, "pop", 1)}, "Art Rock"},
		{[][]mbGenre{g("trip hop", 0), g("contemporary r&b", 3)}, "Contemporary R&B"},
		{[][]mbGenre{nil, g("drum and bass", 2)}, "Drum and Bass"},
		{nil, ""},
	} {
		if got := genreOf(used, x.lists...); got != x.want {
			t.Errorf("%v: %q, want %q", x.lists, got, x.want)
		}
	}
}

func TestFill(t *testing.T) {
	d := model.MediaDetail{Fields: map[string]string{"year": "1994", "genre": "Rock", "isrc": "XX", "artist": "Somebody", "title": "A song"}}
	m := model.Media{Title: "Track 01", Genre: "Mine"}
	(&App{}).fill(&m, &d, []string{"year", "artist", "title", "genre"})
	if m.Year != "1994" || m.Genre != "Mine" || m.ISRC != "" || m.Title != "A song" || m.Artist != "Somebody" || !slices.Equal(m.Artists, []string{"Somebody"}) || m.SongID != SongID("Somebody", "A song") {
		t.Errorf("%+v", m)
	}
	m = model.Media{Title: "Mine", Artist: "Me"}
	(&App{}).fill(&m, &d, nil)
	if m.Title != "Mine" || m.Artist != "Me" || m.ISRC != "XX" {
		t.Errorf("%+v", m)
	}
}

func TestBestRelease(t *testing.T) {
	r := func(title, kind, date, who string, others ...string) (x mbRelease) {
		x.Title, x.Status, x.Date, x.Artists = title, "Official", date, []mbCredit{{Name: who}}
		x.Group.Type, x.Group.Others = kind, others
		return
	}
	for _, x := range []struct {
		want   string
		proper bool
		l      []mbRelease
	}{
		{"The album", true, []mbRelease{r("The song", "Single", "1976-12", "Eagles"), r("The album", "Album", "1976-12-08", "Eagles"), r("All of them", "Album", "1982", "Eagles", "Compilation")}},
		{"The song", true, []mbRelease{r("35 early songs", "Album", "2011", "Modugno"), r("The song", "Single", "1958", "Modugno")}}, // a collection that nobody called so
		{"The party", false, []mbRelease{r("The party", "Album", "2017", "Various Artists")}},
		{"The song", true, []mbRelease{r("The party", "Album", "2017", "Various Artists"), r("The song", "Single", "2017", "Fonsi")}},
	} {
		if got := bestRelease(x.l, ""); got.Title != x.want || got.proper(&model.Media{}) != x.proper {
			t.Errorf("%s: %s %v", x.want, got.Title, got.proper(&model.Media{}))
		}
	}
}
