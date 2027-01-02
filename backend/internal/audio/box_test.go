package audio

import (
	"context"
	"encoding/binary"
	"io"
	"math"
	"math/cmplx"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"openregia/internal/fourier"
)

// spectrum says where the sound is: its center in hertz, and how much like a hiss it is, from 0 to 1.
func spectrum(x []float64, from int) (center, flat float64) {
	const n = 8192
	a := make([]complex128, n)
	win := fourier.Hann(n)
	for i := range n {
		if from+i < len(x) {
			a[i] = complex(x[from+i]*win[i], 0)
		}
	}
	fourier.Transform(a)
	sum, at, logs, many := 1e-12, 0.0, 0.0, 0.0
	for i := 10; i < n/3; i++ {
		p := math.Pow(cmplx.Abs(a[i]), 2) + 1e-12
		sum += p
		at += p * float64(i) * synthRate / n
		logs += math.Log(p)
		many++
	}
	return at / sum, math.Exp(logs/many) / (sum / many)
}

// TestBox judges the sounds one by one: as long as they say, as loud as the others, nothing cut, and each one of its own kind.
func TestBox(t *testing.T) {
	seen := map[string]bool{}
	for _, b := range Box {
		if seen[b.ID] {
			t.Errorf("%s is there twice", b.ID)
		}
		seen[b.ID] = true
		s := b.play()
		n := len(s.l)
		if again := b.play(); !slices.Equal(s.l[n/3:n/3+2000], again.l[n/3:n/3+2000]) {
			t.Errorf("%s is not the same each time", b.ID)
		}
		peak, dc, loud, at, over := 0.0, 0.0, 0.0, 0, 0
		const w = synthRate / 20
		for i := range n {
			a := max(math.Abs(s.l[i]), math.Abs(s.r[i]))
			if math.IsNaN(a) {
				t.Fatalf("%s: not a number at %d", b.ID, i)
			}
			peak = max(peak, a)
			if a > 0.8 {
				over++
			}
			dc += s.l[i] / float64(n)
		}
		level := func(i int) float64 {
			e := 0.0
			for k := i; k < min(n, i+w); k++ {
				e += s.l[k]*s.l[k] + s.r[k]*s.r[k]
			}
			return 10 * math.Log10(e/(2*w)+1e-12)
		}
		loud = -120
		starts := -1
		for i := 0; i+w < n; i += w {
			if v := level(i); v > loud {
				loud, at = v, i
			}
			if starts < 0 && level(i) > -40 {
				starts = i
			}
		}
		center, flat := spectrum(s.l, at)
		t.Logf("%-15s %4.1f s  peak %5.1f dB  loudest %5.1f dB  begins at %.2f s  center %5.0f Hz  hiss %.2f  rounded %.2f%%", b.ID, b.Long, 20*math.Log10(peak), loud, float64(starts)/synthRate, center, flat, 100*float64(over)/float64(n))
		switch {
		case peak > 0.845 || peak < 0.2:
			t.Errorf("%s: peak %.2f", b.ID, peak)
		case math.Abs(dc) > 0.004:
			t.Errorf("%s: it stands off the middle by %.4f", b.ID, dc)
		case loud < -28 || loud > -5:
			t.Errorf("%s: %.1f dB where it is loudest", b.ID, loud)
		case b.Group != "beds" && float64(starts)/synthRate > 0.35 && b.ID != "riser" && b.ID != "suspense":
			t.Errorf("%s: pressed, it is heard after %.2f s", b.ID, float64(starts)/synthRate)
		case level(n-w) > loud-15 && b.ID != "riser":
			t.Errorf("%s: it ends cut, at %.1f dB", b.ID, level(n-w))
		case float64(over)/float64(n) > 0.02:
			t.Errorf("%s: %.1f%% of it is rounded off", b.ID, 100*float64(over)/float64(n))
		}
		if noisy := strings.HasPrefix(b.ID, "applause") || b.ID == "whoosh"; noisy != (flat > 0.1) && (noisy || b.Group == "bells") {
			t.Errorf("%s: hiss %.2f", b.ID, flat)
		}
	}
	if RenderBox("nothing", filepath.Join(t.TempDir(), "x.wav")) == nil {
		t.Error("what is not in the box is an error")
	}
}

// TestBeds takes those of the box, whose points are known, and looks whether FindBed finds them by itself. Then it listens to the joint.
func TestBeds(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is missing")
	}
	dir := t.TempDir()
	read := func(p string, from, long float64) []float64 {
		r, done, err := Part(context.Background(), p, from, long, 44100)
		if err != nil {
			t.Fatal(err)
		}
		defer done()
		b, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		x := make([]float64, len(b)/8)
		for i := range x {
			x[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(b[i*8:])))
		}
		return x
	}
	like := func(a, b []float64) float64 { // 1 when they are the same
		ab, aa, bb := 0.0, 1e-12, 1e-12
		for i := range min(len(a), len(b)) {
			ab += a[i] * b[i]
			aa += a[i] * a[i]
			bb += b[i] * b[i]
		}
		return ab / math.Sqrt(aa*bb)
	}
	for _, b := range Box {
		if b.Bed == nil {
			continue
		}
		p := filepath.Join(dir, b.ID+".wav")
		if err := RenderBox(b.ID, p); err != nil {
			t.Fatal(err)
		}
		m, err := FindBed(p)
		if err != nil {
			t.Fatal(err)
		}
		bars := (m.LoopTo - m.LoopFrom) / b.Bed.Bar
		t.Logf("%s: found %+v, true %+v, it goes round for %.3f bars", b.ID, *m, *b.Bed, bars)
		// Slow music without drums can be counted in threes as well as in fours: what matters is that it goes round on the beat, see below.
		if !slices.ContainsFunc([]float64{1, 0.5, 0.75}, func(k float64) bool { return math.Abs(m.Bar-k*b.Bed.Bar) < 0.01*b.Bed.Bar }) {
			t.Errorf("%s: a bar lasts %.3f s and not %.3f", b.ID, m.Bar, b.Bed.Bar)
		}
		soft := 0.03
		if b.ID == "bed_calm" { // its last chord swells
			soft = 0.2
		}
		if math.Abs(m.Hit-b.Bed.Hit) > soft {
			t.Errorf("%s: the hit is at %.3f and not at %.3f", b.ID, m.Hit, b.Bed.Hit)
		}
		if math.Abs(bars-math.Round(bars)) > 0.02 || bars < 2 {
			t.Errorf("%s: it goes round for %.3f bars", b.ID, bars)
		}
		for name, k := range map[string]*BedMarks{"ours": b.Bed, "found": m} {
			out := filepath.Join(dir, b.ID+name+".flac")
			if err := k.Render(context.Background(), p, out, b.Long, 0); err != nil {
				t.Fatal(err)
			}
			w := k.Where(b.Long)
			if i, err := Probe(out); err != nil || math.Abs(i.Duration-w.Long) > 0.01 {
				t.Errorf("%s, %s: %v s, %v", b.ID, name, i, w)
			}
			// The end of what goes round leads to its beginning as the music itself did.
			before := like(read(out, w.To-0.029, 0.029), read(p, k.LoopFrom-0.029, 0.029))
			hit := like(read(out, w.Hit, 0.4), read(p, k.Hit, 0.4))
			if before < 0.6 || hit < 0.98 {
				t.Errorf("%s, %s: the joint %.3f, the hit %.3f", b.ID, name, before, hit)
			}
			t.Logf("%s, %s: the joint %.3f, the hit %.3f", b.ID, name, before, hit)
		}
	}
}
