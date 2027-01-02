package audio

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestJingle(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is missing")
	}
	dir := t.TempDir()
	tone := func(name, what string) string {
		p := filepath.Join(dir, name)
		if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", what, "-ac", "1", p).CombinedOutput(); err != nil {
			t.Fatal(string(b))
		}
		return p
	}
	voice := tone("voice.wav", "sine=f=300:r=22050:d=2,volume=-20dB,adelay=400:all=1") // some silence, then two seconds
	bed := tone("bed.wav", "sine=f=1500:r=44100:d=3")
	level := func(p, hz string, from, long float64) float64 { // of one of the two, at a moment
		b, _ := exec.Command("ffmpeg", "-hide_banner", "-ss", fmt.Sprint(from), "-t", fmt.Sprint(long), "-i", p, "-af", "pan=mono|c0=c0,bandpass=f="+hz+":width_type=h:w=40,bandpass=f="+hz+":width_type=h:w=40,volumedetect", "-f", "null", "-").CombinedOutput()
		i := bytes.Index(b, []byte("mean_volume: "))
		if i < 0 {
			t.Fatal(string(b))
		}
		var v float64
		_, _ = fmt.Sscan(string(b[i+13:]), &v)
		return v
	}
	make := func(j Jingle) (string, float64) {
		p := filepath.Join(dir, "out.wav")
		if err := j.Make(context.Background(), p); err != nil {
			t.Fatalf("%+v: %v", j, err)
		}
		i, err := Probe(p)
		if err != nil {
			t.Fatal(err)
		}
		return p, i.Duration
	}
	if _, long := make(Jingle{Voice: voice}); math.Abs(long-2.3) > 0.15 {
		t.Errorf("the voice alone: %.2f s", long)
	}
	p, long := make(Jingle{Voice: voice, Bed: bed, BedGain: 0}) // the music is shorter than the jingle: it starts again
	if math.Abs(long-4.9) > 0.15 {
		t.Errorf("with music: %.2f s", long)
	}
	if a, b := level(p, "1500", 0.2, 0.4), level(p, "1500", 1.5, 1); a-b < 11 || a-b > 15 {
		t.Errorf("the music goes down by %.1f dB under the voice", a-b)
	}
	if a, b := level(p, "1500", 1.5, 1), level(p, "1500", 3.3, 0.1); b-a < 5 {
		t.Errorf("the music does not come back: %.1f dB, then %.1f", a, b)
	}
	if a := level(p, "300", 0.1, 0.7); a > -50 {
		t.Errorf("the voice starts too early: %.1f dB", a)
	}
	for k := range Effects {
		for v := range Tones {
			p, long := make(Jingle{Voice: voice, Bed: bed, BedFrom: 1, Tone: v, Effect: k})
			x, err := Analyze(t.Context(), p, long)
			if err != nil {
				t.Fatal(err)
			}
			if long < 4 || long > 8 || x.TruePeak > -0.5 || x.Loudness < -24 || x.Loudness > -8 {
				t.Errorf("%s, %s: %.2f s, %+v", k, v, long, x)
			}
			t.Logf("%-7s %-6s %.2f s %.1f LUFS peak %.1f", k, v, long, x.Loudness, x.TruePeak)
		}
	}
	if (Jingle{Voice: voice, Tone: "nothing"}).Make(context.Background(), p) == nil || RenderEffect("nothing", p) == nil {
		t.Error("what does not exist is an error")
	}
	to := filepath.Join(dir, "saved.mp3")
	if err := (Jingle{}).Save(context.Background(), p, to, "A \"name\" = of; mine", "Radio Milky Way"); err != nil {
		t.Fatal(err)
	}
	if i, err := Probe(to); err != nil || i.Tags["title"] != "A \"name\" = of; mine" || i.Tags["artist"] != "Radio Milky Way" {
		t.Error(err, i)
	}
}
