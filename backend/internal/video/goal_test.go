package video

import (
	"image/color"
	"image/png"
	"os"
	"testing"
	"time"
)

// GOALS=folder keeps the pictures.
func TestGoal(t *testing.T) {
	look := Look{Station: "Demo Radio", Accent: color.RGBA{0x14, 0x5c, 0x63, 255}, Address: "radio.example.com", Bars: true}
	card := Card{Label: "On air now", Title: "Blue Harbor", Artist: "Lina Rossi", Next: "Next: The Quays – Night Boats", Started: time.Now().Add(-40 * time.Second), Length: 200}
	for name, size := range map[string]Size{"wide": {1280, 720}, "tall": {720, 1280}, "large": {1920, 1080}} {
		for _, g := range []Goal{{"A new microphone", "40 € to go", "160 € / 200 €", 0.8}, {"A very long name for something that a small radio station really needs this winter", "€12,345.50 to go", "€7,654.50 / €20,000", 0.38}, {"Reached", "Goal reached!", "$200 / $200", 1}} {
			c := card
			c.Goal = &g
			s := newScene(size, &look, c, false)
			if s.where.Dx() != size.W || s.where.Overlaps(s.bars) || s.bars.Dy() < size.H/20 {
				t.Errorf("%s %s: %v and the bars %v", name, g.Title, s.where, s.bars)
			}
			if s = newScene(size, &look, c, true); s.where.Empty() {
				t.Error("it is over the video of a track too")
			}
			c.Comment = &Comment{"Anna", "Hello"}
			if s = newScene(size, &look, c, false); s.where.Dx() == size.W {
				t.Error("a comment goes first")
			}
			if d := os.Getenv("GOALS"); d != "" {
				c.Comment = nil
				f, _ := os.Create(d + "/" + name + "-" + g.Title[:4] + ".png")
				_ = png.Encode(f, Preview(size, look, c))
				f.Close()
			}
		}
	}
}
