package video

import (
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func words(text ...string) []Word {
	var out []Word
	for i, w := range text {
		out = append(out, Word{From: float64(i) * 0.4, To: float64(i)*0.4 + 0.35, Text: w})
	}
	return out
}

func TestScreens(t *testing.T) {
	g := screens(words("So", "my", "friends,", "good", "evening.", "Tonight", "extraordinarily", "unbelievable", "music", "for", "you"))
	want := []int{3, 2, 2, 4}
	if len(g) != len(want) {
		t.Fatalf("%+v", g)
	}
	for i, x := range g {
		if len(x) != want[i] {
			t.Fatalf("%d: %+v", i, x)
		}
	}
	if len(screens(nil)) != 0 {
		t.Fatal("nothing was said")
	}
}

func TestShort(t *testing.T) {
	for _, size := range []Size{{1080, 1920}, {1920, 1080}} {
		x := newShort(&Short{Look: Look{Station: "Radio Demo", Accent: color.RGBA{0xe4, 0x57, 0x2e, 255}}, Show: "The morning show", Size: size, Words: words("Good", "morning", "everybody,", "it's", "raining", "here!")})
		var l [Bands]float32
		for i := range l {
			l[i] = 0.2 + float32(i%7)/10
		}
		a := append([]byte(nil), x.at(0.5, &l).pix...)
		b := x.at(3.9, &l)
		if len(a) != size.W*size.H*3/2 || string(a) == string(b.pix) {
			t.Fatal("the words do not change")
		}
		if dir := os.Getenv("SCENES"); dir != "" {
			x.at(0.5, &l)
			f, err := os.Create(filepath.Join(dir, "short-"+strconv.Itoa(size.W)+".png"))
			if err != nil {
				t.Fatal(err)
			}
			_ = png.Encode(f, x.stage.image())
			_ = f.Close()
		}
	}
}
