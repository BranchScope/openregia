package stream

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
)

// tone is some sound of one pitch, in stereo.
func tone(hz float64, samples int) []byte {
	b := make([]byte, samples*masterBlock)
	for i := range samples {
		v := uint16(int16(8000 * math.Sin(2*math.Pi*hz*float64(i)/masterRate)))
		binary.LittleEndian.PutUint16(b[i*4:], v)
		binary.LittleEndian.PutUint16(b[i*4+2:], v)
	}
	return b
}

func TestLocalFindsTheSilence(t *testing.T) {
	const long = 2 * masterRate
	pcm := bytes.Join([][]byte{tone(300, masterRate), make([]byte, masterRate/2*masterBlock), tone(500, long), make([]byte, masterRate/2*masterBlock), tone(700, masterRate)}, nil)
	x := &Local{Long: long, After: masterRate - 1000, Until: 2 * masterRate}
	found := false
	for i := 0; i < len(pcm); i += 4096 {
		end := min(i+4096, len(pcm))
		found = x.hear(&chunk{data: pcm[i:end], till: int64(end / masterBlock)}, 0) || found
	}
	from, till := x.place()
	if !found || from < masterRate+masterRate/5 || from > masterRate+masterRate/2 {
		t.Fatalf("it begins at %d", from)
	}
	if want := int64(masterRate + masterRate/2 + long + masterRate/8); till < want-50 || till > want+50 {
		t.Fatalf("it ends at %d, not %d", till, want)
	}
}

func TestLocalNeedsSilence(t *testing.T) {
	pcm := tone(300, 3*masterRate)
	x := &Local{Long: masterRate, After: 1000, Until: masterRate}
	x.hear(&chunk{data: pcm, till: 3 * masterRate}, 0)
	if x.Began() {
		t.Fatal("it began in the middle of the sound")
	}
	y := &Local{Long: masterRate}
	y.Stop(100)
	y.hear(&chunk{data: make([]byte, masterRate*masterBlock), till: masterRate}, 0)
	if y.Began() {
		t.Fatal("it began after it was stopped")
	}
}

// adts is an AAC frame of a given size at 44100 Hz.
func adts(size int, fill byte) []byte {
	b := bytes.Repeat([]byte{fill}, size)
	copy(b, []byte{0xFF, 0xF1, 4 << 2, byte(size >> 11), byte(size >> 3), byte(size<<5) | 0x1F, 0xFC})
	return b
}

func TestLocalChangesOnlyItsFrames(t *testing.T) {
	own := [][]byte{adts(50, 1), adts(60, 2), adts(20, 3)}
	x := &Local{Versions: 1, from: 3000, till: 9000, Sound: func(v int, format string, kbps int) [][]byte {
		if format == "aac" && v == 0 {
			return own
		}
		return nil
	}}
	main := adts(40, 9)
	c := &chunk{data: bytes.Repeat(main, 10), till: 10240, title: "x"} // frames at 0, 1024, 2048, 3072 … 9216
	got := x.instead(0, "aac", 128, c)
	want := bytes.Join([][]byte{main, main, main, own[0], own[1], own[2], own[2], own[2], own[2], main}, nil)
	if !bytes.Equal(got.data, want) || got.till != c.till || got.title != "x" {
		t.Fatalf("%d bytes, not %d", len(got.data), len(want))
	}
	if x.instead(1, "mp3", 128, c).data == nil || !bytes.Equal(x.instead(0, "mp3", 128, c).data, c.data) {
		t.Fatal("a format without a version changed")
	}
	if early := (&chunk{data: main, till: 1024}); x.instead(0, "aac", 128, early) != early {
		t.Fatal("what comes before changed")
	}
}
