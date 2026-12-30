package video

import (
	"math"
	"testing"
	"time"
)

// The sound arrives in bursts, and every beat must still know the moment it belongs to.
func TestBeatsKnowTheirMoment(t *testing.T) {
	e := &Engine{}
	start := time.Now()
	const loud = 5.0 // seconds: before it is silence
	sent := 0
	for i := range 100 { // ten seconds, in pieces of a tenth, each a bit late
		pcm := make([]int16, Rate/10*2)
		for k := range Rate / 10 {
			if at := float64(sent+k) / Rate; at >= loud {
				v := int16(20000 * math.Sin(2*math.Pi*440*at))
				pcm[2*k], pcm[2*k+1] = v, v
			}
		}
		sent += Rate / 10
		e.beats.put(pcm, start.Add(time.Duration(i+1)*time.Second/10+time.Duration(i*7%5)*10*time.Millisecond))
	}
	list, total, more := e.Beats(0)
	if total != 10*PerSecond || len(list) != int(total) {
		t.Fatalf("%d beats, %d in all", len(list), total)
	}
	for _, b := range list {
		if b.At.Sub(start).Seconds() > loud+0.1 {
			for _, v := range b.Bars {
				if v > 100 {
					goto next
				}
			}
			t.Fatalf("no bar at %v", b.At.Sub(start))
		}
		for _, v := range b.Bars {
			if v > 0 && b.At.Sub(start).Seconds() < loud-0.1 {
				t.Fatalf("a bar during the silence, at %v", b.At.Sub(start))
			}
		}
	next:
	}
	if again, _, _ := e.Beats(total); len(again) != 0 {
		t.Error("the same beats twice")
	}
	select {
	case <-more:
		t.Error("nothing new yet")
	default:
	}
	e.beats.put(make([]int16, block), time.Now())
	select {
	case <-more:
	default:
		t.Error("nobody was told about the new beat")
	}
	if again, _, _ := e.Beats(total); len(again) != 1 {
		t.Error("one new beat was expected")
	}
}
