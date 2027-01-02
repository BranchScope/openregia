package video

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
)

// KeySize is the side of the picture for the key of a Stream Deck: the largest ones want this, the others make it smaller.
const KeySize = 144

// Key draws the picture of a key: a few words in the middle and, below, a smaller line.
func Key(back color.RGBA, words, below string) []byte {
	m := image.NewRGBA(image.Rect(0, 0, KeySize, KeySize))
	fillRect(m, m.Bounds(), back)
	ink := color.RGBA{255, 255, 255, 255}
	if 299*int(back.R)+587*int(back.G)+114*int(back.B) > 150_000 { // dark on a light color
		ink = color.RGBA{20, 20, 20, 255}
	}
	const edge = 8
	room := KeySize - 2*edge
	if below != "" {
		room -= 26
		f := newFace(medium, 20)
		s := f.cut(below, KeySize-2*edge)
		f.draw(m, s, (KeySize-f.width(s))/2, KeySize-edge-4, ink)
	}
	for size := 44.0; ; size -= 4 { // as large as it fits
		f := newFace(bold, size)
		lines, high := f.wrap(words, KeySize-2*edge), int(size*1.1)
		whole := true
		for _, w := range strings.Fields(words) {
			whole = whole && f.width(w) <= KeySize-2*edge
		}
		if size > 20 && (!whole || len(lines)*high > room) {
			continue
		}
		lines = lines[:min(len(lines), max(1, room/high))]
		y := edge + (room-len(lines)*high)/2 + int(size*.85)
		for _, l := range lines {
			l = f.cut(l, KeySize-2*edge)
			f.draw(m, l, (KeySize-f.width(l))/2, y, ink)
			y += high
		}
		break
	}
	var b bytes.Buffer
	_ = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, m)
	return b.Bytes()
}
