package core

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"openregia/internal/audio"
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
