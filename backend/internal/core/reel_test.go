package core

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"testing"

	"openregia/internal/model"
)

func ones(n int) io.Reader {
	b := make([]byte, n*8)
	for i := 0; i < len(b); i += 4 {
		binary.LittleEndian.PutUint32(b[i:], math.Float32bits(1))
	}
	return bytes.NewReader(b)
}

// heardAs is how loud a sound that is always 1 comes out, moment by moment.
func heardAs(t *testing.T, s *reelShape) []float64 {
	t.Helper()
	b, err := io.ReadAll(&loudAs{hz: 44100, r: ones(int(math.Round(s.c.Length * 44100))), s: s})
	if err != nil {
		t.Fatal(err)
	}
	out := make([]float64, len(b)/8)
	for i := range out {
		out[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(b[i*8:])))
	}
	return out
}

func TestReelShape(t *testing.T) {
	c := model.ReelClip{Key: "a", At: 10, From: 3, Length: 8, Level: -6, In: 2, Out: 1, Line: []model.ReelPoint{{T: 6, V: 1}, {T: 7, V: 0.5}}}
	tr := model.ReelTrack{Kind: "music", Under: true, Clips: []model.ReelClip{c}}
	x := heardAs(t, shapeOf(&tr, &tr.Clips[0], [][2]float64{{14.4, 16.3}}, 0))
	g := math.Pow(10, -6.0/20)
	for _, k := range []struct{ at, want float64 }{{0, 0}, {1, g * math.Sin(math.Pi/4)}, {2.5, g}, {3.5, g * 0.75}, {4.1, g * 0.5}, {5.2, g * 0.5 * underVoice}, {6.9, g * 0.5}, {7.5, g * 0.5 * math.Sin(math.Pi/4)}, {7.9999, 0}} {
		if v := x[int(k.at*44100)]; math.Abs(v-k.want) > 0.004 {
			t.Errorf("at %v s: %.4f instead of %.4f", k.at, v, k.want)
		}
	}
	for i := 1; i < len(x); i++ {
		if math.Abs(x[i]-x[i-1]) > 0.01 {
			t.Fatalf("a step at %d: %v, %v", i, x[i-1], x[i])
		}
	}
}

// A clip cut in two sounds as it did before, and a real cut does not click.
func TestReelCut(t *testing.T) {
	tr := model.ReelTrack{Kind: "voice", Clips: []model.ReelClip{{Key: "a", MediaID: 1, At: 1, From: 5, Length: 2.345}, {Key: "b", MediaID: 1, At: 3.345, From: 7.345, Length: 1}, {Key: "c", MediaID: 1, At: 4.345, From: 20, Length: 1}}}
	a, b, c := heardAs(t, shapeOf(&tr, &tr.Clips[0], nil, 0)), heardAs(t, shapeOf(&tr, &tr.Clips[1], nil, 0)), heardAs(t, shapeOf(&tr, &tr.Clips[2], nil, 0))
	if a[0] > 0.01 || a[len(a)-1] != 1 || b[0] != 1 || b[len(b)-1] > 0.01 || c[0] > 0.01 {
		t.Errorf("edges: %v %v, %v %v, %v", a[0], a[len(a)-1], b[0], b[len(b)-1], c[0])
	}
}

func TestReelTalks(t *testing.T) {
	r := &model.Reel{Tracks: []model.ReelTrack{{Kind: "voice", Clips: []model.ReelClip{{At: 20, Length: 5}, {At: 2, Length: 3}, {At: 6, Length: 1}}}, {Kind: "voice", Mute: true, Clips: []model.ReelClip{{At: 50, Length: 5}}}, {Kind: "music", Clips: []model.ReelClip{{At: 0, Length: 100}}}}}
	if l := reelTalks(r); len(l) != 2 || l[0] != [2]float64{2, 7} || l[1] != [2]float64{20, 25} {
		t.Error(l)
	}
	if n := ReelLength(r); n != 100 {
		t.Error(n)
	}
	if checkReel(r) != nil || checkReel(&model.Reel{}) == nil {
		t.Error("the check")
	}
	for range reelAtOnce {
		r.Tracks[2].Clips = append(r.Tracks[2].Clips, model.ReelClip{At: 5, Length: 1})
	}
	if checkReel(r) == nil {
		t.Error("too many together")
	}
}
