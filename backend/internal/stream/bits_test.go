package stream

import (
	"bytes"
	"testing"
)

// Each piece is made of whole frames, and nothing is missing but what comes before the first one.
func TestBits(t *testing.T) {
	frame := func(n byte) []byte { // MP3, 128 kbit/s, 44.1 kHz
		b := bytes.Repeat([]byte{n}, 417)
		copy(b, []byte{0xFF, 0xFB, 0x90, 0x00})
		return b
	}
	var all []byte
	for n := range byte(20) {
		all = append(all, frame(n)...)
	}
	out := Bits(append([]byte{1, 2, 3}, all...), 1000)
	if len(out) != 7 || !bytes.Equal(bytes.Join(out, nil), all) {
		t.Fatal(len(out), len(bytes.Join(out, nil)), len(all))
	}
	for _, b := range out {
		if len(b)%417 != 0 {
			t.Error(len(b))
		}
	}
	if Bits(nil, 10) != nil || Bits([]byte("no frames here at all"), 10) != nil {
		t.Error("something out of nothing")
	}
}
