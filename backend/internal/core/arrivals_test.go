package core

import (
	"fmt"
	"path"
	"strings"
	"testing"

	"openregia/internal/elsewhere"
	"openregia/internal/model"
)

// A track is found by its folders, then by its song, and told from its twins by how long it is. When nothing tells, it is not guessed.
func TestShelf(t *testing.T) {
	f := &shelf{map[string][]*model.Media{}, map[string]*model.Media{SongID("Dee", "Love"): {ID: 9}}}
	for i, m := range []model.Media{{Path: "Rock/Ann/01.mp3", Length: 200}, {Path: "Jazz/Bob/01.mp3", Length: 180}, {Path: "Jazz/Cid/01.mp3", Length: 240}, {Path: "a/same.mp3", Length: 100}, {Path: "b/same.mp3", Length: 100.5}, {Path: "100% love.mp3"}} {
		m.ID = uint(i + 1)
		k := strings.ToLower(path.Base(m.Path))
		f.byName[k] = append(f.byName[k], &m)
	}
	for _, x := range []struct {
		raw, artist, title string
		length             float64
		want               uint
	}{
		{"d:/music/jazz/bob/01.mp3", "", "", 0, 2}, {"d:/music/other/01.mp3", "", "", 239, 3}, {"d:/music/other/01.mp3", "", "", 0, 0}, {"x/same.mp3", "", "", 100, 0}, {"D:/B/Same.mp3", "", "", 0, 5},
		{"file/100%25%20love.mp3", "", "", 0, 6}, {"D:/100% love.mp3", "", "", 0, 6}, {"c:/renamed.mp3", "Dee", "Love", 0, 9}, {"c:/renamed.mp3", "", "", 90, 0},
	} {
		got := uint(0)
		if m := f.find(x.raw, x.artist, x.title, x.length); m != nil {
			got = m.ID
		}
		if got != x.want {
			t.Errorf("%s %s: %d, want %d", x.raw, x.title, got, x.want)
		}
	}
}

func TestPointsFromElsewhere(t *testing.T) {
	p := func(v float64) *float64 { return &v }
	for _, x := range []struct {
		t    elsewhere.Track
		want string
	}{
		{elsewhere.Track{CueIn: p(1.5), CueOut: p(198), StartNext: p(190), Vocals: p(12)}, "map[cue_in:1.5 cue_out:198 start_next:190 vocals:12]"},
		{elsewhere.Track{CueIn: p(0), CueOut: p(260), StartNext: p(250)}, "map[]"},     // past the end
		{elsewhere.Track{CueIn: p(20), CueOut: p(10), Vocals: p(5)}, "map[cue_in:20]"}, // the end before the beginning
		{elsewhere.Track{CueOut: p(100), StartNext: p(150)}, "map[cue_out:100]"},       // the next one after this is over
	} {
		if got := fmt.Sprint(points(&x.t, 200)); got != x.want {
			t.Errorf("%s, want %s", got, x.want)
		}
	}
}
