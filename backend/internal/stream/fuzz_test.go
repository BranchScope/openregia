package stream

import (
	"bytes"
	"testing"
)

// The frames of a sound come from programs of every kind, and from files that broke.
func FuzzFrames(f *testing.F) {
	f.Add(append([]byte{0xff, 0xfb, 0x90, 0x64}, make([]byte, 900)...))
	f.Add(append([]byte{0xff, 0xf1, 0x50, 0x80, 0x02, 0x1f, 0xfc}, make([]byte, 64)...))
	f.Add([]byte("OggS\x00\x02\x00\x00\x00\x00\x00\x00\x00\x00\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x01\x13OpusHead\x01\x02\x38\x01\x80\xbb\x00\x00\x00\x00\x00"))
	f.Fuzz(func(t *testing.T, b []byte) {
		CountFrames(b)
		Bits(b, 4096)
		parts, err := Split(b)
		if n := len(bytes.Join(parts, nil)); n > len(b) {
			t.Fatalf("%d bytes came out of %d", n, len(b))
		}
		if err == nil {
			for _, p := range parts {
				mute(p)
				leans(p)
			}
		}
		var o opusChain
		for r := bytes.NewReader(b); ; {
			p, err := readPage(r)
			if err != nil {
				break
			}
			o.page(p)
		}
	})
}
