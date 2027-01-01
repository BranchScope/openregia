package core

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestBeginning(t *testing.T) {
	page := func(flag byte, at int64, body int) []byte {
		p := binary.LittleEndian.AppendUint64(append([]byte("OggS\x00"), flag), uint64(at))
		p = append(append(p, make([]byte, 12)...), byte(body/255+1))
		p = append(append(p, bytes.Repeat([]byte{255}, body/255)...), byte(body%255))
		return append(p, bytes.Repeat([]byte{byte(at)}, body)...)
	}
	one := append(append(page(2, 0, 30), page(0, 0, 4000)...), page(0, -1, 900)...)
	two := append(page(2, 0, 30), page(0, 0, 60)...)
	all := bytes.Join([][]byte{one, page(0, 960, 500), page(0, 1920, 500)}, nil)
	for _, step := range []int{1, 7, 1000, 1 << 20} { // in pieces of any size
		x := beginningOf("application/ogg")
		feed := func(b []byte) {
			for len(b) > 0 {
				n := min(step, len(b))
				x.see(b[:n])
				b = b[n:]
			}
		}
		if feed(all); !bytes.Equal(x.again(), one) {
			t.Fatalf("pieces of %d: %d bytes, not %d", step, len(x.again()), len(one))
		}
		feed([]byte("what nobody can read"))
		feed(page(4, 2880, 0))
		if feed(append(bytes.Clone(two), page(0, 960, 300)...)); !bytes.Equal(x.again(), two) {
			t.Fatalf("pieces of %d: the second stream is %d bytes, not %d", step, len(x.again()), len(two))
		}
		for range 1000 {
			feed(page(0, 9600, 700))
		}
		if len(x.rest) > 0 || cap(x.rest) > 1<<17 {
			t.Errorf("it keeps %d bytes", cap(x.rest))
		}
	}
	m := beginningOf("video/x-matroska")
	m.see([]byte("the head"))
	m.see([]byte("\x1f\x43\xb6\x75 packets"))
	if m.see([]byte("more")); string(m.again()) != "the head" || m.rest != nil {
		t.Errorf("%q", m.again())
	}
	n := beginningOf("audio/mpeg")
	if n.see([]byte("x")); n.again() != nil {
		t.Error("MP3 needs nothing")
	}
}
