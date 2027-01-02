package video

import (
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"
)

var tried = map[string]Poster{
	"short": {When: "Tonight, 9:00 PM", Name: "Late Shift", Hosts: "Anna and Marco", Station: "Demo Radio", Address: "radio.example.com", Accent: color.RGBA{0xe4, 0x57, 0x2e, 255}},
	"long":  {When: "Wednesday, 14:30", Name: "The very long name of a program about the music of the whole world and of its people", Hosts: "Anna Bianchi, Marco Rossi, Giulia Verdi, Paolo Neri and many others", Station: "A radio station with a long name", Address: "a-very-long-address.example.com/station", Accent: color.RGBA{0xf2, 0xe8, 0x40, 255}},
}

// photo is a picture with the sky, a face in the upper part and a light shirt: what letters are read worst over.
func snapshot(w, h int) image.Image {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{uint8(150 + 90*y/h), uint8(190 + 50*y/h), 250, 255}
			if dx, dy := x-w/2, y-h*38/100; dx*dx*3+dy*dy*2 < h*h/18 {
				c = color.RGBA{0xd8, 0xa0, 0x80, 255}
			} else if y > h*58/100 && dx*dx < w*w/12 {
				c = color.RGBA{250, 250, 245, 255}
			}
			m.SetRGBA(x, y, c)
		}
	}
	return m
}

func TestPoster(t *testing.T) {
	logo := image.NewRGBA(image.Rect(0, 0, 300, 100))
	fillRect(logo, image.Rect(0, 20, 300, 80), color.RGBA{20, 20, 20, 255})
	for shape, size := range PosterSizes {
		for _, style := range append([]string{""}, PosterStyles...) {
			for name, p := range tried {
				if p.Style = style; style != "" {
					p.Logo, p.Picture = logo, snapshot(1600, 1200)
				}
				m := p.Draw(size)
				if m.Bounds().Dx() != size.W || m.Bounds().Dy() != size.H {
					t.Errorf("%s: %v", shape, m.Bounds())
				}
				if d := os.Getenv("POSTERS"); d != "" {
					f, err := os.Create(d + "/" + style + "-" + shape + "-" + name + ".png")
					if err != nil {
						t.Fatal(err)
					}
					_ = png.Encode(f, m)
					f.Close()
				}
			}
		}
	}
}

// The poster that the integrations send before a show is the one of always: the sums are those of version 1.16.0.
func TestPosterOfAlways(t *testing.T) {
	for shape, sums := range map[string][2]string{"story": {"e005c7db71de8288", "7e3b3419fd61a651"}, "wide": {"72eae10a5ee8ad56", "46aeb098727eb25a"}, "square": {"5cab5d8c1dea49d2", "b4eebf216e49d6b0"}} {
		for i, name := range []string{"short", "long"} {
			p := tried[name]
			m := p.Draw(PosterSizes[shape]).(*image.RGBA)
			if s := sha256.Sum256(m.Pix); hex.EncodeToString(s[:8]) != sums[i] {
				t.Errorf("%s, %s: %x", shape, name, s[:8])
			}
		}
	}
}

// Light letters over a white photo: what is behind them has to be dark enough.
func TestLettersOverAPhoto(t *testing.T) {
	white := image.NewRGBA(image.Rect(0, 0, 800, 800))
	fillRect(white, white.Bounds(), lightInk)
	for shape, size := range PosterSizes {
		m := image.NewRGBA(image.Rect(0, 0, size.W, size.H))
		cover(m, m.Bounds(), white)
		under(m, size.H/2)
		for _, y := range []int{size.H / 2, size.H*3/4 - 1, size.H - 1} {
			if c := 1.05 / (luminance(m.RGBAAt(size.W/2, y)) + 0.05); c < 4.5 {
				t.Errorf("%s: contrast %.1f at %d", shape, c, y)
			}
		}
	}
}
