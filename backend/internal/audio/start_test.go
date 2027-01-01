package audio

import (
	"bytes"
	"testing"
)

func TestSoundStart(t *testing.T) {
	box := func(name string, n int) []byte {
		return append([]byte{0, 0, 0, byte(8 + n), name[0], name[1], name[2], name[3]}, make([]byte, n)...)
	}
	for name, x := range map[string]struct {
		file []byte
		want int64
	}{
		"MP3 with a cover": {append([]byte{'I', 'D', '3', 4, 0, 0, 0, 0, 2, 1}, make([]byte, 400)...), 267},
		"bare MP3":         {append([]byte{0xff, 0xfb, 0x90, 0}, make([]byte, 400)...), 0},
		"M4A":              {bytes.Join([][]byte{box("ftyp", 12), box("moov", 100), box("mdat", 50)}, nil), 20 + 108 + 8},
		"FLAC":             {append([]byte{'f', 'L', 'a', 'C', 0, 0, 0, 2, 9, 9, 0x86, 0, 0, 3, 9, 9, 9}, make([]byte, 40)...), 17},
		"almost nothing":   {[]byte("ID3"), 0},
	} {
		if got := SoundStart(bytes.NewReader(x.file)); got != x.want {
			t.Errorf("%s: %d instead of %d", name, got, x.want)
		}
	}
}
