package video

import (
	"image"
	"image/color"
	"math"
	"testing"
	"time"
)

func near(a, b byte) bool { return math.Abs(float64(a)-float64(b)) <= 3 }

// Each face goes where the host put it, and when it leaves the picture is as it was before.
func TestCuts(t *testing.T) {
	filmed := newFrame(reelW, reelH) // the first face is white, the second one black
	filmed.fill(image.Rect(0, 0, reelW/2, reelH), color.RGBA{255, 255, 255, 255})
	turn := Turn{On: true, Spot: Placed, Cuts: []Cut{
		{Src: Rect{0, 0, 0.497, 1}, Wide: Rect{0.7, 0.1, 0.25, 0.25}, Tall: Rect{0.05, 0.2, 0.4, 0.13}},
		{Src: Rect{0.503, 0, 0.497, 1}, Wide: Rect{0.7, 0.4, 0.25, 0.25}, Tall: Rect{0.55, 0.2, 0.4, 0.13}},
	}}
	onCover := turn
	onCover.Spot = OnCover
	onCover.Cuts = []Cut{{Src: turn.Cuts[0].Src, Wide: Rect{0, 0, 1, 0.5}, Tall: Rect{0, 0, 1, 0.5}}, {Src: turn.Cuts[1].Src, Wide: Rect{0, 0.5, 1, 0.5}, Tall: Rect{0, 0.5, 1, 0.5}}}
	look := &Look{Station: "Test", Accent: color.RGBA{0xe4, 0x57, 0x2e, 255}, Bars: true}
	card := Card{Label: "On air", Title: "Somebody", Started: time.Now()}
	var levels [Bands]float32
	for i := range levels {
		levels[i] = 0.8
	}
	for _, size := range []Size{{1280, 720}, {720, 1280}, {2560, 1440}} {
		s := newScene(size, look, card, false)
		if s.art.Empty() {
			t.Fatal("no cover")
		}
		plain := append([]byte{}, s.render(20, 20, &levels, nil, nil).pix...)
		for _, x := range []Turn{turn, onCover} {
			p := painter{size: size, fps: FPS, now: s}
			p.cut(filmed, x)
			if len(p.cuts) != 2 || p.fade == 0 {
				t.Fatal(size, len(p.cuts), p.fade)
			}
			var f *frame
			begin := time.Now()
			for range 20 {
				f = s.render(20, 20, &levels, nil, func(f *frame) {
					for _, c := range p.cuts {
						c.draw(f, filmed)
					}
				})
			}
			t.Logf("%v %s: %v for each picture", size, x.Spot, time.Since(begin)/20)
			for i, c := range x.Cuts {
				r := c.Wide
				if size.Vertical() {
					r = c.Tall
				}
				all := image.Rect(0, 0, size.W, size.H)
				if x.Spot == OnCover {
					all = s.art
				}
				want := []byte{235, 16}[i]
				in := s.stage.even(r.in(all))
				for y := in.Min.Y; y < in.Max.Y; y++ {
					for px := in.Min.X; px < in.Max.X; px++ {
						if !near(f.y[y*f.w+px], want) || !near(f.u[y/2*(f.w/2)+px/2], 128) {
							t.Fatalf("%v %s face %d: %d,%d is %d", size, x.Spot, i, px, y, f.y[y*f.w+px])
						}
					}
				}
			}
			p.fade = 0
			if p.cut(nil, Turn{}); len(p.cuts) != 0 || p.fade == 0 {
				t.Fatal("still there")
			}
			for i, v := range s.render(20, 20, &levels, nil, nil).pix {
				if v != plain[i] {
					t.Fatalf("%v: something is left at %d", size, i)
				}
			}
		}
	}
	// What makes no sense is not taken.
	for _, c := range []Cut{{}, {Src: Rect{0, 0, 1, 1}, Wide: Rect{0.9, 0, 0.5, 0.5}, Tall: Rect{0, 0, 1, 1}}, {Src: Rect{0, 0, math.NaN(), 1}, Wide: Rect{0, 0, 1, 1}, Tall: Rect{0, 0, 1, 1}}} {
		if x := (Turn{On: true, Spot: Placed, Cuts: []Cut{c}}).Clean(); x.Spot != Large || len(x.Cuts) != 0 {
			t.Errorf("%+v", x)
		}
	}
	if x := (Turn{On: true, Spot: "elsewhere", Cuts: turn.Cuts}).Clean(); x.Spot != Large || x.Cuts != nil {
		t.Errorf("%+v", x)
	}
}

// A face keeps its proportions and its details, larger or smaller.
func TestScaler(t *testing.T) {
	from := newFrame(640, 360)
	for y := range 360 {
		for x := range 640 {
			from.y[y*640+x] = byte(40 + x/4 + y/8)
		}
	}
	for _, r := range []image.Rectangle{image.Rect(10, 20, 170, 110), image.Rect(0, 0, 1280, 720), image.Rect(2, 2, 642, 362)} {
		to := newFrame(1280, 720)
		newScaler(placed{image.Rect(0, 0, 640, 360), r}).draw(to, from)
		k := float64(r.Dx()) / 640
		for y := r.Min.Y + 8; y < r.Max.Y-8; y += 7 {
			for x := r.Min.X + 8; x < r.Max.X-8; x += 5 {
				want := 40 + (float64(x-r.Min.X)+0.5)/k/4 + (float64(y-r.Min.Y)+0.5)/k/8
				if got := float64(to.y[y*1280+x]); math.Abs(got-want) > 2 {
					t.Fatalf("%v: %d,%d is %.0f instead of %.1f", r, x, y, got, want)
				}
			}
		}
	}
}
