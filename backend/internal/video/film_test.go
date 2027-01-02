package video

import (
	"context"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// The pictures of a film are filled again and again: each must stay as it is as long as somebody holds it.
func TestFilmUsesPicturesAgain(t *testing.T) {
	const w, h, many = 64, 32, 150
	var raw []byte
	for n := range many {
		for range w * h * 3 / 2 {
			raw = append(raw, byte(n))
		}
	}
	file := filepath.Join(t.TempDir(), "film")
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	f := &film{pics: make(chan *frame, 6), cancel: stop}
	defer f.close()
	f.read(ctx, exec.CommandContext(ctx, "cat", file), image.Rect(0, 0, w, h), nil)
	var held, other *frame // as the painter does, and the camera when it stays behind
	seen := map[*frame]bool{}
	was, far := -1, -1
	for n := range many {
		for at := time.Now(); len(f.pics) == 0 && time.Since(at) < time.Second && n < many-1; {
			time.Sleep(100 * time.Microsecond)
		}
		pic, _ := f.at(int64(n))
		if pic == nil {
			t.Fatal("no picture", n)
		}
		for i, x := range []struct {
			f    *frame
			want int
		}{{held, was}, {other, far}} {
			if x.f != nil && (int(x.f.pix[0]) != x.want || int(x.f.pix[len(x.f.pix)-1]) != x.want) {
				t.Fatalf("picture %d: holder %d has %d instead of %d", n, i, x.f.pix[0], x.want)
			}
		}
		seen[pic] = true
		keep(&held, pic)
		if was = int(pic.pix[0]); was != n {
			t.Errorf("picture %d is the number %d", n, was)
		}
		if n%10 == 0 {
			keep(&other, pic)
			far = was
		}
	}
	if len(seen) > 12 {
		t.Errorf("%d pictures in memory for a film of %d", len(seen), many)
	}
}
