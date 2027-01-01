package video

import (
	"image/color"
	"image/png"
	"os"
	"testing"
	"time"
)

func TestClock(t *testing.T) {
	now := time.UnixMilli(1_800_000_000_000)
	for _, x := range []struct {
		c    MatchClock
		says string
	}{
		{MatchClock{Ms: 61_500, At: now.UnixMilli() - 5000, Running: true, Length: 2_700_000}, "01:06"},
		{MatchClock{Ms: 61_500, At: now.UnixMilli() - 5000, Length: 2_700_000}, "01:01"},
		{MatchClock{Ms: 61_500, At: now.UnixMilli() + 300, Running: true}, "01:01"}, // the video draws a little before or after
		{MatchClock{Ms: 2_700_000 + 130_000, Base: 2_700_000, Length: 2_700_000}, "90:00 +2:10"},
		{MatchClock{Ms: 1000, Length: 600_000, Down: true}, "09:59"},
		{MatchClock{Ms: 599_400, Length: 600_000, Down: true}, "00:01"},
		{MatchClock{Ms: 700_000, Length: 600_000, Down: true}, "00:00"},
	} {
		if s := x.c.Says(now); s != x.says {
			t.Errorf("%+v says %s and not %s", x.c, s, x.says)
		}
	}
}

// MATCHES=folder keeps the pictures.
func TestMatch(t *testing.T) {
	look := Look{Station: "Demo Radio", Accent: color.RGBA{0x14, 0x5c, 0x63, 255}, Address: "radio.example.com", Bars: true}
	card := Card{Label: "On air now", Title: "Blue Harbor", Artist: "Lina Rossi", Next: "Next: The Quays – Night Boats", Started: time.Now().Add(-40 * time.Second), Length: 200}
	timed := MatchClock{Ms: 1_335_000, At: time.Now().UnixMilli(), Running: true, Base: 2_700_000, Length: 2_700_000}
	for name, size := range map[string]Size{"wide": {1280, 720}, "tall": {720, 1280}, "large": {1920, 1080}} {
		for what, m := range map[string]Match{"goal": {"Rovers", "United", [2]string{"2", "1"}, [2]string{}, "2nd half", "Rossi 67' (Rovers)", true, timed}, "sets": {"A very long name of a team", "Another one that is longer", [2]string{"2", "1"}, [2]string{"18", "20"}, "4th set", "", false, MatchClock{}}} {
			c := card
			c.Match = &m
			s := newScene(size, &look, c, false)
			s.render(40, 40, nil, nil, nil)
			if s.board == nil || s.boardAt.Dx() != size.W || s.boardAt.Overlaps(s.bars) || s.boardAt.Max.Y > size.H {
				t.Errorf("%s %s: %v and the bars %v", name, what, s.boardAt, s.bars)
			}
			c.Comment, c.Goal = &Comment{"Anna", "Hello"}, &Goal{"A new microphone", "40 € to go", "160 € / 200 €", 0.8}
			if s = newScene(size, &look, c, false); s.where.Overlaps(s.boardAt) {
				t.Errorf("%s %s: a comment covers the result: %v %v", name, what, s.where, s.boardAt)
			}
			c.Comment = nil
			if s = newScene(size, &look, c, false); s.where.Overlaps(s.boardAt) {
				t.Errorf("%s %s: the goal covers the result: %v %v", name, what, s.where, s.boardAt)
			}
			if s = newScene(size, &look, c, true); size.W > size.H && s.boardAt.Min.Y > size.H/4 {
				t.Errorf("%s %s: over a camera it goes in the corner, not at %v", name, what, s.boardAt)
			}
			before := time.Now()
			for i := range 200 {
				s.boardSays, s.moment = "", time.Now().Add(time.Duration(i)*time.Second)
				s.tell(s.stage)
			}
			if d := time.Since(before) / 200; d > 20*time.Millisecond {
				t.Errorf("%s %s: %v to draw it, once a second", name, what, d)
			}
			if d := os.Getenv("MATCHES"); d != "" {
				c.Goal = nil
				f, _ := os.Create(d + "/" + name + "-" + what + ".png")
				_ = png.Encode(f, Preview(size, look, c))
				f.Close()
			}
		}
	}
}
