package core

import (
	"slices"
	"testing"

	"openregia/internal/model"
)

func TestJudge(t *testing.T) {
	c := func(id uint, codec string, kbps int, top, lacks float64) Copy {
		return Copy{Media: model.Media{ID: id, Title: "x"}, Codec: codec, Kbps: kbps, Channels: 2, Rate: 44100, Bits: 16, Lossless: codec == "flac", Top: top, Lacks: lacks}
	}
	for _, x := range []struct {
		name string
		l    []Copy
		want []uint
	}{
		{"without loss first", []Copy{c(1, "mp3", 320, 20.5, 0), c(2, "flac", 900, 22, 0), c(3, "mp3", 128, 17, 0)}, []uint{2, 1, 3}},
		{"made from a worse one", []Copy{c(1, "flac", 900, 17, 0), c(2, "mp3", 320, 17, 0), c(3, "mp3", 192, 19.1, 0)}, []uint{3, 1, 2}},
		{"an old recording has no high notes anywhere", []Copy{c(1, "mp3", 192, 12, 0), c(2, "flac", 600, 12, 0)}, []uint{2, 1}},
		{"the whole song comes before the sound", []Copy{c(1, "flac", 900, 22, 6), c(2, "mp3", 192, 19, 0)}, []uint{2, 1}},
		{"an encoder that does more with less", []Copy{c(1, "mp3", 128, 17, 0), c(2, "opus", 96, 17.5, 0)}, []uint{2, 1}},
	} {
		judge(x.l)
		var got []uint
		for _, v := range x.l {
			got = append(got, v.ID)
		}
		if !slices.Equal(got, x.want) {
			t.Errorf("%s: %v", x.name, got)
		}
	}
	l := []Copy{c(1, "flac", 900, 17, 0), c(2, "mp3", 192, 19.1, 0)}
	l[0].Artist = "y"
	if judge(l); l[0].Names != 1 || l[1].Names != 1 || l[1].Was != 128 || l[0].Was != 0 {
		t.Errorf("names and origin: %+v", l)
	}
}

func TestConnected(t *testing.T) {
	p := func(a, b uint) model.MediaPair { return model.MediaPair{AID: a, BID: b} }
	if got := connected([]model.MediaPair{p(1, 2), p(5, 6), p(2, 3)}, nil); len(got) != 2 || !slices.Equal(got[0], []uint{1, 2, 3}) || !slices.Equal(got[1], []uint{5, 6}) {
		t.Errorf("%v", got)
	}
	// 1 and 3 were set apart: 2 is like both, and goes with the first.
	if got := connected([]model.MediaPair{p(1, 2), p(2, 3)}, []model.MediaPair{p(1, 3)}); len(got) != 1 || !slices.Equal(got[0], []uint{1, 2}) {
		t.Errorf("%v", got)
	}
}

func TestWordsOf(t *testing.T) {
	for name, want := range map[string][]string{"Song (Live)": {"live"}, "Alive": nil, "Song - Radio Edit": {"edit"}, "Canzone (dal vivo)": {"dal vivo"}, "Delivery": nil} {
		if got := wordsOf(&model.Media{Title: name, Path: "a/01_x.mp3"}); !slices.Equal(got, want) {
			t.Errorf("%s: %v", name, got)
		}
	}
	if got := wordsOf(&model.Media{Title: "Song", Path: "a/song_live-2.mp3"}); !slices.Equal(got, []string{"live"}) {
		t.Errorf("in the name of the file: %v", got)
	}
}
