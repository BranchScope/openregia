package video

import (
	"image"
	"image/color"
	"math"

	"golang.org/x/image/draw"
)

// reds for the light: the first one that can be told from what is behind it. The devices that draw the video by
// themselves use the same: frontend/src/public/color.ts.
var reds = []color.RGBA{{0xe3, 0x17, 0x0a, 255}, {0xff, 0x3b, 0x2f, 255}, {0xc0, 0x10, 0x06, 255}, {0xff, 0x6a, 0x5e, 255}, {0x9c, 0x0a, 0x03, 255}, {0xff, 0x8f, 0x86, 255}, {0x7d, 0x08, 0x03, 255}}

func redOn(back color.RGBA) color.RGBA {
	best, most := reds[0], 0.0
	for _, c := range reds {
		a, b := luminance(c), luminance(back)
		k := (max(a, b) + 0.05) / (min(a, b) + 0.05)
		if k >= 2.3 {
			return c
		}
		if k > most {
			best, most = c, k
		}
	}
	return best
}

const blink = 1.6 // seconds from bright to bright

// sign writes who is on air on the line y, in red, and gets ready to make it blink. The dot grows with the light.
func (s *scene) sign(m *image.RGBA, f *face, text string, x, y int) {
	r, gap := f.size*0.3125, signGap(f)
	s.lightAt, s.light = s.stage.even(image.Rect(x-int(f.size*0.2), y-int(f.size*1.05), x+gap+f.width(text)+2, y+int(f.size*0.4))), nil
	if s.lightAt.Empty() {
		return
	}
	at := s.lightAt.Min
	back := image.NewRGBA(image.Rect(0, 0, s.lightAt.Dx(), s.lightAt.Dy()))
	draw.Draw(back, back.Rect, m, at, draw.Src)
	red := redOn(back.RGBAAt(back.Rect.Dx()/2, 0))
	const steps = 12
	for i := range steps {
		k := float64(i) / (steps - 1)
		p := image.NewRGBA(back.Rect)
		copy(p.Pix, back.Pix)
		dot(p, x-at.X+int(r), y-at.Y-int(f.size*0.33), r*(1.35-0.6*k), red)
		f.draw(p, text, x-at.X+gap, y-at.Y, red)
		for j := range p.Pix {
			p.Pix[j] = uint8(float64(p.Pix[j])*(1-0.7*k) + float64(back.Pix[j])*0.7*k)
		}
		o := newFrame(p.Rect.Dx(), p.Rect.Dy())
		o.set(p, p.Rect)
		s.light = append(s.light, o)
	}
}

// signGap is the room of the dot before the words.
func signGap(f *face) int { return int(f.size * 1.08) }

// dot draws a small full circle with smooth edges.
func dot(m *image.RGBA, cx, cy int, r float64, c color.RGBA) {
	n := int(r) + 1
	for dy := -n; dy <= n; dy++ {
		for dx := -n; dx <= n; dx++ {
			a := min(1, max(0, r+0.5-math.Hypot(float64(dx), float64(dy))))
			m.SetRGBA(cx+dx, cy+dy, blend(m.RGBAAt(cx+dx, cy+dy), c, a))
		}
	}
}
