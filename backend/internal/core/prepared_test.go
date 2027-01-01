package core

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"math"
	"testing"

	"openregia/internal/model"
)

func track(s float64) model.ShowPiece { return model.ShowPiece{MediaID: 1, Length: s} }
func said(s, over, under float64) model.ShowPiece {
	return model.ShowPiece{Key: "k", Length: s, Over: over, Under: under}
}

func TestLayOut(t *testing.T) {
	l := []model.ShowPiece{said(10, 0, 4), track(200), track(100), said(20, 5, 3), track(60), said(3, 9, 9), track(50)}
	long := LayOut(l, 4)
	for i, want := range []float64{0, 6, 202, 297, 314, 365, 371} {
		if math.Abs(l[i].At-want) > 1e-9 {
			t.Errorf("piece %d begins at %.2f, not at %.0f", i, l[i].At, want)
		}
	}
	if long != 421 {
		t.Errorf("it lasts %.2f s", long)
	}
	if n := LayOut(nil, 4); n != 0 {
		t.Errorf("nothing lasts %.2f s", n)
	}
}

// Two tracks with a voice over the end of one and the beginning of the other: each sound is a number, so what comes out tells how loud each one is.
func TestMixPieces(t *testing.T) {
	l := []model.ShowPiece{track(20), said(10, 4, 3), track(20)}
	long := LayOut(l, 0)
	c := arrange(l, 44100)
	for i, v := range []float32{1, 0, 1} {
		raw := make([]byte, 8)
		binary.LittleEndian.PutUint32(raw, math.Float32bits(v))
		c[i].open = func(context.Context) (io.Reader, func(), error) {
			return bytes.NewReader(bytes.Repeat(raw, int(l[i].Length*44100))), func() {}, nil
		}
	}
	var b bytes.Buffer
	if err := mixPieces(t.Context(), &b, c, 44100, nil); err != nil {
		t.Fatal(err)
	}
	if got := float64(b.Len()) / 8 / 44100; math.Abs(got-long) > .001 || long != 43 {
		t.Fatalf("%.3f s instead of %.3f", got, long)
	}
	at := func(s float64) float64 {
		return float64(math.Float32frombits(binary.LittleEndian.Uint32(b.Bytes()[8*int(s*44100):])))
	}
	for s, want := range map[float64]float64{5: 1, 15.5: 1, 16.5: underVoice, 19.5: underVoice, 21: 0, 24.5: underVoice, 27: 1, 40: 1} {
		if math.Abs(at(s)-want) > .02 {
			t.Errorf("at %.1f s the tracks are at %.2f, not at %.2f", s, at(s), want)
		}
	}
	for s := 0.1; s < long-.1; s += .001 { // nothing jumps
		if math.Abs(at(s)-at(s-.001)) > .2 {
			t.Errorf("it jumps at %.3f s", s)
		}
	}
}
