package stream

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

// What the carrier gives to the players of the automatic quality during an update: every piece that is due, in each quality.
func TestBake(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	for _, low := range []bool{false, true} {
		x := &HLS{Lazy: &Lazy{Format: "aac", Encode: Encode}, Key: "s", Seconds: 2, List: 4, Low: low, Qualities: []Quality{{"low", 64}, {"high", 128}}}
		long := x.frames() * 1024
		from, to := 40*long, 50*long
		began := time.Now()
		tape := NewTape(make([]byte, (to-20*long)*masterBlock), 0, 20*long, began.Add(-time.Duration(20*long)*time.Second/masterRate), func(int64) string { return "" })
		n := map[string]int{}
		for _, f := range x.Bake(t.Context(), tape, nil, from, to, Encode, began, "/hls/s/") {
			for _, q := range x.Qualities {
				if name := strings.TrimPrefix(f.Path, "/hls/s/"); strings.HasPrefix(name, q.Name+"_") && len(f.Data) > 0 {
					n[q.Name]++
				}
			}
		}
		if n["low"] < 9 || n["low"] != n["high"] {
			t.Errorf("low delay %v: %v pieces", low, n)
		}
	}
}
