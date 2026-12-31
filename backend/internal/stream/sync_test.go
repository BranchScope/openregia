package stream

import (
	"math/rand/v2"
	"os/exec"
	"testing"
)

// A player must be given whole frames from the first byte, wherever the sound is cut.
func TestSyncOffset(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg here")
	}
	for _, x := range [][]string{
		{"-c:a", "libmp3lame", "-b:a", "320k", "-f", "mp3"},
		{"-c:a", "libmp3lame", "-b:a", "128k", "-f", "mp3"},
		{"-ar", "22050", "-c:a", "libmp3lame", "-b:a", "64k", "-f", "mp3"},
		{"-ar", "11025", "-c:a", "libmp3lame", "-b:a", "32k", "-f", "mp3"},
		{"-ar", "48000", "-c:a", "libmp3lame", "-q:a", "2", "-f", "mp3"},
		{"-c:a", "aac", "-b:a", "192k", "-f", "adts"},
	} {
		b, err := exec.Command("ffmpeg", append(append([]string{"-v", "error", "-f", "lavfi", "-i", "anoisesrc=d=12:a=0.4,aresample=44100", "-ac", "2", "-id3v2_version", "0", "-write_xing", "0"}, x...), "-")...).Output()
		if err != nil {
			t.Fatal(x, err)
		}
		begins, at := map[int]bool{}, 0
		for at < len(b) {
			n := frameSize(b[at:])
			if n <= 0 {
				if len(b)-at > 7 {
					t.Fatalf("%v: no frame at %d of %d", x, at, len(b))
				}
				break
			}
			begins[at] = true
			at += n
		}
		for range 3000 {
			i := rand.IntN(len(b) - 20000)
			for _, n := range []int{14000, 3500} { // four pieces, and only one
				if o := syncOffset(b[i : i+n]); !begins[i+o] {
					t.Fatalf("%v: cut at %d, sent from %d, which is the middle of a frame", x, i, i+o)
				}
			}
		}
	}
}
