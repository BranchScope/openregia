package core

import (
	"math"
	"slices"
	"testing"

	"openregia/internal/audio"
	"openregia/internal/model"
)

// levels makes what audio.Loud would give: each piece is seconds and dBFS.
func levels(pieces ...[2]float64) (out []float32) {
	for _, p := range pieces {
		for range int(p[0] * audio.Loudness) {
			out = append(out, float32(math.Pow(10, p[1]/20)*32768))
		}
	}
	return
}

func overVoice(a, b []float32) []float32 {
	out := slices.Clone(a)
	for i := range out {
		out[i] = float32(math.Hypot(float64(a[i]), float64(b[i])))
	}
	return out
}

func TestStudyPractice(t *testing.T) {
	const quiet = -120
	sings := func(v float64) *float64 { return &v }
	song := func(from, to, at, length float64, sing *float64) sungTrack {
		return sungTrack{model.PracticeTrack{MediaID: 1, Title: "Song", From: from, To: to, At: at}, length, sing}
	}
	for name, x := range map[string]struct {
		music, voice []float32
		tracks       []sungTrack
		want         []model.PracticePoint
		unknown      int
	}{
		"a good break": {levels([2]float64{60, -28}), levels([2]float64{10, quiet}, [2]float64{8, -19}, [2]float64{42, quiet}), nil, nil, 0},
		"low":          {levels([2]float64{60, -45}), levels([2]float64{10, quiet}, [2]float64{8, -33}, [2]float64{42, quiet}), nil, []model.PracticePoint{{Kind: "low", At: 10, For: 8, DB: 14}}, 0},
		"too loud":     {levels([2]float64{60, -28}), levels([2]float64{10, quiet}, [2]float64{8, -8}, [2]float64{42, quiet}), nil, []model.PracticePoint{{Kind: "loud", At: 10, For: 8, DB: 11}}, 0},
		"covered":      {levels([2]float64{60, -18}), levels([2]float64{10, quiet}, [2]float64{8, -19}, [2]float64{42, quiet}), nil, []model.PracticePoint{{Kind: "covered", At: 10, For: 8, DB: -1}}, 0},
		"over the singing": {levels([2]float64{60, -28}), levels([2]float64{10, quiet}, [2]float64{8, -19}, [2]float64{42, quiet}),
			[]sungTrack{song(5, 60, 0, 200, sings(9))}, []model.PracticePoint{{Kind: "sung", At: 14.2, For: 3.8, Title: "Song"}}, 0},
		"right before it": {levels([2]float64{60, -28}), levels([2]float64{10, quiet}, [2]float64{8, -19}, [2]float64{42, quiet}),
			[]sungTrack{song(5, 60, 2, 200, sings(16))}, []model.PracticePoint{{Kind: "just", At: 10, For: 1, Title: "Song"}}, 0},
		"the end is there to be talked over": {levels([2]float64{60, -28}), levels([2]float64{40, quiet}, [2]float64{8, -19}, [2]float64{12, quiet}),
			[]sungTrack{song(0, 60, 140, 200, sings(9))}, nil, 0},
		"nobody knows where it starts": {levels([2]float64{60, -28}), levels([2]float64{60, quiet}), []sungTrack{song(0, 60, 0, 0, nil)}, nil, 1},
		"nobody sings":                 {levels([2]float64{60, -28}), levels([2]float64{60, -19}), []sungTrack{song(0, 60, 0, 200, nil)}, nil, 0},
		"a hole":                       {levels([2]float64{5, quiet}, [2]float64{20, -20}, [2]float64{6, quiet}, [2]float64{20, -20}, [2]float64{9, quiet}), levels([2]float64{60, quiet}), nil, []model.PracticePoint{{Kind: "silence", At: 25, For: 6}}, 0},
		"a whisper after a shout":      {levels([2]float64{60, -50}), levels([2]float64{5, -8}, [2]float64{10, -60}, [2]float64{5, -36}, [2]float64{40, -60}), nil, []model.PracticePoint{{Kind: "loud", At: 0, For: 5, DB: 11}, {Kind: "low", At: 15, For: 5, DB: 17}}, 0},
		"an open microphone":           {levels([2]float64{60, -28}), levels([2]float64{60, -58}), nil, nil, 0},
	} {
		r := StudyPractice(overVoice(x.music, x.voice), x.voice, x.tracks)
		ok := len(r.Points) == len(x.want) && r.Unknown == x.unknown
		for i := range r.Points {
			if !ok {
				break
			}
			g, w := r.Points[i], x.want[i]
			ok = g.Kind == w.Kind && g.Title == w.Title && math.Abs(g.At-w.At) < 0.2 && math.Abs(g.For-w.For) < 0.35 && math.Abs(g.DB-w.DB) < 0.5
		}
		if !ok {
			t.Errorf("%s: %+v (unknown %d), want %+v (%d)", name, r.Points, r.Unknown, x.want, x.unknown)
		}
	}
	r := StudyPractice(levels([2]float64{3600, -20}), levels([2]float64{3600, quiet}), nil)
	if len(r.Voices) != 600 || len(r.Music) != 600 || r.Voices[0] != 0 || r.Music[0] != 67 || r.Talk != 0 || r.Voice != 0 {
		t.Errorf("an hour of music: %d %d %v %v", len(r.Voices), len(r.Music), r.Talk, r.Voice)
	}
	if r := StudyPractice(nil, nil, nil); len(r.Points) != 0 {
		t.Error("nothing at all", r)
	}
}
