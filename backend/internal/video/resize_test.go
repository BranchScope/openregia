package video

import (
	"bytes"
	"image"
	"image/color"
	"math/rand/v2"
	"testing"

	"golang.org/x/image/draw"
)

// The same bytes as the scaler it takes the place of, for every kind of picture.
func TestResize(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	full := image.Rect(3, 5, 3+157, 5+93)
	rgba, nrgba, gray, film := image.NewRGBA(full), image.NewNRGBA(full), image.NewGray(full), image.NewYCbCr(full, image.YCbCrSubsampleRatio420)
	for _, b := range [][]byte{nrgba.Pix, gray.Pix, film.Y, film.Cb, film.Cr} {
		for i := range b {
			b[i] = byte(r.Uint32())
		}
	}
	draw.Draw(rgba, full, nrgba, full.Min, draw.Src)
	plain := image.NewPaletted(full, color.Palette{color.Black, color.White, color.Transparent})
	for i := range plain.Pix {
		plain.Pix[i] = byte(r.IntN(3))
	}
	for name, src := range map[string]image.Image{"rgba": rgba, "nrgba": nrgba, "gray": gray, "ycbcr": film, "palette": plain} {
		for _, to := range []image.Rectangle{image.Rect(0, 0, 300, 200), image.Rect(10, 10, 40, 90), image.Rect(-20, -9, 500, 31), image.Rect(7, 7, 8, 8), image.Rect(60, 20, 217, 113)} {
			for _, from := range []image.Rectangle{full, image.Rect(20, 30, 101, 47)} {
				a, b := image.NewRGBA(image.Rect(0, 0, 320, 240)), image.NewRGBA(image.Rect(0, 0, 320, 240))
				for i := range a.Pix {
					a.Pix[i] = byte(i)
				}
				copy(b.Pix, a.Pix)
				draw.CatmullRom.Scale(a, to, src, from, draw.Over, nil)
				resize(b, to, src, from)
				if !bytes.Equal(a.Pix, b.Pix) {
					most, n := 0, 0
					for i := range a.Pix {
						if d := max(int(a.Pix[i])-int(b.Pix[i]), int(b.Pix[i])-int(a.Pix[i])); d > 0 {
							most, n = max(most, d), n+1
						}
					}
					t.Errorf("%s %v from %v: %d bytes are different, by up to %d", name, to, from, n, most)
				}
			}
		}
	}
}
