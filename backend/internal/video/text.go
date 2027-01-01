package video

import (
	"embed"
	"image"
	"image/color"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

//go:embed fonts/*.ttf
var fontFiles embed.FS

type weight int

const (
	medium weight = iota
	bold
)

// FontDir is where the fonts of the system are.
var FontDir = "/usr/share/fonts/truetype"

// The interface font covers Latin alphabets. The fonts of the system help with the others: Cyrillic,
// Greek and Arabic letters, then Chinese and Japanese, then Korean.
var systemFonts = map[weight][]string{
	medium: {"dejavu/DejaVuSans.ttf", "droid/DroidSansFallbackFull.ttf", "nanum/NanumGothic.ttf"},
	bold:   {"dejavu/DejaVuSans-Bold.ttf", "droid/DroidSansFallbackFull.ttf", "nanum/NanumGothicBold.ttf"},
}

// SystemFonts are the fonts of the system that the videos need, inside FontDir.
func SystemFonts() []string {
	var out []string
	for _, l := range systemFonts {
		for _, p := range l {
			if !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	slices.Sort(out)
	return out
}

// FontFiles reads the fonts: the first that has a letter writes it.
func FontFiles(heavy bool) (out [][]byte) {
	w, name := medium, "medium"
	if heavy {
		w, name = bold, "bold"
	}
	for _, part := range []string{"latin", "latin-ext"} {
		b, err := fontFiles.ReadFile("fonts/archivo-" + name + "-" + part + ".ttf")
		if err != nil {
			panic(err)
		}
		out = append(out, b)
	}
	for _, p := range systemFonts[w] {
		if b, err := os.ReadFile(filepath.Join(FontDir, p)); err == nil {
			out = append(out, b)
		}
	}
	return out
}

var loadFonts = sync.OnceValue(func() map[weight][]*sfnt.Font {
	out := map[weight][]*sfnt.Font{}
	for w, heavy := range map[weight]bool{medium: false, bold: true} {
		for _, b := range FontFiles(heavy) {
			f, err := opentype.Parse(b)
			if err != nil {
				slog.Warn("font not readable", "err", err)
				continue
			}
			out[w] = append(out[w], f)
		}
	}
	return out
})

// face writes at one size, taking each letter from the first font that has it. Not safe for concurrent use.
type face struct {
	fonts []*sfnt.Font
	faces []font.Face
	size  float64
	buf   sfnt.Buffer
}

func newFace(w weight, size float64) *face {
	f := &face{fonts: loadFonts()[w], size: size}
	for _, x := range f.fonts {
		// Only fails with sizes that make no sense.
		fc, _ := opentype.NewFace(x, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
		f.faces = append(f.faces, fc)
	}
	return f
}

func (f *face) pick(r rune) font.Face {
	for i, x := range f.fonts {
		if g, err := x.GlyphIndex(&f.buf, r); err == nil && g != 0 {
			return f.faces[i]
		}
	}
	return f.faces[0]
}

func (f *face) each(s string, fn func(fc font.Face, r rune, x fixed.Int26_6)) fixed.Int26_6 {
	var x fixed.Int26_6
	var prev rune
	var last font.Face
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Variation_Selector, r) || r == 0x200d {
			continue
		}
		fc := f.pick(r)
		if fc == last {
			x += fc.Kern(prev, r)
		}
		if fn != nil {
			fn(fc, r, x)
		}
		if adv, ok := fc.GlyphAdvance(r); ok {
			x += adv
		}
		prev, last = r, fc
	}
	return x
}

func (f *face) width(s string) int { return f.each(s, nil).Ceil() }

// draw writes with the baseline at y and returns the width.
func (f *face) draw(dst *image.RGBA, s string, x, y int, c color.Color) int {
	d := font.Drawer{Dst: dst, Src: image.NewUniform(c)}
	return f.each(s, func(fc font.Face, r rune, at fixed.Int26_6) {
		d.Face, d.Dot = fc, fixed.Point26_6{X: fixed.I(x) + at, Y: fixed.I(y)}
		d.DrawString(string(r))
	}).Ceil()
}

// cut shortens a text that does not fit.
func (f *face) cut(s string, max int) string {
	if f.width(s) <= max {
		return s
	}
	r := []rune(s)
	for len(r) > 1 {
		r = r[:len(r)-1]
		if t := strings.TrimRight(string(r), " ,.-") + "…"; f.width(t) <= max {
			return t
		}
	}
	return "…"
}

// wrap splits a text in lines. Words that are too long, and writing systems without spaces, break anywhere.
func (f *face) wrap(s string, max int) []string {
	var lines []string
	line := ""
	for _, w := range strings.Fields(s) {
		t := strings.TrimSpace(line + " " + w)
		if f.width(t) <= max {
			line = t
			continue
		}
		if line != "" {
			lines, line = append(lines, line), ""
		}
		for _, r := range w {
			if line != "" && f.width(line+string(r)) > max {
				lines, line = append(lines, line), ""
			}
			line += string(r)
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

// unbound tells the letters of the languages without spaces, where a line can end anywhere.
func unbound(r rune) bool { return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) }

// fit finds the largest size at which a text takes at most n lines, and shortens it if none is enough.
func fit(w weight, s string, width, n int, largest, smallest float64) (*face, []string) {
	return fitRows(w, s, width, func(float64) int { return n }, largest, smallest)
}

// fitRows does the same when the number of lines depends on their size.
func fitRows(w weight, s string, width int, rows func(size float64) int, largest, smallest float64) (*face, []string) {
	for size := largest; ; size *= 0.92 {
		f := newFace(w, max(size, smallest))
		n := rows(f.size)
		lines := f.wrap(s, width)
		broken := false // a word cut in half is worse than smaller letters
		for _, word := range strings.Fields(s) {
			broken = broken || f.width(word) > width && !strings.ContainsFunc(word, unbound)
		}
		if len(lines) <= n && !broken {
			return f, lines
		}
		if size <= smallest {
			if len(lines) > n {
				lines[n-1] = f.cut(strings.Join(lines[n-1:], " "), width)
				lines = lines[:n]
			}
			return f, lines
		}
	}
}
