package stream

import (
	"bytes"
	"encoding/binary"
	"math"
	"os/exec"
	"slices"
	"testing"
	"time"
)

// Many encoders one after the other, in the middle of a note that climbs: whoever goes on with the same decoder hears no click.
func TestOpusChains(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	const tracks = 12
	tone, phase := make([]byte, 0, tracks*masterRate*masterBlock), 0.
	for i := range tracks * masterRate {
		phase += 2 * math.Pi * (300 + 60*float64(i)/masterRate) / masterRate
		v := uint16(int16(11000 * math.Sin(phase)))
		tone = binary.LittleEndian.AppendUint16(binary.LittleEndian.AppendUint16(tone, v), v)
	}
	var all []byte
	pages := 0
	for _, pcm := range slices.Collect(slices.Chunk(tone, masterRate*masterBlock)) {
		l, err := Pages(t.Context(), "opus", 64, 0, pcm, 0)
		if err != nil {
			t.Fatal(err)
		}
		if d := l[len(l)-1].Till.Seconds(); math.Abs(d-1) > .03 {
			t.Errorf("it lasts %v s", d)
		}
		for _, p := range l {
			all = append(all, p.Data...)
			pages++
		}
	}
	for r, serial, next := bytes.NewReader(all), uint32(0), uint32(0); ; {
		p, err := readPage(r)
		if err != nil {
			break
		}
		if s := binary.LittleEndian.Uint32(p[14:]); s != serial {
			serial, next = s, 0
		}
		if n := binary.LittleEndian.Uint32(p[18:]); n != next {
			t.Errorf("page %d in the place of %d", n, next)
		}
		next++
		sum := binary.LittleEndian.Uint32(p[22:])
		if seal(p); binary.LittleEndian.Uint32(p[22:]) != sum {
			t.Error("a page with the wrong checksum")
		}
	}
	cmd := exec.Command("ffmpeg", "-v", "fatal", "-i", "pipe:0", "-ac", "1", "-ar", "48000", "-f", "s16le", "pipe:1")
	cmd.Stdin = bytes.NewReader(all)
	b, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if d := float64(len(b)) / 2 / 48000; math.Abs(d-tracks) > .2 {
		t.Errorf("%v s heard", d)
	}
	for i := 4800; i < len(b)/2-4800; i++ { // not the ends
		if v := int16(binary.LittleEndian.Uint16(b[i*2:])); v > 14000 || v < -14000 {
			t.Fatalf("a click of %d at %.3f s", v, float64(i)/48000)
		}
	}
}

// An encoder that takes over in the middle of a sound goes on from where the other one was.
func TestOpusTakesOver(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	const hz = 523.0
	var tone []byte
	for i := range 3 * masterRate {
		v := uint16(int16(9000 * math.Sin(2*math.Pi*hz*float64(i)/masterRate)))
		tone = binary.LittleEndian.AppendUint16(binary.LittleEndian.AppendUint16(tone, v), v)
	}
	first, err := Pages(t.Context(), "opus", 64, 0, tone, 0)
	if err != nil {
		t.Fatal(err)
	}
	first = first[:7]                                          // it was stopped here, as an update does
	heard := int(first[6].Till*48000/time.Second) - 312        // what the encoder keeps for itself
	at := int(math.Round(float64(heard) * masterRate / 48000)) // in the samples of the tone
	join := func(lead int) float64 {
		next, err := Pages(t.Context(), "opus", 64, 0, tone[(at-lead)*masterBlock:], lead)
		if err != nil {
			t.Fatal(err)
		}
		if d, want := next[len(next)-1].Till.Seconds(), 3-float64(at)/masterRate; math.Abs(d-want) > .03 {
			t.Errorf("it lasts %v s and not %v", d, want)
		}
		var all []byte
		for _, p := range slices.Concat(first, next) {
			all = append(all, p.Data...)
		}
		cmd := exec.Command("ffmpeg", "-v", "fatal", "-i", "pipe:0", "-ac", "1", "-ar", "48000", "-f", "s16le", "pipe:1")
		cmd.Stdin = bytes.NewReader(all)
		b, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		x := func(i int) float64 { return float64(int16(binary.LittleEndian.Uint16(b[i*2:]))) }
		worst := 0.0
		for i := heard - 2400; i < heard+2400; i++ { // a tone is always twice the cosine of the last sample, less the one before
			worst = max(worst, math.Abs(x(i)-2*math.Cos(2*math.Pi*hz/48000)*x(i-1)+x(i-2)))
		}
		return worst / 9000
	}
	without, with := join(0), join(masterRate/10)
	t.Logf("out of tune by %.3f, and by %.3f without hearing what was before", with, without)
	if with > .1 || with > without {
		t.Error("a click where it takes over")
	}
}

// Where a listener is, to the sample, also inside a long note: every wave of it is like the next.
func TestEndOfOpus(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	tape := whistle(40, 0)
	for from := tape.began; from < tape.began+30*masterRate; from += 200003 {
		pages, err := Pages(t.Context(), "opus", 128, 0, tape.Samples(from, from+5*masterRate), 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range []int{8, 15, 20} {
			var b []byte
			for _, p := range pages[:n] {
				b = append(b, p.Data...)
			}
			heard := int64(binary.LittleEndian.Uint64(pages[n-1].Data[6:])) - 312 - hushSamples
			want := from + heard*masterRate/48000
			if at, _, err := tape.End(t.Context(), "opus", b, want-masterRate/2); err != nil || at < want-2 || at > want+2 {
				t.Errorf("from %d, %d pages: %d samples away (%v)", from, n, at-want, err)
			}
		}
	}
}
