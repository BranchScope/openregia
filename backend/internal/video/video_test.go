package video

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestFindsAPieceOfSound(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	sound := make([]float32, 4000*14)
	v := 0.0
	for i := range sound {
		v = v*0.9 + (r.Float64()-0.5)*0.2
		sound[i] = float32(v)
	}
	piece := make([]float32, 10000)
	for i := range piece { // quieter, squashed and with some noise, as after the sound processing of a station
		piece[i] = float32(math.Tanh(float64(sound[23456+i])*2)*0.3 + (r.Float64()-0.5)*0.03)
	}
	if at, score := find(piece, sound); at != 23456 || score < 0.6 {
		t.Fatalf("found at %d, score %.2f", at, score)
	}
	for i := range piece {
		piece[i] = float32(r.Float64() - 0.5)
	}
	if _, score := find(piece, sound); score > 0.3 {
		t.Fatalf("something else should not match: %.2f", score)
	}
}

func TestJarFillsGapsWithSilence(t *testing.T) {
	j, out := newJar(), make([]int16, PerTick)
	if _, ok := j.take(out); ok {
		t.Fatal("nothing to take yet")
	}
	s := make([]int16, reserve)
	for i := range s {
		s[i] = 7
	}
	j.put(s, 5*PerTick/2)
	for i := range FPS {
		if at, ok := j.take(out); !ok || out[0] != 7 || at != int64(5+i)*PerTick/2 {
			t.Fatalf("missing sound at frame %d", i)
		}
	}
	if at, ok := j.take(out); ok || out[0] != 0 || at >= 0 {
		t.Fatal("an empty jar gives silence")
	}
}

func TestColors(t *testing.T) {
	for _, c := range []struct{ r, g, b, y, u, v int }{{0, 0, 0, 16, 128, 128}, {255, 255, 255, 235, 128, 128}, {255, 0, 0, 63, 102, 240}, {0, 0, 255, 32, 240, 118}} {
		y, u, v := toYUV(c.r, c.g, c.b)
		if math.Abs(float64(int(y)-c.y)) > 1 || math.Abs(float64(int(u)-c.u)) > 1 || math.Abs(float64(int(v)-c.v)) > 1 {
			t.Errorf("%v: %d %d %d", c, y, u, v)
		}
	}
}

// With SCENES=folder it saves the pictures, to look at them.
func TestScenes(t *testing.T) {
	look := &Look{Station: "Radio Milky Way", Tagline: "Testing, one, two", Address: "radio.example.com", Accent: color.RGBA{0xe4, 0x57, 0x2e, 255}, Bars: true}
	cards := map[string]Card{
		"short":  {Label: "On air now", Title: "Rain in the Tunnel", Artist: "Binary Quartet", Next: "Next: The Generators, Coffee at Seven", Length: 214},
		"long":   {Label: "Live with Mary", Title: "Песня с очень длинным названием, которое не помещается in one line of this video at all, whatever we do", Artist: "多摩川の音楽隊 & Friends", Length: 3754},
		"lyrics": {Label: "On air now", Title: "Rain in the Tunnel", Artist: "Binary Quartet", Next: "Next: The Generators, Coffee at Seven", Length: 214, Lyrics: ParseLRC(song)},
		"empty":  {Title: "We'll be right back"},
		"comment": {Label: "On air now", Title: "Rain in the Tunnel", Artist: "Binary Quartet", Next: "Next: The Generators, Coffee at Seven", Length: 214,
			Comment: &Comment{Author: "Anna from Lyon", Text: "This song always takes me back to that summer on the lake. Thank you for playing it tonight!"}},
		"comment-lyrics": {Label: "On air now", Title: "Rain in the Tunnel", Artist: "Binary Quartet", Length: 214, Lyrics: ParseLRC(song), Comment: &Comment{Author: "多摩川", Text: "Ciao!"}},
	}
	var levels [Bands]float32
	for i := range levels {
		levels[i] = float32(0.5 + 0.45*math.Sin(float64(i)/4))
	}
	for name, c := range cards {
		for _, size := range []Size{{1280, 720}, {720, 1280}, {854, 480}, {1920, 1080}} {
			at := time.Now()
			s := newScene(size, look, c, false)
			built := time.Since(at)
			s.render(41, 41, &levels, nil, nil)
			at = time.Now()
			for i := range 100 {
				s.render(41+float64(i)/30, 41+float64(i)/30, &levels, nil, nil)
			}
			t.Logf("%s %v: %v to lay out, %v per frame", name, size, built, time.Since(at)/100)
			if dir := os.Getenv("SCENES"); dir != "" {
				f, _ := os.Create(fmt.Sprintf("%s/%s-%d.png", dir, name, size.W))
				_ = png.Encode(f, s.stage.image())
				_ = f.Close()
			}
		}
	}
}

const song = `[ti:Rain in the Tunnel]
[offset:+500]
[00:20.50]The lights go out one by one
[00:25.00]and I count the drops on the window
[00:30.00]
[00:33.5][01:10.00]Rain in the tunnel, rain in my shoes
[00:38.00]the last train sings the same old blues, and nobody on the platform knows the words
[00:44.20]<00:44.20>Wait <00:44.90>for <00:45.10>me
[00:50.00]at the end of the line`

func TestLyrics(t *testing.T) {
	l := ParseLRC(song)
	if len(l) != 8 || l[0].At != 20 || l[3].At != 33 || l[7].At != 69.5 || l[7].Text != l[3].Text || l[5].Text != "Wait for me" || l[2].Text != "" {
		t.Fatalf("%+v", l)
	}
	for _, s := range []string{"", "Just words\nwithout times", "[Chorus]\nla la", "[00:10.00]only one line"} {
		if got := ParseLRC(s); got != nil {
			t.Errorf("%q gave %v", s, got)
		}
	}
	s := newSheet(l, image.Rect(0, 0, 400, 300), 30)
	for pos, want := range map[float64]int{0: -1, 20: 0, 24.4: 0, 24.6: 1, 500: 7} {
		if got, _ := s.at(pos); got != want {
			t.Errorf("at %v: line %d, not %d", pos, got, want)
		}
	}
	if _, m := s.at(24.5); m != 0 {
		t.Error("the slide starts with the line", m)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func num(s string) float64 {
	f, _ := strconv.ParseFloat(strings.TrimRight(strings.Fields(strings.ReplaceAll(s, ",", " "))[0], ","), 64)
	return f
}

func floats(path string) []float32 {
	b, _ := os.ReadFile(path)
	out := make([]float32, len(b)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return out
}

func TestSlide(t *testing.T) {
	sound := make([]float32, 9000)
	for i := range sound {
		sound[i] = rand.Float32() - 0.5
	}
	piece := sound[4321:5555]
	for i, v := range slide(piece, sound) {
		var dot float64
		for k, p := range piece {
			dot += float64(p) * float64(sound[i+k])
		}
		if math.Abs(dot-v) > 1e-4 {
			t.Fatal(i, dot, v)
		}
	}
	if at, score := find(piece, sound); at != 4321 || score < 0.999 {
		t.Fatal(at, score)
	}
}
