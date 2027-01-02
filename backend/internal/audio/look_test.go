package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"math"
	"os/exec"
	"path/filepath"
	"testing"
)

// A cut has to fall on the very sample that was asked for, in every kind of file, at the beginning and after an hour: otherwise two
// halves of a clip do not meet, and a voice is late on the music.
func TestPartIsExact(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is missing")
	}
	dir := t.TempDir()
	const hz, long = 44100, 1500
	// a knock every second, whose tone says which second it is
	knock := "0.7*exp(-60*mod(t,1))*sin(2*PI*(600+50*mod(floor(t),40))*mod(t,1))"
	wav := filepath.Join(dir, "in.wav")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "aevalsrc='"+knock+"|"+knock+"':s=44100:d=1500", wav).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	onset := func(x []float32) int {
		for i, v := range x {
			if math.Abs(float64(v)) > 0.03 {
				return i
			}
		}
		return -1
	}
	for name, how := range map[string][]string{"vbr.mp3": {"-c:a", "libmp3lame", "-q:a", "4"}, "cbr.mp3": {"-c:a", "libmp3lame", "-b:a", "128k"}, "a.flac": nil, "a.m4a": {"-c:a", "aac", "-b:a", "160k"}, "a.ogg": {"-c:a", "libvorbis", "-q:a", "5"}, "a.opus": {"-c:a", "libopus", "-b:a", "96k"}} {
		p := filepath.Join(dir, name)
		if b, err := exec.Command("ffmpeg", append(append([]string{"-v", "error", "-i", wav}, how...), p)...).CombinedOutput(); err != nil {
			t.Fatal(err, string(b))
		}
		for _, from := range []float64{0, 3, 61.25, 1200.4} {
			r, done, err := Part(context.Background(), p, from, 2, hz)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(r)
			done()
			if len(b) != 2*hz*8 {
				t.Fatalf("%s at %v: %d bytes", name, from, len(b))
			}
			x := make([]float32, 2*hz)
			for i := range x {
				x[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*8:]))
			}
			want := math.Ceil(from) - from
			if want == 0 {
				want = 0
			}
			skip := int(max(0, want-0.05) * hz) // the tail of the knock before
			at := float64(skip+onset(x[skip:])) / hz
			if d := at - want; math.Abs(d) > 0.0025 {
				t.Errorf("%s at %v: the knock is %.1f ms off", name, from, d*1000)
			}
		}
		// past the end there is silence
		r, done, _ := Part(context.Background(), p, long-1, 3, hz)
		b, _ := io.ReadAll(r)
		done()
		if len(b) != 3*hz*8 {
			t.Errorf("%s: %d bytes past the end", name, len(b))
		}
		l, err := LookAt(context.Background(), p)
		if err != nil || math.Abs(l.Length-long) > 0.15 || math.Abs(float64(len(l.Peaks))-long*50) > 8 {
			t.Errorf("%s: %v %v", name, l, err)
			continue
		}
		if l.Peaks[50*60] < 60 || l.Peaks[50*60+25] > 40 || l.Loudness < -60 {
			t.Errorf("%s: the wave is not that of the knocks: %v %v, %v LUFS", name, l.Peaks[50*60], l.Peaks[50*60+25], l.Loudness)
		}
		for _, opus := range []bool{true, false} {
			var out bytes.Buffer
			if err := Piece(context.Background(), &out, p, 60, 10, opus); err != nil || out.Len() < 2000 {
				t.Errorf("%s, opus %v: %v, %d bytes", name, opus, err, out.Len())
			}
		}
	}
}
