package eye

import "testing"

func FuzzEmpty(f *testing.F) {
	f.Add(append([]byte{0xff, 0xfb, 0x90, 0x64}, make([]byte, 900)...))
	f.Fuzz(func(_ *testing.T, b []byte) { emptyMP3(b) })
}
