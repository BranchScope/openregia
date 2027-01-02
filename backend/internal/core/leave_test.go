package core

import (
	"context"
	"encoding/binary"
	"math"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"openregia/internal/audio"
	"openregia/internal/model"
	"openregia/internal/stream"
)

// On a server with one processor the time to prepare an update is over before the automatic quality has its turn: who listens there has
// the pieces of the next minutes all the same.
func TestAutomaticQualityWhenTheTimeIsOver(t *testing.T) {
	for _, x := range []string{"ffmpeg", audio.AAC} {
		if _, err := exec.LookPath(x); err != nil {
			t.Skip("no " + x)
		}
	}
	h := &stream.HLS{Lazy: &stream.Lazy{Format: "aac", Encode: stream.Encode}, Key: "s", Seconds: 2, List: 4, Qualities: []stream.Quality{{Name: "low", Kbps: 64}, {Name: "high", Kbps: 128}}}
	const hz = stream.Hz(0)
	till, end := hz.Of(40), hz.Of(70)
	began := time.Now()
	tape := stream.NewTape(make([]byte, end*4), hz, 0, began.Add(-hz.Time(till)), func(int64) string { return "" })
	ctx, over := context.WithCancel(t.Context())
	over()
	n := map[string]int{}
	for _, f := range bakeLast(ctx, h, tape, nil, till, end, began, "/hls/s/") {
		if q, _, ok := strings.Cut(strings.TrimPrefix(f.Path, "/hls/s/"), "_"); ok && f.From > 0 {
			n[q]++
		}
	}
	if n["low"] < 12 || n["high"] < 12 {
		t.Errorf("pieces of the next thirty seconds: %v", n)
	}
}

// What comes last has all the time that is left, and never less than a few seconds.
func TestLastTurn(t *testing.T) {
	for _, x := range []struct{ left, least, most time.Duration }{{50 * time.Second, 49 * time.Second, 50 * time.Second}, {2 * time.Second, 7 * time.Second, 8 * time.Second}, {-time.Second, 7 * time.Second, 8 * time.Second}} {
		ctx, stop := context.WithTimeout(t.Context(), x.left)
		last, cancel := lastTurn(ctx)
		if end, ok := last.Deadline(); last.Err() != nil || !ok || time.Until(end) < x.least || time.Until(end) > x.most {
			t.Errorf("with %s left it has %s (%v)", x.left, time.Until(end), last.Err())
		}
		cancel()
		stop()
	}
	if last, cancel := lastTurn(t.Context()); last.Err() != nil {
		t.Error("it is over already")
	} else if _, ok := last.Deadline(); cancel != nil && ok {
		t.Error("there was no hurry")
		cancel()
	} else {
		cancel()
	}
}

// On a slow server there is no time to prepare the sound of an address that has one of its own, and what comes after is that of the
// station: in Opus too it takes its place without a click.
func TestOpusGoesOverWithoutAClick(t *testing.T) {
	for _, x := range []string{"ffmpeg", audio.AAC} {
		if _, err := exec.LookPath(x); err != nil {
			t.Skip("no " + x)
		}
	}
	const hz = stream.Hz(0)
	const loud = 8000
	wave := func(n int64, freq, phase float64) []byte {
		var b []byte
		for i := range n {
			v := uint16(int16(loud * math.Sin(2*math.Pi*freq*float64(i)/float64(hz.Num())+phase)))
			b = binary.LittleEndian.AppendUint16(binary.LittleEndian.AppendUint16(b, v), v)
		}
		return b
	}
	from, end := hz.Of(5), hz.Of(8)
	for i := range 8 { // wherever the two waves are at that moment
		station := wave(end, 440, float64(i)*math.Pi/4)
		m := &leavingMount{m: model.Mount{Format: "opus", Bitrate: 96}, tape: stream.NewTape(slices.Grow(station, stream.TapeEnd), hz, 0, time.Now(), func(int64) string { return "" })}
		heard := wave(from, 440, 0)
		var ogg []byte
		for _, p := range m.pages(t.Context(), []oggPart{{from, end, false}}, heard[len(heard)-hz.Num()*4:])[0] {
			ogg = append(ogg, p.Data...)
		}
		next, err := stream.Decode(t.Context(), "opus", ogg, hz)
		if err != nil || len(next) < hz.Num()*4 {
			t.Fatal(err, len(next))
		}
		join := append(heard[len(heard)-400:], next[:8000]...)
		at := func(i int) float64 { return float64(int16(binary.LittleEndian.Uint16(join[i*4:]))) }
		worst := 0.0
		for i := 2; i < len(join)/4; i++ {
			worst = max(worst, math.Abs(at(i)-2*at(i-1)+at(i-2))/loud)
		}
		if worst > .1 {
			t.Errorf("waves %d degrees apart: a step of %.2f", i*45, worst)
		}
	}
}
