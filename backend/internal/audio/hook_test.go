package audio

import (
	"bytes"
	"encoding/binary"
	"math"
	"math/rand"
	"testing"
)

// madeSong has verses that are all different on the same three chords, and the same refrain at 30 and 62 seconds.
func madeSong() []byte {
	var b bytes.Buffer
	at := 0
	part := func(seed int64, long, loud float64) {
		r, phase := rand.New(rand.NewSource(seed)), 0.0
		notes := make([]float64, int(long*4)+1)
		for i := range notes {
			notes[i] = []float64{330, 370, 415, 440, 494, 554, 622, 659, 740, 831}[r.Intn(10)]
		}
		for i := range int(long * singRate) {
			t, now := float64(i)/singRate, float64(at)/singRate
			phase += 2 * math.Pi * notes[int(t*4)] * (1 + 0.02*math.Sin(2*math.Pi*5.5*t)) / singRate
			v := 0.0
			for k := 1.0; k < 6; k++ {
				v += math.Sin(k*phase) / k
			}
			v *= loud * 0.25 * min(1, math.Mod(t*4, 1)*8)
			for _, hz := range [3][3]float64{{110, 139, 165}, {147, 185, 220}, {165, 208, 247}}[int(now/2)%3] {
				v += 0.08 * math.Sin(2*math.Pi*hz*now)
			}
			s := int16(30000 * max(-1, min(v, 1)))
			binary.Write(&b, binary.LittleEndian, [2]int16{s, s})
			at++
		}
	}
	part(1, 2, 0)
	for _, p := range [][3]float64{{2, 28, 0.8}, {9, 12, 1}, {3, 20, 0.8}, {9, 12, 1}, {4, 16, 0.8}} {
		part(int64(p[0]), p[1], p[2])
	}
	return b.Bytes()
}

func TestHook(t *testing.T) {
	song := madeSong()
	at := listenFor(bytes.NewReader(song)).best(100, nil)
	if !(at > 29 && at < 33 || at > 61 && at < 65) {
		t.Errorf("the refrain is at 30 and 62, not at %.1f", at)
	}
	if at := listenFor(bytes.NewReader(song)).best(100, []Said{{At: 10, Worth: 0.3}, {At: 62.5, Worth: 1}}); at < 61.6 || at > 62.3 {
		t.Errorf("the words begin at 62.5: %.1f", at)
	}
	for _, seconds := range []int{0, 1, 9, 10, 11, 25} { // shorter than what is asked for, or hardly longer
		if at := listenFor(bytes.NewReader(song[:seconds*singRate*4])).best(100, nil); at < 0 || at > float64(max(0, seconds-10)) {
			t.Errorf("%d seconds: %.1f", seconds, at)
		}
	}
	if at := listenFor(bytes.NewReader(make([]byte, 60*singRate*4))).best(100, nil); at < 0 || at > 50 {
		t.Errorf("silence: %.1f", at)
	}
}
