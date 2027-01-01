package video

import (
	"testing"

	"openregia/internal/flv"
)

func FuzzLRC(f *testing.F) {
	f.Add("[ar:Somebody]\n[00:12.50]One line\n[00:12.50][01:02.3]Twice\n[offset:+500]\n[99:99.99]")
	f.Add("[00:01.00]<00:01.10>word <00:01.50>by word")
	f.Fuzz(func(_ *testing.T, s string) { ParseLRC(s) })
}

func FuzzFar(f *testing.F) {
	f.Add(make([]byte, 33+4*Bands), []byte{0x17, 0, 0, 0, 0, 1, 0x64, 0, 0x28, 0xff, 0xe1, 0, 4, 0x67, 0x64, 0, 0x28, 1, 0, 2, 0x68, 0xee})
	f.Fuzz(func(_ *testing.T, a, b []byte) {
		readTick(a)
		readSetup(a)
		for _, t := range flv.Split(b) {
			tagTime(t)
		}
	})
}
