package video

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"testing"
	"time"

	"openregia/internal/model"
)

func TestCleanLayouts(t *testing.T) {
	got := CleanLayouts(map[string][]model.Piece{
		"wide":   {{ID: "cover", X: -50, Y: 9999, W: 100, H: 100}, {ID: "cover", W: 50, H: 50}, {ID: "virus", W: 50, H: 50}, {ID: "song", X: math.NaN(), W: 1e9, H: 200, Size: 9000, Align: "left", Text: "x"}},
		"tall":   Usual("tall"),
		"square": {{ID: "cover", W: 100, H: 100}},
	})
	want := []model.Piece{{ID: "cover", X: 0, Y: 620, W: 100, H: 100}, {ID: "song", W: 1280, H: 200, Size: 200}}
	if len(got) != 1 || fmt.Sprint(got["wide"]) != fmt.Sprint(want) {
		t.Fatal(got)
	}
}

// The usual arrangements, drawn piece by piece, and one of a station. With SCENES=folder it saves them, to look at them.
func TestArrange(t *testing.T) {
	all := map[string][]model.Piece{}
	for _, n := range Arrangements {
		all[n] = Usual(n)
	}
	own := map[string][]model.Piece{
		"wide": {{ID: "bars", X: 340, Y: 420, W: 600, H: 90}, {ID: "song", X: 140, Y: 520, W: 1000, H: 170, Size: 60, Align: "center"}, {ID: "cover", X: 490, Y: 90, W: 300, H: 300}, {ID: "note", X: 900, Y: 30, W: 340, H: 80, Size: 26, Align: "right", Text: "Every day from 8 to 20, on DAB and here"}, {ID: "progress", X: 1000, Y: 660, W: 100, H: 30}},
		"tall": {{ID: "cover", X: 0, Y: 0, W: 720, H: 720}, {ID: "song", X: 40, Y: 760, W: 640, H: 300, Size: 80, Align: "right"}, {ID: "bars", X: 40, Y: 640, W: 640, H: 80}},
	}
	cards := map[string]Card{
		"plain":   {Label: "On air now", Title: "Rain in the Tunnel", Artist: "Binary Quartet", Next: "Next: The Generators, Coffee at Seven", Length: 214},
		"long":    {Label: "Live with Mary", Title: "A song with a very long name that does not fit in one line of this video at all, whatever we do to it", Artist: "The Longest Band in Town & Friends", Length: 3754},
		"lyrics":  {Label: "On air now", Title: "Rain in the Tunnel", Artist: "Binary Quartet", Next: "Next: The Generators, Coffee at Seven", Length: 214, Lyrics: ParseLRC(song)},
		"comment": {Title: "We'll be right back", Comment: &Comment{Author: "Anna", Text: "Ciao!"}},
	}
	var levels [Bands]float32
	for i := range levels {
		levels[i] = float32(0.5 + 0.45*math.Sin(float64(i)/4))
	}
	for which, layouts := range map[string]map[string][]model.Piece{"usual": all, "own": own} {
		look := &Look{Station: "Radio Milky Way", Tagline: "Testing, one, two", Address: "radio.example.com", Accent: color.RGBA{0xe4, 0x57, 0x2e, 255}, Bars: true, Layouts: layouts}
		for name, c := range cards {
			for _, size := range []Size{{1280, 720}, {720, 1280}, {1920, 1080}} {
				s := newScene(size, look, c, false)
				at := time.Now()
				for i := range 30 {
					s.render(41+float64(i)/30, 41+float64(i)/30, &levels, nil, nil)
				}
				if d := time.Since(at) / 30; d > 200*time.Millisecond {
					t.Errorf("%s %s %v: %v per frame", which, name, size, d)
				}
				if dir := os.Getenv("SCENES"); dir != "" {
					f, _ := os.Create(fmt.Sprintf("%s/%s-%s-%d.png", dir, which, name, size.W))
					_ = png.Encode(f, s.stage.image())
					_ = f.Close()
				}
			}
		}
		for _, size := range []Size{{1280, 720}, {720, 1280}, {480, 854}, {360, 640}, {640, 360}, {1080, 1920}, {1440, 2560}} { // with the video of a track
			box := (&painter{size: size}).box()
			clip := newFrame(box.Dx(), box.Dy())
			if s := newScene(size, look, cards["plain"], true); s.stage.even(s.clip).Size() != box.Size() || s.render(12, 12, &levels, clip, nil) == nil {
				t.Error("no room for the video of the track", which, size, s.clip, box)
			}
		}
	}
}

// broken is a cover that cannot be drawn.
type broken struct{ image.Image }

func (broken) At(int, int) color.Color { panic("broken cover") }

func TestCaught(t *testing.T) {
	good := &shown{card: Card{Title: "One", Started: time.Now()}}
	bad := &shown{card: Card{Title: "Two", Started: time.Now(), Cover: broken{image.NewRGBA(image.Rect(0, 0, 9, 9))}}}
	p := painter{size: Size{640, 360}, fps: FPS}
	defer p.close()
	for i, s := range []*shown{bad, bad, good, good, bad} { // it goes on with what it had, or with black
		p.layOut(s, false)
		for range 40 {
			if f := p.paint(context.Background(), &tick{show: s, at: time.Now()}); f == nil || f.w != 640 {
				t.Fatal("no picture", i)
			}
			time.Sleep(time.Millisecond)
		}
		if title := ""; p.now != nil {
			if title = p.now.card.Title; title != "One" {
				t.Error("on the screen", i, title)
			}
		} else if i > 1 {
			t.Error("nothing on the screen", i)
		}
	}
}
