package stream

import (
	"bytes"
	"encoding/binary"
	"math"
	"os/exec"
	"slices"
	"testing"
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
		l, err := Pages(t.Context(), "opus", 64, pcm)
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
