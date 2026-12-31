package core

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
	"time"
)

// pretendRadio makes weeks of tracks, with people who go away by chance: 2 in 100 every minute, unless slope says otherwise.
func pretendRadio(r *rand.Rand, weeks int, heads float64, slope func(x *aired) float64) []aired {
	var out []aired
	at := time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)
	list := uint(1)
	for i := 0; at.Before(time.Date(2026, 10, 5+7*weeks, 0, 0, 0, 0, time.UTC)); i++ {
		n := uint(r.IntN(300) + 1)
		x := aired{SongID: fmt.Sprint("s", n), MediaID: &n, PlaylistID: &list, Playlist: "All", Title: fmt.Sprint("Song ", n), Artist: "X", Visible: true, StartedAt: at, Minutes: 3 + r.Float64()*2,
			Genre: []string{"Rock; Hard rock", "Jazz", "Pop"}[n%3]}
		x.Heads = heads * (1 + math.Sin(float64(at.Hour())/24*2*math.Pi)/2)
		mean := x.Heads * x.Minutes * 0.02 * slope(&x)
		if mean > 30 { // a Poisson count
			x.Left = int(max(0, mean+math.Sqrt(mean)*r.NormFloat64()))
		} else {
			for q := r.Float64(); q > math.Exp(-mean); q *= r.Float64() {
				x.Left++
			}
		}
		out = append(out, x)
		at = at.Add(time.Duration(x.Minutes * float64(time.Minute)))
	}
	return out
}

func TestAdvice(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	flat := func(*aired) float64 { return 1 }
	wrong := 0
	for range 20 { // nothing to say: chance alone must almost never get anything blamed
		_, tips := advise(pretendRadio(r, 8, 20, flat), time.UTC)
		wrong += len(tips)
		for _, x := range tips {
			t.Log(x.Kind, x.Name, x.Day, x.Hour, x.Left, x.Expected, x.sure)
		}
	}
	if wrong > 3 {
		t.Error("advice about nothing, over 20 stations:", wrong)
	}
	if n, tips := advise(pretendRadio(r, 1, 0.3, flat), time.UTC); n >= adviceLeast || len(tips) > 0 {
		t.Error("too little to tell", n, tips)
	}

	has := func(tips []Tip, kind, name string, day, hour int) *Tip {
		for i := range tips {
			if x := &tips[i]; x.Kind == kind && x.Name == name && x.Day == day && x.Hour == hour {
				return x
			}
		}
		return nil
	}
	rows := pretendRadio(r, 8, 20, func(x *aired) float64 {
		switch {
		case *x.MediaID == 7:
			return 3
		case *x.MediaID == 8:
			return 0.1
		case x.StartedAt.Hour() == 9 && x.Genre[0] == 'R':
			return 0.3
		}
		return 1
	})
	_, tips := advise(rows, time.UTC)
	if x := has(tips, "song_loses", "Song 7", -1, -1); x == nil || x.Plays < 20 || float64(x.Left) < 2*x.Expected {
		t.Error("the track that makes people leave", x, tips)
	}
	if x := has(tips, "song_keeps", "Song 8", -1, -1); x == nil {
		t.Error("the track that keeps them", tips)
	}
	if x := has(tips, "genre_more", "Rock", -1, 9); x == nil || x.Share < 0.2 || x.Share > 0.45 {
		t.Error("the music for nine o'clock", x, tips)
	}
	if len(tips) > 8 {
		t.Error("too much", tips)
	}

	rows = pretendRadio(r, 8, 20, flat) // the server is restarted: everybody leaves during the same track
	for i := range rows {
		if *rows[i].MediaID == 9 {
			rows[i].Left, rows[i].Burst = 20, 19
		}
	}
	if _, tips := advise(rows, time.UTC); has(tips, "song_loses", "Song 9", -1, -1) != nil {
		t.Error("blamed for a restart", tips)
	}
}
