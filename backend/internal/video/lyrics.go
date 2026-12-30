package video

import (
	"image"
	"image/color"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Line is one line of the lyrics, with the second of the track where it starts.
type Line struct {
	At   float64
	Text string
}

// Longer than any song: whatever comes, drawing it must not fill the memory.
const (
	mostLines   = 300
	mostLetters = 160
)

var (
	lrcTime = regexp.MustCompile(`^\s*\[(\d{1,3}):(\d{1,2})(?:[.:](\d{1,3}))?\]`)
	lrcWord = regexp.MustCompile(`<\d{1,3}:\d{1,2}(?:[.:]\d{1,3})?>`)
	lrcMove = regexp.MustCompile(`(?i)^\s*\[offset:\s*([+-]?\d+)\s*\]`)
)

// ParseLRC reads lyrics in the LRC format, where every line says when it is sung. Anything else gives nothing.
func ParseLRC(s string) []Line {
	var out []Line
	shift := 0.0
	for _, row := range strings.Split(strings.ReplaceAll(s, "\r", "\n"), "\n") {
		if m := lrcMove.FindStringSubmatch(row); m != nil {
			ms, _ := strconv.Atoi(m[1])
			shift = float64(ms) / 1000 // positive means earlier
			continue
		}
		var at []float64
		for {
			m := lrcTime.FindStringSubmatch(row)
			if m == nil {
				break
			}
			mins, _ := strconv.Atoi(m[1])
			secs, _ := strconv.Atoi(m[2])
			t := float64(mins*60 + secs)
			if m[3] != "" {
				f, _ := strconv.Atoi(m[3])
				t += float64(f) / math.Pow10(len(m[3]))
			}
			at = append(at, t)
			row = row[len(m[0]):]
		}
		text := strings.Join(strings.Fields(lrcWord.ReplaceAllString(row, " ")), " ")
		if r := []rune(text); len(r) > mostLetters {
			text = string(r[:mostLetters])
		}
		for _, t := range at {
			out = append(out, Line{At: t, Text: text})
		}
	}
	for i := range out {
		out[i].At = max(0, out[i].At-shift)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	if len(out) > mostLines {
		out = out[:mostLines]
	}
	words := 0
	for _, l := range out {
		if l.Text != "" {
			words++
		}
	}
	if words < 2 {
		return nil
	}
	return out
}

// sheet is the whole text of a track, drawn once. A window slides over it.
type sheet struct {
	lines []Line
	from  []int // rows of the drawing where each line starts and ends
	to    []int
	mask  *image.Alpha
	box   image.Rectangle // the window, inside the scene
	last  float64         // what is on the screen now, to draw only when it changes
	lit   float64
}

const (
	dimmed = 0.42 // lines that are not being sung
	glide  = 0.45 // seconds to slide to the next one
)

func newSheet(lines []Line, box image.Rectangle, size float64) *sheet {
	s := &sheet{lines: lines, box: box, last: math.Inf(-1)}
	f := newFace(bold, size)
	step, gap := int(size*1.2), int(size*0.5)
	type row struct {
		text string
		y    int
	}
	var rows []row
	y := 0
	for _, l := range lines {
		s.from = append(s.from, y)
		if l.Text == "" {
			y += step / 2
		} else {
			for _, r := range f.wrap(l.Text, box.Dx()) {
				y += step
				rows = append(rows, row{r, y - int(size*0.28)})
			}
		}
		s.to = append(s.to, y)
		y += gap
	}
	m := image.NewRGBA(image.Rect(0, 0, box.Dx(), step*3)) // one row at a time: a song can be very tall
	s.mask = image.NewAlpha(image.Rect(0, 0, box.Dx(), y+step))
	for _, r := range rows {
		clear(m.Pix)
		f.draw(m, r.text, 0, step*2, color.White)
		for dy := range step * 3 {
			ty := r.y - step*2 + dy
			if ty < 0 || ty >= s.mask.Rect.Dy() {
				continue
			}
			for x := range box.Dx() {
				if a := m.Pix[dy*m.Stride+x*4+3]; a > s.mask.Pix[ty*s.mask.Stride+x] {
					s.mask.Pix[ty*s.mask.Stride+x] = a
				}
			}
		}
	}
	return s
}

// at tells which line is being sung (-1 before the first), and how far the slide towards it is, from 0 to 1.
func (s *sheet) at(pos float64) (line int, moved float64) {
	line = sort.Search(len(s.lines), func(i int) bool { return s.lines[i].At > pos }) - 1
	if line < 0 {
		return -1, 1
	}
	x := min(1, max(0, (pos-s.lines[line].At)/glide))
	return line, x * x * (3 - 2*x)
}

// moving tells whether one line is giving way to the next.
func (s *sheet) moving(pos float64) bool {
	_, moved := s.at(pos)
	return moved > 0 && moved < 1
}

// draw writes the part of the text for this moment into f, over the background. It does nothing if it is already there.
func (s *sheet) draw(f *frame, back *image.RGBA, ink color.RGBA, pos float64) {
	line, moved := s.at(pos)
	middle := func(i int) float64 {
		i = max(0, i)
		return float64(s.from[i]+s.to[i]) / 2
	}
	y := middle(line-1) + (middle(line)-middle(line-1))*moved
	if line == 0 {
		y = middle(0)
	}
	lit := float64(line) + moved
	if y == s.last && lit == s.lit {
		return
	}
	s.last, s.lit = y, lit
	w, h := s.box.Dx(), s.box.Dy()
	m := image.NewRGBA(s.box)
	top := int(math.Round(y)) - h*2/5 // a little above the middle: what comes next matters more
	near := 0
	edge := float64(h) / 7
	for dy := range h {
		copy(m.Pix[dy*m.Stride:][:w*4], back.Pix[back.PixOffset(s.box.Min.X, s.box.Min.Y+dy):])
		sy := top + dy
		if sy < 0 || sy >= s.mask.Rect.Dy() {
			continue
		}
		for near < len(s.to)-1 && sy >= s.to[near] {
			near++
		}
		light := dimmed
		if near == line {
			light += (1 - dimmed) * moved
		} else if near == line-1 {
			light += (1 - dimmed) * (1 - moved)
		}
		light *= min(1, float64(dy)/edge, float64(h-1-dy)/edge)
		k := int(light * 256)
		row := s.mask.Pix[sy*s.mask.Stride:][:w]
		for x, a := range row {
			if a == 0 {
				continue
			}
			p := m.Pix[dy*m.Stride+x*4:][:3]
			v := int(a) * k
			p[0] += byte((int(ink.R) - int(p[0])) * v / 65280)
			p[1] += byte((int(ink.G) - int(p[1])) * v / 65280)
			p[2] += byte((int(ink.B) - int(p[2])) * v / 65280)
		}
	}
	f.set(m, s.box)
}
