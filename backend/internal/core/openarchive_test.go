package core

import (
	"fmt"
	"testing"

	"openregia/internal/model"
)

func TestMusicIn(t *testing.T) {
	said := func(l []model.Stretch) (out string) {
		for _, s := range l {
			out += fmt.Sprintf("%s %g-%g %s;", s.Kind, s.From, s.To, s.Name)
		}
		return out
	}
	parts := []audioBit{{From: 0, To: 2, Kind: "quiet"}, {From: 2, To: 30, Kind: "music"}, {From: 30, To: 38, Kind: "both"}, {From: 38, To: 200, Kind: "talk"}, {From: 200, To: 380, Kind: "music"}, {From: 380, To: 383, Kind: "talk"}, {From: 383, To: 500, Kind: "music"}, {From: 500, To: 900, Kind: "talk"}}
	for _, x := range []struct {
		songs []model.Stretch
		want  string
	}{
		{nil, "music 0-38 ;music 200-500 ;"}, // three seconds between two songs say nothing
		{[]model.Stretch{{From: 198, To: 384, Kind: "song", Name: "A - B"}, {From: 700, To: 897, Kind: "song", Name: "C - D"}}, "music 0-38 ;song 198-500 A - B;song 700-900 C - D;"},
	} {
		if s := said(musicIn(parts, x.songs, 900)); s != x.want {
			t.Errorf("%q, want %q", s, x.want)
		}
	}
	l := musicIn(parts, nil, 900)
	l[1].Keep = true
	l = append(l, model.Stretch{From: 850, To: 2000, Kind: "hand"})
	if cuts, n := leftOut(l, 900); len(cuts) != 2 || n != 88 {
		t.Error(cuts, n)
	}
	x := model.ArchiveItem{Public: true, State: "ready", Path: "x", Of: "t1", Stretches: l}
	x.Made = madeOf(&x)
	if !Showing(&x) {
		t.Error("it is not shown")
	}
	if x.Stretches[1].Keep = false; Showing(&x) {
		t.Error("the music was taken out of the page, not of the sound")
	}
}
