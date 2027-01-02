package video

import (
	"image"
	"image/color"
	"math"

	"golang.org/x/image/draw"
)

// The other two looks of a poster, and what they are drawn with.

// low is how far from the bottom the words end, and letters how large the name can be: see Draw.
func (s Size) low() (letters float64, bottom int) {
	switch {
	case s.W > s.H:
		return 100, 60
	case s.H > s.W*3/2:
		return 150, 260
	}
	return 124, 72
}

// larger is for who lies down: seen small, its words would not be read.
func (s Size) larger() float64 {
	if s.W > s.H {
		return 1.3
	}
	return 1
}

// full is the picture everywhere, with the words over its bottom part.
func (p *Poster) full(m *image.RGBA, size Size, k float64) {
	k *= size.larger()
	all := m.Bounds()
	if p.Picture != nil {
		coverHigh(m, all, p.Picture)
	} else {
		rings(m, all, blend(p.Accent, darkInk, 0.82), p.Accent, 1)
	}
	letters, bottom := size.low()
	text := all
	text.Min.Y = all.Dy() * 3 / 10
	p.write(m, text, k, letters, bottom, lightInk, darkInk, true)
	fillRect(m, image.Rect(0, all.Max.Y-int(math.Round(14*k)), all.Max.X, all.Max.Y), p.Accent) // the color of the station, also over a photo that has another one
}

// words is the color of the station with its name for everything: for what has no photo, or whose photo says nothing.
func (p *Poster) words(m *image.RGBA, size Size, k float64) {
	k *= size.larger()
	all := m.Bounds()
	rings(m, all, p.Accent, blend(p.Accent, inkOn(p.Accent), 0.16), 1)
	letters, bottom := size.low()
	text := all
	if size.H > size.W*3/2 { // the apps write on the top of a story too
		text.Min.Y += int(200 * k)
	}
	p.write(m, text, k, letters*1.35, bottom, inkOn(p.Accent), p.Accent, false)
}

// rings are waves that leave from the bottom right corner.
func rings(m *image.RGBA, r image.Rectangle, back, line color.RGBA, strength float64) {
	n := float64(min(r.Dx(), r.Dy()))
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			d := math.Hypot(float64(r.Max.X-x), float64(r.Max.Y-y)) / n
			c := back
			if e := math.Abs(math.Mod(d, 0.2)-0.1) * n; d > 0.15 && d < 1.3 && e < 0.022*n {
				c = blend(back, line, min(1, 0.022*n-e)*strength*min(1, 1.6-d))
			}
			m.SetRGBA(x, y, c)
		}
	}
}

// under darkens a picture from a height down, so that light letters are read over any photo.
func under(m *image.RGBA, from int) {
	r := m.Bounds()
	from = max(from, 0)
	start := max(0, from-r.Dy()/4)
	for y := start; y < r.Max.Y; y++ {
		a := 0.66 * float64(y-start) / float64(max(from-start, 1))
		if y >= from {
			a = 0.66 + 0.2*float64(y-from)/float64(max(r.Max.Y-from, 1))
		}
		draw.Draw(m, image.Rect(0, y, r.Max.X, y+1), image.NewUniform(color.RGBA{0, 0, 0, uint8(a * 255)}), image.Point{}, draw.Over)
	}
}

// coverHigh is cover for a photo that gets narrower or lower: who is in it is in its upper part.
func coverHigh(dst *image.RGBA, r image.Rectangle, src image.Image) {
	b := src.Bounds()
	if b.Empty() || r.Empty() {
		return
	}
	k := min(float64(b.Dx())/float64(r.Dx()), float64(b.Dy())/float64(r.Dy()))
	w, h := int(float64(r.Dx())*k), int(float64(r.Dy())*k)
	x, y := b.Min.X+(b.Dx()-w)/2, b.Min.Y+(b.Dy()-h)/4
	draw.CatmullRom.Scale(dst, r, src, image.Rect(x, y, x+w, y+h), draw.Over, nil)
}

func logoSize(l image.Image) image.Point {
	if l == nil || l.Bounds().Empty() {
		return image.Point{}
	}
	return l.Bounds().Size()
}

// stamp draws the logo. One that would not be seen on this background gets a plate under it.
func stamp(m *image.RGBA, r image.Rectangle, logo image.Image, back color.RGBA) {
	b := logo.Bounds()
	var sum, all float64
	for y := b.Min.Y; y < b.Max.Y; y += max(1, b.Dy()/40) {
		for x := b.Min.X; x < b.Max.X; x += max(1, b.Dx()/40) {
			c := color.NRGBAModel.Convert(logo.At(x, y)).(color.NRGBA)
			a := float64(c.A) / 255
			sum, all = sum+a*luminance(color.RGBA{c.R, c.G, c.B, 255}), all+a
		}
	}
	if all == 0 {
		return
	}
	light, behind := sum/all, luminance(back)
	if (max(light, behind)+0.05)/(min(light, behind)+0.05) < 1.8 {
		plate := lightInk
		if light > 0.4 {
			plate = darkInk
		}
		fillRect(m, r.Inset(-max(2, r.Dy()/10)), plate)
	}
	contain(m, r, logo, "")
}
