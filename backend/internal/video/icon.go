package video

import (
	"image"
	"image/color"
)

// Icon draws the picture of a station for other platforms, which often cut it round: the logo on a color that lets it be
// seen or, without a logo, the initials of the name.
func Icon(name string, accent color.RGBA, logo image.Image, w, h int) *image.RGBA {
	m, all := image.NewRGBA(image.Rect(0, 0, w, h)), image.Rect(0, 0, w, h)
	if logo != nil && !logo.Bounds().Empty() {
		side := min(w, h) * 7 / 10 // what a circle doesn't cut
		x, y := (w-side)/2, (h-side)/2
		fillRect(m, all, inkOn(average(logo)))
		contain(m, image.Rect(x, y, x+side, y+side), logo, "center")
		return m
	}
	fillRect(m, all, accent)
	s, f := initials(name), newFace(bold, float64(min(w, h))*0.42)
	f.draw(m, s, (w-f.width(s))/2, h/2+int(f.size*0.36), inkOn(accent))
	return m
}

// Plate is the same for who shows it whole, as the directories of stations do: the logo fills it, on its color or on nothing.
func Plate(name string, accent color.RGBA, logo image.Image, w, h int, clear bool) *image.RGBA {
	if logo == nil || logo.Bounds().Empty() {
		return Icon(name, accent, nil, w, h)
	}
	m, all := image.NewRGBA(image.Rect(0, 0, w, h)), image.Rect(0, 0, w, h)
	edge := 0
	if !clear {
		fillRect(m, all, inkOn(average(logo)))
		edge = min(w, h) / 16
	}
	contain(m, all.Inset(edge), logo, "center")
	return m
}

// average is the color of a picture seen from far away, without what is transparent.
func average(m image.Image) color.RGBA {
	b := m.Bounds()
	var r, g, bl, a uint64
	step := max(1, max(b.Dx(), b.Dy())/64)
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			r1, g1, b1, a1 := m.At(x, y).RGBA() // already multiplied by how solid they are
			r, g, bl, a = r+uint64(r1), g+uint64(g1), bl+uint64(b1), a+uint64(a1)
		}
	}
	if a == 0 {
		return lightInk
	}
	return color.RGBA{uint8(r * 255 / a), uint8(g * 255 / a), uint8(bl * 255 / a), 255}
}
