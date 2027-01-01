package stream

import (
	"context"
	"encoding/binary"
	"math"
	"math/rand/v2"
	"os/exec"
	"testing"
	"time"
)

// music is not noise: notes that change, with something that repeats.
func music(sec float64, seed uint64) []byte {
	r := rand.New(rand.NewPCG(seed, 1))
	n := int(sec * masterRate)
	b := make([]byte, n*masterBlock)
	var f, g, h float64
	for i := range n {
		if i%(masterRate/5) == 0 {
			f, g, h = 110*math.Pow(2, float64(r.IntN(36))/12), 220*math.Pow(2, float64(r.IntN(30))/12), r.Float64()
		}
		t := float64(i) / masterRate
		env := math.Exp(-float64(i%(masterRate/5)) / 4000)
		v := (math.Sin(2*math.Pi*f*t)*0.3 + math.Sin(2*math.Pi*g*t)*0.2*h + (r.Float64()-0.5)*0.15*env) * 20000 * (0.4 + 0.6*env)
		binary.LittleEndian.PutUint16(b[i*4:], uint16(int16(v)))
		binary.LittleEndian.PutUint16(b[i*4+2:], uint16(int16(v*0.7)))
	}
	return b
}

func TestLocate(t *testing.T) {
	m := music(20, 7)
	x := make([]byte, 3*masterRate*4) // quieter, and not exactly the same
	r := rand.New(rand.NewPCG(3, 3))
	for i := 0; i < len(x); i += 2 {
		v := float64(int16(binary.LittleEndian.Uint16(m[9*masterRate*4+1234*4+i:])))
		binary.LittleEndian.PutUint16(x[i:], uint16(int16(v*0.8+(r.Float64()-0.5)*200)))
	}
	at, alike := Locate(x, m, 9*masterRate-20000, 2*masterRate)
	if at != 9*masterRate+1234 || alike < 0.95 {
		t.Error(at, alike)
	}
	if _, alike = Locate(music(3, 99), m, 9*masterRate, 2*masterRate); alike > 0.5 {
		t.Error("found what is not there", alike)
	}
}

// What is encoded in advance goes on from a stream that was encoded by another program, frame by frame.
func TestTheSoundGoesOnFromAnotherEncoder(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	ctx := context.Background()
	m := music(30, 5)
	pos := int64(1_000_000_007)
	tape := NewTape(m, 0, pos, time.Now(), func(int64) string { return "x" })
	for _, c := range []struct {
		format string
		kbps   int
		size   int64
	}{{"mp3", 128, 1152}, {"mp3", 320, 1152}, {"aac", 128, 1024}, {"aacplus", 64, 2048}} {
		// The other encoder began at some other moment: its frames are on another grid.
		other := NewTape(m[7777*4:], 0, pos+7777, time.Now(), func(int64) string { return "" })
		fs, err := other.Frames(ctx, c.format, c.kbps, Encode, pos+masterRate, pos+12*masterRate)
		if err != nil {
			t.Log(c.format, err)
			continue
		}
		d, err := Delay(ctx, c.format, c.kbps, 0, Encode)
		if err != nil {
			t.Fatal(c.format, err)
		}
		end, alike, err := tape.End(ctx, c.format, join(fs[len(fs)-150:]), fs[len(fs)-1].Last+5000)
		if err != nil {
			t.Fatal(err)
		}
		if got := end + int64(d); got != fs[len(fs)-1].Last || alike < 0.8 {
			t.Error(c.format, c.kbps, "delay", d, "off by", got-fs[len(fs)-1].Last, alike)
			continue
		}
		next, err := tape.Frames(ctx, c.format, c.kbps, Encode, fs[len(fs)-1].Last, pos+20*masterRate)
		if err != nil || next[0].Pos != fs[len(fs)-1].Last {
			t.Error(c.format, next[0].Pos-fs[len(fs)-1].Last, err)
		}
		// All of it, one after the other, is the music.
		pcm, _ := Decode(ctx, c.format, append(join(fs), join(next)...), 0)
		cut := int(next[0].Pos-fs[0].Pos) - d // where it changes hands
		for k := -3; k <= 3; k++ {
			a := (cut + k*500) * 4
			at, alike := Locate(pcm[a:a+4*8000], m, int(fs[0].Pos-pos)-d+cut+k*500, 300)
			if off := at - (int(fs[0].Pos-pos) - d + cut + k*500); alike < 0.75 || off < -1 || off > 1 { // aacplus makes up the high notes
				t.Error(c.format, c.kbps, "near the change", k, "off", off, alike)
			}
		}
		t.Log(c.format, c.kbps, "delay", d, "alike", alike)
	}
}
