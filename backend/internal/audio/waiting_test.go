package audio

import (
	"encoding/binary"
	"math"
	"os"
	"testing"
)

// It goes round without a click, never stops, and is as loud at the end as at the beginning.
func TestWaiting(t *testing.T) {
	b := Waiting()
	if f := os.Getenv("WAITING"); f != "" { // to listen to it
		_ = os.WriteFile(f, b, 0o644)
	}
	n := len(b) / 4
	at := func(i int) float64 { return float64(int16(binary.LittleEndian.Uint16(b[(i%n)*4:]))) }
	step := 0.0
	for i := range n {
		step = max(step, math.Abs(at(i+1)-at(i)))
	}
	if seam := math.Abs(at(n) - at(n-1)); seam > step/2 {
		t.Errorf("the end and the beginning do not meet: %.0f, where the longest step is %.0f", seam, step)
	}
	least, most := math.Inf(1), 0.0
	for from := 0; from+44100*3 <= n; from += 44100 * 3 {
		e := 0.0
		for i := from; i < from+44100*3; i++ {
			e += at(i) * at(i)
		}
		e = math.Sqrt(e / (44100 * 3))
		least, most = min(least, e), max(most, e)
	}
	if least < 300 || most/least > 4 {
		t.Errorf("from %.0f to %.0f", least, most)
	}
	if s := float64(n) / 44100; s < 80 || s > 120 {
		t.Error(s, "seconds")
	}
}
