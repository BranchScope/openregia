package video

import (
	"image"
	"image/color"
	"math"
	"strings"
	"unicode/utf8"

	"golang.org/x/image/draw"
)

// The letters: dark or light, whichever can be read.
var (
	darkInk  = color.RGBA{0x12, 0x18, 0x1b, 255}
	lightInk = color.RGBA{255, 255, 255, 255}
)

func luminance(c color.RGBA) float64 {
	f := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*f(c.R) + 0.7152*f(c.G) + 0.0722*f(c.B)
}

func inkOn(c color.RGBA) color.RGBA {
	l := luminance(c)
	if (l+0.05)/(luminance(darkInk)+0.05) >= 1.05/(l+0.05) {
		return darkInk
	}
	return lightInk
}

func blend(a, b color.RGBA, k float64) color.RGBA {
	m := func(x, y uint8) uint8 { return uint8(float64(x)*(1-k) + float64(y)*k) }
	return color.RGBA{m(a.R, b.R), m(a.G, b.G), m(a.B, b.B), 255}
}

func fillRect(m *image.RGBA, r image.Rectangle, c color.Color) {
	draw.Draw(m, r, image.NewUniform(c), image.Point{}, draw.Src)
}

// cover scales a picture until it fills the area, and trims what is left over.
func cover(dst *image.RGBA, r image.Rectangle, src image.Image) {
	b := src.Bounds()
	if b.Empty() || r.Empty() {
		return
	}
	k := min(float64(b.Dx())/float64(r.Dx()), float64(b.Dy())/float64(r.Dy()))
	w, h := int(float64(r.Dx())*k), int(float64(r.Dy())*k)
	x, y := b.Min.X+(b.Dx()-w)/2, b.Min.Y+(b.Dy()-h)/2
	draw.CatmullRom.Scale(dst, r, src, image.Rect(x, y, x+w, y+h), draw.Over, nil)
}

// initials are the letters on the cover of the tracks that do not have one.
func initials(name string) string {
	out := ""
	for _, w := range strings.Fields(name) {
		r, _ := utf8.DecodeRuneInString(w)
		out += strings.ToUpper(string(r))
		if utf8.RuneCountInString(out) == 2 {
			break
		}
	}
	return out
}

func drawnCover(dst *image.RGBA, r image.Rectangle, name string, accent color.RGBA) {
	back := blend(accent, darkInk, 0.82)
	n := float64(r.Dx())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			d := math.Hypot(float64(x-r.Min.X), float64(r.Max.Y-y)) / n // waves from the bottom left corner
			c := back
			for _, ring := range [...]float64{0.25, 0.45, 0.65, 0.85} {
				if e := math.Abs(d-ring) * n; e < 0.028*n {
					c = blend(back, accent, min(1, 0.028*n-e))
				}
			}
			dst.SetRGBA(x, y, c)
		}
	}
	f := newFace(bold, n*0.3)
	s := initials(name)
	f.draw(dst, s, r.Max.X-int(n*0.07)-f.width(s), r.Min.Y+int(n*0.32), lightInk)
}

// inkFor picks light or dark letters for what is behind them.
func inkFor(m *image.RGBA, p image.Point) color.RGBA { return inkOn(m.RGBAAt(p.X, p.Y)) }

// shade darkens an area.
func shade(m *image.RGBA, r image.Rectangle) {
	draw.Draw(m, r, image.NewUniform(color.RGBA{0, 0, 0, 0x99}), image.Point{}, draw.Over)
}

// contain draws a whole picture inside the area, which may have more room than it needs.
func contain(dst *image.RGBA, r image.Rectangle, src image.Image, align string) {
	b := src.Bounds()
	if b.Empty() || r.Empty() {
		return
	}
	k := min(float64(r.Dx())/float64(b.Dx()), float64(r.Dy())/float64(b.Dy()))
	w, h := int(float64(b.Dx())*k), int(float64(b.Dy())*k)
	x, y := r.Min.X, r.Min.Y+(r.Dy()-h)/2
	switch align {
	case "center":
		x += (r.Dx() - w) / 2
	case "right":
		x += r.Dx() - w
	}
	draw.CatmullRom.Scale(dst, image.Rect(x, y, x+w, y+h), src, b, draw.Over, nil)
}
