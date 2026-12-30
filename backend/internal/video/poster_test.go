package video

import (
	"image/color"
	"image/png"
	"os"
	"testing"
)

func TestPoster(t *testing.T) {
	for shape, size := range PosterSizes {
		for name, p := range map[string]Poster{
			"short": {When: "Tonight, 9:00 PM", Name: "Late Shift", Hosts: "Anna and Marco", Station: "Demo Radio", Address: "radio.example.com", Accent: color.RGBA{0xe4, 0x57, 0x2e, 255}},
			"long":  {When: "Wednesday, 14:30", Name: "The very long name of a program about the music of the whole world and of its people", Hosts: "Anna Bianchi, Marco Rossi, Giulia Verdi, Paolo Neri and many others", Station: "A radio station with a long name", Address: "a-very-long-address.example.com/station", Accent: color.RGBA{0xf2, 0xe8, 0x40, 255}},
		} {
			m := p.Draw(size)
			if m.Bounds().Dx() != size.W || m.Bounds().Dy() != size.H {
				t.Errorf("%s: %v", shape, m.Bounds())
			}
			if d := os.Getenv("POSTERS"); d != "" {
				f, err := os.Create(d + "/" + shape + "-" + name + ".png")
				if err != nil {
					t.Fatal(err)
				}
				_ = png.Encode(f, m)
				f.Close()
			}
		}
	}
}
