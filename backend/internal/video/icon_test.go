package video

import (
	"image"
	"image/color"
	"testing"
)

func TestIcon(t *testing.T) {
	red := color.RGBA{200, 30, 30, 255}
	m := Icon("Radio Example", red, nil, 512, 512)
	if m.Bounds().Dx() != 512 || m.RGBAAt(3, 3) != red {
		t.Error("without a logo the color of the station is behind the letters")
	}
	inked := 0
	for y := 0; y < 512; y++ {
		for x := 0; x < 512; x++ {
			if m.RGBAAt(x, y) == lightInk {
				inked++
			}
		}
	}
	if inked < 5000 {
		t.Error("the initials are missing:", inked)
	}
	for _, x := range []struct{ logo, back color.RGBA }{{color.RGBA{255, 255, 255, 255}, darkInk}, {color.RGBA{10, 20, 60, 255}, lightInk}} {
		logo := image.NewRGBA(image.Rect(0, 0, 100, 50))
		fillRect(logo, image.Rect(0, 0, 50, 50), x.logo) // the other half is transparent
		m := Icon("", red, logo, 1024, 640)
		if m.RGBAAt(5, 5) != x.back {
			t.Errorf("a logo of color %v on %v", x.logo, m.RGBAAt(5, 5))
		}
		if m.RGBAAt(400, 320) != x.logo {
			t.Error("the logo is not in the middle:", m.RGBAAt(400, 320))
		}
	}
}
