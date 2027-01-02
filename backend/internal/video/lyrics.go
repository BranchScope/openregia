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

// sheet is the whole text of a track. A window slides over it, and only the rows that are in the window are drawn.
type sheet struct {
	lines []Line
	from  []int // rows of the drawing where each line starts and ends
	to    []int
	rows  []written
	tall  int
	step  int
	face  *face
	box   image.Rectangle // the window, inside the scene
	back  *image.RGBA     // what is behind it
	last  float64         // what is on the screen now, to draw only when it changes
	lit   float64
}

// written is a row of text. Its drawing is there while it is in the window.
type written struct {
	text string
	y    int // where the letters stand
	top  int // where the drawing begins
	mask *image.Alpha
}

const (
	dimmed = 0.42 // lines that are not being sung
	glide  = 0.45 // seconds to slide to the next one
)

func newSheet(lines []Line, box image.Rectangle, size float64) *sheet {
	s := &sheet{lines: lines, box: box, last: math.Inf(-1), step: int(size * 1.2), face: newFace(bold, size)}
	gap := int(size * 0.5)
	y := 0
	for _, l := range lines {
		s.from = append(s.from, y)
		if l.Text == "" {
			y += s.step / 2
		} else {
			for _, r := range s.face.wrap(l.Text, box.Dx()) {
				y += s.step
				s.rows = append(s.rows, written{text: r, y: y - int(size*0.28)})
			}
		}
		s.to = append(s.to, y)
		y += gap
	}
	s.tall = y + s.step
	return s
}

// write draws the rows that are in the window when it begins at top, and forgets the others.
func (s *sheet) write(top int) {
	for i := range s.rows {
		r := &s.rows[i]
		if r.y-2*s.step >= top+s.box.Dy() || r.y+s.step <= top {
			r.mask = nil
		} else if r.mask == nil {
			m := image.NewRGBA(image.Rect(0, 0, s.box.Dx(), s.step*3))
			s.face.draw(m, r.text, 0, s.step*2, color.White)
			r.top, r.mask = r.y-s.step*2, solid(m)
		}
	}
}

// solid takes how solid a picture is, from its first row with something in it to the last one.
func solid(m *image.RGBA) *image.Alpha {
	w, first, last := m.Rect.Dx(), m.Rect.Dy(), 0
	for y := range m.Rect.Dy() {
		for x := range w {
			if m.Pix[y*m.Stride+4*x+3] != 0 {
				first, last = min(first, y), y+1
				break
			}
		}
	}
	a := image.NewAlpha(image.Rect(0, min(first, last), w, last))
	for y := a.Rect.Min.Y; y < last; y++ {
		out := a.Pix[a.PixOffset(0, y):][:w]
		for x := range out {
			out[x] = m.Pix[y*m.Stride+4*x+3]
		}
	}
	return a
}

// row is how solid the letters are on a line of the drawing. Where two rows of text touch, the more solid one counts.
func (s *sheet) row(y int, room []byte) []byte {
	var out []byte
	for i := range s.rows {
		r := &s.rows[i]
		if r.mask == nil || y-r.top < r.mask.Rect.Min.Y || y-r.top >= r.mask.Rect.Max.Y {
			continue
		}
		a := r.mask.Pix[r.mask.PixOffset(0, y-r.top):][:s.box.Dx()]
		if out == nil {
			out = a
			continue
		}
		for x, v := range out {
			room[x] = max(v, a[x])
		}
		out = room
	}
	return out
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

// middle is the height of the drawing that matters most at a moment.
func (s *sheet) middle(line int, moved float64) float64 {
	of := func(i int) float64 {
		i = max(0, i)
		return float64(s.from[i]+s.to[i]) / 2
	}
	if line == 0 {
		return of(0)
	}
	return of(line-1) + (of(line)-of(line-1))*moved
}

// top is where the window begins: a little above the middle, because what comes next matters more.
func (s *sheet) top(y float64) int { return int(math.Round(y)) - s.box.Dy()*2/5 }

// ready draws in advance what will be seen at that moment.
func (s *sheet) ready(pos float64) { s.write(s.top(s.middle(s.at(pos)))) }

// draw writes the part of the text for this moment into f, over the background. It does nothing if it is already there.
func (s *sheet) draw(f *frame, ink color.RGBA, pos float64) {
	line, moved := s.at(pos)
	y := s.middle(line, moved)
	lit := float64(line) + moved
	if y == s.last && lit == s.lit {
		return
	}
	s.last, s.lit = y, lit
	w, h := s.box.Dx(), s.box.Dy()
	top := s.top(y)
	s.write(top)
	m, room := image.NewRGBA(image.Rect(0, 0, w, 2)), make([]byte, w) // two rows at a time: they share their color
	near := 0
	edge := float64(h) / 7
	for dy := range h {
		out := m.Pix[dy%2*m.Stride:][:w*4]
		copy(out, s.back.Pix[dy*s.back.Stride:])
		if sy := top + dy; sy >= 0 && sy < s.tall {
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
			for x, a := range s.row(sy, room) {
				if a == 0 {
					continue
				}
				p := out[x*4:][:3]
				v := int(a) * k
				p[0] += byte((int(ink.R) - int(p[0])) * v / 65280)
				p[1] += byte((int(ink.G) - int(p[1])) * v / 65280)
				p[2] += byte((int(ink.B) - int(p[2])) * v / 65280)
			}
		}
		if dy%2 == 1 {
			m.Rect = image.Rect(s.box.Min.X, s.box.Min.Y+dy-1, s.box.Max.X, s.box.Min.Y+dy+1)
			f.set(m, m.Rect)
		}
	}
}
