package flv

import "testing"

// Whatever a program sends, the pieces are read without going outside of them.
func FuzzSplit(f *testing.F) {
	f.Add([]byte{9, 0, 0, 5, 0, 0, 0, 0, 0, 0, 0, 0x17, 1, 0, 0, 0, 0, 0, 0, 16})
	f.Add([]byte{9, 0, 0, 5, 0, 0, 0, 0, 0, 0, 0, 0x91, 'h', 'v', 'c', '1', 0, 0, 0, 16})
	f.Add([]byte{8, 0, 0, 3, 0, 0, 0, 0, 0, 0, 0, 0xaf, 1, 9, 0, 0, 0, 14})
	f.Fuzz(func(_ *testing.T, b []byte) {
		for _, t := range Split(b) {
			_, _, _, _, _ = t.Kind(), t.At(), t.Setup(), t.Whole(), t.Content()
			_ = t.Moved(7)
		}
	})
}
