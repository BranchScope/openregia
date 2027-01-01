package carry

import "testing"

func FuzzStill(f *testing.F) {
	f.Add([]byte{9, 0, 0, 5, 0, 0, 0, 0, 0, 0, 0, 0x17, 1, 0, 0, 0, 0, 0, 0, 16})
	f.Fuzz(func(_ *testing.T, b []byte) { readStill(b) })
}
