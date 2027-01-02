package core

import (
	"slices"
	"testing"

	"openregia/internal/model"
)

func TestSongOf(t *testing.T) {
	for in, want := range map[string]string{
		"Blue (Live at the Square)": "Blue", "Blue [Remastered 2011]": "Blue", "Blue - Radio Edit": "Blue", "Blue feat. Somebody": "Blue", "Blue - 2009 Remaster": "Blue", "Blue (feat. Anna) [Remix]": "Blue",
		"(I want it) Blue": "(I want it) Blue", "Blue - Green": "Blue - Green", "Live": "Live", "(Live)": "(Live)", "Delivery": "Delivery", "Blue (Parte 2)": "Blue (Parte 2)", "": "",
	} {
		if s := songOf(in); s != want {
			t.Errorf("%q: %q, not %q", in, s, want)
		}
	}
}

func TestStaying(t *testing.T) {
	if s := staying(10, []int{2, 0, 3}); !slices.Equal(s, []float64{1, 0.8, 0.8, 0.5}) {
		t.Error(s)
	}
	if s := staying(0, []int{0}); !slices.Equal(s, []float64{1, 0}) {
		t.Error(s)
	}
}

func TestSameHands(t *testing.T) {
	m := func(artist string, l ...string) *model.Media { return &model.Media{Artist: artist, Artists: l} }
	if !sameHands(m("Anna & Marco", "Anna", "Marco"), m("ANNA")) || sameHands(m("Anna"), m("Marco")) || sameHands(m(""), m("")) {
		t.Error("wrong hands")
	}
}

func TestLRCMark(t *testing.T) {
	if s := lrcMark.ReplaceAllString("[Chorus]\nOne [twice]\n<00:01.50>two", ""); s != "\nOne [twice]\ntwo" {
		t.Errorf("%q", s)
	}
}
